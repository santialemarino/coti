package services

import (
	"context"

	"github.com/google/uuid"

	"github.com/santialemarino/coti/apps/api/internal/domain"
	"github.com/santialemarino/coti/apps/api/internal/repository"
)

type orderRevisionLocker interface {
	LockOrderRevision(context.Context, repository.Querier, uuid.UUID, uuid.UUID) (int64, error)
}

func checkOrderReview(ctx context.Context, q repository.Querier, store any, quote domain.Quote, review domain.OrderReview) error {
	if review.VersionID != nil && (quote.CurrentVersionID == nil || *quote.CurrentVersionID != *review.VersionID) {
		return domain.WithCode(domain.CodeOrderChanged, domain.ErrConflict)
	}
	if review.Revision == nil {
		return nil
	}
	revisions, ok := store.(orderRevisionLocker)
	if !ok {
		return domain.ErrNotConfigured
	}
	revision, err := revisions.LockOrderRevision(ctx, q, quote.AccountID, quote.RFQID)
	if err != nil {
		return err
	}
	if revision != *review.Revision {
		return domain.WithCode(domain.CodeOrderChanged, domain.ErrConflict)
	}
	return nil
}
