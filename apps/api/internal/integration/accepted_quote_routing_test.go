//go:build integration

package integration

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/santialemarino/coti/apps/api/internal/config"
	"github.com/santialemarino/coti/apps/api/internal/domain"
	"github.com/santialemarino/coti/apps/api/internal/repository"
	"github.com/santialemarino/coti/apps/api/internal/services"
	"github.com/santialemarino/coti/apps/api/internal/storage"
)

// choiceRig is the WhatsApp intake with order choices, as the API wires it.
type choiceRig struct {
	inbound   *services.WhatsAppInboundService
	messenger *orderChoiceMessenger
	attach    *repository.RFQAttachmentRepository
}

func (e *env) choiceRig(t *testing.T, reader bool) choiceRig {
	t.Helper()
	base, _ := url.Parse("https://files.test")
	objects, err := storage.NewLocalStorage(t.TempDir(), base,
		storage.NewURLSigner([]byte("accepted-routing-test-secret-at-least-32"), nil))
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	windows, attachments := repository.NewRFQIntakeWindowRepository(), repository.NewRFQAttachmentRepository()
	intake := services.NewWhatsAppIntakeWindow(e.db, windows, repository.NewRFQRepository(), attachments,
		objects, config.RFQConfig{IntakeWindowIdle: time.Minute, IntakeWindowMax: 5 * time.Minute,
			SplitOrderWindow: time.Hour}, nil, log)
	conversations := services.NewConversationService(repository.NewQuoteRepository(),
		repository.NewQuoteSendRepository(), repository.NewQuoteMessageRepository(),
		repository.NewMessageBatchRepository(),
		config.ConversationConfig{WindowReset: 2 * time.Minute, WindowMax: 10 * time.Minute})
	if reader {
		conversations.WithAcceptedReading()
	}
	messenger := &orderChoiceMessenger{}
	choices := services.NewWhatsAppOrderChoices(e.db, repository.NewWhatsAppOrderChoiceRepository(),
		intake, conversations, messenger, 6*time.Hour, 24*time.Hour)
	inbound := services.NewWhatsAppInboundService(e.db,
		services.NewInboundRoutingService(e.db, repository.NewChannelRepository()),
		repository.NewInboundChannelMessageRepository(), nil, &recordingInboundRFQs{}, nil, log).
		WithIntakeWindow(intake).WithConversations(conversations).WithOrderChoices(choices).
		WithMedia(services.NewWhatsAppMediaIntake(e.db, repository.NewRFQRepository(), attachments, objects, nil))
	return choiceRig{inbound: inbound, messenger: messenger, attach: attachments}
}

func (e *env) cleanChoices(t *testing.T, accountID uuid.UUID) {
	t.Cleanup(func() {
		e.mustCleanup(t, `DELETE FROM whatsapp_order_choice WHERE account_id=$1`, accountID)
		e.mustCleanup(t, `DELETE FROM inbound_channel_message WHERE account_id=$1`, accountID)
		e.mustCleanup(t, `DELETE FROM rfq_intake_window WHERE account_id=$1`, accountID)
		e.mustCleanup(t, `DELETE FROM rfq_attachment WHERE account_id=$1`, accountID)
	})
}

// A new order written minutes after an acceptance reaches the handler, which can read it, instead of
// being filed as a note; without a language model the customer is asked instead.
func TestAcceptedQuote_AnOrderAfterAcceptingIsReadOrAsked(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		reader     bool
	}{
		{"reader, wording the detector misses", "Perfecto, ahora quiero hacer otro pedido: 10 bolsas de cal", true},
		{"reader, plain request", "Necesito 30 hierros del 8", true},
		{"no reader asks at once", "Necesito 30 hierros del 8", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			ctx := context.Background()
			account, branch := e.seedAccount(t, "Accepted reading")
			channel := e.seedWhatsAppInbox(t, account, branch)
			accepted := e.seedSentQuote(t, sentQuote{accountID: account, branchID: branch, channel: channel,
				destination: "+" + conversationSender, status: domain.QuoteStatusAccepted,
				sentAgo: 30 * time.Minute, expiresIn: 24 * time.Hour})
			e.cleanChoices(t, account)
			rig := e.choiceRig(t, tc.reader)

			for i, body := range []string{tc.body, "y 5 bolsas de cemento"} {
				id := "after-accept-" + string(rune('a'+i))
				if err := rig.inbound.Ingest(ctx, []domain.InboundTextMessage{
					whatsAppReply(channel, id, conversationSender, body)}); err != nil {
					t.Fatalf("Ingest(%q) = %v", body, err)
				}
			}
			if !tc.reader {
				if len(rig.messenger.messages) != 1 {
					t.Fatalf("prompts = %d, want the question asked once", len(rig.messenger.messages))
				}
				return
			}
			if len(rig.messenger.messages) != 0 {
				t.Fatalf("prompts = %d, want none: the handler reads it", len(rig.messenger.messages))
			}
			if messages, _ := e.conversationOf(t, accepted); messages != 2 {
				t.Fatalf("accepted conversation messages = %d, want 2", messages)
			}
			if windows := e.openWindowsOf(t, accepted); len(windows) != 1 {
				t.Fatalf("open windows = %d, want one batch for the handler", len(windows))
			}
		})
	}
}

func atomicAddReply(domain.ChangeRequestInput) (*domain.ChangeRequestProposal, error) {
	description, quantity, unit := "cal hidratada", decimal.NewFromInt(10), "bolsa"
	return &domain.ChangeRequestProposal{Level: domain.ChangeRequestLevelAtomic,
		Interpretation: "Pide 10 bolsas de cal.", CustomerDecision: domain.CustomerDecisionChange,
		DecisionConfidencePercent: 90, Operations: []domain.ChangeRequestOperation{{
			Type: domain.ChangeRequestOperationAddItem, RequestedDescription: &description,
			Quantity: &quantity, Unit: &unit}}}, nil
}

func questionReply(domain.ChangeRequestInput) (*domain.ChangeRequestProposal, error) {
	return &domain.ChangeRequestProposal{Level: domain.ChangeRequestLevelNoMatch,
		Interpretation: "Pregunta cuándo llega.", CustomerDecision: domain.CustomerDecisionQuestion,
		DecisionConfidencePercent: 95,
		Operations:                []domain.ChangeRequestOperation{{Type: domain.ChangeRequestOperationRequiresSeller}}}, nil
}

// On an accepted quote the handler only reads: materials become a separate order, anything else a
// note, and the quote stays accepted on the same version.
func TestConversationHandler_AnAcceptedQuoteIsOnlyRead(t *testing.T) {
	for _, tc := range []struct {
		name       string
		answer     func(domain.ChangeRequestInput) (*domain.ChangeRequestProposal, error)
		orders     int
		wantReason domain.HandlerNoMatchReason
	}{
		{"materials become a new order", atomicAddReply, 1, domain.HandlerNoMatchNewOrder},
		{"a question stays a note", questionReply, 0, domain.HandlerNoMatchCustomerQuestion},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			ctx := context.Background()
			quote := e.sentHandlerQuote(t, "Accepted read "+tc.name)
			if _, err := e.db.CrossAccount().Exec(ctx,
				`UPDATE quote SET current_status = 'ACCEPTED' WHERE id = $1`, quote.quoteID); err != nil {
				t.Fatalf("accept the quote: %v", err)
			}
			batch := e.claimedBatch(t, quote.seed.tenant.AccountID, quote.quoteID, "ahora necesito 10 bolsas de cal")
			if _, err := e.db.CrossAccount().Exec(ctx,
				`UPDATE quote_message SET channel_id = (SELECT channel_id FROM quote_send WHERE version_id = $2
				                                        ORDER BY sent_at DESC LIMIT 1)
				 WHERE batch_id = $1`, batch.ID, quote.sentID); err != nil {
				t.Fatalf("put the message on the send's channel: %v", err)
			}
			intake := &recordingInboundRFQs{}
			proposer := &scriptedProposer{answer: tc.answer}

			if err := e.batchChangeHandler(proposer, nil).WithNewOrders(intake).Handle(ctx, batch); err != nil {
				t.Fatalf("Handle() = %v", err)
			}
			if len(proposer.inputs) != 1 || !proposer.inputs[0].QuoteAccepted {
				t.Fatalf("proposer inputs = %+v, want one marked accepted", proposer.inputs)
			}
			if intake.count() != tc.orders {
				t.Fatalf("orders taken = %d, want %d", intake.count(), tc.orders)
			}
			state := e.quoteState(t, quote.quoteID)
			if state.status != domain.QuoteStatusAccepted || state.currentID != quote.sentID || state.versions != 1 {
				t.Errorf("quote = %+v, want it ACCEPTED on the sent version", state)
			}
			var reason string
			if err := e.db.CrossAccount().QueryRow(ctx,
				`SELECT ai_proposal::jsonb ->> 'no_match_reason' FROM handler_decision
				 WHERE message_batch_id = $1`, batch.ID).Scan(&reason); err != nil {
				t.Fatalf("read the decision: %v", err)
			}
			if reason != string(tc.wantReason) {
				t.Errorf("decision = %s, want %s", reason, tc.wantReason)
			}
		})
	}
}

// With no quote named, a quote still waiting for an answer takes the message before an accepted one,
// and one message reaches exactly one of the customer's open quotes.
func TestConversationRouting_AnOpenQuoteComesBeforeAnAcceptedOne(t *testing.T) {
	e := newEnv(t)
	account, branch := e.seedAccount(t, "Open before accepted")
	channel := e.seedWhatsAppInbox(t, account, branch)
	seed := func(status domain.QuoteStatus, sentAgo time.Duration) uuid.UUID {
		return e.seedSentQuote(t, sentQuote{accountID: account, branchID: branch, channel: channel,
			destination: "+" + conversationSender, status: status, sentAgo: sentAgo, expiresIn: 24 * time.Hour})
	}
	olderOpen, accepted, open := seed(domain.QuoteStatusSent, 3*time.Hour),
		seed(domain.QuoteStatusAccepted, time.Hour), seed(domain.QuoteStatusSent, 2*time.Hour)
	service := e.inboundService(t, &recordingInboundRFQs{})

	if err := service.Ingest(context.Background(), []domain.InboundTextMessage{whatsAppReply(channel,
		"wamid.change", conversationSender, "cambiame el cemento por Loma Negra")}); err != nil {
		t.Fatalf("Ingest = %v", err)
	}
	for quoteID, want := range map[uuid.UUID]int{open: 1, accepted: 0, olderOpen: 0} {
		if messages, _ := e.conversationOf(t, quoteID); messages != want {
			t.Errorf("quote %s messages = %d, want %d", quoteID, messages, want)
		}
	}
}

// While the customer has not answered, a message naming a quote or holding no material goes on to
// its quote, and an unanswered question ends as a new order.
func TestWhatsAppOrderChoice_PendingPromptIsScopedToItsQuote(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	account, branch := e.seedAccount(t, "Pending prompt")
	channel := e.seedWhatsAppInbox(t, account, branch)
	quoteID := e.seedSentQuote(t, sentQuote{accountID: account, branchID: branch, channel: channel,
		destination: "+" + conversationSender, status: domain.QuoteStatusAccepted,
		sentAgo: 8 * time.Hour, expiresIn: 48 * time.Hour})
	e.cleanChoices(t, account)
	rig := e.choiceRig(t, false)
	if err := rig.inbound.Ingest(ctx, []domain.InboundTextMessage{
		whatsAppReply(channel, "new-material-with-question", conversationSender, "Quiero 10 bolsas de cemento"),
	}); err != nil {
		t.Fatal(err)
	}

	repo := repository.NewWhatsAppOrderChoiceRepository()
	tenant := domain.Tenant{AccountID: account, BranchID: branch}
	now := time.Now()
	choice, err := repo.PendingPromptForQuote(ctx, e.db.CrossAccount(), tenant, quoteID, now)
	if err != nil || choice == nil || choice.PromptSentAt == nil {
		t.Fatalf("pending prompt = %+v, %v", choice, err)
	}
	for _, tc := range []struct {
		name   string
		target domain.Tenant
		id     uuid.UUID
		at     time.Time
	}{
		{"other account", domain.Tenant{AccountID: uuid.New(), BranchID: branch}, quoteID, now},
		{"other branch", domain.Tenant{AccountID: account, BranchID: uuid.New()}, quoteID, now},
		{"other quote", tenant, uuid.New(), now},
		{"expired", tenant, quoteID, choice.ExpiresAt},
	} {
		t.Run(tc.name, func(t *testing.T) {
			found, err := repo.PendingPromptForQuote(ctx, e.db.CrossAccount(), tc.target, tc.id, tc.at)
			if err != nil || found != nil {
				t.Fatalf("pending prompt = %+v, %v, want no prompt", found, err)
			}
		})
	}
}

func TestWhatsAppOrderChoice_AWaitLetsOtherMessagesThroughAndExpires(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	account, branch := e.seedAccount(t, "Choice expiry")
	channel := e.seedWhatsAppInbox(t, account, branch)
	accepted := e.seedSentQuote(t, sentQuote{accountID: account, branchID: branch, channel: channel,
		destination: "+" + conversationSender, status: domain.QuoteStatusAccepted,
		sentAgo: 8 * time.Hour, expiresIn: 48 * time.Hour})
	if _, err := e.db.CrossAccount().Exec(ctx, `UPDATE quote SET number=27 WHERE account_id=$1 AND id=$2`, account, accepted); err != nil {
		t.Fatal(err)
	}
	var number int64
	if err := e.db.CrossAccount().QueryRow(ctx, `SELECT number FROM quote WHERE id=$1`, accepted).
		Scan(&number); err != nil {
		t.Fatal(err)
	}
	e.cleanChoices(t, account)
	rig := e.choiceRig(t, false)
	ingest := func(id, body string) {
		t.Helper()
		if err := rig.inbound.Ingest(ctx, []domain.InboundTextMessage{
			whatsAppReply(channel, id, conversationSender, body)}); err != nil {
			t.Fatalf("Ingest(%q) = %v", body, err)
		}
	}
	heldBy := func(id string) *uuid.UUID {
		t.Helper()
		var rfq *uuid.UUID
		if err := e.db.CrossAccount().QueryRow(ctx, `SELECT rfq_id FROM inbound_channel_message
			WHERE account_id=$1 AND external_message_id=$2`, account, id).Scan(&rfq); err != nil {
			t.Fatal(err)
		}
		return rfq
	}

	ingest("material", "Quiero 2 bolsas de cemento")
	if len(rig.messenger.messages) != 1 {
		t.Fatalf("prompts = %d, want the question", len(rig.messenger.messages))
	}
	held := heldBy("material")
	ingest("question", "¿Cuándo llega lo que compré?")
	ingest("payment", "Hola, ya te transferí 20000 pesos")
	ingest("pickup", "retiro a las 17")
	ingest("reference", fmt.Sprintf("Sobre la COT-%06d, gracias", number))
	file := whatsAppReply(channel, "referenced-file", conversationSender, fmt.Sprintf("Sobre la COT-%06d", number))
	file.Media = &domain.InboundMedia{Kind: domain.InboundMediaImage, ProviderID: "referenced-image", MediaType: "image/jpeg"}
	if err := rig.inbound.Ingest(ctx, []domain.InboundTextMessage{file}); err != nil {
		t.Fatal(err)
	}
	if len(rig.messenger.messages) != 1 {
		t.Fatal("a referenced file must not ask another question")
	}
	var fileStatus string
	if err := e.db.CrossAccount().QueryRow(ctx, `SELECT status FROM whatsapp_order_choice WHERE account_id=$1 AND rfq_id=$2`, account, *heldBy("referenced-file")).Scan(&fileStatus); err != nil {
		t.Fatal(err)
	}
	if fileStatus != "EXISTING" {
		t.Fatalf("referenced file status=%s", fileStatus)
	}
	for _, id := range []string{"question", "reference", "payment", "pickup"} {
		if got := heldBy(id); got != nil && *got == *held {
			t.Errorf("%s was swallowed by the waiting order", id)
		}
	}
	if messages, _ := e.conversationOf(t, accepted); messages != 4 {
		t.Errorf("accepted conversation messages = %d, want the notes and the reference", messages)
	}

	// A day later: the question expired and the order is past the window late messages join.
	if _, err := e.db.CrossAccount().Exec(ctx, `UPDATE whatsapp_order_choice SET expires_at = now() - interval '1 second'
		WHERE rfq_id = $1`, *held); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.CrossAccount().Exec(ctx, `UPDATE rfq_intake_window
		SET opened_at = now() - interval '25 hours', closes_at = now() - interval '25 hours' WHERE rfq_id = $1`,
		*held); err != nil {
		t.Fatal(err)
	}
	claimed, err := rig.attach.ClaimPendingByRFQ(ctx, e.db.CrossAccount(), 10, time.Minute, time.Now())
	if err != nil || len(claimed) == 0 {
		t.Fatalf("expired material claimed = %d, %v; want it read as a new order", len(claimed), err)
	}
	ingest("later", "Necesito 20 bolsas de cal")
	var status string
	if err := e.db.CrossAccount().QueryRow(ctx, `SELECT status FROM whatsapp_order_choice WHERE rfq_id=$1`,
		*held).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != string(domain.WhatsAppOrderChoiceNew) {
		t.Errorf("expired choice = %s, want NEW", status)
	}
	if later := heldBy("later"); later == nil || *later == *held {
		t.Error("a message after the expiry joined the expired order")
	}
}

func TestWhatsAppOrderChoice_ExpiredMaterialBecomesAnOrderWithoutAnotherMessage(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	account, branch := e.seedAccount(t, "Expired choice sweep")
	channel := e.seedWhatsAppInbox(t, account, branch)
	e.seedSentQuote(t, sentQuote{accountID: account, branchID: branch, channel: channel, destination: "+" + conversationSender, status: domain.QuoteStatusAccepted, sentAgo: time.Hour, expiresIn: 48 * time.Hour})
	rig := e.choiceRig(t, false)
	body := "Quiero 2 bolsas de cemento"
	if err := rig.inbound.Ingest(ctx, []domain.InboundTextMessage{whatsAppReply(channel, "held-material", conversationSender, body)}); err != nil {
		t.Fatal(err)
	}
	var held uuid.UUID
	if err := e.db.CrossAccount().QueryRow(ctx, `SELECT rfq_id FROM whatsapp_order_choice WHERE account_id=$1`, account).Scan(&held); err != nil {
		t.Fatal(err)
	}
	e.dropDraft(t, held)
	e.cleanChoices(t, account)
	if _, err := e.db.CrossAccount().Exec(ctx, `UPDATE whatsapp_order_choice SET expires_at=now()-interval '1 second' WHERE account_id=$1 AND rfq_id=$2`, account, held); err != nil {
		t.Fatal(err)
	}
	unit := "bolsa"
	extractor := quantityContentExtractor{stagedExtractor{kind: domain.RFQMessageOrder, lines: []domain.ExtractedRFQLine{{RequestedDescription: body, Quantity: decimal.NewFromInt(2), Unit: &unit, Source: domain.QuantitySourceExplicit, QuantityRationale: "Explicit quantity"}}}}
	choices := services.NewWhatsAppOrderChoices(e.db, repository.NewWhatsAppOrderChoiceRepository(), nil, nil, nil, 6*time.Hour, 24*time.Hour)
	pipeline := e.pipeline(t, extractor, map[string]int{body: 0}).WithOrderChoices(choices)
	for range 2 {
		if _, err := pipeline.FoldAttachmentsIntoQuote(ctx, domain.Tenant{AccountID: account, BranchID: branch}, held, []domain.Content{domain.TextContent(body)}, body, 0); err != nil {
			t.Fatal(err)
		}
	}
	var status string
	var count int
	if err := e.db.CrossAccount().QueryRow(ctx, `SELECT status,(SELECT count(*) FROM quote WHERE account_id=$1 AND rfq_id=$2) FROM whatsapp_order_choice WHERE account_id=$1 AND rfq_id=$2`, account, held).Scan(&status, &count); err != nil {
		t.Fatal(err)
	}
	if status != "NEW" || count != 1 {
		t.Fatalf("status=%s quotes=%d, want NEW with one quote", status, count)
	}
}
