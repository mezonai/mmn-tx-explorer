package models

import (
	"dong-service/types"
	"time"
)

type OrderStatus string

const (
	OrderStatusPending   OrderStatus = "PENDING"
	OrderStatusConfirmed OrderStatus = "CONFIRMED"
	OrderStatusOpen      OrderStatus = "OPEN"
	OrderStatusCanceled  OrderStatus = "CANCELED" // Manual cancellation by user (currently not used)
	OrderStatusExpired   OrderStatus = "EXPIRED"  // Automatic expiration by cron job
	OrderStatusFailed    OrderStatus = "FAILED"   // Blockchain transaction failed
	OrderStatusCompleted OrderStatus = "COMPLETED"
)

type Order struct {
	OrderID                   int64              `json:"order_id" db:"order_id"`
	OfferID                   *int64             `json:"offer_id,omitempty" db:"offer_id"`
	OrderCreatorWalletAddress *string            `json:"order_creator_wallet_address,omitempty" db:"order_creator_wallet_address"`
	OrderCreatorUserID        string             `json:"order_creator_user_id" db:"order_creator_user_id"`
	OrderAmount               types.BigIntString `json:"amount" db:"order_amount"`
	PayableAmount             types.BigIntString `json:"payable_amount" db:"payable_amount"`
	TransactionHash           *string            `json:"transaction_hash,omitempty" db:"transaction_hash"`
	Status                    string             `json:"status" db:"status"`
	PreviousStatus            *string            `json:"previous_status,omitempty" db:"previous_status"`
	TransferCode              *string            `json:"transfer_code,omitempty" db:"transfer_code"`
	ExpiresAt                 *time.Time         `json:"expires_at,omitempty" db:"expires_at"`
	PaymentInfoID             *int64             `json:"payment_info_id,omitempty" db:"payment_info_id"`
	InDispute                 bool               `json:"in_dispute" db:"in_dispute"`
	CreatedAt                 time.Time          `json:"created_at" db:"created_at"`
	UpdatedAt                 time.Time          `json:"updated_at" db:"updated_at"`
	PaymentInfo               *UserPaymentInfo   `json:"payment_info,omitempty" db:"-"`
	OfferCreatorWalletAddress *string            `json:"offer_creator_wallet_address,omitempty" db:"-"`
	OfferCreatorUserID        string             `json:"offer_creator_user_id,omitempty" db:"-"`
	PriceRate                 *float64           `json:"price_rate,omitempty" db:"-"`
	OfferSide                 *OfferSide         `json:"side,omitempty" db:"-"`
}

// IsParticipant reports whether walletAddress is one of the two trading parties
// of the order: the order creator or the creator of the offer it was placed on.
// OfferCreatorWalletAddress must be populated (see OrderService.GetOrderByID).
func (o *Order) IsParticipant(walletAddress string) bool {
	if o == nil || walletAddress == "" {
		return false
	}
	if o.OrderCreatorWalletAddress != nil && *o.OrderCreatorWalletAddress == walletAddress {
		return true
	}
	return o.OfferCreatorWalletAddress != nil && *o.OfferCreatorWalletAddress == walletAddress
}

type CreateOrderRequest struct {
	Amount        int64  `json:"amount" binding:"required"`
	PayableAmount *int64 `json:"payable_amount,omitempty"`
	PaymentInfoID *int64 `json:"payment_info_id,omitempty"`
}
