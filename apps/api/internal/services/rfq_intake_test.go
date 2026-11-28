package services

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/santialemarino/coti/apps/api/internal/domain"
	"github.com/santialemarino/coti/apps/api/internal/repository"
)

type fakeRFQIntakeWindows struct {
	window *domain.IntakeWindow
}

func (f *fakeRFQIntakeWindows) Get(context.Context, repository.Querier, uuid.UUID, uuid.UUID,
) (*domain.IntakeWindow, error) {
	return f.window, nil
}

type fakeRFQIntakeAttachments struct {
	files   bool
	deleted bool
}

func (f *fakeRFQIntakeAttachments) DeleteTextOnly(context.Context, repository.Querier, uuid.UUID,
	uuid.UUID,
) (bool, error) {
	f.deleted = !f.files
	return f.deleted, nil
}

func intakeFoldHarness(window *domain.IntakeWindow, files bool) (*rfqHarness, *fakeNonOrderMessages,
	*fakeUnworkedRFQs, *fakeRFQIntakeAttachments,
) {
	h, messages, rfqs := newNonOrderHarness(domain.RFQMessageGreeting)
	h.rfqs.rfqRow = &domain.RFQ{ID: testRFQID, AccountID: testAccountID, BranchID: testBranchID,
		ChannelID: testChannelID, Status: domain.RFQStatusReceived}
	attachments := &fakeRFQIntakeAttachments{files: files}
	h.service.WithIntakeWindows(&fakeRFQIntakeWindows{window: window}, attachments)
	return h, messages, rfqs, attachments
}

// A window that gathered only a greeting is a message for the seller, not a failed order.
func TestFoldAttachmentsIntoQuote_FilesAGreetingOnlyWindowAsANonOrder(t *testing.T) {
	t.Parallel()
	h, messages, rfqs, attachments := intakeFoldHarness(&domain.IntakeWindow{RFQID: testRFQID}, false)

	outcome, err := h.service.FoldAttachmentsIntoQuote(context.Background(), rfqTenant(), testRFQID,
		[]domain.Content{domain.TextContent("Hola, buenas tardes")}, "Hola, buenas tardes")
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
				testRFQID, []domain.Content{domain.TextContent("Hola")}, "Hola")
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
