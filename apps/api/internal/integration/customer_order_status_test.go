//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/santialemarino/coti/apps/api/internal/domain"
)

// The customer's last status follows the backoffice's sale-complete rule: an accepted sale reads
// COMPLETED once paid and invoiced, waived, or on an account that does not invoice.
func TestCustomerOrders_AcceptedSaleReadsCompletedOnceClosed(t *testing.T) {
	e := newEnv(t)
	seed := e.seedSendableQuote(t, "Order status", false)
	account, quoteID := seed.tenant.AccountID, seed.draft.Quote.ID
	ctx := context.Background()
	if _, err := e.db.CrossAccount().Exec(ctx, `INSERT INTO channel(account_id,branch_id,type,identifier) VALUES($1,$2,'EMAIL','branch@example.test')`, account, seed.tenant.BranchID); err != nil {
		t.Fatal(err)
	}
	host, session := e.registerCustomer(t, account, "20123456786")
	value := "customer20123456786@example.test"
	e.verifyCustomerContact(t, account, "20123456786", domain.ChannelTypeEmail, value)
	service := e.quoteDeliveryService(t, &captureWhatsAppSender{}, &stagedQuoteEmailSender{}, nil)
	if _, err := service.Send(ctx, seed.tenant, quoteID, domain.QuoteDeliveryInput{IdempotencyKey: uuid.New(), Email: &value}); err != nil {
		t.Fatal(err)
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := e.db.CrossAccount().Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	status := func() string {
		t.Helper()
		rec := e.do(t, request{method: http.MethodGet, path: "/v1/customer/sites/" + host + "/orders/" + seed.draft.RFQ.ID.String(), token: session})
		var order struct {
			Status string `json:"status"`
		}
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &order) != nil {
			t.Fatalf("order detail: %d %s", rec.Code, rec.Body)
		}
		list := e.do(t, request{method: http.MethodGet, path: "/v1/customer/sites/" + host + "/orders", token: session})
		var page []struct {
			ID     uuid.UUID `json:"id"`
			Status string    `json:"status"`
		}
		if list.Code != http.StatusOK || json.Unmarshal(list.Body.Bytes(), &page) != nil {
			t.Fatalf("order list: %d %s", list.Code, list.Body)
		}
		for _, item := range page {
			if item.ID == seed.draft.RFQ.ID && item.Status != order.Status {
				t.Fatalf("list says %q, detail says %q", item.Status, order.Status)
			}
		}
		return order.Status
	}

	exec(`UPDATE account SET invoicing_enabled = TRUE WHERE id = $1`, account)
	exec(`UPDATE quote SET current_status = 'ACCEPTED' WHERE account_id = $1 AND id = $2`, account, quoteID)
	if got := status(); got != "ACCEPTED" {
		t.Fatalf("accepted and unpaid = %q, want ACCEPTED", got)
	}
	exec(`UPDATE quote SET paid_at = now(), paid_by_user_id = $3 WHERE account_id = $1 AND id = $2`, account, quoteID, seed.tenant.UserID)
	if got := status(); got != "ACCEPTED" {
		t.Fatalf("paid but not invoiced on an invoicing account = %q, want ACCEPTED", got)
	}
	exec(`UPDATE account SET invoicing_enabled = FALSE WHERE id = $1`, account)
	if got := status(); got != "COMPLETED" {
		t.Fatalf("paid on an account that does not invoice = %q, want COMPLETED", got)
	}
	exec(`UPDATE account SET invoicing_enabled = TRUE WHERE id = $1`, account)
	exec(`UPDATE quote SET invoice_waived_at = now(), invoice_waived_by_user_id = $3 WHERE account_id = $1 AND id = $2`, account, quoteID, seed.tenant.UserID)
	if got := status(); got != "COMPLETED" {
		t.Fatalf("paid with the invoice waived = %q, want COMPLETED", got)
	}
}

// An order carries the reference, total and expiry of the quote the customer was sent, and where to
// write to the branch.
func TestCustomerOrders_CarryTheSentQuoteAndTheBranchContacts(t *testing.T) {
	e := newEnv(t)
	seed := e.seedSendableQuote(t, "Order facts", false)
	account, quoteID := seed.tenant.AccountID, seed.draft.Quote.ID
	ctx := context.Background()
	for kind, identifier := range map[string]string{"EMAIL": "ventas@example.test", "WHATSAPP": "+5491155550199"} {
		if _, err := e.db.CrossAccount().Exec(ctx, `INSERT INTO channel(account_id,branch_id,type,identifier) VALUES($1,$2,$3,$4)`, account, seed.tenant.BranchID, kind, identifier); err != nil {
			t.Fatal(err)
		}
	}
	host, session := e.registerCustomer(t, account, "20123456786")
	// The customer wrote the order in the portal, so it is theirs before any quote reaches them.
	var customer uuid.UUID
	if err := e.db.CrossAccount().QueryRow(ctx, `SELECT id FROM customer_identity WHERE account_id=$1 AND tax_id='20123456786'`, account).Scan(&customer); err != nil {
		t.Fatal(err)
	}
	var portal uuid.UUID
	if err := e.db.CrossAccount().QueryRow(ctx, `SELECT id FROM channel WHERE account_id=$1 AND branch_id=$2 AND type='WEBAPP'`, account, seed.tenant.BranchID).Scan(&portal); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.CrossAccount().Exec(ctx, `INSERT INTO inbound_channel_message
		(account_id, branch_id, channel_id, rfq_id, external_message_id, sender_id, body, payload, provider_received_at)
		VALUES ($1, $2, $3, $4, $5, 'portal', 'pedido', jsonb_build_object('customer_id', $6::text), now())`,
		account, seed.tenant.BranchID, portal, seed.draft.RFQ.ID, uuid.NewString(), customer.String()); err != nil {
		t.Fatal(err)
	}
	value := "customer20123456786@example.test"
	e.verifyCustomerContact(t, account, "20123456786", domain.ChannelTypeEmail, value)
	type orderFacts struct {
		ID          uuid.UUID `json:"id"`
		Reference   *string   `json:"reference"`
		Total       *string   `json:"total"`
		Currency    *string   `json:"currency"`
		ExpiresAt   *string   `json:"expires_at"`
		BranchEmail *string   `json:"branch_email"`
		BranchChat  *string   `json:"branch_whatsapp"`
	}
	order := func() orderFacts {
		t.Helper()
		rec := e.do(t, request{method: http.MethodGet, path: "/v1/customer/sites/" + host + "/orders/" + seed.draft.RFQ.ID.String(), token: session})
		var facts orderFacts
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &facts) != nil {
			t.Fatalf("order detail: %d %s", rec.Code, rec.Body)
		}
		return facts
	}
	if before := order(); before.Reference != nil || before.Total != nil || before.Currency != nil || before.ExpiresAt != nil {
		t.Errorf("before a send = %+v, want none of the draft's facts", before)
	}

	service := e.quoteDeliveryService(t, &captureWhatsAppSender{}, &stagedQuoteEmailSender{}, nil)
	if _, err := service.Send(ctx, seed.tenant, quoteID, domain.QuoteDeliveryInput{IdempotencyKey: uuid.New(), Email: &value}); err != nil {
		t.Fatal(err)
	}
	var number int64
	var total, currency string
	if err := e.db.CrossAccount().QueryRow(ctx, `SELECT q.number, v.total::text, v.currency FROM quote q
		JOIN quote_version v ON v.account_id = q.account_id AND v.quote_id = q.id AND v.is_immutable
		WHERE q.account_id = $1 AND q.id = $2 ORDER BY v.version_number DESC LIMIT 1`, account, quoteID).
		Scan(&number, &total, &currency); err != nil {
		t.Fatal(err)
	}
	after := order()
	if after.Reference == nil || *after.Reference != domain.QuoteReference(number) || after.Total == nil || *after.Total != total ||
		after.Currency == nil || *after.Currency != currency || after.ExpiresAt == nil {
		t.Errorf("after a send = %+v, want quote %d for %s %s with an expiry", after, number, total, currency)
	}
	oldest := func(kind string) string {
		t.Helper()
		var identifier string
		if err := e.db.CrossAccount().QueryRow(ctx, `SELECT identifier FROM channel WHERE account_id=$1 AND branch_id=$2
			AND type=$3 AND is_active AND identifier IS NOT NULL ORDER BY created_at, id LIMIT 1`,
			account, seed.tenant.BranchID, kind).Scan(&identifier); err != nil {
			t.Fatal(err)
		}
		return identifier
	}
	if after.BranchEmail == nil || *after.BranchEmail != oldest("EMAIL") ||
		after.BranchChat == nil || *after.BranchChat != oldest("WHATSAPP") {
		t.Errorf("branch contacts = %v, %v; want the branch's own first mailbox and WhatsApp",
			deref(after.BranchEmail), deref(after.BranchChat))
	}
}

func deref(value *string) string {
	if value == nil {
		return "<nil>"
	}
	return *value
}

// A quote the customer can still answer leads the list even when newer orders arrived after it, so
// it never sits on a later page.
func TestCustomerOrders_ListPutsAnswerableQuotesFirst(t *testing.T) {
	e := newEnv(t)
	seed := e.seedSendableQuote(t, "Order list order", false)
	account, quoteID := seed.tenant.AccountID, seed.draft.Quote.ID
	ctx := context.Background()
	if _, err := e.db.CrossAccount().Exec(ctx, `INSERT INTO channel(account_id,branch_id,type,identifier) VALUES($1,$2,'EMAIL','branch@example.test')`, account, seed.tenant.BranchID); err != nil {
		t.Fatal(err)
	}
	host, session := e.registerCustomer(t, account, "20123456786")
	value := "customer20123456786@example.test"
	e.verifyCustomerContact(t, account, "20123456786", domain.ChannelTypeEmail, value)
	service := e.quoteDeliveryService(t, &captureWhatsAppSender{}, &stagedQuoteEmailSender{}, nil)
	if _, err := service.Send(ctx, seed.tenant, quoteID, domain.QuoteDeliveryInput{IdempotencyKey: uuid.New(), Email: &value}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.CrossAccount().Exec(ctx, `UPDATE rfq SET received_at = now() - interval '3 days' WHERE account_id = $1 AND id = $2`, account, seed.draft.RFQ.ID); err != nil {
		t.Fatal(err)
	}
	var customer, portal uuid.UUID
	if err := e.db.CrossAccount().QueryRow(ctx, `SELECT id FROM customer_identity WHERE account_id=$1 AND tax_id='20123456786'`, account).Scan(&customer); err != nil {
		t.Fatal(err)
	}
	if err := e.db.CrossAccount().QueryRow(ctx, `SELECT id FROM channel WHERE account_id=$1 AND branch_id=$2 AND type='WEBAPP'`, account, seed.tenant.BranchID).Scan(&portal); err != nil {
		t.Fatal(err)
	}
	newer := e.observedOrder(t, account, seed.tenant.BranchID, portal, "", time.Now(), map[string]any{"customer_id": customer.String()})

	list := e.do(t, request{method: http.MethodGet, path: "/v1/customer/sites/" + host + "/orders", token: session})
	var page []struct {
		ID uuid.UUID `json:"id"`
	}
	if list.Code != http.StatusOK || json.Unmarshal(list.Body.Bytes(), &page) != nil {
		t.Fatalf("order list: %d %s", list.Code, list.Body)
	}
	if len(page) != 2 || page[0].ID != seed.draft.RFQ.ID || page[1].ID != newer {
		t.Errorf("order list = %+v, want the answerable quote before the newer order", page)
	}
}
