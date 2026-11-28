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
