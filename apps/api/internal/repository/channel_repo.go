package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/santialemarino/coti/apps/api/internal/domain"
)

// channelColumns reports whether a configuration exists rather than selecting it: the column holds
// provider credentials, and no read path in the product has a reason to hold one in memory.
const channelColumns = `id, account_id, branch_id, type, is_active, identifier,
	config IS NOT NULL AS is_configured, created_at, updated_at`

const activeChannelOwner = `EXISTS (
	SELECT 1 FROM account a
	JOIN branch b ON b.account_id = a.id
	WHERE a.id = channel.account_id AND b.id = channel.branch_id
	  AND a.is_active = TRUE AND b.is_active = TRUE
)`

const (
	channelIdentifierIndex            = "uq_channel_branch_type_identifier"
	channelNoIdentifierIndex          = "uq_channel_branch_type_no_identifier"
	channelEmailIdentifierIndex       = "uq_channel_active_email_identifier_global"
	channelWhatsAppPhoneNumberIDIndex = "uq_channel_active_whatsapp_phone_number_id"
)

// ChannelRepository owns persistence for channel.
type ChannelRepository struct{}

// NewChannelRepository builds a ChannelRepository.
func NewChannelRepository() *ChannelRepository {
	return &ChannelRepository{}
}

// ListActiveByBranch returns the active intake channels configured for one branch.
func (r *ChannelRepository) ListActiveByBranch(
	ctx context.Context, q Querier, accountID, branchID uuid.UUID,
) ([]domain.Channel, error) {
	rows, err := q.Query(ctx,
		`SELECT `+channelColumns+`
		 FROM channel
		 WHERE account_id = $1 AND branch_id = $2 AND is_active = TRUE
		 ORDER BY type, identifier NULLS FIRST, id`,
		accountID, branchID)
	if err != nil {
		return nil, err
	}
	return scanChannels(rows)
}

// ListAllByBranch returns every channel of one branch, closed ones included, so an administrator
// can reopen one.
func (r *ChannelRepository) ListAllByBranch(
	ctx context.Context, q Querier, accountID, branchID uuid.UUID,
) ([]domain.Channel, error) {
	rows, err := q.Query(ctx,
		`SELECT `+channelColumns+`
		 FROM channel
		 WHERE account_id = $1 AND branch_id = $2
		 ORDER BY type, identifier NULLS FIRST, id`,
		accountID, branchID)
	if err != nil {
		return nil, err
	}
	return scanChannels(rows)
}

// ListHealthByBranch returns, per channel of the branch, its Gmail connection, the quote sends that
// failed since the given moment and when its last message came in.
func (r *ChannelRepository) ListHealthByBranch(
	ctx context.Context, q Querier, accountID, branchID uuid.UUID, failedSince time.Time,
) (map[uuid.UUID]domain.ChannelHealth, error) {
	rows, err := q.Query(ctx,
		`SELECT c.id, gm.connected_at, gm.last_synced_at, COALESCE(gm.initial_sync_pending, FALSE),
		        (SELECT count(*) FROM quote_send qs
		         WHERE qs.account_id = $1 AND qs.channel_id = c.id
		           AND qs.tracking_status = 'FAILED' AND qs.created_at >= $3),
		        (SELECT max(m.provider_received_at) FROM inbound_channel_message m
		         WHERE m.account_id = $1 AND m.branch_id = $2 AND m.channel_id = c.id)
		 FROM channel c
		 LEFT JOIN gmail_mailbox gm ON gm.channel_id = c.id AND gm.account_id = $1
		 WHERE c.account_id = $1 AND c.branch_id = $2`,
		accountID, branchID, failedSince)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	health := make(map[uuid.UUID]domain.ChannelHealth)
	for rows.Next() {
		var channelID uuid.UUID
		var h domain.ChannelHealth
		if err := rows.Scan(&channelID, &h.GmailConnectedAt, &h.GmailLastSyncedAt,
			&h.GmailInitialSyncPending, &h.RecentFailedSends, &h.LastInboundAt); err != nil {
			return nil, err
		}
		health[channelID] = h
	}
	return health, rows.Err()
}

// ListActiveByType returns active branch channels of one type.
func (r *ChannelRepository) ListActiveByType(
	ctx context.Context, q Querier, accountID, branchID uuid.UUID, channelType domain.ChannelType,
) ([]domain.Channel, error) {
	rows, err := q.Query(ctx,
		`SELECT `+channelColumns+`
		 FROM channel
		 WHERE account_id = $1 AND branch_id = $2 AND type = $3 AND is_active = TRUE
		 ORDER BY identifier NULLS FIRST, id`,
		accountID, branchID, channelType)
	if err != nil {
		return nil, err
	}
	return scanChannels(rows)
}

// GetActiveByTypeAndIdentifiersCrossAccount returns available inboxes and signals inactive owners.
func (r *ChannelRepository) GetActiveByTypeAndIdentifiersCrossAccount(
	ctx context.Context, q Querier, channelType domain.ChannelType, identifiers []string,
) (map[string]domain.Channel, error) {
	if len(identifiers) == 0 {
		return map[string]domain.Channel{}, nil
	}

	switch channelType {
	case domain.ChannelTypeWhatsApp:
		return r.getActiveInboundChannels(ctx, q,
			`SELECT `+channelColumns+`, config ->> 'phone_number_id', `+activeChannelOwner+`
			 FROM channel
			 WHERE type = 'WHATSAPP' AND is_active = TRUE
			   AND config ->> 'phone_number_id' = ANY($1)`,
			identifiers)
	case domain.ChannelTypeEmail:
		return r.getActiveInboundChannels(ctx, q,
			`SELECT `+channelColumns+`, lower(identifier), `+activeChannelOwner+`
			 FROM channel
			 WHERE type = 'EMAIL' AND is_active = TRUE
			   AND lower(identifier) = ANY($1)`,
			identifiers)
	default:
		return nil, fmt.Errorf("%w: %s has no external inbox route", domain.ErrInvalidInput,
			channelType)
	}
}

// ListActiveWhatsAppConfigurationsCrossAccount loads encrypted configurations only to verify a
// provider callback before a tenant is known.
func (r *ChannelRepository) ListActiveWhatsAppConfigurationsCrossAccount(
	ctx context.Context, q Querier,
) ([]domain.ChannelConfiguration, error) {
	rows, err := q.Query(ctx,
		`SELECT id, account_id, branch_id, type, config
		 FROM channel
		 WHERE type = 'WHATSAPP' AND is_active = TRUE AND config IS NOT NULL`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	configs := make([]domain.ChannelConfiguration, 0)
	for rows.Next() {
		var config domain.ChannelConfiguration
		if err := rows.Scan(&config.ChannelID, &config.AccountID, &config.BranchID, &config.Type,
			&config.Config); err != nil {
			return nil, err
		}
		configs = append(configs, config)
	}
	return configs, rows.Err()
}

// GetActiveConfigurationsByIDs loads encrypted active channel settings for one branch in batch.
func (r *ChannelRepository) GetActiveConfigurationsByIDs(
	ctx context.Context, q Querier, accountID, branchID uuid.UUID, channelIDs []uuid.UUID,
) (map[uuid.UUID][]byte, error) {
	if len(channelIDs) == 0 {
		return map[uuid.UUID][]byte{}, nil
	}
	rows, err := q.Query(ctx,
		`SELECT id, config
		 FROM channel
		 WHERE account_id = $1 AND branch_id = $2 AND id = ANY($3)
		   AND is_active = TRUE AND config IS NOT NULL`,
		accountID, branchID, channelIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	configs := make(map[uuid.UUID][]byte, len(channelIDs))
	for rows.Next() {
		var channelID uuid.UUID
		var config []byte
		if err := rows.Scan(&channelID, &config); err != nil {
			return nil, err
		}
		configs[channelID] = config
	}
	return configs, rows.Err()
}

// GetActiveByID returns an active channel in an active account and branch.
func (r *ChannelRepository) GetActiveByID(
	ctx context.Context, q Querier, accountID, branchID, channelID uuid.UUID,
) (*domain.Channel, error) {
	return r.getByID(ctx, q,
		`SELECT `+channelColumns+`
		 FROM channel
		 WHERE account_id = $1 AND branch_id = $2 AND id = $3 AND is_active = TRUE
		   AND `+activeChannelOwner,
		accountID, branchID, channelID)
}

// GetActiveByIDForShare keeps the route stable until the caller's transaction commits.
func (r *ChannelRepository) GetActiveByIDForShare(
	ctx context.Context, q Querier, accountID, branchID, channelID uuid.UUID,
) (*domain.Channel, error) {
	var active bool
	if err := q.QueryRow(ctx, `SELECT is_active FROM account WHERE id = $1 AND is_active FOR SHARE`,
		accountID).Scan(&active); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	if err := q.QueryRow(ctx,
		`SELECT is_active FROM branch WHERE account_id = $1 AND id = $2 AND is_active FOR SHARE`,
		accountID, branchID).Scan(&active); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return r.getByID(ctx, q,
		`SELECT `+channelColumns+`
		 FROM channel
		 WHERE account_id = $1 AND branch_id = $2 AND id = $3 AND is_active = TRUE
		 FOR SHARE`,
		accountID, branchID, channelID)
}

// GetByID returns one channel of the branch whatever its state, which administering it needs.
func (r *ChannelRepository) GetByID(
	ctx context.Context, q Querier, accountID, branchID, channelID uuid.UUID,
) (*domain.Channel, error) {
	return r.getByID(ctx, q,
		`SELECT `+channelColumns+`
		 FROM channel
		 WHERE account_id = $1 AND branch_id = $2 AND id = $3`,
		accountID, branchID, channelID)
}

// GetConfigurationByIDForUpdate locks encrypted settings while a service merges an update.
func (r *ChannelRepository) GetConfigurationByIDForUpdate(
	ctx context.Context, q Querier, accountID, branchID, channelID uuid.UUID,
) (*domain.ChannelConfiguration, error) {
	var configuration domain.ChannelConfiguration
	err := q.QueryRow(ctx,
		`SELECT id, account_id, branch_id, type, config FROM channel
		 WHERE account_id = $1 AND branch_id = $2 AND id = $3 FOR UPDATE`,
		accountID, branchID, channelID).Scan(&configuration.ChannelID, &configuration.AccountID,
		&configuration.BranchID, &configuration.Type, &configuration.Config)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &configuration, nil
}

// Create opens a channel on the branch. Returns domain.ErrConflict when the branch already holds
// one of that type and identifier, the absent identifier included.
func (r *ChannelRepository) Create(
	ctx context.Context, q Querier, accountID, branchID uuid.UUID, in domain.NewChannel,
) (*domain.Channel, error) {
	channel, err := scanChannel(q.QueryRow(ctx,
		`INSERT INTO channel (account_id, branch_id, type, identifier, config)
		 VALUES ($1, $2, $3, $4, $5::jsonb)
		 RETURNING `+channelColumns,
		accountID, branchID, in.Type, in.Identifier, in.Config))
	if isChannelConflict(err) {
		return nil, domain.ErrConflict
	}
	if err != nil {
		return nil, err
	}
	return &channel, nil
}

// CreateDefaults opens the four intake channels, using the branch mailbox when available.
func (r *ChannelRepository) CreateDefaults(
	ctx context.Context, q Querier, accountID, branchID uuid.UUID, email *string,
) error {
	_, err := q.Exec(ctx,
		`INSERT INTO channel (account_id, branch_id, type)
		 VALUES ($1, $2, 'MANUAL_ENTRY'), ($1, $2, 'WHATSAPP'), ($1, $2, 'WEBAPP')
		 ON CONFLICT DO NOTHING`,
		accountID, branchID)
	if err != nil {
		return err
	}
	if email == nil {
		_, err = q.Exec(ctx,
			`INSERT INTO channel (account_id, branch_id, type, identifier)
			 VALUES ($1, $2, 'EMAIL', NULL)
			 ON CONFLICT DO NOTHING`,
			accountID, branchID)
	} else {
		_, err = q.Exec(ctx,
			`INSERT INTO channel (account_id, branch_id, type, identifier)
			 VALUES ($1, $2, 'EMAIL', $3)
			 ON CONFLICT (branch_id, type, identifier) DO NOTHING`,
			accountID, branchID, email)
	}
	if isChannelConflict(err) {
		return domain.ErrConflict
	}
	return err
}

// Update replaces the channel's editable fields. A nil config leaves the stored one alone and
// clearConfig removes it, so editing an identifier cannot silently discard a credential.
func (r *ChannelRepository) Update(
	ctx context.Context, q Querier, accountID, branchID, channelID uuid.UUID,
	in domain.ChannelUpdate,
) (*domain.Channel, error) {
	channel, err := scanChannel(q.QueryRow(ctx,
		`UPDATE channel
		 SET identifier = $4,
		     is_active = COALESCE($5, is_active),
		     config = CASE WHEN $6 THEN NULL ELSE COALESCE($7::jsonb, config) END
		 WHERE account_id = $1 AND branch_id = $2 AND id = $3
		 RETURNING `+channelColumns,
		accountID, branchID, channelID, in.Identifier, in.IsActive, in.ClearConfig, in.Config))
	if isChannelConflict(err) {
		return nil, domain.ErrConflict
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &channel, nil
}

// Deactivate closes a channel without removing it, so the orders that arrived through it stay
// explainable.
func (r *ChannelRepository) Deactivate(
	ctx context.Context, q Querier, accountID, branchID, channelID uuid.UUID,
) error {
	tag, err := q.Exec(ctx,
		`UPDATE channel SET is_active = FALSE
		 WHERE account_id = $1 AND branch_id = $2 AND id = $3`,
		accountID, branchID, channelID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *ChannelRepository) getByID(
	ctx context.Context, q Querier, query string, args ...any,
) (*domain.Channel, error) {
	channel, err := scanChannel(q.QueryRow(ctx, query, args...))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &channel, nil
}

// HasWhatsAppReceipt reports whether the current phone delivered an RFQ in the scoped branch.
func (r *ChannelRepository) HasWhatsAppReceipt(ctx context.Context, q Querier, accountID, branchID, channelID uuid.UUID) (bool, error) {
	var received bool
	err := q.QueryRow(ctx, `
 SELECT EXISTS (
  SELECT 1 FROM channel c
  JOIN inbound_channel_message m ON m.channel_id=c.id AND m.account_id=c.account_id AND m.branch_id=c.branch_id
  JOIN rfq r ON r.id=m.rfq_id AND r.account_id=m.account_id AND r.branch_id=m.branch_id
  WHERE c.account_id=$1 AND c.branch_id=$2 AND c.id=$3 AND c.type='WHATSAPP' AND c.is_active
    AND c.config->>'phone_number_id'=m.payload->'metadata'->>'phone_number_id'
 )`, accountID, branchID, channelID).Scan(&received)
	if err != nil {
		return false, fmt.Errorf("get WhatsApp receipt: %w", err)
	}
	return received, nil
}

func (r *ChannelRepository) getActiveInboundChannels(
	ctx context.Context, q Querier, query string, identifiers []string,
) (map[string]domain.Channel, error) {
	rows, err := q.Query(ctx, query, identifiers)
	if err != nil {
		return nil, err
	}
	return scanInboundChannels(rows)
}

func isChannelConflict(err error) bool {
	return isUniqueViolation(err, channelIdentifierIndex) ||
		isUniqueViolation(err, channelNoIdentifierIndex) ||
		isUniqueViolation(err, channelEmailIdentifierIndex) ||
		isUniqueViolation(err, channelWhatsAppPhoneNumberIDIndex)
}

type channelScanner interface {
	Scan(dest ...any) error
}

func scanChannels(rows pgx.Rows) ([]domain.Channel, error) {
	defer rows.Close()

	channels := make([]domain.Channel, 0)
	for rows.Next() {
		channel, err := scanChannel(rows)
		if err != nil {
			return nil, err
		}
		channels = append(channels, channel)
	}
	return channels, rows.Err()
}

func scanInboundChannels(rows pgx.Rows) (map[string]domain.Channel, error) {
	defer rows.Close()

	channels := make(map[string]domain.Channel)
	unavailable := false
	for rows.Next() {
		channel, identifier, ownerActive, err := scanInboundChannel(rows)
		if err != nil {
			return nil, err
		}
		if !ownerActive {
			unavailable = true
			continue
		}
		if _, exists := channels[identifier]; exists {
			return nil, domain.ErrConflict
		}
		channels[identifier] = channel
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if unavailable {
		return channels, domain.ErrInboundDestinationInactive
	}
	return channels, nil
}

func scanChannel(row channelScanner) (domain.Channel, error) {
	var channel domain.Channel
	err := row.Scan(&channel.ID, &channel.AccountID, &channel.BranchID, &channel.Type,
		&channel.IsActive, &channel.Identifier, &channel.IsConfigured,
		&channel.CreatedAt, &channel.UpdatedAt)
	return channel, err
}

func scanInboundChannel(row channelScanner) (domain.Channel, string, bool, error) {
	var channel domain.Channel
	var identifier string
	var ownerActive bool
	err := row.Scan(&channel.ID, &channel.AccountID, &channel.BranchID, &channel.Type,
		&channel.IsActive, &channel.Identifier, &channel.IsConfigured,
		&channel.CreatedAt, &channel.UpdatedAt, &identifier, &ownerActive)
	return channel, identifier, ownerActive, err
}
