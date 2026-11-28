package domain

import (
	"time"

	"github.com/google/uuid"
)

// IntakeWindow is the span in which one WhatsApp sender's messages still join the order the first
// one opened. The order is read once ClosesAt passes.
type IntakeWindow struct {
	AccountID uuid.UUID
	BranchID  uuid.UUID
	RFQID     uuid.UUID
	ChannelID uuid.UUID
	SenderID  string
	OpenedAt  time.Time
	ClosesAt  time.Time
	// AppendedAt is when a later message reopened the order; what arrived from then on can be
	// split back out into an order of its own.
	AppendedAt *time.Time
	// AppendedItemIDs are the draft lines what arrived since AppendedAt added.
	AppendedItemIDs []uuid.UUID
}

// NewIntakeWindow is the input for opening a window on a new order.
type NewIntakeWindow struct {
	AccountID uuid.UUID
	BranchID  uuid.UUID
	RFQID     uuid.UUID
	ChannelID uuid.UUID
	SenderID  string
	OpenedAt  time.Time
	ClosesAt  time.Time
}
