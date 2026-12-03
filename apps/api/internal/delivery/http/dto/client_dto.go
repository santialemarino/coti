package dto

import (
	"time"

	"github.com/google/uuid"
)

// ClientResponse represents one account-scoped client profile.
type ClientResponse struct {
	Contacts      []ClientDeliveryContactResponse `json:"contacts,omitempty"`
	TaxID         *string                         `json:"tax_id"`
	ID            uuid.UUID                       `json:"id"`
	Name          *string                         `json:"name"`
	Phone         *string                         `json:"phone"`
	Email         *string                         `json:"email"`
	OriginChannel *string                         `json:"origin_channel"`
	Notes         *string                         `json:"notes"`
	CreatedAt     time.Time                       `json:"created_at"`
	UpdatedAt     time.Time                       `json:"updated_at"`
}

// ClientTagResponse represents one reusable account tag.
type ClientTagResponse struct {
	Automatic bool      `json:"automatic,omitempty"`
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
}

// ClientSummaryResponse represents one client row and accepted-sale activity.
type ClientSummaryResponse struct {
	ClientResponse
	Registered         bool                `json:"registered"`
	NamePending        bool                `json:"name_pending"`
	Tags               []ClientTagResponse `json:"tags"`
	AcceptedQuoteCount int                 `json:"accepted_quote_count"`
	LastAcceptedAt     *time.Time          `json:"last_accepted_at"`
}

// ClientListResponse is returned by GET /v1/clients.
type ClientListResponse struct {
	Items []ClientSummaryResponse `json:"items"`
}

// ClientSaleResponse represents one accepted sale visible from a client profile.
type ClientSaleResponse struct {
	QuoteID    uuid.UUID `json:"quote_id"`
	RFQID      uuid.UUID `json:"rfq_id"`
	Number     int64     `json:"quote_number"`
	BranchID   uuid.UUID `json:"branch_id"`
	BranchName string    `json:"branch_name"`
	Total      string    `json:"total"`
	AcceptedAt time.Time `json:"accepted_at"`
	// InvoiceStatus is where the sale stands with its invoice; a screen shows it only while the
	// account invoices.
	InvoiceStatus string `json:"invoice_status" enums:"INVOICED,PENDING,WAIVED,UNINVOICED"`
}

// ClientActivityResponse summarizes visible quotation activity.
type ClientActivityResponse struct {
	OpenQuotes     int        `json:"open_quotes"`
	AcceptedCount  int        `json:"accepted_count"`
	LastAcceptedAt *time.Time `json:"last_accepted_at"`
	AverageTicket  *string    `json:"average_ticket"`
}

// UpdateClientNotesRequest supplies internal notes, or clears them with an empty value.
type UpdateClientNotesRequest struct {
	Notes *string `json:"notes" binding:"omitempty,max=512"`
}

// ClientProfileResponse is returned by GET /v1/clients/:clientId.
type ClientProfileResponse struct {
	Deletable    bool                   `json:"deletable"`
	NamePending  bool                   `json:"name_pending"`
	Activity     ClientActivityResponse `json:"activity"`
	ExcludedTags []ClientTagResponse    `json:"excluded_tags"`
	Client       ClientResponse         `json:"client"`
	// Registered is true when a customer account manages the profile; no seller renames or merges it.
	Registered bool                 `json:"registered"`
	Tags       []ClientTagResponse  `json:"tags"`
	Sales      []ClientSaleResponse `json:"sales"`
}

// ClientTagListResponse is returned by tag list and replacement endpoints.
type ClientTagListResponse struct {
	Items []ClientTagResponse `json:"items"`
}

// CreateClientTagRequest is the body for POST /v1/tags.
type CreateClientTagRequest struct {
	Name string `json:"name" binding:"required,max=128"`
}

// ReplaceClientTagsRequest is the body for PUT /v1/clients/:clientId/tags.
type ReplaceClientTagsRequest struct {
	TagIDs []uuid.UUID `json:"tag_ids"`
}

// CreateClientRequest supplies a new profile for quotation delivery.
type CreateClientRequest struct {
	Name  *string `json:"name" binding:"omitempty,max=255"`
	Phone *string `json:"phone" binding:"omitempty,max=64"`
	Email *string `json:"email" binding:"omitempty,max=255"`
}

// AssociateQuoteClientRequest is the body for PUT /v1/quotes/:quoteId/client-association.
type AssociateQuoteClientRequest struct {
	TaxID     string               `json:"tax_id" binding:"omitempty,max=20"`
	ClientID  *uuid.UUID           `json:"client_id"`
	NewClient *CreateClientRequest `json:"new_client"`
	TagIDs    []uuid.UUID          `json:"tag_ids"`
}

// ClientMatchResponse is one seller-reviewable contact match.
type ClientMatchResponse struct {
	Registered bool                `json:"registered"`
	Client     ClientResponse      `json:"client"`
	Tags       []ClientTagResponse `json:"tags"`
}

// ClientContactHintsResponse carries the last quote destinations as creation defaults.
type ClientContactHintsResponse struct {
	TaxID *string `json:"tax_id"`
	Name  *string `json:"name"`
	Phone *string `json:"phone"`
	Email *string `json:"email"`
}

// QuoteClientAssociationResponse is the context for confirming a quotation's client.
type QuoteClientAssociationResponse struct {
	CurrentClient *ClientMatchResponse       `json:"current_client"`
	Suggestions   []ClientMatchResponse      `json:"suggestions"`
	ContactHints  ClientContactHintsResponse `json:"contact_hints"`
	AvailableTags []ClientTagResponse        `json:"available_tags"`
}

// ClientDeliveryContactResponse is one active destination offered to a seller.
type ClientDeliveryContactResponse struct {
	Kind    string `json:"kind"`
	Value   string `json:"value"`
	Primary bool   `json:"primary"`
}
