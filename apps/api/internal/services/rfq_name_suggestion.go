package services

import (
	"context"

	"github.com/google/uuid"

	"github.com/santialemarino/coti/apps/api/internal/domain"
	"github.com/santialemarino/coti/apps/api/internal/repository"
)

// rfqNameSuggestionStore keeps the customer name an order declared until the seller applies or
// dismisses it.
type rfqNameSuggestionStore interface {
	GetNameSuggestion(ctx context.Context, q repository.Querier, accountID, branchID, rfqID uuid.UUID) (*domain.RFQNameSuggestion, error)
	SaveNameSuggestion(ctx context.Context, q repository.Querier, accountID, rfqID uuid.UUID, name string) error
	DismissNameSuggestion(ctx context.Context, q repository.Querier, accountID, branchID, rfqID uuid.UUID) error
}

// DismissNameSuggestion turns down the name the order declared; it is never offered again for it.
func (s *RFQService) DismissNameSuggestion(ctx context.Context, tenant domain.Tenant, rfqID uuid.UUID) error {
	if err := requireBranch(tenant, "dismissing a name suggestion"); err != nil {
		return err
	}
	store, ok := s.rfqs.(rfqNameSuggestionStore)
	if !ok {
		return domain.ErrNotFound
	}
	return s.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
		// The order is read as the caller sees it, so a seller cannot reach another seller's order.
		if _, err := s.rfqs.GetByRFQID(ctx, q, tenant, rfqID, s.invoicingEnv, s.cfg.QueueStaleAfter); err != nil {
			return err
		}
		return store.DismissNameSuggestion(ctx, q, tenant.AccountID, tenant.BranchID, rfqID)
	})
}

// saveNameSuggestion keeps the name the AI read as the sender's own, only as a suggestion: the
// seller applies it. Reading it back offers it only to a profile still on its automatic name.
func (s *RFQService) saveNameSuggestion(ctx context.Context, q repository.Querier, tenant domain.Tenant,
	rfqID uuid.UUID, declared *string) error {
	store, ok := s.rfqs.(rfqNameSuggestionStore)
	if !ok || declared == nil {
		return nil
	}
	name, ok := declaredCustomerName(*declared)
	if !ok {
		return nil
	}
	return store.SaveNameSuggestion(ctx, q, tenant.AccountID, rfqID, name)
}

func (s *RFQService) nameSuggestion(ctx context.Context, q repository.Querier, tenant domain.Tenant,
	branchID, rfqID uuid.UUID) (*domain.RFQNameSuggestion, error) {
	store, ok := s.rfqs.(rfqNameSuggestionStore)
	if !ok {
		return nil, nil
	}
	return store.GetNameSuggestion(ctx, q, tenant.AccountID, branchID, rfqID)
}
