package services

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/santialemarino/coti/apps/api/internal/config"
	"github.com/santialemarino/coti/apps/api/internal/domain"
	"github.com/santialemarino/coti/apps/api/internal/repository"
)

type fakeSynonymSuggestions struct {
	suggestion *domain.LearnedSynonymSuggestion
	minSupport int
	limit      int
	dismissed  uuid.UUID
}

func (f *fakeSynonymSuggestions) ListSynonymSuggestions(
	_ context.Context, _ repository.Querier, _ uuid.UUID, minSupport, limit int,
) ([]domain.LearnedSynonymSuggestion, error) {
	f.minSupport, f.limit = minSupport, limit
	return nil, nil
}

func (f *fakeSynonymSuggestions) GetSynonymSuggestionForUpdate(
	_ context.Context, _ repository.Querier, _, _ uuid.UUID, minSupport int,
) (*domain.LearnedSynonymSuggestion, error) {
	f.minSupport = minSupport
	if f.suggestion == nil {
		return nil, domain.ErrNotFound
	}
	return f.suggestion, nil
}

func (f *fakeSynonymSuggestions) DismissSynonymSuggestion(
	_ context.Context, _ repository.Querier, _, memoryID uuid.UUID,
) error {
	f.dismissed = memoryID
	return nil
}

type fakeLearnedSynonyms struct {
	product uuid.UUID
	term    string
	support int
}

func (f *fakeLearnedSynonyms) CreateLearned(
	_ context.Context, _ repository.Querier, _, productID uuid.UUID, term string, support int,
) (*domain.ProductSynonym, error) {
	f.product, f.term, f.support = productID, term, support
	return &domain.ProductSynonym{ProductID: productID, Term: term, Source: domain.SynonymSourceLearned,
		LearnedSupport: &support}, nil
}

func TestLearnedSynonymService_Approve_StoresThePhraseWithItsSupport(t *testing.T) {
	product := uuid.New()
	corrections := &fakeSynonymSuggestions{suggestion: &domain.LearnedSynonymSuggestion{
		MemoryID: uuid.New(), Term: "\tcemento  del gris ", Support: 4, ProductID: product}}
	synonyms := &fakeLearnedSynonyms{}
	service := NewLearnedSynonymService(&fakeDB{}, corrections, synonyms,
		config.QuoteCorrectionConfig{SynonymMinSupport: 3}, 200)

	if _, err := service.Approve(context.Background(), branchTenant(), corrections.suggestion.MemoryID); err != nil {
		t.Fatalf("Approve() = %v", err)
	}
	if synonyms.product != product || synonyms.term != "cemento del gris" || synonyms.support != 4 {
		t.Errorf("stored %+v, want the phrase on its product with four corrections", synonyms)
	}
	if corrections.minSupport != 3 {
		t.Errorf("checked against %d corrections, want the configured 3", corrections.minSupport)
	}

	corrections.suggestion = nil
	if _, err := service.Approve(context.Background(), branchTenant(), uuid.New()); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("a settled suggestion = %v, want not found", err)
	}
}

func TestLearnedSynonymService_IsAdminOnly(t *testing.T) {
	seller := branchTenant()
	seller.Role = domain.UserRoleSeller
	corrections := &fakeSynonymSuggestions{}
	service := NewLearnedSynonymService(&fakeDB{}, corrections, &fakeLearnedSynonyms{},
		config.QuoteCorrectionConfig{SynonymMinSupport: 3}, 200)

	if _, err := service.List(context.Background(), seller); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("List() as a seller = %v, want forbidden", err)
	}
	if _, err := service.Approve(context.Background(), seller, uuid.New()); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("Approve() as a seller = %v, want forbidden", err)
	}
	if err := service.Dismiss(context.Background(), seller, uuid.New()); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("Dismiss() as a seller = %v, want forbidden", err)
	}
	if _, err := service.List(context.Background(), branchTenant()); err != nil || corrections.limit != 200 {
		t.Errorf("List() as an admin = %v with limit %d, want the configured 200", err, corrections.limit)
	}
}

type fakeLearnedLister map[uuid.UUID][]domain.ProductSynonym

func (f fakeLearnedLister) ListLearnedByProductIDs(
	context.Context, repository.Querier, uuid.UUID, []uuid.UUID,
) (map[uuid.UUID][]domain.ProductSynonym, error) {
	return f, nil
}

// A line is credited to a learned synonym only when its wording is that synonym, case and spacing
// aside, on the same product.
func TestRFQService_LearnedItems_CreditsLinesWordedAsALearnedSynonym(t *testing.T) {
	cement, sand := uuid.New(), uuid.New()
	four := 4
	service := (&RFQService{}).WithLearnedSynonyms(fakeLearnedLister{
		cement: {{ProductID: cement, Term: "cemento del gris", Source: domain.SynonymSourceLearned, LearnedSupport: &four}},
	})
	worded := domain.QuoteItem{ID: uuid.New(), ProductID: &cement, RequestedDescription: "  Cemento   DEL gris "}
	otherWording := domain.QuoteItem{ID: uuid.New(), ProductID: &cement, RequestedDescription: "cemento"}
	otherProduct := domain.QuoteItem{ID: uuid.New(), ProductID: &sand, RequestedDescription: "cemento del gris"}
	unmatched := domain.QuoteItem{ID: uuid.New(), RequestedDescription: "cemento del gris"}

	learned, err := service.learnedItems(context.Background(), nil, testAccountID,
		[]domain.QuoteItem{worded, otherWording, otherProduct, unmatched})
	if err != nil {
		t.Fatalf("learnedItems() = %v", err)
	}
	if len(learned) != 1 || learned[worded.ID] != 4 {
		t.Errorf("learned = %v, want only the line worded as the synonym, from four corrections", learned)
	}
}
