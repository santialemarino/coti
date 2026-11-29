package services

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/santialemarino/coti/apps/api/internal/domain"
	"github.com/santialemarino/coti/apps/api/internal/repository"
)

// channelStore is the channel surface the service needs.
type channelStore interface {
	ListActiveByBranch(ctx context.Context, q repository.Querier, accountID, branchID uuid.UUID) ([]domain.Channel, error)
	ListAllByBranch(ctx context.Context, q repository.Querier, accountID, branchID uuid.UUID) ([]domain.Channel, error)
	ListHealthByBranch(ctx context.Context, q repository.Querier, accountID, branchID uuid.UUID, failedSince time.Time) (map[uuid.UUID]domain.ChannelHealth, error)
	GetByID(ctx context.Context, q repository.Querier, accountID, branchID, channelID uuid.UUID) (*domain.Channel, error)
	GetConfigurationByIDForUpdate(ctx context.Context, q repository.Querier, accountID, branchID, channelID uuid.UUID) (*domain.ChannelConfiguration, error)
	Create(ctx context.Context, q repository.Querier, accountID, branchID uuid.UUID, in domain.NewChannel) (*domain.Channel, error)
	Update(ctx context.Context, q repository.Querier, accountID, branchID, channelID uuid.UUID, in domain.ChannelUpdate) (*domain.Channel, error)
	Deactivate(ctx context.Context, q repository.Querier, accountID, branchID, channelID uuid.UUID) error
}

// configSealer encrypts new credentials without opening stored ones.
type configSealer interface {
	Enabled() bool
	Seal(plaintext string) (string, error)
}

// ChannelService owns the intake channels of a branch.
type ChannelService struct {
	db           tenantTxRunner
	channels     channelStore
	sealer       configSealer
	healthWindow time.Duration
}

// NewChannelService builds a ChannelService; healthWindow is how far back a channel's failed sends count.
func NewChannelService(
	db tenantTxRunner, channels channelStore, sealer configSealer, healthWindow time.Duration,
) *ChannelService {
	return &ChannelService{db: db, channels: channels, sealer: sealer, healthWindow: healthWindow}
}

// ListChannels returns the active intake channels of the selected branch.
func (s *ChannelService) ListChannels(
	ctx context.Context, tenant domain.Tenant,
) ([]domain.Channel, error) {
	if err := requireBranch(tenant, "channel list"); err != nil {
		return nil, err
	}

	var channels []domain.Channel
	err := s.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
		var listErr error
		channels, listErr = s.channels.ListActiveByBranch(ctx, q, tenant.AccountID, tenant.BranchID)
		return listErr
	})
	if err != nil {
		return nil, err
	}
	return channels, nil
}

// ListAllChannels returns every channel of the selected branch, closed ones included, so an
// administrator can reopen one, each with its health for the channel cards. A closed channel is
// absent from every other read — it is not a route anything may arrive through — which is why
// administering them needs its own list.
func (s *ChannelService) ListAllChannels(
	ctx context.Context, tenant domain.Tenant,
) ([]domain.Channel, error) {
	if !tenant.IsAdmin() {
		return nil, domain.ErrForbidden
	}
	if err := requireBranch(tenant, "channel list"); err != nil {
		return nil, err
	}

	var channels []domain.Channel
	err := s.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
		var listErr error
		channels, listErr = s.channels.ListAllByBranch(ctx, q, tenant.AccountID, tenant.BranchID)
		if listErr != nil {
			return listErr
		}
		health, healthErr := s.channels.ListHealthByBranch(ctx, q, tenant.AccountID, tenant.BranchID,
			time.Now().Add(-s.healthWindow))
		if healthErr != nil {
			return healthErr
		}
		for i := range channels {
			if h, ok := health[channels[i].ID]; ok {
				h.RecentFailedSendsDays = int(s.healthWindow / (24 * time.Hour))
				channels[i].Health = &h
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return channels, nil
}

// CreateChannel opens an intake channel on the selected branch.
func (s *ChannelService) CreateChannel(
	ctx context.Context, tenant domain.Tenant, in domain.NewChannel,
) (*domain.Channel, error) {
	if err := requireBranch(tenant, "a channel"); err != nil {
		return nil, err
	}
	if !domain.IsValidChannelType(in.Type) {
		return nil, fmt.Errorf("%w: unknown channel type %q", domain.ErrInvalidInput, in.Type)
	}
	in.Identifier = domain.NormalizeChannelIdentifier(in.Identifier)
	config, err := domain.ParseChannelConfig(in.Type, in.Config)
	if err != nil {
		return nil, err
	}
	if err := domain.ValidateChannelIdentifier(in.Type, in.Identifier, config != nil); err != nil {
		return nil, err
	}
	if in.Config, err = s.seal(config); err != nil {
		return nil, err
	}

	var channel *domain.Channel
	if err := s.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
		var createErr error
		channel, createErr = s.channels.Create(ctx, q, tenant.AccountID, tenant.BranchID, in)
		return createErr
	}); err != nil {
		return nil, err
	}
	return channel, nil
}

// UpdateChannel replaces a channel's editable fields. A configuration sent with the request
// replaces the stored one whole; sending none leaves it untouched.
func (s *ChannelService) UpdateChannel(
	ctx context.Context, tenant domain.Tenant, channelID uuid.UUID, in domain.ChannelUpdate,
) (*domain.Channel, error) {
	if err := requireBranch(tenant, "a channel"); err != nil {
		return nil, err
	}
	in.Identifier = domain.NormalizeChannelIdentifier(in.Identifier)
	// Read outside the transaction: in.Config is overwritten with the sealed form, so a closure
	// that ran a second time would parse an envelope instead of the request.
	requested := in.Config

	var channel *domain.Channel
	if err := s.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
		current, getErr := s.channels.GetByID(ctx, q, tenant.AccountID, tenant.BranchID, channelID)
		if getErr != nil {
			return getErr
		}
		if in.IsActive != nil && !*in.IsActive {
			if err := assertChannelClosable(current); err != nil {
				return err
			}
		}
		config, parseErr := domain.ParseChannelConfig(current.Type, requested)
		if parseErr != nil {
			return parseErr
		}
		// An absent config leaves the stored one alone; an explicit null or empty object is how a
		// caller removes it, and the two arrive here as nil and as "null".
		in.ClearConfig = config == nil && requested != nil
		// Validated against what the channel will hold, not what the request sent: dropping the
		// identifier off a channel whose stored configuration stays would orphan its credentials.
		configured := config != nil || (current.IsConfigured && !in.ClearConfig)
		if err := domain.ValidateChannelIdentifier(current.Type, in.Identifier,
			configured); err != nil {
			return err
		}
		var sealErr error
		if in.Config, sealErr = s.seal(config); sealErr != nil {
			return sealErr
		}

		var updateErr error
		channel, updateErr = s.channels.Update(ctx, q, tenant.AccountID, tenant.BranchID,
			channelID, in)
		return updateErr
	}); err != nil {
		return nil, err
	}
	return channel, nil
}

// UpdateWhatsAppChannel changes supplied settings while retaining omitted encrypted credentials.
func (s *ChannelService) UpdateWhatsAppChannel(
	ctx context.Context, tenant domain.Tenant, channelID uuid.UUID, in domain.WhatsAppChannelUpdate,
) (*domain.Channel, error) {
	return s.updateWhatsAppChannel(ctx, tenant, channelID, in, nil)
}

func (s *ChannelService) updateWhatsAppChannel(
	ctx context.Context, tenant domain.Tenant, channelID uuid.UUID, in domain.WhatsAppChannelUpdate, expected *time.Time,
) (*domain.Channel, error) {
	if !tenant.IsAdmin() {
		return nil, domain.ErrForbidden
	}
	if err := requireBranch(tenant, "a WhatsApp channel"); err != nil {
		return nil, err
	}
	if err := in.Validate(); err != nil {
		return nil, err
	}
	var channel *domain.Channel
	err := s.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
		stored, err := s.channels.GetConfigurationByIDForUpdate(ctx, q, tenant.AccountID, tenant.BranchID, channelID)
		if err != nil {
			return err
		}
		if stored.Type != domain.ChannelTypeWhatsApp {
			return domain.ErrNotFound
		}
		current, err := s.channels.GetByID(ctx, q, tenant.AccountID, tenant.BranchID, channelID)
		if err != nil {
			return err
		}
		if expected != nil && !current.UpdatedAt.Equal(*expected) {
			return domain.ErrConflict
		}
		var next domain.WhatsAppChannelConfig
		if len(stored.Config) > 0 {
			if err := json.Unmarshal(stored.Config, &next); err != nil {
				return fmt.Errorf("decode stored WhatsApp settings: %w", err)
			}
		}
		identifier := current.Identifier
		if in.Identifier != nil {
			identifier = domain.NormalizeChannelIdentifier(in.Identifier)
		}
		changingNumber := in.Identifier != nil && (current.Identifier == nil || identifier == nil || *identifier != *current.Identifier)
		changingNumber = changingNumber || (in.PhoneNumberID != nil && *in.PhoneNumberID != next.PhoneNumberID)
		changingNumber = changingNumber || (in.BusinessAccountID != nil && *in.BusinessAccountID != next.BusinessAccountID)
		if changingNumber || next.PhoneNumberID == "" || next.AccessToken == "" {
			if in.PhoneNumberID == nil || in.BusinessAccountID == nil || in.AccessToken == nil {
				return domain.WithCode(domain.CodeChannelConfigShape, fmt.Errorf(
					"%w: changing the sending number requires its Meta identifiers and access token", domain.ErrInvalidInput))
			}
		}
		next.EmbeddedSignup = expected != nil || (next.EmbeddedSignup && !changingNumber)
		if next.WebhookVerifyToken == "" && in.WebhookVerifyToken == nil && !next.EmbeddedSignup {
			return domain.WithCode(domain.CodeChannelConfigShape, fmt.Errorf(
				"%w: webhook_verify_token is required for initial setup", domain.ErrInvalidInput))
		}
		if err := domain.ValidateChannelIdentifier(domain.ChannelTypeWhatsApp, identifier, true); err != nil {
			return err
		}
		if in.PhoneNumberID != nil {
			next.PhoneNumberID = *in.PhoneNumberID
		}
		if in.BusinessAccountID != nil {
			next.BusinessAccountID = *in.BusinessAccountID
		}
		if in.AccessToken != nil {
			next.AccessToken, err = s.sealSecret(*in.AccessToken)
			if err != nil {
				return err
			}
		}
		if in.WebhookVerifyToken != nil {
			next.WebhookVerifyToken, err = s.sealSecret(*in.WebhookVerifyToken)
			if err != nil {
				return err
			}
		}
		raw, err := json.Marshal(next)
		if err != nil {
			return err
		}
		channel, err = s.channels.Update(ctx, q, tenant.AccountID, tenant.BranchID, channelID,
			domain.ChannelUpdate{Identifier: identifier, IsActive: in.IsActive, Config: raw})
		return err
	})
	return channel, err
}

// DeactivateChannel closes a channel, refusing to close the branch's manual-entry route.
func (s *ChannelService) DeactivateChannel(
	ctx context.Context, tenant domain.Tenant, channelID uuid.UUID,
) error {
	if err := requireBranch(tenant, "a channel"); err != nil {
		return err
	}

	return s.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
		current, err := s.channels.GetByID(ctx, q, tenant.AccountID, tenant.BranchID, channelID)
		if err != nil {
			return err
		}
		if err := assertChannelClosable(current); err != nil {
			return err
		}
		return s.channels.Deactivate(ctx, q, tenant.AccountID, tenant.BranchID, channelID)
	})
}

// seal returns the settings as they will be stored, every credential encrypted, or nil when there
// are none to store.
func (s *ChannelService) seal(config domain.ChannelConfig) ([]byte, error) {
	if config == nil {
		return nil, nil
	}
	// Refused on the credential itself rather than on the config holding one, so the rule stays
	// true of a shape whose credentials are all optional.
	if err := config.MapSecrets(s.sealSecret); err != nil {
		return nil, err
	}
	return json.Marshal(config)
}

func (s *ChannelService) sealSecret(plaintext string) (string, error) {
	if !s.sealer.Enabled() {
		return "", fmt.Errorf("%w: CHANNEL_CONFIG_ENCRYPTION_KEY is unset", domain.ErrNotConfigured)
	}
	return s.sealer.Seal(plaintext)
}

// assertChannelClosable refuses to close a branch's manual-entry channel: rfq.channel_id is NOT
// NULL and a counter, phone or unintegrated-messaging order has no other route to point at.
func assertChannelClosable(channel *domain.Channel) error {
	if channel.Type == domain.ChannelTypeManualEntry {
		return domain.WithCode(domain.CodeManualEntryChannel, fmt.Errorf(
			"%w: a branch's manual-entry channel cannot be closed", domain.ErrInvalidInput))
	}
	return nil
}
