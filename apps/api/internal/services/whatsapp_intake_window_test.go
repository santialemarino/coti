package services

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/santialemarino/coti/apps/api/internal/config"
	"github.com/santialemarino/coti/apps/api/internal/domain"
	"github.com/santialemarino/coti/apps/api/internal/repository"
)

type fakeIntakeWindows struct {
	open       *domain.IntakeWindow
	appendable *domain.IntakeWindow
	since      time.Time
	opened     []domain.NewIntakeWindow
	extended   map[uuid.UUID]time.Time
	reopened   map[uuid.UUID]time.Time
	windowed   map[uuid.UUID]bool
}

func (f *fakeIntakeWindows) Get(_ context.Context, _ repository.Querier, _, rfqID uuid.UUID,
) (*domain.IntakeWindow, error) {
	if f.windowed[rfqID] {
		return &domain.IntakeWindow{RFQID: rfqID}, nil
	}
	return nil, nil
}

func (f *fakeIntakeWindows) FindOpen(context.Context, repository.Querier, uuid.UUID, uuid.UUID,
	uuid.UUID, string, time.Time,
) (*domain.IntakeWindow, error) {
	return f.open, nil
}

func (f *fakeIntakeWindows) FindAppendable(_ context.Context, _ repository.Querier, _, _, _ uuid.UUID,
	_ string, since time.Time,
) (*domain.IntakeWindow, error) {
	f.since = since
	return f.appendable, nil
}

func (f *fakeIntakeWindows) Open(_ context.Context, _ repository.Querier, in domain.NewIntakeWindow) error {
	f.opened = append(f.opened, in)
	return nil
}

func (f *fakeIntakeWindows) Extend(_ context.Context, _ repository.Querier, _, rfqID uuid.UUID,
	closesAt time.Time,
) error {
	f.extended[rfqID] = closesAt
	return nil
}

func (f *fakeIntakeWindows) Reopen(_ context.Context, _ repository.Querier, _, rfqID uuid.UUID,
	_, closesAt time.Time,
) error {
	f.reopened[rfqID] = closesAt
	return nil
}

type fakeIntakeRFQs struct {
	created  []domain.NewRFQ
	appended map[uuid.UUID][]string
}

func (f *fakeIntakeRFQs) Create(_ context.Context, _ repository.Querier, _ uuid.UUID,
	in domain.NewRFQ,
) (*domain.RFQ, error) {
	f.created = append(f.created, in)
	return &domain.RFQ{ID: *in.ID}, nil
}

func (f *fakeIntakeRFQs) AppendRawText(_ context.Context, _ repository.Querier, _, _, rfqID uuid.UUID,
	text string,
) error {
	f.appended[rfqID] = append(f.appended[rfqID], text)
	return nil
}

type fakeIntakeAttachments struct {
	batches map[uuid.UUID][]domain.NewRetainedAttachment
}

func (f *fakeIntakeAttachments) CreateInboundBatch(_ context.Context, _ repository.Querier, _, _,
	rfqID uuid.UUID, attachments []domain.NewRetainedAttachment,
) error {
	f.batches[rfqID] = append(f.batches[rfqID], attachments...)
	return nil
}

type intakeFixture struct {
	window      *WhatsAppIntakeWindow
	windows     *fakeIntakeWindows
	rfqs        *fakeIntakeRFQs
	attachments *fakeIntakeAttachments
	waits       []time.Duration
	now         time.Time
}

func newIntakeFixture() *intakeFixture {
	f := &intakeFixture{
		windows: &fakeIntakeWindows{extended: map[uuid.UUID]time.Time{},
			reopened: map[uuid.UUID]time.Time{}, windowed: map[uuid.UUID]bool{}},
		rfqs:        &fakeIntakeRFQs{appended: map[uuid.UUID][]string{}},
		attachments: &fakeIntakeAttachments{batches: map[uuid.UUID][]domain.NewRetainedAttachment{}},
		now:         time.Date(2026, 11, 28, 15, 0, 0, 0, time.UTC),
	}
	f.window = NewWhatsAppIntakeWindow(nil, f.windows, f.rfqs, f.attachments, &fakeObjectStorage{},
		config.RFQConfig{IntakeWindowIdle: 90 * time.Second, IntakeWindowMax: 5 * time.Minute,
			SplitOrderWindow: time.Hour}, func() {}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	f.window.now = func() time.Time { return f.now }
	f.window.after = func(d time.Duration, _ func()) { f.waits = append(f.waits, d) }
	return f
}

var intakeRoute = domain.InboundChannelRoute{AccountID: uuid.New(), BranchID: uuid.New(),
	ChannelID: uuid.New(), ChannelType: domain.ChannelTypeWhatsApp}

func intakeText(body string) domain.InboundTextMessage {
	return domain.InboundTextMessage{ExternalMessageID: "wamid." + body, SenderID: "5491112345678",
		Body: body}
}

func TestWhatsAppIntakeWindow_ExplicitNewOrderDoesNotJoinAnEarlierWindow(t *testing.T) {
	for _, open := range []bool{true, false} {
		f := newIntakeFixture()
		earlier := &domain.IntakeWindow{RFQID: uuid.New(), OpenedAt: f.now, ClosesAt: f.now.Add(time.Minute)}
		if open {
			f.windows.open = earlier
		} else {
			f.windows.appendable = earlier
		}
		admitted, err := f.window.Admit(context.Background(), nil, intakeRoute, intakeText("Quiero hacer un pedido nuevo: 3 bolsas de cemento"))
		if err != nil || admitted == nil || admitted.RFQID == earlier.RFQID || len(f.rfqs.created) != 1 {
			t.Fatalf("Admit() = %+v, %v; want an independent order", admitted, err)
		}
	}
}

func TestWhatsAppIntakeWindow_AdmitOpensAnOrderReadOnlyWhenTheSenderStops(t *testing.T) {
	t.Parallel()
	f := newIntakeFixture()

	admitted, err := f.window.Admit(context.Background(), nil, intakeRoute, intakeText("Hola"))
	if err != nil || admitted == nil {
		t.Fatalf("Admit() = %v, %v; want an order", admitted, err)
	}
	if len(f.rfqs.created) != 1 || *f.rfqs.created[0].ID != admitted.RFQID ||
		f.rfqs.created[0].Status != domain.RFQStatusReceived || *f.rfqs.created[0].RawText != "Hola" {
		t.Errorf("created = %#v, want one RECEIVED order holding the text", f.rfqs.created)
	}
	if len(f.windows.opened) != 1 || !f.windows.opened[0].ClosesAt.Equal(f.now.Add(90*time.Second)) ||
		f.windows.opened[0].SenderID != "5491112345678" {
		t.Errorf("opened = %#v, want the sender's window closing after the idle span", f.windows.opened)
	}
	files := f.attachments.batches[admitted.RFQID]
	if len(files) != 1 || files[0].Type != domain.AttachmentTypeText ||
		files[0].Status != domain.AttachmentProcessingPending {
		t.Errorf("files = %#v, want the text waiting for the sweep", files)
	}
	if len(f.waits) != 1 || f.waits[0] < 90*time.Second {
		t.Errorf("sweep wakes = %v, want one after the window closes", f.waits)
	}
	if !f.windows.since.Equal(f.now.Add(-time.Hour)) {
		t.Errorf("appendable since = %v, want the split-order window back", f.windows.since)
	}
}

// Each message restarts the idle span, but the cap since the first message bounds it: a sender who
// keeps writing still gets their order read.
func TestWhatsAppIntakeWindow_AdmitExtendsAnOpenWindowUpToTheCap(t *testing.T) {
	t.Parallel()
	f := newIntakeFixture()
	rfqID := uuid.New()
	f.windows.open = &domain.IntakeWindow{RFQID: rfqID, OpenedAt: f.now.Add(-4 * time.Minute),
		ClosesAt: f.now.Add(30 * time.Second)}

	admitted, err := f.window.Admit(context.Background(), nil, intakeRoute, intakeText("y 5 de cal"))
	if err != nil || admitted == nil || admitted.RFQID != rfqID {
		t.Fatalf("Admit() = %v, %v; want the open order", admitted, err)
	}
	if want := f.now.Add(time.Minute); !f.windows.extended[rfqID].Equal(want) {
		t.Errorf("closes = %v, want the cap at %v", f.windows.extended[rfqID], want)
	}
	if len(f.rfqs.created) != 0 || len(f.windows.opened) != 0 {
		t.Errorf("created %d orders and %d windows, want none", len(f.rfqs.created), len(f.windows.opened))
	}
	if got := f.rfqs.appended[rfqID]; len(got) != 1 || got[0] != "y 5 de cal" {
		t.Errorf("raw text appended = %v, want the new message", got)
	}
	if len(f.attachments.batches[rfqID]) != 1 {
		t.Errorf("files = %v, want the message stored on the open order", f.attachments.batches[rfqID])
	}
}

// A message after the window closed joins the sender's unquoted order, stored there for the sweep.
func TestWhatsAppIntakeWindow_AdmitReopensTheSendersUnquotedOrder(t *testing.T) {
	t.Parallel()
	f := newIntakeFixture()
	rfqID := uuid.New()
	f.windows.appendable = &domain.IntakeWindow{RFQID: rfqID, OpenedAt: f.now.Add(-20 * time.Minute)}

	admitted, err := f.window.Admit(context.Background(), nil, intakeRoute,
		intakeText("agregá 2 baldes de hidrófugo"))
	if err != nil || admitted == nil || admitted.RFQID != rfqID {
		t.Fatalf("Admit() = %v, %v; want the earlier order", admitted, err)
	}
	if want := f.now.Add(90 * time.Second); !f.windows.reopened[rfqID].Equal(want) {
		t.Errorf("reopened until %v, want %v", f.windows.reopened[rfqID], want)
	}
	if files := f.attachments.batches[rfqID]; len(files) != 1 ||
		files[0].Status != domain.AttachmentProcessingPending {
		t.Errorf("files = %#v, want the late message waiting on the earlier order", files)
	}
	if len(f.rfqs.created) != 0 {
		t.Errorf("created = %#v, want no new order", f.rfqs.created)
	}
}

// A file no format reads, sent alone, opens no window: it stays the failed order it always was.
func TestWhatsAppIntakeWindow_AdmitLeavesAnUnreadableFileAlone(t *testing.T) {
	t.Parallel()
	f := newIntakeFixture()
	message := domain.InboundTextMessage{ExternalMessageID: "wamid.sticker", SenderID: "549111",
		Media: &domain.InboundMedia{ProviderID: "media-1", MediaType: "application/x-unknown"}}

	admitted, err := f.window.Admit(context.Background(), nil, intakeRoute, message)
	if err != nil || admitted != nil {
		t.Fatalf("Admit() = %v, %v; want no window", admitted, err)
	}
	if len(f.rfqs.created)+len(f.windows.opened)+len(f.attachments.batches) != 0 {
		t.Errorf("wrote %d orders, %d windows, %d batches; want nothing", len(f.rfqs.created),
			len(f.windows.opened), len(f.attachments.batches))
	}
}

type fakeInboundContacts struct {
	completed []domain.ContactReplyContext
}

func (f *fakeInboundContacts) RecordInbound(context.Context, repository.Querier,
	domain.InboundChannelRoute, uuid.UUID, domain.ChannelType, string, string,
	domain.ClientContactHints,
) error {
	return nil
}

func (f *fakeInboundContacts) CompleteInbound(_ context.Context, _ domain.InboundChannelRoute,
	_ domain.ChannelType, _ string, reply domain.ContactReplyContext,
) error {
	f.completed = append(f.completed, reply)
	return nil
}

// A message that joins a window is neither read nor answered on arrival: both wait for the window.
func TestWhatsAppInboundService_IngestDefersAWindowedOrder(t *testing.T) {
	t.Parallel()
	f := newIntakeFixture()
	contacts := &fakeInboundContacts{}
	service, messages, rfqs, db := inboundTestService(&fakeWhatsAppInboundConversations{})
	service.WithContacts(contacts).WithIntakeWindow(f.window)

	for range 2 {
		if err := service.Ingest(context.Background(), inboundTestMessage()); err != nil {
			t.Fatalf("Ingest() = %v", err)
		}
		f.windows.windowed[*messages.first.RFQID] = true
	}
	if len(rfqs.inputs) != 0 {
		t.Errorf("RFQ drafts = %d, want none before the window closes, retry included", len(rfqs.inputs))
	}
	if len(contacts.completed) != 0 {
		t.Errorf("replies = %v, want none before the window closes", contacts.completed)
	}
	if *messages.reserved[0].RFQID != *f.rfqs.created[0].ID {
		t.Errorf("reserved RFQ = %v, want the window's order %v", *messages.reserved[0].RFQID,
			*f.rfqs.created[0].ID)
	}
	if db.locks[0] != db.locks[1] || db.locks[0] == "" {
		t.Errorf("locks = %v, want one per sender", db.locks)
	}
}

type fakeIntakeCloser struct {
	events   *[]string
	failOnce bool
}

func (f *fakeIntakeCloser) IntakeWindow(_ context.Context, _ domain.Tenant, id uuid.UUID) (*domain.IntakeWindow, error) {
	return &domain.IntakeWindow{RFQID: id}, nil
}

func (f *fakeIntakeCloser) Acknowledge(_ context.Context, window domain.IntakeWindow) error {
	*f.events = append(*f.events, "ack:"+window.RFQID.String())
	if f.failOnce {
		f.failOnce = false
		return errors.New("provider unavailable")
	}
	return nil
}

type receiptTestReader struct {
	events *[]string
}

func (r receiptTestReader) ReadStoredAttachment(_ context.Context, attachment domain.ClaimedAttachment) (domain.Content, string, error) {
	*r.events = append(*r.events, "read:"+attachment.RFQID.String())
	return domain.TextContent("hola"), "hola", nil
}

func TestAttachmentExtractionJob_AcknowledgesTheWholeBatchBeforeReading(t *testing.T) {
	t.Parallel()
	first, second := uuid.New(), uuid.New()
	var events []string
	closer := &fakeIntakeCloser{events: &events, failOnce: true}
	repo := &fakeClaimRepo{claim: []domain.ClaimedAttachment{
		claimedIn(first, domain.AttachmentTypeText), claimedIn(second, domain.AttachmentTypeText),
	}}
	job := attachmentJob(repo, receiptTestReader{events: &events}, &fakeFolder{
		outcome: domain.AttachmentFiledAsNonOrder,
	}).WithIntake(closer)
	if _, err := job.Run(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	want := []string{"ack:" + first.String(), "ack:" + second.String(), "read:" + first.String(),
		"ack:" + first.String(), "read:" + second.String()}
	if !slices.Equal(events, want) {
		t.Errorf("events=%v, want %v", events, want)
	}
}

func TestWhatsAppIntakeWindow_AcknowledgesWithoutAReadOutcome(t *testing.T) {
	t.Parallel()
	f := newIntakeFixture()
	contacts := &fakeInboundContacts{}
	f.window.WithContacts(contacts)
	window := domain.IntakeWindow{RFQID: uuid.New(), SenderID: "5491112345678"}
	if err := f.window.Acknowledge(context.Background(), window); err != nil {
		t.Fatal(err)
	}
	if len(contacts.completed) != 1 || contacts.completed[0].ReceivedRFQ == nil ||
		*contacts.completed[0].ReceivedRFQ != window.RFQID || !contacts.completed[0].RetryReceipt {
		t.Errorf("replies = %#v, want the window's receipt", contacts.completed)
	}
}

func TestWhatsAppIntakeWindow_SellerSplitDoesNotSendAnotherReceipt(t *testing.T) {
	f := newIntakeFixture()
	contacts := &fakeInboundContacts{}
	f.window.WithContacts(contacts)
	if err := f.window.Acknowledge(context.Background(), domain.IntakeWindow{RFQID: uuid.New(), SenderID: "5491112345678", SellerSplit: true}); err != nil {
		t.Fatal(err)
	}
	if len(contacts.completed) != 0 {
		t.Fatal("a seller split sent an unsolicited receipt")
	}
}
