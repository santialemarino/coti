package services

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/santialemarino/coti/apps/api/internal/config"
	"github.com/santialemarino/coti/apps/api/internal/domain"
	"github.com/santialemarino/coti/apps/api/internal/repository"
)

type intakeWindowStore interface {
	Get(ctx context.Context, q repository.Querier, accountID, rfqID uuid.UUID) (*domain.IntakeWindow, error)
	FindOpen(ctx context.Context, q repository.Querier, accountID, branchID, channelID uuid.UUID,
		senderID string, now time.Time) (*domain.IntakeWindow, error)
	FindAppendable(ctx context.Context, q repository.Querier, accountID, branchID, channelID uuid.UUID,
		senderID string, since time.Time) (*domain.IntakeWindow, error)
	Open(ctx context.Context, q repository.Querier, in domain.NewIntakeWindow) error
	Extend(ctx context.Context, q repository.Querier, accountID, rfqID uuid.UUID, closesAt time.Time) error
	Reopen(ctx context.Context, q repository.Querier, accountID, rfqID uuid.UUID,
		openedAt, closesAt time.Time) error
}

type intakeWindowRFQs interface {
	Create(ctx context.Context, q repository.Querier, accountID uuid.UUID, in domain.NewRFQ) (*domain.RFQ, error)
	AppendRawText(ctx context.Context, q repository.Querier, accountID, branchID, rfqID uuid.UUID,
		text string) error
}

type intakeWindowAttachments interface {
	CreateInboundBatch(ctx context.Context, q repository.Querier, accountID, branchID, rfqID uuid.UUID,
		attachments []domain.NewRetainedAttachment) error
}

// admittedMessage is the order a WhatsApp message joined and when that order is read.
type admittedMessage struct {
	RFQID    uuid.UUID
	ClosesAt time.Time
}

/*
 * WhatsAppIntakeWindow gathers what one sender writes in a row into a single order. A customer
 * sends a greeting, the list, «y 5 de cal» and a voice note as four messages; read one by one they
 * become a failed greeting and three partial orders. Each message is stored on the order as a file
 * and nothing is read until the sender has been quiet for the idle span, or the cap since the first
 * message passes; the attachment sweep then reads the whole order at once.
 *
 * A message that arrives after the window closed still joins the sender's latest order while no
 * one has quoted it, and marks it appended so the seller can split it back out.
 */
type WhatsAppIntakeWindow struct {
	db          tenantTxRunner
	windows     intakeWindowStore
	rfqs        intakeWindowRFQs
	attachments intakeWindowAttachments
	storage     domain.ObjectStorage
	contacts    inboundContactCompleter
	cfg         config.RFQConfig
	wake        func()
	after       func(time.Duration, func())
	now         func() time.Time
	log         *slog.Logger
}

// NewWhatsAppIntakeWindow builds a WhatsAppIntakeWindow; wake, if set, runs the sweep once a
// window closes.
func NewWhatsAppIntakeWindow(db tenantTxRunner, windows intakeWindowStore, rfqs intakeWindowRFQs,
	attachments intakeWindowAttachments, storage domain.ObjectStorage, cfg config.RFQConfig,
	wake func(), log *slog.Logger,
) *WhatsAppIntakeWindow {
	if log == nil {
		log = slog.Default()
	}
	return &WhatsAppIntakeWindow{db: db, windows: windows, rfqs: rfqs, attachments: attachments,
		storage: storage, cfg: cfg, wake: wake,
		after: func(d time.Duration, f func()) { time.AfterFunc(d, f) }, now: time.Now, log: log}
}

// WithContacts sends the sender's fixed replies once their order is read: the receipt
// acknowledgement and, for an unknown sender, the name question.
func (w *WhatsAppIntakeWindow) WithContacts(contacts inboundContactCompleter) *WhatsAppIntakeWindow {
	w.contacts = contacts
	return w
}

// Admit stores message on the order its sender is writing and returns that order. It returns nil
// when the message opens no window: a file no format reads, sent on its own, stays the failed
// order it always was.
func (w *WhatsAppIntakeWindow) Admit(ctx context.Context, q repository.Querier,
	route domain.InboundChannelRoute, message domain.InboundTextMessage,
) (*admittedMessage, error) {
	now := w.now().UTC()
	text := mediaMessageText(message)
	var open *domain.IntakeWindow
	var err error
	newOrder := requestsNewOrder(message.Body)
	if !newOrder {
		open, err = w.windows.FindOpen(ctx, q, route.AccountID, route.BranchID, route.ChannelID,
			message.SenderID, now)
	}
	if err != nil {
		return nil, err
	}
	if open != nil {
		closes := domain.IntakeWindowClose(open.OpenedAt, now, w.cfg.IntakeWindowIdle,
			w.cfg.IntakeWindowMax)
		if err := w.windows.Extend(ctx, q, route.AccountID, open.RFQID, closes); err != nil {
			return nil, err
		}
		return w.add(ctx, q, route, open.RFQID, message, text, closes)
	}

	if !admissible(message) {
		return nil, nil
	}
	closes := domain.IntakeWindowClose(now, now, w.cfg.IntakeWindowIdle, w.cfg.IntakeWindowMax)
	var earlier *domain.IntakeWindow
	if !newOrder {
		earlier, err = w.windows.FindAppendable(ctx, q, route.AccountID, route.BranchID,
			route.ChannelID, message.SenderID, now.Add(-w.cfg.SplitOrderWindow))
	}
	if err != nil {
		return nil, err
	}
	if earlier != nil {
		if err := w.windows.Reopen(ctx, q, route.AccountID, earlier.RFQID, now, closes); err != nil {
			return nil, err
		}
		return w.add(ctx, q, route, earlier.RFQID, message, text, closes)
	}

	rfqID := uuid.New()
	files, err := whatsAppMessageFiles(ctx, w.storage, route.AccountID, rfqID, message)
	if err != nil {
		return nil, err
	}
	if _, err := w.rfqs.Create(ctx, q, route.AccountID, domain.NewRFQ{
		ID: &rfqID, BranchID: route.BranchID, ChannelID: route.ChannelID, RawText: &text,
		ClientLabel: message.SenderLabel, Status: domain.RFQStatusReceived,
	}); err != nil {
		return nil, err
	}
	if err := w.windows.Open(ctx, q, domain.NewIntakeWindow{AccountID: route.AccountID,
		BranchID: route.BranchID, RFQID: rfqID, ChannelID: route.ChannelID,
		SenderID: message.SenderID, OpenedAt: now, ClosesAt: closes}); err != nil {
		return nil, err
	}
	if err := w.attachments.CreateInboundBatch(ctx, q, route.AccountID, route.BranchID, rfqID,
		files); err != nil {
		return nil, err
	}
	w.wakeAt(closes)
	return &admittedMessage{RFQID: rfqID, ClosesAt: closes}, nil
}

// Windowed reports whether rfqID was opened by a window, whose messages are read when it closes.
func (w *WhatsAppIntakeWindow) Windowed(ctx context.Context, q repository.Querier, accountID,
	rfqID uuid.UUID,
) (bool, error) {
	window, err := w.windows.Get(ctx, q, accountID, rfqID)
	return window != nil, err
}

// IntakeWindow returns the window rfqID was opened by, or nil.
func (w *WhatsAppIntakeWindow) IntakeWindow(ctx context.Context, tenant domain.Tenant,
	rfqID uuid.UUID,
) (*domain.IntakeWindow, error) {
	var window *domain.IntakeWindow
	err := w.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
		var err error
		window, err = w.windows.Get(ctx, q, tenant.AccountID, rfqID)
		return err
	})
	return window, err
}

// CloseIntake sends the sender's fixed replies once their order was read: the acknowledgement
// only when it became a draft, since a greeting or an unreadable file is no order to confirm.
func (w *WhatsAppIntakeWindow) CloseIntake(ctx context.Context, window domain.IntakeWindow,
	outcome domain.AttachmentFoldOutcome,
) error {
	// An email order's window only marks joined replies; its receipt went out when it arrived.
	if w.contacts == nil || window.SellerSplit || strings.Contains(window.SenderID, "@") {
		return nil
	}
	reply := domain.ContactReplyContext{}
	if outcome == domain.AttachmentFoldedIntoDraft {
		reply.ReceivedRFQ = &window.RFQID
	}
	return w.contacts.CompleteInbound(ctx, window.Route(), domain.ChannelTypeWhatsApp,
		"+"+strings.TrimPrefix(window.SenderID, "+"), reply)
}

// add stores message on an order that already exists.
func (w *WhatsAppIntakeWindow) add(ctx context.Context, q repository.Querier,
	route domain.InboundChannelRoute, rfqID uuid.UUID, message domain.InboundTextMessage,
	text string, closes time.Time,
) (*admittedMessage, error) {
	files, err := whatsAppMessageFiles(ctx, w.storage, route.AccountID, rfqID, message)
	if err != nil {
		return nil, err
	}
	if err := w.rfqs.AppendRawText(ctx, q, route.AccountID, route.BranchID, rfqID, text); err != nil {
		return nil, err
	}
	if err := w.attachments.CreateInboundBatch(ctx, q, route.AccountID, route.BranchID, rfqID,
		files); err != nil {
		return nil, err
	}
	w.wakeAt(closes)
	return &admittedMessage{RFQID: rfqID, ClosesAt: closes}, nil
}

// admissible reports whether message carries something to read: text, or a file a format reads.
func admissible(message domain.InboundTextMessage) bool {
	if strings.TrimSpace(message.Body) != "" {
		return true
	}
	if message.Media == nil {
		return false
	}
	_, ok := domain.AttachmentFormatFor(normalizeContentType(message.Media.MediaType))
	return ok
}

// wakeAt runs the sweep just after closes, when the order it holds becomes readable.
func (w *WhatsAppIntakeWindow) wakeAt(closes time.Time) {
	if w.wake == nil {
		return
	}
	w.after(closes.Sub(w.now())+time.Second, w.wake)
}
