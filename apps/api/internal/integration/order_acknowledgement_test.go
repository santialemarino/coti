//go:build integration

package integration

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/santialemarino/coti/apps/api/internal/domain"
)

const (
	acknowledgement         = "Recibimos tu mensaje, un vendedor te responde a la brevedad."
	acknowledgementWithName = acknowledgement + " Para registrar tus pedidos a tu nombre, respondé con «Nombre y apellido:» seguido de tu nombre completo."
)

func (b *nameReplyInbox) deliver(t *testing.T, externalID, sender, body string) {
	t.Helper()
	message := whatsAppReply(b.channel, externalID, sender, body)
	if err := b.service.Ingest(context.Background(), []domain.InboundTextMessage{message}); err != nil {
		t.Fatal(err)
	}
}

func TestOrderAcknowledgement_EachWhatsAppOrderIsAcknowledgedOnce(t *testing.T) {
	e := newEnv(t)
	box := e.nameReplyInbox(t, "Acknowledgement WhatsApp", true)
	sender := "+5491155550301"

	// A new sender's first order gets one message: the acknowledgement and the name question.
	first := uuid.NewString()
	box.deliver(t, first, sender, "20 bolsas de cemento")
	if len(box.messenger.messages) != 1 || box.messenger.messages[0].Body != acknowledgementWithName ||
		box.messenger.messages[0].Purpose != domain.ContactPurposeNameRequest {
		t.Fatalf("first order sent %+v, want the acknowledgement merged with the name question", box.messenger.messages)
	}
	// Meta delivers the same message again: nothing more goes out.
	box.deliver(t, first, sender, "20 bolsas de cemento")
	if len(box.messenger.messages) != 1 {
		t.Fatalf("a retried delivery sent %d messages, want the first one alone", len(box.messenger.messages))
	}
	// The next order of a known sender is acknowledged alone.
	box.deliver(t, uuid.NewString(), sender, "10 ladrillos")
	if len(box.messenger.messages) != 2 || box.messenger.messages[1].Body != acknowledgement ||
		box.messenger.messages[1].Purpose != domain.ContactPurposeAcknowledgement {
		t.Fatalf("second order sent %+v, want the acknowledgement alone", box.messenger.messages[1:])
	}
	var acknowledged int
	if err := e.db.CrossAccount().QueryRow(context.Background(),
		`SELECT count(*) FROM rfq WHERE account_id=$1 AND acknowledged_at IS NOT NULL`, box.account).Scan(&acknowledged); err != nil {
		t.Fatal(err)
	}
	if acknowledged != 2 || box.rfqs.created() != 2 {
		t.Fatalf("acknowledged %d of %d orders, want both", acknowledged, box.rfqs.created())
	}
}

// A sender with an accepted sale writes again: the message joins that sale's conversation, the
// handler reads it as a separate order, and the order it opens is acknowledged once.
func TestOrderAcknowledgement_AnOrderOpenedFromAConversationIsAcknowledgedOnce(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	box := e.nameReplyInbox(t, "Acknowledgement conversation order", true)
	sender := "+5491155550303"
	box.deliver(t, uuid.NewString(), sender, "20 bolsas de cemento")
	e.seedSentQuote(t, sentQuote{accountID: box.account, branchID: box.branch, channel: box.channel,
		destination: sender, status: domain.QuoteStatusAccepted, sentAgo: 20 * time.Hour, expiresIn: 6 * 24 * time.Hour})
	sent := len(box.messenger.messages)

	external := uuid.NewString()
	box.deliver(t, external, sender, "Ahora necesito 10 bolsas de cal")
	if len(box.messenger.messages) != sent {
		t.Fatalf("a message on the accepted sale sent %+v before any order exists, want nothing", box.messenger.messages[sent:])
	}
	var quoteMessageID uuid.UUID
	if err := e.db.CrossAccount().QueryRow(ctx, `SELECT quote_message_id FROM inbound_channel_message WHERE account_id=$1 AND external_message_id=$2`,
		box.account, external).Scan(&quoteMessageID); err != nil {
		t.Fatalf("the message did not join the accepted sale's conversation: %v", err)
	}
	orderID := uuid.New()
	if _, err := e.db.CrossAccount().Exec(ctx, `INSERT INTO rfq(id,account_id,branch_id,channel_id,raw_text,status) VALUES($1,$2,$3,$4,'10 bolsas de cal','GENERATED')`,
		orderID, box.account, box.branch, box.channel.id); err != nil {
		t.Fatal(err)
	}

	tenant := domain.Tenant{AccountID: box.account, BranchID: box.branch}
	intruder, intruderBranch := e.seedAccount(t, "Acknowledgement intruder")
	if err := box.contacts.AcknowledgeConversationOrder(ctx, domain.Tenant{AccountID: intruder, BranchID: intruderBranch},
		[]uuid.UUID{quoteMessageID}, orderID); err != nil || len(box.messenger.messages) != sent {
		t.Fatalf("another account's call = %v and sent %d messages, want nothing: the sender is out of its reach", err, len(box.messenger.messages)-sent)
	}
	for range 2 {
		if err := box.contacts.AcknowledgeConversationOrder(ctx, tenant, []uuid.UUID{quoteMessageID}, orderID); err != nil {
			t.Fatal(err)
		}
	}
	got := box.messenger.messages[sent:]
	if len(got) != 1 || got[0].Body != acknowledgement || got[0].Purpose != domain.ContactPurposeAcknowledgement || got[0].To != sender {
		t.Fatalf("the new order sent %+v, want one acknowledgement to %s", got, sender)
	}
}

func TestOrderAcknowledgement_AQuoteReplyIsNotANewOrder(t *testing.T) {
	e := newEnv(t)
	box := e.nameReplyInbox(t, "Acknowledgement conversation", true)
	sender := "+5491155550302"
	box.deliver(t, uuid.NewString(), sender, "10 ladrillos")
	e.seedSentQuote(t, sentQuote{accountID: box.account, branchID: box.branch, channel: box.channel,
		destination: sender, status: domain.QuoteStatusSent, sentAgo: time.Hour, expiresIn: 24 * time.Hour})
	sent := len(box.messenger.messages)

	box.deliver(t, uuid.NewString(), sender, "Confirmo")
	if len(box.messenger.messages) != sent {
		t.Fatalf("a reply to a quote sent %+v, want nothing", box.messenger.messages[sent:])
	}
}

func TestOrderAcknowledgement_EmailOrdersAreAcknowledgedInTheThread(t *testing.T) {
	e := newEnv(t)
	account, branch := e.seedAccount(t, "Acknowledgement email")
	messenger := &captureContactMessenger{}
	service, route, address := e.emailIntake(t, account, branch, messenger)
	ctx := context.Background()

	order := domain.InboundEmailMessage{ExternalMessageID: uuid.NewString(), DestinationIdentifier: address,
		SenderID: "compras@obra.test", Subject: "Pedido", Body: "20 bolsas de cemento",
		Original: []byte("Order"), InternetMessageID: "<order-ack@mail.example.test>"}
	if _, err := service.Ingest(ctx, route, order); err != nil {
		t.Fatal(err)
	}
	if len(messenger.messages) != 1 || messenger.messages[0].Body != acknowledgementWithName ||
		messenger.messages[0].InReplyTo != order.InternetMessageID {
		t.Fatalf("email order sent %+v, want the merged acknowledgement in the thread", messenger.messages)
	}
	next := order
	next.ExternalMessageID, next.InternetMessageID = uuid.NewString(), "<order-ack-2@mail.example.test>"
	next.Body = "10 ladrillos"
	if _, err := service.Ingest(ctx, route, next); err != nil {
		t.Fatal(err)
	}
	bounce := domain.InboundEmailMessage{ExternalMessageID: uuid.NewString(), DestinationIdentifier: address,
		SenderID: "no-reply@proveedor.test", Body: "Su factura está disponible", Original: []byte("Automated")}
	if _, err := service.Ingest(ctx, route, bounce); err != nil {
		t.Fatal(err)
	}
	if len(messenger.messages) != 2 || messenger.messages[1].Body != acknowledgement ||
		messenger.messages[1].Purpose != domain.ContactPurposeAcknowledgement {
		t.Fatalf("messages %+v, want one acknowledgement per order and none for automated mail", messenger.messages)
	}
}
