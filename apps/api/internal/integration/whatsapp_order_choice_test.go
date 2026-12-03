//go:build integration

package integration

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/url"
	"strings"
	"sync"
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

type orderChoiceMessenger struct {
	messages []domain.ContactMessage
	fail     bool
}

type orderChoiceMediaReader struct {
	fallback services.StoredAttachmentReader
}

func (r orderChoiceMediaReader) ReadStoredAttachment(ctx context.Context, attachment domain.ClaimedAttachment) (domain.Content, string, error) {
	if strings.HasPrefix(attachment.StorageKey, domain.WhatsAppMediaKeyPrefix) {
		switch attachment.Type {
		case domain.AttachmentTypeAudio:
			text := "Quiero 2 bolsas de cemento"
			return domain.TextContent(text), text, nil
		case domain.AttachmentTypeImage:
			return domain.ImageContent("image/jpeg", []byte("staged image")), "", nil
		case domain.AttachmentTypePDF:
			return domain.DocumentContent("application/pdf", []byte("staged document")), "", nil
		}
	}
	return r.fallback.ReadStoredAttachment(ctx, attachment)
}

func (m *orderChoiceMessenger) SendContact(_ context.Context, message domain.ContactMessage) (string, error) {
	if m.fail {
		m.fail = false
		return "", errors.New("staged transport outage")
	}
	m.messages = append(m.messages, message)
	return "choice-receipt", nil
}

func TestWhatsAppOrderChoice_CustomerSelectionRetainsAndRoutesSources(t *testing.T) {
	for _, tc := range []struct {
		name, reply string
		status      domain.QuoteStatus
		mediaType   string
		recent      bool
	}{
		{"new after accepted", "2", domain.QuoteStatusAccepted, "", false},
		{"previous accepted", "1", domain.QuoteStatusAccepted, "", false},
		{"previous sent", "al anterior", domain.QuoteStatusSent, "", false},
		{"explicit new after prompt", "otro pedido", domain.QuoteStatusAccepted, "", false},
		{"previous audio", "1", domain.QuoteStatusAccepted, "audio/ogg; codecs=opus", false},
		{"previous photo", "1", domain.QuoteStatusSent, "image/jpeg", false},
		{"previous PDF", "1", domain.QuoteStatusSent, "application/pdf", false},
		{"new audio", "2, gracias", domain.QuoteStatusAccepted, "audio/ogg", false},
		{"recent audio", "1", domain.QuoteStatusSent, "audio/ogg", true},
		{"accepted recent file", "1", domain.QuoteStatusAccepted, "audio/ogg", true},
		{"recent photo", "1", domain.QuoteStatusSent, "image/jpeg", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			asks := !tc.recent || tc.status == domain.QuoteStatusAccepted
			e := newEnv(t)
			ctx := context.Background()
			account, branch := e.seedAccount(t, "Order choice")
			channel := e.seedWhatsAppInbox(t, account, branch)
			sentAgo := 7 * time.Hour
			if tc.recent {
				sentAgo = time.Hour
			}
			previous := e.seedSentQuote(t, sentQuote{accountID: account, branchID: branch, channel: channel, destination: "+" + conversationSender, status: tc.status, sentAgo: sentAgo, expiresIn: 24 * time.Hour})
			if tc.recent {
				e.seedSentQuote(t, sentQuote{accountID: account, branchID: branch, channel: channel, destination: "+" + conversationSender, status: tc.status, sentAgo: 2 * time.Hour, expiresIn: 24 * time.Hour})
			}
			base, _ := url.Parse("https://files.test")
			objects, err := storage.NewLocalStorage(t.TempDir(), base, storage.NewURLSigner([]byte("order-choice-test-secret-at-least-32-chars"), nil))
			if err != nil {
				t.Fatal(err)
			}
			windows, attachments, messages := repository.NewRFQIntakeWindowRepository(), repository.NewRFQAttachmentRepository(), repository.NewInboundChannelMessageRepository()
			quoteRepo, rfqRepo := repository.NewQuoteRepository(), repository.NewRFQRepository()
			log := slog.New(slog.NewTextHandler(io.Discard, nil))
			cfg := config.RFQConfig{IntakeWindowIdle: 90 * time.Second, IntakeWindowMax: 5 * time.Minute, SplitOrderWindow: time.Hour}
			intake := services.NewWhatsAppIntakeWindow(e.db, windows, rfqRepo, attachments, objects, cfg, nil, log)
			conversations := services.NewConversationService(quoteRepo, repository.NewQuoteSendRepository(), repository.NewQuoteMessageRepository(), repository.NewMessageBatchRepository(), config.ConversationConfig{WindowReset: time.Minute, WindowMax: 5 * time.Minute})
			messenger := &orderChoiceMessenger{fail: asks}
			choices := services.NewWhatsAppOrderChoices(e.db, repository.NewWhatsAppOrderChoiceRepository(), intake, conversations, messenger, 6*time.Hour, 24*time.Hour)
			body := "Quiero 2 bolsas de cemento"
			unit := "bolsa"
			extractor := quantityContentExtractor{stagedExtractor{kind: domain.RFQMessageOrder, lines: []domain.ExtractedRFQLine{{RequestedDescription: body, Quantity: decimal.NewFromInt(2), Unit: &unit, Source: domain.QuantitySourceExplicit, QuantityRationale: "Explicit quantity"}}}}
			pipeline := e.pipeline(t, extractor, map[string]int{body: 0}).WithIntakeWindows(windows, attachments, messages, nil).WithOrderChoices(choices)
			inbound := services.NewWhatsAppInboundService(e.db, services.NewInboundRoutingService(e.db, repository.NewChannelRepository()), messages, nil, pipeline, nil, log).WithIntakeWindow(intake).WithConversations(conversations).WithOrderChoices(choices)
			inbound.WithMedia(services.NewWhatsAppMediaIntake(e.db, rfqRepo, attachments, objects, nil))
			message := whatsAppReply(channel, "choice-original", conversationSender, body)
			if tc.mediaType != "" {
				kind := domain.InboundMediaDocument
				if strings.HasPrefix(tc.mediaType, "audio/") {
					kind = domain.InboundMediaAudio
				}
				if strings.HasPrefix(tc.mediaType, "image/") {
					kind = domain.InboundMediaImage
				}
				message.Body = ""
				message.Media = &domain.InboundMedia{ProviderID: "original-media", MediaType: tc.mediaType, Kind: kind}
			}
			err = inbound.Ingest(ctx, []domain.InboundTextMessage{message})
			if !asks && err != nil {
				t.Fatal(err)
			}
			if asks && err == nil {
				t.Fatal("want failed prompt retained for retry")
			}
			var retry sync.WaitGroup
			for range 2 {
				retry.Add(1)
				go func() {
					defer retry.Done()
					if err := inbound.Ingest(ctx, []domain.InboundTextMessage{message}); err != nil {
						t.Error(err)
					}
				}()
			}
			retry.Wait()
			wantPrompts := 1
			if !asks {
				wantPrompts = 0
			}
			if len(messenger.messages) != wantPrompts || (wantPrompts == 1 && !strings.Contains(messenger.messages[0].Body, "Respondé 1")) {
				t.Fatalf("prompts = %#v", messenger.messages)
			}
			var held uuid.UUID
			if err := e.db.CrossAccount().QueryRow(ctx, `SELECT rfq_id FROM whatsapp_order_choice WHERE account_id=$1`, account).Scan(&held); err != nil {
				t.Fatal(err)
			}
			e.dropDraft(t, held)
			// Release inbound references before dropDraft's cleanup removes the source RFQ.
			t.Cleanup(func() {
				e.mustCleanup(t, `DELETE FROM whatsapp_order_choice WHERE account_id=$1`, account)
				e.mustCleanup(t, `DELETE FROM inbound_channel_message WHERE account_id=$1`, account)
				e.mustCleanup(t, `DELETE FROM rfq_intake_window WHERE account_id=$1`, account)
				e.mustCleanup(t, `DELETE FROM rfq_attachment WHERE account_id=$1`, account)
			})
			claimed, err := attachments.ClaimPendingByRFQ(ctx, e.db.CrossAccount(), 10, time.Minute, time.Now())
			if err != nil || (asks && len(claimed) != 0) {
				t.Fatalf("waiting material claimed = %d, %v", len(claimed), err)
			}
			if !asks && len(claimed) > 0 {
				if _, err := e.db.CrossAccount().Exec(ctx, `UPDATE rfq_attachment SET processing_status='PENDING',processing_started_at=NULL WHERE account_id=$1 AND rfq_id=$2`, account, held); err != nil {
					t.Fatal(err)
				}
			}
			var status string
			var flagged bool
			if err := e.db.CrossAccount().QueryRow(ctx, `SELECT current_status,needs_followup FROM quote WHERE id=$1`, previous).Scan(&status, &flagged); err != nil {
				t.Fatal(err)
			}
			if status != string(tc.status) || flagged == asks {
				t.Fatalf("previous = %s, followup=%v", status, flagged)
			}
			tenant := domain.Tenant{AccountID: account, BranchID: branch}
			if err := e.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
				choice, err := repository.NewWhatsAppOrderChoiceRepository().Get(ctx, q, domain.Tenant{AccountID: uuid.New(), BranchID: branch}, held)
				if err == nil && choice != nil {
					t.Error("choice crossed accounts")
				}
				return err
			}); err != nil {
				t.Fatal(err)
			}
			if asks && tc.status == domain.QuoteStatusSent {
				var previousRFQ uuid.UUID
				if err := e.db.CrossAccount().QueryRow(ctx, "SELECT rfq_id FROM quote WHERE id=$1", previous).Scan(&previousRFQ); err != nil {
					t.Fatal(err)
				}
				admin := domain.Tenant{AccountID: account, BranchID: branch, Role: domain.UserRoleAdmin}
				orderChoiceRepo := repository.NewWhatsAppOrderChoiceRepository()
				var lastActivity time.Time
				unread := func() *time.Time {
					t.Helper()
					var at *time.Time
					if err := e.db.InTenantTx(ctx, admin, func(q repository.Querier) error {
						record, err := rfqRepo.GetByRFQID(ctx, q, admin, previousRFQ, domain.ARCAEnvironmentHomologation, 7*24*time.Hour)
						if err == nil {
							at = record.UnreadHeldMaterialAt
							lastActivity = record.LastActivityAt
						}
						return err
					}); err != nil {
						t.Fatal(err)
					}
					return at
				}
				mark := func(scope domain.Tenant, at time.Time) {
					t.Helper()
					if err := e.db.InTenantTx(ctx, scope, func(q repository.Querier) error {
						return orderChoiceRepo.MarkHeldMaterialSeen(ctx, q, scope, previousRFQ, at)
					}); err != nil {
						t.Fatal(err)
					}
				}
				first := unread()
				if first == nil {
					t.Fatal("held material was absent from the previous order")
				}
				if err := inbound.Ingest(ctx, []domain.InboundTextMessage{whatsAppReply(channel, "choice-more", conversationSender, "3 bolsas de cal")}); err != nil {
					t.Fatal(err)
				}
				mark(admin, *first)
				second := unread()
				if second == nil || !second.After(*first) {
					t.Fatal("marking the old notice cleared the new material")
				}
				other := admin
				other.BranchID = uuid.New()
				mark(other, *second)
				if unread() == nil {
					t.Fatal("another branch cleared the notice")
				}
				mark(admin, *second)
				if unread() != nil {
					t.Fatal("opening the order left the notice unread")
				}
				if lastActivity.Before(*second) {
					t.Fatal("reading the notice removed the arrival from order activity")
				}
			}
			reply := whatsAppReply(channel, "choice-answer", conversationSender, tc.reply)
			if asks {
				for range 2 {
					if err := inbound.Ingest(ctx, []domain.InboundTextMessage{reply}); err != nil {
						t.Fatal(err)
					}
				}
			}
			if strings.HasPrefix(tc.reply, "2") || tc.reply == "otro pedido" {
				extra := whatsAppReply(channel, "more-new-material", conversationSender, "Para entregar el lunes")
				if err := inbound.Ingest(ctx, []domain.InboundTextMessage{extra}); err != nil {
					t.Fatal(err)
				}
				var target uuid.UUID
				if err := e.db.CrossAccount().QueryRow(ctx, `SELECT rfq_id FROM inbound_channel_message WHERE account_id=$1 AND external_message_id=$2`, account, extra.ExternalMessageID).Scan(&target); err != nil {
					t.Fatal(err)
				}
				if target != held {
					t.Fatal("new order's follow-up returned to the previous quote")
				}
			}
			at := time.Now().Add(-time.Second)
			if err := windows.Reopen(ctx, e.db.CrossAccount(), account, held, at, at); err != nil {
				t.Fatal(err)
			}
			reader := services.NewRFQAttachmentService(e.db, attachments, objects, config.StorageConfig{}, nil).WithStoredReading(nil, 10000, 100)
			job := services.NewAttachmentExtractionJob(attachments, orderChoiceMediaReader{reader}, pipeline, config.AttachmentConfig{ExtractionRFQBatchSize: 10, ExtractionReclaimAfter: time.Minute}, log)
			if _, err := job.Run(ctx, e.db.CrossAccount()); err != nil {
				t.Fatal(err)
			}
			if tc.reply == "1" || tc.reply == "al anterior" {
				count, _ := e.conversationOf(t, previous)
				if count != 1 {
					t.Fatalf("previous conversation messages = %d", count)
				}
				var keptBody string
				if err := e.db.CrossAccount().QueryRow(ctx, `SELECT body FROM quote_message WHERE quote_id=$1 AND author_type='CLIENT'`, previous).Scan(&keptBody); err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(keptBody, "cemento") {
					t.Fatalf("material lost: %s", keptBody)
				}
				var others int
				if err := e.db.CrossAccount().QueryRow(ctx, `SELECT other_live_quotes FROM quote_message WHERE quote_id=$1 AND author_type='CLIENT'`, previous).Scan(&others); err != nil {
					t.Fatal(err)
				}
				wantOthers := 0
				if !asks {
					wantOthers = 1
				}
				if others != wantOthers {
					t.Fatalf("ambiguity guard lost: other_live_quotes=%d, want %d", others, wantOthers)
				}
				if got := len(e.openWindowsOf(t, previous)); (tc.status == domain.QuoteStatusSent) != (got == 1) {
					t.Fatalf("open processing windows = %d", got)
				}
				var leftovers int
				if err := e.db.CrossAccount().QueryRow(ctx, `SELECT count(*) FROM rfq WHERE id=$1`, held).Scan(&leftovers); err != nil {
					t.Fatal(err)
				}
				if leftovers != 0 {
					t.Fatal("temporary request survived source transfer")
				}
			} else {
				var quoted int
				if err := e.db.CrossAccount().QueryRow(ctx, `SELECT count(*) FROM quote WHERE account_id=$1 AND rfq_id=$2`, account, held).Scan(&quoted); err != nil {
					t.Fatal(err)
				}
				if quoted != 1 {
					t.Fatalf("new quotes = %d", quoted)
				}
				if count, _ := e.conversationOf(t, previous); count != 0 {
					t.Fatal("new request went back to old conversation")
				}
			}
			if len(messenger.messages) != wantPrompts {
				t.Fatal("answer repeated the prompt")
			}
			for _, retry := range []domain.InboundTextMessage{message, reply} {
				if !asks && retry.ExternalMessageID == reply.ExternalMessageID {
					continue
				}
				if err := inbound.Ingest(ctx, []domain.InboundTextMessage{retry}); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestWhatsAppOrderChoice_UsesLastInboundAndHonorsExplicitIntent(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		silence    time.Duration
		ask        bool
		status     domain.QuoteStatus
		reader     bool
	}{
		{"accepted free wording without reader", "Perfecto, ahora necesito 30 hierros del 8", time.Minute, true, domain.QuoteStatusAccepted, false},
		{"accepted recent without reader", "Quiero 2 bolsas de cemento", 5*time.Hour + 59*time.Minute, true, domain.QuoteStatusAccepted, false},
		{"accepted recent with reader", "Quiero 2 bolsas de cemento", 5*time.Hour + 59*time.Minute, false, domain.QuoteStatusAccepted, true},
		{"accepted old with reader", "Quiero 2 bolsas de cemento", 7 * time.Hour, false, domain.QuoteStatusAccepted, true},
		{"sent recent customer activity", "Quiero 2 bolsas de cemento", 5*time.Hour + 59*time.Minute, false, domain.QuoteStatusSent, false},
		{"six hour boundary", "Quiero 2 bolsas de cemento", 6 * time.Hour, true, domain.QuoteStatusSent, false},
		{"explicit new", "Quiero hacer un pedido nuevo: 2 bolsas de cemento", 7 * time.Hour, false, domain.QuoteStatusAccepted, false},
		{"delivery question", "¿Cuándo llega el pedido?", 7 * time.Hour, false, domain.QuoteStatusAccepted, false},
		{"gratitude", "Gracias", 7 * time.Hour, false, domain.QuoteStatusAccepted, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			ctx := context.Background()
			account, branch := e.seedAccount(t, "Choice clock")
			channel := e.seedWhatsAppInbox(t, account, branch)
			previous := e.seedSentQuote(t, sentQuote{accountID: account, branchID: branch, channel: channel, destination: "+" + conversationSender, status: tc.status, sentAgo: 8 * time.Hour, expiresIn: 24 * time.Hour})
			var previousRFQ uuid.UUID
			if err := e.db.CrossAccount().QueryRow(ctx, `SELECT rfq_id FROM quote WHERE id=$1`, previous).Scan(&previousRFQ); err != nil {
				t.Fatal(err)
			}
			messages, attachments, windows := repository.NewInboundChannelMessageRepository(), repository.NewRFQAttachmentRepository(), repository.NewRFQIntakeWindowRepository()
			if _, err := messages.Reserve(ctx, e.db.CrossAccount(), account, branch, channel.id, domain.NewInboundChannelMessage{ID: uuid.New(), RFQID: &previousRFQ, ExternalMessageID: "baseline", SenderID: conversationSender, Body: "previous request", Payload: []byte(`{}`), ProviderReceivedAt: time.Now().Add(-tc.silence)}); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				e.mustCleanup(t, `DELETE FROM whatsapp_order_choice WHERE account_id=$1`, account)
				e.mustCleanup(t, `DELETE FROM inbound_channel_message WHERE account_id=$1`, account)
				e.mustCleanup(t, `DELETE FROM rfq_intake_window WHERE account_id=$1`, account)
				e.mustCleanup(t, `DELETE FROM rfq_attachment WHERE account_id=$1`, account)
			})
			base, _ := url.Parse("https://files.test")
			objects, err := storage.NewLocalStorage(t.TempDir(), base, storage.NewURLSigner([]byte("choice-clock-test-secret-at-least-32-chars"), nil))
			if err != nil {
				t.Fatal(err)
			}
			log := slog.New(slog.NewTextHandler(io.Discard, nil))
			intake := services.NewWhatsAppIntakeWindow(e.db, windows, repository.NewRFQRepository(), attachments, objects, config.RFQConfig{IntakeWindowIdle: time.Minute, IntakeWindowMax: 5 * time.Minute, SplitOrderWindow: time.Hour}, nil, log)
			conversations := services.NewConversationService(repository.NewQuoteRepository(), repository.NewQuoteSendRepository(), repository.NewQuoteMessageRepository(), repository.NewMessageBatchRepository(), config.ConversationConfig{})
			if tc.reader {
				conversations.WithAcceptedReading()
			}
			messenger := &orderChoiceMessenger{}
			choices := services.NewWhatsAppOrderChoices(e.db, repository.NewWhatsAppOrderChoiceRepository(), intake, conversations, messenger, 6*time.Hour, 24*time.Hour)
			inbound := services.NewWhatsAppInboundService(e.db, services.NewInboundRoutingService(e.db, repository.NewChannelRepository()), messages, nil, &recordingInboundRFQs{}, nil, log).WithIntakeWindow(intake).WithConversations(conversations).WithOrderChoices(choices)
			if err := inbound.Ingest(ctx, []domain.InboundTextMessage{whatsAppReply(channel, "new-material", conversationSender, tc.body)}); err != nil {
				t.Fatal(err)
			}
			if (len(messenger.messages) == 1) != tc.ask {
				t.Fatalf("prompts=%d, want prompt=%v", len(messenger.messages), tc.ask)
			}
			if strings.Contains(tc.body, "pedido nuevo") {
				var received int
				if err := e.db.CrossAccount().QueryRow(ctx, `SELECT count(*) FROM rfq WHERE account_id=$1 AND id<>$2`, account, previousRFQ).Scan(&received); err != nil {
					t.Fatal(err)
				}
				if received != 1 {
					t.Fatal("explicit new order did not create a separate intake")
				}
			}
		})
	}
}
