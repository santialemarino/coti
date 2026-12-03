//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/santialemarino/coti/apps/api/internal/domain"
)

func TestRFQRevisionReflectsEditsAndDeletes(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	account, branch := e.seedAccount(t, "Revision")
	admin := e.seedUser(t, account, domain.UserRoleAdmin)
	token := e.tokenFor(t, admin)
	seedManualEntryChannel(t, e, account, branch)
	rec := e.do(t, request{method: http.MethodPost, path: "/v1/rfqs", token: token, branch: branch.String(),
		body: map[string]any{"items": []map[string]string{{"requested_description": "Cement", "quantity": "2"}}}})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}

	var created struct {
		RFQ struct {
			ID uuid.UUID `json:"id"`
		} `json:"rfq"`
		Quote struct {
			VersionID uuid.UUID `json:"current_version_id"`
		} `json:"quote"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	e.dropDraft(t, created.RFQ.ID)
	id := created.RFQ.ID
	read := func() int64 {
		t.Helper()
		rec := e.do(t, request{method: http.MethodGet, path: "/v1/rfqs/" + id.String(), token: token, branch: branch.String()})
		var detail struct {
			Revision int64 `json:"revision"`
			RFQ      struct {
				Revision int64 `json:"revision"`
			} `json:"rfq"`
		}
		if rec.Code != http.StatusOK {
			t.Fatalf("detail: %d %s", rec.Code, rec.Body)
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
			t.Fatal(err)
		}
		if detail.Revision != detail.RFQ.Revision {
			t.Fatalf("detail revision=%d row revision=%d", detail.Revision, detail.RFQ.Revision)
		}
		return detail.Revision
	}
	first := read()
	if first < 1 {
		t.Fatalf("new order revision=%d", first)
	}

	ops := []string{
		"UPDATE quote_item SET quantity = 3 WHERE account_id = $1 AND version_id = $2",
		`INSERT INTO quote_discount (account_id, quote_version_id, condition_type, scope, origin, amount, action_type, action_value)
		 VALUES ($1, $2, 'PER_ITEM', 'ITEM', 'MANUAL_SELLER', 5, 'PERCENTAGE', 5)`,
		`INSERT INTO quote_discount_item (account_id, quote_discount_id, quote_item_id)
		 SELECT discount.account_id, discount.id, item.id FROM quote_discount discount
		 JOIN quote_item item ON item.account_id = discount.account_id AND item.version_id = discount.quote_version_id
		 WHERE discount.account_id = $1 AND discount.quote_version_id = $2`,
		`DELETE FROM quote_discount_item link USING quote_discount discount
		 WHERE link.account_id = $1 AND discount.account_id = $1 AND discount.quote_version_id = $2
		 AND link.quote_discount_id = discount.id`,
		"DELETE FROM quote_item WHERE account_id = $1 AND version_id = $2",
	}
	for _, query := range ops {
		if _, err := e.db.CrossAccount().Exec(ctx, query, account, created.Quote.VersionID); err != nil {
			t.Fatal(err)
		}
		next := read()
		if next <= first {
			t.Fatalf("%s: revision=%d, want >%d", query, next, first)
		}
		first = next
	}
}

func TestRFQRevisionHasAllProjectionTriggers(t *testing.T) {
	e := newEnv(t)
	rows, err := e.db.CrossAccount().Query(context.Background(), `SELECT c.relname
    FROM pg_trigger t JOIN pg_class c ON c.oid = t.tgrelid
    WHERE t.tgfoid = 'bump_rfq_revision()'::regprocedure AND NOT t.tgisinternal`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	tracked := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		tracked[name] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	required := []string{
		"rfq", "quote", "quote_version", "quote_item", "quote_item_alternative", "quote_discount",
		"quote_discount_item", "quote_send", "client_action", "quote_message", "handler_decision",
		"quote_status_change", "rfq_status_change", "rfq_attachment", "inbound_channel_message", "invoice",
		"whatsapp_order_choice", "rfq_intake_window", "message_batch",
	}
	for _, name := range required {
		if !tracked[name] {
			t.Errorf("missing revision trigger for %s", name)
		}
	}
}
