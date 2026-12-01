package services

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/santialemarino/coti/apps/api/internal/domain"
	"github.com/santialemarino/coti/apps/api/internal/repository"
)

type rfqIntakeWindows interface {
	Get(ctx context.Context, q repository.Querier, accountID, rfqID uuid.UUID) (*domain.IntakeWindow, error)
	GetForUpdate(ctx context.Context, q repository.Querier, accountID, rfqID uuid.UUID) (*domain.IntakeWindow, error)
	Open(ctx context.Context, q repository.Querier, in domain.NewIntakeWindow) error
	ClearAppended(ctx context.Context, q repository.Querier, accountID, rfqID uuid.UUID) error
	AddAppendedItems(ctx context.Context, q repository.Querier, accountID, rfqID uuid.UUID,
		itemIDs []uuid.UUID) error
	SaveMaterialProgress(ctx context.Context, q repository.Querier, accountID, rfqID uuid.UUID,
		attachmentIDs []uuid.UUID, changes []domain.IntakeQuantityChange) error
}

type rfqIntakeAttachments interface {
	UnreadCounts(ctx context.Context, q repository.Querier, accountID, rfqID uuid.UUID) (int, int, error)
	DeleteTextOnly(ctx context.Context, q repository.Querier, accountID, rfqID uuid.UUID) (bool, error)
	MoveSince(ctx context.Context, q repository.Querier, accountID, fromRFQID, toRFQID uuid.UUID,
		since time.Time) error
}

// draftLineRemover removes lines from a draft version, alternatives first.
type draftLineRemover interface {
	DeleteAlternativesByItemIDs(ctx context.Context, q repository.Querier, accountID, versionID uuid.UUID,
		itemIDs []uuid.UUID) error
	DeleteItems(ctx context.Context, q repository.Querier, accountID, versionID uuid.UUID,
		itemIDs []uuid.UUID) error
}

type rfqIntakeMessages interface {
	MoveSince(ctx context.Context, q repository.Querier, accountID, branchID, fromRFQID, toRFQID uuid.UUID,
		since time.Time) ([]string, error)
}

// rfqIntake is what the RFQ engine needs of the WhatsApp intake window.
type rfqIntake struct {
	windows     rfqIntakeWindows
	attachments rfqIntakeAttachments
	messages    rfqIntakeMessages
	wake        func()
}

// WithIntakeWindows lets the engine file a gathered order that named no material as a message that
// is not an order, and split what a later message added to an order back out. wake, if set, runs
// the sweep that reads both orders after a split.
func (s *RFQService) WithIntakeWindows(windows rfqIntakeWindows, attachments rfqIntakeAttachments,
	messages rfqIntakeMessages, wake func(),
) *RFQService {
	s.intake = &rfqIntake{windows: windows, attachments: attachments, messages: messages, wake: wake}
	return s
}

// SplitAppended moves what later messages added to a gathered order into a new order: the draft
// loses the lines they added, and the new order reads them on its own. It is refused once the order
// was quoted, since its lines are then the seller's.
func (s *RFQService) SplitAppended(ctx context.Context, tenant domain.Tenant,
	rfqID uuid.UUID,
) (*domain.RFQ, error) {
	if s.intake == nil {
		return nil, fmt.Errorf("%w: order splitting is not wired", domain.ErrNotConfigured)
	}
	if err := requireBranch(tenant, "splitting an order"); err != nil {
		return nil, err
	}
	var split *domain.RFQ
	err := s.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
		rfq, err := s.rfqs.GetByID(ctx, q, tenant.AccountID, tenant.BranchID, rfqID)
		if err != nil {
			return err
		}
		window, err := s.intake.windows.GetForUpdate(ctx, q, tenant.AccountID, rfqID)
		if err != nil {
			return err
		}
		if window == nil || window.AppendedAt == nil {
			return fmt.Errorf("%w: nothing was added to this order later", domain.ErrConflict)
		}
		// Splitting mid-read would leave the late lines on the draft with nothing recording them.
		pending, processing, err := s.intake.attachments.UnreadCounts(ctx, q, tenant.AccountID, rfqID)
		if err != nil {
			return err
		}
		if window.ClosesAt.After(s.now()) || pending+processing > 0 {
			return fmt.Errorf("%w: the later messages are still being read", domain.ErrConflict)
		}
		quote, err := s.quotes.GetByRFQID(ctx, q, tenant.AccountID, rfqID)
		if err != nil && !errors.Is(err, domain.ErrNotFound) {
			return err
		}
		if quote != nil && (quote.CurrentStatus != domain.QuoteStatusDraft || quote.ArchivedAt != nil) {
			return fmt.Errorf("%w: the order was already quoted", domain.ErrConflict)
		}

		newID := uuid.New()
		split, err = s.rfqs.Create(ctx, q, tenant.AccountID, domain.NewRFQ{ID: &newID,
			BranchID: rfq.BranchID, ClientID: rfq.ClientID, ChannelID: rfq.ChannelID,
			ClientLabel: rfq.ClientLabel, Status: domain.RFQStatusReceived})
		if err != nil {
			return err
		}
		now := s.now().UTC()
		if err := s.intake.windows.Open(ctx, q, domain.NewIntakeWindow{AccountID: tenant.AccountID,
			BranchID: rfq.BranchID, RFQID: newID, ChannelID: window.ChannelID, SenderID: window.SenderID,
			OpenedAt: now, ClosesAt: now, SellerSplit: true}); err != nil {
			return err
		}
		texts, err := s.intake.messages.MoveSince(ctx, q, tenant.AccountID, rfq.BranchID, rfqID, newID,
			*window.AppendedAt)
		if err != nil {
			return err
		}
		if appender, ok := s.rfqs.(rfqRawTextAppender); ok && len(texts) > 0 {
			if err := appender.AppendRawText(ctx, q, tenant.AccountID, rfq.BranchID, newID,
				strings.Join(texts, "\n")); err != nil {
				return err
			}
		}
		if err := s.intake.attachments.MoveSince(ctx, q, tenant.AccountID, rfqID, newID,
			*window.AppendedAt); err != nil {
			return err
		}
		if quote != nil {
			if err := s.restoreAppendedQuantities(ctx, q, tenant, quote, window); err != nil {
				return err
			}
			if err := s.removeAppendedLines(ctx, q, tenant, quote, window.AppendedItemIDs); err != nil {
				return err
			}
		}
		return s.intake.windows.ClearAppended(ctx, q, tenant.AccountID, rfqID)
	})
	if err != nil {
		return nil, err
	}
	if s.intake.wake != nil {
		s.intake.wake()
	}
	return split, nil
}

func (s *RFQService) restoreAppendedQuantities(ctx context.Context, q repository.Querier,
	tenant domain.Tenant, quote *domain.Quote, window *domain.IntakeWindow,
) error {
	if len(window.AppendedQuantityChanges) == 0 {
		return nil
	}
	locked, err := s.quotes.ClaimForEdit(ctx, q, tenant.AccountID, tenant.BranchID, quote.ID)
	if err != nil {
		return err
	}
	if locked.CurrentStatus != domain.QuoteStatusDraft || locked.ArchivedAt != nil {
		return domain.ErrConflict
	}
	version, err := s.quotes.GetCurrentVersion(ctx, q, tenant.AccountID, tenant.BranchID, quote.ID)
	if err != nil {
		return err
	}
	if version.IsImmutable {
		return domain.ErrImmutable
	}
	items, err := s.quotes.ListItems(ctx, q, tenant.AccountID, version.ID)
	if err != nil {
		return err
	}
	byID := make(map[uuid.UUID]domain.QuoteItem, len(items))
	for _, item := range items {
		byID[item.ID] = item
	}
	updates := make([]domain.IntakeQuantityChange, 0, len(window.AppendedQuantityChanges))
	for _, change := range window.AppendedQuantityChanges {
		item, exists := byID[change.ItemID]
		if !exists {
			continue
		}
		if !matchingMaterialSnapshot(item, change) {
			return fmt.Errorf("%w: an accumulated line was edited; split requires seller review", domain.ErrConflict)
		}
		updates = append(updates, reverseMaterialQuantity(change))
	}
	writer, ok := s.quotes.(materialQuantityWriter)
	if !ok {
		return domain.ErrNotConfigured
	}
	if err := writer.ApplyMaterialQuantities(ctx, q, tenant.AccountID, version.ID, updates); err != nil {
		return err
	}
	return s.recalculateVersionTotal(ctx, q, tenant, version.ID)
}

// removeAppendedLines takes the lines a later message added out of the quote's draft, skipping any
// the seller already removed.
func (s *RFQService) removeAppendedLines(ctx context.Context, q repository.Querier,
	tenant domain.Tenant, quote *domain.Quote, itemIDs []uuid.UUID,
) error {
	remover, ok := s.quotes.(draftLineRemover)
	if !ok || len(itemIDs) == 0 {
		return nil
	}
	version, err := s.quotes.GetCurrentVersion(ctx, q, tenant.AccountID, tenant.BranchID, quote.ID)
	if err != nil {
		return err
	}
	items, err := s.quotes.ListItems(ctx, q, tenant.AccountID, version.ID)
	if err != nil {
		return err
	}
	appended := make(map[uuid.UUID]bool, len(itemIDs))
	for _, id := range itemIDs {
		appended[id] = true
	}
	present := make([]uuid.UUID, 0, len(itemIDs))
	for _, item := range items {
		if appended[item.ID] {
			present = append(present, item.ID)
		}
	}
	if len(present) == 0 {
		return nil
	}
	if err := remover.DeleteAlternativesByItemIDs(ctx, q, tenant.AccountID, version.ID, present); err != nil {
		return err
	}
	if err := remover.DeleteItems(ctx, q, tenant.AccountID, version.ID, present); err != nil {
		return err
	}
	return s.recalculateVersionTotal(ctx, q, tenant, version.ID)
}

// rfqRawTextAppender adds a later message's text to an order's original text.
type rfqRawTextAppender interface {
	AppendRawText(ctx context.Context, q repository.Querier, accountID, branchID, rfqID uuid.UUID,
		text string) error
}

// fileIntakeNonOrder keeps what a gathered WhatsApp order's sender wrote as messages that are not
// an order, and removes the order, when it named no material and carried no file: a greeting or a
// question, not a failed order. It reports false, changing nothing, for any other order.
func (s *RFQService) fileIntakeNonOrder(ctx context.Context, tenant domain.Tenant, rfqID uuid.UUID,
	kind domain.RFQMessageKind,
) (bool, error) {
	store, storeOK := s.inboundMessages.(rfqNonOrderStore)
	deleter, deleterOK := s.rfqs.(rfqUnworkedDeleter)
	if s.intake == nil || !storeOK || !deleterOK {
		return false, nil
	}
	err := s.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
		window, err := s.intake.windows.GetForUpdate(ctx, q, tenant.AccountID, rfqID)
		if err != nil || window == nil {
			return errOrderNotFiled(err)
		}
		// A message that joined while the order was read is still to be read: not a greeting yet.
		pending, _, err := s.intake.attachments.UnreadCounts(ctx, q, tenant.AccountID, rfqID)
		if err != nil {
			return err
		}
		if window.ClosesAt.After(s.now()) || pending > 0 {
			return errIntakeGathering
		}
		textOnly, err := s.intake.attachments.DeleteTextOnly(ctx, q, tenant.AccountID, rfqID)
		if err != nil || !textOnly {
			return errOrderNotFiled(err)
		}
		message, err := store.DetachNonOrder(ctx, q, tenant.AccountID, tenant.BranchID, rfqID,
			domain.InboundMessageKindFor(kind))
		if err != nil || message == nil {
			return errOrderNotFiled(err)
		}
		deleted, err := deleter.DeleteUnworked(ctx, q, tenant.AccountID, tenant.BranchID, rfqID)
		if err != nil || !deleted {
			return errOrderNotFiled(err)
		}
		return nil
	})
	if errors.Is(err, errRFQAlreadyWorked) {
		return false, nil
	}
	return err == nil, err
}

// errIntakeGathering refuses to file an order that is still taking messages; the sweep reads it again.
var errIntakeGathering = errors.New("intake window still gathering")

// errOrderNotFiled rolls the filing back: with err, as a failure; without, as an order to keep.
func errOrderNotFiled(err error) error {
	if err != nil {
		return err
	}
	return errRFQAlreadyWorked
}
