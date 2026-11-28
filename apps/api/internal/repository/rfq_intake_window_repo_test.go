//go:build integration

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/santialemarino/coti/apps/api/internal/domain"
)

// seedWindowedRFQ opens an order with a window for sender and removes both when the test ends.
func seedWindowedRFQ(t *testing.T, db *DB, accountID, branchID uuid.UUID, sender string,
	openedAt, closesAt time.Time,
) (rfqID, channelID uuid.UUID) {
	t.Helper()
	rfqID = seedRFQFor(t, db, accountID, branchID)
	if err := db.CrossAccount().QueryRow(context.Background(),
		`SELECT channel_id FROM rfq WHERE id = $1`, rfqID).Scan(&channelID); err != nil {
		t.Fatalf("channel of rfq: %v", err)
	}
	if err := NewRFQIntakeWindowRepository().Open(context.Background(), db.CrossAccount(),
		domain.NewIntakeWindow{AccountID: accountID, BranchID: branchID, RFQID: rfqID,
			ChannelID: channelID, SenderID: sender, OpenedAt: openedAt, ClosesAt: closesAt}); err != nil {
		t.Fatalf("open window: %v", err)
	}
	t.Cleanup(func() {
		mustCleanup(t, db.CrossAccount(), `DELETE FROM rfq_intake_window WHERE rfq_id = $1`, rfqID)
	})
	return rfqID, channelID
}

func seedQuoteOn(t *testing.T, db *DB, accountID, branchID, rfqID uuid.UUID, status string) {
	t.Helper()
	quoteID := uuid.New()
	if _, err := db.CrossAccount().Exec(context.Background(),
		`INSERT INTO quote (id, account_id, number, branch_id, rfq_id, current_status)
		 VALUES ($1::uuid, $2, (('x'||substr(replace($1::uuid::text,'-',''),1,15))::bit(60)::bigint), $3, $4,
		         $5::quote_status)`, quoteID, accountID, branchID, rfqID, status); err != nil {
		t.Fatalf("seed quote: %v", err)
	}
	t.Cleanup(func() { mustCleanup(t, db.CrossAccount(), `DELETE FROM quote WHERE id = $1`, quoteID) })
}

// An order whose sender may still be writing is not read: the sweep would extract over half of it.
func TestRFQAttachmentRepository_ClaimPendingByRFQ_WaitsForAnOpenIntakeWindow(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	accountID := seedAccount(t, db, "Intake window claim")
	branchID := branchOf(t, db, accountID)
	now := time.Now()
	rfqID, _ := seedWindowedRFQ(t, db, accountID, branchID, "549111", now.Add(-time.Minute),
		now.Add(time.Minute))
	attachmentID := insertAttachment(t, db, accountID, rfqID, "PENDING", nil)

	claimed, err := NewRFQAttachmentRepository().ClaimPendingByRFQ(ctx, db.CrossAccount(),
		everyPendingOrder, 15*time.Minute, now)
	if err != nil {
		t.Fatalf("ClaimPendingByRFQ() = %v", err)
	}
	for _, c := range claimed {
		if c.ID == attachmentID {
			t.Fatalf("ClaimPendingByRFQ() took an order whose window is open")
		}
	}
	if status := statusOf(t, db, attachmentID); status != "PENDING" {
		t.Errorf("status = %q, want PENDING while the window is open", status)
	}

	claimed, err = NewRFQAttachmentRepository().ClaimPendingByRFQ(ctx, db.CrossAccount(),
		everyPendingOrder, 15*time.Minute, now.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("ClaimPendingByRFQ() = %v", err)
	}
	took := false
	for _, c := range claimed {
		took = took || c.ID == attachmentID
	}
	if !took {
		t.Errorf("ClaimPendingByRFQ() left the order once its window closed")
	}
}

// A later message joins only the sender's latest order, and only while nobody quoted it.
func TestRFQIntakeWindowRepository_FindAppendable_TakesOnlyTheLatestUnquotedOrder(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	accountID := seedAccount(t, db, "Intake window appendable")
	branchID := branchOf(t, db, accountID)
	repo := NewRFQIntakeWindowRepository()
	now := time.Now().UTC().Truncate(time.Microsecond)
	sender := "549" + uuid.NewString()[:8]
	rfqID, channelID := seedWindowedRFQ(t, db, accountID, branchID, sender, now.Add(-10*time.Minute),
		now.Add(-8*time.Minute))
	find := func(since time.Time) *domain.IntakeWindow {
		t.Helper()
		var window *domain.IntakeWindow
		if err := db.InTenantTx(ctx, domain.Tenant{AccountID: accountID, BranchID: branchID},
			func(q Querier) error {
				var err error
				window, err = repo.FindAppendable(ctx, q, accountID, branchID, channelID, sender, since)
				return err
			}); err != nil {
			t.Fatalf("FindAppendable() = %v", err)
		}
		return window
	}

	if got := find(now.Add(-time.Hour)); got == nil || got.RFQID != rfqID {
		t.Fatalf("FindAppendable() = %#v, want the order still being read", got)
	}
	if got := find(now.Add(-5 * time.Minute)); got != nil {
		t.Errorf("FindAppendable() = %#v, want nothing older than since", got)
	}
	seedQuoteOn(t, db, accountID, branchID, rfqID, "DRAFT")
	if got := find(now.Add(-time.Hour)); got == nil || got.RFQID != rfqID {
		t.Errorf("FindAppendable() = %#v, want the unquoted draft", got)
	}
	if _, err := db.CrossAccount().Exec(ctx, `UPDATE quote SET current_status = 'QUOTED'
		WHERE rfq_id = $1`, rfqID); err != nil {
		t.Fatalf("quote the order: %v", err)
	}
	if got := find(now.Add(-time.Hour)); got != nil {
		t.Errorf("FindAppendable() = %#v, want nothing once the order was quoted", got)
	}
}

func TestRFQAttachmentRepository_DeleteTextOnly_KeepsAnOrderThatCarriesAFile(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	accountID := seedAccount(t, db, "Intake text only")
	branchID := branchOf(t, db, accountID)
	rfqID := seedRFQFor(t, db, accountID, branchID)
	fileID := insertAttachment(t, db, accountID, rfqID, "PENDING", nil)
	repo := NewRFQAttachmentRepository()

	deleted, err := repo.DeleteTextOnly(ctx, db.CrossAccount(), accountID, rfqID)
	if err != nil || deleted {
		t.Fatalf("DeleteTextOnly() = %t, %v; want the order kept", deleted, err)
	}
	if status := statusOf(t, db, fileID); status != "PENDING" {
		t.Errorf("file status = %q, want it untouched", status)
	}
	mustCleanup(t, db.CrossAccount(), `UPDATE rfq_attachment SET type = 'TEXT' WHERE id = $1`, fileID)
	if deleted, err = repo.DeleteTextOnly(ctx, db.CrossAccount(), accountID, rfqID); err != nil || !deleted {
		t.Fatalf("DeleteTextOnly() = %t, %v; want the texts removed", deleted, err)
	}
	if pending := pendingCountFor(t, db, rfqID); pending != 0 {
		t.Errorf("pending = %d, want none left", pending)
	}
}

// A split takes what arrived since the order was appended to, back to the sweep, and nothing older.
func TestRFQAttachmentRepository_MoveSince_TakesOnlyTheLaterFiles(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	accountID := seedAccount(t, db, "Intake move since")
	branchID := branchOf(t, db, accountID)
	fromID := seedRFQFor(t, db, accountID, branchID)
	toID := seedRFQFor(t, db, accountID, branchID)
	older := insertAttachment(t, db, accountID, fromID, "DONE", nil)
	time.Sleep(50 * time.Millisecond)
	since := time.Now()
	time.Sleep(50 * time.Millisecond)
	later := insertAttachment(t, db, accountID, fromID, "DONE", nil)

	if err := NewRFQAttachmentRepository().MoveSince(ctx, db.CrossAccount(), accountID, fromID, toID,
		since); err != nil {
		t.Fatalf("MoveSince() = %v", err)
	}
	var olderRFQ, laterRFQ uuid.UUID
	if err := db.CrossAccount().QueryRow(ctx, `SELECT
		(SELECT rfq_id FROM rfq_attachment WHERE id = $1), (SELECT rfq_id FROM rfq_attachment WHERE id = $2)`,
		older, later).Scan(&olderRFQ, &laterRFQ); err != nil {
		t.Fatalf("read moved rows: %v", err)
	}
	if olderRFQ != fromID || laterRFQ != toID {
		t.Errorf("rfqs = %v / %v, want the older kept on %v and the later on %v", olderRFQ, laterRFQ,
			fromID, toID)
	}
	if status := statusOf(t, db, later); status != "PENDING" {
		t.Errorf("moved status = %q, want PENDING for the sweep", status)
	}
	if status := statusOf(t, db, older); status != "DONE" {
		t.Errorf("kept status = %q, want DONE", status)
	}
}
