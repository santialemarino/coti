package services

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/santialemarino/coti/apps/api/internal/config"
	"github.com/santialemarino/coti/apps/api/internal/domain"
	"github.com/santialemarino/coti/apps/api/internal/repository"
)

type fakeSuggestionStore struct {
	bases []domain.AlternativeSuggestionBase
	links []domain.ProductAlternative
	set   []domain.AlternativeSuggestionApproval
	limit int
	// conflict makes every insert lose to a link another write stored first.
	conflict bool
}

func (f *fakeSuggestionStore) ListSuggestionBases(
	_ context.Context, _ repository.Querier, _, _ uuid.UUID, _ *uuid.UUID, limit, _ int,
) ([]domain.AlternativeSuggestionBase, error) {
	f.limit = limit
	return f.bases, nil
}

func (f *fakeSuggestionStore) ListLinksByBaseProductIDs(
	context.Context, repository.Querier, uuid.UUID, []uuid.UUID,
) ([]domain.ProductAlternative, error) {
	return f.links, nil
}

func (f *fakeSuggestionStore) AddRecommendationIfVacant(
	_ context.Context, _ repository.Querier, _, base, alternative uuid.UUID, kind domain.ProductAlternativeType,
) (bool, error) {
	if f.conflict {
		return false, nil
	}
	f.set = append(f.set, domain.AlternativeSuggestionApproval{ProductID: base, AlternativeID: alternative, Type: kind})
	return true, nil
}

type fakeSuggestionProducts map[uuid.UUID]domain.Product

func (f fakeSuggestionProducts) GetByIDs(
	context.Context, repository.Querier, uuid.UUID, []uuid.UUID,
) (map[uuid.UUID]domain.Product, error) {
	return f, nil
}

type fakeSuggestionPrices map[uuid.UUID]domain.BranchPrice

func (f fakeSuggestionPrices) GetCurrentByProductIDs(
	context.Context, repository.Querier, uuid.UUID, uuid.UUID, []uuid.UUID,
) (map[uuid.UUID]domain.BranchPrice, error) {
	return f, nil
}

type fakeAlternativeReviewer struct {
	verdicts [][]int
	items    []domain.AlternativeReviewItem
	account  uuid.UUID
}

func (f *fakeAlternativeReviewer) Review(ctx context.Context, items []domain.AlternativeReviewItem) ([][]int, error) {
	f.items = items
	f.account = domain.AIUsageScopeFrom(ctx).AccountID
	return f.verdicts, nil
}

func suggested(name string) domain.SuggestedProduct {
	return domain.SuggestedProduct{ID: uuid.New(), Name: name}
}

func suggestionConfig(batch int) config.CatalogConfig {
	return config.CatalogConfig{AlternativeSuggestionBatch: batch, AlternativeSuggestionCandidates: 3}
}

// The suggestion for a slot is the nearest candidate the review kept, whatever order it named them in;
// a product the review did not answer, or answered with nothing, suggests nothing.
func TestCatalogAlternativeSuggestionService_Suggest_PicksTheNearestKeptCandidatePerSlot(t *testing.T) {
	cement := domain.AlternativeSuggestionBase{
		Product: suggested("Cemento Loma Negra 25kg"),
		Economy: []domain.SuggestedProduct{suggested("Cemento Holcim (P)"), suggested("Cemento Holcim")},
		Premium: []domain.SuggestedProduct{suggested("Revoque fino"), suggested("Cemento premium")},
	}
	sand := domain.AlternativeSuggestionBase{Product: suggested("Arena"),
		Economy: []domain.SuggestedProduct{suggested("Arena fina")}}
	lime := domain.AlternativeSuggestionBase{Product: suggested("Cal"),
		Premium: []domain.SuggestedProduct{suggested("Cemento")}}
	store := &fakeSuggestionStore{bases: []domain.AlternativeSuggestionBase{cement, sand, lime}}
	reviewer := &fakeAlternativeReviewer{verdicts: [][]int{{1, 0, 3}, nil, {}}}
	service := NewCatalogAlternativeSuggestionService(&fakeDB{}, store, fakeSuggestionProducts{},
		fakeSuggestionPrices{}, reviewer, suggestionConfig(3))

	page, err := service.Suggest(context.Background(), branchTenant(), nil)
	if err != nil {
		t.Fatalf("Suggest() = %v", err)
	}

	if len(page.Suggestions) != 1 {
		t.Fatalf("suggestions = %d, want only the cement", len(page.Suggestions))
	}
	got := page.Suggestions[0]
	if got.Economy == nil || got.Economy.ID != cement.Economy[0].ID {
		t.Errorf("economy = %+v, want the nearest kept one", got.Economy)
	}
	if got.Premium == nil || got.Premium.ID != cement.Premium[1].ID {
		t.Errorf("premium = %+v, want the cement, not the plaster the review dropped", got.Premium)
	}
	if len(reviewer.items[0].Candidates) != 4 || reviewer.account != testAccountID {
		t.Errorf("review saw %d candidates for account %v, want both slots for the tenant",
			len(reviewer.items[0].Candidates), reviewer.account)
	}
	if page.Reviewed != 3 || page.NextAfter == nil || *page.NextAfter != lime.Product.ID {
		t.Errorf("reviewed %d, next after %v; a full batch continues after its last product", page.Reviewed, page.NextAfter)
	}
	if store.limit != 3 {
		t.Errorf("batch read = %d, want the configured 3", store.limit)
	}
}

func TestCatalogAlternativeSuggestionService_Suggest_IsAdminOnlyAndOffWithoutAReviewer(t *testing.T) {
	seller := branchTenant()
	seller.Role = domain.UserRoleSeller
	on := NewCatalogAlternativeSuggestionService(&fakeDB{}, &fakeSuggestionStore{}, fakeSuggestionProducts{},
		fakeSuggestionPrices{}, &fakeAlternativeReviewer{}, suggestionConfig(50))
	if _, err := on.Suggest(context.Background(), seller, nil); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("seller = %v, want forbidden", err)
	}
	for name, service := range map[string]*CatalogAlternativeSuggestionService{
		"no reviewer": NewCatalogAlternativeSuggestionService(&fakeDB{}, &fakeSuggestionStore{},
			fakeSuggestionProducts{}, fakeSuggestionPrices{}, nil, suggestionConfig(50)),
		"zero batch": NewCatalogAlternativeSuggestionService(&fakeDB{}, &fakeSuggestionStore{},
			fakeSuggestionProducts{}, fakeSuggestionPrices{}, &fakeAlternativeReviewer{}, suggestionConfig(0)),
	} {
		if _, err := service.Suggest(context.Background(), branchTenant(), nil); !errors.Is(err, domain.ErrNotConfigured) {
			t.Errorf("%s = %v, want not configured", name, err)
		}
	}
	page, err := on.Suggest(context.Background(), branchTenant(), nil)
	if err != nil || page.NextAfter != nil || len(page.Suggestions) != 0 {
		t.Errorf("empty catalog = %+v, %v; want an empty last page", page, err)
	}
}

// An approval is stored only while it still holds; anything that changed since the suggestion is
// skipped and reported, never forced.
func TestCatalogAlternativeSuggestionService_Approve_StoresOnlyWhatStillHolds(t *testing.T) {
	family, subgroup, unit := uuid.New(), uuid.New(), "bolsa"
	product := func(active bool) (uuid.UUID, domain.Product) {
		id := uuid.New()
		return id, domain.Product{ID: id, FamilyID: &family, SubgroupID: &subgroup, Unit: &unit, IsActive: active}
	}
	base, baseProduct := product(true)
	cheaper, cheaperProduct := product(true)
	dearer, dearerProduct := product(true)
	inactive, inactiveProduct := product(false)
	alsoCheaper, alsoCheaperProduct := product(true)
	cheapest, cheapestProduct := product(true)
	dollars, dollarsProduct := product(true)
	filled, filledProduct := product(true)
	otherUnit, otherUnitProduct := product(true)
	litres := "litro"
	otherUnitProduct.Unit = &litres
	price := func(id uuid.UUID, amount int64, currency string) domain.BranchPrice {
		return domain.BranchPrice{ProductID: id, Price: decimal.NewFromInt(amount), Currency: currency}
	}
	store := &fakeSuggestionStore{links: []domain.ProductAlternative{
		{BaseProductID: filled, AlternativeProductID: cheaper, Type: domain.ProductAlternativeEconomy},
	}}
	service := NewCatalogAlternativeSuggestionService(&fakeDB{}, store,
		fakeSuggestionProducts{base: baseProduct, cheaper: cheaperProduct, dearer: dearerProduct,
			inactive: inactiveProduct, alsoCheaper: alsoCheaperProduct, cheapest: cheapestProduct, dollars: dollarsProduct, filled: filledProduct, otherUnit: otherUnitProduct},
		fakeSuggestionPrices{base: price(base, 100, "ARS"), cheaper: price(cheaper, 80, "ARS"),
			dearer: price(dearer, 130, "ARS"), inactive: price(inactive, 150, "ARS"), alsoCheaper: price(alsoCheaper, 90, "ARS"),
			filled: price(filled, 120, "ARS"), otherUnit: price(otherUnit, 60, "ARS"),
			cheapest: price(cheapest, 60, "ARS"), dollars: price(dollars, 120, "USD")},
		nil, suggestionConfig(0))
	economy, premium := domain.ProductAlternativeEconomy, domain.ProductAlternativePremium

	result, err := service.Approve(context.Background(), branchTenant(), []domain.AlternativeSuggestionApproval{
		{ProductID: base, Type: economy, AlternativeID: cheaper},
		{ProductID: base, Type: economy, AlternativeID: alsoCheaper}, // slot just taken in this request
		{ProductID: base, Type: premium, AlternativeID: inactive},    // no longer active
		{ProductID: base, Type: premium, AlternativeID: cheapest},    // a premium that costs less
		{ProductID: base, Type: premium, AlternativeID: dollars},     // priced in another currency
		{ProductID: filled, Type: economy, AlternativeID: dearer},    // slot filled meanwhile
		{ProductID: dearer, Type: economy, AlternativeID: otherUnit}, // another unit
		{ProductID: base, Type: premium, AlternativeID: dearer},
	})
	if err != nil {
		t.Fatalf("Approve() = %v", err)
	}
	if result.Approved != 2 || len(store.set) != 2 || store.set[1].AlternativeID != dearer {
		t.Errorf("approved %d (%+v), want the cheaper economy and the dearer premium", result.Approved, store.set)
	}
	if len(result.Skipped) != 6 {
		t.Errorf("skipped %d, want the six that no longer hold", len(result.Skipped))
	}
}

// An insert that loses to a link stored meanwhile is reported as skipped, not as approved.
func TestCatalogAlternativeSuggestionService_Approve_SkipsWhatAnotherWriteStoredFirst(t *testing.T) {
	family, subgroup, unit := uuid.New(), uuid.New(), "bolsa"
	base, alternative := uuid.New(), uuid.New()
	products := fakeSuggestionProducts{}
	for _, id := range []uuid.UUID{base, alternative} {
		products[id] = domain.Product{ID: id, FamilyID: &family, SubgroupID: &subgroup, Unit: &unit, IsActive: true}
	}
	store := &fakeSuggestionStore{conflict: true}
	service := NewCatalogAlternativeSuggestionService(&fakeDB{}, store, products, fakeSuggestionPrices{
		base:        {ProductID: base, Price: decimal.NewFromInt(100), Currency: "ARS"},
		alternative: {ProductID: alternative, Price: decimal.NewFromInt(80), Currency: "ARS"},
	}, nil, suggestionConfig(0))

	result, err := service.Approve(context.Background(), branchTenant(), []domain.AlternativeSuggestionApproval{
		{ProductID: base, Type: domain.ProductAlternativeEconomy, AlternativeID: alternative},
	})
	if err != nil || result.Approved != 0 || len(result.Skipped) != 1 {
		t.Errorf("Approve() = %+v, %v; want the lost insert skipped", result, err)
	}
}
