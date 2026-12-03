package repository

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/santialemarino/coti/apps/api/internal/domain"
)

// WhatsAppOrderChoiceRepository persists the customer's pending order selection.
type WhatsAppOrderChoiceRepository struct{}

// NewWhatsAppOrderChoiceRepository builds a WhatsAppOrderChoiceRepository.
func NewWhatsAppOrderChoiceRepository() *WhatsAppOrderChoiceRepository {
	return &WhatsAppOrderChoiceRepository{}
}

const orderChoiceColumns = `choice.rfq_id, choice.quote_id, choice.quote_number,
	choice.other_live_quotes, choice.sender_id, choice.status, choice.prompt_sent_at, choice.expires_at,
	quote.current_status = 'ACCEPTED'
	FROM whatsapp_order_choice choice
	JOIN quote ON quote.account_id = choice.account_id AND quote.branch_id = choice.branch_id
	 AND quote.id = choice.quote_id`

// Get returns an order's selection, when one exists.
func (r *WhatsAppOrderChoiceRepository) Get(ctx context.Context, q Querier, tenant domain.Tenant, rfqID uuid.UUID) (*domain.WhatsAppOrderChoice, error) {
	return scanOrderChoice(q.QueryRow(ctx, `SELECT `+orderChoiceColumns+`
		WHERE choice.account_id = $1 AND choice.branch_id = $2 AND choice.rfq_id = $3`, tenant.AccountID, tenant.BranchID, rfqID))
}

// PendingPromptForQuote returns the most recent delivered question that is still awaiting a reply.
func (r *WhatsAppOrderChoiceRepository) PendingPromptForQuote(ctx context.Context, q Querier, tenant domain.Tenant, quoteID uuid.UUID, now time.Time) (*domain.WhatsAppOrderChoice, error) {
	return scanOrderChoice(q.QueryRow(ctx, `SELECT `+orderChoiceColumns+`
    WHERE choice.account_id = $1 AND choice.branch_id = $2 AND choice.quote_id = $3
      AND choice.status = 'WAITING' AND choice.prompt_sent_at IS NOT NULL AND choice.expires_at > $4
    ORDER BY choice.prompt_sent_at DESC, choice.rfq_id LIMIT 1`, tenant.AccountID, tenant.BranchID, quoteID, now))
}

// Pending locks the sender's unresolved choice inside the caller's intake transaction. A wait that
// expired at now first becomes a new order, so its material reaches the seller.
func (r *WhatsAppOrderChoiceRepository) Pending(ctx context.Context, q Querier, route domain.InboundChannelRoute, sender string, now time.Time) (*domain.WhatsAppOrderChoice, error) {
	if _, err := q.Exec(ctx, `WITH expired AS (
		  UPDATE whatsapp_order_choice SET status = 'NEW'
		  WHERE account_id = $1 AND branch_id = $2 AND channel_id = $3 AND sender_id = $4
		    AND status = 'WAITING' AND expires_at <= $5
		  RETURNING rfq_id)
		UPDATE rfq_intake_window w SET seller_split = FALSE FROM expired
		WHERE w.account_id = $1 AND w.branch_id = $2 AND w.rfq_id = expired.rfq_id`,
		route.AccountID, route.BranchID, route.ChannelID, sender, now); err != nil {
		return nil, err
	}
	return scanOrderChoice(q.QueryRow(ctx, `SELECT `+orderChoiceColumns+`
		WHERE choice.account_id = $1 AND choice.branch_id = $2 AND choice.channel_id = $3
		  AND choice.sender_id = $4 AND choice.status = 'WAITING'
		FOR UPDATE OF choice`, route.AccountID, route.BranchID, route.ChannelID, sender))
}

// LastInbound returns the sender's latest provider timestamp, excluding the retried event.
func (r *WhatsAppOrderChoiceRepository) LastInbound(ctx context.Context, q Querier, route domain.InboundChannelRoute, sender, externalID string) (*time.Time, error) {
	var latest *time.Time
	err := q.QueryRow(ctx, `SELECT max(provider_received_at) FROM inbound_channel_message
		WHERE account_id = $1 AND branch_id = $2 AND channel_id = $3 AND sender_id = $4 AND external_message_id <> $5`,
		route.AccountID, route.BranchID, route.ChannelID, sender, externalID).Scan(&latest)
	return latest, err
}

// Create opens one choice for material already retained on rfqID.
func (r *WhatsAppOrderChoiceRepository) Create(ctx context.Context, q Querier, route domain.InboundChannelRoute, in domain.WhatsAppOrderChoice) error {
	tag, err := q.Exec(ctx, `INSERT INTO whatsapp_order_choice(account_id, branch_id, channel_id, rfq_id, quote_id, quote_number, sender_id, status, other_live_quotes, expires_at)
		SELECT $1, $2, $3, $4, quote.id, quote.number, $6, $7::whatsapp_order_choice_status, $8, $9 FROM quote
		JOIN rfq ON rfq.account_id = quote.account_id AND rfq.branch_id = quote.branch_id AND rfq.id = $4
		JOIN channel ON channel.account_id = quote.account_id AND channel.branch_id = quote.branch_id AND channel.id = $3
		WHERE quote.account_id = $1 AND quote.branch_id = $2 AND quote.id = $5`, route.AccountID, route.BranchID, route.ChannelID, in.RFQID, in.QuoteID, in.SenderID, in.Status, in.OtherLiveQuotes, in.ExpiresAt)
	if err == nil && tag.RowsAffected() != 1 {
		return domain.ErrNotFound
	}
	return err
}

// Resolve releases a waiting order only after an explicit customer choice.
func (r *WhatsAppOrderChoiceRepository) Resolve(ctx context.Context, q Querier, tenant domain.Tenant, rfqID uuid.UUID, status string) error {
	tag, err := q.Exec(ctx, `UPDATE whatsapp_order_choice SET status = $4::whatsapp_order_choice_status
		WHERE account_id = $1 AND branch_id = $2 AND rfq_id = $3 AND status = 'WAITING'`, tenant.AccountID, tenant.BranchID, rfqID, status)
	if err == nil && tag.RowsAffected() != 1 {
		return domain.ErrConflict
	}
	if err == nil && status == "NEW" {
		_, err = q.Exec(ctx, `UPDATE rfq_intake_window SET seller_split = FALSE
			WHERE account_id = $1 AND branch_id = $2 AND rfq_id = $3`, tenant.AccountID, tenant.BranchID, rfqID)
	}
	return err
}

// MarkPromptSent records the completed delivery without releasing the material.
func (r *WhatsAppOrderChoiceRepository) MarkPromptSent(ctx context.Context, q Querier, tenant domain.Tenant, rfqID uuid.UUID) error {
	_, err := q.Exec(ctx, `UPDATE whatsapp_order_choice SET prompt_sent_at = now()
		WHERE account_id = $1 AND branch_id = $2 AND rfq_id = $3`, tenant.AccountID, tenant.BranchID, rfqID)
	return err
}

const waitingChoice = `choice.status = 'WAITING' AND choice.prompt_sent_at IS NOT NULL AND choice.expires_at > now()`

// RecordHeldMaterial raises a fresh unread signal for additional material in the waiting choice.
func (r *WhatsAppOrderChoiceRepository) RecordHeldMaterial(ctx context.Context, q Querier, tenant domain.Tenant, rfqID uuid.UUID) error {
	_, err := q.Exec(ctx, `UPDATE whatsapp_order_choice SET last_material_at = clock_timestamp()
		WHERE account_id = $1 AND branch_id = $2 AND rfq_id = $3 AND status = 'WAITING'`, tenant.AccountID, tenant.BranchID, rfqID)
	return err
}

// MarkHeldMaterialSeen records the timestamp the seller saw, leaving later arrivals unread.
func (r *WhatsAppOrderChoiceRepository) MarkHeldMaterialSeen(ctx context.Context, q Querier, tenant domain.Tenant, rfqID uuid.UUID, seenThrough time.Time) error {
	_, err := q.Exec(ctx, `UPDATE whatsapp_order_choice choice
		SET seller_seen_at = COALESCE(choice.last_material_at, choice.created_at)
		FROM quote qt
		WHERE qt.account_id = $1 AND qt.branch_id = $2 AND qt.rfq_id = $3
		  AND ($4::uuid IS NULL OR qt.seller_id = $4 OR qt.seller_id IS NULL)
		  AND choice.account_id = qt.account_id AND choice.branch_id = qt.branch_id AND choice.quote_id = qt.id
		  AND `+waitingChoice+`
		  AND COALESCE(choice.last_material_at, choice.created_at) <= $5
		  AND (choice.seller_seen_at IS NULL OR choice.seller_seen_at < COALESCE(choice.last_material_at, choice.created_at))`,
		tenant.AccountID, tenant.BranchID, rfqID, sellerParam(tenant), seenThrough)
	return err
}

// FlagIncoming makes newly retained information visible in the seller's follow-up queue.
func (r *WhatsAppOrderChoiceRepository) FlagIncoming(ctx context.Context, q Querier, tenant domain.Tenant, quoteID uuid.UUID) error {
	_, err := q.Exec(ctx, `UPDATE quote SET needs_followup = TRUE, followup_flagged_at = now()
		WHERE account_id = $1 AND branch_id = $2 AND id = $3`, tenant.AccountID, tenant.BranchID, quoteID)
	return err
}

// AttachToPrevious moves retained sources only after their conversation message was committed in this transaction.
func (r *WhatsAppOrderChoiceRepository) AttachToPrevious(ctx context.Context, q Querier, tenant domain.Tenant, rfqID, quoteID uuid.UUID) error {
	tag, err := q.Exec(ctx, `WITH target AS MATERIALIZED (
		SELECT quote.rfq_id FROM quote JOIN rfq source ON source.account_id = quote.account_id
		 AND source.branch_id = quote.branch_id AND source.id = $3
		WHERE quote.account_id = $1 AND quote.branch_id = $2 AND quote.id = $4
		 AND NOT EXISTS (SELECT 1 FROM quote built WHERE built.account_id = $1 AND built.rfq_id = $3)
	), files AS (
		UPDATE rfq_attachment a SET rfq_id = target.rfq_id FROM target
		WHERE a.account_id = $1 AND a.rfq_id = $3 RETURNING a.id
	), messages AS (
		UPDATE inbound_channel_message m SET rfq_id = target.rfq_id FROM target
		WHERE m.account_id = $1 AND m.branch_id = $2 AND m.rfq_id = $3 RETURNING m.id
	), windows AS (
		DELETE FROM rfq_intake_window WHERE account_id = $1 AND branch_id = $2 AND rfq_id = $3
		 AND EXISTS (SELECT 1 FROM target) RETURNING rfq_id
	), history AS (
		DELETE FROM rfq_status_change WHERE account_id = $1 AND rfq_id = $3
		 AND EXISTS (SELECT 1 FROM target) RETURNING id
	)
	DELETE FROM rfq WHERE account_id = $1 AND branch_id = $2 AND id = $3
	 AND EXISTS (SELECT 1 FROM target)
	 AND (SELECT count(*) FROM files) >= 0 AND (SELECT count(*) FROM messages) >= 0
	 AND (SELECT count(*) FROM windows) >= 0 AND (SELECT count(*) FROM history) >= 0`, tenant.AccountID, tenant.BranchID, rfqID, quoteID)
	if err == nil && tag.RowsAffected() != 1 {
		return domain.ErrConflict
	}
	return err
}

func scanOrderChoice(row pgx.Row) (*domain.WhatsAppOrderChoice, error) {
	var choice domain.WhatsAppOrderChoice
	err := row.Scan(&choice.RFQID, &choice.QuoteID, &choice.QuoteNumber, &choice.OtherLiveQuotes, &choice.SenderID, &choice.Status, &choice.PromptSentAt, &choice.ExpiresAt, &choice.QuoteAccepted)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &choice, err
}
