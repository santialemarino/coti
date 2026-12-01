package services

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/santialemarino/coti/apps/api/internal/domain"
	"github.com/santialemarino/coti/apps/api/internal/repository"
)

type fakeRFQIntakeWindows struct {
	window *domain.IntakeWindow
}

func (f *fakeRFQIntakeWindows) Open(_ context.Context, _ repository.Querier, _ domain.NewIntakeWindow) error {
	return nil
}

func (f *fakeRFQIntakeWindows) Get(context.Context, repository.Querier, uuid.UUID, uuid.UUID,
) (*domain.IntakeWindow, error) {
	return f.window, nil
}

func (f *fakeRFQIntakeWindows) GetForUpdate(ctx context.Context, q repository.Querier, accountID,
	rfqID uuid.UUID,
) (*domain.IntakeWindow, error) {
	return f.Get(ctx, q, accountID, rfqID)
}

func (f *fakeRFQIntakeWindows) ClearAppended(context.Context, repository.Querier, uuid.UUID,
	uuid.UUID,
) error {
	f.window.AppendedAt, f.window.AppendedItemIDs = nil, nil
	return nil
}

func (f *fakeRFQIntakeWindows) AddAppendedItems(_ context.Context, _ repository.Querier, _,
	_ uuid.UUID, itemIDs []uuid.UUID,
) error {
	f.window.AppendedItemIDs = append(f.window.AppendedItemIDs, itemIDs...)
	return nil
}

func (f *fakeRFQIntakeWindows) SaveMaterialProgress(_ context.Context, _ repository.Querier, _, _ uuid.UUID,
	ids []uuid.UUID, changes []domain.IntakeQuantityChange) error {
	f.window.AppliedAttachmentIDs, f.window.AppendedQuantityChanges = ids, changes
	return nil
}

type fakeRFQIntakeAttachments struct {
	files      bool
	deleted    bool
	moved      []uuid.UUID
	pending    int
	processing int
}

func (f *fakeRFQIntakeAttachments) UnreadCounts(context.Context, repository.Querier, uuid.UUID,
	uuid.UUID,
) (int, int, error) {
	return f.pending, f.processing, nil
}

func (f *fakeRFQIntakeAttachments) MoveSince(_ context.Context, _ repository.Querier, _, _,
	toRFQID uuid.UUID, _ time.Time,
) error {
	f.moved = append(f.moved, toRFQID)
	return nil
}

func (f *fakeRFQIntakeAttachments) DeleteTextOnly(context.Context, repository.Querier, uuid.UUID,
	uuid.UUID,
) (bool, error) {
	f.deleted = !f.files
	return f.deleted, nil
}

type fakeRFQIntakeMessages struct {
	moved []uuid.UUID
}

func (f *fakeRFQIntakeMessages) MoveSince(_ context.Context, _ repository.Querier, _, _, _,
	toRFQID uuid.UUID, _ time.Time,
) ([]string, error) {
	f.moved = append(f.moved, toRFQID)
	return []string{"y 5 bolsas de cal"}, nil
}

func intakeFoldHarness(window *domain.IntakeWindow, files bool) (*rfqHarness, *fakeNonOrderMessages,
	*fakeUnworkedRFQs, *fakeRFQIntakeAttachments,
) {
	h, messages, rfqs := newNonOrderHarness(domain.RFQMessageGreeting)
	h.rfqs.rfqRow = &domain.RFQ{ID: testRFQID, AccountID: testAccountID, BranchID: testBranchID,
		ChannelID: testChannelID, Status: domain.RFQStatusReceived}
	attachments := &fakeRFQIntakeAttachments{files: files}
	h.service.WithIntakeWindows(&fakeRFQIntakeWindows{window: window}, attachments,
		&fakeRFQIntakeMessages{}, nil)
	return h, messages, rfqs, attachments
}

// A window that gathered only a greeting is a message for the seller, not a failed order.
func TestFoldAttachmentsIntoQuote_FilesAGreetingOnlyWindowAsANonOrder(t *testing.T) {
	t.Parallel()
	h, messages, rfqs, attachments := intakeFoldHarness(&domain.IntakeWindow{RFQID: testRFQID}, false)

	outcome, err := h.service.FoldAttachmentsIntoQuote(context.Background(), rfqTenant(), testRFQID,
		[]domain.Content{domain.TextContent("Hola, buenas tardes")}, "Hola, buenas tardes", 0)
	if err != nil {
		t.Fatalf("FoldAttachmentsIntoQuote() = %v", err)
	}
	if outcome != domain.AttachmentFiledAsNonOrder {
		t.Errorf("outcome = %q, want the greeting filed as a non-order", outcome)
	}
	if len(messages.detached) != 1 || messages.detached[0] != domain.InboundMessageGreeting {
		t.Errorf("detached = %v, want one GREETING", messages.detached)
	}
	if !attachments.deleted || len(rfqs.deleted) != 1 || rfqs.deleted[0] != testRFQID {
		t.Errorf("deleted texts %t, orders %v; want both removed", attachments.deleted, rfqs.deleted)
	}
	if len(h.rfqs.updatedStatus) != 0 {
		t.Errorf("status updates = %v, want none", h.rfqs.updatedStatus)
	}
}

// A message that joined while the greeting was read is still to be read: the order is neither filed
// nor failed, and the next run reads it.
func TestFoldAttachmentsIntoQuote_LeavesAGreetingWithAnUnreadMessageForTheNextRun(t *testing.T) {
	t.Parallel()
	h, messages, rfqs, attachments := intakeFoldHarness(&domain.IntakeWindow{RFQID: testRFQID}, false)
	attachments.pending = 1

	outcome, err := h.service.FoldAttachmentsIntoQuote(context.Background(), rfqTenant(), testRFQID,
		[]domain.Content{domain.TextContent("Hola")}, "Hola", 0)
	if err != nil {
		t.Fatalf("FoldAttachmentsIntoQuote() = %v", err)
	}
	if outcome != domain.AttachmentReadNoMaterials {
		t.Errorf("outcome = %q, want READ_NO_MATERIALS", outcome)
	}
	if attachments.deleted || len(messages.detached) != 0 || len(rfqs.deleted) != 0 ||
		len(h.rfqs.updatedStatus) != 0 {
		t.Errorf("deleted texts %t, detached %v, deleted %v, status %v; want the order untouched",
			attachments.deleted, messages.detached, rfqs.deleted, h.rfqs.updatedStatus)
	}
}

// An order with a file, or one no window gathered, still fails as before: the file is the seller's.
func TestFoldAttachmentsIntoQuote_FailsAnOrderAWindowCannotFile(t *testing.T) {
	t.Parallel()
	for name, harness := range map[string]func() (*rfqHarness, *fakeNonOrderMessages,
		*fakeUnworkedRFQs, *fakeRFQIntakeAttachments){
		"no window": func() (*rfqHarness, *fakeNonOrderMessages, *fakeUnworkedRFQs,
			*fakeRFQIntakeAttachments) {
			return intakeFoldHarness(nil, false)
		},
		"a file": func() (*rfqHarness, *fakeNonOrderMessages, *fakeUnworkedRFQs,
			*fakeRFQIntakeAttachments) {
			return intakeFoldHarness(&domain.IntakeWindow{RFQID: testRFQID}, true)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h, messages, rfqs, _ := harness()
			outcome, err := h.service.FoldAttachmentsIntoQuote(context.Background(), rfqTenant(),
				testRFQID, []domain.Content{domain.TextContent("Hola")}, "Hola", 0)
			if err != nil {
				t.Fatalf("FoldAttachmentsIntoQuote() = %v", err)
			}
			if outcome != domain.AttachmentReadNoMaterials {
				t.Errorf("outcome = %q, want READ_NO_MATERIALS", outcome)
			}
			if len(messages.detached) != 0 || len(rfqs.deleted) != 0 {
				t.Errorf("detached %v, deleted %v; want the order kept", messages.detached, rfqs.deleted)
			}
		})
	}
}

type fakeLineRemovingQuotes struct {
	*fakeQuoteDrafts
	removed []uuid.UUID
}

func (f *fakeLineRemovingQuotes) DeleteAlternativesByItemIDs(context.Context, repository.Querier,
	uuid.UUID, uuid.UUID, []uuid.UUID,
) error {
	return nil
}

func (f *fakeLineRemovingQuotes) DeleteItems(_ context.Context, _ repository.Querier, _, _ uuid.UUID,
	itemIDs []uuid.UUID,
) error {
	f.removed = append(f.removed, itemIDs...)
	return nil
}

type splitFixture struct {
	h           *rfqHarness
	quotes      *fakeLineRemovingQuotes
	windows     *fakeRFQIntakeWindows
	attachments *fakeRFQIntakeAttachments
	messages    *fakeRFQIntakeMessages
	added       uuid.UUID
}

func newSplitFixture(status domain.QuoteStatus) *splitFixture {
	h := foldHarness(domain.RFQStatusGenerated)
	clientID := uuid.New()
	h.rfqs.rfqRow.ClientID = &clientID
	f := &splitFixture{h: h, added: uuid.New(),
		attachments: &fakeRFQIntakeAttachments{}, messages: &fakeRFQIntakeMessages{}}
	appendedAt := time.Now()
	f.windows = &fakeRFQIntakeWindows{window: &domain.IntakeWindow{RFQID: testRFQID,
		AppendedAt: &appendedAt, AppendedItemIDs: []uuid.UUID{f.added, uuid.New()}}}
	f.quotes = &fakeLineRemovingQuotes{fakeQuoteDrafts: h.quotes}
	h.quotes.quoteByID = &domain.Quote{ID: testQuoteID, RFQID: testRFQID, CurrentStatus: status}
	h.quotes.currentVersionData = &domain.QuoteVersion{ID: testVersionID, QuoteID: testQuoteID}
	h.quotes.itemsByVersionID = []domain.QuoteItem{{ID: uuid.New()}, {ID: f.added}}
	h.service.quotes = f.quotes
	h.service.WithIntakeWindows(f.windows, f.attachments, f.messages, nil)
	return f
}

// Splitting takes back exactly the lines a late message added, skips one the seller already removed,
// and gives the later messages and files an order of their own.
func TestRFQService_SplitAppended_MovesTheLateMessagesToANewOrder(t *testing.T) {
	t.Parallel()
	f := newSplitFixture(domain.QuoteStatusDraft)

	split, err := f.h.service.SplitAppended(context.Background(), rfqTenant(), testRFQID)
	if err != nil {
		t.Fatalf("SplitAppended() = %v", err)
	}
	if len(f.quotes.removed) != 1 || f.quotes.removed[0] != f.added {
		t.Errorf("removed lines = %v, want only the added one still on the draft", f.quotes.removed)
	}
	created := f.h.rfqs.created
	if len(created) != 1 || *created[0].ID != split.ID || created[0].ClientID == nil ||
		*created[0].ClientID != *f.h.rfqs.rfqRow.ClientID ||
		created[0].Status != domain.RFQStatusReceived {
		t.Fatalf("created = %#v, want one RECEIVED order for the same client", created)
	}
	if len(f.messages.moved) != 1 || f.messages.moved[0] != split.ID ||
		len(f.attachments.moved) != 1 || f.attachments.moved[0] != split.ID {
		t.Errorf("moved messages %v and files %v, want both on %v", f.messages.moved,
			f.attachments.moved, split.ID)
	}
	if f.windows.window.AppendedAt != nil {
		t.Errorf("appended at = %v, want it cleared", f.windows.window.AppendedAt)
	}
}

func TestRFQService_SplitAppended_RefusesAQuotedNeverAppendedOrUnreadOrder(t *testing.T) {
	t.Parallel()
	quoted := newSplitFixture(domain.QuoteStatusQuoted)
	never := newSplitFixture(domain.QuoteStatusDraft)
	never.windows.window.AppendedAt = nil
	reading := newSplitFixture(domain.QuoteStatusDraft)
	reading.attachments.processing = 1
	open := newSplitFixture(domain.QuoteStatusDraft)
	open.windows.window.ClosesAt = time.Now().Add(time.Hour)

	for name, f := range map[string]*splitFixture{"quoted": quoted, "never appended": never,
		"still being read": reading, "window still open": open} {
		if _, err := f.h.service.SplitAppended(context.Background(), rfqTenant(),
			testRFQID); !errors.Is(err, domain.ErrConflict) {
			t.Errorf("%s: SplitAppended() = %v, want a conflict", name, err)
		}
		if len(f.h.rfqs.created) != 0 || len(f.quotes.removed) != 0 {
			t.Errorf("%s: created %d orders, removed %v; want nothing", name, len(f.h.rfqs.created),
				f.quotes.removed)
		}
	}
}
