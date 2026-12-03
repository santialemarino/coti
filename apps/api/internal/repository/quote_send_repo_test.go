//go:build integration

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/santialemarino/coti/apps/api/internal/domain"
)

func TestQuoteSendRepository_ListByQuote_OrdersAndNarrowsToBranch(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	accountID := seedAccount(t, db, "Quote send tracking")
	branchID := branchOf(t, db, accountID)
	otherBranchID := seedExtraBranch(t, db, accountID, "Sucursal Sur")
	productID := seedProduct(t, db, accountID, "Cemento Portland 50kg")
	priceCleanup(t, db, productID)
	quoteID, versionID, _ := seedQuoteChain(t, db, accountID, branchID, productID)
	otherQuoteID, otherVersionID, _ := seedQuoteChain(t, db, accountID, otherBranchID, productID)

	t.Cleanup(func() {
		mustCleanup(t, db.CrossAccount(),
			`DELETE FROM quote_send WHERE version_id IN ($1, $2)`, versionID, otherVersionID)
	})

	channelID := channelForQuote(t, db, quoteID)
	otherChannelID := channelForQuote(t, db, otherQuoteID)
	olderID, newerID := uuid.New(), uuid.New()
	olderAt := time.Date(2026, time.September, 4, 9, 0, 0, 0, time.UTC)
	newerAt := olderAt.Add(time.Hour)
	expiresAt := newerAt.AddDate(0, 0, 7)
	if _, err := db.CrossAccount().Exec(ctx,
		`INSERT INTO quote_send (id, account_id, version_id, channel_id, idempotency_key,
		                         destination, public_token, format, validity_days, sent_at,
		                         expires_at, tracking_status, created_at)
		 VALUES ($1, $2, $3, $4, $5, '+5491155550101', 'older-token', 'WEBAPP_LINK', 7, $6,
		         $8, 'SENT', $6),
		        ($9, $2, $3, $4, $10, '+5491155550102', 'newer-token', 'WEBAPP_LINK', 7, $7,
		         $8, 'VIEWED', $7),
		        ($11, $2, $12, $13, $14, '+5491155550103', 'other-token', 'WEBAPP_LINK', 7, $7,
		         $8, 'DELIVERED', $7)`,
		olderID, accountID, versionID, channelID, uuid.New(), olderAt, newerAt, expiresAt,
		newerID, uuid.New(), uuid.New(), otherVersionID, otherChannelID, uuid.New()); err != nil {
		t.Fatalf("seed quote sends: %v", err)
	}

	repo := NewQuoteSendRepository()
	var sends []domain.QuoteSend
	if err := db.InTenantTx(ctx,
		domain.Tenant{AccountID: accountID, BranchID: branchID, Role: domain.UserRoleAdmin},
		func(q Querier) error {
			var readErr error
			sends, readErr = repo.ListByQuote(ctx, q, accountID, branchID, quoteID)
			return readErr
		}); err != nil {
		t.Fatalf("ListByQuote() = %v, want no error", err)
	}
	if len(sends) != 2 {
		t.Fatalf("sends = %d, want two attempts for the selected quote", len(sends))
	}
	if sends[0].ID != newerID || sends[0].TrackingStatus != domain.SendTrackingStatusViewed ||
		sends[1].ID != olderID || sends[1].TrackingStatus != domain.SendTrackingStatusSent {
		t.Errorf("sends = %+v, want newest VIEWED then older SENT", sends)
	}
	if sends[0].ChannelType != domain.ChannelTypeWhatsApp || sends[0].ExpiresAt == nil {
		t.Errorf("newest send = %+v, want channel and expiry populated", sends[0])
	}

	if err := db.InTenantTx(ctx,
		domain.Tenant{AccountID: accountID, BranchID: otherBranchID, Role: domain.UserRoleAdmin},
		func(q Querier) error {
			var readErr error
			sends, readErr = repo.ListByQuote(ctx, q, accountID, otherBranchID, quoteID)
			return readErr
		}); err != nil {
		t.Fatalf("wrong-branch ListByQuote() = %v, want no error", err)
	}
	if len(sends) != 0 {
		t.Errorf("wrong branch read %d sends, want none", len(sends))
	}
}

func channelForQuote(t *testing.T, db *DB, quoteID uuid.UUID) uuid.UUID {
	t.Helper()
	var channelID uuid.UUID
	if err := db.CrossAccount().QueryRow(context.Background(),
		`SELECT rfq.channel_id
		 FROM quote
		 JOIN rfq ON rfq.account_id = quote.account_id AND rfq.id = quote.rfq_id
		 WHERE quote.id = $1`,
		quoteID).Scan(&channelID); err != nil {
		t.Fatalf("read quote channel: %v", err)
	}
	return channelID
}

func TestQuoteSendRepository_ApplyProviderStatuses_MovesOnlyForwardOnItsChannel(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	accountID := seedAccount(t, db, "Quote send provider statuses")
	branchID := branchOf(t, db, accountID)
	otherBranchID := seedExtraBranch(t, db, accountID, "Sucursal Oeste")
	productID := seedProduct(t, db, accountID, "Arena fina")
	priceCleanup(t, db, productID)
	quoteID, versionID, _ := seedQuoteChain(t, db, accountID, branchID, productID)
	otherQuoteID, otherVersionID, _ := seedQuoteChain(t, db, accountID, otherBranchID, productID)
	t.Cleanup(func() {
		mustCleanup(t, db.CrossAccount(),
			`DELETE FROM quote_send WHERE version_id IN ($1, $2)`, versionID, otherVersionID)
	})
	channelID := channelForQuote(t, db, quoteID)
	otherChannelID := channelForQuote(t, db, otherQuoteID)

	ids := map[string]uuid.UUID{}
	for _, seed := range []struct {
		reference, status string
		channel, version  uuid.UUID
	}{
		{"wamid.sent", "SENT", channelID, versionID},
		{"wamid.delivered", "DELIVERED", channelID, versionID},
		{"wamid.viewed", "VIEWED", channelID, versionID},
		{"wamid.refused", "SENT", channelID, versionID},
		{"wamid.late-failure", "DELIVERED", channelID, versionID},
		{"wamid.elsewhere", "SENT", otherChannelID, otherVersionID},
	} {
		ids[seed.reference] = uuid.New()
		if _, err := db.CrossAccount().Exec(ctx,
			`INSERT INTO quote_send (id, account_id, version_id, channel_id, destination,
			   provider_reference, format, sent_at, expires_at, tracking_status)
			 VALUES ($1, $2, $3, $4, '+5491155550101', $5, 'WEBAPP_LINK', now(), now() + interval '7 days',
			   $6::send_tracking_status)`,
			ids[seed.reference], accountID, seed.version, seed.channel, seed.reference, seed.status); err != nil {
			t.Fatalf("seed %s: %v", seed.reference, err)
		}
	}

	repo := NewQuoteSendRepository()
	var changed []domain.QuoteSend
	if err := db.InTenantTx(ctx, domain.Tenant{AccountID: accountID, BranchID: branchID,
		Role: domain.UserRoleAdmin}, func(q Querier) error {
		var err error
		changed, err = repo.ApplyProviderStatuses(ctx, q, accountID, channelID,
			[]domain.ProviderDeliveryStatus{
				{ProviderReference: "wamid.sent", Status: domain.SendTrackingStatusDelivered},
				{ProviderReference: "wamid.delivered", Status: domain.SendTrackingStatusViewed},
				{ProviderReference: "wamid.viewed", Status: domain.SendTrackingStatusDelivered},
				{ProviderReference: "wamid.refused", Status: domain.SendTrackingStatusFailed},
				{ProviderReference: "wamid.late-failure", Status: domain.SendTrackingStatusFailed},
				{ProviderReference: "wamid.elsewhere", Status: domain.SendTrackingStatusViewed},
				{ProviderReference: "wamid.unknown", Status: domain.SendTrackingStatusViewed},
			})
		return err
	}); err != nil {
		t.Fatalf("ApplyProviderStatuses() = %v, want no error", err)
	}
	if len(changed) != 3 {
		t.Errorf("changed = %d sends, want the three forward moves", len(changed))
	}

	want := map[string]string{"wamid.sent": "DELIVERED", "wamid.delivered": "VIEWED",
		"wamid.viewed": "VIEWED", "wamid.refused": "FAILED", "wamid.late-failure": "DELIVERED",
		"wamid.elsewhere": "SENT"}
	for reference, status := range want {
		var got string
		if err := db.CrossAccount().QueryRow(ctx,
			`SELECT tracking_status::text FROM quote_send WHERE id = $1`, ids[reference]).Scan(&got); err != nil {
			t.Fatalf("read %s: %v", reference, err)
		}
		if got != status {
			t.Errorf("%s = %s, want %s", reference, got, status)
		}
	}
	for reference, seen := range map[string]bool{"wamid.delivered": true, "wamid.sent": false,
		"wamid.elsewhere": false} {
		var viewed bool
		if err := db.CrossAccount().QueryRow(ctx,
			`SELECT viewed_at IS NOT NULL FROM quote_send WHERE id = $1`, ids[reference]).Scan(&viewed); err != nil {
			t.Fatalf("read %s: %v", reference, err)
		}
		if viewed != seen {
			t.Errorf("%s viewed_at set = %t, want %t", reference, viewed, seen)
		}
	}
}

// The list reads the current version's sends only: a view on an older version does not count, a view
// through a follow-up link does, and the latest send operation reports the best outcome among the
// phones and addresses it reached at once. A view never revives a failed delivery.
func TestQuoteSendRepository_MarkViewed_ShowsOnTheOrderList(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	accountID := seedAccount(t, db, "Quote send viewed")
	branchID := branchOf(t, db, accountID)
	productID := seedProduct(t, db, accountID, "Cal hidratada")
	priceCleanup(t, db, productID)
	quoteID, versionID, _ := seedQuoteChain(t, db, accountID, branchID, productID)
	oldVersionID := uuid.New()
	if _, err := db.CrossAccount().Exec(ctx, `INSERT INTO quote_version
		(id, account_id, quote_id, version_number, is_immutable, frozen_at) VALUES ($1, $2, $3, 99, TRUE, now())`,
		oldVersionID, accountID, quoteID); err != nil {
		t.Fatalf("seed old version: %v", err)
	}
	t.Cleanup(func() {
		mustCleanup(t, db.CrossAccount(), `DELETE FROM quote_send WHERE version_id IN ($1, $2)`,
			versionID, oldVersionID)
		mustCleanup(t, db.CrossAccount(), `DELETE FROM quote_version WHERE id = $1`, oldVersionID)
	})
	channelID := channelForQuote(t, db, quoteID)
	var rfqID uuid.UUID
	if err := db.CrossAccount().QueryRow(ctx, `SELECT rfq_id FROM quote WHERE id = $1`,
		quoteID).Scan(&rfqID); err != nil {
		t.Fatalf("read rfq: %v", err)
	}
	expires := time.Now().Add(26 * time.Hour).UTC().Truncate(time.Second)
	operation := uuid.New()
	for _, seed := range []struct {
		token, status, purpose, age string
		version, key                uuid.UUID
		viewed                      bool
	}{
		{"tok-old", "VIEWED", "QUOTE", "3 days", oldVersionID, uuid.New(), true},
		{"tok-followup", "DELIVERED", "FOLLOWUP", "2 hours", versionID, uuid.New(), false},
		{"tok-failed", "FAILED", "QUOTE", "1 hour", versionID, uuid.New(), false},
		{"tok-phone", "DELIVERED", "QUOTE", "0", versionID, operation, false},
		{"tok-mail", "SENT", "QUOTE", "0", versionID, operation, false},
	} {
		if _, err := db.CrossAccount().Exec(ctx,
			`INSERT INTO quote_send (account_id, version_id, channel_id, destination, public_token,
			   format, sent_at, expires_at, tracking_status, purpose, idempotency_key, created_at, viewed_at)
			 VALUES ($1, $2, $3, $4, $4, 'WEBAPP_LINK', now(), $5, $6::send_tracking_status,
			   $7::quote_delivery_purpose, $8, now() - $9::interval, CASE WHEN $10 THEN now() END)`,
			accountID, seed.version, channelID, seed.token, expires, seed.status, seed.purpose, seed.key,
			seed.age, seed.viewed); err != nil {
			t.Fatalf("seed %s: %v", seed.token, err)
		}
	}

	repo := NewQuoteSendRepository()
	tenant := domain.Tenant{AccountID: accountID, BranchID: branchID, Role: domain.UserRoleAdmin}
	read := func() *domain.RfqListItem {
		t.Helper()
		var item *domain.RfqListItem
		if err := db.InTenantTx(ctx, tenant, func(q Querier) error {
			var err error
			item, err = NewRFQRepository().GetByRFQID(ctx, q, tenant, rfqID, domain.ARCAEnvironmentHomologation, 7*24*time.Hour)
			return err
		}); err != nil {
			t.Fatalf("GetByRFQID() = %v", err)
		}
		return item
	}
	mark := func(token string) {
		t.Helper()
		if err := db.InTenantTx(ctx, tenant, func(q Querier) error {
			return repo.MarkViewed(ctx, q, accountID, token)
		}); err != nil {
			t.Fatalf("MarkViewed(%s) = %v", token, err)
		}
	}
	status := func(item *domain.RfqListItem) domain.SendTrackingStatus {
		if item.LastDeliveryStatus == nil {
			return ""
		}
		return *item.LastDeliveryStatus
	}

	if item := read(); item.ViewedAt != nil || status(item) != domain.SendTrackingStatusDelivered ||
		item.ExpiresAt == nil || !item.ExpiresAt.Equal(expires) {
		t.Fatalf("before = viewed %v, last %q, expires %v; want unseen (the old version's view "+
			"ignored), DELIVERED from the latest operation, %v", item.ViewedAt, status(item),
			item.ExpiresAt, expires)
	}
	mark("tok-followup")
	if item := read(); item.ViewedAt == nil || status(item) != domain.SendTrackingStatusDelivered {
		t.Errorf("after the follow-up view = viewed %v, last %q; want seen, still DELIVERED",
			item.ViewedAt, status(item))
	}
	mark("tok-failed")
	mark("tok-phone")
	if item := read(); status(item) != domain.SendTrackingStatusViewed {
		t.Errorf("after the phone view = last %q, want VIEWED", status(item))
	}
	var failed string
	if err := db.CrossAccount().QueryRow(ctx, `SELECT tracking_status::text FROM quote_send
		WHERE public_token = 'tok-failed'`).Scan(&failed); err != nil || failed != "FAILED" {
		t.Errorf("failed delivery = %q (%v), want it left FAILED", failed, err)
	}
}
