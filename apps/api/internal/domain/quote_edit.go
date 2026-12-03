package domain

import (
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// QuoteEditSnapshot represents the persisted quote after a seller edit.
type QuoteEditSnapshot struct {
	Items        []QuoteItem
	Alternatives map[uuid.UUID][]QuoteItemAlternative
	Discounts    []QuoteDiscount
	Total        decimal.Decimal
}
