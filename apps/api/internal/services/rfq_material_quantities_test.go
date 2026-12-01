package services

import (
	"testing"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/santialemarino/coti/apps/api/internal/domain"
)

func TestConsolidateMaterialQuantities(t *testing.T) {
	unit, reason := "balde", "Cantidad explícita: 2"
	product := uuid.New()
	base := domain.QuoteItem{ID: uuid.New(), ProductID: &product, Unit: &unit, Quantity: decimal.NewFromInt(2),
		MatchStatus: domain.ItemMatchStatusMatched, QuantityRationale: &reason, ConfidenceScore: decimal.NewNullDecimal(decimal.NewFromInt(1))}
	for _, tc := range []struct {
		name, text, want string
		edit             func(*domain.QuoteItem, *domain.NewQuoteItem)
		review           bool
	}{
		{name: "add", text: "Agregá otros 2 baldes de hidrófugo", want: "4"},
		{name: "replace", text: "Dejalo en 3 baldes de hidrófugo", want: "3"},
		{name: "fraction", text: "Sumale 0,5 baldes de hidrófugo", want: "2.5"},
		{name: "ambiguous", text: "2 baldes de hidrófugo", review: true},
		{name: "question", text: "¿Agregá otros 2 baldes?", review: true},
		{name: "negation", text: "No agregues otros 2 baldes", review: true},
		{name: "conditions", text: "Agregá otros 2 baldes con otro descuento", review: true},
		{name: "seller quantity", text: "Agregá otros 2 baldes", review: true, edit: func(old *domain.QuoteItem, _ *domain.NewQuoteItem) { old.QuantityRationale = nil }},
		{name: "seller product", text: "Agregá otros 2 baldes", review: true, edit: func(old *domain.QuoteItem, _ *domain.NewQuoteItem) { old.ConfidenceScore.Valid = false }},
		{name: "incompatible unit", text: "Agregá otros 2 kg", review: true, edit: func(_ *domain.QuoteItem, item *domain.NewQuoteItem) { unit := "kg"; item.Unit = &unit }},
		{name: "unresolved match", text: "Agregá otros 2 baldes", review: true, edit: func(_ *domain.QuoteItem, item *domain.NewQuoteItem) {
			item.MatchStatus = domain.ItemMatchStatusAmbiguous
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			old := base
			quantity := "2"
			if tc.name == "replace" {
				quantity = "3"
			}
			if tc.name == "fraction" {
				quantity = "0.5"
			}
			item := domain.NewQuoteItem{ID: uuid.New(), ProductID: &product, Unit: &unit,
				RequestedDescription: tc.text, Quantity: decimal.RequireFromString(quantity), MatchStatus: domain.ItemMatchStatusMatched,
				QuantityRationale: &reason, ConfidenceScore: base.ConfidenceScore}
			if tc.edit != nil {
				tc.edit(&old, &item)
			}
			created, changes, err := consolidateMaterialQuantities([]domain.QuoteItem{old}, []domain.NewQuoteItem{item}, tc.text, nil)
			if err != nil {
				t.Fatal(err)
			}
			if tc.review {
				if len(changes) != 0 || len(created) != 1 || created[0].MatchStatus != domain.ItemMatchStatusAmbiguous {
					t.Fatalf("created/changes=%+v/%+v; want review without mutation", created, changes)
				}
				return
			}
			if len(created) != 0 || len(changes) != 1 || changes[0].AfterQuantity.String() != tc.want || !changes[0].BeforeQuantity.Equal(base.Quantity) {
				t.Fatalf("created/changes=%+v/%+v", created, changes)
			}
		})
	}
}

func TestConsolidateMaterialQuantities_KeepsDistinctProductsAndMultipleCandidates(t *testing.T) {
	unit, reason := "balde", "Cantidad explícita"
	product, other := uuid.New(), uuid.New()
	base := domain.QuoteItem{ID: uuid.New(), ProductID: &product, Unit: &unit, Quantity: decimal.NewFromInt(2), MatchStatus: domain.ItemMatchStatusMatched, QuantityRationale: &reason, ConfidenceScore: decimal.NewNullDecimal(decimal.NewFromInt(1))}
	item := domain.NewQuoteItem{ID: uuid.New(), ProductID: &other, Unit: &unit, Quantity: decimal.NewFromInt(2), MatchStatus: domain.ItemMatchStatusMatched}
	created, changes, err := consolidateMaterialQuantities([]domain.QuoteItem{base}, []domain.NewQuoteItem{item}, "Agregá otros 2 baldes", nil)
	if err != nil || len(created) != 1 || len(changes) != 0 || created[0].MatchStatus != domain.ItemMatchStatusMatched {
		t.Fatalf("distinct products: %v/%v/%v", created, changes, err)
	}
	item.ProductID = &product
	created, changes, err = consolidateMaterialQuantities([]domain.QuoteItem{base, base}, []domain.NewQuoteItem{item}, "Agregá otros 2 baldes", nil)
	if err != nil || len(created) != 1 || len(changes) != 0 || created[0].MatchStatus != domain.ItemMatchStatusAmbiguous {
		t.Fatalf("multiple candidates: %v/%v/%v", created, changes, err)
	}
}
