package domain

import (
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// ClientOrigin records where the account first met a client.
type ClientOrigin string

const (
	ClientOriginWhatsApp ClientOrigin = "WHATSAPP"
	ClientOriginEmail    ClientOrigin = "EMAIL"
	ClientOriginWebApp   ClientOrigin = "WEBAPP"
	ClientOriginPhone    ClientOrigin = "PHONE"
	ClientOriginWalkIn   ClientOrigin = "WALK_IN"
)

// Client is the account-scoped customer attached to an RFQ and its quote.
type Client struct {
	Contacts      []ClientContact
	TaxID         *string
	ID            uuid.UUID
	AccountID     uuid.UUID
	Name          *string
	Phone         *string
	Email         *string
	OriginChannel *ClientOrigin
	Notes         *string
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// NewClient is the profile data a seller confirms when sending a quotation.
type NewClient struct {
	TaxID         *string
	Name          *string
	Phone         *string
	Email         *string
	OriginChannel *ClientOrigin
}

// ClientTag is a reusable account-scoped label assigned to client profiles.
type ClientTag struct {
	Automatic bool
	ID        uuid.UUID
	AccountID uuid.UUID
	Name      string
	Color     *string
	CreatedAt time.Time
}

// ClientSummary is one client row with sales activity in the caller's branch reach.
type ClientSummary struct {
	Client
	Registered         bool
	NamePending        bool
	Tags               []ClientTag
	AcceptedQuoteCount int
	LastAcceptedAt     *time.Time
}

// ClientSale is one currently accepted quote associated with a client.
type ClientSale struct {
	QuoteID    uuid.UUID
	RFQID      uuid.UUID
	Number     int64
	BranchID   uuid.UUID
	BranchName string
	Total      decimal.Decimal
	AcceptedAt time.Time
	Closure    SaleClosure
}

// ClientActivity summarizes quotation activity visible to the caller.
type ClientActivity struct {
	OpenQuotes     int
	AcceptedCount  int
	LastAcceptedAt *time.Time
	AverageTicket  *string
}

// ClientProfile joins a client, their tags, and accepted sales visible to the caller.
type ClientProfile struct {
	Deletable bool
	Activity  ClientActivity
	Client    Client
	// Registered is true when a customer account holds the client's CUIT and manages the profile.
	Registered   bool
	NamePending  bool
	ExcludedTags []ClientTag
	Tags         []ClientTag
	Sales        []ClientSale
}

// ClientContactHints retains contact declarations and provider display metadata.
type ClientContactHints struct {
	DisplayName *string
	TaxID       *string
	Name        *string
	Phone       *string
	Email       *string
}

// ClientMatch is a manually reviewable client candidate with its current tags.
type ClientMatch struct {
	Registered bool
	Client     Client
	Tags       []ClientTag
}

// QuoteClientAssociation is the context needed to confirm a quotation's client profile.
type QuoteClientAssociation struct {
	CurrentClient *ClientMatch
	Suggestions   []ClientMatch
	ContactHints  ClientContactHints
	AvailableTags []ClientTag
}

// AssociateQuoteClientInput selects an existing profile or creates one, then replaces its tags.
type AssociateQuoteClientInput struct {
	TaxID    string
	ClientID *uuid.UUID
	New      *NewClient
	TagIDs   []uuid.UUID
}
