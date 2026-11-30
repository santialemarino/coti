package repository

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/santialemarino/coti/apps/api/internal/domain"
)

const inboundChannelMessageColumns = `id, account_id, branch_id, channel_id, rfq_id,
	quote_message_id, kind, external_message_id, sender_id, sender_label, body, payload,
	provider_received_at, dismissed_at, created_at`

// InboundChannelMessageRepository owns provider-event persistence for inbound channel messages.
type InboundChannelMessageRepository struct{}

// NewInboundChannelMessageRepository builds an InboundChannelMessageRepository.
func NewInboundChannelMessageRepository() *InboundChannelMessageRepository {
	return &InboundChannelMessageRepository{}
}

// FindByExternalID finds the event already reserved for one branch and provider message.
func (r *InboundChannelMessageRepository) FindByExternalID(ctx context.Context, q Querier,
	accountID, branchID, channelID uuid.UUID, externalID string,
) (*domain.InboundChannelMessage, error) {
	message, err := scanInboundChannelMessage(q.QueryRow(ctx,
		`SELECT `+inboundChannelMessageColumns+`
		 FROM inbound_channel_message
		 WHERE account_id = $1 AND branch_id = $2 AND channel_id = $3 AND external_message_id = $4`,
		accountID, branchID, channelID, externalID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	return message, err
}

// Reserve creates an inbound event, or returns the one an earlier delivery of the same provider
// message reserved; a returned ID other than in.ID means this delivery is a retry.
func (r *InboundChannelMessageRepository) Reserve(ctx context.Context, q Querier, accountID,
	branchID, channelID uuid.UUID, in domain.NewInboundChannelMessage,
) (*domain.InboundChannelMessage, error) {
	return scanInboundChannelMessage(q.QueryRow(ctx,
		`INSERT INTO inbound_channel_message
			(id, account_id, branch_id, channel_id, rfq_id, quote_message_id, kind,
			 external_message_id, sender_id, sender_label, body, payload, provider_received_at,
			 dismissed_at, email_message_id, email_thread_id)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12::jsonb, $13,
			 CASE WHEN $14::boolean THEN now() END, $15, $16)
		 ON CONFLICT (channel_id, external_message_id) DO UPDATE
		 SET external_message_id = EXCLUDED.external_message_id
		 RETURNING `+inboundChannelMessageColumns,
		in.ID, accountID, branchID, channelID, in.RFQID, in.QuoteMessageID, in.Kind,
		in.ExternalMessageID, in.SenderID, in.SenderLabel, in.Body, in.Payload,
		in.ProviderReceivedAt, in.Dismissed, in.EmailMessageID, in.EmailThreadID))
}

// FindEmailThreadRFQ returns the order of an earlier email from sender that the reply answers on the
// channel, the one it opened or joined or whose quote conversation it continued: one whose Message-ID
// it names, the latest of them, or failing that the latest in its provider thread. It returns nil
// when the reply answers no known email.
func (r *InboundChannelMessageRepository) FindEmailThreadRFQ(ctx context.Context, q Querier,
	accountID, branchID, channelID uuid.UUID, sender, threadID string, referenced []string,
) (*uuid.UUID, error) {
	var rfqID uuid.UUID
	err := q.QueryRow(ctx,
		`SELECT COALESCE(message.rfq_id, quote.rfq_id) FROM inbound_channel_message message
		 LEFT JOIN quote_message ON quote_message.account_id = message.account_id
		   AND quote_message.id = message.quote_message_id
		 LEFT JOIN quote ON quote.account_id = message.account_id AND quote.branch_id = message.branch_id
		   AND quote.id = quote_message.quote_id
		 WHERE message.account_id = $1 AND message.branch_id = $2 AND message.channel_id = $3
		   AND COALESCE(message.rfq_id, quote.rfq_id) IS NOT NULL
		   AND $4 <> '' AND lower(message.sender_id) = lower($4)
		   AND (message.email_message_id = ANY($6) OR ($5 <> '' AND message.email_thread_id = $5))
		 ORDER BY COALESCE(message.email_message_id = ANY($6), FALSE) DESC, message.provider_received_at DESC,
		   message.id DESC
		 LIMIT 1`,
		accountID, branchID, channelID, sender, threadID, referenced).Scan(&rfqID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rfqID, nil
}

// EmailThreadNeedsRecovery reports whether a reply can still point to an unindexed earlier email.
func (r *InboundChannelMessageRepository) EmailThreadNeedsRecovery(ctx context.Context, q Querier,
	accountID, branchID, channelID uuid.UUID, sender string, referenced []string,
) (bool, error) {
	var needed bool
	err := q.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM inbound_channel_message
		WHERE account_id = $1 AND branch_id = $2 AND channel_id = $3 AND lower(sender_id) = lower($4)
		  AND email_thread_id IS NULL AND (rfq_id IS NOT NULL OR quote_message_id IS NOT NULL)
	) AND NOT EXISTS (
		SELECT 1 FROM inbound_channel_message
		WHERE account_id = $1 AND branch_id = $2 AND channel_id = $3 AND lower(sender_id) = lower($4)
		  AND email_message_id = ANY($5) AND (rfq_id IS NOT NULL OR quote_message_id IS NOT NULL)
	)`, accountID, branchID, channelID, sender, referenced).Scan(&needed)
	return needed, err
}

// RecoverEmailThread fills missing identifiers only for messages already recorded for this sender.
func (r *InboundChannelMessageRepository) RecoverEmailThread(ctx context.Context, q Querier,
	accountID, branchID, channelID uuid.UUID, sender, threadID string, messages []domain.EmailThreadMessage,
) error {
	ids, messageIDs := make([]string, 0, len(messages)), make([]string, 0, len(messages))
	for _, message := range messages {
		ids = append(ids, message.ExternalID)
		messageIDs = append(messageIDs, message.MessageID)
	}
	_, err := q.Exec(ctx, `UPDATE inbound_channel_message AS message
		SET email_thread_id = $5, email_message_id = COALESCE(message.email_message_id, NULLIF(keys.message_id, ''))
		FROM unnest($6::text[], $7::text[]) AS keys(external_id, message_id)
		WHERE message.account_id = $1 AND message.branch_id = $2 AND message.channel_id = $3
		  AND lower(message.sender_id) = lower($4) AND message.external_message_id = keys.external_id
		  AND message.email_thread_id IS NULL AND (message.rfq_id IS NOT NULL OR message.quote_message_id IS NOT NULL)`,
		accountID, branchID, channelID, sender, threadID, ids, messageIDs)
	return err
}

// EmailThreadStart returns the first mail from sender that rfqID began with, or nil when the order
// did not begin with one from that address.
func (r *InboundChannelMessageRepository) EmailThreadStart(ctx context.Context, q Querier,
	accountID, branchID, rfqID uuid.UUID, sender string,
) (*domain.EmailThreadStart, error) {
	var thread domain.EmailThreadStart
	err := q.QueryRow(ctx,
		`SELECT COALESCE(email_message_id, ''), COALESCE(payload->>'subject', ''), channel_id,
		        external_message_id FROM inbound_channel_message
		 WHERE account_id = $1 AND branch_id = $2 AND rfq_id = $3
		   AND (email_message_id IS NOT NULL OR (email_thread_id IS NULL AND payload->>'provider' = 'gmail'))
		   AND $4 <> '' AND lower(sender_id) = lower($4)
		 ORDER BY provider_received_at, id
		 LIMIT 1`,
		accountID, branchID, rfqID, sender).Scan(&thread.MessageID, &thread.Subject, &thread.ChannelID, &thread.ExternalID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &thread, nil
}

// ListOpenNonOrders lists a branch's messages that opened no order and no seller put away,
// newest first.
func (r *InboundChannelMessageRepository) ListOpenNonOrders(ctx context.Context, q Querier,
	accountID, branchID uuid.UUID, limit int,
) ([]domain.InboundChannelMessage, error) {
	rows, err := q.Query(ctx,
		`SELECT `+inboundChannelMessageColumns+`
		 FROM inbound_channel_message
		 WHERE account_id = $1 AND branch_id = $2 AND kind IS NOT NULL AND dismissed_at IS NULL
		 ORDER BY provider_received_at DESC, id
		 LIMIT $3`,
		accountID, branchID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	messages := []domain.InboundChannelMessage{}
	for rows.Next() {
		message, err := scanInboundChannelMessage(rows)
		if err != nil {
			return nil, err
		}
		messages = append(messages, *message)
	}
	return messages, rows.Err()
}

// DetachNonOrder turns the message reserved for rfqID into a non-order of kind, so the RFQ it was
// waiting on can be removed. It returns nil when no message names that RFQ.
func (r *InboundChannelMessageRepository) DetachNonOrder(ctx context.Context, q Querier,
	accountID, branchID, rfqID uuid.UUID, kind domain.InboundMessageKind,
) (*domain.InboundChannelMessage, error) {
	message, err := scanInboundChannelMessage(q.QueryRow(ctx,
		`UPDATE inbound_channel_message SET rfq_id = NULL, kind = $4
		 WHERE account_id = $1 AND branch_id = $2 AND rfq_id = $3
		 RETURNING `+inboundChannelMessageColumns,
		accountID, branchID, rfqID, kind))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return message, err
}

// ClaimNonOrder points one non-order message at rfqID, the order a seller opens from it. It
// returns ErrNotFound when the message is not a non-order of the branch.
func (r *InboundChannelMessageRepository) ClaimNonOrder(ctx context.Context, q Querier,
	accountID, branchID, id, rfqID uuid.UUID,
) (*domain.InboundChannelMessage, error) {
	message, err := scanInboundChannelMessage(q.QueryRow(ctx,
		`UPDATE inbound_channel_message SET rfq_id = $4, kind = NULL, dismissed_at = NULL
		 WHERE account_id = $1 AND branch_id = $2 AND id = $3 AND kind IS NOT NULL
		 RETURNING `+inboundChannelMessageColumns,
		accountID, branchID, id, rfqID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	return message, err
}

// Dismiss puts away one open non-order message.
func (r *InboundChannelMessageRepository) Dismiss(ctx context.Context, q Querier,
	accountID, branchID, id uuid.UUID,
) error {
	tag, err := q.Exec(ctx,
		`UPDATE inbound_channel_message SET dismissed_at = now()
		 WHERE account_id = $1 AND branch_id = $2 AND id = $3 AND kind IS NOT NULL
		   AND dismissed_at IS NULL`,
		accountID, branchID, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// MoveSince moves the messages an order received from since on to the order toRFQID and returns
// their text, oldest first.
func (r *InboundChannelMessageRepository) MoveSince(ctx context.Context, q Querier,
	accountID, branchID, fromRFQID, toRFQID uuid.UUID, since time.Time,
) ([]string, error) {
	rows, err := q.Query(ctx,
		`WITH moved AS (
		   UPDATE inbound_channel_message SET rfq_id = $4
		    WHERE account_id = $1 AND branch_id = $2 AND rfq_id = $3 AND created_at >= $5
		   RETURNING body, provider_received_at, id)
		 SELECT body FROM moved ORDER BY provider_received_at, id`,
		accountID, branchID, fromRFQID, toRFQID, since)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// FindSplitOrder returns the open order nearest in time that the same sender opened on the same
// channel within window of rfqID, or nil when there is none.
func (r *InboundChannelMessageRepository) FindSplitOrder(ctx context.Context, q Querier,
	accountID, branchID, rfqID uuid.UUID, window time.Duration,
) (*domain.SplitOrder, error) {
	var split domain.SplitOrder
	err := q.QueryRow(ctx,
		`SELECT other.id, other_quote.number, other.created_at
		 FROM inbound_channel_message message
		 JOIN rfq this ON this.account_id = message.account_id AND this.id = message.rfq_id
		 JOIN inbound_channel_message sibling ON sibling.account_id = message.account_id
		  AND sibling.branch_id = message.branch_id AND sibling.channel_id = message.channel_id
		  AND sibling.sender_id = message.sender_id AND sibling.rfq_id <> message.rfq_id
		 JOIN rfq other ON other.account_id = sibling.account_id AND other.branch_id = sibling.branch_id
		  AND other.id = sibling.rfq_id
		 LEFT JOIN quote other_quote ON other_quote.account_id = other.account_id
		  AND other_quote.rfq_id = other.id
		 WHERE message.account_id = $1 AND message.branch_id = $2 AND message.rfq_id = $3
		   AND message.sender_id <> '' AND other.archived_at IS NULL AND other_quote.archived_at IS NULL
		   AND abs(extract(epoch FROM other.created_at - this.created_at)) <= $4::double precision
		 ORDER BY abs(extract(epoch FROM other.created_at - this.created_at)), other.id
		 LIMIT 1`,
		accountID, branchID, rfqID, window.Seconds(),
	).Scan(&split.RFQID, &split.QuoteNumber, &split.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &split, nil
}

// FindSenderIDByRFQID returns the provider sender identifier retained for an inbound RFQ.
func (r *InboundChannelMessageRepository) FindSenderIDByRFQID(
	ctx context.Context, q Querier, accountID, branchID, rfqID uuid.UUID,
) (*string, error) {
	var senderID string
	err := q.QueryRow(ctx,
		`SELECT sender_id
		 FROM inbound_channel_message
		 WHERE account_id = $1 AND branch_id = $2 AND rfq_id = $3
		 ORDER BY provider_received_at DESC, created_at DESC
		 LIMIT 1`,
		accountID, branchID, rfqID,
	).Scan(&senderID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &senderID, nil
}

// ListRecentSenders returns, per channel, the senders among senders that wrote to it within window.
func (r *InboundChannelMessageRepository) ListRecentSenders(ctx context.Context, q Querier,
	accountID, branchID uuid.UUID, channelIDs []uuid.UUID, senders []string, window time.Duration,
) (map[uuid.UUID]map[string]bool, error) {
	rows, err := q.Query(ctx, `SELECT DISTINCT channel_id, sender_id FROM inbound_channel_message
 WHERE account_id=$1 AND branch_id=$2 AND channel_id=ANY($3) AND sender_id=ANY($4)
   AND provider_received_at>now()-make_interval(secs=>$5::double precision)`,
		accountID, branchID, channelIDs, senders, window.Seconds())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	recent := map[uuid.UUID]map[string]bool{}
	for rows.Next() {
		var channelID uuid.UUID
		var sender string
		if err := rows.Scan(&channelID, &sender); err != nil {
			return nil, err
		}
		if recent[channelID] == nil {
			recent[channelID] = map[string]bool{}
		}
		recent[channelID][sender] = true
	}
	return recent, rows.Err()
}

func scanInboundChannelMessage(row channelScanner) (*domain.InboundChannelMessage, error) {
	var message domain.InboundChannelMessage
	err := row.Scan(&message.ID, &message.AccountID, &message.BranchID, &message.ChannelID,
		&message.RFQID, &message.QuoteMessageID, &message.Kind, &message.ExternalMessageID,
		&message.SenderID, &message.SenderLabel, &message.Body, &message.Payload,
		&message.ProviderReceivedAt, &message.DismissedAt, &message.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &message, nil
}
