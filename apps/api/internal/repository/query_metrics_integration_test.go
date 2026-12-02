//go:build integration

package repository

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/santialemarino/coti/apps/api/internal/domain"
)

func TestQueryMetricsTenantAndOwnerPools(t *testing.T) {
	db := testDB(t)
	ctx := WithQueryMetrics(context.Background())
	if err := db.InTenantTx(ctx, domain.Tenant{AccountID: uuid.New()}, func(q Querier) error {
		for range 2 {
			var value int
			if err := q.QueryRow(ctx, `SELECT 1`).Scan(&value); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// BEGIN, tenant scope, two reads and COMMIT are five traced statements.
	count, elapsed := QueryMetricsFrom(ctx)
	if count != 5 || elapsed <= 0 {
		t.Fatalf("tenant metrics = (%d, %s), want five statements and positive duration", count, elapsed)
	}
	ownerCtx := WithQueryMetrics(context.Background())
	if _, err := db.CrossAccount().Exec(ownerCtx, `SELECT 1`); err != nil {
		t.Fatal(err)
	}
	if count, elapsed := QueryMetricsFrom(ownerCtx); count != 1 || elapsed <= 0 {
		t.Fatalf("owner metrics = (%d, %s), want one statement and positive duration", count, elapsed)
	}
	if count, _ := QueryMetricsFrom(ctx); count != 5 {
		t.Fatalf("owner query changed tenant metrics to %d", count)
	}
}
