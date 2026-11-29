package services

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/santialemarino/coti/apps/api/internal/config"
	"github.com/santialemarino/coti/apps/api/internal/domain"
	"github.com/santialemarino/coti/apps/api/internal/repository"
)

// suggestionStore is the alternatives surface the suggestion service needs.
type suggestionStore interface {
	ListSuggestionBases(ctx context.Context, q repository.Querier, accountID, branchID uuid.UUID, after *uuid.UUID, limit, perSlot int) ([]domain.AlternativeSuggestionBase, error)
	ListLinksByBaseProductIDs(ctx context.Context, q repository.Querier, accountID uuid.UUID, baseProductIDs []uuid.UUID) ([]domain.ProductAlternative, error)
	AddRecommendationIfVacant(ctx context.Context, q repository.Querier, accountID, baseProductID, alternativeProductID uuid.UUID, alternativeType domain.ProductAlternativeType) (bool, error)
}

// suggestionPriceReader reads the prices in force at a branch.
type suggestionPriceReader interface {
	GetCurrentByProductIDs(ctx context.Context, q repository.Querier, accountID, branchID uuid.UUID, productIDs []uuid.UUID) (map[uuid.UUID]domain.BranchPrice, error)
}

// CatalogAlternativeSuggestionService proposes ECONOMY and PREMIUM catalog alternatives for the
// products that have none, and stores the ones an administrator approves.
type CatalogAlternativeSuggestionService struct {
	db           tenantTxRunner
	alternatives suggestionStore
	products     recommendationProductReader
	prices       suggestionPriceReader
	reviewer     domain.AlternativeReviewer
	batch        int
	perSlot      int
}

// NewCatalogAlternativeSuggestionService builds the service; a nil reviewer or a zero batch turns
// the suggestions off.
func NewCatalogAlternativeSuggestionService(
	db tenantTxRunner, alternatives suggestionStore, products recommendationProductReader,
	prices suggestionPriceReader, reviewer domain.AlternativeReviewer, cfg config.CatalogConfig,
) *CatalogAlternativeSuggestionService {
	return &CatalogAlternativeSuggestionService{db: db, alternatives: alternatives, products: products,
		prices: prices, reviewer: reviewer, batch: cfg.AlternativeSuggestionBatch,
		perSlot: cfg.AlternativeSuggestionCandidates}
}

// Suggest reviews the next batch of products after the given one and returns, for each, the
// nearest compatible candidate per empty slot that the review judged the same kind of product.
func (s *CatalogAlternativeSuggestionService) Suggest(
	ctx context.Context, tenant domain.Tenant, after *uuid.UUID,
) (*domain.AlternativeSuggestionPage, error) {
	if !tenant.IsAdmin() {
		return nil, domain.ErrForbidden
	}
	if err := requireBranch(tenant, "alternative suggestions"); err != nil {
		return nil, err
	}
	if s.reviewer == nil || s.batch <= 0 {
		return nil, domain.ErrNotConfigured
	}

	var bases []domain.AlternativeSuggestionBase
	if err := s.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
		var err error
		bases, err = s.alternatives.ListSuggestionBases(ctx, q, tenant.AccountID, tenant.BranchID,
			after, s.batch, s.perSlot)
		return err
	}); err != nil {
		return nil, err
	}

	page := &domain.AlternativeSuggestionPage{Reviewed: len(bases)}
	if len(bases) == s.batch {
		last := bases[len(bases)-1].Product.ID
		page.NextAfter = &last
	}
	if len(bases) == 0 {
		return page, nil
	}

	items := make([]domain.AlternativeReviewItem, len(bases))
	for i, base := range bases {
		items[i] = domain.AlternativeReviewItem{Base: base.Product,
			Candidates: append(append([]domain.SuggestedProduct{}, base.Economy...), base.Premium...)}
	}
	verdicts, err := s.reviewer.Review(domain.WithAIAccount(ctx, tenant), items)
	if err != nil {
		return nil, fmt.Errorf("%w: alternative review: %v", domain.ErrAIUnavailable, err)
	}
	for i, base := range bases {
		// Candidates arrive nearest first, so the lowest kept index of each slot is its suggestion.
		economy, premium := len(base.Economy), len(base.Premium)
		for _, kept := range verdicts[i] {
			if kept < len(base.Economy) {
				economy = min(economy, kept)
			} else {
				premium = min(premium, kept-len(base.Economy))
			}
		}
		suggestion := domain.AlternativeSuggestion{Product: base.Product}
		if economy < len(base.Economy) {
			suggestion.Economy = &base.Economy[economy]
		}
		if premium < len(base.Premium) {
			suggestion.Premium = &base.Premium[premium]
		}
		if suggestion.Economy != nil || suggestion.Premium != nil {
			page.Suggestions = append(page.Suggestions, suggestion)
		}
	}
	return page, nil
}

// Approve stores the approved suggestions in one transaction. One that no longer holds — its slot
// was filled meanwhile, the two products are already linked, or the pair stopped meeting the
// catalog's alternative rule at the branch's current prices — is skipped, never forced.
func (s *CatalogAlternativeSuggestionService) Approve(
	ctx context.Context, tenant domain.Tenant, approvals []domain.AlternativeSuggestionApproval,
) (*domain.AlternativeSuggestionApprovalResult, error) {
	if !tenant.IsAdmin() {
		return nil, domain.ErrForbidden
	}
	if err := requireBranch(tenant, "alternative suggestions"); err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, 0, 2*len(approvals))
	bases := make([]uuid.UUID, 0, len(approvals))
	for _, approval := range approvals {
		if !isRecommendationType(approval.Type) {
			return nil, fmt.Errorf("%w: suggestion type must be ECONOMY or PREMIUM", domain.ErrInvalidInput)
		}
		if approval.ProductID == approval.AlternativeID {
			return nil, fmt.Errorf("%w: a product cannot be its own alternative", domain.ErrInvalidInput)
		}
		ids = append(ids, approval.ProductID, approval.AlternativeID)
		bases = append(bases, approval.ProductID)
	}

	result := &domain.AlternativeSuggestionApprovalResult{}
	err := s.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
		products, err := s.products.GetByIDs(ctx, q, tenant.AccountID, ids)
		if err != nil {
			return err
		}
		prices, err := s.prices.GetCurrentByProductIDs(ctx, q, tenant.AccountID, tenant.BranchID, ids)
		if err != nil {
			return err
		}
		links, err := s.alternatives.ListLinksByBaseProductIDs(ctx, q, tenant.AccountID, bases)
		if err != nil {
			return err
		}
		taken := map[[2]string]bool{}
		for _, link := range links {
			taken[[2]string{link.BaseProductID.String(), string(link.Type)}] = true
			taken[[2]string{link.BaseProductID.String(), link.AlternativeProductID.String()}] = true
		}
		for _, approval := range approvals {
			slot := [2]string{approval.ProductID.String(), string(approval.Type)}
			pair := [2]string{approval.ProductID.String(), approval.AlternativeID.String()}
			base, baseFound := products[approval.ProductID]
			alternative, altFound := products[approval.AlternativeID]
			if taken[slot] || taken[pair] || !baseFound || !altFound || !base.IsActive ||
				!alternative.IsActive || !compatibleRecommendation(base, alternative) ||
				!suggestionPriced(approval.Type, prices, approval.ProductID, approval.AlternativeID) {
				result.Skipped = append(result.Skipped, approval)
				continue
			}
			added, err := s.alternatives.AddRecommendationIfVacant(ctx, q, tenant.AccountID,
				approval.ProductID, approval.AlternativeID, approval.Type)
			if err != nil {
				return err
			}
			if !added {
				result.Skipped = append(result.Skipped, approval)
				continue
			}
			taken[slot], taken[pair] = true, true
			result.Approved++
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// suggestionPriced holds rule 81's price half at the branch: both priced, in one currency, the
// economy strictly cheaper and the premium strictly dearer.
func suggestionPriced(
	kind domain.ProductAlternativeType, prices map[uuid.UUID]domain.BranchPrice, baseID, altID uuid.UUID,
) bool {
	base, baseFound := prices[baseID]
	alternative, altFound := prices[altID]
	if !baseFound || !altFound || base.Currency != alternative.Currency {
		return false
	}
	return validRecommendationPrice(kind, decimal.NewNullDecimal(base.Price),
		decimal.NewNullDecimal(alternative.Price))
}
