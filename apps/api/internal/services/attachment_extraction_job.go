package services

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/santialemarino/coti/apps/api/internal/config"
	"github.com/santialemarino/coti/apps/api/internal/domain"
	"github.com/santialemarino/coti/apps/api/internal/repository"
)

// claimableAttachmentRepository is the attachment surface the sweep needs.
type claimableAttachmentRepository interface {
	ClaimPendingByRFQ(ctx context.Context, q repository.Querier, rfqLimit int,
		reclaimAfter time.Duration, now time.Time) ([]domain.ClaimedAttachment, error)
	ListReadByRFQIDs(ctx context.Context, q repository.Querier,
		rfqIDs, accountIDs []uuid.UUID) (map[uuid.UUID][]domain.RFQAttachment, error)
	ReleaseClaims(ctx context.Context, q repository.Querier, attachments []domain.ClaimedAttachment,
		claimedAt time.Time) error
	MarkProcessed(ctx context.Context, q repository.Querier, accountID, attachmentID uuid.UUID,
		extractedText *string, status domain.AttachmentProcessingStatus, processedAt time.Time) error
}

// StoredAttachmentReader turns one stored file into the block a model reads and the text the
// attachment row keeps.
type StoredAttachmentReader interface {
	ReadStoredAttachment(ctx context.Context,
		attachment domain.ClaimedAttachment) (domain.Content, string, error)
}

// attachmentFolder runs the RFQ pipeline over the material an order's files carried and decides,
// against the quote's own state, whether any of it may be written.
type attachmentFolder interface {
	FoldAttachmentsIntoQuote(ctx context.Context, tenant domain.Tenant, rfqID uuid.UUID,
		blocks []domain.Content, extractedText string, earlier int) (domain.AttachmentFoldOutcome, error)
}

type attachmentBatchFolder interface {
	FoldAttachmentBatch(context.Context, domain.Tenant, uuid.UUID, []domain.Content, string, int, []uuid.UUID) (domain.AttachmentFoldOutcome, error)
}

/*
 * AttachmentExtractionJob drains the attachments waiting to be read. Until it existed, an
 * attachment uploaded against an order was stored and never opened: the row sat at PENDING and
 * nothing in the product ever moved it, so a seller who added a voice note to an order got a file
 * and silence.
 *
 * Its unit is the order, not the file. An order regularly arrives as a photo and a recording
 * explaining it, and reading those as two orders would extract twice over half the material each
 * time. So a firing takes whole orders, reads everything each one carries, and extracts once.
 */
type AttachmentExtractionJob struct {
	attachments claimableAttachmentRepository
	reader      StoredAttachmentReader
	folder      attachmentFolder
	cfg         config.AttachmentConfig
	hold        attachmentHold
	intake      intakeCloser
	now         func() time.Time
	log         *slog.Logger
}

// attachmentHold names the orders still taking material, such as one whose sender may still be
// sending the rest of a list, so the sweep waits for them instead of extracting over half.
type attachmentHold interface {
	Held(ctx context.Context, q repository.Querier, rfqIDs []uuid.UUID) (map[uuid.UUID]bool, error)
}

// WithHold returns a gathering order's claims so its messages can be read together after it closes.
func (j *AttachmentExtractionJob) WithHold(hold attachmentHold) *AttachmentExtractionJob {
	j.hold = hold
	return j
}

// intakeCloser finds a closed window and sends the receipt for its gathered messages.
type intakeCloser interface {
	IntakeWindow(ctx context.Context, tenant domain.Tenant, rfqID uuid.UUID) (*domain.IntakeWindow, error)
	Acknowledge(ctx context.Context, window domain.IntakeWindow) error
}

// WithIntake enables the fixed receipt before attachment processing.
func (j *AttachmentExtractionJob) WithIntake(intake intakeCloser) *AttachmentExtractionJob {
	j.intake = intake
	return j
}

// NewAttachmentExtractionJob builds the pending-attachment sweep.
func NewAttachmentExtractionJob(attachments claimableAttachmentRepository,
	reader StoredAttachmentReader, folder attachmentFolder, cfg config.AttachmentConfig,
	log *slog.Logger) *AttachmentExtractionJob {
	return &AttachmentExtractionJob{attachments: attachments, reader: reader, folder: folder,
		cfg: cfg, now: time.Now, log: log}
}

// Name identifies the scheduled attachment sweep.
func (j *AttachmentExtractionJob) Name() string { return "attachment-extraction" }

// Run reads one bounded batch of orders and leaves anything it could not read closed as failed, so
// a file the engine cannot make sense of stops being retried forever while the order keeps its
// record.
func (j *AttachmentExtractionJob) Run(ctx context.Context,
	q repository.Querier) (domain.JobReport, error) {
	claimedAt := j.now()
	claimed, err := j.attachments.ClaimPendingByRFQ(ctx, q, j.cfg.ExtractionRFQBatchSize,
		j.cfg.ExtractionReclaimAfter, claimedAt)
	if err != nil {
		return domain.JobReport{}, err
	}

	report := domain.JobReport{Scanned: len(claimed)}
	orders, err := j.withoutHeld(ctx, q, groupByRFQ(claimed), claimedAt)
	if err != nil {
		return report, err
	}
	failedReceipts := j.acknowledgeWindows(ctx, orders)
	earlier := j.earlierReadings(ctx, q, orders)

	var failures error
	for _, order := range orders {
		changed, orderErr := j.processOrder(ctx, q, order, earlier[order[0].RFQID], failedReceipts[order[0].RFQID])
		report.Changed += changed
		if orderErr != nil {
			failures = errors.Join(failures, orderErr)
		}
	}
	return report, failures
}

func (j *AttachmentExtractionJob) acknowledgeWindows(ctx context.Context, orders [][]domain.ClaimedAttachment) map[uuid.UUID]*domain.IntakeWindow {
	if j.intake == nil {
		return nil
	}

	failed := make(map[uuid.UUID]*domain.IntakeWindow)
	for _, order := range orders {
		source := order[0]
		tenant := domain.Tenant{AccountID: source.AccountID, BranchID: source.BranchID}
		window, err := j.intake.IntakeWindow(ctx, tenant, source.RFQID)
		if err != nil {
			j.log.WarnContext(ctx, "intake window unavailable", slog.Any("error", err))
			continue
		}
		if window != nil {
			if err := j.intake.Acknowledge(ctx, *window); err != nil {
				j.log.WarnContext(ctx, "intake receipt not sent", slog.Any("error", err))
				failed[source.RFQID] = window
			}
		}
	}
	return failed
}

// withoutHeld drops the orders the hold says are still taking material.
func (j *AttachmentExtractionJob) withoutHeld(ctx context.Context, q repository.Querier,
	orders [][]domain.ClaimedAttachment, claimedAt time.Time) ([][]domain.ClaimedAttachment, error) {
	if j.hold == nil || len(orders) == 0 {
		return orders, nil
	}
	rfqIDs := make([]uuid.UUID, 0, len(orders))
	for _, order := range orders {
		rfqIDs = append(rfqIDs, order[0].RFQID)
	}
	held, err := j.hold.Held(ctx, q, rfqIDs)
	if err != nil {
		return nil, err
	}
	var waiting []domain.ClaimedAttachment
	for _, order := range orders {
		if held[order[0].RFQID] {
			waiting = append(waiting, order...)
		}
	}
	if len(waiting) > 0 {
		if err := j.attachments.ReleaseClaims(ctx, q, waiting, claimedAt); err != nil {
			return nil, err
		}
	}
	return slices.DeleteFunc(orders, func(order []domain.ClaimedAttachment) bool {
		return held[order[0].RFQID]
	}), nil
}

/*
 * earlierReadings loads what every order in the batch has already read, in one query rather than
 * one per order. An empty result is not fatal: an order is still extractable from what was just
 * read, and losing earlier context is better than dropping the batch.
 */
func (j *AttachmentExtractionJob) earlierReadings(ctx context.Context, q repository.Querier,
	orders [][]domain.ClaimedAttachment) map[uuid.UUID][]domain.RFQAttachment {
	rfqIDs := make([]uuid.UUID, 0, len(orders))
	accountIDs := make([]uuid.UUID, 0, len(orders))
	for _, order := range orders {
		rfqIDs = append(rfqIDs, order[0].RFQID)
		accountIDs = append(accountIDs, order[0].AccountID)
	}
	earlier, err := j.attachments.ListReadByRFQIDs(ctx, q, rfqIDs, accountIDs)
	if err != nil {
		j.log.WarnContext(ctx, "earlier attachment readings unavailable", slog.Any("error", err))
		return nil
	}
	return earlier
}

/*
 * processOrder reads everything one order is holding and extracts over the lot. A file that could
 * not be read is closed out FAILED on its own — its bytes will not change, so requeueing it would
 * fail forever while hiding the order — and the rest of the order is extracted anyway.
 *
 * An extraction that fails is the opposite case and is left claimed rather than closed: the model
 * may simply have been unreachable, and letting the claim expire is what puts the order back in
 * the queue for a later firing.
 */
func (j *AttachmentExtractionJob) processOrder(ctx context.Context, q repository.Querier,
	order []domain.ClaimedAttachment, earlier []domain.RFQAttachment, retryReceipt *domain.IntakeWindow) (int, error) {
	tenant := domain.Tenant{AccountID: order[0].AccountID, BranchID: order[0].BranchID}
	ctx = domain.WithAIRFQ(domain.WithAIAccount(ctx, tenant), order[0].RFQID)

	var changed int
	var failures error
	read := make([]readAttachment, 0, len(order))
	for _, attachment := range order {
		block, text, readErr := j.reader.ReadStoredAttachment(ctx, attachment)
		// A provider outage is not the file's fault: the whole order stays claimed, and the claim
		// expiring puts it back in the queue rather than closing a readable file out as failed.
		if errors.Is(readErr, domain.ErrMediaUnavailable) {
			return changed, errors.Join(failures, fmt.Errorf("read rfq %s: %w",
				attachment.RFQID, readErr))
		}
		if readErr != nil {
			j.log.WarnContext(ctx, "attachment could not be read",
				slog.String("attachment_id", attachment.ID.String()),
				slog.String("rfq_id", attachment.RFQID.String()), slog.Any("error", readErr))
			if err := j.closeOut(ctx, q, attachment, nil,
				domain.AttachmentProcessingFailed); err != nil {
				failures = errors.Join(failures, err)
				continue
			}
			changed++
			continue
		}
		read = append(read, readAttachment{attachment: attachment, block: block, text: text})
	}

	blocks, extracted, previous := orderMaterial(read, earlier)
	// A non-order fold removes its source, so retry while the receipt can still be claimed.
	if retryReceipt != nil {
		if err := j.intake.Acknowledge(ctx, *retryReceipt); err != nil {
			j.log.WarnContext(ctx, "intake receipt retry not sent", slog.Any("error", err))
		}
	}
	var outcome domain.AttachmentFoldOutcome
	var foldErr error
	if folder, ok := j.folder.(attachmentBatchFolder); ok {
		ids := make([]uuid.UUID, 0, len(read))
		for _, item := range read {
			ids = append(ids, item.attachment.ID)
		}
		outcome, foldErr = folder.FoldAttachmentBatch(ctx, tenant, order[0].RFQID, blocks, extracted, previous, ids)
	} else {
		outcome, foldErr = j.folder.FoldAttachmentsIntoQuote(ctx, tenant, order[0].RFQID, blocks, extracted, previous)
	}
	if foldErr != nil {
		return changed, errors.Join(failures, fmt.Errorf("extract rfq %s: %w", order[0].RFQID,
			foldErr))
	}
	j.log.InfoContext(ctx, "order attachments read", slog.String("rfq_id", order[0].RFQID.String()),
		slog.Int("attachments", len(order)), slog.String("outcome", string(outcome)))

	for _, item := range read {
		var text *string
		if item.text != "" {
			text = &item.text
		}
		if err := j.closeOut(ctx, q, item.attachment, text,
			domain.AttachmentProcessingDone); err != nil {
			failures = errors.Join(failures, err)
			continue
		}
		changed++
	}
	return changed, failures
}

/*
 * orderMaterial assembles what the model reads: what the order's already-processed files carried,
 * then the files just read, and how many blocks the first part holds. An order with no draft yet is
 * read whole; one that already has a draft is read for its new part only, so the count lets the
 * fold tell the two apart.
 *
 * Only stored text is reused — a recording is never transcribed twice — so an earlier image or PDF
 * contributes nothing here. That is a known gap rather than an oversight: re-reading those means
 * downloading them again on every later attachment.
 *
 * Earlier readings are context for something new, never input on their own: with nothing newly
 * read there is nothing to interpret, and extracting over the old material alone would pay for a
 * model call that can only reproduce the draft the order already has.
 */
func orderMaterial(read []readAttachment,
	earlier []domain.RFQAttachment) ([]domain.Content, string, int) {
	if len(read) == 0 {
		return nil, "", 0
	}
	blocks := make([]domain.Content, 0, len(read)+len(earlier))
	texts := make([]string, 0, len(read)+len(earlier))

	claimedNow := make(map[uuid.UUID]bool, len(read))
	for _, item := range read {
		claimedNow[item.attachment.ID] = true
	}
	for _, previous := range earlier {
		// A row claimed by this run is in both lists, and its fresh reading is the one to use.
		if claimedNow[previous.ID] || previous.ExtractedText == nil {
			continue
		}
		blocks = append(blocks, domain.TextContent(*previous.ExtractedText))
		texts = append(texts, *previous.ExtractedText)
	}

	previous := len(blocks)
	for _, item := range read {
		blocks = append(blocks, item.block)
		if item.text != "" {
			texts = append(texts, item.text)
		}
	}
	return blocks, strings.Join(texts, "\n\n"), previous
}

// closeOut records how far one attachment got.
func (j *AttachmentExtractionJob) closeOut(ctx context.Context, q repository.Querier,
	attachment domain.ClaimedAttachment, text *string,
	status domain.AttachmentProcessingStatus) error {
	if err := j.attachments.MarkProcessed(ctx, q, attachment.AccountID, attachment.ID, text,
		status, j.now()); err != nil {
		return fmt.Errorf("close out attachment %s: %w", attachment.ID, err)
	}
	return nil
}

// readAttachment is one attachment the sweep managed to read, with what it yielded.
type readAttachment struct {
	attachment domain.ClaimedAttachment
	block      domain.Content
	text       string
}

// groupByRFQ collects the claimed attachments into the orders they belong to, keeping the order
// the claim returned them in so an order's material reaches the model oldest file first.
func groupByRFQ(claimed []domain.ClaimedAttachment) [][]domain.ClaimedAttachment {
	orders := make([][]domain.ClaimedAttachment, 0)
	at := make(map[uuid.UUID]int, len(claimed))
	for _, attachment := range claimed {
		index, seen := at[attachment.RFQID]
		if !seen {
			at[attachment.RFQID] = len(orders)
			orders = append(orders, []domain.ClaimedAttachment{attachment})
			continue
		}
		orders[index] = append(orders[index], attachment)
	}
	return orders
}

var _ Job = (*AttachmentExtractionJob)(nil)
