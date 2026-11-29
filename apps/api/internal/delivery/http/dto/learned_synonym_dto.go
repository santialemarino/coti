package dto

import (
	"time"

	"github.com/google/uuid"
)

// LearnedSynonymSuggestionResponse is one «Coti aprendió» suggestion.
type LearnedSynonymSuggestionResponse struct {
	ID          uuid.UUID `json:"id"`
	Term        string    `json:"term"`
	Support     int       `json:"support"`
	ProductID   uuid.UUID `json:"product_id"`
	ProductCode *string   `json:"product_code"`
	ProductName string    `json:"product_name"`
	LastSeenAt  time.Time `json:"last_seen_at"`
}

// LearnedSynonymSuggestionListResponse is returned by GET /v1/products/learned-synonyms.
type LearnedSynonymSuggestionListResponse struct {
	Items []LearnedSynonymSuggestionResponse `json:"items"`
}
