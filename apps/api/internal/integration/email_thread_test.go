//go:build integration

package integration

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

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
		message := domain.InboundEmailMessage{ExternalMessageID: id, DestinationIdentifier: address,
			SenderID: "camila@example.com", SenderLabel: "Camila", Subject: "Pedido cotización",
			Body: body, Original: []byte("raw " + id), InternetMessageID: "<" + id + "@mail.example.com>",
			ThreadID: "18c2a0f1d2", ReferencedMessageIDs: referenced}
		if id == "m1" {
			message.ProviderReceivedAt = time.Now().Add(-7 * 24 * time.Hour)
		}
		return message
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
	if _, err := e.db.CrossAccount().Exec(ctx, `UPDATE rfq SET created_at=$3 WHERE account_id=$1 AND id=$2`, accountID, first, time.Now().Add(-7*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.CrossAccount().Exec(ctx, `UPDATE inbound_channel_message
		SET email_message_id = NULL, email_thread_id = NULL WHERE account_id = $1 AND rfq_id = $2`,
		accountID, first); err != nil {
		t.Fatal(err)
	}
	// Same subject, same Gmail thread, but not a reply: a second order of its own.
	separate, err := service.Ingest(ctx, route, email("m2", "Otro pedido: 10 bolsas de cal"))
	if err != nil || separate == first {
		t.Fatalf("a new email = %s, %v; want an order of its own", separate, err)
	}
	if _, err := e.db.CrossAccount().Exec(ctx, `UPDATE inbound_channel_message
		SET email_message_id = NULL WHERE account_id = $1 AND rfq_id = $2`, accountID, separate); err != nil {
		t.Fatal(err)
	}

	reply := "Me olvidé: 10 placas de yeso 12,5 mm\n\nEl jue, 28 nov 2026 a las 13:42, Camila escribió:\n> 3 bolsas de cemento Avellaneda y 2 de hidrófugo"
	mailbox := &legacyThreadMailbox{reply: email("m3", reply, "<m1@mail.example.com>")}
	mailbox.reply.ProviderReceivedAt = time.Now()
	connection := domain.EmailMailboxConnection{Route: route, Address: address, HistoryID: "100", ConnectedAt: time.Now().Add(-24 * time.Hour)}
	sync := services.NewEmailSyncService(service)
	mailbox.threadErr = errors.New("gmail metadata unavailable")
	if cursor, err := sync.Synchronize(ctx, mailbox, connection); !errors.Is(err, mailbox.threadErr) || cursor != "" {
		t.Fatalf("unavailable metadata returned cursor %q and err %v, want retry", cursor, err)
	}
	mailbox.threadErr = nil
	cursor, err := sync.Synchronize(ctx, mailbox, connection)
	if err != nil || cursor != "101" || mailbox.threadReads != 2 {
		t.Fatalf("legacy reply sync returned cursor %q, %d thread reads, err %v", cursor, mailbox.threadReads, err)
	}
	messages := repository.NewInboundChannelMessageRepository()
	if err := e.db.InTenantTx(ctx, route.Tenant(), func(q repository.Querier) error {
		joined, err := messages.FindByExternalID(ctx, q, accountID, branchID, channelID, "m3")
		if err != nil {
			return err
		}
		if joined.RFQID == nil || *joined.RFQID != first {
			t.Fatalf("reply was put on %v, want the first order %s", joined.RFQID, first)
		}
		thread, err := messages.EmailThreadStart(ctx, q, accountID, branchID, first, "CAMila@example.com")
		if err == nil && (thread == nil || thread.MessageID != "<m1@mail.example.com>" || thread.Subject != "Pedido cotización") {
			t.Errorf("outgoing mail's thread anchor = %+v, want the original request", thread)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if text := rawText(first); !strings.Contains(text, "10 placas de yeso") || strings.Count(text, "Avellaneda") != 1 {
		t.Errorf("first order's text = %q, want the reply's new line once and the quote left out", text)
	}
	newRequest := email("explicit-new", "Hola, necesito cotizar un pedido nuevo: 5 bolsas de cal\n\n> 3 bolsas de cemento Avellaneda", "<m1@mail.example.com>")
	newOrder, err := service.Ingest(ctx, route, newRequest)
	if err != nil || newOrder == first || newOrder == separate {
		t.Fatalf("explicit new order=%s, %v; want a separate RFQ", newOrder, err)
	}
	if text := rawText(first); strings.Contains(text, "pedido nuevo") {
		t.Fatalf("the old order changed: %q", text)
	}
	if text := rawText(newOrder); strings.Contains(text, "Avellaneda") || !strings.Contains(text, "5 bolsas de cal") {
		t.Fatalf("new order text=%q", text)
	}
	if retry, err := service.Ingest(ctx, route, newRequest); err != nil || retry != newOrder {
		t.Fatalf("retry=%s, %v; want %s", retry, err, newOrder)
	}
	continuation := email("explicit-continuation", "No es un pedido nuevo, agregá 20 ladrillos", "<m1@mail.example.com>")
	if joined, err := service.Ingest(ctx, route, continuation); err != nil || joined != first {
		t.Fatalf("continuation=%s, %v; want the original order", joined, err)
	}
	stranger := email("m3b", "Sumale 50 ladrillos", "<m1@mail.example.com>")
	stranger.SenderID = "otro@example.com"
	if other, err := service.Ingest(ctx, route, stranger); err != nil || other == first {
		t.Fatalf("another sender's reply = %s, %v; want an order of its own", other, err)
	}

	forward := email("m3c", "Te reenvío lo de Juan\n\n---------- Forwarded message ---------\nDe: Juan <juan@example.com>\n40 bolsas de arena", "<juan-1@mail.example.com>")
	forward.Subject = "Fwd: Pedido obra"
	forwarded, err := service.Ingest(ctx, route, forward)
	if err != nil || forwarded == first {
		t.Fatalf("a forward = %s, %v; want an order of its own", forwarded, err)
	}
	if text := rawText(forwarded); !strings.Contains(text, "40 bolsas de arena") {
		t.Errorf("the forward's text = %q, want the forwarded order in it", text)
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

	// The order is put away after the reply was found to fit it but before it is stored.
	racing := services.NewEmailInboundService(e.db, repository.NewInboundChannelMessageRepository(),
		repository.NewRFQRepository(), repository.NewRFQAttachmentRepository(),
		repository.NewChannelRepository(), objects, 1024).
		WithThreads(repository.NewInboundChannelMessageRepository(), &closingWindows{
			RFQIntakeWindowRepository: windows,
			close: func(rfqID uuid.UUID) {
				if _, err := e.db.CrossAccount().Exec(ctx, `UPDATE rfq SET archived_at = now() WHERE id = $1`, rfqID); err != nil {
					t.Error(err)
				}
			},
		}, repository.NewRFQRepository())
	open, err := service.Ingest(ctx, route, email("m5", "5 bolsas de cal"))
	if err != nil {
		t.Fatal(err)
	}
	moved, err := racing.Ingest(ctx, route, email("m6", "Y 2 de arena", "<m5@mail.example.com>"))
	if err != nil || moved == open {
		t.Fatalf("a reply to an order closed meanwhile = %s, %v; want a new order", moved, err)
	}
	if text := rawText(open); strings.Contains(text, "arena") {
		t.Errorf("the closed order's text = %q, want the reply kept off it", text)
	}
	if text := rawText(moved); text != "Y 2 de arena" {
		t.Errorf("the new order's text = %q, want the reply's own text", text)
	}
}

type legacyThreadMailbox struct {
	domain.EmailMailboxReader
	reply       domain.InboundEmailMessage
	threadReads int
	threadErr   error
}

func (m *legacyThreadMailbox) History(context.Context, string, string) (domain.EmailSyncPage, error) {
	return domain.EmailSyncPage{HistoryID: "101", MessageIDs: []string{m.reply.ExternalMessageID}}, nil
}

func (m *legacyThreadMailbox) ReadMessage(context.Context, string) (domain.InboundEmailMessage, error) {
	return m.reply, nil
}

func (m *legacyThreadMailbox) ReadThread(context.Context, string) ([]domain.EmailThreadMessage, error) {
	m.threadReads++
	return []domain.EmailThreadMessage{{ExternalID: "m1", MessageID: "<m1@mail.example.com>"}}, m.threadErr
}

// closingWindows archives the order on the second check, the one taken while the reply is stored.
type closingWindows struct {
	*repository.RFQIntakeWindowRepository
	close func(uuid.UUID)
	calls int
}

func (w *closingWindows) Appendable(ctx context.Context, q repository.Querier, accountID,
	rfqID uuid.UUID,
) (bool, error) {
	if w.calls++; w.calls == 2 {
		w.close(rfqID)
	}
	return w.RFQIntakeWindowRepository.Appendable(ctx, q, accountID, rfqID)
}
