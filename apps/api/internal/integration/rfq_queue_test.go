//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/santialemarino/coti/apps/api/internal/config"
	"github.com/santialemarino/coti/apps/api/internal/delivery/http/dto"
	"github.com/santialemarino/coti/apps/api/internal/domain"
)

func TestRFQQueueRoute_ReturnsDatabaseTiming(t *testing.T) {
	e := newEnv(t, func(cfg *config.Config) { cfg.RFQ.QueueStaleAfter = 11 * 24 * time.Hour })
	account, branch := e.seedAccount(t, "queue timing route")
	admin := e.seedUser(t, account, domain.UserRoleAdmin)
	channel := seedManualEntryChannel(t, e, account, branch)
	ctx := context.Background()
	var now time.Time
	if err := e.db.CrossAccount().QueryRow(ctx, `SELECT now()`).Scan(&now); err != nil {
		t.Fatal(err)
	}
	want := map[uuid.UUID]time.Time{}
	for _, age := range []time.Duration{30 * 24 * time.Hour, 10 * 24 * time.Hour} {
		rfqID, quoteID := uuid.New(), uuid.New()
		at := now.Add(-age)
		want[rfqID] = at
		if _, err := e.db.CrossAccount().Exec(ctx, `INSERT INTO rfq
			(id, account_id, branch_id, channel_id, status, created_at, updated_at)
			VALUES ($1, $2, $3, $4, 'GENERATED', $5, $5)`, rfqID, account, branch, channel, at); err != nil {
			t.Fatal(err)
		}
		if _, err := e.db.CrossAccount().Exec(ctx, `INSERT INTO quote
			(id, account_id, branch_id, rfq_id, number, current_status, created_at, updated_at)
			VALUES ($1::uuid, $2, $3, $4, (('x'||substr(replace($1::uuid::text,'-',''),1,15))::bit(60)::bigint), 'DRAFT', $5, $5)`,
			quoteID, account, branch, rfqID, at); err != nil {
			t.Fatal(err)
		}
	}
	response := e.do(t, request{method: http.MethodGet, path: "/v1/rfqs", token: e.tokenFor(t, admin), branch: branch.String()})
	if response.Code != http.StatusOK {
		t.Fatalf("GET /v1/rfqs = %d: %s", response.Code, response.Body)
	}
	var rows []dto.RfqListItemResponse
	if err := json.Unmarshal(response.Body.Bytes(), &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("queue has %d rows, want 2", len(rows))
	}
	for _, row := range rows {
		at, ok := want[row.ID]
		if !ok {
			t.Fatalf("unexpected order %s", row.ID)
		}
		if !row.WaitingSince.Equal(at) || !row.LastActivityAt.Equal(at) || row.Stale != (now.Sub(at) > 11*24*time.Hour) {
			t.Errorf("order %s: waiting %v, activity %v, stale %v; created %v", row.ID, row.WaitingSince, row.LastActivityAt, row.Stale, at)
		}
	}
}
