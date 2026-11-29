//go:build integration

package integration

import (
	"context"
	"fmt"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/santialemarino/coti/apps/api/internal/config"
	"github.com/santialemarino/coti/apps/api/internal/domain"
	"github.com/santialemarino/coti/apps/api/internal/repository"
	"github.com/santialemarino/coti/apps/api/internal/services"
	"github.com/santialemarino/coti/apps/api/internal/storage"
)

// An email from the address a live quote was sent to continues that quote's conversation: a reply
// goes to its own thread's quote, anything else to the sender's newest one. A reply to a closed
// thread, a mail with files, a forward and a stranger's mail stay orders.
func TestEmailInbound_MailFromAQuotedSenderJoinsTheConversation(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	accountID, branchID := e.seedAccount(t, "Email conversations")
	channel, address := inboundChannel{id: uuid.New()}, uuid.NewString()+"@example.test"
	if _, err := e.db.CrossAccount().Exec(ctx, `INSERT INTO channel (id, account_id, branch_id, type, identifier)
		VALUES ($1, $2, $3, 'EMAIL', $4)`, channel.id, accountID, branchID, address); err != nil {
		t.Fatal(err)
	}
	baseURL, _ := url.Parse("http://localhost:8080")
	objects, err := storage.NewLocalStorage(t.TempDir(), baseURL,
		storage.NewURLSigner([]byte("email-conversation-test-secret-32-bytes!"), nil))
	if err != nil {
		t.Fatal(err)
	}
	conversations := services.NewConversationService(repository.NewQuoteRepository(),
		repository.NewQuoteSendRepository(), repository.NewQuoteMessageRepository(),
		repository.NewMessageBatchRepository(), config.ConversationConfig{
			WindowReset: 2 * time.Minute, WindowMax: 10 * time.Minute, ContextMessages: 10})
	service := services.NewEmailInboundService(e.db, repository.NewInboundChannelMessageRepository(),
		repository.NewRFQRepository(), repository.NewRFQAttachmentRepository(),
		repository.NewChannelRepository(), objects, 1024).
		WithThreads(repository.NewInboundChannelMessageRepository(), repository.NewRFQIntakeWindowRepository(),
			repository.NewRFQRepository()).
		WithConversations(conversations, 64*1024)
	route := domain.InboundChannelRoute{AccountID: accountID, BranchID: branchID,
		ChannelID: channel.id, ChannelType: domain.ChannelTypeEmail}
	const customer = "camila@example.com"
	quote := func(sentAgo time.Duration, archived bool) (uuid.UUID, uuid.UUID) {
		t.Helper()
		quoteID := e.seedSentQuote(t, sentQuote{accountID: accountID, branchID: branchID, channel: channel,
			destination: customer, status: domain.QuoteStatusSent, sentAgo: sentAgo,
			expiresIn: 48 * time.Hour, archived: archived})
		var rfqID uuid.UUID
		if err := e.db.CrossAccount().QueryRow(ctx, `SELECT rfq_id FROM quote WHERE id = $1`, quoteID).Scan(&rfqID); err != nil {
			t.Fatal(err)
		}
		return quoteID, rfqID
	}
	// The customer's first mail of a thread, as the order it opened would have recorded it.
	threadStart := func(rfqID uuid.UUID, messageID string) {
		t.Helper()
		if _, err := e.db.CrossAccount().Exec(ctx, `INSERT INTO inbound_channel_message
			(account_id, branch_id, channel_id, rfq_id, external_message_id, sender_id, body, payload,
			 provider_received_at, email_message_id)
			VALUES ($1, $2, $3, $4, $5, $6, 'pedido', '{}', now() - interval '3 days', $7)`,
			accountID, branchID, channel.id, rfqID, uuid.NewString(), customer, messageID); err != nil {
			t.Fatal(err)
		}
	}
	email := func(id, body string, referenced ...string) domain.InboundEmailMessage {
		return domain.InboundEmailMessage{ExternalMessageID: id, DestinationIdentifier: address,
			SenderID: customer, SenderLabel: "Camila", Subject: "Re: Pedido", Body: body,
			Original: []byte("raw " + id), InternetMessageID: "<" + id + "@mail.example.com>",
			ReferencedMessageIDs: referenced}
	}
	conversation := func(quoteID uuid.UUID) int {
		t.Helper()
		messages, reserved := e.conversationOf(t, quoteID)
		if messages != reserved {
			t.Fatalf("quote %s has %d messages but %d inbound records", quoteID, messages, reserved)
		}
		return messages
	}

	threaded, threadedOrder := quote(3*time.Hour, false)
	closed, closedOrder := quote(2*time.Hour, true)
	newest, _ := quote(time.Hour, false)
	threadStart(threadedOrder, "<start-a@mail.example.com>")
	threadStart(closedOrder, "<start-c@mail.example.com>")

	if order, err := service.Ingest(ctx, route, email("c1", "Confirmo, mandalo el lunes")); err != nil || order != uuid.Nil {
		t.Fatalf("a mail from the quoted address = %s, %v; want it in a conversation", order, err)
	}
	if got := conversation(newest); got != 1 {
		t.Errorf("newest quote's conversation = %d, want the mail on the newest live quote", got)
	}

	reply := "Cambiá el cemento por Loma Negra\n\nEl lun, 25 nov 2026, Coti escribió:\n> pedido"
	if order, err := service.Ingest(ctx, route, email("c2", reply, "<start-a@mail.example.com>")); err != nil || order != uuid.Nil {
		t.Fatalf("a reply in an older quote's thread = %s, %v; want it in a conversation", order, err)
	}
	if got := conversation(threaded); got != 1 {
		t.Errorf("thread's quote conversation = %d, want the reply on its own thread's quote", got)
	}
	var body string
	var others int
	if err := e.db.CrossAccount().QueryRow(ctx, `SELECT body, other_live_quotes FROM quote_message
		WHERE quote_id = $1 AND author_type = 'CLIENT'`, threaded).Scan(&body, &others); err != nil {
		t.Fatal(err)
	}
	if body != "Cambiá el cemento por Loma Negra" || others != 0 {
		t.Errorf("thread message = %q with %d others, want only what it adds and no doubt about the quote", body, others)
	}

	if order, err := service.Ingest(ctx, route, email("c3", "Sigue en pie?", "<start-c@mail.example.com>")); err != nil || order == uuid.Nil {
		t.Fatalf("a reply in a closed quote's thread = %s, %v; want an order, not another quote's conversation", order, err)
	}
	withFile := email("c4", "Te paso la lista")
	withFile.Attachments = []domain.InboundEmailAttachment{{Filename: "lista.pdf", ContentType: "application/pdf", Content: []byte("%PDF")}}
	if order, err := service.Ingest(ctx, route, withFile); err != nil || order == uuid.Nil {
		t.Fatalf("a mail with a file = %s, %v; want an order", order, err)
	}
	forward := email("c5", "Mirá esto\n\n---------- Forwarded message ---------\nDe: Juan\n40 bolsas de arena")
	forward.Subject = "Fwd: Pedido"
	if order, err := service.Ingest(ctx, route, forward); err != nil || order == uuid.Nil {
		t.Fatalf("a forward = %s, %v; want an order", order, err)
	}
	stranger := email("c6", "Confirmo")
	stranger.SenderID = "otro@example.com"
	if order, err := service.Ingest(ctx, route, stranger); err != nil || order == uuid.Nil {
		t.Fatalf("a stranger's mail = %s, %v; want an order", order, err)
	}
	if conversation(newest) != 1 || conversation(threaded) != 1 || conversation(closed) != 0 {
		t.Error("an order-bound mail reached a conversation")
	}

	logo := email("c7", "Dale, gracias")
	logo.Attachments = []domain.InboundEmailAttachment{{Filename: "image001.png", ContentType: "image/png",
		Inline: true, Content: make([]byte, 2048)}}
	if order, err := service.Ingest(ctx, route, logo); err != nil || order != uuid.Nil || conversation(newest) != 2 {
		t.Fatalf("a mail with a signature logo = %s, %v; want it in the conversation", order, err)
	}
	photo := email("c8", "Te paso la lista en la foto")
	photo.Attachments = []domain.InboundEmailAttachment{{Filename: "IMG_0412.jpg", ContentType: "image/jpeg",
		Inline: true, Content: make([]byte, 200*1024)}}
	if order, err := service.Ingest(ctx, route, photo); err != nil || order == uuid.Nil {
		t.Fatalf("a mail with an inline photo = %s, %v; want an order that keeps the photo", order, err)
	}
	photos := email("c8b", "Van las fotos")
	for i := range 3 {
		photos.Attachments = append(photos.Attachments, domain.InboundEmailAttachment{
			Filename: fmt.Sprintf("IMG_%d.jpg", i), ContentType: "image/jpeg", Inline: true, Content: make([]byte, 40*1024)})
	}
	if order, err := service.Ingest(ctx, route, photos); err != nil || order == uuid.Nil {
		t.Fatalf("a mail with several small inline photos = %s, %v; want an order", order, err)
	}
	// A reply to the mail that continued a conversation stays on that conversation's quote.
	if order, err := service.Ingest(ctx, route, email("c9", "Y sumale 2 de arena", "<c2@mail.example.com>")); err != nil || order != uuid.Nil {
		t.Fatalf("a reply to a conversation mail = %s, %v; want it in a conversation", order, err)
	}
	if got := conversation(threaded); got != 2 {
		t.Errorf("thread's quote conversation = %d, want the follow-up reply on it too", got)
	}
	newRequest := email("explicit-new", "Es un pedido nuevo: 3 bolsas de cemento", "<start-a@mail.example.com>")
	newOrder, err := service.Ingest(ctx, route, newRequest)
	if err != nil || newOrder == uuid.Nil || newOrder == threadedOrder {
		t.Fatalf("explicit new order=%s, %v; want a separate RFQ", newOrder, err)
	}
	if conversation(threaded) != 2 || conversation(newest) != 2 {
		t.Fatal("an explicit new order changed an existing quote's conversation")
	}
	if retry, err := service.Ingest(ctx, route, newRequest); err != nil || retry != newOrder {
		t.Fatalf("new-order retry=%s, %v; want %s", retry, err, newOrder)
	}

	again, err := service.Ingest(ctx, route, email("c1", "Confirmo, mandalo el lunes"))
	if err != nil || again != uuid.Nil || conversation(newest) != 2 {
		t.Errorf("a redelivered mail = %s, %v; want it recorded once", again, err)
	}
}
