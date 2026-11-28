//go:build integration

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/santialemarino/coti/apps/api/internal/domain"
)

// A product counts as bought when the same client accepted another quote with it; this quote, another
// client's sale and a quote not accepted do not count.
func TestQuoteRepository_ListBoughtProductIDs_ReadsTheClientsAcceptedSales(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	accountID := seedAccount(t, db, "Bought products")
	branchID := branchOf(t, db, accountID)
	bought := seedProduct(t, db, accountID, "Cemento Avellaneda")
	offeredOnly := seedProduct(t, db, accountID, "Cemento Loma Negra")
	priceCleanup(t, db, bought)
	priceCleanup(t, db, offeredOnly)
	clientID, otherClientID := seedClient(t, db, accountID), seedClient(t, db, accountID)
	current, _, _ := seedQuoteChain(t, db, accountID, branchID, offeredOnly)
	sale, _, _ := seedQuoteChain(t, db, accountID, branchID, bought)
	otherSale, _, _ := seedQuoteChain(t, db, accountID, branchID, offeredOnly)
	pending, _, _ := seedQuoteChain(t, db, accountID, branchID, offeredOnly)
	for _, set := range []struct {
		quote, client uuid.UUID
		status        string
	}{
		{current, clientID, "DRAFT"}, {sale, clientID, "ACCEPTED"},
		{otherSale, otherClientID, "ACCEPTED"}, {pending, clientID, "SENT"},
	} {
		if _, err := db.CrossAccount().Exec(ctx, `UPDATE quote SET client_id = $2,
			current_status = $3::quote_status WHERE id = $1`, set.quote, set.client, set.status); err != nil {
			t.Fatalf("seed quote state: %v", err)
		}
	}
	t.Cleanup(func() {
		mustCleanup(t, db.CrossAccount(), `UPDATE quote SET client_id = NULL WHERE id = ANY($1)`,
			[]uuid.UUID{current, sale, otherSale, pending})
	})

	got, err := NewQuoteRepository().ListBoughtProductIDs(ctx, db.CrossAccount(),
		domain.Tenant{AccountID: accountID, Role: domain.UserRoleAdmin}, clientID,
		current, []uuid.UUID{bought, offeredOnly})
	if err != nil {
		t.Fatalf("ListBoughtProductIDs() = %v", err)
	}
	if len(got) != 1 || got[0] != bought {
		t.Errorf("bought = %v, want only %v", got, bought)
	}
}

// Confirming suggested lines settles only ambiguous lines that carry a proposed product.
func TestQuoteRepository_ConfirmSuggested_SettlesOnlyProposedAmbiguousLines(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	accountID := seedAccount(t, db, "Confirm suggested")
	branchID := branchOf(t, db, accountID)
	productID := seedProduct(t, db, accountID, "Hidrófugo")
	priceCleanup(t, db, productID)
	_, versionID, proposed := seedQuoteChain(t, db, accountID, branchID, productID)
	unproposed, matched := uuid.New(), uuid.New()
	if _, err := db.CrossAccount().Exec(ctx, `UPDATE quote_item SET match_status = 'AMBIGUOUS',
		confidence_score = 0.6 WHERE id = $1`, proposed); err != nil {
		t.Fatalf("seed ambiguous: %v", err)
	}
	if _, err := db.CrossAccount().Exec(ctx, `INSERT INTO quote_item
		(id, account_id, version_id, product_id, requested_description, quantity, match_status)
		VALUES ($1, $3, $4, NULL, 'algo raro', 1, 'AMBIGUOUS'),
		       ($2, $3, $4, $5, 'arena', 2, 'MATCHED')`,
		unproposed, matched, accountID, versionID, productID); err != nil {
		t.Fatalf("seed lines: %v", err)
	}

	settled, err := NewQuoteRepository().ConfirmSuggested(ctx, db.CrossAccount(), accountID, versionID,
		[]uuid.UUID{proposed, unproposed, matched})
	if err != nil {
		t.Fatalf("ConfirmSuggested() = %v", err)
	}
	if len(settled) != 1 || settled[0] != proposed {
		t.Errorf("settled = %v, want only the proposed ambiguous line", settled)
	}
	var status string
	if err := db.CrossAccount().QueryRow(ctx, `SELECT match_status::text FROM quote_item WHERE id = $1`,
		unproposed).Scan(&status); err != nil || status != "AMBIGUOUS" {
		t.Errorf("unproposed line = %q (%v), want it left AMBIGUOUS", status, err)
	}
}

// Marking the client contacted clears the follow-up flag and restarts the stalled clock.
func TestQuoteRepository_TouchActivity_ClearsTheFollowup(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	accountID := seedAccount(t, db, "Touch activity")
	branchID := branchOf(t, db, accountID)
	productID := seedProduct(t, db, accountID, "Cal")
	priceCleanup(t, db, productID)
	quoteID, _, _ := seedQuoteChain(t, db, accountID, branchID, productID)
	if _, err := db.CrossAccount().Exec(ctx, `UPDATE quote SET updated_at = now() - interval '5 days'
		WHERE id = $1`, quoteID); err != nil {
		t.Fatalf("age quote: %v", err)
	}
	if _, err := db.CrossAccount().Exec(ctx, `UPDATE quote SET needs_followup = TRUE,
		followup_flagged_at = now() WHERE id = $1`, quoteID); err != nil {
		t.Fatalf("flag quote: %v", err)
	}

	if err := NewQuoteRepository().TouchActivity(ctx, db.CrossAccount(), accountID, branchID,
		quoteID); err != nil {
		t.Fatalf("TouchActivity() = %v", err)
	}
	var flagged bool
	var updated time.Time
	if err := db.CrossAccount().QueryRow(ctx, `SELECT needs_followup, updated_at FROM quote
		WHERE id = $1`, quoteID).Scan(&flagged, &updated); err != nil {
		t.Fatalf("read quote: %v", err)
	}
	if flagged || time.Since(updated) > time.Minute {
		t.Errorf("flagged %t, updated %v; want the flag cleared and the clock restarted", flagged, updated)
	}
	if err := NewQuoteRepository().TouchActivity(ctx, db.CrossAccount(), accountID, uuid.New(),
		quoteID); err == nil {
		t.Error("TouchActivity() from another branch = nil, want not found")
	}
}

// A seller sees «Lo compró antes» only for sales they can see in the client's history: their branch,
// and their own or unassigned quotes.
func TestQuoteRepository_ListBoughtProductIDs_StaysWithinTheSellersReach(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	accountID := seedAccount(t, db, "Bought products reach")
	branchID := branchOf(t, db, accountID)
	otherBranchID := seedExtraBranch(t, db, accountID, "Sucursal Oeste")
	product := seedProduct(t, db, accountID, "Arena gruesa")
	priceCleanup(t, db, product)
	clientID := seedClient(t, db, accountID)
	current, _, _ := seedQuoteChain(t, db, accountID, branchID, product)
	elsewhere, _, _ := seedQuoteChain(t, db, accountID, otherBranchID, product)
	for _, quote := range []uuid.UUID{current, elsewhere} {
		if _, err := db.CrossAccount().Exec(ctx, `UPDATE quote SET client_id = $2,
			current_status = CASE WHEN id = $3 THEN 'ACCEPTED'::quote_status ELSE current_status END
			WHERE id = $1`, quote, clientID, elsewhere); err != nil {
			t.Fatalf("seed quote: %v", err)
		}
	}
	t.Cleanup(func() {
		mustCleanup(t, db.CrossAccount(), `UPDATE quote SET client_id = NULL WHERE id = ANY($1)`,
			[]uuid.UUID{current, elsewhere})
	})
	seller := domain.Tenant{AccountID: accountID, BranchID: branchID, UserID: uuid.New(),
		Role: domain.UserRoleSeller}

	got, err := NewQuoteRepository().ListBoughtProductIDs(ctx, db.CrossAccount(), seller, clientID,
		current, []uuid.UUID{product})
	if err != nil || len(got) != 0 {
		t.Errorf("seller in another branch = %v, %v; want nothing", got, err)
	}
	admin := domain.Tenant{AccountID: accountID, Role: domain.UserRoleAdmin}
	if got, err = NewQuoteRepository().ListBoughtProductIDs(ctx, db.CrossAccount(), admin, clientID,
		current, []uuid.UUID{product}); err != nil || len(got) != 1 {
		t.Errorf("admin = %v, %v; want the sale from the other branch", got, err)
	}
}

// A reason explains the quantity it was given for: changing the quantity, by the seller or from a
// customer's message, drops it, and writing the same quantity keeps it.
func TestQuoteRepository_QuantityChangeDropsItsReason(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	accountID := seedAccount(t, db, "Quantity reason")
	branchID := branchOf(t, db, accountID)
	product := seedProduct(t, db, accountID, "Cemento")
	priceCleanup(t, db, product)
	_, versionID, itemID := seedQuoteChain(t, db, accountID, branchID, product)
	reason := func() *string {
		t.Helper()
		var got *string
		if err := db.CrossAccount().QueryRow(ctx, `SELECT quantity_rationale FROM quote_item
			WHERE id = $1`, itemID).Scan(&got); err != nil {
			t.Fatalf("read reason: %v", err)
		}
		return got
	}
	setReason := func() {
		t.Helper()
		if _, err := db.CrossAccount().Exec(ctx, `UPDATE quote_item SET quantity_rationale = 'Pidió 10'
			WHERE id = $1`, itemID); err != nil {
			t.Fatalf("seed reason: %v", err)
		}
	}
	repo := NewQuoteRepository()

	setReason()
	if err := repo.UpdateItemQuantities(ctx, db.CrossAccount(), accountID, versionID,
		[]domain.QuoteItemQuantityUpdate{{ItemID: itemID, Quantity: decimal.NewFromInt(10)}}); err != nil {
		t.Fatalf("UpdateItemQuantities(same) = %v", err)
	}
	if reason() == nil {
		t.Error("the same quantity dropped its reason")
	}
	if err := repo.UpdateItemQuantities(ctx, db.CrossAccount(), accountID, versionID,
		[]domain.QuoteItemQuantityUpdate{{ItemID: itemID, Quantity: decimal.NewFromInt(100)}}); err != nil {
		t.Fatalf("UpdateItemQuantities(new) = %v", err)
	}
	if got := reason(); got != nil {
		t.Errorf("reason after a customer change = %q, want none", *got)
	}

	setReason()
	quantity := decimal.NewFromInt(40)
	if _, err := repo.UpdateItem(ctx, db.CrossAccount(), accountID, versionID, itemID,
		domain.QuoteItemUpdate{Quantity: &quantity}); err != nil {
		t.Fatalf("UpdateItem() = %v", err)
	}
	if got := reason(); got != nil {
		t.Errorf("reason after the seller's change = %q, want none", *got)
	}
}
