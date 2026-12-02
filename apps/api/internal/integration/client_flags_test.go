//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/santialemarino/coti/apps/api/internal/domain"
	"github.com/santialemarino/coti/apps/api/internal/repository"
)

func TestClientFlags_DerivedFromScopedIdentitiesAndLiveContacts(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	account, branch := e.seedAccount(t, "Client status flags")
	other, otherBranch := e.seedAccount(t, "Other client status flags")
	tenant := domain.Tenant{AccountID: account, BranchID: branch, Role: domain.UserRoleAdmin}
	repo := repository.NewClientRepository()
	createClient := func(accountID uuid.UUID, taxID *string) uuid.UUID {
		t.Helper()
		var id uuid.UUID
		if err := e.db.CrossAccount().QueryRow(ctx, `INSERT INTO client(account_id,name,tax_id) VALUES($1,'Client flags',$2) RETURNING id`, accountID, taxID).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	activeTax, disabledTax, legacyTax := "30712345671", "20123456789", "27123456789"
	active := createClient(account, &activeTax)
	disabled := createClient(account, &disabledTax)
	legacy := createClient(account, &legacyTax)
	pending := createClient(account, nil)
	foreign := createClient(other, &legacyTax)
	for _, identity := range []struct {
		account  uuid.UUID
		taxID    string
		disabled bool
	}{
		{account, activeTax, false}, {account, disabledTax, true}, {other, legacyTax, false},
	} {
		if _, err := e.db.CrossAccount().Exec(ctx, `INSERT INTO customer_identity(account_id,tax_id,password_hash,disabled_at) VALUES($1,$2,'fixture',CASE WHEN $3 THEN now() END)`, identity.account, identity.taxID, identity.disabled); err != nil {
			t.Fatal(err)
		}
	}
	phone := "+5491155550148"
	var contact uuid.UUID
	if err := e.db.CrossAccount().QueryRow(ctx, `INSERT INTO client_contact(account_id,client_id,kind,value,source,verified_at) VALUES($1,$2,'WHATSAPP',$3,'CHANNEL',now()) RETURNING id`, account, pending, phone).Scan(&contact); err != nil {
		t.Fatal(err)
	}
	for _, scope := range []struct{ account, branch uuid.UUID }{{account, branch}, {other, otherBranch}} {
		var channel uuid.UUID
		if err := e.db.CrossAccount().QueryRow(ctx, `INSERT INTO channel(account_id,branch_id,type,identifier) VALUES($1,$2,'WHATSAPP',$3) RETURNING id`, scope.account, scope.branch, uuid.NewString()).Scan(&channel); err != nil {
			t.Fatal(err)
		}
		if _, err := e.db.CrossAccount().Exec(ctx, `INSERT INTO client_contact_outbox(account_id,branch_id,channel_id,kind,value,purpose) VALUES($1,$2,$3,'WHATSAPP',$4,'REQUEST_NAME')`, scope.account, scope.branch, channel, phone); err != nil {
			t.Fatal(err)
		}
	}
	read := func(t *testing.T, wantPending bool) {
		t.Helper()
		if err := e.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
			rows, err := repo.ListSummaries(ctx, q, tenant)
			if err != nil {
				return err
			}
			if len(rows) != 4 {
				t.Fatalf("list length = %d, want 4 account profiles", len(rows))
			}
			seen := make(map[uuid.UUID]domain.ClientSummary)
			for _, row := range rows {
				seen[row.ID] = row
			}
			if !seen[active].Registered || seen[disabled].Registered || seen[legacy].Registered || seen[pending].Registered {
				t.Fatalf("registration flags = %#v", seen)
			}
			if seen[pending].NamePending != wantPending {
				t.Fatalf("list name_pending = %v, want %v", seen[pending].NamePending, wantPending)
			}
			detailPending, err := repo.IsNamePending(ctx, q, account, pending)
			if err != nil {
				return err
			}
			if detailPending != wantPending {
				t.Fatalf("detail name_pending = %v, want %v", detailPending, wantPending)
			}
			flags, err := repo.RegisteredIDs(ctx, q, account, []uuid.UUID{active, disabled, legacy, pending, foreign})
			if err != nil {
				return err
			}
			if len(flags) != 4 || !flags[active] || flags[disabled] || flags[legacy] || flags[pending] {
				t.Fatalf("batch registration = %v", flags)
			}
			if _, exposed := flags[foreign]; exposed {
				t.Fatal("batch exposed another account's client")
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	for _, status := range []string{"PENDING", "SENDING", "SENT", "FAILED", "COMPLETED"} {
		t.Run(status, func(t *testing.T) {
			if _, err := e.db.CrossAccount().Exec(ctx, `UPDATE client_contact_outbox SET status=$1 WHERE account_id=$2 AND value=$3`, status, account, phone); err != nil {
				t.Fatal(err)
			}
			read(t, status != "COMPLETED")
		})
	}
	if _, err := e.db.CrossAccount().Exec(ctx, `UPDATE client_contact_outbox SET status='SENT' WHERE account_id=$1 AND value=$2`, account, phone); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.CrossAccount().Exec(ctx, `UPDATE client_contact SET retired_at=now() WHERE account_id=$1 AND id=$2`, account, contact); err != nil {
		t.Fatal(err)
	}
	read(t, false)
	if _, err := e.db.CrossAccount().Exec(ctx, `UPDATE client_contact SET retired_at=NULL WHERE account_id=$1 AND id=$2`, account, contact); err != nil {
		t.Fatal(err)
	}
	admin := e.seedUser(t, account, domain.UserRoleAdmin)
	response := e.do(t, request{method: http.MethodGet, path: "/v1/clients/" + pending.String(), token: e.tokenFor(t, admin), branch: branch.String()})
	var profile struct {
		Registered  bool `json:"registered"`
		NamePending bool `json:"name_pending"`
	}
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &profile) != nil || profile.Registered || !profile.NamePending {
		t.Fatalf("client detail = %d %s", response.Code, response.Body)
	}
}
