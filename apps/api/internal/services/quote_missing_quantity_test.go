package services

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/santialemarino/coti/apps/api/internal/domain"
)

func TestQuoteService_AcceptMaterials_RefusesMissingQuantitiesBeforePricing(t *testing.T) {
	for _, quantity := range []string{"0", "-1"} {
		t.Run(quantity, func(t *testing.T) {
			product := uuid.New()
			f := newQuoteFixture([]domain.QuoteItem{pricedLine(product, quantity), pricedLine(product, "0"), pricedLine(product, "2")},
				map[uuid.UUID]domain.BranchPrice{product: branchPrice(product, "10", nil)})
			_, err := f.service.AcceptMaterials(context.Background(), f.tenant, f.quoteID)
			if !errors.Is(err, domain.ErrInvalidInput) || domain.CodeOf(err) != "QUOTE_ITEM_QUANTITY_MISSING" {
				t.Fatalf("error=%v, code=%s, status=%s; want missing-quantity refusal", err, domain.CodeOf(err), f.quotes.quote.CurrentStatus)
			}
			if !strings.Contains(err.Error(), "2 lines have no quantity") {
				t.Fatalf("missing quantity count: %v", err)
			}
			if f.quotes.quote.CurrentStatus != domain.QuoteStatusDraft || len(f.quotes.writesInsideTx) != 0 {
				t.Fatal("missing quantities changed the draft before refusal")
			}
			for i := range f.quotes.items {
				f.quotes.items[i].Quantity = decimal.NewFromInt(2)
			}
			priced, err := f.service.AcceptMaterials(context.Background(), f.tenant, f.quoteID)
			if err != nil || priced.Quote.CurrentStatus != domain.QuoteStatusQuoted {
				t.Fatalf("corrected quantities did not approve: %v", err)
			}
		})
	}
}
