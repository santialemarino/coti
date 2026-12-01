package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/santialemarino/coti/apps/api/internal/domain"
)

const rfqAttachmentColumns = `id, account_id, rfq_id, type, file_url, extracted_text,
	processing_status, created_at, processed_at, original_filename`

// RFQAttachmentRepository owns persistence for the files an RFQ arrived with.
type RFQAttachmentRepository struct{}

// NewRFQAttachmentRepository builds an RFQAttachmentRepository.
func NewRFQAttachmentRepository() *RFQAttachmentRepository {
	return &RFQAttachmentRepository{}
}

// ListByRFQ returns one RFQ's attachments, oldest first. branchID scopes the parent RFQ, which
// row level security does not: it guards the account boundary and nothing inside it.
func (r *RFQAttachmentRepository) ListByRFQ(
	ctx context.Context, q Querier, accountID, branchID, rfqID uuid.UUID,
) ([]domain.RFQAttachment, error) {
	rows, err := q.Query(ctx,
		`SELECT a.id, a.account_id, a.rfq_id, a.type, a.file_url, a.extracted_text,
		        a.processing_status, a.created_at, a.processed_at, a.original_filename
		 FROM rfq_attachment a
		 JOIN rfq r ON r.id = a.rfq_id
		 WHERE a.account_id = $1 AND r.account_id = $1 AND r.branch_id = $2 AND a.rfq_id = $3
		 ORDER BY a.created_at, a.id`,
		accountID, branchID, rfqID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	attachments := make([]domain.RFQAttachment, 0)
	for rows.Next() {
		var a domain.RFQAttachment
		if err := rows.Scan(&a.ID, &a.AccountID, &a.RFQID, &a.Type, &a.StorageKey,
			&a.ExtractedText, &a.ProcessingStatus, &a.CreatedAt, &a.ProcessedAt, &a.OriginalFilename); err != nil {
			return nil, err
		}
		attachments = append(attachments, a)
	}
	return attachments, rows.Err()
}

// Create records a stored file against an RFQ. The RFQ id arrives from the request, and its
// foreign key would accept another account's or another branch's row, so the insert proves
// both before it writes. Returns domain.ErrNotFound when it cannot.
func (r *RFQAttachmentRepository) Create(
	ctx context.Context, q Querier, accountID, branchID uuid.UUID, in domain.NewRFQAttachment,
) (*domain.RFQAttachment, error) {
	return scanRFQAttachment(q.QueryRow(ctx,
		`INSERT INTO rfq_attachment (id, account_id, rfq_id, type, file_url, original_filename)
		 SELECT $1, $2, $3, $4, $5, $7
		 WHERE EXISTS (
		     SELECT 1 FROM rfq WHERE id = $3 AND account_id = $2 AND branch_id = $6
		 )
		 RETURNING `+rfqAttachmentColumns,
		in.ID, accountID, in.RFQID, in.Type, in.StorageKey, branchID, in.OriginalFilename))
}

// CreateInboundBatch records all original files of one incoming RFQ in the caller's transaction.
func (r *RFQAttachmentRepository) CreateInboundBatch(ctx context.Context, q Querier,
	accountID, branchID, rfqID uuid.UUID, attachments []domain.NewRetainedAttachment,
) error {
	if len(attachments) == 0 {
		return nil
	}
	data, err := json.Marshal(attachments)
	if err != nil {
		return err
	}
	tag, err := q.Exec(ctx,
		`INSERT INTO rfq_attachment
		    (id, account_id, rfq_id, type, file_url, original_filename,
		     processing_status, extracted_text, processed_at)
		 SELECT item.id, $1, $3, item.type::attachment_type, item.storage_key,
		        item.original_filename, item.status::attachment_processing_status,
		        item.extracted_text,
		        CASE WHEN item.status = 'PENDING' THEN NULL ELSE now() END
		 FROM jsonb_to_recordset($4::jsonb) AS item(
		      id uuid, type text, storage_key text, original_filename text,
		      status text, extracted_text text)
		 WHERE EXISTS (SELECT 1 FROM rfq WHERE id = $3 AND account_id = $1 AND branch_id = $2)`,
		accountID, branchID, rfqID, data)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != int64(len(attachments)) {
		return domain.ErrNotFound
	}
	return nil
}

/*
 * ClaimPendingByRFQ takes the attachments waiting to be read and marks them PROCESSING in the same
 * statement, so a row is never handed to two workers. It crosses every account by design: a sweep
 * runs as the owner. A claim expires after reclaimAfter, or a run killed mid-work would park its
 * rows at PROCESSING forever — the same leak it exists to drain.
 *
 * The limit counts ORDERS rather than attachments, and a whole order is claimed at once: an order
 * is extracted a single time over everything it arrived with, so claiming half of one would
 * extract over half its material and close the rest out as read. Every format is claimed — a
 * recording, a spreadsheet and a text file yield text of their own, an image and a PDF reach the
 * model as they are.
 *
 * The selection is a materialised CTE rather than `id IN (SELECT … LIMIT n)`, and that is
 * load-bearing: the planner reads the IN form as a semi-join whose inner side it may re-execute
 * per outer row, so the LIMIT stops bounding anything and one firing claims the whole queue.
 */
func (r *RFQAttachmentRepository) ClaimPendingByRFQ(
	ctx context.Context, q Querier, rfqLimit int, reclaimAfter time.Duration, now time.Time,
) ([]domain.ClaimedAttachment, error) {
	rows, err := q.Query(ctx,
		`WITH targets AS MATERIALIZED (
		        SELECT a.rfq_id
		          FROM rfq_attachment a
		         WHERE (a.processing_status = 'PENDING'
		            OR (a.processing_status = 'PROCESSING'
		                AND a.processing_started_at < $2::timestamptz - $3::interval))
		           AND NOT EXISTS (SELECT 1 FROM rfq_intake_window w
		                            WHERE w.account_id = a.account_id AND w.rfq_id = a.rfq_id
		                              AND w.closes_at > $2::timestamptz)
		           AND NOT EXISTS (SELECT 1 FROM whatsapp_order_choice choice
		                            WHERE choice.account_id = a.account_id AND choice.rfq_id = a.rfq_id
		                              AND choice.status = 'WAITING' AND choice.expires_at > $2::timestamptz)
		           AND NOT EXISTS (SELECT 1 FROM rfq_attachment active
		                            WHERE active.account_id = a.account_id AND active.rfq_id = a.rfq_id
		                              AND active.processing_status = 'PROCESSING'
		                              AND active.processing_started_at >= $2::timestamptz - $3::interval)
		         GROUP BY a.rfq_id
		         ORDER BY MIN(a.created_at), a.rfq_id
		         LIMIT $1),
		      claimed AS (
		        SELECT a.id
		          FROM rfq_attachment a
		          JOIN targets t ON t.rfq_id = a.rfq_id
		         WHERE a.processing_status = 'PENDING'
		            OR (a.processing_status = 'PROCESSING'
		                AND a.processing_started_at < $2::timestamptz - $3::interval)
		           FOR UPDATE OF a SKIP LOCKED)
		 UPDATE rfq_attachment
		    SET processing_status = 'PROCESSING', processing_started_at = $2
		   FROM claimed
		  WHERE rfq_attachment.id = claimed.id
		 RETURNING rfq_attachment.id, rfq_attachment.account_id, rfq_attachment.rfq_id,
		           rfq_attachment.type, COALESCE(rfq_attachment.file_url, ''),
		           rfq_attachment.created_at`,
		rfqLimit, now, reclaimAfter.String())
	if err != nil {
		return nil, err
	}

	claimed := make([]domain.ClaimedAttachment, 0)
	for rows.Next() {
		var a domain.ClaimedAttachment
		if err := rows.Scan(&a.ID, &a.AccountID, &a.RFQID, &a.Type, &a.StorageKey,
			&a.CreatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		claimed = append(claimed, a)
	}
	// Closed before the next query rather than deferred: both run on one connection, and pgx
	// refuses a second query while the first result set is still open.
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// RETURNING does not promise the order the rows were chosen in, and the material a model
	// reads is assembled in this order.
	sort.Slice(claimed, func(i, j int) bool {
		if !claimed[i].CreatedAt.Equal(claimed[j].CreatedAt) {
			return claimed[i].CreatedAt.Before(claimed[j].CreatedAt)
		}
		return claimed[i].ID.String() < claimed[j].ID.String()
	})
	return r.fillBranches(ctx, q, claimed)
}

/*
 * ListReadByRFQIDs returns, per order, the attachments that have already been read and yielded
 * text. The sweep needs it for the whole batch at once: a later file is extracted alongside what
 * the order's earlier ones yielded, and asking per order would be a query inside the batch loop.
 *
 * Orders are matched by the (rfq_id, account_id) pair, so an order can never pick up another
 * account's material — rfq_attachment.rfq_id references rfq(id) alone, and the sweep runs as the
 * owner where row level security refuses nothing.
 */
func (r *RFQAttachmentRepository) ListReadByRFQIDs(
	ctx context.Context, q Querier, rfqIDs, accountIDs []uuid.UUID,
) (map[uuid.UUID][]domain.RFQAttachment, error) {
	byRFQ := make(map[uuid.UUID][]domain.RFQAttachment, len(rfqIDs))
	if len(rfqIDs) == 0 {
		return byRFQ, nil
	}
	rows, err := q.Query(ctx,
		`SELECT a.id, a.account_id, a.rfq_id, a.type, a.file_url, a.extracted_text,
		        a.processing_status, a.created_at, a.processed_at, a.original_filename
		   FROM rfq_attachment a
		   JOIN unnest($1::uuid[], $2::uuid[]) AS wanted(rfq_id, account_id)
		     ON a.rfq_id = wanted.rfq_id AND a.account_id = wanted.account_id
		  WHERE a.processing_status = 'DONE'
		    AND a.extracted_text IS NOT NULL
		    AND a.extracted_text <> ''
		  ORDER BY a.created_at, a.id`,
		rfqIDs, accountIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var a domain.RFQAttachment
		if err := rows.Scan(&a.ID, &a.AccountID, &a.RFQID, &a.Type, &a.StorageKey,
			&a.ExtractedText, &a.ProcessingStatus, &a.CreatedAt, &a.ProcessedAt, &a.OriginalFilename); err != nil {
			return nil, err
		}
		byRFQ[a.RFQID] = append(byRFQ[a.RFQID], a)
	}
	return byRFQ, rows.Err()
}

/*
 * MarkPending hands an attachment back to the sweep, clearing both timestamps so the row reads as
 * one nothing has started on. The inline intake uses it when it runs out of budget: the file is
 * stored and perfectly readable, it just could not be interpreted inside a request.
 */
func (r *RFQAttachmentRepository) MarkPending(
	ctx context.Context, q Querier, accountID, attachmentID uuid.UUID,
) error {
	tag, err := q.Exec(ctx,
		`UPDATE rfq_attachment
		    SET processing_status = 'PENDING', processing_started_at = NULL, processed_at = NULL
		  WHERE account_id = $1 AND id = $2`,
		accountID, attachmentID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// ReleaseClaims returns only this run's held attachment claims to the pending queue.
func (r *RFQAttachmentRepository) ReleaseClaims(ctx context.Context, q Querier,
	attachments []domain.ClaimedAttachment, claimedAt time.Time,
) error {
	if len(attachments) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(attachments))
	accounts := make([]uuid.UUID, len(attachments))
	for i, attachment := range attachments {
		ids[i], accounts[i] = attachment.ID, attachment.AccountID
	}
	_, err := q.Exec(ctx, `UPDATE rfq_attachment attachment
		SET processing_status = 'PENDING', processing_started_at = NULL, processed_at = NULL
		FROM unnest($1::uuid[], $2::uuid[]) AS claimed(id, account_id)
		WHERE attachment.id = claimed.id AND attachment.account_id = claimed.account_id
		  AND attachment.processing_status = 'PROCESSING' AND attachment.processing_started_at = $3`,
		ids, accounts, claimedAt)
	return err
}

// MoveSince moves the attachments an order received from since on to the order toRFQID, handed
// back to the sweep so the new order reads them.
func (r *RFQAttachmentRepository) MoveSince(
	ctx context.Context, q Querier, accountID, fromRFQID, toRFQID uuid.UUID, since time.Time,
) error {
	_, err := q.Exec(ctx,
		`UPDATE rfq_attachment
		    SET rfq_id = $3,
		        processing_status = CASE WHEN processing_status = 'FAILED' THEN processing_status
		                                 ELSE 'PENDING' END,
		        processing_started_at = NULL,
		        processed_at = CASE WHEN processing_status = 'FAILED' THEN processed_at END
		  WHERE account_id = $1 AND rfq_id = $2 AND created_at >= $4`,
		accountID, fromRFQID, toRFQID, since)
	return err
}

// UnreadCounts returns how many of an order's attachments wait to be read and how many are being read.
func (r *RFQAttachmentRepository) UnreadCounts(
	ctx context.Context, q Querier, accountID, rfqID uuid.UUID,
) (pending, processing int, err error) {
	err = q.QueryRow(ctx,
		`SELECT count(*) FILTER (WHERE processing_status = 'PENDING'),
		        count(*) FILTER (WHERE processing_status = 'PROCESSING')
		   FROM rfq_attachment WHERE account_id = $1 AND rfq_id = $2`,
		accountID, rfqID).Scan(&pending, &processing)
	return pending, processing, err
}

// DeleteTextOnly removes an order's attachments when every one is a text, as when what a sender
// wrote turned out not to be an order. It reports false, and removes nothing, when any is a file.
func (r *RFQAttachmentRepository) DeleteTextOnly(
	ctx context.Context, q Querier, accountID, rfqID uuid.UUID,
) (bool, error) {
	var files bool
	if err := q.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM rfq_attachment
		                 WHERE account_id = $1 AND rfq_id = $2 AND type <> 'TEXT')`,
		accountID, rfqID).Scan(&files); err != nil || files {
		return false, err
	}
	_, err := q.Exec(ctx, `DELETE FROM rfq_attachment WHERE account_id = $1 AND rfq_id = $2`,
		accountID, rfqID)
	return err == nil, err
}

// MarkProcessed records what the multi-format engine read out of one attachment and closes it
// out. An empty text is stored as NULL: an image yields none, and the file is the record.
func (r *RFQAttachmentRepository) MarkProcessed(
	ctx context.Context, q Querier, accountID, attachmentID uuid.UUID, extractedText *string,
	status domain.AttachmentProcessingStatus, processedAt time.Time,
) error {
	tag, err := q.Exec(ctx,
		`UPDATE rfq_attachment
		    SET extracted_text = $3, processing_status = $4, processed_at = $5
		  WHERE account_id = $1 AND id = $2`,
		accountID, attachmentID, extractedText, status, processedAt)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *RFQAttachmentRepository) fillBranches(
	ctx context.Context, q Querier, claimed []domain.ClaimedAttachment,
) ([]domain.ClaimedAttachment, error) {
	if len(claimed) == 0 {
		return claimed, nil
	}
	rfqIDs := make([]uuid.UUID, 0, len(claimed))
	accountIDs := make([]uuid.UUID, 0, len(claimed))
	for _, a := range claimed {
		rfqIDs = append(rfqIDs, a.RFQID)
		accountIDs = append(accountIDs, a.AccountID)
	}
	rows, err := q.Query(ctx,
		`SELECT r.id, r.branch_id, r.channel_id
		   FROM rfq r
		   JOIN unnest($1::uuid[], $2::uuid[]) AS wanted(rfq_id, account_id)
		     ON r.id = wanted.rfq_id AND r.account_id = wanted.account_id`,
		rfqIDs, accountIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	type origin struct{ branchID, channelID uuid.UUID }
	origins := make(map[uuid.UUID]origin, len(claimed))
	for rows.Next() {
		var rfqID uuid.UUID
		var o origin
		if err := rows.Scan(&rfqID, &o.branchID, &o.channelID); err != nil {
			return nil, err
		}
		origins[rfqID] = o
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range claimed {
		o, ok := origins[claimed[i].RFQID]
		if !ok {
			return nil, fmt.Errorf("%w: attachment %s names an rfq its account does not own",
				domain.ErrNotFound, claimed[i].ID)
		}
		claimed[i].BranchID, claimed[i].ChannelID = o.branchID, o.channelID
	}
	return claimed, nil
}

// SetStoredFile records where a file a provider held now lives, and the kind its bytes turned out
// to be: a document a client sent can be a photo.
func (r *RFQAttachmentRepository) SetStoredFile(
	ctx context.Context, q Querier, accountID, attachmentID uuid.UUID, storageKey string,
	kind domain.AttachmentType,
) error {
	tag, err := q.Exec(ctx,
		`UPDATE rfq_attachment SET file_url = $3, type = $4
		  WHERE account_id = $1 AND id = $2`,
		accountID, attachmentID, storageKey, kind)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func scanRFQAttachment(row pgx.Row) (*domain.RFQAttachment, error) {
	var a domain.RFQAttachment
	err := row.Scan(&a.ID, &a.AccountID, &a.RFQID, &a.Type, &a.StorageKey, &a.ExtractedText,
		&a.ProcessingStatus, &a.CreatedAt, &a.ProcessedAt, &a.OriginalFilename)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}
