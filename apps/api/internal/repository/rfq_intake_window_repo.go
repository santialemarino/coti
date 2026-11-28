package repository

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/santialemarino/coti/apps/api/internal/domain"
)

const intakeWindowColumns = `w.account_id, w.branch_id, w.rfq_id, w.channel_id, w.sender_id,
	w.opened_at, w.closes_at, w.appended_at, w.appended_item_ids`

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

// Open records the window a new order was opened with.
func (r *RFQIntakeWindowRepository) Open(ctx context.Context, q Querier,
	in domain.NewIntakeWindow,
) error {
	_, err := q.Exec(ctx, `INSERT INTO rfq_intake_window
		 (account_id, rfq_id, branch_id, channel_id, sender_id, opened_at, closes_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		in.AccountID, in.RFQID, in.BranchID, in.ChannelID, in.SenderID, in.OpenedAt, in.ClosesAt)
	return err
}

// Extend moves an open window's close to closesAt.
func (r *RFQIntakeWindowRepository) Extend(ctx context.Context, q Querier, accountID,
	rfqID uuid.UUID, closesAt time.Time,
) error {
	return requireOneRow(q.Exec(ctx, `UPDATE rfq_intake_window SET closes_at = $3
		 WHERE account_id = $1 AND rfq_id = $2`, accountID, rfqID, closesAt))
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
		&w.ClosesAt, &w.AppendedAt, &w.AppendedItemIDs)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &w, nil
}
