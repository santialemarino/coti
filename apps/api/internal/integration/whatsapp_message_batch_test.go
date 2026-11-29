//go:build integration

package integration

import (
	"context"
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

type messageBatchExtractor struct {
	t *testing.T
	stagedExtractor
}

func (s messageBatchExtractor) ExtractFromContent(ctx context.Context, blocks []domain.Content,
	_ []domain.RFQInterpretationExample,
) (*domain.RFQExtraction, error) {
	s.t.Helper()
	seen := map[string]bool{}
	for _, block := range blocks {
		seen[block.Text] = true
	}
	if len(blocks) != 3 {
		s.t.Fatalf("extraction received %d messages, want three", len(blocks))
	}
	for _, line := range s.lines {
		if !seen[line.RequestedDescription] {
			s.t.Fatalf("missing message %q", line.RequestedDescription)
		}
	}
	return s.Extract(ctx, "")
}

type extendingMessageHold struct {
	appendMessage func(context.Context, repository.Querier) error
	rfq           uuid.UUID
	extended      bool
}

func (h *extendingMessageHold) Held(ctx context.Context, q repository.Querier, _ []uuid.UUID) (map[uuid.UUID]bool, error) {
	if h.extended {
		return nil, nil
	}
	h.extended = true
	if err := h.appendMessage(ctx, q); err != nil {
		return nil, err
	}
	return map[uuid.UUID]bool{h.rfq: true}, nil
}

func TestWhatsAppMessageBatch_PreservesThreeProductsWhenAMessageArrivesAfterClaiming(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	account, branch := e.seedAccount(t, "Message batch race")
	channel := e.seedIntakeChannel(t, account, branch)
	rfqID := uuid.New()
	if _, err := repository.NewRFQRepository().Create(ctx, e.db.CrossAccount(), account, domain.NewRFQ{ID: &rfqID, BranchID: branch, ChannelID: channel, Status: domain.RFQStatusReceived}); err != nil {
		t.Fatal(err)
	}
	baseURL, _ := url.Parse("https://files.test")
	objects, err := storage.NewLocalStorage(t.TempDir(), baseURL, storage.NewURLSigner([]byte("message-batch-test-secret-at-least-32-chars"), nil))
	if err != nil {
		t.Fatal(err)
	}
	attachments := repository.NewRFQAttachmentRepository()
	texts := []string{"3 bolsas de cemento portland 50kg", "2 baldes de hidrofugo 20kg", "6 barras de hierro 8mm"}
	names := []string{"Cemento Portland 50kg", "Hidrofugo 20kg", "Hierro 8mm"}
	quantities := []int64{3, 2, 6}
	lines := make([]domain.ExtractedRFQLine, 3)
	axes := map[string]int{}
	for i, text := range texts {
		product := e.seedProduct(t, account, names[i], names[i])
		e.stock(t, account, branch, product)
		e.embedOn(t, product, i, 1)
		axes[text] = i
		lines[i] = domain.ExtractedRFQLine{RequestedDescription: text, Quantity: decimal.NewFromInt(quantities[i]), Source: domain.QuantitySourceExplicit, QuantityRationale: "Quantity from the message"}
	}
	e.dropDraft(t, rfqID)
	t.Cleanup(func() {
		e.mustCleanup(t, `DELETE FROM rfq_attachment WHERE account_id=$1 AND rfq_id=$2`, account, rfqID)
	})
	appendMessage := func(index int) func(context.Context, repository.Querier) error {
		return func(ctx context.Context, q repository.Querier) error {
			key := uuid.NewString() + ".txt"
			if err := objects.Upload(ctx, key, "text/plain", strings.NewReader(texts[index])); err != nil {
				return err
			}
			return attachments.CreateInboundBatch(ctx, q, account, branch, rfqID, []domain.NewRetainedAttachment{{ID: uuid.New(), Type: domain.AttachmentTypeText, StorageKey: key, Status: domain.AttachmentProcessingPending}})
		}
	}
	for i := 0; i < 2; i++ {
		if err := appendMessage(i)(ctx, e.db.CrossAccount()); err != nil {
			t.Fatal(err)
		}
	}
	extractor := messageBatchExtractor{t: t, stagedExtractor: stagedExtractor{kind: domain.RFQMessageOrder, lines: lines}}
	pipeline := e.pipeline(t, extractor, axes)
	reader := services.NewRFQAttachmentService(e.db, attachments, objects, config.StorageConfig{}, nil).WithStoredReading(nil, 20000, 1000)
	job := services.NewAttachmentExtractionJob(attachments, reader, pipeline, config.AttachmentConfig{ExtractionRFQBatchSize: 100, ExtractionReclaimAfter: time.Minute}, slog.New(slog.NewTextHandler(io.Discard, nil))).WithHold(&extendingMessageHold{rfq: rfqID, appendMessage: appendMessage(2)})
	if _, err := job.Run(ctx, e.db.CrossAccount()); err != nil {
		t.Fatal(err)
	}
	if _, err := job.Run(ctx, e.db.CrossAccount()); err != nil {
		t.Fatal(err)
	}
	if _, err := job.Run(ctx, e.db.CrossAccount()); err != nil {
		t.Fatal(err)
	}
	rows, err := e.db.CrossAccount().Query(ctx, `SELECT item.requested_description,item.quantity FROM quote_item item JOIN quote_version version ON version.account_id=item.account_id AND version.id=item.version_id JOIN quote ON quote.account_id=version.account_id AND quote.id=version.quote_id WHERE item.account_id=$1 AND quote.branch_id=$2 AND quote.rfq_id=$3`, account, branch, rfqID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	stored := map[string]string{}
	count := 0
	for rows.Next() {
		count++
		var text, quantity string
		if err := rows.Scan(&text, &quantity); err != nil {
			t.Fatal(err)
		}
		stored[text] = quantity
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(stored) != 3 || count != 3 {
		t.Fatalf("stored items=%v, want three distinct products", stored)
	}
	for i, line := range lines {
		if stored[line.RequestedDescription] != decimal.NewFromInt(quantities[i]).StringFixed(2) {
			t.Fatalf("stored quantities=%v", stored)
		}
	}
}
