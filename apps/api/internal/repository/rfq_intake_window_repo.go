package repository

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/santialemarino/coti/apps/api/internal/domain"
)

const intakeWindowColumns = `w.account_id, w.branch_id, w.rfq_id, w.channel_id, w.sender_id,
	w.opened_at, w.closes_at, w.appended_at, w.appended_item_ids,
	w.applied_attachment_ids, w.appended_quantity_changes, w.seller_split`

// RFQIntakeWindowRepository owns the windows in which a WhatsApp sender's messages join one order.
type RFQIntakeWindowRepository struct{}

// NewRFQIntakeWindowRepository builds an RFQIntakeWindowRepository.
func NewRFQIntakeWindowRepository() *RFQIntakeWindowRepository {
	return &RFQIntakeWindowRepository{}
}

// Get returns the window an order was opened with, or nil when it was not opened by one.
func (r *RFQIntakeWindowRepository) Get(ctx context.Context, q Querier, accountID,
	rfqID uuid.UUID,
) (*domain.IntakeWindow, error) {
	return scanIntakeWindow(q.QueryRow(ctx, `SELECT `+intakeWindowColumns+`
		 FROM rfq_intake_window w WHERE w.account_id = $1 AND w.rfq_id = $2`, accountID, rfqID))
}

// GetForUpdate is Get, locking the window until the transaction ends, so no message joins the
// order while it is filed or split.
func (r *RFQIntakeWindowRepository) GetForUpdate(ctx context.Context, q Querier, accountID,
	rfqID uuid.UUID,
) (*domain.IntakeWindow, error) {
	return scanIntakeWindow(q.QueryRow(ctx, `SELECT `+intakeWindowColumns+`
		 FROM rfq_intake_window w WHERE w.account_id = $1 AND w.rfq_id = $2 FOR UPDATE`, accountID, rfqID))
}

// FindOpen returns the sender's window on the channel that is still open at now, or nil.
func (r *RFQIntakeWindowRepository) FindOpen(ctx context.Context, q Querier, accountID,
	branchID, channelID uuid.UUID, senderID string, now time.Time,
) (*domain.IntakeWindow, error) {
	return scanIntakeWindow(q.QueryRow(ctx, `SELECT `+intakeWindowColumns+`
		 FROM rfq_intake_window w
		 WHERE w.account_id = $1 AND w.branch_id = $2 AND w.channel_id = $3 AND w.sender_id = $4
		   AND w.closes_at > $5
		 ORDER BY w.opened_at DESC LIMIT 1`, accountID, branchID, channelID, senderID, now))
}

// FindAppendable returns the sender's latest window on the channel, opened since since, when its
// order nobody has quoted yet: still being read, or a draft not put away. It returns nil otherwise,
// including when the latest order already moved on, so a message never reaches an older one.
func (r *RFQIntakeWindowRepository) FindAppendable(ctx context.Context, q Querier, accountID,
	branchID, channelID uuid.UUID, senderID string, since time.Time,
) (*domain.IntakeWindow, error) {
	return scanIntakeWindow(q.QueryRow(ctx, `WITH latest AS (
		   SELECT * FROM rfq_intake_window
		    WHERE account_id = $1 AND branch_id = $2 AND channel_id = $3 AND sender_id = $4
		    ORDER BY opened_at DESC LIMIT 1)
		 SELECT `+intakeWindowColumns+`
		 FROM latest w
		 JOIN rfq ON rfq.account_id = w.account_id AND rfq.id = w.rfq_id
		 LEFT JOIN quote ON quote.account_id = w.account_id AND quote.rfq_id = w.rfq_id
		 WHERE w.opened_at >= $5 AND rfq.archived_at IS NULL
		   AND ((quote.id IS NULL AND rfq.status = 'RECEIVED')
		     OR (quote.current_status = 'DRAFT' AND quote.archived_at IS NULL))`,
		accountID, branchID, channelID, senderID, since))
}

// Appendable reports whether rfqID can still take a reply: not archived, and either unread with no
// quote or holding an unarchived DRAFT. It locks the quote, then the order, so neither can be sent or
// archived before the caller's transaction ends, and two replies to one order take turns.
func (r *RFQIntakeWindowRepository) Appendable(ctx context.Context, q Querier, accountID,
	rfqID uuid.UUID,
) (bool, error) {
	var quoted, draft bool
	err := q.QueryRow(ctx, `SELECT current_status = 'DRAFT' AND archived_at IS NULL FROM quote
		WHERE account_id = $1 AND rfq_id = $2 FOR SHARE`, accountID, rfqID).Scan(&draft)
	if err == nil {
		quoted = true
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return false, err
	}
	var open, received bool
	err = q.QueryRow(ctx, `SELECT archived_at IS NULL, status = 'RECEIVED' FROM rfq
		WHERE account_id = $1 AND id = $2 FOR NO KEY UPDATE`, accountID, rfqID).Scan(&open, &received)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return open && ((!quoted && received) || draft), nil
}

// MarkAppended records that later material joined rfqID at at, in its window, opening one for an order
// that never had one. As with Reopen, only a drafted order is marked, and the earliest mark is kept.
func (r *RFQIntakeWindowRepository) MarkAppended(ctx context.Context, q Querier,
	in domain.NewIntakeWindow,
) error {
	_, err := q.Exec(ctx, `INSERT INTO rfq_intake_window
		 (account_id, rfq_id, branch_id, channel_id, sender_id, opened_at, closes_at, appended_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7,
		         CASE WHEN EXISTS (SELECT 1 FROM quote WHERE quote.account_id = $1 AND quote.rfq_id = $2)
		              THEN now() END)
		 ON CONFLICT (account_id, rfq_id) DO UPDATE
		 SET opened_at = EXCLUDED.opened_at, closes_at = EXCLUDED.closes_at,
		     appended_at = CASE WHEN EXISTS (SELECT 1 FROM quote
		                                      WHERE quote.account_id = $1 AND quote.rfq_id = $2)
		                        THEN COALESCE(rfq_intake_window.appended_at, now())
		                        ELSE rfq_intake_window.appended_at END`,
		in.AccountID, in.RFQID, in.BranchID, in.ChannelID, in.SenderID, in.OpenedAt, in.ClosesAt)
	return err
}

// Open records the window a new order was opened with.
func (r *RFQIntakeWindowRepository) Open(ctx context.Context, q Querier,
	in domain.NewIntakeWindow,
) error {
	_, err := q.Exec(ctx, `INSERT INTO rfq_intake_window
		 (account_id, rfq_id, branch_id, channel_id, sender_id, opened_at, closes_at, seller_split)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		in.AccountID, in.RFQID, in.BranchID, in.ChannelID, in.SenderID, in.OpenedAt, in.ClosesAt, in.SellerSplit)
	return err
}

// Extend moves an open window's close to closesAt.
func (r *RFQIntakeWindowRepository) Extend(ctx context.Context, q Querier, accountID,
	rfqID uuid.UUID, closesAt time.Time,
) error {
	return requireOneRow(q.Exec(ctx, `UPDATE rfq_intake_window SET closes_at = $3
		 WHERE account_id = $1 AND rfq_id = $2`, accountID, rfqID, closesAt))
}

// Reopen opens a closed window again for a later message. When the order already has its draft it
// is marked appended from the transaction's start, the moment the rows it adds are created at; an
// earlier mark is kept, so a split takes everything since the first. An order not drafted yet is
// still read whole, so it is not marked.
func (r *RFQIntakeWindowRepository) Reopen(ctx context.Context, q Querier, accountID,
	rfqID uuid.UUID, openedAt, closesAt time.Time,
) error {
	return requireOneRow(q.Exec(ctx, `UPDATE rfq_intake_window w
		 SET opened_at = $3, closes_at = $4,
		     appended_at = CASE WHEN EXISTS (SELECT 1 FROM quote
		                                      WHERE quote.account_id = $1 AND quote.rfq_id = $2)
		                        THEN COALESCE(w.appended_at, now()) ELSE w.appended_at END
		 WHERE w.account_id = $1 AND w.rfq_id = $2`, accountID, rfqID, openedAt, closesAt))
}

// AddAppendedItems records draft lines a later message added to an appended order.
func (r *RFQIntakeWindowRepository) AddAppendedItems(ctx context.Context, q Querier, accountID,
	rfqID uuid.UUID, itemIDs []uuid.UUID,
) error {
	_, err := q.Exec(ctx, `UPDATE rfq_intake_window
		 SET appended_item_ids = appended_item_ids || $3::uuid[]
		 WHERE account_id = $1 AND rfq_id = $2 AND appended_at IS NOT NULL`, accountID, rfqID, itemIDs)
	return err
}

// SaveMaterialProgress records applied source files and reversible quantity changes under the window lock.
func (r *RFQIntakeWindowRepository) SaveMaterialProgress(ctx context.Context, q Querier, accountID,
	rfqID uuid.UUID, attachmentIDs []uuid.UUID, changes []domain.IntakeQuantityChange,
) error {
	if attachmentIDs == nil {
		attachmentIDs = []uuid.UUID{}
	}
	if changes == nil {
		changes = []domain.IntakeQuantityChange{}
	}
	payload, err := json.Marshal(changes)
	if err != nil {
		return err
	}
	return requireOneRow(q.Exec(ctx, `UPDATE rfq_intake_window
		SET applied_attachment_ids = $3, appended_quantity_changes = $4::jsonb
		WHERE account_id = $1 AND rfq_id = $2`, accountID, rfqID, attachmentIDs, payload))
}

// ClearAppended forgets that an order was appended to, once what arrived later was split out.
func (r *RFQIntakeWindowRepository) ClearAppended(ctx context.Context, q Querier, accountID,
	rfqID uuid.UUID,
) error {
	return requireOneRow(q.Exec(ctx, `UPDATE rfq_intake_window
		 SET appended_at = NULL, appended_item_ids = '{}', appended_quantity_changes = '[]'
		 WHERE account_id = $1 AND rfq_id = $2`, accountID, rfqID))
}

func requireOneRow(tag pgconn.CommandTag, err error) error {
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func scanIntakeWindow(row pgx.Row) (*domain.IntakeWindow, error) {
	var w domain.IntakeWindow
	err := row.Scan(&w.AccountID, &w.BranchID, &w.RFQID, &w.ChannelID, &w.SenderID, &w.OpenedAt,
		&w.ClosesAt, &w.AppendedAt, &w.AppendedItemIDs, &w.AppliedAttachmentIDs, &w.AppendedQuantityChanges, &w.SellerSplit)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &w, nil
}
