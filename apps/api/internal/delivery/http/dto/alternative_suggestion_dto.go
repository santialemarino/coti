package dto

import "github.com/google/uuid"

// AlternativeSuggestionsQuery is the query for GET /v1/products/alternative-suggestions.
type AlternativeSuggestionsQuery struct {
	After string `form:"after" binding:"omitempty,uuid"`
}

// SuggestedProductResponse is a product in a suggestion, priced at the selected branch.
type SuggestedProductResponse struct {
	ID       uuid.UUID `json:"id"`
	Code     *string   `json:"code"`
	Name     string    `json:"name"`
	Unit     *string   `json:"unit"`
	Price    string    `json:"price"`
	Currency string    `json:"currency"`
}

// AlternativeSuggestionResponse is a product and the alternative suggested for each empty slot.
type AlternativeSuggestionResponse struct {
	Product SuggestedProductResponse  `json:"product"`
	Economy *SuggestedProductResponse `json:"economy"`
	Premium *SuggestedProductResponse `json:"premium"`
}

// AlternativeSuggestionPageResponse is returned by GET /v1/products/alternative-suggestions.
type AlternativeSuggestionPageResponse struct {
	Items    []AlternativeSuggestionResponse `json:"items"`
	Reviewed int                             `json:"reviewed"`
	// NextAfter is passed back as after to review the next products; null when none are left.
	NextAfter *uuid.UUID `json:"next_after"`
}

// AlternativeSuggestionApprovalRequest is one approved suggestion.
type AlternativeSuggestionApprovalRequest struct {
	ProductID     uuid.UUID `json:"product_id" binding:"required"`
	Type          string    `json:"type" binding:"required,oneof=ECONOMY PREMIUM"`
	AlternativeID uuid.UUID `json:"alternative_id" binding:"required"`
}

// ApproveAlternativeSuggestionsRequest is the body for POST
// /v1/products/alternative-suggestions/approve.
type ApproveAlternativeSuggestionsRequest struct {
	Items []AlternativeSuggestionApprovalRequest `json:"items" binding:"required,min=1,max=200,dive"`
}

// ApproveAlternativeSuggestionsResponse counts what the approval stored and lists what it skipped.
type ApproveAlternativeSuggestionsResponse struct {
	Approved int                                    `json:"approved"`
	Skipped  []AlternativeSuggestionApprovalRequest `json:"skipped"`
}
