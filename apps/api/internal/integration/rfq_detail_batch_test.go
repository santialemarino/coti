//go:build integration

package integration

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/santialemarino/coti/apps/api/internal/domain"
	"github.com/santialemarino/coti/apps/api/internal/repository"
)

func TestRFQDetailBatch_UsesTwoBatchesAndPreservesDetail(t *testing.T) {
	e := newEnv(t)
	run := firstOperationalFlow(t, e, "Batched seller detail")
	ctx := repository.WithQueryMetrics(context.Background())
	tenant := domain.Tenant{
		AccountID: run.seller.AccountID, BranchID: run.draft.RFQ.BranchID,
		UserID: run.seller.ID, Role: run.seller.Role,
	}
	rfqs := repository.NewRFQRepository()
	quotes := repository.NewQuoteRepository()
	reader := repository.NewRFQDetailRepository()
	if err := e.db.InTenantReadTx(ctx, tenant, func(q repository.Querier) error {
		order, err := rfqs.GetByRFQID(ctx, q, tenant, run.draft.RFQ.ID, domain.ARCAEnvironmentHomologation, 7*24*time.Hour)
		if err != nil {
			return err
		}
		detail := &domain.RfqDetail{Rfq: *order}
		if err := reader.ReadHeader(ctx, q, tenant.AccountID, *order, detail); err != nil {
			return err
		}
		if err := reader.ReadQuote(ctx, q, detail, true, true, true); err != nil {
			return err
		}
		version, err := quotes.ReadCurrentVersion(ctx, q, tenant.AccountID, tenant.BranchID, run.draft.Quote.ID)
		if err != nil {
			return err
		}
		items, err := quotes.ListItemsWithProduct(ctx, q, tenant.AccountID, version.ID)
		if err != nil {
			return err
		}
		if detail.OriginalText == nil || detail.Quote.ID != run.draft.Quote.ID ||
			!reflect.DeepEqual(detail.Version, version) || !reflect.DeepEqual(detail.Items, items) ||
			len(detail.Deliveries) == 0 || len(detail.RFQStatusChanges) == 0 || len(detail.QuoteStatusChanges) != 3 {
			t.Fatalf("batched detail did not preserve the order, version, lines, deliveries and history: %+v", detail)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	queries, dbTime := repository.QueryMetricsFrom(ctx)
	if batches := repository.QueryBatchesFrom(ctx); batches != 2 || queries < 12 || dbTime <= 0 {
		t.Fatalf("metrics: %d batches, %d statements, %s", batches, queries, dbTime)
	}
}
