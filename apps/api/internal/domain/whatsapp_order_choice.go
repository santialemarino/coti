package domain

import (
	"time"

	"github.com/google/uuid"
)

// WhatsAppOrderChoiceStatus is the lifecycle of an order selection.
type WhatsAppOrderChoiceStatus string

const (
	WhatsAppOrderChoiceWaiting  WhatsAppOrderChoiceStatus = "WAITING"
	WhatsAppOrderChoiceNew      WhatsAppOrderChoiceStatus = "NEW"
	WhatsAppOrderChoiceExisting WhatsAppOrderChoiceStatus = "EXISTING"
)

// WhatsAppOrderChoice retains material until its sender selects the order it belongs to.
type WhatsAppOrderChoice struct {
	RFQID           uuid.UUID
	QuoteID         uuid.UUID
	QuoteNumber     int64
	OtherLiveQuotes int
	SenderID        string
	Status          WhatsAppOrderChoiceStatus
	PromptSentAt    *time.Time
	// ExpiresAt ends an unanswered wait: the material then goes on as a new order.
	ExpiresAt time.Time
	// QuoteAccepted words the question for a purchase rather than an open quote.
	QuoteAccepted bool
}
