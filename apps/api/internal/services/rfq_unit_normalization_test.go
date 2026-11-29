package services

import (
	"context"
	"testing"

	"github.com/santialemarino/coti/apps/api/internal/domain"
)

func TestRFQService_NormalizesCommercialUnits(t *testing.T) {
	for _, tc := range []struct {
		name, quantity, requested, product, unit, wantQuantity, wantUnit string
		wantReview                                                       bool
	}{
		{"phonetic bags", "3", "volsas", "Cemento Avellaneda 50 kg", "bolsa", "3", "bolsa", false},
		{"phonetic sibilant", "3", "bolzas", "Cemento 50 kg", "bolsa", "3", "bolsa", false},
		{"buckets", "2", "valdes", "Hidrofugo 20 kg", "balde", "2", "balde", false},
		{"bars", "6", "varras", "Hierro 8 mm", "barra", "6", "barra", false},
		{"alias case", "3", " BOLSAS. ", "Cemento 50 kg", "Bolsa", "3", "bolsa", false},
		{"weight to bags", "100", "kgs", "Cemento Avellaneda 50 kg", "bolsa", "2", "bolsa", false},
		{"weight words", "100", "kilos", "Cemento 50 kg", "bolsa", "2", "bolsa", false},
		{"weight in catalog unit", "100", "kgs", "Cemento", "Bolsa de 50 kg", "2", "bolsa", false},
		{"consistent presentation", "100", "kg", "Cemento 50 kg", "bolsa de 50 kg", "2", "bolsa", false},
		{"conflicting presentation", "100", "kg", "Cemento 25 kg", "bolsa de 50 kg", "100", "kg", true},
		{"counted product", "100", "ladrillos", "Ladrillo comun", "unidad", "100", "unidad", false},
		{"grams to bags", "100000", "gramos", "Cemento 50 kg", "bolsa", "2", "bolsa", false},
		{"multipack", "100", "kg", "Cemento 2 x 50 kg", "bolsa", "100", "kg", true},
		{"multipack after weight", "100", "kg", "Cemento 50 kg x 2", "bolsa", "100", "kg", true},
		{"zero package weight", "100", "kg", "Cemento 0 kg", "bolsa", "100", "kg", true},
		{"negative package weight", "100", "kg", "Cemento -50 kg", "bolsa", "100", "kg", true},
		{"overflow requires review", "999999999999", "kg", "Cemento 0.01 kg", "bolsa", "999999999999", "kg", true},
		{"unknown package size", "100", "kg", "Cemento", "bolsa", "100", "kg", true},
		{"conflicting sizes", "100", "kg", "Cemento 25 kg o 50 kg", "bolsa", "100", "kg", true},
		{"incompatible", "100", "litros", "Cemento 50 kg", "bolsa", "100", "l", true},
		{"unknown", "10", "extrañas", "Cemento 50 kg", "bolsa", "10", "extrañas", true},
		{"different containers", "2", "balde", "Cemento 50 kg", "bolsa", "2", "balde", true},
		{"partial bag needs review", "75", "kg", "Cemento 50 kg", "bolsa", "75", "kg", true},
		{"fraction package needs review", "2", "kg", "Pastina 1/2 kg", "bolsa", "2", "kg", true},
		{"thousands package needs review", "3", "tn", "Arena big bag 1.000 kg", "bolsa", "3", "tn", true},
		{"decimal package still converts", "3", "kg", "Pastina 1,5 kg", "bolsa", "2", "bolsa", false},
		{"missing quantity", "0", "bolsas", "Cemento 50 kg", "bolsa", "0", "bolsa", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			line := explicitLine(tc.quantity+" "+tc.requested+" "+tc.product, tc.quantity, tc.requested, "Quantity from the request")
			if tc.quantity == "0" {
				line.Source = domain.QuantitySourceUnresolved
			}
			h := newRFQHarness([]domain.ExtractedRFQLine{line})
			h.matcher.matches[0].Candidates = []domain.ScoredCandidate{{CatalogCandidate: domain.CatalogCandidate{ProductID: testProductID, CanonicalName: tc.product, Unit: &tc.unit}}}
			_, err := h.service.CreateTextDraft(context.Background(), rfqTenant(), domain.TextRFQDraftInput{ChannelID: testChannelID, RawText: line.RequestedDescription})
			if err != nil {
				t.Fatal(err)
			}
			item := h.quotes.itemBatches[0][0]
			if item.Quantity.String() != tc.wantQuantity || item.Unit == nil || *item.Unit != tc.wantUnit {
				t.Fatalf("persisted quantity=%s unit=%v; want %s %s", item.Quantity, item.Unit, tc.wantQuantity, tc.wantUnit)
			}
			wantStatus := domain.ItemMatchStatusMatched
			if tc.wantReview {
				wantStatus = domain.ItemMatchStatusAmbiguous
			}
			if item.MatchStatus != wantStatus {
				t.Fatalf("status=%s, want %s", item.MatchStatus, wantStatus)
			}
			if item.RequestedDescription != line.RequestedDescription || *h.rfqs.created[0].RawText != line.RequestedDescription {
				t.Fatal("original request changed")
			}
		})
	}
}

func TestRFQService_NormalizesUnitsWithoutInventingAnUnmatchedProduct(t *testing.T) {
	for _, unit := range []string{"volsas", "unknown"} {
		t.Run(unit, func(t *testing.T) {
			line := explicitLine("3 "+unit+" material", "3", unit, "Quantity from the request")
			h := newRFQHarness([]domain.ExtractedRFQLine{line})
			h.matcher.matches[0] = domain.LineMatch{MatchStatus: domain.ItemMatchStatusNoMatch}
			if _, err := h.service.CreateTextDraft(context.Background(), rfqTenant(), domain.TextRFQDraftInput{ChannelID: testChannelID, RawText: line.RequestedDescription}); err != nil {
				t.Fatal(err)
			}
			item := h.quotes.itemBatches[0][0]
			want := unit
			if unit == "volsas" {
				want = "bolsa"
			}
			if item.ProductID != nil || item.MatchStatus != domain.ItemMatchStatusNoMatch || item.Unit == nil || *item.Unit != want || item.Quantity.String() != "3" {
				t.Fatalf("unmatched item=%+v", item)
			}
		})
	}
}
