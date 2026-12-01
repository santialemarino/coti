package domain

import (
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// IntakeWindow is the span in which one WhatsApp sender's messages still join the order the first
// one opened. The order is read once ClosesAt passes. An email order has one only to mark the
// replies that joined it, already closed.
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
	AppendedItemIDs         []uuid.UUID
	AppliedAttachmentIDs    []uuid.UUID
	AppendedQuantityChanges []IntakeQuantityChange
	SellerSplit             bool
}

// IntakeQuantityChange preserves a line before and after later material changed its quantity.
type IntakeQuantityChange struct {
	ItemID          uuid.UUID           `json:"item_id"`
	ProductID       uuid.UUID           `json:"product_id"`
	Unit            *string             `json:"unit"`
	Description     string              `json:"description"`
	BeforeQuantity  decimal.Decimal     `json:"before_quantity"`
	AfterQuantity   decimal.Decimal     `json:"after_quantity"`
	BeforeRationale *string             `json:"before_rationale"`
	AfterRationale  *string             `json:"after_rationale"`
	UnitPrice       decimal.NullDecimal `json:"unit_price"`
}

// Route returns the channel route the window's sender wrote to.
func (w IntakeWindow) Route() InboundChannelRoute {
	return InboundChannelRoute{AccountID: w.AccountID, BranchID: w.BranchID, ChannelID: w.ChannelID,
		ChannelType: ChannelTypeWhatsApp}
}

// NewIntakeWindow is the input for opening a window on a new order.
type NewIntakeWindow struct {
	AccountID   uuid.UUID
	BranchID    uuid.UUID
	RFQID       uuid.UUID
	ChannelID   uuid.UUID
	SenderID    string
	OpenedAt    time.Time
	ClosesAt    time.Time
	SellerSplit bool
}

// IntakeWindowClose is when a window opened at openedAt closes after a message at now: idle after
// the last message, but never later than the cap after the first.
func IntakeWindowClose(openedAt, now time.Time, idle, maxSpan time.Duration) time.Time {
	closes := now.Add(idle)
	if limit := openedAt.Add(maxSpan); closes.After(limit) {
		return limit
	}
	return closes
}
