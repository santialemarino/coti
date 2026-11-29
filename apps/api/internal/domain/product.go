package domain

import (
	"io"
	"time"

	"github.com/google/uuid"
)

// SynonymSource mirrors the native enum product_synonym_source.
//
// The endpoint accepts only MANUAL and LEARNED: IMPORTED is written by the bulk catalog
// import, which has its own path.
type SynonymSource string

const (
	// SynonymSourceManual is a term a person loaded in the backoffice.
	SynonymSourceManual SynonymSource = "MANUAL"
	// SynonymSourceLearned is a term the matching pipeline proposed from real RFQ text.
	SynonymSourceLearned SynonymSource = "LEARNED"
	// SynonymSourceImported is a term that arrived with a bulk catalog load.
	SynonymSourceImported SynonymSource = "IMPORTED"
)

// ProductAlternativeType is what the alternative is relative to its base product.
type ProductAlternativeType string

const (
	ProductAlternativeEquivalent ProductAlternativeType = "EQUIVALENT"
	ProductAlternativePremium    ProductAlternativeType = "PREMIUM"
	ProductAlternativeEconomy    ProductAlternativeType = "ECONOMY"
)

// AlternativeDirection is which end of product_alternative a read anchors on, so one
// method serves both readings of the relation.
type AlternativeDirection string

const (
	// AlternativeDirectionOutgoing lists what may be offered instead of the product.
	AlternativeDirectionOutgoing AlternativeDirection = "OUTGOING"
	// AlternativeDirectionIncoming lists the products this one is an alternative to.
	AlternativeDirectionIncoming AlternativeDirection = "INCOMING"
)

// Product is a catalog item owned by an account. What varies per branch lives in
// branch_product and product_price.
//
// The embedding column is deliberately absent: it is written by the vectorization
// pipeline, not by these endpoints.
type Product struct {
	ID            uuid.UUID
	AccountID     uuid.UUID
	Code          *string // nullable; unique per account when present.
	CanonicalName string
	Description   *string
	Unit          *string // nullable; free text (bolsa, m2, kg, ...).
	FamilyID      *uuid.UUID
	SubgroupID    *uuid.UUID
	ImageID       *uuid.UUID
	IsActive      bool
	VATRate       VATRate
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// ProductImageUpload is one image offered as a product's primary photo.
type ProductImageUpload struct {
	ContentType string
	Size        int64
	Content     io.Reader
}

// NewProduct is the input for creating a catalog item. A set InitialPrice opens a price period
// at every branch the product becomes available at.
type NewProduct struct {
	Code          *string
	CanonicalName string
	Description   *string
	Unit          *string
	FamilyID      uuid.UUID
	SubgroupID    *uuid.UUID
	InitialPrice  *NewProductPrice
	VATRate       *VATRate // nil takes DefaultVATRate.
}

// ProductUpdate replaces a product's editable attributes: a nil nullable field clears
// the column. IsActive is the exception — nil leaves the flag untouched.
type ProductUpdate struct {
	Code          *string
	CanonicalName string
	Description   *string
	Unit          *string
	FamilyID      uuid.UUID
	SubgroupID    *uuid.UUID
	IsActive      *bool
	VATRate       *VATRate // nil keeps the current rate.
}

// ProductFilter narrows a catalog listing. The service resolves Limit and Offset against
// the configured page size before they reach the repository.
type ProductFilter struct {
	Search          string
	FamilyID        *uuid.UUID
	SubgroupID      *uuid.UUID
	IncludeInactive bool
	Limit           int
	Offset          int
}

// ProductPage is one page of a catalog listing plus the total the filter matches.
type ProductPage struct {
	Items  []Product
	Total  int
	Limit  int
	Offset int
}

// ProductSynonym is a colloquial term that improves lexical catalog matching.
type ProductSynonym struct {
	ID        uuid.UUID
	AccountID uuid.UUID
	ProductID uuid.UUID
	Term      string
	Source    SynonymSource
	CreatedAt time.Time
	// LearnedSupport is how many seller corrections backed a LEARNED synonym when it was approved.
	LearnedSupport *int
}

// ProductAlternative links a base catalog item to another that can stand in for it.
type ProductAlternative struct {
	ID                   uuid.UUID
	AccountID            uuid.UUID
	BaseProductID        uuid.UUID
	AlternativeProductID uuid.UUID
	Type                 ProductAlternativeType
	CreatedAt            time.Time
}

// ProductAlternativeView is a link plus the product on the far end of it.
type ProductAlternativeView struct {
	Link    ProductAlternative
	Product Product
}
