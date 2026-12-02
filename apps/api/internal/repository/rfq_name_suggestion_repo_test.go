//go:build integration

package repository

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/santialemarino/coti/apps/api/internal/domain"
)

// seedNameClient gives the order a provisional profile with one WhatsApp contact and a name
// question in promptStatus, and returns the profile.
func seedNameClient(t *testing.T, db *DB, accountID, branchID, rfqID uuid.UUID, name, promptStatus string) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	clientID, phone := uuid.New(), "+549"+uuid.NewString()[:8]
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.CrossAccount().Exec(ctx, query, args...); err != nil {
			t.Fatalf("seed name client: %v", err)
		}
	}
	exec(`INSERT INTO client(id,account_id,name) VALUES($1,$2,$3)`, clientID, accountID, name)
	exec(`INSERT INTO client_contact(account_id,client_id,kind,value,source) VALUES($1,$2,'WHATSAPP',$3,'CHANNEL')`, accountID, clientID, phone)
	exec(`INSERT INTO client_contact_outbox(account_id,branch_id,channel_id,kind,value,purpose,status)
 SELECT r.account_id,r.branch_id,r.channel_id,'WHATSAPP',$2,'REQUEST_NAME',$3::client_contact_outbox_status FROM rfq r WHERE r.id=$1`, rfqID, phone, promptStatus)
	exec(`UPDATE rfq SET client_id=$2 WHERE id=$1`, rfqID, clientID)
	t.Cleanup(func() {
		mustCleanup(t, db.CrossAccount(), `UPDATE rfq SET client_id=NULL WHERE id=$1`, rfqID)
		mustCleanup(t, db.CrossAccount(), `DELETE FROM client_contact_outbox WHERE account_id=$1 AND value=$2`, accountID, phone)
		mustCleanup(t, db.CrossAccount(), `DELETE FROM client_contact WHERE client_id=$1`, clientID)
		mustCleanup(t, db.CrossAccount(), `DELETE FROM client WHERE id=$1`, clientID)
	})
	return clientID
}

func nameSuggestionOf(t *testing.T, db *DB, tenant domain.Tenant, rfqID uuid.UUID) *domain.RFQNameSuggestion {
	t.Helper()
	var suggestion *domain.RFQNameSuggestion
	if err := db.InTenantTx(context.Background(), tenant, func(q Querier) error {
		var err error
		suggestion, err = (&RFQRepository{}).GetNameSuggestion(context.Background(), q, tenant.AccountID, tenant.BranchID, rfqID)
		return err
	}); err != nil {
		t.Fatalf("GetNameSuggestion: %v", err)
	}
	return suggestion
}

func saveNameSuggestion(t *testing.T, db *DB, tenant domain.Tenant, rfqID uuid.UUID, name string) {
	t.Helper()
	if err := db.InTenantTx(context.Background(), tenant, func(q Querier) error {
		return (&RFQRepository{}).SaveNameSuggestion(context.Background(), q, tenant.AccountID, rfqID, name)
	}); err != nil {
		t.Fatalf("SaveNameSuggestion: %v", err)
	}
}

func TestRFQRepository_NameSuggestion_OfferedOnlyWhileTheNameIsAutomatic(t *testing.T) {
	db := testDB(t)
	accountID := seedAccount(t, db, "Name suggestion")
	branchID := branchOf(t, db, accountID)
	tenant := domain.Tenant{AccountID: accountID, BranchID: branchID}

	open := seedRFQFor(t, db, accountID, branchID)
	seedNameClient(t, db, accountID, branchID, open, "Contacto WhatsApp", "SENT")
	saveNameSuggestion(t, db, tenant, open, "Juan Pérez")
	if got := nameSuggestionOf(t, db, tenant, open); got == nil || got.Name != "Juan Pérez" || got.TwinClientID != nil {
		t.Fatalf("open question: suggestion %+v, want Juan Pérez with no twin", got)
	}

	settled := seedRFQFor(t, db, accountID, branchID)
	seedNameClient(t, db, accountID, branchID, settled, "Contacto WhatsApp", "COMPLETED")
	saveNameSuggestion(t, db, tenant, settled, "Juan Pérez")
	if got := nameSuggestionOf(t, db, tenant, settled); got != nil {
		t.Errorf("settled question: suggestion %+v, want none: the seller or the customer already named it", got)
	}

	same := seedRFQFor(t, db, accountID, branchID)
	seedNameClient(t, db, accountID, branchID, same, "juan perez", "SENT")
	saveNameSuggestion(t, db, tenant, same, "Juan Pérez")
	if got := nameSuggestionOf(t, db, tenant, same); got != nil {
		t.Errorf("same name: suggestion %+v, want none when it differs only in case and accents", got)
	}
}

func TestRFQRepository_NameSuggestion_RegisteredProfileNeverGetsOne(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	accountID := seedAccount(t, db, "Name suggestion registered")
	branchID := branchOf(t, db, accountID)
	tenant := domain.Tenant{AccountID: accountID, BranchID: branchID}
	rfqID := seedRFQFor(t, db, accountID, branchID)
	clientID := seedNameClient(t, db, accountID, branchID, rfqID, "Contacto WhatsApp", "SENT")
	const taxID = "20111111112"
	if _, err := db.CrossAccount().Exec(ctx, `UPDATE client SET tax_id=$2 WHERE id=$1`, clientID, taxID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CrossAccount().Exec(ctx, `INSERT INTO customer_identity(account_id,tax_id,password_hash) VALUES($1,$2,'x')`, accountID, taxID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		mustCleanup(t, db.CrossAccount(), `DELETE FROM customer_identity WHERE account_id=$1`, accountID)
	})

	saveNameSuggestion(t, db, tenant, rfqID, "Juan Pérez")
	if got := nameSuggestionOf(t, db, tenant, rfqID); got != nil {
		t.Errorf("suggestion %+v on a registered profile, want none: the customer owns that name", got)
	}
}

// A WhatsApp order is drafted before the sender's profile is linked to it.
func TestRFQRepository_NameSuggestion_SurvivesTheProfileLinkedAfterTheDraft(t *testing.T) {
	db := testDB(t)
	accountID := seedAccount(t, db, "Name suggestion late link")
	branchID := branchOf(t, db, accountID)
	tenant := domain.Tenant{AccountID: accountID, BranchID: branchID}
	rfqID := seedRFQFor(t, db, accountID, branchID)

	saveNameSuggestion(t, db, tenant, rfqID, "Juan Pérez")
	if got := nameSuggestionOf(t, db, tenant, rfqID); got != nil {
		t.Fatalf("suggestion %+v on an order with no profile, want none yet", got)
	}
	seedNameClient(t, db, accountID, branchID, rfqID, "Contacto WhatsApp", "SENT")
	if got := nameSuggestionOf(t, db, tenant, rfqID); got == nil || got.Name != "Juan Pérez" {
		t.Errorf("suggestion %+v once the profile is linked, want Juan Pérez", got)
	}
}

func TestRFQRepository_NameSuggestion_TwinProfileIsNamed(t *testing.T) {
	db := testDB(t)
	accountID := seedAccount(t, db, "Name suggestion twin")
	branchID := branchOf(t, db, accountID)
	tenant := domain.Tenant{AccountID: accountID, BranchID: branchID}
	rfqID := seedRFQFor(t, db, accountID, branchID)
	seedNameClient(t, db, accountID, branchID, rfqID, "Contacto WhatsApp", "SENT")
	other := seedRFQFor(t, db, accountID, branchID)
	twin := seedNameClient(t, db, accountID, branchID, other, "Juan Perez", "COMPLETED")

	saveNameSuggestion(t, db, tenant, rfqID, "Juan Pérez")
	got := nameSuggestionOf(t, db, tenant, rfqID)
	if got == nil || got.TwinClientID == nil || *got.TwinClientID != twin {
		t.Fatalf("suggestion %+v, want the twin %s so the seller merges instead of renaming", got, twin)
	}
}

func TestRFQRepository_NameSuggestion_DismissedNeverComesBackAndStaysInScope(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	accountID := seedAccount(t, db, "Name suggestion dismiss")
	branchID := branchOf(t, db, accountID)
	tenant := domain.Tenant{AccountID: accountID, BranchID: branchID}
	rfqID := seedRFQFor(t, db, accountID, branchID)
	seedNameClient(t, db, accountID, branchID, rfqID, "Contacto WhatsApp", "SENT")
	saveNameSuggestion(t, db, tenant, rfqID, "Juan Pérez")

	dismiss := func(tenant domain.Tenant) error {
		return db.InTenantTx(ctx, tenant, func(q Querier) error {
			return (&RFQRepository{}).DismissNameSuggestion(ctx, q, tenant.AccountID, tenant.BranchID, rfqID)
		})
	}
	otherBranch := domain.Tenant{AccountID: accountID, BranchID: seedExtraBranch(t, db, accountID, "Norte")}
	if err := dismiss(otherBranch); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("dismiss from another branch = %v, want ErrNotFound", err)
	}
	otherAccount := seedAccount(t, db, "Name suggestion intruder")
	if err := dismiss(domain.Tenant{AccountID: otherAccount, BranchID: branchOf(t, db, otherAccount)}); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("dismiss from another account = %v, want ErrNotFound", err)
	}
	if nameSuggestionOf(t, db, tenant, rfqID) == nil {
		t.Fatal("an out-of-scope dismiss removed the suggestion")
	}

	if err := dismiss(tenant); err != nil {
		t.Fatalf("dismiss: %v", err)
	}
	saveNameSuggestion(t, db, tenant, rfqID, "Juan Pérez")
	if got := nameSuggestionOf(t, db, tenant, rfqID); got != nil {
		t.Errorf("suggestion %+v after a dismiss and a second read, want none: the dismissal wins", got)
	}
}
