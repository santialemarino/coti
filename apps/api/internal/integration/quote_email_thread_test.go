//go:build integration

package integration

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/santialemarino/coti/apps/api/internal/domain"
	"github.com/santialemarino/coti/apps/api/internal/repository"
	"github.com/santialemarino/coti/apps/api/internal/services"
)

type capturedQuoteMail struct {
	mu    sync.Mutex
	mails []services.OutboundMail
}

type legacyQuoteEmailMetadata struct {
	route domain.InboundChannelRoute
	id    string
}

func (m *legacyQuoteEmailMetadata) ReadMessageID(_ context.Context, route domain.InboundChannelRoute, id string) (string, error) {
	m.route, m.id = route, id
	return "<start@mail.example.com>", nil
}

func (c *capturedQuoteMail) Send(_ context.Context, out services.OutboundMail) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.mails = append(c.mails, out)
	return nil
}

// A quote emailed to the address its order came from answers in that customer's thread; to any
// other address it starts its own, with the quote's reference in the subject.
func TestQuoteDelivery_EmailAnswersInTheOrdersThread(t *testing.T) {
	e := newEnv(t)
	seed := e.seedSendableQuote(t, "Quote email thread", false)
	account, branch := seed.tenant.AccountID, seed.tenant.BranchID
	ctx := context.Background()
	var channel uuid.UUID
	if err := e.db.CrossAccount().QueryRow(ctx, `INSERT INTO channel(account_id,branch_id,type,identifier)
		VALUES($1,$2,'EMAIL','ventas@example.test') RETURNING id`, account, branch).Scan(&channel); err != nil {
		t.Fatal(err)
	}
	const customer, other = "camila@example.com", "compras@example.com"
	legacyID := uuid.NewString()
	if _, err := e.db.CrossAccount().Exec(ctx, `INSERT INTO inbound_channel_message
		(account_id, branch_id, channel_id, rfq_id, external_message_id, sender_id, body, payload,
		 provider_received_at)
		VALUES ($1, $2, $3, $4, $5, 'Camila@Example.com', 'pedido',
		        jsonb_build_object('subject', 'Pedido obra Palermo', 'provider', 'gmail'), now() - interval '7 days')`,
		account, branch, channel, seed.draft.RFQ.ID, legacyID); err != nil {
		t.Fatal(err)
	}
	// An older mail from the same address about another order must never be the quote's thread.
	otherOrder := uuid.New()
	if _, err := e.db.CrossAccount().Exec(ctx, `INSERT INTO rfq (id, account_id, branch_id, channel_id, raw_text, status)
		VALUES ($1, $2, $3, $4, 'otro pedido', 'RECEIVED')`, otherOrder, account, branch, channel); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.CrossAccount().Exec(ctx, `INSERT INTO inbound_channel_message
		(account_id, branch_id, channel_id, rfq_id, external_message_id, sender_id, body, payload,
		 provider_received_at, email_message_id)
		VALUES ($1, $2, $3, $4, $5, $6, 'otro', jsonb_build_object('subject', 'Otra obra'),
		        now() - interval '1 day', '<other-order@mail.example.com>')`,
		account, branch, channel, otherOrder, uuid.NewString(), customer); err != nil {
		t.Fatal(err)
	}
	mail := &capturedQuoteMail{}
	metadata := &legacyQuoteEmailMetadata{}
	service := e.quoteDeliveryService(t, &captureWhatsAppSender{}, mail, nil).
		WithEmailThreads(repository.NewInboundChannelMessageRepository()).WithEmailMetadata(metadata)
	if _, err := service.Send(ctx, seed.tenant, seed.draft.Quote.ID, domain.QuoteDeliveryInput{
		IdempotencyKey: uuid.New(), Emails: []string{customer, other}}); err != nil {
		t.Fatal(err)
	}
	var number int64
	if err := e.db.CrossAccount().QueryRow(ctx, `SELECT number FROM quote WHERE id = $1`, seed.draft.Quote.ID).Scan(&number); err != nil {
		t.Fatal(err)
	}
	byAddress := map[string]services.OutboundMail{}
	for _, out := range mail.mails {
		byAddress[out.To] = out
	}
	if got := byAddress[customer]; got.Subject != "Re: Pedido obra Palermo" || got.InReplyTo != "<start@mail.example.com>" {
		t.Errorf("mail to the order's sender = %q in reply to %q, want it in their thread", got.Subject, got.InReplyTo)
	}
	if metadata.id != legacyID || metadata.route != (domain.InboundChannelRoute{AccountID: account,
		BranchID: branch, ChannelID: channel, ChannelType: domain.ChannelTypeEmail}) {
		t.Errorf("metadata request = %+v for %q, want the order's original Gmail mailbox and message", metadata.route, metadata.id)
	}
	if got := byAddress[other]; got.InReplyTo != "" || !strings.Contains(got.Subject, domain.QuoteReference(number)) {
		t.Errorf("mail to another address = %q in reply to %q, want its own thread naming the quote", got.Subject, got.InReplyTo)
	}

	followup := "¿Pudiste revisarla?"
	mail.mails = nil
	if _, err := service.Send(ctx, seed.tenant, seed.draft.Quote.ID, domain.QuoteDeliveryInput{
		IdempotencyKey: uuid.New(), Emails: []string{customer, other}, FollowupMessage: &followup}); err != nil {
		t.Fatal(err)
	}
	for _, out := range mail.mails {
		byAddress[out.To] = out
	}
	if got := byAddress[customer]; got.Subject != "Re: Pedido obra Palermo" || got.InReplyTo != "<start@mail.example.com>" {
		t.Errorf("follow-up to the order's sender = %q in reply to %q, want it in their thread", got.Subject, got.InReplyTo)
	}
	if got := byAddress[other]; got.Subject != "Seguimiento de cotización · "+domain.QuoteReference(number) {
		t.Errorf("follow-up to another address = %q, want the quote named", got.Subject)
	}
}
