package handler

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/santialemarino/coti/apps/api/internal/delivery/http/dto"
	"github.com/santialemarino/coti/apps/api/internal/domain"
)

// ManualRFQService is the request-to-quote surface the manual entry handler needs.
type ManualRFQService interface {
	SetFailedArchived(context.Context, domain.Tenant, uuid.UUID, bool) error
	DismissNameSuggestion(ctx context.Context, tenant domain.Tenant, rfqID uuid.UUID) error
	SplitAppended(ctx context.Context, tenant domain.Tenant, rfqID uuid.UUID) (*domain.RFQ, error)
	ConfirmSuggested(ctx context.Context, tenant domain.Tenant, quoteID uuid.UUID, itemIDs []uuid.UUID, projection ...*domain.QuoteEditSnapshot) ([]uuid.UUID, error)
	MarkContacted(ctx context.Context, tenant domain.Tenant, quoteID uuid.UUID) error
	List(ctx context.Context, tenant domain.Tenant, includeArchived bool) ([]domain.RfqListItem, error)
	CreateManual(ctx context.Context, tenant domain.Tenant, in domain.NewRfq) (*domain.RfqCreation, error)
	GetDetail(ctx context.Context, tenant domain.Tenant, rfqID uuid.UUID) (*domain.RfqDetail, error)
	UpdateItem(ctx context.Context, tenant domain.Tenant, quoteID, itemID uuid.UUID, in domain.QuoteItemUpdate, projection ...*domain.QuoteEditSnapshot) (*domain.QuoteItem, error)
	DeleteItem(ctx context.Context, tenant domain.Tenant, quoteID, itemID uuid.UUID, projection ...*domain.QuoteEditSnapshot) error
	AddItem(ctx context.Context, tenant domain.Tenant, quoteID uuid.UUID, in domain.QuoteItemCreate, projection ...*domain.QuoteEditSnapshot) (*domain.QuoteItem, error)
	AddDiscount(ctx context.Context, tenant domain.Tenant, quoteID uuid.UUID, in domain.QuoteDiscountCreate, projection ...*domain.QuoteEditSnapshot) (*domain.QuoteDiscount, error)
	UpdateDiscount(ctx context.Context, tenant domain.Tenant, quoteID, discountID uuid.UUID, in domain.QuoteDiscountUpdate, projection ...*domain.QuoteEditSnapshot) (*domain.QuoteDiscount, error)
	DeleteDiscount(ctx context.Context, tenant domain.Tenant, quoteID, discountID uuid.UUID, projection ...*domain.QuoteEditSnapshot) error
	AssignSeller(ctx context.Context, tenant domain.Tenant, rfqID uuid.UUID) (*domain.Quote, error)
	SetSeller(ctx context.Context, tenant domain.Tenant, rfqID uuid.UUID, sellerID *uuid.UUID) (*domain.Quote, error)
}

// RfqHandler serves manual RFQ intake.
type RfqHandler struct {
	rfqs ManualRFQService
	// highConfidence is the score a MATCHED line clears to read as HIGH.
	highConfidence decimal.Decimal
}

// NewRfqHandler builds an RfqHandler.
func NewRfqHandler(rfqs ManualRFQService, highConfidence decimal.Decimal) *RfqHandler {
	return &RfqHandler{rfqs: rfqs, highConfidence: highConfidence}
}

// List returns the RFQ list for the caller's tenant scope.
//
//	@Summary		List RFQs
//	@Description	Returns the RFQ list scoped to the tenant and, when set, the active branch.
//	@Tags			rfqs
//	@Produce		json
//	@Security		BearerAuth
//	@Param			X-Branch-Id			header		string	false	"Active branch"
//	@Param			include_archived	query		bool	false	"Include archived quotes"
//	@Param			If-None-Match		header		string	false	"The queue validator"
//	@Success		200					{object}	[]dto.RfqListItemResponse
//	@Success		304
//	@Failure		401					{object}	dto.ErrorResponse
//	@Router			/v1/rfqs [get]
func (h *RfqHandler) List(c *gin.Context) {
	tenant, ok := tenantOf(c)
	if !ok {
		return
	}
	// Anything but an explicit "true" leaves archived orders out, so a caller that does not know
	// about the flag keeps the queue it had.
	includeArchived := c.Query("include_archived") == "true"
	items, err := h.rfqs.List(c.Request.Context(), tenant, includeArchived)
	if err != nil {
		Respond(c, err)
		return
	}
	resp := make([]dto.RfqListItemResponse, len(items))
	for i, item := range items {
		resp[i] = toListItemResponse(item)
	}
	body, err := json.Marshal(resp)
	if err != nil {
		Respond(c, err)
		return
	}
	digest := sha256.Sum256(body)
	tag := fmt.Sprintf("W/\"%x\"", digest[:16])
	c.Header("ETag", tag)
	c.Header("Cache-Control", "private, no-store")
	if queueTagMatches(c.Request.Header.Values("If-None-Match"), tag) {
		c.Status(http.StatusNotModified)
		return
	}
	c.Data(http.StatusOK, "application/json; charset=utf-8", body)
}

func queueTagMatches(values []string, tag string) bool {
	tag = strings.TrimPrefix(tag, "W/")
	for _, value := range values {
		for _, candidate := range strings.Split(value, ",") {
			candidate = strings.TrimSpace(candidate)
			if candidate == "*" || strings.TrimPrefix(candidate, "W/") == tag {
				return true
			}
		}
	}
	return false
}

// Create records a manual RFQ.
//
//	@Summary		Create a manual RFQ
//	@Description	Records a counter or phone order and, when requested, archives the failed order it replaces.
//	@Tags			rfqs
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			X-Branch-Id	header		string				true	"Active branch"
//	@Param			request		body		dto.CreateRfqRequest	true	"Manual RFQ"
//	@Success		201			{object}	dto.CreateRfqResponse
//	@Failure		400			{object}	dto.ErrorResponse
//	@Failure		401			{object}	dto.ErrorResponse
//	@Failure		404			{object}	dto.ErrorResponse
//	@Failure		409			{object}	dto.ErrorResponse
//	@Failure		422			{object}	dto.ErrorResponse
//	@Router			/v1/rfqs [post]
func (h *RfqHandler) Create(c *gin.Context) {
	tenant, ok := tenantOf(c)
	if !ok {
		return
	}
	var body dto.CreateRfqRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		RespondBindError(c, err)
		return
	}

	in := domain.NewRfq{
		ReplacesFailedRFQID: body.ReplacesFailedRFQID,
		RawText:             body.RawText,
		WorkType:            body.WorkType,
		ClientLabel:         body.ClientLabel,
		SellerID:            body.SellerID,
		Items:               make([]domain.NewRfqItem, 0, len(body.Items)),
	}
	for _, item := range body.Items {
		quantity, err := decimal.NewFromString(item.Quantity)
		if err != nil {
			RespondBindError(c, fmt.Errorf("quantity is not a decimal: %w", err))
			return
		}
		in.Items = append(in.Items, domain.NewRfqItem{
			ProductID:            item.ProductID,
			RequestedDescription: item.RequestedDescription,
			Quantity:             quantity,
			Unit:                 item.Unit,
		})
	}

	creation, err := h.rfqs.CreateManual(c.Request.Context(), tenant, in)
	if err != nil {
		Respond(c, err)
		return
	}
	c.JSON(http.StatusCreated, dto.CreateRfqResponse{
		Rfq:   toRfqResponse(creation.Rfq),
		Quote: toQuoteResponse(creation.Quote),
	})
}

// AssignAsSelf claims an unassigned order for the caller. Seller-only, atomic on the quote:
// a racing peer answers 409 instead of both taking the order.
//
//	@Summary		Assign an RFQ to yourself
//	@Description	Claims an unassigned order in the seller's branch. Self-assignment only; admins see the whole account and cannot draw from the unclaimed pool.
//	@Tags			rfqs
//	@Produce		json
//	@Security		BearerAuth
//	@Param			rfqId	path	string	true	"RFQ id"
//	@Success		200		{object}	dto.QuoteResponse
//	@Failure		401		{object}	dto.ErrorResponse
//	@Failure		403		{object}	dto.ErrorResponse
//	@Failure		404		{object}	dto.ErrorResponse
//	@Failure		409		{object}	dto.ErrorResponse
//	@Router			/v1/rfqs/{rfqId}/assign [post]
func (h *RfqHandler) AssignAsSelf(c *gin.Context) {
	tenant, ok := tenantOf(c)
	if !ok {
		return
	}
	rfqID, ok := pathUUID(c, "rfqId")
	if !ok {
		return
	}

	// Attempt assignment using the manual RFQ service.
	// Note: ManualRFQService may not have AssignSeller; if unavailable, falls back to not-found.
	quote, err := h.rfqs.AssignSeller(c.Request.Context(), tenant, rfqID)
	if err != nil {
		Respond(c, err)
		return
	}

	c.JSON(http.StatusOK, toQuoteResponse(*quote))
}

// SetSeller overwrites an order's owner for an admin. The body names the seller to assign —
// the caller's own id for self — or a null seller_id to leave the order unassigned. A named
// seller who does not serve the order's own branch answers 422; the route is admin-only.
//
//	@Summary		Set an RFQ's seller
//	@Description	Assigns, reassigns or clears the seller on an order. Admin-only. A null seller_id clears the assignment; a non-null id must be the admin themself or a seller who serves the order's branch.
//	@Tags			rfqs
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			rfqId		path		string					true	"RFQ id"
//	@Param			body		body		dto.AssignSellerRequest	true	"Seller to assign, or null to clear"
//	@Success		200			{object}	dto.QuoteResponse
//	@Failure		400			{object}	dto.ErrorResponse
//	@Failure		401			{object}	dto.ErrorResponse
//	@Failure		403			{object}	dto.ErrorResponse
//	@Failure		404			{object}	dto.ErrorResponse
//	@Failure		422			{object}	dto.ErrorResponse
//	@Router			/v1/rfqs/{rfqId}/seller [put]
func (h *RfqHandler) SetSeller(c *gin.Context) {
	tenant, ok := tenantOf(c)
	if !ok {
		return
	}
	rfqID, ok := pathUUID(c, "rfqId")
	if !ok {
		return
	}
	var body dto.AssignSellerRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		RespondBindError(c, err)
		return
	}

	quote, err := h.rfqs.SetSeller(c.Request.Context(), tenant, rfqID, body.SellerID)
	if err != nil {
		Respond(c, err)
		return
	}

	c.JSON(http.StatusOK, toQuoteResponse(*quote))
}

// Get returns the full detail of one RFQ.
//
//	@Summary		Get RFQ detail
//	@Description	Returns the RFQ header, associated quote, version, items, and alternatives.
//	@Tags			rfqs
//	@Produce		json
//	@Security		BearerAuth
//	@Param			rfqId	path	string	true	"RFQ id"
//	@Success		200		{object}	dto.RfqDetailResponse
//	@Failure		401		{object}	dto.ErrorResponse
//	@Failure		404		{object}	dto.ErrorResponse
//	@Router			/v1/rfqs/{rfqId} [get]
func (h *RfqHandler) Get(c *gin.Context) {
	tenant, ok := tenantOf(c)
	if !ok {
		return
	}
	rfqID, ok := pathUUID(c, "rfqId")
	if !ok {
		return
	}

	detail, err := h.rfqs.GetDetail(c.Request.Context(), tenant, rfqID)
	if err != nil {
		Respond(c, err)
		return
	}

	resp := toRfqDetailResponse(*detail, h.highConfidence)
	c.JSON(http.StatusOK, resp)
}

// UpdateItem patches a draft quote item.
//
//	@Summary		Update a quote item
//	@Description	Patches a mutable field on a draft quote item.
//	@Tags			rfqs
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			X-Branch-Id	header		string						true	"Active branch"
//	@Param			rfqId		path		string						true	"RFQ id"
//	@Param			quoteId		path		string						true	"Quote id"
//	@Param			itemId		path		string						true	"Item id"
//	@Param			body		body		dto.UpdateQuoteItemRequest	true	"Fields to patch"
//	@Success		200			{object}	dto.QuoteItemEditResponse
//	@Failure		400			{object}	dto.ErrorResponse
//	@Failure		401			{object}	dto.ErrorResponse
//	@Failure		404			{object}	dto.ErrorResponse
//	@Failure		409			{object}	dto.ErrorResponse
//	@Router			/v1/quotes/{quoteId}/items/{itemId} [patch]
func (h *RfqHandler) UpdateItem(c *gin.Context) {
	tenant, ok := tenantOf(c)
	if !ok {
		return
	}
	quoteID, ok := pathUUID(c, "quoteId")
	if !ok {
		return
	}
	itemID, ok := pathUUID(c, "itemId")
	if !ok {
		return
	}

	var req dto.UpdateQuoteItemRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondBindError(c, err)
		return
	}

	in := domain.QuoteItemUpdate{
		ProductID:            req.ProductID,
		RequestedDescription: req.RequestedDescription,
		Unit:                 req.Unit,
		ConfirmMatch:         req.ConfirmMatch,
	}
	if req.Quantity != nil {
		qty, qtyErr := decimalFromString(*req.Quantity)
		if qtyErr != nil {
			Respond(c, fmt.Errorf("%w: quantity must be a valid decimal", domain.ErrInvalidInput))
			return
		}
		in.Quantity = &qty
	}
	if req.UnitPriceSnapshot != nil {
		price, priceErr := decimalFromString(*req.UnitPriceSnapshot)
		if priceErr != nil {
			Respond(c, fmt.Errorf("%w: unit_price_snapshot must be a valid decimal",
				domain.ErrInvalidInput))
			return
		}
		in.UnitPriceSnapshot = &price
	}

	var snapshot domain.QuoteEditSnapshot
	item, err := h.rfqs.UpdateItem(c.Request.Context(), tenant, quoteID, itemID, in, &snapshot)
	if err != nil {
		Respond(c, err)
		return
	}

	resp := toQuoteItemResponse(*item, nil, nil, h.highConfidence)
	c.JSON(http.StatusOK, dto.QuoteItemEditResponse{QuoteItemResponse: resp, QuoteEditResponse: h.toQuoteEditResponse(snapshot)})
}

// DeleteItem removes a draft quote item.
//
//	@Summary		Delete a quote item
//	@Description	Removes a line from a draft quote version.
//	@Tags			rfqs
//	@Produce		json
//	@Security		BearerAuth
//	@Param			X-Branch-Id	header	string	true	"Active branch"
//	@Param			rfqId		path	string	true	"RFQ id"
//	@Param			quoteId		path	string	true	"Quote id"
//	@Param			itemId		path	string	true	"Item id"
//	@Success		200			{object}	dto.QuoteDeleteEditResponse
//	@Failure		401			{object}	dto.ErrorResponse
//	@Failure		404			{object}	dto.ErrorResponse
//	@Failure		409			{object}	dto.ErrorResponse
//	@Router			/v1/quotes/{quoteId}/items/{itemId} [delete]
func (h *RfqHandler) DeleteItem(c *gin.Context) {
	tenant, ok := tenantOf(c)
	if !ok {
		return
	}
	quoteID, ok := pathUUID(c, "quoteId")
	if !ok {
		return
	}
	itemID, ok := pathUUID(c, "itemId")
	if !ok {
		return
	}

	var snapshot domain.QuoteEditSnapshot
	if err := h.rfqs.DeleteItem(c.Request.Context(), tenant, quoteID, itemID, &snapshot); err != nil {
		Respond(c, err)
		return
	}

	c.JSON(http.StatusOK, dto.QuoteDeleteEditResponse{OK: true, QuoteEditResponse: h.toQuoteEditResponse(snapshot)})
}

// AddItem appends one material line to a draft quote version.
//
//	@Summary		Add a quote item
//	@Description	Appends a new material line to a draft quote version.
//	@Tags			rfqs
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			X-Branch-Id	header		string						true	"Active branch"
//	@Param			rfqId		path		string						true	"RFQ id"
//	@Param			quoteId		path		string						true	"Quote id"
//	@Param			body		body		dto.AddQuoteItemRequest		true	"New item data"
//	@Success		201			{object}	dto.QuoteItemEditResponse
//	@Failure		400			{object}	dto.ErrorResponse
//	@Failure		401			{object}	dto.ErrorResponse
//	@Failure		404			{object}	dto.ErrorResponse
//	@Failure		409			{object}	dto.ErrorResponse
//	@Router			/v1/quotes/{quoteId}/items [post]
func (h *RfqHandler) AddItem(c *gin.Context) {
	tenant, ok := tenantOf(c)
	if !ok {
		return
	}
	quoteID, ok := pathUUID(c, "quoteId")
	if !ok {
		return
	}

	var req dto.AddQuoteItemRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondBindError(c, err)
		return
	}

	quantity, err := decimalFromString(req.Quantity)
	if err != nil {
		Respond(c, fmt.Errorf("%w: quantity must be a valid decimal", domain.ErrInvalidInput))
		return
	}

	in := domain.QuoteItemCreate{
		ProductID:            req.ProductID,
		RequestedDescription: req.RequestedDescription,
		Quantity:             quantity,
		Unit:                 req.Unit,
	}

	var snapshot domain.QuoteEditSnapshot
	item, err := h.rfqs.AddItem(c.Request.Context(), tenant, quoteID, in, &snapshot)
	if err != nil {
		Respond(c, err)
		return
	}

	c.JSON(http.StatusCreated, dto.QuoteItemEditResponse{QuoteItemResponse: toQuoteItemResponse(*item, nil, nil, h.highConfidence), QuoteEditResponse: h.toQuoteEditResponse(snapshot)})
}

// AddDiscount applies a seller-typed discount to the quote's current version.
//
//	@Summary		Add a discount
//	@Description	Applies a seller-typed discount — fixed amount or percentage, scoped to the total, one item, or a set — and recomputes the total.
//	@Tags			rfqs
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			X-Branch-Id	header		string						true	"Active branch"
//	@Param			quoteId		path		string						true	"Quote id"
//	@Param			body		body		dto.CreateDiscountRequest	true	"New discount data"
//	@Success		201			{object}	dto.QuoteDiscountEditResponse
//	@Failure		400			{object}	dto.ErrorResponse
//	@Failure		401			{object}	dto.ErrorResponse
//	@Failure		404			{object}	dto.ErrorResponse
//	@Failure		409			{object}	dto.ErrorResponse
//	@Router			/v1/quotes/{quoteId}/discounts [post]
func (h *RfqHandler) AddDiscount(c *gin.Context) {
	tenant, ok := tenantOf(c)
	if !ok {
		return
	}
	quoteID, ok := pathUUID(c, "quoteId")
	if !ok {
		return
	}

	var req dto.CreateDiscountRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondBindError(c, err)
		return
	}

	value, err := decimalFromString(req.Value)
	if err != nil {
		Respond(c, fmt.Errorf("%w: value must be a valid decimal", domain.ErrInvalidInput))
		return
	}
	itemIDs, err := parseUUIDList(req.ItemIDs)
	if err != nil {
		Respond(c, fmt.Errorf("%w: item_ids must contain valid UUIDs", domain.ErrInvalidInput))
		return
	}

	var snapshot domain.QuoteEditSnapshot
	discount, err := h.rfqs.AddDiscount(c.Request.Context(), tenant, quoteID,
		domain.QuoteDiscountCreate{
			Description: req.Description,
			ActionType:  domain.PromotionActionType(req.ActionType),
			Value:       value,
			Scope:       domain.DiscountScope(req.Scope),
			ItemIDs:     itemIDs,
		}, &snapshot)
	if err != nil {
		Respond(c, err)
		return
	}

	c.JSON(http.StatusCreated, dto.QuoteDiscountEditResponse{QuoteDiscountResponse: toQuoteDiscountResponse(*discount), QuoteEditResponse: h.toQuoteEditResponse(snapshot)})
}

// UpdateDiscount patches a quote discount.
//
//	@Summary		Update a discount
//	@Description	Patches a discount's rule (value, action type, scope, covered items), description, or suppressed flag.
//	@Tags			rfqs
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			X-Branch-Id	header		string						true	"Active branch"
//	@Param			quoteId		path		string						true	"Quote id"
//	@Param			discountId	path		string						true	"Discount id"
//	@Param			body		body		dto.UpdateDiscountRequest	true	"Fields to patch"
//	@Success		200			{object}	dto.QuoteDiscountEditResponse
//	@Failure		400			{object}	dto.ErrorResponse
//	@Failure		401			{object}	dto.ErrorResponse
//	@Failure		404			{object}	dto.ErrorResponse
//	@Failure		409			{object}	dto.ErrorResponse
//	@Router			/v1/quotes/{quoteId}/discounts/{discountId} [patch]
func (h *RfqHandler) UpdateDiscount(c *gin.Context) {
	tenant, ok := tenantOf(c)
	if !ok {
		return
	}
	quoteID, ok := pathUUID(c, "quoteId")
	if !ok {
		return
	}
	discountID, ok := pathUUID(c, "discountId")
	if !ok {
		return
	}

	var req dto.UpdateDiscountRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondBindError(c, err)
		return
	}

	in := domain.QuoteDiscountUpdate{
		Description:        req.Description,
		SuppressedBySeller: req.SuppressedBySeller,
	}
	if req.Value != nil {
		value, valueErr := decimalFromString(*req.Value)
		if valueErr != nil {
			Respond(c, fmt.Errorf("%w: value must be a valid decimal", domain.ErrInvalidInput))
			return
		}
		in.Value = &value
	}
	if req.ActionType != nil {
		actionType := domain.PromotionActionType(*req.ActionType)
		in.ActionType = &actionType
	}
	if req.Scope != nil {
		scope := domain.DiscountScope(*req.Scope)
		in.Scope = &scope
	}
	if len(req.ItemIDs) > 0 {
		itemIDs, itemErr := parseUUIDList(req.ItemIDs)
		if itemErr != nil {
			Respond(c, fmt.Errorf("%w: item_ids must contain valid UUIDs", domain.ErrInvalidInput))
			return
		}
		in.ItemIDs = itemIDs
	}

	var snapshot domain.QuoteEditSnapshot
	discount, err := h.rfqs.UpdateDiscount(c.Request.Context(), tenant, quoteID, discountID, in, &snapshot)
	if err != nil {
		Respond(c, err)
		return
	}

	c.JSON(http.StatusOK, dto.QuoteDiscountEditResponse{QuoteDiscountResponse: toQuoteDiscountResponse(*discount), QuoteEditResponse: h.toQuoteEditResponse(snapshot)})
}

// DeleteDiscount removes a seller-typed quote discount.
//
//	@Summary		Delete a discount
//	@Description	Removes one seller-typed discount application and recomputes the total.
//	@Tags			rfqs
//	@Produce		json
//	@Security		BearerAuth
//	@Param			X-Branch-Id	header	string	true	"Active branch"
//	@Param			quoteId		path	string	true	"Quote id"
//	@Param			discountId	path	string	true	"Discount id"
//	@Success		200			{object}	dto.QuoteDeleteEditResponse
//	@Failure		400			{object}	dto.ErrorResponse
//	@Failure		401			{object}	dto.ErrorResponse
//	@Failure		404			{object}	dto.ErrorResponse
//	@Failure		409			{object}	dto.ErrorResponse
//	@Router			/v1/quotes/{quoteId}/discounts/{discountId} [delete]
func (h *RfqHandler) DeleteDiscount(c *gin.Context) {
	tenant, ok := tenantOf(c)
	if !ok {
		return
	}
	quoteID, ok := pathUUID(c, "quoteId")
	if !ok {
		return
	}
	discountID, ok := pathUUID(c, "discountId")
	if !ok {
		return
	}

	var snapshot domain.QuoteEditSnapshot
	if err := h.rfqs.DeleteDiscount(c.Request.Context(), tenant, quoteID, discountID, &snapshot); err != nil {
		Respond(c, err)
		return
	}

	c.JSON(http.StatusOK, dto.QuoteDeleteEditResponse{OK: true, QuoteEditResponse: h.toQuoteEditResponse(snapshot)})
}

func toRfqResponse(r domain.RFQ) dto.RfqResponse {
	return dto.RfqResponse{
		ID:          r.ID,
		BranchID:    r.BranchID,
		ClientLabel: r.ClientLabel,
		ChannelID:   r.ChannelID,
		RawText:     r.RawText,
		Status:      string(r.Status),
		WorkType:    r.WorkType,
		ReceivedAt:  r.ReceivedAt,
		CreatedAt:   r.CreatedAt,
	}
}

func toListItemResponse(item domain.RfqListItem) dto.RfqListItemResponse {
	return dto.RfqListItemResponse{
		Revision:          item.Revision,
		ID:                item.ID,
		ClientID:          item.ClientID,
		Client:            item.ClientLabel,
		CreatedAt:         item.CreatedAt,
		WaitingSince:      item.WaitingSince,
		LastActivityAt:    item.LastActivityAt,
		Stale:             item.Stale,
		Channel:           item.Channel,
		SellerID:          item.SellerID,
		Seller:            item.SellerName,
		BranchID:          item.BranchID,
		Branch:            item.BranchName,
		QuoteID:           item.QuoteID,
		QuoteNumber:       item.QuoteNumber,
		ItemCount:         item.ItemCount,
		ReviewCount:       item.ReviewCount,
		Total:             item.Total,
		Status:            item.Status,
		ArchivedAt:        item.ArchivedAt,
		NeedsFollowup:     item.NeedsFollowup,
		FollowupFlaggedAt: item.FollowupFlaggedAt,
		PaidAt:            item.Closure.PaidAt,
		PaidBy:            item.Closure.PaidBy,
		InvoiceWaivedAt:   item.Closure.InvoiceWaivedAt,
		InvoiceWaivedBy:   item.Closure.InvoiceWaivedBy,
		Invoiced:          item.Closure.Invoiced,
		InvoicePending:    item.Closure.InvoicePending,
		SaleComplete:      item.SaleComplete(),

		AcceptanceUnconfirmed: item.AcceptanceUnconfirmed,
		CustomerReply:         toCustomerReplyResponse(item.CustomerReply),
		UnreadHeldMaterialAt:  item.UnreadHeldMaterialAt,
		ViewedAt:              item.ViewedAt,
		ExpiresAt:             item.ExpiresAt,
		LastDeliveryStatus:    (*string)(item.LastDeliveryStatus),
	}
}

func toCustomerReplyResponse(reply *domain.CustomerReply) *dto.CustomerReplyResponse {
	if reply == nil {
		return nil
	}
	resp := &dto.CustomerReplyResponse{Reason: string(reply.Reason), CreatedAt: reply.CreatedAt}
	if reply.ReplyAcceptance != nil {
		acceptance := string(*reply.ReplyAcceptance)
		resp.ReplyAcceptance = &acceptance
	}
	return resp
}

// RFQService is the RFQ surface the AI pipeline handler needs.
type RFQService interface {
	CreateTextDraft(ctx context.Context, tenant domain.Tenant, in domain.TextRFQDraftInput) (*domain.TextRFQDraft, error)
	CreateFileDraft(ctx context.Context, tenant domain.Tenant, in domain.FileRFQDraftInput) (*domain.TextRFQDraft, error)
	CreateWhatsAppMockDraft(ctx context.Context, tenant domain.Tenant, in domain.WhatsAppMockRFQInput) (*domain.TextRFQDraft, error)
}

// RFQHandler serves AI pipeline RFQ intake endpoints.
type RFQHandler struct {
	rfqs RFQService
	// maxUploadBytes caps the request body, so an oversized file is refused while it is still
	// arriving rather than after it is buffered.
	maxUploadBytes int64
	// highConfidence is the score a MATCHED line clears to read as HIGH.
	highConfidence decimal.Decimal
}

// NewRFQHandler builds an RFQHandler.
func NewRFQHandler(
	rfqs RFQService, maxUploadBytes int64, highConfidence decimal.Decimal,
) *RFQHandler {
	return &RFQHandler{rfqs: rfqs, maxUploadBytes: maxUploadBytes, highConfidence: highConfidence}
}

// CreateTextDraft creates a quote draft from plain RFQ text.
//
//	@Summary		Create an RFQ text draft
//	@Description	Persists the original text before reading it, then returns a quote DRAFT with one line per material, each carrying its catalog match, its confidence, and the candidates a flagged line was decided against.
//	@Tags			rfq
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			X-Branch-Id	header		string							true	"Active branch"
//	@Param			body		body		dto.CreateTextRFQDraftRequest	true	"RFQ text to process"
//	@Success		201			{object}	dto.TextRFQDraftResponse
//	@Failure		400			{object}	dto.ErrorResponse
//	@Failure		401			{object}	dto.ErrorResponse
//	@Failure		422			{object}	dto.ErrorResponse
//	@Failure		429			{object}	dto.RateLimitResponse
//	@Failure		503			{object}	dto.ErrorResponse
//	@Router			/v1/rfqs/text-drafts [post]
func (h *RFQHandler) CreateTextDraft(c *gin.Context) {
	tenant, ok := tenantOf(c)
	if !ok {
		return
	}

	var body dto.CreateTextRFQDraftRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		RespondBindError(c, err)
		return
	}

	draft, err := h.rfqs.CreateTextDraft(c.Request.Context(), tenant, domain.TextRFQDraftInput{
		ChannelID:   body.ChannelID,
		ClientID:    body.ClientID,
		ClientLabel: body.ClientLabel,
		RawText:     body.RawText,
		WorkType:    body.WorkType,
	})
	if err != nil {
		Respond(c, err)
		return
	}
	c.JSON(http.StatusCreated, toTextRFQDraftResponse(*draft, h.highConfidence))
}

// CreateFileDraft creates a quote draft from an order sent as a file.
//
//	@Summary		Create an RFQ draft from a file
//	@Description	Reads an order that arrived as a photo, PDF, spreadsheet, voice note or text file, stores the file against the RFQ, and returns the same seller-reviewable quote DRAFT as the text flow.
//	@Tags			rfq
//	@Accept			multipart/form-data
//	@Produce		json
//	@Security		BearerAuth
//	@Param			X-Branch-Id		header		string	true	"Active branch"
//	@Param			file			formData	file	true	"The order file"
//	@Param			channel_id		formData	string	true	"Channel the order arrived through"
//	@Param			client_id		formData	string	false	"Known client"
//	@Param			client_label	formData	string	false	"Client name when there is no client record"
//	@Param			work_type		formData	string	false	"Work type"
//	@Param			note			formData	string	false	"Seller's note about the order"
//	@Success		201				{object}	dto.TextRFQDraftResponse
//	@Failure		400				{object}	dto.ErrorResponse
//	@Failure		401				{object}	dto.ErrorResponse
//	@Failure		413				{object}	dto.ErrorResponse
//	@Failure		422				{object}	dto.ErrorResponse
//	@Failure		429				{object}	dto.RateLimitResponse
//	@Failure		503				{object}	dto.ErrorResponse
//	@Router			/v1/rfqs/file-drafts [post]
func (h *RFQHandler) CreateFileDraft(c *gin.Context) {
	tenant, ok := tenantOf(c)
	if !ok {
		return
	}

	file, header, ok := openUpload(c, h.maxUploadBytes)
	if !ok {
		return
	}
	defer file.Close()

	var form dto.CreateFileRFQDraftForm
	if err := c.ShouldBind(&form); err != nil {
		RespondBindError(c, err)
		return
	}
	channelID, err := uuid.Parse(form.ChannelID)
	if err != nil {
		RespondBindError(c, err)
		return
	}
	var clientID *uuid.UUID
	if form.ClientID != "" {
		parsed, parseErr := uuid.Parse(form.ClientID)
		if parseErr != nil {
			RespondBindError(c, parseErr)
			return
		}
		clientID = &parsed
	}

	draft, err := h.rfqs.CreateFileDraft(c.Request.Context(), tenant, domain.FileRFQDraftInput{
		ChannelID:   channelID,
		ClientID:    clientID,
		ClientLabel: form.ClientLabel,
		WorkType:    form.WorkType,
		Note:        form.Note,
		Filename:    header.Filename,
		File: domain.AttachmentUpload{
			ContentType: header.Header.Get("Content-Type"),
			Size:        header.Size,
			Content:     file,
		},
	})
	if err != nil {
		Respond(c, err)
		return
	}
	c.JSON(http.StatusCreated, toTextRFQDraftResponse(*draft, h.highConfidence))
}

// CreateWhatsAppMockDraft simulates one inbound WhatsApp message outside production.
//
//	@Summary		Simulate an inbound WhatsApp message
//	@Description	Development-only intake that resolves an active WhatsApp channel and creates the same seller-reviewable RFQ draft as the production text flow.
//	@Tags			development
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			X-Branch-Id	header		string									true	"Active branch"
//	@Param			body		body		dto.CreateWhatsAppMockRFQDraftRequest	true	"Inbound WhatsApp message"
//	@Success		200			{object}	dto.NonOrderOutcomeResponse	"The message is not an order"
//	@Success		201			{object}	dto.TextRFQDraftResponse
//	@Failure		400			{object}	dto.ErrorResponse
//	@Failure		401			{object}	dto.ErrorResponse
//	@Failure		404			{object}	dto.ErrorResponse
//	@Failure		422			{object}	dto.ErrorResponse
//	@Failure		429			{object}	dto.RateLimitResponse
//	@Failure		503			{object}	dto.ErrorResponse
//	@Router			/v1/dev/whatsapp/messages [post]
func (h *RFQHandler) CreateWhatsAppMockDraft(c *gin.Context) {
	tenant, ok := tenantOf(c)
	if !ok {
		return
	}

	var body dto.CreateWhatsAppMockRFQDraftRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		RespondBindError(c, err)
		return
	}

	draft, err := h.rfqs.CreateWhatsAppMockDraft(c.Request.Context(), tenant,
		domain.WhatsAppMockRFQInput{
			ChannelID: body.ChannelID, From: body.From, ProfileName: body.ProfileName,
			Text: body.Text,
		})
	if err != nil {
		Respond(c, err)
		return
	}
	if draft.NonOrder != nil {
		c.JSON(http.StatusOK, dto.NonOrderOutcomeResponse{NonOrder: toNonOrderMessageResponse(*draft.NonOrder)})
		return
	}
	c.JSON(http.StatusCreated, toTextRFQDraftResponse(*draft, h.highConfidence))
}

func toTextRFQDraftResponse(
	draft domain.TextRFQDraft, highConfidence decimal.Decimal,
) dto.TextRFQDraftResponse {
	items := make([]dto.QuoteItemResponse, 0, len(draft.Items))
	for _, item := range draft.Items {
		items = append(items, toQuoteItemResponse(item, draft.Alternatives[item.ID], nil,
			highConfidence))
	}
	var quote *dto.QuoteResponse
	if draft.Quote != nil {
		response := toQuoteResponse(*draft.Quote)
		quote = &response
	}
	var version *dto.QuoteVersionResponse
	if draft.Version != nil {
		response := toQuoteVersionResponse(*draft.Version)
		version = &response
	}
	return dto.TextRFQDraftResponse{
		RFQ:     toRFQAIResponse(draft.RFQ),
		Quote:   quote,
		Version: version,
		Items:   items,
	}
}

func toRFQAIResponse(rfq domain.RFQ) dto.RFQResponse {
	return dto.RFQResponse{
		ID: rfq.ID, BranchID: rfq.BranchID, ClientID: rfq.ClientID, ChannelID: rfq.ChannelID,
		RawText: rfq.RawText, Status: string(rfq.Status), WorkType: rfq.WorkType,
		ClientLabel: rfq.ClientLabel, ReceivedAt: rfq.ReceivedAt, CreatedAt: rfq.CreatedAt,
		UpdatedAt: rfq.UpdatedAt,
	}
}

func decimalFromString(s string) (decimal.Decimal, error) {
	return decimal.NewFromString(s)
}

func toRfqDetailResponse(
	detail domain.RfqDetail, highConfidence decimal.Decimal,
) dto.RfqDetailResponse {
	resp := dto.RfqDetailResponse{
		Revision:             detail.Rfq.Revision,
		Rfq:                  toListItemResponse(detail.Rfq),
		OriginalText:         detail.OriginalText,
		InboundWhatsAppPhone: detail.InboundWhatsAppPhone,
		InboundEmail:         detail.InboundEmail,
		RFQHistory:           toRFQStatusChangeResponses(detail.RFQStatusChanges),
		QuoteHistory:         toQuoteStatusChangeResponses(detail.QuoteStatusChanges),
		Deliveries:           toQuoteSendTrackingResponses(detail.Deliveries),
		AcceptedByReply:      detail.AcceptedByReply(),
		IntakeAppendedAt:     detail.IntakeAppendedAt,
		BoughtProductIDs:     detail.BoughtProductIDs,
		LearnedItems:         detail.LearnedItems,
	}
	if choice := detail.OrderChoice; choice != nil && choice.PromptSentAt != nil {
		resp.OrderChoice = &dto.RFQOrderChoiceResponse{
			Status: string(choice.Status), PromptSentAt: *choice.PromptSentAt, ExpiresAt: choice.ExpiresAt,
			OtherQuoteNumber: choice.QuoteNumber,
		}
	}
	if suggestion := detail.NameSuggestion; suggestion != nil {
		resp.NameSuggestion = &dto.RFQNameSuggestionResponse{Name: suggestion.Name,
			TwinClientID: suggestion.TwinClientID}
	}
	if split := detail.SplitFrom; split != nil {
		resp.SplitFrom = &dto.SplitOrderResponse{RFQID: split.RFQID, QuoteNumber: split.QuoteNumber,
			CreatedAt: split.CreatedAt}
	}
	if contact := detail.PublicContact; contact != nil {
		resp.PublicAttachments = toAttachmentResponses(detail.PublicAttachments)
		resp.PublicContact = &dto.PublicRFQContactResponse{TaxID: contact.TaxID, Name: contact.Name,
			Email: contact.Email, Phone: contact.Phone}
	}

	if detail.Quote != nil {
		quoteResp := toQuoteResponse(*detail.Quote)
		resp.Quote = &quoteResp
	}

	if detail.Version != nil {
		versionResp := toQuoteVersionResponse(*detail.Version)
		resp.Version = &versionResp
	}

	resp.Items = make([]dto.QuoteItemResponse, 0, len(detail.Items))
	for _, item := range detail.Items {
		resp.Items = append(resp.Items, toQuoteItemResponse(item, detail.Alternatives[item.ID], nil,
			highConfidence))
	}

	resp.Alternatives = make(map[string][]dto.QuoteItemAlternativeResponse, len(detail.Alternatives))
	for itemID, alts := range detail.Alternatives {
		key := itemID.String()
		resp.Alternatives[key] = toQuoteItemAlternativeResponses(alts)
	}

	resp.Discounts = make([]dto.QuoteDiscountResponse, 0, len(detail.Discounts))
	for _, discount := range detail.Discounts {
		resp.Discounts = append(resp.Discounts, toQuoteDiscountResponse(discount))
	}

	if detail.ChangesRequested != nil {
		diff := toChangeRequestDiffResponse(*detail.ChangesRequested)
		resp.ChangesRequested = &diff
	}

	resp.ClientActions = make([]dto.ClientActionResponse, 0, len(detail.ClientActions))
	for _, action := range detail.ClientActions {
		resp.ClientActions = append(resp.ClientActions, toClientActionResponse(action))
	}

	if detail.Conversation != nil {
		conversation := toConversationResponse(*detail.Conversation)
		resp.Conversation = &conversation
	}

	return resp
}

func toConversationResponse(conversation domain.Conversation) dto.ConversationResponse {
	resp := dto.ConversationResponse{
		Batches:             make([]dto.ConversationBatchResponse, 0, len(conversation.Batches)),
		Pending:             toConversationMessageResponses(conversation.Pending),
		SellerMessages:      toConversationMessageResponses(conversation.SellerMessages),
		CanDiscardAIChanges: conversation.CanDiscardAIChanges,
	}
	for _, entry := range conversation.Batches {
		batch := toConversationBatchResponse(entry.Batch)
		batch.Retryable = entry.Retryable
		batch.Messages = toConversationMessageResponses(entry.Messages)
		if review := entry.Decision; review != nil {
			decision := dto.ConversationDecisionResponse{Interpretation: review.Interpretation,
				Outcome: string(review.Outcome), DecidedAt: review.DecidedAt,
				StrategiesTried: toStrategyNames(review.StrategiesTried),
				Adaptation:      toHandlerAdaptationResponse(review.Adaptation),
				CreatedAt:       review.CreatedAt}
			if review.NoMatchReason != nil {
				reason := string(*review.NoMatchReason)
				decision.NoMatchReason = &reason
			}
			if review.SellerDecision != nil {
				seller := string(*review.SellerDecision)
				decision.SellerDecision = &seller
			}
			if review.ReplyAcceptance != nil && *review.ReplyAcceptance == domain.ReplyAcceptanceUnconfirmed {
				for _, hold := range review.AcceptanceHolds {
					decision.AcceptanceHolds = append(decision.AcceptanceHolds, string(hold))
				}
			}
			batch.Decision = &decision
		}
		resp.Batches = append(resp.Batches, batch)
	}
	return resp
}

func toConversationBatchResponse(batch domain.MessageBatch) dto.ConversationBatchResponse {
	resp := dto.ConversationBatchResponse{ID: batch.ID, Status: string(batch.Status),
		ClosedAt: batch.ClosedAt, Messages: []dto.ConversationMessageResponse{}}
	if batch.FailureReason != nil {
		reason := string(*batch.FailureReason)
		resp.FailureReason = &reason
	}
	return resp
}

func toConversationMessageResponses(messages []domain.QuoteMessage) []dto.ConversationMessageResponse {
	resp := make([]dto.ConversationMessageResponse, 0, len(messages))
	for _, message := range messages {
		response := dto.ConversationMessageResponse{Author: string(message.AuthorType),
			Body: message.Body, ReceivedAt: message.ReceivedAt, OtherLiveQuotes: message.OtherLiveQuotes}
		if message.ChannelType != nil {
			channel := string(*message.ChannelType)
			response.Channel = &channel
		}
		resp = append(resp, response)
	}
	return resp
}

func toClientActionResponse(action domain.ClientAction) dto.ClientActionResponse {
	return dto.ClientActionResponse{ID: action.ID, VersionID: action.VersionID,
		VersionNumber: action.VersionNumber, Type: string(action.Type), Comment: action.Comment,
		CreatedAt: action.CreatedAt, ReopenedAt: action.ReopenedAt}
}

func toChangeRequestDiffResponse(diff domain.ChangeRequestDiff) dto.ChangeRequestDiffResponse {
	resp := dto.ChangeRequestDiffResponse{
		Reason:         diff.Reason,
		Lines:          make([]dto.DiffLineResponse, 0, len(diff.Lines)),
		Discounts:      make([]dto.DiffDiscountResponse, 0, len(diff.Discounts)),
		OriginalTotal:  diff.OriginalTotal.StringFixed(domain.MoneyScale),
		RequestedTotal: diff.RequestedTotal.StringFixed(domain.MoneyScale),
		ClientMessages: make([]dto.ClientMessageResponse, 0, len(diff.ClientMessages)),
	}
	for _, line := range diff.Lines {
		resp.Lines = append(resp.Lines, dto.DiffLineResponse{Change: string(line.Change),
			Original:  toDiffLineItemResponse(line.Original),
			Requested: toDiffLineItemResponse(line.Requested)})
	}
	for _, discount := range diff.Discounts {
		resp.Discounts = append(resp.Discounts, dto.DiffDiscountResponse{
			Change: string(discount.Change), Name: discount.Name,
			Original:  toDiffDiscountSideResponse(discount.Original),
			Requested: toDiffDiscountSideResponse(discount.Requested)})
	}
	for _, message := range diff.ClientMessages {
		resp.ClientMessages = append(resp.ClientMessages,
			dto.ClientMessageResponse{Body: message.Body, ReceivedAt: message.ReceivedAt})
	}
	if note := diff.Handler; note != nil {
		var reason *string
		if note.NoMatchReason != nil {
			value := string(*note.NoMatchReason)
			reason = &value
		}
		var seller *string
		if note.SellerDecision != nil {
			value := string(*note.SellerDecision)
			seller = &value
		}
		resp.Handler = &dto.HandlerDecisionResponse{ClientInput: note.ClientInput,
			Interpretation: note.Interpretation, Outcome: string(note.Outcome),
			NoMatchReason: reason, SellerDecision: seller,
			StrategiesTried: toStrategyNames(note.StrategiesTried),
			Adaptation:      toHandlerAdaptationResponse(note.Adaptation), CreatedAt: note.CreatedAt}
	}
	return resp
}

func toStrategyNames(strategies []domain.HandlerStrategy) []string {
	names := make([]string, 0, len(strategies))
	for _, strategy := range strategies {
		names = append(names, string(strategy))
	}
	return names
}

func toHandlerAdaptationResponse(adaptation *domain.HandlerAdaptation) *dto.HandlerAdaptationResponse {
	if adaptation == nil {
		return nil
	}
	resp := &dto.HandlerAdaptationResponse{TotalBefore: adaptation.TotalBefore,
		TotalAfter: adaptation.TotalAfter, TotalRaised: adaptation.TotalRaised,
		Lines: make([]dto.HandlerAdaptedLineResponse, 0, len(adaptation.Lines))}
	for _, line := range adaptation.Lines {
		resp.Lines = append(resp.Lines, dto.HandlerAdaptedLineResponse{ItemID: line.ItemID,
			Description: line.Description, FromQuantity: line.FromQuantity,
			ToQuantity: line.ToQuantity, PromotionID: line.PromotionID,
			PromotionName: line.PromotionName})
	}
	return resp
}

func toDiffLineItemResponse(item *domain.DiffLineItem) *dto.DiffLineItemResponse {
	if item == nil {
		return nil
	}
	return &dto.DiffLineItemResponse{Description: item.Description, ProductName: item.ProductName,
		Quantity: item.Quantity, Unit: item.Unit, UnitPrice: item.UnitPrice}
}

func toDiffDiscountSideResponse(side *domain.DiffDiscountSide) *dto.DiffDiscountSideResponse {
	if side == nil {
		return nil
	}
	return &dto.DiffDiscountSideResponse{Amount: side.Amount, Suppressed: side.Suppressed,
		Origin: string(side.Origin)}
}

func toQuoteDiscountResponse(discount domain.QuoteDiscount) dto.QuoteDiscountResponse {
	response := dto.QuoteDiscountResponse{
		ID:                 discount.ID,
		QuoteVersionID:     discount.QuoteVersionID,
		PromotionID:        discount.PromotionID,
		PromotionName:      discount.PromotionName,
		ConditionType:      string(discount.ConditionType),
		Scope:              string(discount.Scope),
		Origin:             string(discount.Origin),
		Amount:             discount.Amount.StringFixed(domain.MoneyScale),
		ActionType:         string(discount.ActionType),
		Description:        discount.Description,
		SuppressedBySeller: discount.SuppressedBySeller,
		CreatedAt:          discount.CreatedAt,
	}
	response.ItemIDs = make([]uuid.UUID, 0, len(discount.ItemIDs))
	response.ItemIDs = append(response.ItemIDs, discount.ItemIDs...)
	if discount.ActionValue != nil {
		value := discount.ActionValue.StringFixed(domain.MoneyScale)
		response.ActionValue = &value
	}
	return response
}

// parseUUIDList turns the item_ids a discount payload carries into UUIDs.
func parseUUIDList(in []string) ([]uuid.UUID, error) {
	ids := make([]uuid.UUID, 0, len(in))
	for _, raw := range in {
		id, err := uuid.Parse(strings.TrimSpace(raw))
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func toRFQStatusChangeResponses(
	changes []domain.RFQStatusChange,
) []dto.RFQStatusChangeResponse {
	responses := make([]dto.RFQStatusChangeResponse, 0, len(changes))
	for _, change := range changes {
		var previous *string
		if change.PreviousStatus != nil {
			value := string(*change.PreviousStatus)
			previous = &value
		}
		responses = append(responses, dto.RFQStatusChangeResponse{
			ID: change.ID, RFQID: change.RFQID, PreviousStatus: previous,
			NewStatus: string(change.NewStatus), UserID: change.UserID,
			ChangedAt: change.ChangedAt, CreatedAt: change.CreatedAt,
		})
	}
	return responses
}

func toQuoteStatusChangeResponses(
	changes []domain.QuoteStatusChange,
) []dto.QuoteStatusChangeResponse {
	responses := make([]dto.QuoteStatusChangeResponse, 0, len(changes))
	for _, change := range changes {
		var previous *string
		if change.PreviousStatus != nil {
			value := string(*change.PreviousStatus)
			previous = &value
		}
		responses = append(responses, dto.QuoteStatusChangeResponse{
			ID: change.ID, QuoteID: change.QuoteID, PreviousStatus: previous,
			NewStatus: string(change.NewStatus), UserID: change.UserID,
			ChangedAt: change.ChangedAt, CreatedAt: change.CreatedAt,
		})
	}
	return responses
}

func toQuoteSendTrackingResponses(sends []domain.QuoteSend) []dto.QuoteSendTrackingResponse {
	responses := make([]dto.QuoteSendTrackingResponse, 0, len(sends))
	for _, send := range sends {
		responses = append(responses, dto.QuoteSendTrackingResponse{
			ID: send.ID, VersionID: send.VersionID, OperationID: send.IdempotencyKey, Purpose: string(send.Purpose),
			Channel:     string(send.ChannelType),
			Destination: send.Destination, Format: string(send.Format),
			TrackingStatus: string(send.TrackingStatus), PublicURL: send.PublicURL,
			SentAt: send.SentAt, ExpiresAt: send.ExpiresAt, CreatedAt: send.CreatedAt,
		})
	}
	return responses
}

// SetFailedArchived changes the archive flag of an unreadable request.
// @Summary Archive or restore a failed request
// @Tags rfqs
// @Accept json
// @Security BearerAuth
// @Param X-Branch-Id header string true "Active branch"
// @Param rfqId path string true "Request ID"
// @Param body body dto.ArchiveFailedRFQRequest true "Archive flag"
// @Success 204
// @Failure 401,404,409,422 {object} dto.ErrorResponse
// @Router /v1/rfqs/{rfqId}/archive [put]
func (h *RfqHandler) SetFailedArchived(c *gin.Context) {
	tenant, ok := tenantOf(c)
	if !ok {
		return
	}
	id, ok := pathUUID(c, "rfqId")
	if !ok {
		return
	}
	var body dto.ArchiveFailedRFQRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		RespondBindError(c, err)
		return
	}
	if err := h.rfqs.SetFailedArchived(c.Request.Context(), tenant, id, *body.Archived); err != nil {
		Respond(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// DismissNameSuggestion turns down the customer name the order declared, for good.
// @Summary Dismiss the order's customer name suggestion
// @Tags rfqs
// @Security BearerAuth
// @Param X-Branch-Id header string true "Active branch"
// @Param rfqId path string true "Request ID"
// @Success 204
// @Failure 401,404,422 {object} dto.ErrorResponse
// @Router /v1/rfqs/{rfqId}/name-suggestion/dismiss [post]
func (h *RfqHandler) DismissNameSuggestion(c *gin.Context) {
	tenant, ok := tenantOf(c)
	if !ok {
		return
	}
	id, ok := pathUUID(c, "rfqId")
	if !ok {
		return
	}
	if err := h.rfqs.DismissNameSuggestion(c.Request.Context(), tenant, id); err != nil {
		Respond(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// ReadHeldMaterial marks a displayed order choice notification as seen.
// @Summary Mark held WhatsApp material as seen
// @Tags rfqs
// @Security BearerAuth
// @Param X-Branch-Id header string true "Active branch"
// @Param rfqId path string true "Request ID"
// @Param body body dto.ReadHeldMaterialRequest true "Last material seen"
// @Success 204
// @Failure 400,401,422 {object} dto.ErrorResponse
// @Router /v1/rfqs/{rfqId}/held-material/read [post]
func (h *RfqHandler) ReadHeldMaterial(c *gin.Context) {
	tenant, ok := tenantOf(c)
	if !ok {
		return
	}
	id, ok := pathUUID(c, "rfqId")
	if !ok {
		return
	}
	var body dto.ReadHeldMaterialRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		RespondBindError(c, err)
		return
	}
	reader, ok := h.rfqs.(interface {
		MarkHeldMaterialSeen(context.Context, domain.Tenant, uuid.UUID, time.Time) error
	})
	if !ok {
		Respond(c, domain.ErrNotConfigured)
		return
	}
	if err := reader.MarkHeldMaterialSeen(c.Request.Context(), tenant, id, body.SeenThrough); err != nil {
		Respond(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// SplitAppended moves what later WhatsApp messages added to an order into an order of its own.
// @Summary Split later messages out of an order
// @Tags rfqs
// @Security BearerAuth
// @Param X-Branch-Id header string true "Active branch"
// @Param rfqId path string true "Request ID"
// @Success 201 {object} dto.SplitAppendedResponse
// @Failure 401,404,409 {object} dto.ErrorResponse
// @Router /v1/rfqs/{rfqId}/split-appended [post]
func (h *RfqHandler) SplitAppended(c *gin.Context) {
	tenant, ok := tenantOf(c)
	if !ok {
		return
	}
	id, ok := pathUUID(c, "rfqId")
	if !ok {
		return
	}
	split, err := h.rfqs.SplitAppended(c.Request.Context(), tenant, id)
	if err != nil {
		Respond(c, err)
		return
	}
	c.JSON(http.StatusCreated, dto.SplitAppendedResponse{RFQID: split.ID})
}

// ConfirmSuggested settles the chosen ambiguous lines with the product each was proposed.
// @Summary Confirm several suggested lines at once
// @Tags quotes
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param X-Branch-Id header string true "Active branch"
// @Param quoteId path string true "Quote id"
// @Param body body dto.ConfirmSuggestedRequest true "Lines to confirm"
// @Success 200 {object} dto.ConfirmSuggestedResponse
// @Failure 400,401,404,409 {object} dto.ErrorResponse
// @Router /v1/quotes/{quoteId}/items/confirm-suggested [post]
func (h *RfqHandler) ConfirmSuggested(c *gin.Context) {
	tenant, ok := tenantOf(c)
	if !ok {
		return
	}
	quoteID, ok := pathUUID(c, "quoteId")
	if !ok {
		return
	}
	var body dto.ConfirmSuggestedRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		RespondBindError(c, err)
		return
	}
	var snapshot domain.QuoteEditSnapshot
	settled, err := h.rfqs.ConfirmSuggested(c.Request.Context(), tenant, quoteID, body.ItemIDs, &snapshot)
	if err != nil {
		Respond(c, err)
		return
	}
	if settled == nil {
		settled = []uuid.UUID{}
	}
	c.JSON(http.StatusOK, dto.ConfirmSuggestedResponse{QuoteEditResponse: h.toQuoteEditResponse(snapshot), ItemIDs: settled})
}

// MarkContacted records that the seller already wrote to the client outside Coti, clearing the
// quote's follow-up flag.
// @Summary Mark the client as contacted
// @Tags quotes
// @Security BearerAuth
// @Param X-Branch-Id header string true "Active branch"
// @Param quoteId path string true "Quote id"
// @Success 204
// @Failure 401,404 {object} dto.ErrorResponse
// @Router /v1/quotes/{quoteId}/contacted [post]
func (h *RfqHandler) MarkContacted(c *gin.Context) {
	tenant, ok := tenantOf(c)
	if !ok {
		return
	}
	quoteID, ok := pathUUID(c, "quoteId")
	if !ok {
		return
	}
	if err := h.rfqs.MarkContacted(c.Request.Context(), tenant, quoteID); err != nil {
		Respond(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *RfqHandler) toQuoteEditResponse(snapshot domain.QuoteEditSnapshot) dto.QuoteEditResponse {
	response := dto.QuoteEditResponse{
		Items:     make([]dto.QuoteItemResponse, 0, len(snapshot.Items)),
		Discounts: make([]dto.QuoteDiscountResponse, 0, len(snapshot.Discounts)),
		Total:     snapshot.Total.String(),
	}
	for _, item := range snapshot.Items {
		response.Items = append(response.Items, toQuoteItemResponse(item, snapshot.Alternatives[item.ID], nil, h.highConfidence))
	}
	for _, discount := range snapshot.Discounts {
		response.Discounts = append(response.Discounts, toQuoteDiscountResponse(discount))
	}
	return response
}
