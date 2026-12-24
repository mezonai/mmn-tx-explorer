package services

import (
	"context"
	"dong-service/blockchain"
	"dong-service/constants"
	"dong-service/database"
	"dong-service/logger"
	"dong-service/models"
	"dong-service/repository"
	"dong-service/types"
	"errors"
	"fmt"
	"math"
	"time"
)

type OrderService struct {
	repo            *repository.OrderRepository
	offerRepo       *repository.OfferRepository
	walletRepo      *repository.IntermediaryWalletRepository
	userPaymentRepo *repository.UserPaymentInfoRepository
	blockchain      *blockchain.BlockchainService
	offerService    *OfferService
}

func NewOrderService(repo *repository.OrderRepository, offerRepo *repository.OfferRepository, walletRepo *repository.IntermediaryWalletRepository, userPaymentRepo *repository.UserPaymentInfoRepository, blockchain *blockchain.BlockchainService, offerService *OfferService) *OrderService {
	return &OrderService{repo: repo, offerRepo: offerRepo, walletRepo: walletRepo, userPaymentRepo: userPaymentRepo, blockchain: blockchain, offerService: offerService}
}

type IOrderService interface {
	CreateOrder(ctx context.Context, offerID int64, req *models.CreateOrderRequest, walletAddress string, buyerUserID string) (*models.Order, *models.Offer, error)
	ListOrdersByOffer(ctx context.Context, offerID int64, pagination map[string]any) ([]models.Order, int64, error)
	GetOrderByID(ctx context.Context, id int64) (*models.Order, error)
	ConfirmOrderAsBuyer(ctx context.Context, orderID int64, o *models.Order) error
	ConfirmOrderAsSeller(ctx context.Context, orderID int64, o *models.Order, offer *models.Offer) error
	GetOrdersByWalletAddress(ctx context.Context, walletAddress string, pagination map[string]any) ([]models.Order, int64, error)
	ReopenOrder(ctx context.Context, orderID int64) error
}

func (s *OrderService) CreateOrder(ctx context.Context, offerID int64, req *models.CreateOrderRequest, walletAddress string, buyerUserID string) (*models.Order, *models.Offer, error) {
	db := database.GetDB()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()

	offer, err := s.offerRepo.GetOfferByIDForUpdate(ctx, offerID, tx)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to fetch offer: %w", err)
	}

	if offer.Side == models.OfferSideBuy {
		if req.PaymentInfoID == nil {
			return nil, nil, fmt.Errorf("payment_info_id is required for orders on BUY offers")
		}

		if s.userPaymentRepo != nil {
			paymentInfo, err := s.userPaymentRepo.GetByID(ctx, *req.PaymentInfoID)
			if err != nil {
				return nil, nil, fmt.Errorf("failed to get payment info: %w", err)
			}
			if paymentInfo == nil {
				return nil, nil, fmt.Errorf("payment info with ID %d not found", *req.PaymentInfoID)
			}
			if paymentInfo.UserID != buyerUserID {
				return nil, nil, fmt.Errorf("payment info does not belong to the current user")
			}
		}
	}

	// Check if user has reached the limit of 10 active orders
	activeOrderCount, err := s.repo.CountActiveOrdersByUser(ctx, buyerUserID, tx)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to check user active orders: %w", err)
	}
	if activeOrderCount >= constants.MaxActiveOrdersPerUser {
		return nil, nil, constants.ErrUserOrderLimitExceeded
	}

	orderAmount := types.NewBigIntString(req.Amount).Multiply(constants.TokenMultiplierBigIntString)
	var payableAmount types.BigIntString
	if offer.PriceRate != nil {
		computed := float64(req.Amount) * (*offer.PriceRate)
		payableAmount.SetInt64(int64(math.Round(computed)))
	} else {
		payableAmount.SetInt64(req.Amount)
	}

	var walletAddrPtr *string
	if walletAddress != "" {
		walletAddrPtr = &walletAddress
	}

	transferCode := fmt.Sprintf("ORDER %d", offerID)
	expiresAt := time.Now().UTC().Add(constants.OrderExpirationDuration * time.Hour)

	var status string
	var paymentInfoID *int64
	if offer.Side == models.OfferSideBuy {
		status = constants.TradingWaiting
		paymentInfoID = req.PaymentInfoID // Required for BUY offers
	} else {
		status = constants.TradingOpen
		paymentInfoID = nil // Not used for SELL offers
	}

	order := &models.Order{
		OfferID:                   &offerID,
		OrderCreatorWalletAddress: walletAddrPtr,
		OrderCreatorUserID:        buyerUserID,
		OrderAmount:               orderAmount,
		PayableAmount:             payableAmount,
		Status:                    status,
		TransferCode:              &transferCode,
		ExpiresAt:                 &expiresAt,
		PaymentInfoID:             paymentInfoID,
	}

	if err = s.offerRepo.ReserveQuantity(ctx, offerID, orderAmount, tx); err != nil {
		err = fmt.Errorf("failed to reserve offer quantity: %w", err)
		return nil, nil, err
	}

	if err = s.repo.CreateOrder(ctx, order, tx); err != nil {
		return nil, nil, err
	}

	if err = tx.Commit(); err != nil {
		return nil, nil, err
	}

	order.OfferCreatorWalletAddress = offer.OfferCreatorWalletAddress
	order.OfferCreatorUserID = offer.OfferCreatorUserID
	order.PriceRate = offer.PriceRate
	order.OfferSide = &offer.Side

	go SendSocketEvent(constants.OFFER_ROOM, constants.OFFER_LIST_REFRESH, map[string]any{
		"action": "created p2p order",
	})

	// Notify both parties about new order
	payload := map[string]any{"order_id": order.OrderID, "offer_id": offer.OfferID, "action": "created new order"}
	go SendSocketEvent(*offer.OfferCreatorWalletAddress, constants.ORDER_CREATED, payload)
	go SendSocketEvent(*order.OrderCreatorWalletAddress, constants.ORDER_CREATED, payload)

	return order, offer, nil
}

func (s *OrderService) ListOrdersByOffer(ctx context.Context, offerID int64, pagination map[string]any) ([]models.Order, int64, error) {
	orders, err := s.repo.ListOrdersByOffer(ctx, offerID, pagination)
	if err != nil {
		return nil, 0, err
	}

	count, err := s.repo.CountOrdersByOffer(ctx, nil, offerID)
	if err != nil {
		return nil, 0, err
	}

	of, err := s.offerRepo.GetOfferByID(ctx, offerID)
	if err == nil && of != nil {
		for i := range orders {
			orders[i].OfferCreatorWalletAddress = of.OfferCreatorWalletAddress
			orders[i].OfferCreatorUserID = of.OfferCreatorUserID
			orders[i].PriceRate = of.PriceRate
			orders[i].OfferSide = &of.Side
		}
	}

	return orders, count, nil
}

func (s *OrderService) GetOrderByID(ctx context.Context, id int64) (*models.Order, error) {
	o, err := s.repo.GetOrderByID(ctx, id)
	if err != nil {
		return nil, err
	}

	if o != nil && o.OfferID != nil {
		of, err := s.offerRepo.GetOfferByID(ctx, *o.OfferID)
		if err == nil && of != nil {
			o.OfferCreatorWalletAddress = of.OfferCreatorWalletAddress
			o.OfferCreatorUserID = of.OfferCreatorUserID
			o.PriceRate = of.PriceRate
			o.OfferSide = &of.Side
		}
	}

	return o, nil
}

func (s *OrderService) GetOrdersByWalletAddress(ctx context.Context, walletAddress string, pagination map[string]any) ([]models.Order, int64, error) {
	orders, err := s.repo.GetOrdersByWalletAddress(ctx, walletAddress, pagination)
	if err != nil {
		return nil, 0, err
	}
	count, err := s.repo.CountOrdersByWalletAddress(ctx, walletAddress)
	if err != nil {
		return nil, 0, err
	}

	for i := range orders {
		if orders[i].OfferID != nil {
			of, err := s.offerRepo.GetOfferByID(ctx, *orders[i].OfferID)
			if err == nil && of != nil {
				orders[i].OfferCreatorWalletAddress = of.OfferCreatorWalletAddress
				orders[i].OfferCreatorUserID = of.OfferCreatorUserID
				orders[i].PriceRate = of.PriceRate
				orders[i].OfferSide = &of.Side
			}
		}
	}

	return orders, count, nil
}

// HasActiveOrdersForOffer checks if an offer has any active (PENDING or OPEN) orders
func (s *OrderService) HasActiveOrdersForOffer(ctx context.Context, offerID int64) (bool, error) {
	db := database.GetDB()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()

	hasActive, err := s.repo.HasActiveOrders(ctx, offerID, tx)
	if err != nil {
		return false, err
	}

	return hasActive, nil
}

func (s *OrderService) ConfirmOrderAsBuyer(ctx context.Context, orderID int64, o *models.Order) error {
	db := database.GetDB()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()

	// Check the status under a row lock: o may be stale when requests run concurrently
	lockedOrder, err := s.repo.GetOrderByIDForUpdate(ctx, orderID, tx)
	if err != nil {
		return fmt.Errorf("failed to lock order: %w", err)
	}
	if lockedOrder.Status != constants.TradingOpen {
		err = fmt.Errorf("buyer can only confirm open or waiting_transfer orders; current status=%s", lockedOrder.Status)
		return err
	}

	if err = s.repo.UpdateOrderStatus(ctx, orderID, string(models.OrderStatusPending), tx); err != nil {
		return err
	}

	if err = tx.Commit(); err != nil {
		return err
	}

	// Send ORDER_CONFIRMED event to the seller (the other party)
	if o.OfferID != nil {
		of, err := s.offerRepo.GetOfferByID(context.Background(), *o.OfferID)
		if err == nil && of != nil {
			confirmPayload := map[string]any{"order_id": fmt.Sprint(o.OrderID), "amount": o.OrderAmount}
			go SendSocketEvent(*of.OfferCreatorWalletAddress, constants.ORDER_CONFIRMED, confirmPayload)
			go SendSocketEvent(*o.OrderCreatorWalletAddress, constants.ORDER_CONFIRMED, confirmPayload)
		}
	}

	return nil
}

func (s *OrderService) ConfirmOrderAsSeller(ctx context.Context, orderID int64, o *models.Order, offer *models.Offer) error {
	// Seller confirm: PENDING -> CONFIRMED + transfer funds + deduct offer amount
	ctx = context.WithoutCancel(ctx) // a client disconnect must not roll back a payout already sent

	db := database.GetDB()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()

	// Check the status under a row lock: o may be stale when requests run concurrently
	lockedOrder, err := s.repo.GetOrderByIDForUpdate(ctx, orderID, tx)
	if err != nil {
		return fmt.Errorf("failed to lock order: %w", err)
	}
	if lockedOrder.Status != string(models.OrderStatusPending) {
		err = fmt.Errorf("seller can only confirm pending orders; current status=%s", lockedOrder.Status)
		return err
	}

	// Transfer funds from intermediary wallet to buyer wallet
	var transferTxHash *string
	if offer != nil && offer.IntermediaryWalletAddress != nil && *offer.IntermediaryWalletAddress != "" && o.OrderCreatorWalletAddress != nil && s.blockchain != nil {
		intermediaryWallet, walletErr := s.walletRepo.GetWalletByAddress(ctx, *offer.IntermediaryWalletAddress)
		if walletErr != nil {
			err = fmt.Errorf("failed to fetch intermediary wallet: %w", walletErr)
			return err
		}

		var targetWallet *string
		var extraInfo string
		if offer.Side == models.OfferSideBuy {
			targetWallet = offer.OfferCreatorWalletAddress
			extraInfo = constants.ExtraInfoP2PTradingBuyOffer
		} else {
			targetWallet = o.OrderCreatorWalletAddress
			extraInfo = constants.ExtraInfoP2PTrading
		}

		if intermediaryWallet != nil && o.OrderAmount.Sign() > 0 {
			// Commit CONFIRMED before sending money, so the order can never be paid twice
			if err = s.repo.UpdateOrderStatus(ctx, orderID, string(models.OrderStatusConfirmed), tx); err != nil {
				return err
			}
			if err = tx.Commit(); err != nil {
				return err
			}

			txHash, transferErr := s.blockchain.TransferMoney(intermediaryWallet.EncryptedPrivateKey, *offer.IntermediaryWalletAddress, *targetWallet, o.OrderAmount.String(), fmt.Sprintf("%s Order %d", constants.TextDataP2PTrading, orderID), extraInfo)

			transferTxHash = &txHash

			resultTx, beginErr := db.BeginTx(ctx, nil)
			if beginErr != nil {
				err = fmt.Errorf("failed to save payout result (tx_hash=%s): %w", txHash, beginErr)
				return err
			}
			tx = resultTx

			if transferErr != nil {
				// Only retry when nothing was sent; otherwise keep CONFIRMED for a manual check
				status := string(models.OrderStatusPending)
				if txHash != "" || errors.Is(transferErr, blockchain.ErrSubmitUnknown) {
					status = string(models.OrderStatusConfirmed)
				}
				if txHash != "" {
					if err = s.repo.UpdateOrderStatusWithTxHash(ctx, orderID, status, transferTxHash, tx); err != nil {
						return err
					}
				} else {
					if err = s.repo.UpdateOrderStatus(ctx, orderID, status, tx); err != nil {
						return err
					}
				}
				if err = tx.Commit(); err != nil {
					return err
				}
				logger.Error().Err(transferErr).Int64("order_id", orderID).Str("tx_hash", txHash).Str("status", status).Msg("Order payout not completed")
				err = fmt.Errorf("failed to transfer money: %w", transferErr)
				return err
			}

			logger.Info().
				Str("tx_hash", txHash).
				Msg("Transaction completed successfully")
			if err = s.repo.UpdateOrderStatusWithTxHash(ctx, orderID, string(models.OrderStatusCompleted), transferTxHash, tx); err != nil {
				return err
			}

			if o.OfferID != nil {
				if s.offerService != nil {
					s.offerService.ReleaseIntermediaryWalletIfOfferComplete(ctx, *o.OfferID, tx)
				}
				if err = s.offerRepo.CheckAndCompleteIfEmpty(ctx, *o.OfferID, tx); err != nil {
					return err
				}
			}

				completePayload := map[string]any{"order_id": fmt.Sprint(o.OrderID), "amount": o.OrderAmount, "tx_hash": txHash}
				go SendSocketEvent(*offer.OfferCreatorWalletAddress, constants.ORDER_COMPLETED, completePayload)
				go SendSocketEvent(*o.OrderCreatorWalletAddress, constants.ORDER_COMPLETED, completePayload)

			}
		}

	if err = tx.Commit(); err != nil {
		return err
	}

	return nil
}

func (s *OrderService) ReopenOrder(ctx context.Context, orderID int64) error {
	db := database.GetDB()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()

	// Lock the order row to prevent concurrent reopen/expiration operations
	lockedOrder, err := s.repo.GetOrderByIDForUpdate(ctx, orderID, tx)
	if err != nil {
		return fmt.Errorf("failed to lock order: %w", err)
	}

	// Only EXPIRED orders can be reopened
	if lockedOrder.Status != constants.TradingExpired {
		return fmt.Errorf("only expired orders can be reopened; current status=%s", lockedOrder.Status)
	}

	// Check if order has an associated offer
	if lockedOrder.OfferID == nil {
		return fmt.Errorf("order has no associated offer")
	}

	// Get the offer and check if it's still available
	offer, err := s.offerRepo.GetOfferByIDForUpdate(ctx, *lockedOrder.OfferID, tx)
	if err != nil {
		return fmt.Errorf("failed to fetch offer: %w", err)
	}

	if offer.Status != constants.TradingConfirmed {
		return fmt.Errorf("this offer is no longer available (status: %s). Please find another offer", offer.Status)
	}

	// Check if offer has enough available quantity
	if offer.AvailableAmount.Compare(lockedOrder.OrderAmount) < 0 {
		if offer.AvailableAmount.Sign() == 0 {
			return fmt.Errorf("this offer has been completely sold out. Please find another offer")
		}
		return fmt.Errorf("this offer only has %s available, but your order needs %s. Please create a new order with a smaller amount or find another offer",
			offer.AvailableAmount.String(), lockedOrder.OrderAmount.String())
	}

	// Reserve the quantity again
	if err = s.offerRepo.ReserveQuantity(ctx, *lockedOrder.OfferID, lockedOrder.OrderAmount, tx); err != nil {
		return fmt.Errorf("failed to reserve offer quantity: %w", err)
	}

	// Calculate new expiration time
	newExpiresAt := time.Now().UTC().Add(time.Duration(constants.OrderExpirationDuration) * time.Hour)

	// Restore status to what it was before expiration (OPEN or PENDING)
	restoredStatus := constants.TradingOpen // default to OPEN
	if lockedOrder.PreviousStatus != nil && *lockedOrder.PreviousStatus != "" {
		restoredStatus = *lockedOrder.PreviousStatus
	}
	// The deposit of an OPEN order on a BUY offer was refunded on expiry, so it must be made again
	if offer.Side == models.OfferSideBuy && restoredStatus == constants.TradingOpen {
		restoredStatus = constants.TradingWaiting
	}

	// Update order status back to previous status with new expiration time
	if err = s.repo.UpdateOrderStatusAndExpiration(ctx, orderID, restoredStatus, &newExpiresAt, tx); err != nil {
		return fmt.Errorf("failed to update order status: %w", err)
	}

	if err = tx.Commit(); err != nil {
		return err
	}

	logger.Info().Int64("order_id", orderID).Msg("Order reopened successfully")

	// Send socket event to notify about order reopen
	go SendSocketEvent(constants.OFFER_ROOM, constants.OFFER_LIST_REFRESH, map[string]any{
		"action":   "order_reopened",
		"order_id": orderID,
	})

	return nil
}
