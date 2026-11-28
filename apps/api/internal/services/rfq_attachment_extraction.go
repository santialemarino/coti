package services

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/santialemarino/coti/apps/api/internal/domain"
	"github.com/santialemarino/coti/apps/api/internal/repository"
)

/*
 * FoldAttachmentsIntoQuote runs the pipeline over the material an order's files carried and writes
 * the result only where nobody has reviewed it yet. It is the sweep's entry into the RFQ engine:
 * the inline intake extracts while the upload request is still open, and this extracts for files
 * that arrived on their own afterwards.
 *
 * The quote is read before the model runs, not after. A quote past DRAFT is not rewritten — the
 * file stays stored and surfaced, and folding it in is the seller's explicit action — and deciding
 * that up front costs one query instead of an extraction nobody may use.
 */
func (s *RFQService) FoldAttachmentsIntoQuote(
	ctx context.Context, tenant domain.Tenant, rfqID uuid.UUID, blocks []domain.Content,
	extractedText string, earlier int,
) (domain.AttachmentFoldOutcome, error) {
	if s.extractor == nil || s.generations == nil {
		return "", fmt.Errorf("%w: the RFQ file pipeline is not fully wired", domain.ErrInvalidInput)
	}
	contentExtractor, ok := s.extractor.(domain.RFQContentExtractor)
	if !ok {
		return "", domain.ErrNotConfigured
	}
	ctx = domain.WithAIRFQ(domain.WithAIAccount(ctx, tenant), rfqID)
	rfq, quote, err := s.rfqWithQuote(ctx, tenant, rfqID)
	if err != nil {
		return "", err
	}
	if len(blocks) == 0 {
		s.failWithoutQuote(ctx, tenant, rfq, quote)
		return domain.AttachmentUnreadable, nil
	}
	// Archived counts as reviewed even at DRAFT: putting a quote away is something the seller
	// did, and a background write that reopens it is the sweep overruling them.
	if quote != nil && (quote.CurrentStatus != domain.QuoteStatusDraft || quote.ArchivedAt != nil) {
		return domain.AttachmentHeldForSeller, nil
	}

	// A draft gains only what is new: its lines came from the earlier material already.
	material := blocks
	if quote != nil && earlier > 0 && earlier < len(blocks) {
		material = blocks[earlier:]
	}
	pipelineCtx, cancel := context.WithTimeout(ctx, s.cfg.PipelineTimeout)
	defer cancel()
	extraction, items, alternatives, err := s.readMaterialsFromContent(pipelineCtx, tenant,
		contentExtractor, material, extractedText)
	if err != nil {
		return "", err
	}
	if len(items) == 0 {
		if quote == nil && extraction != nil {
			filed, fileErr := s.fileIntakeNonOrder(ctx, tenant, rfqID, extraction.Kind)
			// Neither filed nor failed: what is still arriving is read on the next run.
			if errors.Is(fileErr, errIntakeGathering) {
				return domain.AttachmentReadNoMaterials, nil
			}
			if fileErr != nil {
				return "", fileErr
			}
			if filed {
				return domain.AttachmentFiledAsNonOrder, nil
			}
		}
		s.failWithoutQuote(ctx, tenant, rfq, quote)
		return domain.AttachmentReadNoMaterials, nil
	}

	// No seller id anywhere below: a sweep is not a person, and attributing its write to the
	// seller who happens to own the order would read as them having drafted it themselves.
	if quote == nil {
		if _, err := s.persistGeneratedDraft(ctx, tenant, rfq, nil, extraction, items,
			alternatives); err != nil {
			return "", err
		}
		return domain.AttachmentFoldedIntoDraft, nil
	}
	if err := s.addDraftLines(ctx, tenant, quote, items, alternatives); err != nil {
		return "", err
	}
	return domain.AttachmentFoldedIntoDraft, nil
}

/*
 * failWithoutQuote closes out an order the sweep could get nothing out of. It only moves an order
 * that never got a quote: FAILED is what tells a seller to load that one by hand, and an order
 * that already has a quote keeps it, because a file nobody could read does not undo a quote that
 * already exists.
 */
func (s *RFQService) failWithoutQuote(
	ctx context.Context, tenant domain.Tenant, rfq *domain.RFQ, quote *domain.Quote,
) {
	if quote != nil || rfq.Status == domain.RFQStatusFailed {
		return
	}
	s.markRFQFailed(ctx, tenant, rfq, nil)
}

// rfqWithQuote reads the order and the quote it already has, if any. A missing quote is the
// ordinary case for an order whose pipeline never produced one, so it is not an error here.
func (s *RFQService) rfqWithQuote(
	ctx context.Context, tenant domain.Tenant, rfqID uuid.UUID,
) (*domain.RFQ, *domain.Quote, error) {
	var rfq *domain.RFQ
	var quote *domain.Quote
	err := s.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
		var rfqErr error
		rfq, rfqErr = s.rfqs.GetByID(ctx, q, tenant.AccountID, tenant.BranchID, rfqID)
		if rfqErr != nil {
			return rfqErr
		}
		existing, quoteErr := s.quotes.GetByRFQID(ctx, q, tenant.AccountID, rfqID)
		if quoteErr != nil && !errors.Is(quoteErr, domain.ErrNotFound) {
			return quoteErr
		}
		quote = existing
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return rfq, quote, nil
}

/*
 * addDraftLines adds the lines newly read material carried to the quote's draft, which is what
 * "feeds the draft" means once an order has been through the pipeline before. The lines already
 * there stay as they are: a seller may have been editing them, and a quote keeps a single draft
 * version. Lines added to an order a later WhatsApp message reopened are recorded on its window,
 * so the seller can split them back out.
 */
func (s *RFQService) addDraftLines(
	ctx context.Context, tenant domain.Tenant, quote *domain.Quote,
	items []domain.NewQuoteItem, alternatives []domain.NewQuoteItemAlternative,
) error {
	return s.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
		version, err := s.quotes.GetCurrentVersion(ctx, q, tenant.AccountID, tenant.BranchID, quote.ID)
		if err != nil {
			return err
		}
		if version.IsImmutable {
			return domain.ErrImmutable
		}
		created, err := s.quotes.CreateItems(ctx, q, tenant.AccountID, version.ID, items)
		if err != nil {
			return err
		}
		allAlternatives, err := s.withConfiguredAlternatives(ctx, q, tenant.AccountID, created,
			alternatives)
		if err != nil {
			return err
		}
		if _, err := s.persistAlternatives(ctx, q, tenant.AccountID, created, allAlternatives); err != nil {
			return err
		}
		if err := s.recalculateVersionTotal(ctx, q, tenant, version.ID); err != nil {
			return err
		}
		if s.intake == nil {
			return nil
		}
		return s.intake.windows.AddAppendedItems(ctx, q, tenant.AccountID, quote.RFQID,
			quoteItemIDs(created))
	})
}
