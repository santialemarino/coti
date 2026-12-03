package domain

import "github.com/google/uuid"

// OrderReview identifies the order revision and quote version the seller reviewed.
type OrderReview struct {
	Revision  *int64
	VersionID *uuid.UUID
}
