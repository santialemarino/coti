//go:build integration

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/santialemarino/coti/apps/api/internal/domain"
)

func seedQueueOrder(t *testing.T, db *DB, accountID, branchID, channelID uuid.UUID,
	at time.Time, status *domain.QuoteStatus, expiry *time.Time,
) (uuid.UUID, uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	rfqID, quoteID := uuid.New(), uuid.New()
	if _, err := db.CrossAccount().Exec(ctx, `INSERT INTO rfq
		(id, account_id, branch_id, channel_id, status, created_at, updated_at)
		VALUES ($1, $2, $3, $4, 'RECEIVED', $5, $5)`, rfqID, accountID, branchID, channelID, at); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		q := db.CrossAccount()
		mustCleanup(t, q, `DELETE FROM quote_message WHERE quote_id = $1`, quoteID)
		mustCleanup(t, q, `DELETE FROM message_batch WHERE quote_id = $1`, quoteID)
		mustCleanup(t, q, `DELETE FROM quote_status_change WHERE quote_id = $1`, quoteID)
		mustCleanup(t, q, `DELETE FROM quote WHERE id = $1`, quoteID)
		mustCleanup(t, q, `DELETE FROM rfq_status_change WHERE rfq_id = $1`, rfqID)
		mustCleanup(t, q, `DELETE FROM rfq WHERE id = $1`, rfqID)
	})
	if status != nil {
		if _, err := db.CrossAccount().Exec(ctx, `INSERT INTO quote
			(id, account_id, branch_id, rfq_id, number, current_status, created_at, updated_at, expires_at)
			VALUES ($1::uuid, $2, $3, $4, (('x'||substr(replace($1::uuid::text,'-',''),1,15))::bit(60)::bigint), $5, $6, $6, $7)`,
			quoteID, accountID, branchID, rfqID, *status, at, expiry); err != nil {
			t.Fatal(err)
		}
	}
	return rfqID, quoteID
}

func TestRFQRepository_QueueWaitingTracksTheCurrentState(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	account := seedAccount(t, db, "queue waiting")
	foreign := seedAccount(t, db, "foreign queue waiting")
	branch := branchOf(t, db, account)
	channel := seedChannel(t, db, account, branch, domain.ChannelTypeWhatsApp, true)
	tenant := domain.Tenant{AccountID: account, BranchID: branch, Role: domain.UserRoleAdmin}
	created := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	latest := created.Add(48 * time.Hour)
	for _, withQuote := range []bool{false, true} {
		var status *domain.QuoteStatus
		if withQuote {
			value := domain.QuoteStatusDraft
			status = &value
		}
		rfqID, quoteID := seedQueueOrder(t, db, account, branch, channel, created, status, nil)
		read := func() *domain.RfqListItem {
			t.Helper()
			item, err := getByRFQID(t, db, tenant, rfqID)
			if err != nil {
				t.Fatal(err)
			}
			return item
		}
		if item := read(); !item.WaitingSince.Equal(created) {
			t.Errorf("fallback = %v, want %v", item.WaitingSince, created)
		}
		if withQuote {
			for _, row := range []struct {
				account uuid.UUID
				status  string
				at      time.Time
			}{
				{account, "DRAFT", created.Add(time.Hour)}, {account, "DRAFT", latest},
				{account, "SENT", latest.Add(time.Hour)}, {foreign, "DRAFT", latest.Add(2 * time.Hour)},
			} {
				if _, err := db.CrossAccount().Exec(ctx, `INSERT INTO quote_status_change (account_id, quote_id, new_status, changed_at)
					VALUES ($1, $2, $3, $4)`, row.account, quoteID, row.status, row.at); err != nil {
					t.Fatal(err)
				}
			}
		} else {
			for _, row := range []struct {
				account uuid.UUID
				status  string
				at      time.Time
			}{
				{account, "RECEIVED", created.Add(time.Hour)}, {account, "RECEIVED", latest},
				{account, "GENERATED", latest.Add(time.Hour)}, {foreign, "RECEIVED", latest.Add(2 * time.Hour)},
			} {
				if _, err := db.CrossAccount().Exec(ctx, `INSERT INTO rfq_status_change (account_id, rfq_id, new_status, changed_at)
					VALUES ($1, $2, $3, $4)`, row.account, rfqID, row.status, row.at); err != nil {
					t.Fatal(err)
				}
			}
		}
		if item := read(); !item.WaitingSince.Equal(latest) {
			t.Errorf("waiting = %v, want latest current-state transition %v", item.WaitingSince, latest)
		}
		ownerItem, err := NewRFQRepository().GetByRFQID(ctx, db.CrossAccount(), tenant, rfqID, domain.ARCAEnvironmentHomologation, 7*24*time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		if !ownerItem.WaitingSince.Equal(latest) {
			t.Errorf("owner read waiting = %v, want tenant transition %v", ownerItem.WaitingSince, latest)
		}
		if withQuote {
			pending := latest.Add(4 * time.Hour)
			if _, err := db.CrossAccount().Exec(ctx, `UPDATE quote SET current_status = 'ACCEPTED', acceptance_unconfirmed_at = $3 WHERE account_id = $1 AND id = $2`, account, quoteID, pending); err != nil {
				t.Fatal(err)
			}
			if item := read(); !item.WaitingSince.Equal(pending) {
				t.Errorf("pending acceptance waiting = %v, want %v", item.WaitingSince, pending)
			}
		}
	}
	if items := listByTenant(t, db, foreign, uuid.Nil); len(items) != 0 {
		t.Fatalf("foreign account read %d orders", len(items))
	}
}

func TestRFQRepository_QueueStaleBoundaryUsesTheDatabaseClock(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	account := seedAccount(t, db, "queue stale boundary")
	branch := branchOf(t, db, account)
	channel := seedChannel(t, db, account, branch, domain.ChannelTypeWhatsApp, true)
	tenant := domain.Tenant{AccountID: account, BranchID: branch, Role: domain.UserRoleAdmin}
	if err := db.InTenantTx(ctx, tenant, func(q Querier) error {
		for _, offset := range []string{"0 seconds", "-0.000001 seconds", "0.000001 seconds"} {
			id := uuid.New()
			if _, err := q.Exec(ctx, `INSERT INTO rfq (id, account_id, branch_id, channel_id, status, created_at, updated_at)
				VALUES ($1, $2, $3, $4, 'RECEIVED', now() - interval '7 days' + $5::interval, now() - interval '7 days' + $5::interval)`,
				id, account, branch, channel, offset); err != nil {
				return err
			}
			t.Cleanup(func() { mustCleanup(t, db.CrossAccount(), `DELETE FROM rfq WHERE id = $1`, id) })
			items, err := NewRFQRepository().ListByTenant(ctx, q, tenant, false, domain.ARCAEnvironmentHomologation, 7*24*time.Hour)
			if err != nil {
				return err
			}
			for _, item := range items {
				if item.ID == id && item.Stale != (offset == "-0.000001 seconds") {
					t.Errorf("offset %s: stale = %v", offset, item.Stale)
				}
			}
		}
		items, err := NewRFQRepository().ListByTenant(ctx, q, tenant, false, domain.ARCAEnvironmentHomologation, 8*24*time.Hour)
		if err != nil {
			return err
		}
		for _, item := range items {
			if item.Stale {
				t.Errorf("8-day threshold marked a 7-day-old order stale")
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestRFQRepository_QueueActivityIncludesEveryClientMessage(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	account := seedAccount(t, db, "queue client activity")
	branch := branchOf(t, db, account)
	channel := seedChannel(t, db, account, branch, domain.ChannelTypeWhatsApp, true)
	tenant := domain.Tenant{AccountID: account, BranchID: branch, Role: domain.UserRoleAdmin}
	var now time.Time
	if err := db.CrossAccount().QueryRow(ctx, `SELECT now()`).Scan(&now); err != nil {
		t.Fatal(err)
	}
	status := domain.QuoteStatusSent
	rfqID, quoteID := seedQueueOrder(t, db, account, branch, channel, now.Add(-30*24*time.Hour), &status, nil)
	if item, err := getByRFQID(t, db, tenant, rfqID); err != nil || !item.Stale {
		t.Fatalf("old order stale = %v, error = %v", item, err)
	}
	for i, author := range []domain.MessageAuthorType{domain.MessageAuthorClient, domain.MessageAuthorClient, domain.MessageAuthorSeller} {
		at := now.Add(time.Duration(i) * time.Second)
		if err := db.InTenantTx(ctx, tenant, func(q Querier) error {
			_, err := NewQuoteMessageRepository().Create(ctx, q, account, branch, domain.NewQuoteMessage{ID: uuid.New(), QuoteID: quoteID, AuthorType: author, Body: "message", ReceivedAt: at})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		item, err := getByRFQID(t, db, tenant, rfqID)
		if err != nil {
			t.Fatal(err)
		}
		want := at
		if author == domain.MessageAuthorSeller {
			want = now.Add(time.Second)
		}
		if item.Stale || !item.LastActivityAt.Equal(want) {
			t.Errorf("message %d: activity %v stale %v, want %v / false", i, item.LastActivityAt, item.Stale, want)
		}
	}
}

func TestQuoteRepository_FlagStalledSkipsExpiredOffers(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	account := seedAccount(t, db, "queue followup expiry")
	branch := branchOf(t, db, account)
	channel := seedChannel(t, db, account, branch, domain.ChannelTypeWhatsApp, true)
	var now time.Time
	if err := db.CrossAccount().QueryRow(ctx, `SELECT now()`).Scan(&now); err != nil {
		t.Fatal(err)
	}
	old, expired, future := now.Add(-30*24*time.Hour), now.Add(-time.Hour), now.Add(time.Hour)
	sent, draft := domain.QuoteStatusSent, domain.QuoteStatusDraft
	want := map[uuid.UUID]bool{}
	for _, tc := range []struct {
		status  domain.QuoteStatus
		expiry  *time.Time
		flagged bool
	}{
		{sent, &expired, false}, {sent, &future, true}, {sent, nil, true}, {draft, &expired, true},
	} {
		_, id := seedQueueOrder(t, db, account, branch, channel, old, &tc.status, tc.expiry)
		want[id] = tc.flagged
	}
	if err := db.InTenantTx(ctx, domain.Tenant{AccountID: account, BranchID: branch}, func(q Querier) error {
		_, err := NewQuoteRepository().FlagStalledCrossAccount(ctx, q, []domain.QuoteStatus{sent, draft}, now.Add(-7*24*time.Hour), 10000)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for id, expected := range want {
		var flagged bool
		if err := db.CrossAccount().QueryRow(ctx, `SELECT needs_followup FROM quote WHERE account_id = $1 AND id = $2`, account, id).Scan(&flagged); err != nil {
			t.Fatal(err)
		}
		if flagged != expected {
			t.Errorf("quote %s flagged = %v, want %v", id, flagged, expected)
		}
	}
}
