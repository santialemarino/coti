//go:build integration

package integration

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/santialemarino/coti/apps/api/internal/domain"
	"github.com/santialemarino/coti/apps/api/internal/repository"
	"github.com/santialemarino/coti/apps/api/internal/services"
	"github.com/santialemarino/coti/apps/api/internal/storage"
)

// A reply in an email thread joins the order the thread is about while nobody has quoted it, adding
// only what it says; an email that is not a reply stays its own order, and a reply to an order that
// moved on opens a new one, read from what it adds.
func TestEmailInbound_ReplyInThreadJoinsTheUnquotedOrder(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	accountID, branchID := e.seedAccount(t, "Email threads")
	channelID, address := uuid.New(), uuid.NewString()+"@example.test"
	if _, err := e.db.CrossAccount().Exec(ctx, `INSERT INTO channel (id, account_id, branch_id, type, identifier)
		VALUES ($1, $2, $3, 'EMAIL', $4)`, channelID, accountID, branchID, address); err != nil {
		t.Fatal(err)
	}
	baseURL, _ := url.Parse("http://localhost:8080")
	objects, err := storage.NewLocalStorage(t.TempDir(), baseURL,
		storage.NewURLSigner([]byte("email-thread-test-secret-at-least-32-bytes"), nil))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := e.db.CrossAccount().Exec(context.Background(),
			`DELETE FROM rfq_intake_window WHERE account_id = $1`, accountID); err != nil {
			t.Errorf("clean windows: %v", err)
		}
	})
	windows := repository.NewRFQIntakeWindowRepository()
	service := services.NewEmailInboundService(e.db, repository.NewInboundChannelMessageRepository(),
		repository.NewRFQRepository(), repository.NewRFQAttachmentRepository(),
		repository.NewChannelRepository(), objects, 1024).
		WithThreads(repository.NewInboundChannelMessageRepository(), windows, repository.NewRFQRepository())
	route := domain.InboundChannelRoute{AccountID: accountID, BranchID: branchID,
		ChannelID: channelID, ChannelType: domain.ChannelTypeEmail}
	email := func(id, body string, referenced ...string) domain.InboundEmailMessage {
		return domain.InboundEmailMessage{ExternalMessageID: id, DestinationIdentifier: address,
			SenderID: "camila@example.com", SenderLabel: "Camila", Subject: "Pedido cotización",
			Body: body, Original: []byte("raw " + id), InternetMessageID: "<" + id + "@mail.example.com>",
			ThreadID: "18c2a0f1d2", ReferencedMessageIDs: referenced}
	}
	rawText := func(rfqID uuid.UUID) string {
		t.Helper()
		var text string
		if err := e.db.CrossAccount().QueryRow(ctx, `SELECT raw_text FROM rfq WHERE id = $1`, rfqID).Scan(&text); err != nil {
			t.Fatal(err)
		}
		return text
	}

	first, err := service.Ingest(ctx, route, email("m1", "3 bolsas de cemento Avellaneda y 2 de hidrófugo"))
	if err != nil {
		t.Fatal(err)
	}
	// Same subject, same Gmail thread, but not a reply: a second order of its own.
	separate, err := service.Ingest(ctx, route, email("m2", "Otro pedido: 10 bolsas de cal"))
	if err != nil || separate == first {
		t.Fatalf("a new email = %s, %v; want an order of its own", separate, err)
	}

	reply := "Me olvidé: 10 placas de yeso 12,5 mm\n\nEl jue, 28 nov 2026 a las 13:42, Camila escribió:\n> 3 bolsas de cemento Avellaneda y 2 de hidrófugo"
	joined, err := service.Ingest(ctx, route, email("m3", reply, "<m1@mail.example.com>"))
	if err != nil || joined != first {
		t.Fatalf("a reply in the thread = %s, %v; want it on the first order %s", joined, err, first)
	}
	if text := rawText(first); !strings.Contains(text, "10 placas de yeso") || strings.Count(text, "Avellaneda") != 1 {
		t.Errorf("first order's text = %q, want the reply's new line once and the quote left out", text)
	}
	var windowed bool
	if err := e.db.CrossAccount().QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM rfq_intake_window
		WHERE account_id = $1 AND rfq_id = $2)`, accountID, first).Scan(&windowed); err != nil || !windowed {
		t.Errorf("the joined order has no window (%v), so the seller could not split the reply out", err)
	}

	if _, err := e.db.CrossAccount().Exec(ctx, `UPDATE rfq SET archived_at = now() WHERE id = $1`, first); err != nil {
		t.Fatal(err)
	}
	late, err := service.Ingest(ctx, route, email("m4", "En vez de Avellaneda quiero Loma Negra\n\n> 3 bolsas", "<m3@mail.example.com>", "<m1@mail.example.com>"))
	if err != nil || late == first || late == separate {
		t.Fatalf("a reply to a closed order = %s, %v; want a new order", late, err)
	}
	if text := rawText(late); text != "En vez de Avellaneda quiero Loma Negra" {
		t.Errorf("the new order's text = %q, want only what the reply adds", text)
	}
}
