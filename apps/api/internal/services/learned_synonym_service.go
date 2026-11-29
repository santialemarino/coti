package services

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"github.com/santialemarino/coti/apps/api/internal/config"
	"github.com/santialemarino/coti/apps/api/internal/domain"
	"github.com/santialemarino/coti/apps/api/internal/repository"
)

// synonymSuggestionStore is the correction memory surface «Coti aprendió» reads and settles.
type synonymSuggestionStore interface {
	ListSynonymSuggestions(ctx context.Context, q repository.Querier, accountID uuid.UUID, minSupport, limit int) ([]domain.LearnedSynonymSuggestion, error)
	GetSynonymSuggestionForUpdate(ctx context.Context, q repository.Querier, accountID, memoryID uuid.UUID, minSupport int) (*domain.LearnedSynonymSuggestion, error)
	DismissSynonymSuggestion(ctx context.Context, q repository.Querier, accountID, memoryID uuid.UUID) error
}

// learnedSynonymWriter stores an approved suggestion as the product's synonym.
type learnedSynonymWriter interface {
	CreateLearned(ctx context.Context, q repository.Querier, accountID, productID uuid.UUID, term string, support int) (*domain.ProductSynonym, error)
}

// LearnedSynonymService proposes as synonyms the catalog corrections sellers keep repeating, and
// stores the ones an administrator approves. It proposes only; nothing is a synonym until approved.
type LearnedSynonymService struct {
	db          tenantTxRunner
	corrections synonymSuggestionStore
	synonyms    learnedSynonymWriter
	minSupport  int
	limit       int
}

// NewLearnedSynonymService builds a LearnedSynonymService; limit caps one list, the most repeated
// corrections first.
func NewLearnedSynonymService(
	db tenantTxRunner, corrections synonymSuggestionStore, synonyms learnedSynonymWriter,
	cfg config.QuoteCorrectionConfig, limit int,
) *LearnedSynonymService {
	return &LearnedSynonymService{db: db, corrections: corrections, synonyms: synonyms,
		minSupport: cfg.SynonymMinSupport, limit: limit}
}

// List returns the account's pending «Coti aprendió» suggestions.
func (s *LearnedSynonymService) List(
	ctx context.Context, tenant domain.Tenant,
) ([]domain.LearnedSynonymSuggestion, error) {
	if !tenant.IsAdmin() {
		return nil, domain.ErrForbidden
	}
	var suggestions []domain.LearnedSynonymSuggestion
	err := s.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
		var err error
		suggestions, err = s.corrections.ListSynonymSuggestions(ctx, q, tenant.AccountID,
			s.minSupport, s.limit)
		return err
	})
	return suggestions, err
}

// Approve stores the suggestion as a LEARNED synonym of its product, with the number of corrections
// that backed it. domain.ErrNotFound when it is no longer a suggestion.
func (s *LearnedSynonymService) Approve(
	ctx context.Context, tenant domain.Tenant, memoryID uuid.UUID,
) (*domain.ProductSynonym, error) {
	if !tenant.IsAdmin() {
		return nil, domain.ErrForbidden
	}
	var synonym *domain.ProductSynonym
	err := s.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
		suggestion, err := s.corrections.GetSynonymSuggestionForUpdate(ctx, q, tenant.AccountID,
			memoryID, s.minSupport)
		if err != nil {
			return err
		}
		term := strings.Join(strings.Fields(suggestion.Term), " ")
		synonym, err = s.synonyms.CreateLearned(ctx, q, tenant.AccountID, suggestion.ProductID,
			term, suggestion.Support)
		return err
	})
	return synonym, err
}

// Dismiss keeps the correction from being proposed as a synonym again.
func (s *LearnedSynonymService) Dismiss(ctx context.Context, tenant domain.Tenant, memoryID uuid.UUID) error {
	if !tenant.IsAdmin() {
		return domain.ErrForbidden
	}
	return s.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
		return s.corrections.DismissSynonymSuggestion(ctx, q, tenant.AccountID, memoryID)
	})
}
