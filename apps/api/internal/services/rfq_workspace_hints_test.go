package services

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/santialemarino/coti/apps/api/internal/domain"
	"github.com/santialemarino/coti/apps/api/internal/repository"
)

type fakeBoughtQuotes struct {
	*fakeQuoteDrafts
	asked []uuid.UUID
}

func (f *fakeBoughtQuotes) ListBoughtProductIDs(_ context.Context, _ repository.Querier, _ domain.Tenant,
	_, _ uuid.UUID, productIDs []uuid.UUID,
) ([]uuid.UUID, error) {
	f.asked = productIDs
	return productIDs[:1], nil
}

// Only the products offered on lines still to settle are looked up, and only for a known client.
func TestRFQService_BoughtProductsAsksOnlyForUnsettledLines(t *testing.T) {
	t.Parallel()
	h := newRFQHarness(nil)
	quotes := &fakeBoughtQuotes{fakeQuoteDrafts: h.quotes}
	h.service.quotes = quotes
	matched, doubtful, offered := uuid.New(), uuid.New(), uuid.New()
	ambiguous := uuid.New()
	items := []domain.QuoteItem{
		{ID: uuid.New(), ProductID: &matched, MatchStatus: domain.ItemMatchStatusMatched},
		{ID: ambiguous, ProductID: &doubtful, MatchStatus: "AMBIGUOUS"},
	}
	alternatives := map[uuid.UUID][]domain.QuoteItemAlternative{ambiguous: {{ProductID: &offered}}}
	clientID := uuid.New()

	bought, err := h.service.boughtProducts(context.Background(), nil, rfqTenant(),
		&domain.Quote{ID: testQuoteID, ClientID: &clientID}, items, alternatives)
	if err != nil {
		t.Fatalf("boughtProducts() = %v", err)
	}
	if len(quotes.asked) != 2 || quotes.asked[0] != doubtful || quotes.asked[1] != offered {
		t.Errorf("asked = %v, want the doubtful line's product and its offer only", quotes.asked)
	}
	if len(bought) != 1 {
		t.Errorf("bought = %v, want what the lister returned", bought)
	}

	quotes.asked = nil
	if bought, err = h.service.boughtProducts(context.Background(), nil, rfqTenant(),
		&domain.Quote{ID: testQuoteID}, items, alternatives); err != nil || bought != nil || quotes.asked != nil {
		t.Errorf("without a client = %v, %v (asked %v); want nothing looked up", bought, err, quotes.asked)
	}
}

func TestRFQService_ConfirmSuggestedRefusesAnEmptyList(t *testing.T) {
	t.Parallel()
	h := newRFQHarness(nil)
	h.service.quotes = &fakeSuggestedConfirmer{fakeQuoteDrafts: h.quotes}
	if _, err := h.service.ConfirmSuggested(context.Background(), rfqTenant(), testQuoteID,
		nil); !errors.Is(err, domain.ErrInvalidInput) {
		t.Errorf("ConfirmSuggested(nil) = %v, want invalid input", err)
	}
}

type fakeSuggestedConfirmer struct {
	*fakeQuoteDrafts
}

func (f *fakeSuggestedConfirmer) ConfirmSuggested(context.Context, repository.Querier, uuid.UUID,
	uuid.UUID, []uuid.UUID,
) ([]uuid.UUID, error) {
	return nil, nil
}
