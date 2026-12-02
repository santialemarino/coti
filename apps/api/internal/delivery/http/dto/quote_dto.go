package dto

import (
	"time"

	"github.com/google/uuid"
)

// PricedQuoteResponse is returned by POST /v1/quotes/{quoteId}/accept-materials. Money and
// quantities are decimal strings; a line with nothing to price keeps all three of them null.
type PricedQuoteResponse struct {
	Quote   QuoteResponse        `json:"quote"`
	Version QuoteVersionResponse `json:"version"`
	Items   []QuoteItemResponse  `json:"items"`
}

// TransitionQuoteRequest is the body for POST /v1/quotes/{quoteId}/transition. status names the
// seller-action edge to move to; it is validated against the state machine by the service.
type TransitionQuoteRequest struct {
	Status string `json:"status" binding:"required"`
}

// ReactivateQuoteRequest is the body for POST /v1/quotes/{quoteId}/reactivate.
type ReactivateQuoteRequest struct {
	Mode string `json:"mode" binding:"required,oneof=RESEND EDIT" enums:"RESEND,EDIT"`
}

// QuoteResponse represents the quote created from one RFQ.
type QuoteResponse struct {
	ID                uuid.UUID  `json:"id"`
	Number            int64      `json:"number"`
	BranchID          uuid.UUID  `json:"branch_id"`
	ClientID          *uuid.UUID `json:"client_id"`
	RFQID             uuid.UUID  `json:"rfq_id"`
	SellerID          *uuid.UUID `json:"seller_id"`
	CurrentVersionID  *uuid.UUID `json:"current_version_id"`
	CurrentStatus     string     `json:"current_status"`
	ExpiresAt         *time.Time `json:"expires_at"`
	ArchivedAt        *time.Time `json:"archived_at"`
	NeedsFollowup     bool       `json:"needs_followup"`
	FollowupFlaggedAt *time.Time `json:"followup_flagged_at"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
	// PaidAt and PaidByUserID record «Cobrado» on an accepted sale; null while it is not paid.
	PaidAt       *time.Time `json:"paid_at"`
	PaidByUserID *uuid.UUID `json:"paid_by_user_id"`
	// InvoiceWaivedAt and InvoiceWaivedByUserID record «No requiere factura».
	InvoiceWaivedAt       *time.Time `json:"invoice_waived_at"`
	InvoiceWaivedByUserID *uuid.UUID `json:"invoice_waived_by_user_id"`
	// AcceptanceUnconfirmedAt marks an acceptance read from a WhatsApp reply that waits for the
	// seller; null otherwise.
	AcceptanceUnconfirmedAt *time.Time `json:"acceptance_unconfirmed_at"`
}

// QuoteVersionResponse represents a reviewable quote version.
type QuoteVersionResponse struct {
	ID            uuid.UUID  `json:"id"`
	QuoteID       uuid.UUID  `json:"quote_id"`
	AuthorID      *uuid.UUID `json:"author_id"`
	VersionNumber int        `json:"version_number"`
	Currency      string     `json:"currency"`
	Total         string     `json:"total"`
	IsImmutable   bool       `json:"is_immutable"`
	FrozenAt      *time.Time `json:"frozen_at"`
	Comment       *string    `json:"comment"`
	CreatedAt     time.Time  `json:"created_at"`
}

// QuoteItemResponse represents one material line in a quote version.
type QuoteItemResponse struct {
	ID                   uuid.UUID  `json:"id"`
	VersionID            uuid.UUID  `json:"version_id"`
	ProductID            *uuid.UUID `json:"product_id"`
	ProductCode          *string    `json:"product_code"`
	ProductName          *string    `json:"product_name"`
	ProductUnit          *string    `json:"product_unit"`
	RequestedDescription string     `json:"requested_description"`
	Quantity             string     `json:"quantity"`
	Unit                 *string    `json:"unit"`
	UnitPriceSnapshot    *string    `json:"unit_price_snapshot"`
	MinPriceSnapshot     *string    `json:"min_price_snapshot"`
	Subtotal             *string    `json:"subtotal"`
	ConfidenceScore      *string    `json:"confidence_score"`
	// ConfidenceLevel is how settled the match reads: HIGH, MEDIUM or LOW, or null when the line
	// was never scored because matching did not run or a person chose the product.
	ConfidenceLevel *string `json:"confidence_level" enums:"HIGH,MEDIUM,LOW"`
	MatchStatus     string  `json:"match_status"`
	// Alternatives are the candidates a flagged line was decided from, best first. A decided line
	// carries none: there is nothing for the seller to choose between.
	Alternatives []QuoteItemAlternativeResponse `json:"alternatives"`
	// PricingUnavailable names a line that matched a product the branch cannot price. It is null
	// until the materials are accepted, because until then no line has been priced at all.
	PricingUnavailable *bool   `json:"pricing_unavailable"`
	QuantityRationale  *string `json:"quantity_rationale"`
	// UnitMismatch marks a line asked for in a unit its product is not sold in, such as bags of a
	// product priced by the cubic metre, so its quantity needs the seller's conversion.
	UnitMismatch bool `json:"unit_mismatch"`
	// TaughtBySeller marks a line decided because a seller already resolved this exact wording to
	// its product.
	TaughtBySeller bool      `json:"taught_by_seller"`
	CreatedAt      time.Time `json:"created_at"`
}

// QuoteItemAlternativeResponse is one candidate or configured recommendation offered for a line.
// recommendation_type is null for matcher and seller candidates.
type QuoteItemAlternativeResponse struct {
	ID                 uuid.UUID  `json:"id"`
	ProductID          *uuid.UUID `json:"product_id"`
	ComboID            *uuid.UUID `json:"combo_id"`
	Type               string     `json:"type"`
	RecommendationType *string    `json:"recommendation_type" enums:"EQUIVALENT,PREMIUM,ECONOMY"`
	Origin             string     `json:"origin"`
	Rank               int        `json:"rank"`
	ConfidenceScore    *string    `json:"confidence_score"`
	PriceSnapshot      *string    `json:"price_snapshot"`
	ApprovedBySeller   bool       `json:"approved_by_seller"`
	ChosenByClient     bool       `json:"chosen_by_client"`
	Code               *string    `json:"code"`
	CanonicalName      *string    `json:"canonical_name"`
	Unit               *string    `json:"unit"`
}

// QuoteAlternativeApprovalRequest records the seller's explicit publication decision.
type QuoteAlternativeApprovalRequest struct {
	ApprovedBySeller *bool `json:"approved_by_seller" binding:"required"`
}

// SetQuoteItemRecommendationRequest selects the product in one quote item's recommendation slot.
// SaveToCatalog also replaces that product's matching catalog recommendation.
type SetQuoteItemRecommendationRequest struct {
	ProductID     uuid.UUID `json:"product_id" binding:"required"`
	SaveToCatalog bool      `json:"save_to_catalog"`
}

// QuoteDeliveryPresetResponse is what a send dialog preselects and what the send cycle already reached.
type QuoteDeliveryPresetResponse struct {
	Source     string   `json:"source" enums:"VERSION,PREVIOUS_VERSION,CLIENT_LAST,NONE"`
	Phones     []string `json:"phones"`
	Emails     []string `json:"emails"`
	UsedPhones []string `json:"used_phones"`
	UsedEmails []string `json:"used_emails"`
}

// QuoteSendRequest selects delivery destinations and an optional validity override. Mode names the
// seller action; without it the quote's status decides between a first send and a resend.
type QuoteSendRequest struct {
	VersionID         *uuid.UUID                   `json:"version_id,omitempty"`
	Mode              string                       `json:"mode" binding:"omitempty,oneof=FIRST OTHER_MEDIUM RESEND FOLLOWUP"`
	RecipientPhones   []string                     `json:"recipient_phones" binding:"max=20,dive,max=32"`
	RecipientEmails   []string                     `json:"recipient_emails" binding:"max=20,dive,email,max=255"`
	OtherChannelsOnly bool                         `json:"other_channels_only"`
	FollowupMessage   *string                      `json:"followup_message" binding:"omitempty,min=1,max=2000"`
	ClientAssociation *AssociateQuoteClientRequest `json:"client_association"`
	RecipientPhone    string                       `json:"recipient_phone"`
	EmailDelivery     *QuoteEmailDeliveryRequest   `json:"email_delivery"`
	ExpiryDays        *int                         `json:"expiry_days"`
}

// QuoteEmailDeliveryRequest is the optional independent email destination.
type QuoteEmailDeliveryRequest struct {
	Address string `json:"address" binding:"required"`
}

// QuoteSendResponse reports each independent channel outcome after the database commit.
type QuoteSendResponse struct {
	QuoteID       uuid.UUID               `json:"quote_id"`
	VersionID     uuid.UUID               `json:"version_id"`
	CurrentStatus string                  `json:"current_status"`
	ExpiresAt     *time.Time              `json:"expires_at"`
	Deliveries    []QuoteDeliveryResponse `json:"deliveries"`
}

// QuoteDeliveryResponse reports one channel-specific send.
type QuoteDeliveryResponse struct {
	ID             uuid.UUID  `json:"id"`
	Channel        string     `json:"channel"`
	Destination    string     `json:"destination"`
	TrackingStatus string     `json:"tracking_status"`
	PublicURL      string     `json:"public_url"`
	SentAt         *time.Time `json:"sent_at"`
}

// PublicQuoteSendResponse exposes immutable content only while the delivery token is active and
// the quote is not archived.
type PublicQuoteSendResponse struct {
	Status    string                              `json:"status" enums:"ACTIVE,EXPIRED,UNAVAILABLE"`
	ExpiresAt time.Time                           `json:"expires_at"`
	Quote     *QuoteRepresentationPayloadResponse `json:"quote,omitempty"`
	Message   *string                             `json:"message,omitempty"`
	PDFURL    *string                             `json:"pdf_url,omitempty"`
	// CustomerStatus is the answer this token already received, present only when the
	// customer responded through the link.
	CustomerStatus *string `json:"customer_status,omitempty"`
	// AcceptedVersion marks a quote shown as the customer accepted it, with their chosen alternatives.
	AcceptedVersion bool `json:"accepted_version,omitempty"`
	// InReview is an acceptance read from the customer's reply that the supplier has not
	// confirmed yet.
	InReview bool `json:"in_review"`
}

// PublicQuoteActionRequest is the customer's response to the frozen quote.
type PublicQuoteActionRequest struct {
	Type       string                                   `json:"type" binding:"required"`
	Message    *string                                  `json:"message"`
	Selections []PublicQuoteAlternativeSelectionRequest `json:"selections"`
}

// PublicQuoteAlternativeSelectionRequest elects a seller-approved alternative for one sent line.
type PublicQuoteAlternativeSelectionRequest struct {
	ItemID        uuid.UUID `json:"item_id" binding:"required"`
	AlternativeID uuid.UUID `json:"alternative_id" binding:"required"`
}

// PublicQuoteSelectionPreviewRequest is the body for POST /v1/customer/quote-sends/{token}/preview.
type PublicQuoteSelectionPreviewRequest struct {
	Selections []PublicQuoteAlternativeSelectionRequest `json:"selections"`
}

// PublicQuoteSelectionPreviewResponse returns the deterministic price of a tentative selection.
type PublicQuoteSelectionPreviewResponse struct {
	Quote    QuoteRepresentationPayloadResponse `json:"quote"`
	Subtotal string                             `json:"subtotal"`
}

// PublicQuoteActionResponse reports the recorded answer and the status the quote settled on. When
// the answer did not move the quote (version already superseded), quote_status stays unchanged.
type PublicQuoteActionResponse struct {
	CustomerStatus string    `json:"customer_status"`
	CreatedAt      time.Time `json:"created_at"`
	QuoteStatus    *string   `json:"quote_status"`
	Total          *string   `json:"total,omitempty"`
}

// QuoteRepresentationResponse is one authenticated immutable output bundle.
type QuoteRepresentationResponse struct {
	ID             uuid.UUID                          `json:"representation_id"`
	QuoteID        uuid.UUID                          `json:"quote_id"`
	VersionID      uuid.UUID                          `json:"version_id"`
	CreatedAt      time.Time                          `json:"created_at"`
	Quote          QuoteRepresentationPayloadResponse `json:"quote"`
	MessagePreview string                             `json:"message_preview"`
	PDFURL         string                             `json:"pdf_url"`
}

// QuoteRepresentationPayloadResponse is the versioned client-safe quote document.
type QuoteRepresentationPayloadResponse struct {
	Reference     string                                `json:"reference"`
	VersionNumber int                                   `json:"version_number"`
	ApprovedAt    time.Time                             `json:"approved_at"`
	Currency      string                                `json:"currency"`
	Supplier      QuoteRepresentationSupplierResponse   `json:"supplier"`
	Branch        QuoteRepresentationBranchResponse     `json:"branch"`
	Customer      QuoteRepresentationCustomerResponse   `json:"customer"`
	Items         []QuoteRepresentationItemResponse     `json:"items"`
	Discounts     []QuoteRepresentationDiscountResponse `json:"discounts"`
	Total         string                                `json:"total"`
	ValidityNote  string                                `json:"validity_note"`
}

// QuoteRepresentationSupplierResponse is the public supplier identity.
type QuoteRepresentationSupplierResponse struct {
	Name       string  `json:"name"`
	LegalName  *string `json:"legal_name,omitempty"`
	TaxID      *string `json:"tax_id,omitempty"`
	BrandColor string  `json:"brand_color"`
	LogoURL    *string `json:"logo_url,omitempty"`
}

// QuoteRepresentationBranchResponse is the public branch identity.
type QuoteRepresentationBranchResponse struct {
	Name     string  `json:"name"`
	Address  *string `json:"address,omitempty"`
	WhatsApp *string `json:"whatsapp,omitempty"`
	Email    *string `json:"email,omitempty"`
}

// QuoteRepresentationCustomerResponse is the minimal public customer identity.
type QuoteRepresentationCustomerResponse struct {
	Name *string `json:"name,omitempty"`
}

// QuoteRepresentationItemResponse is one priced public line.
type QuoteRepresentationItemResponse struct {
	ID                   uuid.UUID                                `json:"id"`
	RequestedDescription string                                   `json:"requested_description"`
	ProductCode          *string                                  `json:"product_code,omitempty"`
	ProductName          string                                   `json:"product_name"`
	Quantity             string                                   `json:"quantity"`
	Unit                 *string                                  `json:"unit,omitempty"`
	UnitPrice            string                                   `json:"unit_price"`
	Subtotal             string                                   `json:"subtotal"`
	Alternatives         []QuoteRepresentationAlternativeResponse `json:"alternatives"`
}

// QuoteRepresentationAlternativeResponse is one approved public alternative.
type QuoteRepresentationAlternativeResponse struct {
	ID                 uuid.UUID `json:"id"`
	Code               *string   `json:"code,omitempty"`
	Name               string    `json:"name"`
	Unit               *string   `json:"unit,omitempty"`
	UnitPrice          string    `json:"unit_price"`
	RecommendationType *string   `json:"recommendation_type,omitempty" enums:"EQUIVALENT,PREMIUM,ECONOMY"`
	Selectable         bool      `json:"selectable"`
}

// QuoteRepresentationDiscountResponse is one applied public discount.
type QuoteRepresentationDiscountResponse struct {
	Description string `json:"description"`
	Amount      string `json:"amount"`
}

// QuoteFollowupDraftResponse is a follow-up message drafted for the seller to edit and send.
type QuoteFollowupDraftResponse struct {
	TemplateConfigured bool   `json:"template_configured"`
	Message            string `json:"message"`
}
