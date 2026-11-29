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
		{"counted product", "100", "ladrillos", "Ladrillo comun", "unidad", "100", "unidad", false},
		{"incompatible", "100", "litros", "Cemento 50 kg", "bolsa", "100", "l", true},
		{"unknown", "10", "extrañas", "Cemento 50 kg", "bolsa", "10", "extrañas", true},
		{"different containers", "2", "balde", "Cemento 50 kg", "bolsa", "2", "balde", true},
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
