//go:build integration

package integration

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/santialemarino/coti/apps/api/internal/domain"
	"github.com/santialemarino/coti/apps/api/internal/repository"
)

func TestQuoteItemDeletion_RemovesInvalidLinesAndTheirCandidates(t *testing.T) {
	for _, resolved := range []bool{false, true} {
		name := "unmatched"
		if resolved {
			name = "manually-resolved"
		}
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			account, branch := e.seedAccount(t, "Delete invalid item")
			seller := e.seedUser(t, account, domain.UserRoleAdmin)
			staged := e.ambiguousDraft(t, account, branch, seller)
			token := e.tokenFor(t, seller)
			ctx := context.Background()
			path := "/v1/quotes/" + staged.draft.Quote.ID.String() + "/items/" + staged.strayItem.String()
			if resolved {
				response := e.do(t, request{method: http.MethodPatch, path: path, token: token, branch: branch.String(), body: map[string]any{"product_id": staged.nearMiss}})
				if response.Code != http.StatusOK {
					t.Fatalf("resolve: %d %s", response.Code, response.Body)
				}
			}
			if _, err := e.db.CrossAccount().Exec(ctx, `UPDATE quote_item SET unit_price_snapshot=12.50, subtotal=quantity*12.50 WHERE account_id=$1 AND version_id=$2`, account, staged.draft.Version.ID); err != nil {
				t.Fatal(err)
			}
			if _, err := e.db.CrossAccount().Exec(ctx, `UPDATE quote_version SET total=150 WHERE account_id=$1 AND id=$2`, account, staged.draft.Version.ID); err != nil {
				t.Fatal(err)
			}
			response := e.do(t, request{method: http.MethodDelete, path: path, token: token, branch: branch.String()})
			if response.Code != http.StatusOK {
				t.Fatalf("delete: %d %s", response.Code, response.Body)
			}
			var items, candidates int
			var total, quantity string
			if err := e.db.CrossAccount().QueryRow(ctx, `SELECT count(*) FROM quote_item WHERE account_id=$1 AND version_id=$2`, account, staged.draft.Version.ID).Scan(&items); err != nil {
				t.Fatal(err)
			}
			if err := e.db.CrossAccount().QueryRow(ctx, `SELECT count(*) FROM quote_item_alternative WHERE account_id=$1 AND quote_item_id=$2`, account, staged.strayItem).Scan(&candidates); err != nil {
				t.Fatal(err)
			}
			if err := e.db.CrossAccount().QueryRow(ctx, `SELECT total FROM quote_version WHERE account_id=$1 AND id=$2`, account, staged.draft.Version.ID).Scan(&total); err != nil {
				t.Fatal(err)
			}
			if err := e.db.CrossAccount().QueryRow(ctx, `SELECT quantity FROM quote_item WHERE account_id=$1 AND id=$2`, account, staged.cementItem).Scan(&quantity); err != nil {
				t.Fatal(err)
			}
			if items != 1 || candidates != 0 || total != "125.00" || quantity != "10.00" {
				t.Fatalf("items=%d candidates=%d total=%s remaining quantity=%s", items, candidates, total, quantity)
			}
			var snapshots int
			if err := e.db.CrossAccount().QueryRow(ctx, `SELECT count(*) FROM quote_ai_generation_item WHERE account_id=$1 AND source_quote_item_id=$2`, account, staged.strayItem).Scan(&snapshots); err != nil {
				t.Fatal(err)
			}
			if snapshots != 1 {
				t.Fatal("deletion lost the original extraction evidence")
			}
		})
	}
}

func TestQuoteItemDeletion_BatchRemovalPreservesFrozenAlternatives(t *testing.T) {
	for _, frozen := range []bool{false, true} {
		name := "editable"
		if frozen {
			name = "frozen"
		}
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			account, branch := e.seedAccount(t, "Batch item deletion")
			seller := e.seedUser(t, account, domain.UserRoleAdmin)
			staged := e.ambiguousDraft(t, account, branch, seller)
			if frozen {
				e.freezeVersion(t, staged.draft.Version.ID)
			}
			ctx := context.Background()
			tenant := domain.Tenant{AccountID: account, BranchID: branch, UserID: seller.ID, Role: domain.UserRoleAdmin}
			err := e.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
				return repository.NewQuoteRepository().DeleteItems(ctx, q, account, staged.draft.Version.ID, []uuid.UUID{staged.strayItem, staged.cementItem})
			})
			if (!frozen && err != nil) || (frozen && !errors.Is(err, domain.ErrNotFound)) {
				t.Fatalf("delete=%v frozen=%t", err, frozen)
			}
			var items, alternatives int
			if err := e.db.CrossAccount().QueryRow(ctx, `SELECT count(*) FROM quote_item WHERE account_id=$1 AND version_id=$2`, account, staged.draft.Version.ID).Scan(&items); err != nil {
				t.Fatal(err)
			}
			if err := e.db.CrossAccount().QueryRow(ctx, `SELECT count(*) FROM quote_item_alternative WHERE account_id=$1`, account).Scan(&alternatives); err != nil {
				t.Fatal(err)
			}
			want := 0
			if frozen {
				want = 2
			}
			if items != want || alternatives != want {
				t.Fatalf("items=%d alternatives=%d want=%d", items, alternatives, want)
			}
		})
	}
}
