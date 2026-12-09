package handlers

import (
	"database/sql"
	"dong-service/constants"
	"dong-service/logger"
	"dong-service/models"
	"dong-service/services"
	"dong-service/types"
	"dong-service/utils"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
)

type OrderHandler struct {
	orderService services.IOrderService
	offerService services.IOfferService
}

func NewOrderHandler(orderService services.IOrderService, offerService services.IOfferService) *OrderHandler {
	return &OrderHandler{orderService: orderService, offerService: offerService}
}

// CreateOrder godoc
// @Summary Create an order against an offer
// @Description Create an order under an offer (offers can have multiple orders)
// @Tags orders
// @Accept json
// @Produce json
// @Param id path int true "Offer ID"
// @Param order body models.CreateOrderRequest true "Create Order"
// @Success 201 {object} models.Response{data=models.Order}
// @Failure 400 {object} models.Response
// @Failure 500 {object} models.Response
// @Security BearerAuth
// @Router /api/v1/offers/{id}/orders [post]
func (h *OrderHandler) CreateOrder(c *gin.Context) {
	walletAddr, _ := utils.GetAddressFromContext(c)

	id, err := utils.ParseInt64Param(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(http.StatusBadRequest, "invalid offer id"))
		return
	}

	offer, err := h.offerService.GetOfferByID(c.Request.Context(), id)
	if err != nil {
		if err == sql.ErrNoRows {
			c.JSON(http.StatusNotFound, models.ErrorResponse(http.StatusNotFound, "offer not found"))
			return
		}
		c.JSON(http.StatusInternalServerError, models.ErrorResponse(http.StatusInternalServerError, "failed to fetch offer: "+err.Error()))
		return
	}
	if offer.Status != constants.TradingConfirmed {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(http.StatusBadRequest, "offer is not ready to accept orders"))
		return
	}

	var req models.CreateOrderRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		logger.Error().Err(err).Msg("invalid create order request")
		c.JSON(http.StatusBadRequest, models.ErrorResponse(http.StatusBadRequest, "Invalid request: "+err.Error()))
		return
	}

	// Validate request
	amount := types.NewBigIntString(req.Amount).Multiply(constants.TokenMultiplierBigIntString)
	if amount.Sign() < 0 {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(http.StatusBadRequest, "amount must be non-negative"))
		return
	}
	if offer.Limit != nil {
		if amount.Compare(offer.Limit.Min) < 0 {
			c.JSON(http.StatusBadRequest, models.ErrorResponse(http.StatusBadRequest, "order amount is below minimum limit"))
			return
		}
		if amount.Compare(offer.Limit.Max) > 0 {
			c.JSON(http.StatusBadRequest, models.ErrorResponse(http.StatusBadRequest, "order amount exceeds maximum limit"))
			return
		}
	}
	if req.PayableAmount != nil && *req.PayableAmount < 0 {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(http.StatusBadRequest, "payable amount must be non-negative"))
		return
	}

	userID, err := utils.GetUserIDStringFromContext(c)
	if err != nil {
		c.JSON(http.StatusUnauthorized, models.ErrorResponse(http.StatusUnauthorized, "authentication required"))
		return
	}

	order, _, err := h.orderService.CreateOrder(c.Request.Context(), id, &req, walletAddr, userID)
	if err != nil {
		logger.Error().Err(err).Msg("failed to create order")

		if errors.Is(err, constants.ErrUserOrderLimitExceeded) {
			c.JSON(http.StatusBadRequest, models.ErrorResponse(http.StatusBadRequest, "Failed to create order: "+err.Error()))
			return
		}

		c.JSON(http.StatusInternalServerError, models.ErrorResponse(http.StatusInternalServerError, "Failed to create order: "+err.Error()))
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"success": true,
		"message": "Order created",
		"order":   order,
	})
}

// ListOrdersForOffer godoc
// @Summary List orders for an offer
// @Description List all orders created against an offer
// @Tags orders
// @Accept json
// @Produce json
// @Param id path int true "Offer ID"
// @Param page query int false "page"
// @Param limit query int false "limit"
// @Success 200 {object} models.Response{data=[]models.Order}
// @Failure 400 {object} models.Response
// @Failure 500 {object} models.Response
// @Router /api/v1/offers/{id}/orders [get]
func (h *OrderHandler) ListOrdersForOffer(c *gin.Context) {
	id, err := utils.ParseInt64Param(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(http.StatusBadRequest, "invalid offer id"))
		return
	}

	pg := utils.GetPaginationParams(c)
	pagination := map[string]any{"order_by": pg.OrderBy, "order": pg.Order, "limit": pg.Limit, "offset": pg.Offset}

	orders, total, err := h.orderService.ListOrdersByOffer(c.Request.Context(), id, pagination)
	if err != nil {
		c.JSON(http.StatusInternalServerError, models.ErrorResponse(http.StatusInternalServerError, "failed to list orders: "+err.Error()))
		return
	}

	var totalPage int64
	if pg.Limit > 0 {
		totalPage = (total + int64(pg.Limit)) / int64(pg.Limit)
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Orders retrieved",
		"data":    orders,
		"meta": gin.H{
			"page":        pg.Page,
			"limit":       pg.Limit,
			"total_items": total,
			"total_pages": totalPage,
		},
	})
}

// GetOrderDetail godoc
// @Summary Get order detail
// @Description Fetch order details by id. Only the buyer or the seller of the order can view it.
// @Tags orders
// @Accept json
// @Produce json
// @Param id path int true "Order ID"
// @Success 200 {object} models.Response{data=models.Order}
// @Failure 400 {object} models.Response
// @Failure 401 {object} models.Response
// @Failure 403 {object} models.Response
// @Failure 404 {object} models.Response
// @Failure 500 {object} models.Response
// @Security BearerAuth
// @Router /api/v1/orders/{id} [get]
func (h *OrderHandler) GetOrderDetail(c *gin.Context) {
	orderID, err := utils.ParseInt64Param(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(http.StatusBadRequest, "invalid order id"))
		return
	}

	walletAddress, ok := utils.GetAddressFromContext(c)
	if !ok || walletAddress == "" {
		c.JSON(http.StatusUnauthorized, models.ErrorResponse(http.StatusUnauthorized, "authentication required"))
		return
	}

	o, err := h.orderService.GetOrderByID(c.Request.Context(), orderID)
	if err != nil {
		if err == sql.ErrNoRows {
			c.JSON(http.StatusNotFound, models.ErrorResponse(http.StatusNotFound, "order not found"))
			return
		}
		c.JSON(http.StatusInternalServerError, models.ErrorResponse(http.StatusInternalServerError, "failed to fetch order: "+err.Error()))
		return
	}

	if !o.IsParticipant(walletAddress) {
		c.JSON(http.StatusForbidden, models.ErrorResponse(http.StatusForbidden, "you are not the buyer or seller of this order"))
		return
	}

	c.JSON(http.StatusOK, models.SuccessResponse(o))
}

// GetMyOrders godoc
// @Summary Get my orders
// @Description Get all orders for the authenticated user's wallet address
// @Tags orders
// @Accept json
// @Produce json
// @Param page query int false "page"
// @Param limit query int false "limit"
// @Success 200 {object} models.Response{data=[]models.Order}
// @Failure 500 {object} models.Response
// @Security BearerAuth
// @Router /api/v1/orders/me [get]
func (h *OrderHandler) GetMyOrders(c *gin.Context) {
	walletAddress, _ := utils.GetAddressFromContext(c)

	pg := utils.GetPaginationParams(c)
	pagination := map[string]any{"limit": pg.Limit, "offset": pg.Offset}

	orders, total, err := h.orderService.GetOrdersByWalletAddress(c.Request.Context(), walletAddress, pagination)
	if err != nil {
		c.JSON(http.StatusInternalServerError, models.ErrorResponse(http.StatusInternalServerError, "failed to list orders: "+err.Error()))
		return
	}

	var totalPage int64
	if pg.Limit > 0 {
		totalPage = (total + int64(pg.Limit)) / int64(pg.Limit)
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Orders retrieved",
		"data":    orders,
		"meta": gin.H{
			"page":        pg.Page,
			"limit":       pg.Limit,
			"total_items": total,
			"total_pages": totalPage,
		},
	})
}

// ConfirmOrder godoc
// @Summary Confirm order (mark PENDING -> CONFIRMED when funds received)
// @Description Confirm an order and write CREATED_CONFIRMED or CANCELED history accordingly
// @Tags orders
// @Accept json
// @Produce json
// @Param id path int true "Order ID"
// @Param body body object false "optional payload: {execution_price, source, metadata}"
// @Success 200 {object} models.Response
// @Failure 400 {object} models.Response
// @Failure 404 {object} models.Response
// @Failure 500 {object} models.Response
// @Security BearerAuth
// @Router /api/v1/orders/{id}/confirm [post]
func (h *OrderHandler) ConfirmOrder(c *gin.Context) {
	idStr := c.Param("id")
	if idStr == "" {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(http.StatusBadRequest, "Missing order id"))
		return
	}

	walletAddress, _ := utils.GetAddressFromContext(c)

	var body struct {
		ExecutionPrice *string `json:"execution_price,omitempty"`
		Source         *string `json:"source,omitempty"`
	}
	_ = c.ShouldBindJSON(&body)

	// Validate request
	var executionPrice *float64
	if body.ExecutionPrice != nil && *body.ExecutionPrice != "" {
		if r, parseErr := strconv.ParseFloat(*body.ExecutionPrice, 64); parseErr == nil {
			executionPrice = &r
		}
	}
	if executionPrice != nil && *executionPrice < 0 {
		logger.Error().Msg("invalid confirm order request: execution price must be non-negative")
		c.JSON(http.StatusBadRequest, models.ErrorResponse(http.StatusBadRequest, "Invalid request: execution price must be non-negative"))
		return
	}

	orderID, err := utils.ParseInt64Param(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(http.StatusBadRequest, "invalid order id"))
		return
	}

	order, err := h.orderService.GetOrderByID(c.Request.Context(), orderID)
	if err != nil {
		c.JSON(http.StatusNotFound, models.ErrorResponse(http.StatusNotFound, "order not found"))
		return
	}

	now := time.Now().UTC()
	var expired bool
	if order.ExpiresAt != nil {
		expired = now.After(*order.ExpiresAt)
	}

	if expired {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(http.StatusBadRequest, "order has expired"))
		return
	}

	// Load offer to determine seller
	var offer *models.Offer
	if order.OfferID != nil {
		offer, err = h.offerService.GetOfferByID(c.Request.Context(), *order.OfferID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, models.ErrorResponse(http.StatusInternalServerError, "failed to fetch offer"))
			return
		}
	}

	isOfferCreator := offer != nil && walletAddress == *offer.OfferCreatorWalletAddress
	isOrderCreator := order != nil && walletAddress == *order.OrderCreatorWalletAddress

	if !isOfferCreator && !isOrderCreator {
		c.JSON(http.StatusForbidden, models.ErrorResponse(http.StatusForbidden, "caller is neither buyer nor seller"))
		return
	}

	var isBuyerRole bool
	if offer.Side == models.OfferSideBuy {
		// BUY Offer: Creator is BUYER, Responder (Order Creator) is SELLER
		isBuyerRole = isOfferCreator
	} else {
		// SELL Offer: Creator is SELLER, Responder (Order Creator) is BUYER
		isBuyerRole = isOrderCreator
	}

	if isBuyerRole {
		if err := h.orderService.ConfirmOrderAsBuyer(c.Request.Context(), orderID, order); err != nil {
			c.JSON(http.StatusInternalServerError, models.ErrorResponse(http.StatusInternalServerError, "failed to confirm order: "+err.Error()))
			return
		}
	} else {
		if err := h.orderService.ConfirmOrderAsSeller(c.Request.Context(), orderID, order, offer); err != nil {
			c.JSON(http.StatusInternalServerError, models.ErrorResponse(http.StatusInternalServerError, "failed to confirm order: "+err.Error()))
			return
		}
	}

	c.JSON(http.StatusOK, models.SuccessResponseWithMessage("Order confirmed", nil))
}

// ReopenOrder godoc
// @Summary Reopen an expired order
// @Description Reopen an expired order, reserve quantity from offer again, and set new expiration time
// @Tags orders
// @Accept json
// @Produce json
// @Param id path int true "Order ID"
// @Success 200 {object} models.Response
// @Failure 400 {object} models.Response
// @Failure 403 {object} models.Response
// @Failure 404 {object} models.Response
// @Failure 500 {object} models.Response
// @Security BearerAuth
// @Router /api/v1/orders/{id}/reopen [post]
func (h *OrderHandler) ReopenOrder(c *gin.Context) {
	orderID, err := utils.ParseInt64Param(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(http.StatusBadRequest, "invalid order id"))
		return
	}

	walletAddress, _ := utils.GetAddressFromContext(c)

	order, err := h.orderService.GetOrderByID(c.Request.Context(), orderID)
	if err != nil {
		if err == sql.ErrNoRows {
			c.JSON(http.StatusNotFound, models.ErrorResponse(http.StatusNotFound, "order not found"))
			return
		}
		c.JSON(http.StatusInternalServerError, models.ErrorResponse(http.StatusInternalServerError, "failed to fetch order: "+err.Error()))
		return
	}

	// Only the buyer can reopen their own order
	isBuyer := order.OrderCreatorWalletAddress != nil && walletAddress == *order.OrderCreatorWalletAddress
	if !isBuyer {
		c.JSON(http.StatusForbidden, models.ErrorResponse(http.StatusForbidden, "only the buyer can reopen this order"))
		return
	}

	if err := h.orderService.ReopenOrder(c.Request.Context(), orderID); err != nil {
		logger.Error().Err(err).Int64("order_id", orderID).Msg("failed to reopen order")
		c.JSON(http.StatusBadRequest, models.ErrorResponse(http.StatusBadRequest, "failed to reopen order: "+err.Error()))
		return
	}

	c.JSON(http.StatusOK, models.SuccessResponseWithMessage("Order reopened successfully", nil))
}
