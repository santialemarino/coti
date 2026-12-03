package dto

import (
	"time"

	"github.com/google/uuid"
)

// CreateRfqRequest is the body for POST /v1/rfqs. raw_text and items are both
// optional, but at least one must be present.
type CreateRfqRequest struct {
	ReplacesFailedRFQID *uuid.UUID             `json:"replaces_failed_rfq_id,omitempty"`
	RawText             *string                `json:"raw_text"`
	WorkType            *string                `json:"work_type"`
	ClientLabel         *string                `json:"client_label"`
	SellerID            *uuid.UUID             `json:"seller_id"`
	Items               []CreateRfqItemRequest `json:"items" binding:"omitempty,dive"`
}

// CreateRfqItemRequest is one structured line of a manual entry.
type CreateRfqItemRequest struct {
	ProductID            *uuid.UUID `json:"product_id"`
	RequestedDescription string     `json:"requested_description" binding:"required,min=1,max=512"`
	Quantity             string     `json:"quantity" binding:"required,numeric"`
	Unit                 *string    `json:"unit" binding:"omitempty,max=64"`
}

// AssignSellerRequest is the body for PUT /v1/rfqs/{rfqId}/seller: the seller_id to put on the
// order, or null to leave it unassigned. Admin-only on the route; the seller must serve the
// order's own branch unless the id is the caller themself.
type AssignSellerRequest struct {
	SellerID *uuid.UUID `json:"seller_id"`
}

// RfqResponse is one RFQ as returned by the creation endpoint.
type RfqResponse struct {
	ID          uuid.UUID `json:"id"`
	BranchID    uuid.UUID `json:"branch_id"`
	ClientLabel *string   `json:"client_label"`
	ChannelID   uuid.UUID `json:"channel_id"`
	RawText     *string   `json:"raw_text"`
	Status      string    `json:"status"`
	WorkType    *string   `json:"work_type"`
	ReceivedAt  time.Time `json:"received_at"`
	CreatedAt   time.Time `json:"created_at"`
}

// CreateRfqResponse is returned by POST /v1/rfqs.
type CreateRfqResponse struct {
	Rfq   RfqResponse   `json:"rfq"`
	Quote QuoteResponse `json:"quote"`
}

// RfqListItemResponse is one row of the RFQ list the Backoffice dashboard consumes.
type RfqListItemResponse struct {
	Revision       int64      `json:"revision"`
	ID             uuid.UUID  `json:"id"`
	ClientID       *uuid.UUID `json:"client_id"`
	Client         *string    `json:"client"`
	CreatedAt      time.Time  `json:"created_at"`
	WaitingSince   time.Time  `json:"waiting_since"`
	LastActivityAt time.Time  `json:"last_activity_at"`
	Stale          bool       `json:"stale"`
	Channel        string     `json:"channel"`
	SellerID       *uuid.UUID `json:"seller_id"`
	Seller         string     `json:"seller"`
	BranchID       uuid.UUID  `json:"branch_id"`
	Branch         string     `json:"branch"`
	QuoteID        *uuid.UUID `json:"quote_id"`
	QuoteNumber    *int64     `json:"quote_number"`
	ItemCount      int        `json:"item_count"`
	// ReviewCount is how many of the current version's lines matching left for the seller.
	ReviewCount   int        `json:"review_count"`
	Total         *string    `json:"total"`
	Status        string     `json:"status"`
	ArchivedAt    *time.Time `json:"archived_at"`
	NeedsFollowup bool       `json:"needs_followup"`
	// FollowupFlaggedAt is when the quote was flagged for follow-up; null while it is not.
	FollowupFlaggedAt *time.Time `json:"followup_flagged_at"`
	// PaidAt and PaidBy (the user's name) record «Cobrado»; null while the sale is not paid.
	PaidAt *time.Time `json:"paid_at"`
	PaidBy *string    `json:"paid_by"`
	// InvoiceWaivedAt and InvoiceWaivedBy record «No requiere factura»; null while it is not set.
	InvoiceWaivedAt *time.Time `json:"invoice_waived_at"`
	InvoiceWaivedBy *string    `json:"invoice_waived_by"`
	// Invoiced is whether an issued invoice no credit note cancelled stands for the sale.
	Invoiced bool `json:"invoiced"`
	// InvoicePending is whether a voucher of the sale still waits for ARCA's answer.
	InvoicePending bool `json:"invoice_pending"`
	// SaleComplete is whether the sale is closed: accepted, paid, and invoiced or waived, or the
	// account does not invoice with Coti.
	SaleComplete bool `json:"sale_complete"`
	// AcceptanceUnconfirmed is an acceptance read from the customer's reply waiting for the seller.
	AcceptanceUnconfirmed bool `json:"acceptance_unconfirmed"`
	// CustomerReply is the latest unread reply on a SENT quote that changed nothing; null when none.
	CustomerReply        *CustomerReplyResponse `json:"customer_reply"`
	UnreadHeldMaterialAt *time.Time             `json:"unread_held_material_at,omitempty"`
	// ViewedAt is when the customer first saw a delivery of the quote; null until they did.
	ViewedAt *time.Time `json:"viewed_at"`
	// ExpiresAt is when the latest sent delivery expires; null until one was sent.
	ExpiresAt *time.Time `json:"expires_at"`
	// LastDeliveryStatus is how the latest message carrying the quote went: SENT, DELIVERED, VIEWED or FAILED.
	LastDeliveryStatus *string `json:"last_delivery_status"`
}

// CustomerReplyResponse is a reply that left a SENT quote as it was, waiting for the seller.
type CustomerReplyResponse struct {
	Reason          string    `json:"reason" enums:"CUSTOMER_ACCEPTS,CUSTOMER_REJECTS,CUSTOMER_QUESTION,NO_REQUEST"`
	ReplyAcceptance *string   `json:"reply_acceptance" enums:"SIGNAL"`
	CreatedAt       time.Time `json:"created_at"`
}

// ReadHeldMaterialRequest identifies the newest material the seller saw.
type ReadHeldMaterialRequest struct {
	SeenThrough time.Time `json:"seen_through" binding:"required"`
}

// ReadCustomerReplyRequest names the newest reply the seller saw: later ones stay unread.
type ReadCustomerReplyRequest struct {
	SeenUntil *time.Time `json:"seen_until" binding:"required"`
}

// CreateTextRFQDraftRequest is the body for POST /v1/rfqs/text-drafts.
type CreateTextRFQDraftRequest struct {
	ChannelID   uuid.UUID  `json:"channel_id" binding:"required"`
	ClientID    *uuid.UUID `json:"client_id"`
	ClientLabel *string    `json:"client_label" binding:"omitempty,max=255"`
	RawText     string     `json:"raw_text" binding:"required,min=1"`
	WorkType    *string    `json:"work_type" binding:"omitempty,max=255"`
}

// CreateFileRFQDraftForm is the multipart form for POST /v1/rfqs/file-drafts. The file rides
// the "file" part; these are the fields beside it. The ids are strings because a uuid.UUID is
// a byte array, which the form binder reads as a collection rather than one value.
type CreateFileRFQDraftForm struct {
	ChannelID   string  `form:"channel_id" binding:"required,uuid"`
	ClientID    string  `form:"client_id" binding:"omitempty,uuid"`
	ClientLabel *string `form:"client_label" binding:"omitempty,max=255"`
	WorkType    *string `form:"work_type" binding:"omitempty,max=255"`
	Note        *string `form:"note"`
}

// CreateWhatsAppMockRFQDraftRequest is the body for POST /v1/dev/whatsapp/messages.
type CreateWhatsAppMockRFQDraftRequest struct {
	ChannelID   *uuid.UUID `json:"channel_id"`
	From        string     `json:"from" binding:"required,min=1,max=64"`
	ProfileName *string    `json:"profile_name" binding:"omitempty,max=160"`
	Text        string     `json:"text" binding:"required,min=1"`
}

// TextRFQDraftResponse is returned by POST /v1/rfqs/text-drafts.
type TextRFQDraftResponse struct {
	RFQ     RFQResponse           `json:"rfq"`
	Quote   *QuoteResponse        `json:"quote"`
	Version *QuoteVersionResponse `json:"version"`
	Items   []QuoteItemResponse   `json:"items"`
}

// RFQResponse represents the source request stored from client input.
type RFQResponse struct {
	ID          uuid.UUID  `json:"id"`
	BranchID    uuid.UUID  `json:"branch_id"`
	ClientID    *uuid.UUID `json:"client_id"`
	ChannelID   uuid.UUID  `json:"channel_id"`
	RawText     *string    `json:"raw_text"`
	Status      string     `json:"status"`
	WorkType    *string    `json:"work_type"`
	ClientLabel *string    `json:"client_label"`
	ReceivedAt  time.Time  `json:"received_at"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// RFQAttachmentResponse is one stored file on an RFQ.
type RFQAttachmentResponse struct {
	ID               uuid.UUID `json:"id"`
	RFQID            uuid.UUID `json:"rfq_id"`
	Type             string    `json:"type"`
	ProcessingStatus string    `json:"processing_status"`
	URL              string    `json:"url"`
	ExpiresAt        time.Time `json:"expires_at"`
	CreatedAt        time.Time `json:"created_at"`
	OriginalFilename *string   `json:"original_filename"`
}

// RFQAttachmentListResponse is returned by GET /v1/rfqs/{rfqId}/attachments.
type RFQAttachmentListResponse struct {
	Attachments []RFQAttachmentResponse `json:"attachments"`
}

// SplitOrderResponse is the other open order the same sender opened shortly before or after.
type SplitOrderResponse struct {
	RFQID       uuid.UUID `json:"rfq_id"`
	QuoteNumber *int64    `json:"quote_number"`
	CreatedAt   time.Time `json:"created_at"`
}

// SplitAppendedResponse is the order a split moved the later messages into.
type SplitAppendedResponse struct {
	RFQID uuid.UUID `json:"rfq_id"`
}

// RFQOrderChoiceResponse describes a delivered WhatsApp question awaiting a reply.
type RFQOrderChoiceResponse struct {
	Status           string    `json:"status"`
	PromptSentAt     time.Time `json:"prompt_sent_at"`
	ExpiresAt        time.Time `json:"expires_at"`
	OtherQuoteNumber int64     `json:"other_quote_number"`
}

// RfqDetailResponse is returned by GET /v1/rfqs/{rfqId}. It includes the RFQ
// list item projection plus the full quote, version, items, alternatives, discounts,
// the change-request diff when one applies, and the customer responses the versions received.
type RfqDetailResponse struct {
	Revision         int64                   `json:"revision"`
	OrderChoice      *RFQOrderChoiceResponse `json:"order_choice,omitempty"`
	SplitFrom        *SplitOrderResponse     `json:"split_from,omitempty"`
	IntakeAppendedAt *time.Time              `json:"intake_appended_at,omitempty"`
	// BoughtProductIDs are the products offered on doubtful lines that the client bought before.
	BoughtProductIDs []uuid.UUID `json:"bought_product_ids,omitempty"`
	// LearnedItems maps a line id to the seller corrections that taught the learned synonym it is
	// worded as.
	LearnedItems         map[uuid.UUID]int                         `json:"learned_items,omitempty"`
	PublicContact        *PublicRFQContactResponse                 `json:"public_contact,omitempty"`
	OriginalText         *string                                   `json:"original_text,omitempty"`
	PublicAttachments    []RFQAttachmentResponse                   `json:"public_attachments,omitempty"`
	Rfq                  RfqListItemResponse                       `json:"rfq"`
	InboundWhatsAppPhone *string                                   `json:"inbound_whatsapp_phone"`
	InboundEmail         *string                                   `json:"inbound_email"`
	Quote                *QuoteResponse                            `json:"quote"`
	Version              *QuoteVersionResponse                     `json:"version"`
	Items                []QuoteItemResponse                       `json:"items"`
	Alternatives         map[string][]QuoteItemAlternativeResponse `json:"alternatives"`
	RFQHistory           []RFQStatusChangeResponse                 `json:"rfq_status_history"`
	QuoteHistory         []QuoteStatusChangeResponse               `json:"quote_status_history"`
	Deliveries           []QuoteSendTrackingResponse               `json:"deliveries"`
	Discounts            []QuoteDiscountResponse                   `json:"discounts"`
	ChangesRequested     *ChangeRequestDiffResponse                `json:"changes_requested,omitempty"`
	ClientActions        []ClientActionResponse                    `json:"client_actions"`
	Conversation         *ConversationResponse                     `json:"conversation,omitempty"`
	// AcceptedByReply is a quote standing ACCEPTED on an acceptance read from the customer's reply.
	AcceptedByReply bool `json:"accepted_by_reply"`
	// NameSuggestion is present only while the order's declared name is worth offering the seller.
	NameSuggestion *RFQNameSuggestionResponse `json:"name_suggestion,omitempty"`
}

// RFQNameSuggestionResponse is the customer name the AI read in an order, for the seller to apply.
// twin_client_id is another profile already carrying the name, to merge with instead of renaming.
type RFQNameSuggestionResponse struct {
	Name         string     `json:"name"`
	TwinClientID *uuid.UUID `json:"twin_client_id" extensions:"x-nullable"`
}

// ClientActionResponse is one customer response the quote's versions received. version_number
// names the frozen version the answer pinned, which is the one the client actually looked at.
type ClientActionResponse struct {
	ID            uuid.UUID `json:"id"`
	VersionID     uuid.UUID `json:"version_id"`
	VersionNumber int       `json:"version_number"`
	Type          string    `json:"type"`
	Comment       *string   `json:"comment"`
	CreatedAt     time.Time `json:"created_at"`
	// ReopenedAt is when the seller reactivated the quote after this answer; null while it stands.
	ReopenedAt *time.Time `json:"reopened_at"`
}

// RFQStatusChangeResponse is one recorded transition on the RFQ status cache.
type RFQStatusChangeResponse struct {
	ID             uuid.UUID  `json:"id"`
	RFQID          uuid.UUID  `json:"rfq_id"`
	PreviousStatus *string    `json:"previous_status"`
	NewStatus      string     `json:"new_status"`
	UserID         *uuid.UUID `json:"user_id"`
	ChangedAt      time.Time  `json:"changed_at"`
	CreatedAt      time.Time  `json:"created_at"`
}

// QuoteStatusChangeResponse is one recorded transition on quote.current_status.
type QuoteStatusChangeResponse struct {
	ID             uuid.UUID  `json:"id"`
	QuoteID        uuid.UUID  `json:"quote_id"`
	PreviousStatus *string    `json:"previous_status"`
	NewStatus      string     `json:"new_status"`
	UserID         *uuid.UUID `json:"user_id"`
	ChangedAt      time.Time  `json:"changed_at"`
	CreatedAt      time.Time  `json:"created_at"`
}

// QuoteSendTrackingResponse is one delivery attempt shown in the RFQ detail tracking panel.
type QuoteSendTrackingResponse struct {
	Purpose        string     `json:"purpose"`
	ID             uuid.UUID  `json:"id"`
	VersionID      uuid.UUID  `json:"version_id"`
	OperationID    uuid.UUID  `json:"operation_id"`
	Channel        string     `json:"channel"`
	Destination    string     `json:"destination"`
	Format         string     `json:"format"`
	TrackingStatus string     `json:"tracking_status"`
	PublicURL      string     `json:"public_url"`
	SentAt         *time.Time `json:"sent_at"`
	ExpiresAt      *time.Time `json:"expires_at"`
	CreatedAt      time.Time  `json:"created_at"`
}

// ChangeRequestDiffResponse is the frozen-vs-draft comparison the detail screen renders for a
// CHANGE_REQUESTED quote with a frozen predecessor.
type ChangeRequestDiffResponse struct {
	Reason *string `json:"reason"`
	// Lines pairs each sent line with the draft line copied from it, then the lines the draft added.
	Lines          []DiffLineResponse       `json:"lines"`
	Discounts      []DiffDiscountResponse   `json:"discounts"`
	OriginalTotal  string                   `json:"original_total"`  // decimal string, never float.
	RequestedTotal string                   `json:"requested_total"` // decimal string, never float.
	Handler        *HandlerDecisionResponse `json:"handler,omitempty"`
	// ClientMessages is every message the customer sent since the version they answered went out.
	ClientMessages []ClientMessageResponse `json:"client_messages"`
}

// ConversationResponse is a quote's messages after a send, grouped by the batch that carried them.
type ConversationResponse struct {
	Batches []ConversationBatchResponse `json:"batches"`
	// Pending are the messages of a window still open, not yet handed to the handler.
	Pending []ConversationMessageResponse `json:"pending"`
	// SellerMessages are the quote's sends; the public link reads as a placeholder.
	SellerMessages      []ConversationMessageResponse `json:"seller_messages"`
	CanDiscardAIChanges bool                          `json:"can_discard_ai_changes"`
}

// ConversationBatchResponse is one closed window and what the handler did with it.
type ConversationBatchResponse struct {
	ID            uuid.UUID                     `json:"id"`
	Status        string                        `json:"status" enums:"CLOSED,PROCESSING,PROCESSED,FAILED"`
	ClosedAt      *time.Time                    `json:"closed_at"`
	FailureReason *string                       `json:"failure_reason" enums:"UNPROCESSABLE,ATTEMPTS_EXHAUSTED"`
	Retryable     bool                          `json:"retryable"`
	Messages      []ConversationMessageResponse `json:"messages"`
	Decision      *ConversationDecisionResponse `json:"decision"`
}

// ConversationMessageResponse is one message of a quote's conversation, as received.
type ConversationMessageResponse struct {
	Channel    *string   `json:"channel,omitempty" enums:"WHATSAPP,EMAIL,WEBAPP,MANUAL_ENTRY"`
	Author     string    `json:"author" enums:"CLIENT,SELLER,SYSTEM"`
	Body       string    `json:"body"`
	ReceivedAt time.Time `json:"received_at"`
	// OtherLiveQuotes is how many other open quotes the client had when this message arrived.
	OtherLiveQuotes int `json:"other_live_quotes,omitempty"`
}

// ConfirmSuggestedRequest names the ambiguous lines to settle with their proposed products.
type ConfirmSuggestedRequest struct {
	ItemIDs []uuid.UUID `json:"item_ids" binding:"required,min=1,max=200"`
}

// ConfirmSuggestedResponse is the lines that were settled.
type ConfirmSuggestedResponse struct {
	QuoteEditResponse
	ItemIDs []uuid.UUID `json:"item_ids"`
}

// ConversationDecisionResponse is the handler's run on a batch and the seller's decision on it.
type ConversationDecisionResponse struct {
	AcceptanceHolds []string `json:"acceptance_holds,omitempty"`
	Interpretation  string   `json:"interpretation"`
	Outcome         string   `json:"outcome" enums:"APPLIED,NO_MATCH"`
	NoMatchReason   *string  `json:"no_match_reason" enums:"REQUIRES_SELLER,AI_DISABLED,PROPOSAL_REFUSED,PIPELINE_EXHAUSTED,PROMOTION_NOT_EARNED,CUSTOMER_ACCEPTS,CUSTOMER_REJECTS,CUSTOMER_QUESTION,NO_REQUEST,NEW_ORDER"`
	SellerDecision  *string  `json:"seller_decision" enums:"APPROVED_AS_IS,EDITED,REJECTED,MANUAL_OVERRIDE"`
	// StrategiesTried are the recipes run for a complex goal, in run order.
	StrategiesTried []string                   `json:"strategies_tried" enums:"FIND_CHEAPER_ALTERNATIVES,IMPROVE_QUALITY,ADAPT_TO_REACH_DISCOUNT"`
	Adaptation      *HandlerAdaptationResponse `json:"adaptation"`
	DecidedAt       *time.Time                 `json:"decided_at"`
	CreatedAt       time.Time                  `json:"created_at"`
}

// ClientMessageResponse is one message the customer wrote, as received.
type ClientMessageResponse struct {
	Body       string    `json:"body"`
	ReceivedAt time.Time `json:"received_at"`
}

// HandlerDecisionResponse is the latest conversation handler decision on the draft: what the
// customer wrote, how the AI read it, and why it was left to the seller when it was.
type HandlerDecisionResponse struct {
	ClientInput    string  `json:"client_input"`
	Interpretation string  `json:"interpretation"`
	Outcome        string  `json:"outcome" enums:"APPLIED,NO_MATCH"`
	NoMatchReason  *string `json:"no_match_reason" enums:"REQUIRES_SELLER,AI_DISABLED,PROPOSAL_REFUSED,PIPELINE_EXHAUSTED,PROMOTION_NOT_EARNED,CUSTOMER_ACCEPTS,CUSTOMER_REJECTS,CUSTOMER_QUESTION,NO_REQUEST,NEW_ORDER"`
	SellerDecision *string `json:"seller_decision" enums:"APPROVED_AS_IS,EDITED,REJECTED,MANUAL_OVERRIDE"`
	// StrategiesTried are the recipes run for a complex goal, in run order.
	StrategiesTried []string                   `json:"strategies_tried" enums:"FIND_CHEAPER_ALTERNATIVES,IMPROVE_QUALITY,ADAPT_TO_REACH_DISCOUNT"`
	Adaptation      *HandlerAdaptationResponse `json:"adaptation"`
	CreatedAt       time.Time                  `json:"created_at"`
}

// HandlerAdaptationResponse is the quantities the AI raised to reach a promotion, with the totals
// the engine computed before and after. Quantities and totals are decimal strings.
type HandlerAdaptationResponse struct {
	Lines       []HandlerAdaptedLineResponse `json:"lines"`
	TotalBefore string                       `json:"total_before"`
	TotalAfter  string                       `json:"total_after"`
	// TotalRaised is true when the customer asked for the promotion and reaching it costs more.
	TotalRaised bool `json:"total_raised"`
}

// HandlerAdaptedLineResponse is one line raised to reach a promotion.
type HandlerAdaptedLineResponse struct {
	ItemID        uuid.UUID `json:"item_id"`
	Description   string    `json:"description"`
	FromQuantity  string    `json:"from_quantity"`
	ToQuantity    string    `json:"to_quantity"`
	PromotionID   uuid.UUID `json:"promotion_id"`
	PromotionName string    `json:"promotion_name"`
}

// DiffLineResponse is one compared line: the sent side, the draft side, or both.
type DiffLineResponse struct {
	Change    string                `json:"change" enums:"UNCHANGED,MODIFIED,ADDED,REMOVED"`
	Original  *DiffLineItemResponse `json:"original"`
	Requested *DiffLineItemResponse `json:"requested"`
}

// DiffLineItemResponse is one side of a compared line. Quantity and UnitPrice are decimal strings.
type DiffLineItemResponse struct {
	Description string  `json:"description"`
	ProductName *string `json:"product_name"`
	Quantity    string  `json:"quantity"`
	Unit        *string `json:"unit"`
	UnitPrice   *string `json:"unit_price"`
}

// DiffDiscountResponse is one discount of the comparison, paired by promotion, else by name.
type DiffDiscountResponse struct {
	Change    string                    `json:"change" enums:"UNCHANGED,MODIFIED,ADDED,REMOVED"`
	Name      string                    `json:"name"`
	Original  *DiffDiscountSideResponse `json:"original"`
	Requested *DiffDiscountSideResponse `json:"requested"`
}

// DiffDiscountSideResponse is a discount's money and suppression on one side of the comparison.
type DiffDiscountSideResponse struct {
	Amount     string `json:"amount"`
	Suppressed bool   `json:"suppressed"`
	Origin     string `json:"origin" enums:"AUTOMATIC,AI_ADAPTATION,MANUAL_SELLER"`
}

// QuoteDiscountResponse is one discount application on the quote's current version.
// ActionType and ActionValue surface the raw seller-typed rule: a MANUAL_SELLER percentage
// row reports its rate, so the UI can render how the amount was produced. ItemIDs are the
// covered lines for an ITEM/ITEM_SET discount, filled on the detail response only.
type QuoteDiscountResponse struct {
	ID                 uuid.UUID   `json:"id"`
	QuoteVersionID     uuid.UUID   `json:"quote_version_id"`
	PromotionID        *uuid.UUID  `json:"promotion_id"`
	PromotionName      *string     `json:"promotion_name"`
	ConditionType      string      `json:"condition_type"`
	Scope              string      `json:"scope"`
	Origin             string      `json:"origin"`
	Amount             string      `json:"amount"`
	ActionType         string      `json:"action_type"`
	ActionValue        *string     `json:"action_value"`
	ItemIDs            []uuid.UUID `json:"item_ids"`
	Description        *string     `json:"description"`
	SuppressedBySeller bool        `json:"suppressed_by_seller"`
	CreatedAt          time.Time   `json:"created_at"`
}

// CreateDiscountRequest is the body for POST /v1/quotes/{quoteId}/discounts. Only
// seller-typed discounts are accepted here; the engine's own rows are computed and written
// by the sweep, not by a seller. Value is a fixed amount or a percentage depending on
// action_type; item_ids scope the discount to lines (empty for a TOTAL scope).
type CreateDiscountRequest struct {
	Description string   `json:"description" binding:"required,min=1,max=512"`
	ActionType  string   `json:"action_type" binding:"required,oneof=FIXED_AMOUNT PERCENTAGE"`
	Value       string   `json:"value" binding:"required,numeric"`
	Scope       string   `json:"scope" binding:"required,oneof=TOTAL ITEM ITEM_SET"`
	ItemIDs     []string `json:"item_ids"`
}

// UpdateDiscountRequest is the body for PATCH /v1/quotes/{quoteId}/discounts/{discountId}.
// All fields are optional: only present fields are written.
type UpdateDiscountRequest struct {
	Value              *string  `json:"value" binding:"omitempty,numeric"`
	ActionType         *string  `json:"action_type" binding:"omitempty,oneof=FIXED_AMOUNT PERCENTAGE"`
	Scope              *string  `json:"scope" binding:"omitempty,oneof=TOTAL ITEM ITEM_SET"`
	ItemIDs            []string `json:"item_ids"`
	Description        *string  `json:"description" binding:"omitempty,min=1,max=512"`
	SuppressedBySeller *bool    `json:"suppressed_by_seller"`
}

// UpdateQuoteItemRequest is the body for PATCH /v1/quotes/{quoteId}/items/{itemId}. All fields
// are optional: only present fields are written.
type UpdateQuoteItemRequest struct {
	ProductID            *uuid.UUID `json:"product_id"`
	RequestedDescription *string    `json:"requested_description" binding:"omitempty,max=512"`
	Quantity             *string    `json:"quantity" binding:"omitempty,numeric"`
	Unit                 *string    `json:"unit" binding:"omitempty,max=64"`
	UnitPriceSnapshot    *string    `json:"unit_price_snapshot" binding:"omitempty,numeric"`
	// ConfirmMatch settles a flagged line on the product it already carries.
	ConfirmMatch bool `json:"confirm_match"`
}

// AddQuoteItemRequest is the body for POST /v1/quotes/{quoteId}/items.
type AddQuoteItemRequest struct {
	ProductID            *uuid.UUID `json:"product_id"`
	RequestedDescription string     `json:"requested_description" binding:"required,min=1,max=512"`
	Quantity             string     `json:"quantity" binding:"required,numeric"`
	Unit                 *string    `json:"unit" binding:"omitempty,max=64"`
}

// ArchiveFailedRFQRequest selects whether a failed source belongs in the archive.
type ArchiveFailedRFQRequest struct {
	Archived *bool `json:"archived" binding:"required"`
}

// QuoteEditResponse contains totals and lines from the transaction that changed them.
type QuoteEditResponse struct {
	Items     []QuoteItemResponse     `json:"items"`
	Discounts []QuoteDiscountResponse `json:"discounts"`
	Total     string                  `json:"total"`
}

// QuoteItemEditResponse includes the edited line and the recalculated quote.
type QuoteItemEditResponse struct {
	QuoteItemResponse
	QuoteEditResponse
}

// QuoteDiscountEditResponse includes the changed discount and the recalculated quote.
type QuoteDiscountEditResponse struct {
	QuoteDiscountResponse
	QuoteEditResponse
}

// QuoteDeleteEditResponse includes the recalculated quote after a deletion.
type QuoteDeleteEditResponse struct {
	OK bool `json:"ok"`
	QuoteEditResponse
}
