package domain

import (
	"time"

	"github.com/google/uuid"
)

// LearnedSynonymSuggestion is a client phrase sellers corrected to the same catalog product often
// enough for «Coti aprendió» to propose it as that product's synonym.
type LearnedSynonymSuggestion struct {
	// MemoryID is the correction memory the suggestion comes from, which approving or dismissing it names.
	MemoryID    uuid.UUID
	Term        string
	Support     int
	ProductID   uuid.UUID
	ProductCode *string
	ProductName string
	LastSeenAt  time.Time
}
