package domain

import (
	"context"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// SuggestedProduct is a catalog product as an alternative suggestion shows it, priced at the branch
// the suggestions were read for.
type SuggestedProduct struct {
	ID          uuid.UUID
	Code        *string
	Name        string
	Description *string
	Unit        *string
	Price       decimal.Decimal
	Currency    string
}

// AlternativeSuggestionBase is a product with an empty ECONOMY or PREMIUM slot and the compatible
// products that could fill each, nearest first.
type AlternativeSuggestionBase struct {
	Product SuggestedProduct
	Economy []SuggestedProduct
	Premium []SuggestedProduct
}

// AlternativeSuggestion is the nearest candidate the review kept for each empty slot of a product.
type AlternativeSuggestion struct {
	Product SuggestedProduct
	Economy *SuggestedProduct
	Premium *SuggestedProduct
}

// AlternativeSuggestionPage is one review run and where the next one starts.
type AlternativeSuggestionPage struct {
	Suggestions []AlternativeSuggestion
	// Reviewed is how many products the run looked at, kept or not.
	Reviewed int
	// NextAfter is the last product reviewed; nil when the catalog has no more to review.
	NextAfter *uuid.UUID
}

// AlternativeSuggestionApproval names one suggestion the administrator approves.
type AlternativeSuggestionApproval struct {
	ProductID     uuid.UUID
	Type          ProductAlternativeType
	AlternativeID uuid.UUID
}

// AlternativeSuggestionApprovalResult counts what an approval stored and what it left alone.
type AlternativeSuggestionApprovalResult struct {
	Approved int
	// Skipped lists the approvals that no longer hold: the slot was filled meanwhile, or the pair
	// stopped meeting the catalog's alternative rule at the branch's current prices.
	Skipped []AlternativeSuggestionApproval
}

// AlternativeReviewItem is one product and the candidates the review chooses among.
type AlternativeReviewItem struct {
	Base       SuggestedProduct
	Candidates []SuggestedProduct
}

// AlternativeReviewer keeps, for each item, the candidates that are the same kind of product as its
// base, as indexes into the item's candidates. A nil verdict means the item was not reviewed.
type AlternativeReviewer interface {
	Review(ctx context.Context, items []AlternativeReviewItem) ([][]int, error)
}
