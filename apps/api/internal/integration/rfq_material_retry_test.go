//go:build integration

package integration

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/url"
	"strings"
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

type retryMaterialExtractor struct {
	stagedExtractor
	calls int
}

func (s *retryMaterialExtractor) ExtractFromContent(ctx context.Context, _ []domain.Content, _ []domain.RFQInterpretationExample) (*domain.RFQExtraction, error) {
	s.calls++
	return s.Extract(ctx, "")
}

type failingMaterialCloseout struct {
	*repository.RFQAttachmentRepository
	fail bool
}

func (s *failingMaterialCloseout) MarkProcessed(ctx context.Context, q repository.Querier, accountID, attachmentID uuid.UUID,
	text *string, status domain.AttachmentProcessingStatus, at time.Time) error {
	if s.fail {
		s.fail = false
		return errors.New("staged attachment closeout failure")
	}
	return s.RFQAttachmentRepository.MarkProcessed(ctx, q, accountID, attachmentID, text, status, at)
}

func TestRFQMaterialRetry_CommittedQuantitiesSurviveWorkerCloseoutFailure(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	account, branch := e.seedAccount(t, "Worker material retry")
	channel := e.seedIntakeChannel(t, account, branch)
	product := e.seedProduct(t, account, "Hidrofugo 20 kg", "HID-20")
	e.stock(t, account, branch, product)
	e.embedOn(t, product, 0, 1)
	rfqID := uuid.New()
	if _, err := repository.NewRFQRepository().Create(ctx, e.db.CrossAccount(), account, domain.NewRFQ{ID: &rfqID, BranchID: branch, ChannelID: channel, Status: domain.RFQStatusReceived}); err != nil {
		t.Fatal(err)
	}
	e.dropDraft(t, rfqID)
	t.Cleanup(func() {
		e.mustCleanup(t, `DELETE FROM rfq_intake_window WHERE account_id=$1`, account)
		e.mustCleanup(t, `DELETE FROM rfq_attachment WHERE account_id=$1`, account)
	})
	windows := repository.NewRFQIntakeWindowRepository()
	at := time.Now().Add(-time.Minute)
	if err := windows.Open(ctx, e.db.CrossAccount(), domain.NewIntakeWindow{AccountID: account, BranchID: branch, RFQID: rfqID, ChannelID: channel, SenderID: conversationSender, OpenedAt: at, ClosesAt: at}); err != nil {
		t.Fatal(err)
	}
	baseURL, _ := url.Parse("https://files.test")
	objects, err := storage.NewLocalStorage(t.TempDir(), baseURL, storage.NewURLSigner([]byte("material-worker-test-secret-at-least-32-chars"), nil))
	if err != nil {
		t.Fatal(err)
	}
	attachments := &failingMaterialCloseout{RFQAttachmentRepository: repository.NewRFQAttachmentRepository(), fail: true}
	texts := []string{"2 baldes de hidrofugo de 20 kg", "Agregá otros 2 baldes de hidrofugo de 20 kg"}
	unit := "balde"
	line := func(index int) domain.ExtractedRFQLine {
		return domain.ExtractedRFQLine{RequestedDescription: texts[index], Quantity: decimal.NewFromInt(2), Unit: &unit, Source: domain.QuantitySourceExplicit, QuantityRationale: "Explicit quantity"}
	}
	extractor := &retryMaterialExtractor{stagedExtractor: stagedExtractor{kind: domain.RFQMessageOrder, lines: []domain.ExtractedRFQLine{line(0)}}}
	pipeline := e.pipeline(t, extractor, map[string]int{texts[0]: 0, texts[1]: 0}).WithIntakeWindows(windows, attachments, repository.NewInboundChannelMessageRepository(), nil)
	reader := services.NewRFQAttachmentService(e.db, attachments.RFQAttachmentRepository, objects, config.StorageConfig{}, nil).WithStoredReading(nil, 20000, 1000)
	job := services.NewAttachmentExtractionJob(attachments, reader, pipeline, config.AttachmentConfig{ExtractionRFQBatchSize: 100, ExtractionReclaimAfter: time.Minute}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	appendSource := func(index int) {
		t.Helper()
		id := uuid.New()
		key := id.String() + ".txt"
		if err := objects.Upload(ctx, key, "text/plain", strings.NewReader(texts[index])); err != nil {
			t.Fatal(err)
		}
		if err := attachments.CreateInboundBatch(ctx, e.db.CrossAccount(), account, branch, rfqID, []domain.NewRetainedAttachment{{ID: id, Type: domain.AttachmentTypeText, StorageKey: key, Status: domain.AttachmentProcessingPending}}); err != nil {
			t.Fatal(err)
		}
	}
	assertQuantity := func(want string) {
		t.Helper()
		var count int
		var quantity string
		if err := e.db.CrossAccount().QueryRow(ctx, `SELECT count(*),sum(i.quantity)::text FROM quote_item i JOIN quote_version v ON v.id=i.version_id JOIN quote q ON q.id=v.quote_id WHERE q.account_id=$1 AND q.rfq_id=$2`, account, rfqID).Scan(&count, &quantity); err != nil {
			t.Fatal(err)
		}
		if count != 1 || quantity != want {
			t.Fatalf("items/quantity=%d/%s, want 1/%s", count, quantity, want)
		}
	}
	for index, want := range []string{"2.00", "4.00"} {
		if index == 1 {
			at := time.Now().Add(-time.Second)
			if err := windows.Reopen(ctx, e.db.CrossAccount(), account, rfqID, at, at); err != nil {
				t.Fatal(err)
			}
			extractor.lines = []domain.ExtractedRFQLine{line(1)}
			attachments.fail = true
		}
		appendSource(index)
		if _, err := job.Run(ctx, e.db.CrossAccount()); err == nil {
			t.Fatal("want closeout failure after the quote write committed")
		}
		assertQuantity(want)
		if _, err := e.db.CrossAccount().Exec(ctx, `UPDATE rfq_attachment SET processing_started_at=now()-interval '2 minutes' WHERE account_id=$1 AND rfq_id=$2 AND processing_status='PROCESSING'`, account, rfqID); err != nil {
			t.Fatal(err)
		}
		if _, err := job.Run(ctx, e.db.CrossAccount()); err != nil {
			t.Fatal(err)
		}
		assertQuantity(want)
	}
	if extractor.calls != 2 {
		t.Fatalf("extractor calls=%d, want one per new source", extractor.calls)
	}
}
