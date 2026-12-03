package services

import (
	"context"

	"github.com/google/uuid"

	"github.com/santialemarino/coti/apps/api/internal/domain"
	"github.com/santialemarino/coti/apps/api/internal/repository"
)

func (s *RFQService) editQuote(ctx context.Context, tenant domain.Tenant, quoteID uuid.UUID,
	projection []*domain.QuoteEditSnapshot, write func(repository.Querier) error,
) error {
	return s.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
		if err := write(q); err != nil {
			return err
		}
		if len(projection) == 0 || projection[0] == nil {
			return nil
		}
		snapshot, err := s.quoteEditSnapshot(ctx, q, tenant, quoteID)
		if err != nil {
			return err
		}
		*projection[0] = snapshot
		return nil
	})
}

func (s *RFQService) quoteEditSnapshot(ctx context.Context, q repository.Querier, tenant domain.Tenant, quoteID uuid.UUID) (domain.QuoteEditSnapshot, error) {
	var snapshot domain.QuoteEditSnapshot
	version, err := s.quotes.GetCurrentVersion(ctx, q, tenant.AccountID, tenant.BranchID, quoteID)
	if err != nil {
		return snapshot, err
	}
	snapshot.Total = version.Total
	snapshot.Items, err = s.quotes.ListItemsWithProduct(ctx, q, tenant.AccountID, version.ID)
	if err != nil {
		return snapshot, err
	}
	ids := make([]uuid.UUID, 0, len(snapshot.Items))
	for _, item := range snapshot.Items {
		ids = append(ids, item.ID)
	}
	if len(ids) > 0 {
		snapshot.Alternatives, err = s.quotes.ListAlternativesByItemIDs(ctx, q, tenant.AccountID, ids)
		if err != nil {
			return snapshot, err
		}
	}
	if s.discounts != nil {
		snapshot.Discounts, err = s.discounts.ListByVersionID(ctx, q, tenant.AccountID, version.ID)
		if err != nil {
			return snapshot, err
		}
		if err := s.attachDiscountItemIDs(ctx, q, tenant.AccountID, version.ID, snapshot.Discounts); err != nil {
			return snapshot, err
		}
	}
	return snapshot, nil
}
