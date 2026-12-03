package services

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/santialemarino/coti/apps/api/internal/domain"
	"github.com/santialemarino/coti/apps/api/internal/repository"
)

// boughtProductLister finds which products a client bought on other quotes they accepted.
type boughtProductLister interface {
	ListBoughtProductIDs(ctx context.Context, q repository.Querier, tenant domain.Tenant, clientID,
		exceptQuoteID uuid.UUID, productIDs []uuid.UUID) ([]uuid.UUID, error)
}

// suggestedLineConfirmer settles several ambiguous lines with their proposed products at once.
type suggestedLineConfirmer interface {
	ConfirmSuggested(ctx context.Context, q repository.Querier, accountID, versionID uuid.UUID,
		itemIDs []uuid.UUID) ([]uuid.UUID, error)
}

// learnedSynonymLister reads the approved learned synonyms of products.
type learnedSynonymLister interface {
	ListLearnedByProductIDs(ctx context.Context, q repository.Querier, accountID uuid.UUID,
		productIDs []uuid.UUID) (map[uuid.UUID][]domain.ProductSynonym, error)
}

// quoteActivityToucher records seller activity on a quote that happened outside Coti.
type quoteActivityToucher interface {
	TouchActivity(ctx context.Context, q repository.Querier, accountID, branchID, quoteID uuid.UUID) error
}

/*
 * boughtProducts names, among the products a doubtful line was matched to or offered, those the
 * client bought before. It only labels and orders the options: the match stays the seller's.
 */
func (s *RFQService) boughtProducts(ctx context.Context, q repository.Querier, tenant domain.Tenant,
	quote *domain.Quote, items []domain.QuoteItem,
	alternatives map[uuid.UUID][]domain.QuoteItemAlternative,
) ([]uuid.UUID, error) {
	lister, ok := s.quotes.(boughtProductLister)
	if !ok || quote.ClientID == nil {
		return nil, nil
	}
	seen := map[uuid.UUID]bool{}
	productIDs := make([]uuid.UUID, 0)
	add := func(id *uuid.UUID) {
		if id != nil && !seen[*id] {
			seen[*id] = true
			productIDs = append(productIDs, *id)
		}
	}
	for _, item := range items {
		if item.MatchStatus == domain.ItemMatchStatusMatched {
			continue
		}
		add(item.ProductID)
		for _, alternative := range alternatives[item.ID] {
			add(alternative.ProductID)
		}
	}
	return lister.ListBoughtProductIDs(ctx, q, tenant, *quote.ClientID, quote.ID, productIDs)
}

// learnedItems credits each line whose wording is an approved learned synonym of its product with
// the corrections that taught it, the way the correction memory spells a phrase.
func (s *RFQService) learnedItems(ctx context.Context, q repository.Querier, accountID uuid.UUID,
	items []domain.QuoteItem,
) (map[uuid.UUID]int, error) {
	if s.learnedSynonyms == nil {
		return nil, nil
	}
	productIDs := make([]uuid.UUID, 0, len(items))
	for _, item := range items {
		if item.ProductID != nil {
			productIDs = append(productIDs, *item.ProductID)
		}
	}
	synonyms, err := s.learnedSynonyms.ListLearnedByProductIDs(ctx, q, accountID, productIDs)
	if err != nil {
		return nil, err
	}
	learned := map[uuid.UUID]int{}
	for _, item := range items {
		if item.ProductID == nil {
			continue
		}
		wording := normalizePhrase(item.RequestedDescription)
		for _, synonym := range synonyms[*item.ProductID] {
			if synonym.LearnedSupport != nil && normalizePhrase(synonym.Term) == wording {
				learned[item.ID] = *synonym.LearnedSupport
				break
			}
		}
	}
	return learned, nil
}

// normalizePhrase lower-cases a phrase and collapses its whitespace, as correction memory does.
func normalizePhrase(value string) string {
	return strings.ToLower(strings.Join(strings.Fields(value), " "))
}

// ConfirmSuggested settles the chosen ambiguous lines with the product each was proposed, in one
// step, and returns the lines it settled. A line with no proposed product is left for the seller.
func (s *RFQService) ConfirmSuggested(ctx context.Context, tenant domain.Tenant, quoteID uuid.UUID,
	itemIDs []uuid.UUID,
	projection ...*domain.QuoteEditSnapshot,
) ([]uuid.UUID, error) {
	confirmer, ok := s.quotes.(suggestedLineConfirmer)
	if !ok {
		return nil, fmt.Errorf("%w: confirming suggested lines is not wired", domain.ErrNotConfigured)
	}
	if err := requireBranch(tenant, "confirming suggested lines"); err != nil {
		return nil, err
	}
	if len(itemIDs) == 0 {
		return nil, fmt.Errorf("%w: no lines to confirm", domain.ErrInvalidInput)
	}
	var settled []uuid.UUID
	err := s.editQuote(ctx, tenant, quoteID, projection, func(q repository.Querier) error {
		quote, err := s.quotes.ClaimForEdit(ctx, q, tenant.AccountID, tenant.BranchID, quoteID)
		if err != nil {
			return err
		}
		if err := requireEditableLines(*quote); err != nil {
			return err
		}
		version, err := s.quotes.GetCurrentVersion(ctx, q, tenant.AccountID, tenant.BranchID, quote.ID)
		if err != nil {
			return err
		}
		if version.IsImmutable {
			return domain.ErrImmutable
		}
		if settled, err = confirmer.ConfirmSuggested(ctx, q, tenant.AccountID, version.ID, itemIDs); err != nil {
			return err
		}
		return s.recalculateVersionTotal(ctx, q, tenant, version.ID)
	})
	if err != nil {
		return nil, err
	}
	return settled, nil
}

// MarkContacted records that the seller already wrote to the client outside Coti, which clears the
// quote's follow-up flag and restarts the time before it is raised again.
func (s *RFQService) MarkContacted(ctx context.Context, tenant domain.Tenant, quoteID uuid.UUID) error {
	toucher, ok := s.quotes.(quoteActivityToucher)
	if !ok {
		return fmt.Errorf("%w: marking a client contacted is not wired", domain.ErrNotConfigured)
	}
	if err := requireBranch(tenant, "marking a client contacted"); err != nil {
		return err
	}
	return s.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
		return toucher.TouchActivity(ctx, q, tenant.AccountID, tenant.BranchID, quoteID)
	})
}
