package services

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/santialemarino/coti/apps/api/internal/domain"
	"github.com/santialemarino/coti/apps/api/internal/repository"
)

type orderChoiceStore interface {
	Get(context.Context, repository.Querier, domain.Tenant, uuid.UUID) (*domain.WhatsAppOrderChoice, error)
	PendingPromptForQuote(context.Context, repository.Querier, domain.Tenant, uuid.UUID, time.Time) (*domain.WhatsAppOrderChoice, error)
	Pending(context.Context, repository.Querier, domain.InboundChannelRoute, string, time.Time) (*domain.WhatsAppOrderChoice, error)
	LastInbound(context.Context, repository.Querier, domain.InboundChannelRoute, string, string) (*time.Time, error)
	Create(context.Context, repository.Querier, domain.InboundChannelRoute, domain.WhatsAppOrderChoice) error
	Resolve(context.Context, repository.Querier, domain.Tenant, uuid.UUID, string) error
	MarkPromptSent(context.Context, repository.Querier, domain.Tenant, uuid.UUID) error
	AttachToPrevious(context.Context, repository.Querier, domain.Tenant, uuid.UUID, uuid.UUID) error
	RecordHeldMaterial(context.Context, repository.Querier, domain.Tenant, uuid.UUID) error
	MarkHeldMaterialSeen(context.Context, repository.Querier, domain.Tenant, uuid.UUID, time.Time) error
	FlagIncoming(context.Context, repository.Querier, domain.Tenant, uuid.UUID) error
}

var orderRequestStart = regexp.MustCompile(`^(?:(?:hola[,.! ]+)?(?:quiero|queremos|necesito|necesitamos|preciso|mandame|enviame|cotizame|cotizar|presupuestame)\b|[0-9]+(?:[.,][0-9]+)?\s+\p{L})`)
var orderNonMaterialStart = regexp.MustCompile(`^(?:(?:ya\s+)?(?:te\s+)?(?:transferi|pague|hice la transferencia)|retiro|paso|gracias|confirmo|no me (?:llegaron|llego|entregaron)|cuando|a que hora)\b`)
var orderQuantityMaterial = regexp.MustCompile(`\b[0-9]+(?:[.,][0-9]+)?\s+\p{L}`)
var orderChoiceMaterial = regexp.MustCompile(`[:\n0-9]`)
var orderNonPurchaseStart = regexp.MustCompile(`^(?:quiero|necesito|necesitamos|queremos)\s+(?:hablar|saber|consultar|ayuda|informacion|factura|facturar|retirar|retirarlo|cancelar|anular|rechazar|modificar|cambiar)\b`)

func potentialOrderRequest(body string) bool {
	text := accentFolder.Replace(strings.ToLower(strings.TrimSpace(body)))
	text = nameReplyGreeting.ReplaceAllString(text, "")
	return !strings.ContainsAny(body, "¿?") && !orderNonPurchaseStart.MatchString(text) && orderRequestStart.MatchString(text)
}

func orderChoiceReply(body string) string {
	if strings.ContainsAny(body, "¿?") {
		return ""
	}
	if requestsNewOrder(body) {
		return "NEW"
	}
	words := make([]string, 0)
	for _, word := range foldedWords(body) {
		if !orderChoiceFiller[word] {
			words = append(words, word)
		}
	}
	switch strings.Join(words, " ") {
	case "2", "nuevo", "uno nuevo", "hacer uno nuevo":
		return "NEW"
	case "1", "anterior", "al anterior", "al pedido anterior", "agregalo", "sumalo", "agregalo al pedido anterior", "agregar al pedido anterior", "agregar al anterior", "sumalo al anterior", "adherilo al pedido anterior", "es sobre compra", "sobre compra", "sobre esa compra", "es sobre esa compra":
		return "EXISTING"
	default:
		return ""
	}
}

// orderChoiceFiller is what a customer wraps an option in («el 1», «opción 2», «sí, al anterior»).
var orderChoiceFiller = map[string]bool{"el": true, "la": true, "opcion": true, "numero": true,
	"si": true, "dale": true, "ok": true, "gracias": true}

// holdsMaterial reports a message that may add to the material a question holds; a question, an
// acceptance or a thanks goes on to its quote instead.
func holdsMaterial(message domain.InboundTextMessage) bool {
	text := accentFolder.Replace(strings.ToLower(strings.TrimSpace(message.Body)))
	text = nameReplyGreeting.ReplaceAllString(text, "")
	return message.Media != nil || !strings.ContainsAny(message.Body, "¿?") && !orderNonMaterialStart.MatchString(text) &&
		(potentialOrderRequest(message.Body) || orderQuantityMaterial.MatchString(text))
}

// WhatsAppOrderChoices retains requests that need the customer's order selection.
type WhatsAppOrderChoices struct {
	db            tenantTxRunner
	store         orderChoiceStore
	intake        *WhatsAppIntakeWindow
	conversations whatsAppInboundConversations
	messenger     domain.ContactMessenger
	idle          time.Duration
	// expiry ends an unanswered question: the material then goes on as a new order.
	expiry time.Duration
	now    func() time.Time
}

// NewWhatsAppOrderChoices builds the fixed order-selection flow.
func NewWhatsAppOrderChoices(db tenantTxRunner, store orderChoiceStore, intake *WhatsAppIntakeWindow, conversations whatsAppInboundConversations, messenger domain.ContactMessenger, idle, expiry time.Duration) *WhatsAppOrderChoices {
	return &WhatsAppOrderChoices{db: db, store: store, intake: intake, conversations: conversations, messenger: messenger, idle: idle, expiry: expiry, now: time.Now}
}

func (s *WhatsAppOrderChoices) admit(ctx context.Context, q repository.Querier, route domain.InboundChannelRoute, message domain.InboundTextMessage) (*domain.WhatsAppOrderChoice, error) {
	if message.ConversationOnly {
		return nil, nil
	}
	pending, err := s.store.Pending(ctx, q, route, message.SenderID, s.now().UTC())
	if err != nil {
		return nil, err
	}
	// While a question waits it takes the answer and more material; a message naming a quote, or
	// one that holds no material, goes on to its quote.
	referenced := len(domain.QuoteReferences(message.Body)) > 0
	if pending != nil && !referenced && (orderChoiceReply(message.Body) != "" || holdsMaterial(message)) {
		choice := ""
		if message.Media == nil || requestsNewOrder(message.Body) {
			choice = orderChoiceReply(message.Body)
		}
		if choice == "" {
			if _, err := s.intake.add(ctx, q, route, pending.RFQID, message, mediaMessageText(message), s.now().UTC()); err != nil {
				return nil, err
			}
			return pending, s.store.RecordHeldMaterial(ctx, q, route.Tenant(), pending.RFQID)
		}
		if err := s.store.Resolve(ctx, q, route.Tenant(), pending.RFQID, choice); err != nil {
			return nil, err
		}
		pending.Status = domain.WhatsAppOrderChoiceStatus(choice)
		if choice == "NEW" {
			now := s.now().UTC()
			if err := s.intake.windows.Reopen(ctx, q, route.AccountID, pending.RFQID, now, domain.IntakeWindowClose(now, now, s.intake.cfg.IntakeWindowIdle, s.intake.cfg.IntakeWindowMax)); err != nil {
				return nil, err
			}
		}
		// A declaration may carry the actual list; a short option is only routing metadata.
		if requestsNewOrder(message.Body) && (message.Media != nil || orderChoiceMaterial.MatchString(message.Body)) {
			if _, err := s.intake.add(ctx, q, route, pending.RFQID, message, message.Body, s.now().UTC()); err != nil {
				return nil, err
			}
		}
		return pending, nil
	}
	if !admissible(message) || requestsNewOrder(message.Body) || referenced && message.Media == nil {
		return nil, nil
	}
	if !referenced {
		open, err := s.intake.windows.FindOpen(ctx, q, route.AccountID, route.BranchID, route.ChannelID, message.SenderID, s.now().UTC())
		if err != nil {
			return nil, err
		}
		if open != nil {
			closes := domain.IntakeWindowClose(open.OpenedAt, s.now().UTC(), s.intake.cfg.IntakeWindowIdle, s.intake.cfg.IntakeWindowMax)
			if err := s.intake.windows.Extend(ctx, q, route.AccountID, open.RFQID, closes); err != nil {
				return nil, err
			}
			_, err := s.intake.add(ctx, q, route, open.RFQID, message, mediaMessageText(message), closes)
			return &domain.WhatsAppOrderChoice{RFQID: open.RFQID, Status: "NEW"}, err
		}
	}
	match, err := s.conversations.Route(ctx, q, route, message.SenderID, message.Body)
	if err != nil || match == nil {
		return nil, err
	}
	// An accepted quote takes no material: the handler reads a text and tells a new order from a
	// note, and a file waits for the customer's answer, whatever the silence.
	if match.Accepted && message.Media == nil && !match.RecordOnly {
		return nil, nil
	}
	if message.Media == nil && !potentialOrderRequest(message.Body) && !(match.Accepted && holdsMaterial(message)) {
		return nil, nil
	}
	if !referenced {
		appendable, err := s.intake.windows.FindAppendable(ctx, q, route.AccountID, route.BranchID, route.ChannelID, message.SenderID, s.now().Add(-s.intake.cfg.SplitOrderWindow))
		if err != nil {
			return nil, err
		}
		if appendable != nil && appendable.OpenedAt.After(match.SentAt) {
			admitted, err := s.intake.Admit(ctx, q, route, message)
			if err != nil {
				return nil, err
			}
			if admitted != nil {
				return &domain.WhatsAppOrderChoice{RFQID: admitted.RFQID, Status: "NEW"}, nil
			}
		}
	}
	last, err := s.store.LastInbound(ctx, q, route, message.SenderID, message.ExternalMessageID)
	if err != nil {
		return nil, err
	}
	if last == nil {
		last = &match.SentAt
	}
	receivedAt := message.ProviderReceivedAt
	if receivedAt.IsZero() {
		receivedAt = s.now()
	}
	silence := receivedAt.Sub(*last)
	status := domain.WhatsAppOrderChoiceWaiting
	if !match.Accepted && silence < s.idle && message.Media == nil {
		return nil, nil
	}
	if referenced || !match.Accepted && silence < s.idle {
		status = domain.WhatsAppOrderChoiceExisting
	}
	id := uuid.New()
	text := mediaMessageText(message)
	if _, err := s.intake.rfqs.Create(ctx, q, route.AccountID, domain.NewRFQ{ID: &id, BranchID: route.BranchID, ChannelID: route.ChannelID, ClientLabel: message.SenderLabel, RawText: &text, Status: domain.RFQStatusReceived}); err != nil {
		return nil, err
	}
	now := s.now().UTC()
	if err := s.intake.windows.Open(ctx, q, domain.NewIntakeWindow{AccountID: route.AccountID, BranchID: route.BranchID, ChannelID: route.ChannelID, RFQID: id, SenderID: message.SenderID, OpenedAt: now, ClosesAt: now, SellerSplit: true}); err != nil {
		return nil, err
	}
	files, err := whatsAppMessageFiles(ctx, s.intake.storage, route.AccountID, id, message)
	if err != nil {
		return nil, err
	}
	if err := s.intake.attachments.CreateInboundBatch(ctx, q, route.AccountID, route.BranchID, id, files); err != nil {
		return nil, err
	}
	choice := &domain.WhatsAppOrderChoice{RFQID: id, QuoteID: match.QuoteID, QuoteNumber: match.QuoteNumber, OtherLiveQuotes: match.OtherLiveQuotes, SenderID: message.SenderID, Status: status, ExpiresAt: now.Add(s.expiry), QuoteAccepted: match.Accepted}
	if err := s.store.Create(ctx, q, route, *choice); err != nil {
		return nil, err
	}
	if status != domain.WhatsAppOrderChoiceWaiting {
		if err := s.store.FlagIncoming(ctx, q, route.Tenant(), choice.QuoteID); err != nil {
			return nil, err
		}
	}
	if status == "WAITING" {
		if _, err := s.conversations.AppendMessage(ctx, q, route.Tenant(), domain.NewQuoteMessage{ID: uuid.New(), QuoteID: match.QuoteID, ChannelID: &route.ChannelID, AuthorType: domain.MessageAuthorSystem, Body: fmt.Sprintf(orderChoiceSellerNotice, match.QuoteNumber), ReceivedAt: now, RecordedOnly: true}); err != nil {
			return nil, err
		}
	}
	return choice, nil
}

func (s *WhatsAppOrderChoices) prompt(ctx context.Context, route domain.InboundChannelRoute, choice *domain.WhatsAppOrderChoice) error {
	if choice.Status != "WAITING" {
		if choice.Status == "NEW" {
			var window *domain.IntakeWindow
			if err := s.db.InTenantTx(ctx, route.Tenant(), func(q repository.Querier) error {
				var err error
				window, err = s.intake.windows.Get(ctx, q, route.AccountID, choice.RFQID)
				return err
			}); err != nil {
				return err
			}
			if window != nil {
				s.intake.wakeAt(window.ClosesAt)
			}
		}
		if s.intake.wake != nil {
			s.intake.wake()
		}
		return nil
	}
	if choice.PromptSentAt != nil {
		return nil
	}
	question := orderChoicePrompt
	if choice.QuoteAccepted {
		question = orderChoiceAcceptedPrompt
	}
	_, err := s.messenger.SendContact(ctx, domain.ContactMessage{AccountID: route.AccountID, BranchID: route.BranchID, ChannelID: route.ChannelID, Purpose: domain.ContactPurposeOrderChoice, Kind: domain.ChannelTypeWhatsApp, To: "+" + strings.TrimPrefix(choice.SenderID, "+"), Body: fmt.Sprintf(question, choice.QuoteNumber)})
	if err != nil {
		return err
	}
	return s.db.InTenantTx(ctx, route.Tenant(), func(q repository.Querier) error { return s.store.MarkPromptSent(ctx, q, route.Tenant(), choice.RFQID) })
}
