package handler

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/santialemarino/coti/apps/api/internal/delivery/http/dto"
	"github.com/santialemarino/coti/apps/api/internal/domain"
)

// QuoteService is the quote lifecycle surface the handler needs.
type QuoteService interface {
	AcceptMaterials(ctx context.Context, tenant domain.Tenant, quoteID uuid.UUID) (*domain.PricedQuote, error)
	ApproveAlternative(ctx context.Context, tenant domain.Tenant, quoteID, itemID,
		alternativeID uuid.UUID, approved bool) (*domain.QuoteItemAlternative, error)
	DeleteRecommendationAlternative(ctx context.Context, tenant domain.Tenant, quoteID, itemID, alternativeID uuid.UUID) error
	SetRecommendationAlternative(ctx context.Context, tenant domain.Tenant, quoteID, itemID,
		productID uuid.UUID, recommendationType domain.ProductAlternativeType,
		saveToCatalog bool) (*domain.QuoteItemAlternative, error)
	Reactivate(ctx context.Context, tenant domain.Tenant, quoteID uuid.UUID,
		mode domain.QuoteReactivationMode) (*domain.Quote, error)
	Transition(ctx context.Context, tenant domain.Tenant, quoteID uuid.UUID, to domain.QuoteStatus) (*domain.Quote, error)
	Archive(ctx context.Context, tenant domain.Tenant, quoteID uuid.UUID) (*domain.Quote, error)
	Unarchive(ctx context.Context, tenant domain.Tenant, quoteID uuid.UUID) (*domain.Quote, error)
	MarkPaid(ctx context.Context, tenant domain.Tenant, quoteID uuid.UUID) (*domain.Quote, error)
	UnmarkPaid(ctx context.Context, tenant domain.Tenant, quoteID uuid.UUID) (*domain.Quote, error)
	WaiveInvoice(ctx context.Context, tenant domain.Tenant, quoteID uuid.UUID) (*domain.Quote, error)
	RestoreInvoiceWait(ctx context.Context, tenant domain.Tenant, quoteID uuid.UUID) (*domain.Quote, error)
	ConfirmAcceptance(ctx context.Context, tenant domain.Tenant, quoteID uuid.UUID) (*domain.Quote, error)
	UndoAcceptance(ctx context.Context, tenant domain.Tenant, quoteID uuid.UUID) (*domain.Quote, error)
	AcceptSentVersion(ctx context.Context, tenant domain.Tenant, quoteID uuid.UUID) (*domain.Quote, error)
}

// QuoteDeliveryService is the send and public-token surface the handler needs.
type QuoteDeliveryService interface {
	Send(ctx context.Context, tenant domain.Tenant, quoteID uuid.UUID,
		in domain.QuoteDeliveryInput) (*domain.QuoteDeliveryResult, error)
	Preset(ctx context.Context, tenant domain.Tenant, quoteID uuid.UUID, mode domain.QuoteDeliveryMode,
		clientID *uuid.UUID) (*domain.QuoteDeliveryPreset, error)
	PreviewPublic(ctx context.Context, token string,
		selections []domain.ClientAlternativeSelection) (*domain.PublicQuoteSelectionPreview, error)
	ResolvePublic(ctx context.Context, token string) (*domain.PublicQuoteRepresentation, error)
	MarkViewed(ctx context.Context, token string) error
	RespondPublic(ctx context.Context, token string,
		in domain.ClientActionInput) (*domain.PublicQuoteActionResult, error)
}

// QuoteRepresentationService is the explicit seller-approved generation surface.
type QuoteRepresentationService interface {
	Ensure(ctx context.Context, tenant domain.Tenant,
		quoteID uuid.UUID) (*domain.QuoteRepresentationResult, error)
}

// QuoteHandler serves the quote lifecycle endpoints.
type QuoteHandler struct {
	quotes          QuoteService
	delivery        QuoteDeliveryService
	representations QuoteRepresentationService
	// highConfidence is the score a MATCHED line clears to read as HIGH.
	highConfidence decimal.Decimal
}

// NewQuoteHandler builds a QuoteHandler.
func NewQuoteHandler(
	quotes QuoteService, delivery QuoteDeliveryService, representations QuoteRepresentationService,
	highConfidence decimal.Decimal,
) *QuoteHandler {
	return &QuoteHandler{quotes: quotes, delivery: delivery, representations: representations,
		highConfidence: highConfidence}
}

// ApproveAlternative records whether one priced candidate may appear in client representations.
//
// @Summary Approve or withdraw a quote alternative
// @Tags quotes
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param X-Branch-Id header string true "Active branch"
// @Param quoteId path string true "Quote id"
// @Param itemId path string true "Item id"
// @Param alternativeId path string true "Alternative id"
// @Param request body dto.QuoteAlternativeApprovalRequest true "Seller approval"
// @Success 200 {object} dto.QuoteItemAlternativeResponse
// @Failure 400,401,404,409,422 {object} dto.ErrorResponse
// @Router /v1/quotes/{quoteId}/items/{itemId}/alternatives/{alternativeId} [patch]
func (h *QuoteHandler) ApproveAlternative(c *gin.Context) {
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
	alternativeID, ok := pathUUID(c, "alternativeId")
	if !ok {
		return
	}
	var request dto.QuoteAlternativeApprovalRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		RespondBindError(c, err)
		return
	}
	alternative, err := h.quotes.ApproveAlternative(c.Request.Context(), tenant, quoteID,
		itemID, alternativeID, *request.ApprovedBySeller)
	if err != nil {
		Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, toQuoteItemAlternativeResponse(*alternative))
}

// SetRecommendationAlternative replaces one commercial recommendation on a priced line.
//
// @Summary Set a quote item recommendation
// @Description Replaces the line's ECONOMY or PREMIUM option. The seller can also save it as the catalog default.
// @Tags quotes
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param X-Branch-Id header string true "Active branch"
// @Param quoteId path string true "Quote id"
// @Param itemId path string true "Item id"
// @Param recommendationType path string true "ECONOMY or PREMIUM"
// @Param request body dto.SetQuoteItemRecommendationRequest true "Recommendation product"
// @Success 200 {object} dto.QuoteItemAlternativeResponse
// @Failure 400,401,404,409,422,503 {object} dto.ErrorResponse
// @Router /v1/quotes/{quoteId}/items/{itemId}/recommendations/{recommendationType} [put]
func (h *QuoteHandler) SetRecommendationAlternative(c *gin.Context) {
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
	recommendationType, err := parseQuoteRecommendationType(c.Param("recommendationType"))
	if err != nil {
		Respond(c, err)
		return
	}
	var request dto.SetQuoteItemRecommendationRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		RespondBindError(c, err)
		return
	}
	alternative, err := h.quotes.SetRecommendationAlternative(c.Request.Context(), tenant, quoteID,
		itemID, request.ProductID, recommendationType, request.SaveToCatalog)
	if err != nil {
		Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, toQuoteItemAlternativeResponse(*alternative))
}

// GenerateRepresentation freezes and returns the current quote's immutable output bundle.
//
// @Summary Generate the approved quote representations
// @Description Validates and freezes the current QUOTED version, then returns its stored PDF and canonical content; SENT permits replay only.
// @Tags quotes
// @Produce json
// @Security BearerAuth
// @Param X-Branch-Id header string true "Active branch"
// @Param quoteId path string true "Quote id"
// @Success 201 {object} dto.QuoteRepresentationResponse
// @Success 200 {object} dto.QuoteRepresentationResponse "Existing bundle"
// @Failure 401,404,409,422,503 {object} dto.ErrorResponse
// @Router /v1/quotes/{quoteId}/representations [post]
func (h *QuoteHandler) GenerateRepresentation(c *gin.Context) {
	tenant, ok := tenantOf(c)
	if !ok {
		return
	}
	quoteID, ok := pathUUID(c, "quoteId")
	if !ok {
		return
	}
	if h.representations == nil {
		Respond(c, domain.ErrNotConfigured)
		return
	}
	result, err := h.representations.Ensure(c.Request.Context(), tenant, quoteID)
	if err != nil {
		Respond(c, err)
		return
	}
	status := http.StatusCreated
	if result.Replay {
		status = http.StatusOK
	}
	c.JSON(status, toQuoteRepresentationResponse(*result))
}

// DeliveryPreset returns what a send dialog preselects for one seller action.
//
//	@Summary		Get a quote's delivery preset
//	@Description	Returns the destinations a send dialog preselects for the given mode (this version's, the last sent version's, or the client's last quote's) and the destinations the current send cycle already reached.
//	@Tags			quotes
//	@Produce		json
//	@Security		BearerAuth
//	@Param			X-Branch-Id	header		string	true	"Active branch"
//	@Param			quoteId		path		string	true	"Quote id"
//	@Param			mode		query		string	true	"FIRST, OTHER_MEDIUM, RESEND or FOLLOWUP"
//	@Param			client_id	query		string	false	"Client chosen in the dialog"
//	@Success		200			{object}	dto.QuoteDeliveryPresetResponse
//	@Failure		400			{object}	dto.ErrorResponse
//	@Failure		404			{object}	dto.ErrorResponse
//	@Router			/v1/quotes/{quoteId}/delivery-preset [get]
func (h *QuoteHandler) DeliveryPreset(c *gin.Context) {
	tenant, ok := tenantOf(c)
	if !ok {
		return
	}
	quoteID, ok := pathUUID(c, "quoteId")
	if !ok {
		return
	}
	var clientID *uuid.UUID
	if raw := c.Query("client_id"); raw != "" {
		parsed, err := uuid.Parse(raw)
		if err != nil {
			Respond(c, domain.ErrInvalidInput)
			return
		}
		clientID = &parsed
	}
	if h.delivery == nil {
		Respond(c, domain.ErrNotConfigured)
		return
	}
	preset, err := h.delivery.Preset(c.Request.Context(), tenant, quoteID,
		domain.QuoteDeliveryMode(c.Query("mode")), clientID)
	if err != nil {
		Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, dto.QuoteDeliveryPresetResponse{Source: string(preset.Source),
		Phones: preset.Phones, Emails: preset.Emails, UsedPhones: preset.UsedPhones,
		UsedEmails: preset.UsedEmails})
}

// Send delivers a frozen quote through the seller-selected channels.
//
//	@Summary		Send a quote to its client
//	@Description	Freezes the current seller-approved version, attempts each selected channel with a public webapp link, and moves QUOTED to SENT when at least one succeeds.
//	@Tags			quotes
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			X-Branch-Id	header		string				true	"Active branch"
//	@Param			Idempotency-Key	header		string				true	"Delivery operation UUID"
//	@Param			quoteId		path		string				true	"Quote id"
//	@Param	If-Match	header	string	true	"Quoted revision the seller reviewed"
//	@Param			request		body		dto.QuoteSendRequest	true	"Delivery destinations and validity"
//	@Success		201			{object}	dto.QuoteSendResponse
//	@Success		200			{object}	dto.QuoteSendResponse	"Idempotent replay"
//	@Failure		400			{object}	dto.ErrorResponse
//	@Failure		404			{object}	dto.ErrorResponse
//	@Failure		409			{object}	dto.ErrorResponse
//	@Failure		422			{object}	dto.ErrorResponse
//	@Failure		503			{object}	dto.ErrorResponse	"Every selected channel failed"
//	@Router			/v1/quotes/{quoteId}/sends [post]
func (h *QuoteHandler) Send(c *gin.Context) {
	tenant, ok := tenantOf(c)
	if !ok {
		return
	}
	quoteID, ok := pathUUID(c, "quoteId")
	if !ok {
		return
	}
	key, err := uuid.Parse(c.GetHeader("Idempotency-Key"))
	if err != nil {
		RespondBindError(c, err)
		return
	}
	var request dto.QuoteSendRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		RespondBindError(c, err)
		return
	}
	if h.delivery == nil {
		Respond(c, domain.ErrNotConfigured)
		return
	}
	var email *string
	if request.EmailDelivery != nil {
		email = &request.EmailDelivery.Address
	}
	if request.VersionID == nil || *request.VersionID == uuid.Nil {
		Respond(c, domain.WithCode(domain.CodeOrderChanged, domain.ErrConflict))
		return
	}
	review, err := orderReview(c, request.VersionID)
	if err != nil {
		RespondBindError(c, err)
		return
	}
	result, err := h.delivery.Send(c.Request.Context(), tenant, quoteID,
		domain.QuoteDeliveryInput{Review: review, IdempotencyKey: key, Phone: request.RecipientPhone, ClientAssociation: fromSendClientRequest(request.ClientAssociation),
			Email: email, ExpiryDays: request.ExpiryDays, Phones: request.RecipientPhones, Emails: request.RecipientEmails, OtherChannelsOnly: request.OtherChannelsOnly, FollowupMessage: request.FollowupMessage,
			Mode: domain.QuoteDeliveryMode(request.Mode)})
	if err != nil {
		Respond(c, err)
		return
	}
	status := http.StatusCreated
	if result.Replay {
		status = http.StatusOK
	}
	c.JSON(status, toQuoteSendResponse(*result))
}

// MarkViewed records that the customer saw the quote; the portal calls it once the quote rendered,
// so a link preview that only fetches the page does not count.
//
// @Security BearerAuth
// @Param hostname path string true "Registered supplier hostname"
//
//	@Summary	Record that the customer saw a delivered quote
//	@Tags		public quote sends
//	@Param		token	path	string	true	"Public delivery token"
//	@Success	204
//	@Failure	404	{object}	dto.ErrorResponse
//	@Router		/v1/customer/sites/{hostname}/quote-sends/{token}/viewed [post]
func (h *QuoteHandler) MarkViewed(c *gin.Context) {
	if h.delivery == nil {
		Respond(c, domain.ErrNotFound)
		return
	}
	if err := h.delivery.MarkViewed(c.Request.Context(), c.Param("token")); err != nil {
		Respond(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// ResolvePublic reports whether a completed delivery token is active, expired or withdrawn.
//
// @Security BearerAuth
// @Param hostname path string true "Registered supplier hostname"
//
//	@Summary	Resolve a public quote delivery token
//	@Tags		public quote sends
//	@Produce	json
//	@Param		token	path		string	true	"Public delivery token"
//	@Success	200		{object}	dto.PublicQuoteSendResponse
//	@Failure	404		{object}	dto.ErrorResponse
//	@Router		/v1/customer/sites/{hostname}/quote-sends/{token} [get]
func (h *QuoteHandler) ResolvePublic(c *gin.Context) {
	if h.delivery == nil {
		Respond(c, domain.ErrNotFound)
		return
	}
	result, err := h.delivery.ResolvePublic(c.Request.Context(), c.Param("token"))
	if err != nil {
		Respond(c, err)
		return
	}
	response := dto.PublicQuoteSendResponse{Status: result.Status, ExpiresAt: result.ExpiresAt}
	if result.Payload != nil {
		mapped := toQuoteRepresentationPayloadResponse(*result.Payload)
		response.Quote = &mapped
	}
	response.Message = result.Message
	response.PDFURL = result.PDFURL
	response.AcceptedVersion = result.AcceptedVersion
	response.InReview = result.InReview
	if result.CustomerStatus != nil {
		status := string(*result.CustomerStatus)
		response.CustomerStatus = &status
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, response)
}

// PreviewPublic calculates the frozen promotion and discount outcome of tentative selections.
//
//	@Summary	Preview public quote selections
//	@Tags		public quote sends
//	@Accept		json
//	@Produce	json
//	@Param		token		path	string								true	"Public delivery token"
//	@Param		request		body	dto.PublicQuoteSelectionPreviewRequest	true	"Tentative selections"
//	@Success	200			{object}	dto.PublicQuoteSelectionPreviewResponse
//	@Failure	400,404,409	{object}	dto.ErrorResponse
//	@Router		/v1/customer/quote-sends/{token}/preview [post]
func (h *QuoteHandler) PreviewPublic(c *gin.Context) {
	if h.delivery == nil {
		Respond(c, domain.ErrNotConfigured)
		return
	}
	var request dto.PublicQuoteSelectionPreviewRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		RespondBindError(c, err)
		return
	}
	result, err := h.delivery.PreviewPublic(c.Request.Context(), c.Param("token"),
		toClientAlternativeSelections(request.Selections))
	if err != nil {
		Respond(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, dto.PublicQuoteSelectionPreviewResponse{
		Quote:    toQuoteRepresentationPayloadResponse(result.Payload),
		Subtotal: result.Subtotal,
	})
}

// RespondPublic records the customer's answer to a frozen quote and moves the quote when the
// answer addresses the version it still shows.
//
// @Security BearerAuth
// @Param hostname path string true "Registered supplier hostname"
//
//	@Summary	Record a customer response on a public quote
//	@Tags		public quote sends
//	@Accept		json
//	@Produce	json
//	@Param		token		path	string					true	"Public delivery token"
//	@Param		request		body	dto.PublicQuoteActionRequest	true	"Customer answer"
//	@Success	200			{object}	dto.PublicQuoteActionResponse
//	@Failure	400,404,409	{object}	dto.ErrorResponse
//	@Router		/v1/public/quote-sends/{token}/action [post]
func (h *QuoteHandler) RespondPublic(c *gin.Context) {
	if h.delivery == nil {
		Respond(c, domain.ErrNotConfigured)
		return
	}
	var request dto.PublicQuoteActionRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		RespondBindError(c, err)
		return
	}
	result, err := h.delivery.RespondPublic(c.Request.Context(), c.Param("token"),
		domain.ClientActionInput{Type: domain.ClientActionType(request.Type), Message: request.Message,
			Selections: toClientAlternativeSelections(request.Selections)})
	if err != nil {
		Respond(c, err)
		return
	}
	response := dto.PublicQuoteActionResponse{CustomerStatus: string(result.CustomerStatus),
		CreatedAt: result.CreatedAt, Total: result.Total}
	status := string(result.QuoteStatus)
	response.QuoteStatus = &status
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, response)
}

func toClientAlternativeSelections(
	selections []dto.PublicQuoteAlternativeSelectionRequest,
) []domain.ClientAlternativeSelection {
	result := make([]domain.ClientAlternativeSelection, 0, len(selections))
	for _, selection := range selections {
		result = append(result, domain.ClientAlternativeSelection{ItemID: selection.ItemID,
			AlternativeID: selection.AlternativeID})
	}
	return result
}

func toQuoteSendResponse(result domain.QuoteDeliveryResult) dto.QuoteSendResponse {
	deliveries := make([]dto.QuoteDeliveryResponse, 0, len(result.Deliveries))
	for _, delivery := range result.Deliveries {
		deliveries = append(deliveries, dto.QuoteDeliveryResponse{ID: delivery.ID,
			Channel: string(delivery.ChannelType), Destination: delivery.Destination,
			TrackingStatus: string(delivery.TrackingStatus), PublicURL: delivery.PublicURL,
			SentAt: delivery.SentAt})
	}
	return dto.QuoteSendResponse{QuoteID: result.QuoteID, VersionID: result.VersionID,
		CurrentStatus: string(result.CurrentStatus), ExpiresAt: result.ExpiresAt,
		Deliveries: deliveries}
}

func toQuoteRepresentationResponse(
	result domain.QuoteRepresentationResult,
) dto.QuoteRepresentationResponse {
	representation := result.Representation
	preview := strings.ReplaceAll(representation.Message, domain.QuotePublicURLPlaceholder,
		"[el enlace se genera al enviar]")
	return dto.QuoteRepresentationResponse{ID: representation.ID, QuoteID: representation.QuoteID,
		VersionID: representation.VersionID, CreatedAt: representation.CreatedAt,
		Quote:          toQuoteRepresentationPayloadResponse(representation.Payload),
		MessagePreview: preview, PDFURL: result.PDFURL}
}

func toQuoteRepresentationPayloadResponse(
	payload domain.QuoteRepresentationPayload,
) dto.QuoteRepresentationPayloadResponse {
	items := make([]dto.QuoteRepresentationItemResponse, 0, len(payload.Items))
	for _, item := range payload.Items {
		alternatives := make([]dto.QuoteRepresentationAlternativeResponse, 0,
			len(item.Alternatives))
		for _, alternative := range item.Alternatives {
			var recommendationType *string
			if alternative.RecommendationType != nil {
				value := string(*alternative.RecommendationType)
				recommendationType = &value
			}
			alternatives = append(alternatives, dto.QuoteRepresentationAlternativeResponse{
				ID: alternative.ID, Code: alternative.Code, Name: alternative.Name, Unit: alternative.Unit,
				UnitPrice: alternative.UnitPrice, RecommendationType: recommendationType,
				Selectable: alternative.Selectable})
		}
		items = append(items, dto.QuoteRepresentationItemResponse{
			ID: item.ID, RequestedDescription: item.RequestedDescription, ProductCode: item.ProductCode,
			ProductName: item.ProductName, Quantity: item.Quantity, Unit: item.Unit,
			UnitPrice: item.UnitPrice, Subtotal: item.Subtotal, Alternatives: alternatives})
	}
	discounts := make([]dto.QuoteRepresentationDiscountResponse, 0, len(payload.Discounts))
	for _, discount := range payload.Discounts {
		discounts = append(discounts, dto.QuoteRepresentationDiscountResponse{
			Description: discount.Description, Amount: discount.Amount})
	}
	return dto.QuoteRepresentationPayloadResponse{
		Reference: payload.Reference, VersionNumber: payload.VersionNumber,
		ApprovedAt: payload.ApprovedAt, Currency: payload.Currency,
		Supplier: dto.QuoteRepresentationSupplierResponse{Name: payload.Supplier.Name,
			LegalName: payload.Supplier.LegalName, TaxID: payload.Supplier.TaxID,
			BrandColor: payload.Supplier.BrandColor, LogoURL: payload.Supplier.LogoURL},
		Branch: dto.QuoteRepresentationBranchResponse{Name: payload.Branch.Name,
			Address: payload.Branch.Address, WhatsApp: payload.Branch.WhatsApp,
			Email: payload.Branch.Email},
		Customer: dto.QuoteRepresentationCustomerResponse{Name: payload.Customer.Name},
		Items:    items, Discounts: discounts, Total: payload.Total,
		ValidityNote: payload.ValidityNote,
	}
}

// AcceptMaterials prices a draft quote's materials and moves it to QUOTED.
//
//	@Summary		Accept a quote's materials
//	@Description	Freezes each line's unit price and discount floor from the prices in force at the quote's branch, sums the version total, and moves the quote to QUOTED for review. A line with no matched product, or one whose product the branch cannot price, stays in the quote with an empty valuation and adds nothing to the total; the second is named by pricing_unavailable, which every line answers once valued. The version is not frozen: the seller still edits it.
//	@Tags			quotes
//	@Produce		json
//	@Security		BearerAuth
//	@Param			X-Branch-Id	header		string	true	"Active branch"
//	@Param			quoteId		path		string	true	"Quote id"
//	@Success		200			{object}	dto.PricedQuoteResponse
//	@Failure		400			{object}	dto.ErrorResponse
//	@Failure		401			{object}	dto.ErrorResponse
//	@Failure		404			{object}	dto.ErrorResponse	"No such quote in the selected branch"
//	@Failure		409			{object}	dto.ErrorResponse	"QUOTE_NOT_DRAFT once the materials were accepted, QUOTE_ARCHIVED on an archived quote"
//	@Failure		422			{object}	dto.ErrorResponse	"No active branch, QUOTE_ITEM_QUANTITY_MISSING for non-positive quantities, or a total NUMERIC(14,2) cannot hold"
//	@Router			/v1/quotes/{quoteId}/accept-materials [post]
func (h *QuoteHandler) AcceptMaterials(c *gin.Context) {
	tenant, ok := tenantOf(c)
	if !ok {
		return
	}
	quoteID, ok := pathUUID(c, "quoteId")
	if !ok {
		return
	}

	priced, err := h.quotes.AcceptMaterials(c.Request.Context(), tenant, quoteID)
	if err != nil {
		Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, toPricedQuoteResponse(*priced, h.highConfidence))
}

// Transition moves a quote along a seller-action edge of the state machine.
//
//	@Summary		Transition a quote's status
//	@Description	Moves the quote to the asked status, refusing a status its current one cannot
//	@Description	reach or an archived quote. Records the move in the status history.
//	@Tags			quotes
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			X-Branch-Id	header		string						true	"Active branch"
//	@Param			quoteId		path		string						true	"Quote id"
//	@Param			body		body		dto.TransitionQuoteRequest	true	"Target status"
//	@Param		If-Match	header	string	true	"Order revision reviewed by the seller"
//	@Success		200			{object}	dto.QuoteResponse
//	@Failure		400			{object}	dto.ErrorResponse
//	@Failure		401			{object}	dto.ErrorResponse
//	@Failure		404			{object}	dto.ErrorResponse	"No such quote in the selected branch"
//	@Failure		409			{object}	dto.ErrorResponse	"QUOTE_NOT_DRAFT when the edge is not allowed, QUOTE_ARCHIVED on an archived quote; ORDER_CHANGED if the revision is stale"
//	@Failure		422			{object}	dto.ErrorResponse	"No active branch, or an unknown status"
//	@Router			/v1/quotes/{quoteId}/transition [post]
func (h *QuoteHandler) Transition(c *gin.Context) {
	tenant, ok := tenantOf(c)
	if !ok {
		return
	}
	quoteID, ok := pathUUID(c, "quoteId")
	if !ok {
		return
	}
	var body dto.TransitionQuoteRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		RespondBindError(c, err)
		return
	}
	to, err := parseQuoteStatus(body.Status)
	if err != nil {
		Respond(c, err)
		return
	}

	review, err := orderReview(c, nil)
	if err != nil {
		Respond(c, err)
		return
	}
	var quote *domain.Quote
	if guarded, ok := h.quotes.(interface {
		TransitionReviewed(context.Context, domain.Tenant, uuid.UUID, domain.QuoteStatus, domain.OrderReview) (*domain.Quote, error)
	}); ok {
		quote, err = guarded.TransitionReviewed(c.Request.Context(), tenant, quoteID, to, review)
	} else {
		err = domain.ErrNotConfigured
	}
	if err != nil {
		Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, toQuoteResponse(*quote))
}

// Reactivate reopens a closed or expired quote for resend or seller editing.
//
//	@Summary		Reactivate a closed or expired quote
//	@Description	Reopens an accepted, rejected, or expired sent quote. RESEND reuses its frozen version; EDIT
//	@Description	creates a repriced mutable version for seller review. Records the transition.
//	@Tags			quotes
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			X-Branch-Id	header		string					 true	"Active branch"
//	@Param			quoteId		path		string					 true	"Quote id"
//	@Param			body		body		dto.ReactivateQuoteRequest true	"Reactivation mode"
//	@Param		If-Match	header	string	true	"Order revision reviewed by the seller"
//	@Success		200			{object}	dto.QuoteResponse
//	@Failure		400			{object}	dto.ErrorResponse
//	@Failure		401			{object}	dto.ErrorResponse
//	@Failure		404			{object}	dto.ErrorResponse	"No such quote in the selected branch"
//	@Failure		409			{object}	dto.ErrorResponse	"QUOTE_NOT_REACTIVATABLE or QUOTE_ARCHIVED; ORDER_CHANGED if the revision is stale"
//	@Failure		422			{object}	dto.ErrorResponse	"No active branch, or an unknown mode"
//	@Router			/v1/quotes/{quoteId}/reactivate [post]
func (h *QuoteHandler) Reactivate(c *gin.Context) {
	tenant, ok := tenantOf(c)
	if !ok {
		return
	}
	quoteID, ok := pathUUID(c, "quoteId")
	if !ok {
		return
	}
	var body dto.ReactivateQuoteRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		RespondBindError(c, err)
		return
	}
	mode, err := parseQuoteReactivationMode(body.Mode)
	if err != nil {
		Respond(c, err)
		return
	}

	review, err := orderReview(c, nil)
	if err != nil {
		Respond(c, err)
		return
	}
	var quote *domain.Quote
	if guarded, ok := h.quotes.(interface {
		ReactivateReviewed(context.Context, domain.Tenant, uuid.UUID, domain.QuoteReactivationMode, domain.OrderReview) (*domain.Quote, error)
	}); ok {
		quote, err = guarded.ReactivateReviewed(c.Request.Context(), tenant, quoteID, mode, review)
	} else {
		err = domain.ErrNotConfigured
	}
	if err != nil {
		Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, toQuoteResponse(*quote))
}

// Archive boxes a quote away without changing its status.
//
//	@Summary		Archive a quote
//	@Description	Sets the archived flag without changing the quote status.
//	@Tags			quotes
//	@Produce		json
//	@Security		BearerAuth
//	@Param			X-Branch-Id	header		string	true	"Active branch"
//	@Param			quoteId		path		string	true	"Quote id"
//	@Success		200			{object}	dto.QuoteResponse
//	@Failure		401			{object}	dto.ErrorResponse
//	@Failure		404			{object}	dto.ErrorResponse	"No such quote in the selected branch"
//	@Failure		409			{object}	dto.ErrorResponse	"QUOTE_ARCHIVED"
//	@Failure		422			{object}	dto.ErrorResponse	"No active branch"
//	@Router			/v1/quotes/{quoteId}/archive [post]
func (h *QuoteHandler) Archive(c *gin.Context) {
	tenant, ok := tenantOf(c)
	if !ok {
		return
	}
	quoteID, ok := pathUUID(c, "quoteId")
	if !ok {
		return
	}

	quote, err := h.quotes.Archive(c.Request.Context(), tenant, quoteID)
	if err != nil {
		Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, toQuoteResponse(*quote))
}

// Unarchive brings a boxed-away quote back to the list.
//
//	@Summary		Unarchive a quote
//	@Description	Clears the archived flag.
//	@Tags			quotes
//	@Produce		json
//	@Security		BearerAuth
//	@Param			X-Branch-Id	header		string	true	"Active branch"
//	@Param			quoteId		path		string	true	"Quote id"
//	@Success		200			{object}	dto.QuoteResponse
//	@Failure		401			{object}	dto.ErrorResponse
//	@Failure		404			{object}	dto.ErrorResponse	"No such quote or not archived"
//	@Failure		422			{object}	dto.ErrorResponse	"No active branch"
//	@Router			/v1/quotes/{quoteId}/unarchive [post]
func (h *QuoteHandler) Unarchive(c *gin.Context) {
	tenant, ok := tenantOf(c)
	if !ok {
		return
	}
	quoteID, ok := pathUUID(c, "quoteId")
	if !ok {
		return
	}

	quote, err := h.quotes.Unarchive(c.Request.Context(), tenant, quoteID)
	if err != nil {
		Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, toQuoteResponse(*quote))
}

// MarkPaid records «Cobrado» on an accepted sale.
//
//	@Summary		Mark a sale paid
//	@Description	Records who marked the accepted sale paid and when. A fact, not a status; repeating it keeps the first mark. Paying never issues an invoice.
//	@Tags			quotes
//	@Produce		json
//	@Security		BearerAuth
//	@Param			X-Branch-Id	header		string	true	"Active branch"
//	@Param			quoteId		path		string	true	"Quote id"
//	@Success		200			{object}	dto.QuoteResponse
//	@Failure		401			{object}	dto.ErrorResponse
//	@Failure		404			{object}	dto.ErrorResponse	"No such quote in the selected branch"
//	@Failure		409			{object}	dto.ErrorResponse	"QUOTE_NOT_ACCEPTED or QUOTE_ARCHIVED"
//	@Failure		422			{object}	dto.ErrorResponse	"No active branch"
//	@Router			/v1/quotes/{quoteId}/payment [post]
func (h *QuoteHandler) MarkPaid(c *gin.Context) {
	h.closeSale(c, h.quotes.MarkPaid)
}

// UnmarkPaid takes «Cobrado» back from an accepted sale.
//
//	@Summary		Unmark a paid sale
//	@Description	Clears the paid mark of an accepted sale; a paid sale is reopened only after this.
//	@Tags			quotes
//	@Produce		json
//	@Security		BearerAuth
//	@Param			X-Branch-Id	header		string	true	"Active branch"
//	@Param			quoteId		path		string	true	"Quote id"
//	@Success		200			{object}	dto.QuoteResponse
//	@Failure		401			{object}	dto.ErrorResponse
//	@Failure		404			{object}	dto.ErrorResponse	"No such quote in the selected branch"
//	@Failure		409			{object}	dto.ErrorResponse	"QUOTE_NOT_ACCEPTED or QUOTE_ARCHIVED"
//	@Failure		422			{object}	dto.ErrorResponse	"No active branch"
//	@Router			/v1/quotes/{quoteId}/payment [delete]
func (h *QuoteHandler) UnmarkPaid(c *gin.Context) {
	h.closeSale(c, h.quotes.UnmarkPaid)
}

// WaiveInvoice records «No requiere factura» on an accepted sale.
//
//	@Summary		Mark a sale as needing no invoice
//	@Description	Takes the accepted sale out of the invoicing wait. Refused while invoicing is off or the sale has a live invoice; issuing an invoice later clears it.
//	@Tags			quotes
//	@Produce		json
//	@Security		BearerAuth
//	@Param			X-Branch-Id	header		string	true	"Active branch"
//	@Param			quoteId		path		string	true	"Quote id"
//	@Success		200			{object}	dto.QuoteResponse
//	@Failure		401			{object}	dto.ErrorResponse
//	@Failure		404			{object}	dto.ErrorResponse	"No such quote in the selected branch"
//	@Failure		409			{object}	dto.ErrorResponse	"QUOTE_NOT_ACCEPTED, QUOTE_ARCHIVED, ACCOUNT_INVOICING_OFF or QUOTE_ALREADY_INVOICED"
//	@Failure		422			{object}	dto.ErrorResponse	"No active branch"
//	@Router			/v1/quotes/{quoteId}/invoice-waiver [post]
func (h *QuoteHandler) WaiveInvoice(c *gin.Context) {
	h.closeSale(c, h.quotes.WaiveInvoice)
}

// RestoreInvoiceWait undoes «No requiere factura».
//
//	@Summary		Undo «No requiere factura»
//	@Description	The accepted sale waits for its invoice again.
//	@Tags			quotes
//	@Produce		json
//	@Security		BearerAuth
//	@Param			X-Branch-Id	header		string	true	"Active branch"
//	@Param			quoteId		path		string	true	"Quote id"
//	@Success		200			{object}	dto.QuoteResponse
//	@Failure		401			{object}	dto.ErrorResponse
//	@Failure		404			{object}	dto.ErrorResponse	"No such quote in the selected branch"
//	@Failure		409			{object}	dto.ErrorResponse	"QUOTE_NOT_ACCEPTED or QUOTE_ARCHIVED"
//	@Failure		422			{object}	dto.ErrorResponse	"No active branch"
//	@Router			/v1/quotes/{quoteId}/invoice-waiver [delete]
func (h *QuoteHandler) RestoreInvoiceWait(c *gin.Context) {
	h.closeSale(c, h.quotes.RestoreInvoiceWait)
}

// closeSale runs one of the sale-closing writes on the path's quote and answers the quote.
// ConfirmAcceptance confirms an acceptance read from a customer's WhatsApp reply.
//
//	@Summary		Confirm an acceptance read from a reply
//	@Description	Clears the pending confirmation, so the sale can be marked paid and invoiced. Repeating it changes nothing.
//	@Tags			quotes
//	@Produce		json
//	@Security		BearerAuth
//	@Param			X-Branch-Id	header		string	true	"Active branch"
//	@Param			quoteId		path		string	true	"Quote id"
//	@Success		200			{object}	dto.QuoteResponse
//	@Failure		401			{object}	dto.ErrorResponse
//	@Failure		404			{object}	dto.ErrorResponse	"No such quote in the selected branch"
//	@Failure		409			{object}	dto.ErrorResponse	"QUOTE_NOT_ACCEPTED or QUOTE_ARCHIVED"
//	@Failure		422			{object}	dto.ErrorResponse	"No active branch"
//	@Router			/v1/quotes/{quoteId}/acceptance/confirm [post]
func (h *QuoteHandler) ConfirmAcceptance(c *gin.Context) {
	h.closeSale(c, h.quotes.ConfirmAcceptance)
}

// UndoAcceptance returns an acceptance read from a customer's WhatsApp reply to SENT.
//
//	@Summary		Undo an acceptance read from a reply
//	@Description	Moves the quote back to SENT and lets the customer answer again; only while unpaid, uninvoiced and with its send live.
//	@Tags			quotes
//	@Produce		json
//	@Security		BearerAuth
//	@Param			X-Branch-Id	header		string	true	"Active branch"
//	@Param			quoteId		path		string	true	"Quote id"
//	@Success		200			{object}	dto.QuoteResponse
//	@Failure		401			{object}	dto.ErrorResponse
//	@Failure		404			{object}	dto.ErrorResponse	"No such quote in the selected branch"
//	@Failure		409			{object}	dto.ErrorResponse	"QUOTE_ACCEPTANCE_NOT_UNDOABLE, QUOTE_NOT_ACCEPTED or QUOTE_ARCHIVED"
//	@Failure		422			{object}	dto.ErrorResponse	"No active branch"
//	@Router			/v1/quotes/{quoteId}/acceptance/undo [post]
func (h *QuoteHandler) UndoAcceptance(c *gin.Context) {
	h.closeSale(c, h.quotes.UndoAcceptance)
}

// AcceptSentVersion accepts the version a CHANGE_REQUESTED quote's customer was sent.
//
//	@Summary		Accept the sent version
//	@Description	Discards the open draft and accepts the version the customer received, as the seller.
//	@Tags			quotes
//	@Produce		json
//	@Security		BearerAuth
//	@Param			X-Branch-Id	header		string	true	"Active branch"
//	@Param			quoteId		path		string	true	"Quote id"
//	@Success		200			{object}	dto.QuoteResponse
//	@Failure		401			{object}	dto.ErrorResponse
//	@Failure		404			{object}	dto.ErrorResponse	"No such quote in the selected branch"
//	@Failure		409			{object}	dto.ErrorResponse	"QUOTE_NOT_CHANGE_REQUESTED or QUOTE_ARCHIVED"
//	@Failure		422			{object}	dto.ErrorResponse	"No active branch"
//	@Router			/v1/quotes/{quoteId}/accept-sent-version [post]
func (h *QuoteHandler) AcceptSentVersion(c *gin.Context) {
	h.closeSale(c, h.quotes.AcceptSentVersion)
}

func (h *QuoteHandler) closeSale(
	c *gin.Context, write func(context.Context, domain.Tenant, uuid.UUID) (*domain.Quote, error),
) {
	tenant, ok := tenantOf(c)
	if !ok {
		return
	}
	quoteID, ok := pathUUID(c, "quoteId")
	if !ok {
		return
	}
	quote, err := write(c.Request.Context(), tenant, quoteID)
	if err != nil {
		Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, toQuoteResponse(*quote))
}

func parseQuoteStatus(raw string) (domain.QuoteStatus, error) {
	switch domain.QuoteStatus(raw) {
	case domain.QuoteStatusSent, domain.QuoteStatusAccepted, domain.QuoteStatusRejected,
		domain.QuoteStatusChangeRequested:
		return domain.QuoteStatus(raw), nil
	default:
		return "", fmt.Errorf("%w: %q is not a status a seller-action edge may move to",
			domain.ErrInvalidInput, raw)
	}
}

func parseQuoteReactivationMode(raw string) (domain.QuoteReactivationMode, error) {
	switch domain.QuoteReactivationMode(raw) {
	case domain.QuoteReactivationResend, domain.QuoteReactivationEdit:
		return domain.QuoteReactivationMode(raw), nil
	default:
		return "", fmt.Errorf("%w: %q is not a quote reactivation mode", domain.ErrInvalidInput,
			raw)
	}
}

func parseQuoteRecommendationType(raw string) (domain.ProductAlternativeType, error) {
	kind := domain.ProductAlternativeType(raw)
	if kind == domain.ProductAlternativeEconomy || kind == domain.ProductAlternativePremium {
		return kind, nil
	}
	return "", fmt.Errorf("%w: %q is not an ECONOMY or PREMIUM recommendation", domain.ErrInvalidInput, raw)
}

func toPricedQuoteResponse(
	priced domain.PricedQuote, highConfidence decimal.Decimal,
) dto.PricedQuoteResponse {
	unpriced := make(map[uuid.UUID]struct{}, len(priced.UnpricedItemIDs))
	for _, itemID := range priced.UnpricedItemIDs {
		unpriced[itemID] = struct{}{}
	}
	items := make([]dto.QuoteItemResponse, 0, len(priced.Items))
	for _, item := range priced.Items {
		// Valuation has run, so the gap is answered either way rather than left null: true names a
		// line the branch cannot price, false a line that was priced or had nothing to price.
		_, gap := unpriced[item.ID]
		items = append(items, toQuoteItemResponse(item, priced.Alternatives[item.ID], &gap,
			highConfidence))
	}
	return dto.PricedQuoteResponse{
		Quote:   toQuoteResponse(priced.Quote),
		Version: toQuoteVersionResponse(priced.Version),
		Items:   items,
	}
}

func toQuoteResponse(quote domain.Quote) dto.QuoteResponse {
	return dto.QuoteResponse{
		ID: quote.ID, Number: quote.Number, BranchID: quote.BranchID, ClientID: quote.ClientID,
		RFQID:    quote.RFQID,
		SellerID: quote.SellerID, CurrentVersionID: quote.CurrentVersionID,
		CurrentStatus: string(quote.CurrentStatus), ExpiresAt: quote.ExpiresAt,
		ArchivedAt: quote.ArchivedAt, NeedsFollowup: quote.NeedsFollowup,
		FollowupFlaggedAt: quote.FollowupFlaggedAt, CreatedAt: quote.CreatedAt,
		UpdatedAt: quote.UpdatedAt, PaidAt: quote.PaidAt, PaidByUserID: quote.PaidByUserID,
		InvoiceWaivedAt: quote.InvoiceWaivedAt, InvoiceWaivedByUserID: quote.InvoiceWaivedByUserID,
		AcceptanceUnconfirmedAt: quote.AcceptanceUnconfirmedAt,
	}
}

func toQuoteVersionResponse(version domain.QuoteVersion) dto.QuoteVersionResponse {
	return dto.QuoteVersionResponse{
		ID: version.ID, QuoteID: version.QuoteID, AuthorID: version.AuthorID,
		VersionNumber: version.VersionNumber, Currency: version.Currency,
		Total: version.Total.StringFixed(domain.MoneyScale), IsImmutable: version.IsImmutable,
		FrozenAt: version.FrozenAt, Comment: version.Comment, CreatedAt: version.CreatedAt,
	}
}

func toQuoteItemAlternativeResponse(
	alternative domain.QuoteItemAlternative,
) dto.QuoteItemAlternativeResponse {
	var recommendationType *string
	if alternative.RecommendationType != nil {
		value := string(*alternative.RecommendationType)
		recommendationType = &value
	}
	return dto.QuoteItemAlternativeResponse{
		ID: alternative.ID, ProductID: alternative.ProductID, ComboID: alternative.ComboID,
		Type: string(alternative.Type), RecommendationType: recommendationType,
		Origin: string(alternative.Origin), Rank: alternative.Rank,
		ConfidenceScore:  confidenceString(alternative.ConfidenceScore),
		PriceSnapshot:    amountString(alternative.PriceSnapshot),
		ApprovedBySeller: alternative.ApprovedBySeller, ChosenByClient: alternative.ChosenByClient,
		Code: alternative.Code, CanonicalName: alternative.CanonicalName, Unit: alternative.Unit,
	}
}

// toQuoteItemResponse maps one line. pricingUnavailable is nil where nothing has been valued yet,
// which is a different answer from a line the branch can price; highConfidence is the score a
// MATCHED line clears to read as HIGH.
func toQuoteItemResponse(
	item domain.QuoteItem, alternatives []domain.QuoteItemAlternative, pricingUnavailable *bool,
	highConfidence decimal.Decimal,
) dto.QuoteItemResponse {
	var level *string
	if l := domain.ConfidenceLevelOf(item.MatchStatus, item.ConfidenceScore, highConfidence); l != nil {
		value := string(*l)
		level = &value
	}
	return dto.QuoteItemResponse{
		ID: item.ID, VersionID: item.VersionID, ProductID: item.ProductID,
		ProductCode: item.ProductCode, ProductName: item.ProductName,
		ProductUnit:          item.ProductUnit,
		RequestedDescription: item.RequestedDescription,
		Quantity:             item.Quantity.StringFixed(domain.MoneyScale),
		Unit:                 item.Unit,
		UnitPriceSnapshot:    amountString(item.UnitPriceSnapshot),
		MinPriceSnapshot:     amountString(item.MinPriceSnapshot),
		Subtotal:             amountString(item.Subtotal),
		ConfidenceScore:      confidenceString(item.ConfidenceScore),
		ConfidenceLevel:      level,
		MatchStatus:          string(item.MatchStatus),
		Alternatives:         toQuoteItemAlternativeResponses(alternatives),
		PricingUnavailable:   pricingUnavailable,
		QuantityRationale:    item.QuantityRationale,
		UnitMismatch:         domain.UnitsConflict(item.Unit, item.ProductUnit),
		TaughtBySeller:       item.TaughtBySeller,
		CreatedAt:            item.CreatedAt,
	}
}

func toQuoteItemAlternativeResponses(
	alternatives []domain.QuoteItemAlternative,
) []dto.QuoteItemAlternativeResponse {
	responses := make([]dto.QuoteItemAlternativeResponse, 0, len(alternatives))
	for _, alternative := range alternatives {
		responses = append(responses, toQuoteItemAlternativeResponse(alternative))
	}
	return responses
}

func confidenceString(confidence decimal.NullDecimal) *string {
	if !confidence.Valid {
		return nil
	}
	value := confidence.Decimal.StringFixed(4)
	return &value
}
