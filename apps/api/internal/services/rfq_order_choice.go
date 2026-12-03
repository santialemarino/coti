package services

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/santialemarino/coti/apps/api/internal/domain"
	"github.com/santialemarino/coti/apps/api/internal/repository"
)

// WithOrderChoices reads material selected for an existing quote into that quote's conversation.
func (s *RFQService) WithOrderChoices(choices *WhatsAppOrderChoices) *RFQService {
	s.orderChoices = choices
	return s
}

// MarkHeldMaterialSeen clears the unread marker through the timestamp the seller saw.
func (s *RFQService) MarkHeldMaterialSeen(ctx context.Context, tenant domain.Tenant, rfqID uuid.UUID, seenThrough time.Time) error {
	if err := requireBranch(tenant, "marking held material seen"); err != nil {
		return err
	}
	if s.orderChoices == nil {
		return domain.ErrNotConfigured
	}
	return s.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
		return s.orderChoices.store.MarkHeldMaterialSeen(ctx, q, tenant, rfqID, seenThrough)
	})
}

func (s *RFQService) foldPreviousOrder(ctx context.Context, tenant domain.Tenant, rfq *domain.RFQ, blocks []domain.Content) (bool, error) {
	if s.orderChoices == nil {
		return false, nil
	}
	c := s.orderChoices
	var choice *domain.WhatsAppOrderChoice
	if err := s.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
		var err error
		choice, err = c.store.Get(ctx, q, tenant, rfq.ID)
		// An unanswered question ends as a new order, so the material reaches the seller.
		if err == nil && choice != nil && choice.Status == domain.WhatsAppOrderChoiceWaiting &&
			!choice.ExpiresAt.After(s.now().UTC()) {
			if err = c.store.Resolve(ctx, q, tenant, rfq.ID, string(domain.WhatsAppOrderChoiceNew)); err == nil {
				choice.Status = domain.WhatsAppOrderChoiceNew
			}
		}
		return err
	}); err != nil {
		return false, err
	}
	if choice == nil || choice.Status == "NEW" {
		return false, nil
	}
	if choice.Status == "WAITING" {
		return true, nil
	}
	body := orderChoiceInformation
	otherLiveQuotes := choice.OtherLiveQuotes
	if choice.PromptSentAt != nil {
		body = orderChoicePrevious
		otherLiveQuotes = 0
	}
	for _, block := range blocks {
		if block.Kind == domain.ContentKindText {
			body += block.Text + "\n"
		}
	}
	hasVisual := false
	for _, block := range blocks {
		if block.Kind != domain.ContentKindText {
			hasVisual = true
		}
	}
	if hasVisual {
		extractor, ok := s.extractor.(domain.RFQContentExtractor)
		if !ok {
			return true, domain.ErrNotConfigured
		}
		readCtx, cancel := context.WithTimeout(ctx, s.cfg.PipelineTimeout)
		defer cancel()
		extracted, err := extractor.ExtractFromContent(readCtx, blocks, nil)
		if err != nil {
			return true, err
		}
		if extracted == nil {
			return true, domain.ErrInvalidInput
		}
		lines, _ := sanitizeRFQLines(extracted.Lines)
		for _, line := range lines {
			unit := ""
			if line.Unit != nil {
				unit = *line.Unit
			}
			if (line.Source == domain.QuantitySourceExplicit || line.Source == domain.QuantitySourceDerived) && line.Quantity.IsPositive() {
				body += fmt.Sprintf(orderChoiceMaterialLine, line.Quantity.String(), unit, line.RequestedDescription)
			} else {
				body += fmt.Sprintf(orderChoiceUnresolvedLine, line.RequestedDescription)
			}
		}
	}
	err := s.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
		if s.intake != nil {
			if _, err := s.intake.windows.GetForUpdate(ctx, q, tenant.AccountID, rfq.ID); err != nil {
				return err
			}
		}
		current, err := c.store.Get(ctx, q, tenant, rfq.ID)
		if err != nil || current == nil {
			return err
		}
		locker, ok := s.quotes.(conversationQuoteLocker)
		if !ok {
			return domain.ErrNotConfigured
		}
		quote, err := locker.GetByIDForUpdate(ctx, q, tenant.AccountID, tenant.BranchID, choice.QuoteID)
		if err != nil {
			return err
		}
		// Once selected, a closed quote retains the request for the seller without reopening it.
		recordedOnly := quote.CurrentStatus != domain.QuoteStatusSent && quote.CurrentStatus != domain.QuoteStatusChangeRequested || quote.ArchivedAt != nil
		if _, err := c.conversations.AppendMessage(ctx, q, tenant, domain.NewQuoteMessage{ID: uuid.New(), QuoteID: quote.ID, ChannelID: &rfq.ChannelID, AuthorType: domain.MessageAuthorClient, Body: body, ReceivedAt: s.now().UTC(), OtherLiveQuotes: otherLiveQuotes, RecordedOnly: recordedOnly}); err != nil {
			return err
		}
		if err := c.store.FlagIncoming(ctx, q, tenant, quote.ID); err != nil {
			return err
		}
		return c.store.AttachToPrevious(ctx, q, tenant, rfq.ID, quote.ID)
	})
	return true, err
}
