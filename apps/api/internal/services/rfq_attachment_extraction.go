package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/santialemarino/coti/apps/api/internal/domain"
	"github.com/santialemarino/coti/apps/api/internal/repository"
)

// FoldAttachmentsIntoQuote folds newly read material only into an unreviewed draft.
func (s *RFQService) FoldAttachmentsIntoQuote(
	ctx context.Context, tenant domain.Tenant, rfqID uuid.UUID, blocks []domain.Content,
	extractedText string, earlier int,
) (domain.AttachmentFoldOutcome, error) {
	return s.foldAttachmentMaterial(ctx, tenant, rfqID, blocks, extractedText, earlier, nil)
}

// FoldAttachmentBatch folds retained sources once, including retries after a committed write.
func (s *RFQService) FoldAttachmentBatch(ctx context.Context, tenant domain.Tenant, rfqID uuid.UUID,
	blocks []domain.Content, extractedText string, earlier int, sourceIDs []uuid.UUID,
) (domain.AttachmentFoldOutcome, error) {
	if earlier < 0 || earlier > len(blocks) || len(blocks)-earlier != len(sourceIDs) {
		return "", domain.ErrInvalidInput
	}
	seen := make(map[uuid.UUID]bool, len(sourceIDs))
	for _, id := range sourceIDs {
		if id == uuid.Nil || seen[id] {
			return "", domain.ErrInvalidInput
		}
		seen[id] = true
	}
	return s.foldAttachmentMaterial(ctx, tenant, rfqID, blocks, extractedText, earlier, sourceIDs)
}

func (s *RFQService) foldAttachmentMaterial(ctx context.Context, tenant domain.Tenant, rfqID uuid.UUID,
	blocks []domain.Content, extractedText string, earlier int, sourceIDs []uuid.UUID,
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
	if handled, err := s.foldPreviousOrder(ctx, tenant, rfq, blocks); handled || err != nil {
		return domain.AttachmentHeldForSeller, err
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
	if len(sourceIDs) > 0 {
		var window *domain.IntakeWindow
		if err := s.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
			var err error
			window, err = s.materialWindow(ctx, q, tenant, rfqID, false)
			return err
		}); err != nil {
			return "", err
		}
		if window != nil {
			fresh, freshIDs := make([]domain.Content, 0, len(sourceIDs)), make([]uuid.UUID, 0, len(sourceIDs))
			for i, id := range sourceIDs {
				if appliedMaterialCount(window, []uuid.UUID{id}) == 0 {
					fresh, freshIDs = append(fresh, blocks[earlier+i]), append(freshIDs, id)
				}
			}
			if len(freshIDs) == 0 {
				return domain.AttachmentFoldedIntoDraft, nil
			}
			if quote != nil || len(freshIDs) != len(sourceIDs) {
				material = fresh
			}
			sourceIDs = freshIDs
		}
	}
	materialText := ""
	for _, block := range material {
		if block.Kind == domain.ContentKindText {
			materialText += block.Text + "\n"
		}
	}
	pipelineCtx, cancel := context.WithTimeout(ctx, s.cfg.PipelineTimeout)
	defer cancel()
	extractorMaterial := material
	if quote != nil {
		contextBlock, err := s.existingDraftMaterialContext(ctx, tenant, quote.ID)
		if err != nil {
			return "", err
		}
		if contextBlock != nil {
			extractorMaterial = append([]domain.Content{*contextBlock}, material...)
		}
	}
	extraction, items, alternatives, err := s.readMaterialsFromContent(pipelineCtx, tenant,
		contentExtractor, extractorMaterial, extractedText)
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
		if _, err := s.persistMaterialDraft(ctx, tenant, rfq, nil, extraction, items,
			alternatives, sourceIDs, materialText); err != nil {
			return "", err
		}
		return domain.AttachmentFoldedIntoDraft, nil
	}
	if err := s.addDraftLines(ctx, tenant, quote, items, alternatives, sourceIDs, materialText,
		blockedMaterialIDs(items, alternatives, extraction.Lines), extraction.DeclaredCustomerName); err != nil {
		return "", err
	}
	return domain.AttachmentFoldedIntoDraft, nil
}

func (s *RFQService) existingDraftMaterialContext(ctx context.Context, tenant domain.Tenant, quoteID uuid.UUID) (*domain.Content, error) {
	var items []domain.QuoteItem
	err := s.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
		version, err := s.quotes.GetCurrentVersion(ctx, q, tenant.AccountID, tenant.BranchID, quoteID)
		if err != nil {
			return err
		}
		items, err = s.quotes.ListItems(ctx, q, tenant.AccountID, version.ID)
		return err
	})
	if err != nil || len(items) == 0 {
		return nil, err
	}
	type materialContext struct {
		Description string  `json:"description"`
		Quantity    string  `json:"quantity"`
		Unit        *string `json:"unit"`
	}
	materials := make([]materialContext, 0, len(items))
	for _, item := range items {
		materials = append(materials, materialContext{Description: item.RequestedDescription, Quantity: item.Quantity.String(), Unit: item.Unit})
	}
	payload, err := json.Marshal(materials)
	if err != nil {
		return nil, err
	}
	block := domain.TextContent("Existing draft materials (context only):\n" + string(payload))
	return &block, nil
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

// addDraftLines folds new material into a locked draft and records reversible quantity changes.
func (s *RFQService) addDraftLines(
	ctx context.Context, tenant domain.Tenant, quote *domain.Quote,
	items []domain.NewQuoteItem, alternatives []domain.NewQuoteItemAlternative,
	sourceIDs []uuid.UUID, materialText string, blocked map[uuid.UUID]bool, declaredName *string,
) error {
	return s.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
		window, err := s.materialWindow(ctx, q, tenant, quote.RFQID, true)
		if err != nil {
			return err
		}
		if replay, err := materialReplay(window, sourceIDs); replay || err != nil {
			return err
		}
		if err := s.saveNameSuggestion(ctx, q, tenant, quote.RFQID, declaredName); err != nil {
			return err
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
		existing, err := s.quotes.ListItems(ctx, q, tenant.AccountID, version.ID)
		if err != nil {
			return err
		}
		storedAlternatives, err := s.quotes.ListAlternativesByItemIDs(ctx, q, tenant.AccountID, quoteItemIDs(existing))
		if err != nil {
			return err
		}
		for i := range existing {
			for _, alternative := range storedAlternatives[existing[i].ID] {
				if alternative.Origin == domain.QuoteItemAlternativeOriginSeller || alternative.ApprovedBySeller || alternative.ChosenByClient {
					existing[i].ConfidenceScore.Valid = false
				}
			}
		}
		items, changes, err := consolidateMaterialQuantities(existing, items, materialText, blocked)
		if err != nil {
			return err
		}
		if len(changes) > 0 {
			writer, ok := s.quotes.(materialQuantityWriter)
			if !ok {
				return domain.ErrNotConfigured
			}
			if err := writer.ApplyMaterialQuantities(ctx, q, tenant.AccountID, version.ID, changes); err != nil {
				return err
			}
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
		if err := s.saveMaterialProgress(ctx, q, tenant, window, sourceIDs, changes); err != nil {
			return err
		}
		return s.intake.windows.AddAppendedItems(ctx, q, tenant.AccountID, quote.RFQID,
			quoteItemIDs(created))
	})
}
