package ai

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/santialemarino/coti/apps/api/internal/domain"
)

func TestCatalogAlternativeReviewer_KeepsOnlyCodesItsProductWasShown(t *testing.T) {
	items := []domain.AlternativeReviewItem{
		{Base: domain.SuggestedProduct{Name: "Cemento Loma Negra 25kg"}, Candidates: []domain.SuggestedProduct{
			{Name: "Cemento Holcim 25kg"}, {Name: "Cal hidratada 25kg"}, {Name: "Cemento 10kg"},
		}},
		{Base: domain.SuggestedProduct{Name: "Arena gruesa"}, Candidates: []domain.SuggestedProduct{
			{Name: "Arena fina"},
		}},
		{Base: domain.SuggestedProduct{Name: "Ladrillo hueco 12"}, Candidates: []domain.SuggestedProduct{
			{Name: "Ladrillo hueco 12 premium"},
		}},
	}
	generator := &fakeGenerator{answer: `{"products":[
		{"product":1,"reason":"Holcim es otro cemento de 25 kg.","same_kind":["1"]},
		{"product":2,"reason":"Arena es arena.","same_kind":["1","3"]},
		{"product":3,"reason":"Es otra calidad del mismo ladrillo.","same_kind":["1"]}
	]}`}

	verdicts, err := NewCatalogAlternativeReviewer(generator).Review(context.Background(), items)
	if err != nil {
		t.Fatalf("Review() = %v", err)
	}

	// Product 2 named code 3, which only the widest product handed out: the whole verdict is void.
	want := [][]int{{0}, nil, {0}}
	if !reflect.DeepEqual(verdicts, want) {
		t.Errorf("verdicts = %v, want %v", verdicts, want)
	}
	if generator.operation != domain.AIOperationCatalogAlternativeReview {
		t.Errorf("operation = %q, want %q", generator.operation, domain.AIOperationCatalogAlternativeReview)
	}
	if !strings.Contains(generator.req.Instructions, "a 10 kg bag for a 25 kg one") {
		t.Error("the instructions no longer rule out another presentation")
	}
}

func TestCatalogAlternativeReviewer_ReadsAnEmptyListAsNoneOfTheSameKind(t *testing.T) {
	items := []domain.AlternativeReviewItem{{Base: domain.SuggestedProduct{Name: "Cemento"},
		Candidates: []domain.SuggestedProduct{{Name: "Cal"}}}}
	generator := &fakeGenerator{answer: `{"products":[{"product":1,"reason":"La cal es otro material.","same_kind":[]}]}`}

	verdicts, err := NewCatalogAlternativeReviewer(generator).Review(context.Background(), items)
	if err != nil {
		t.Fatalf("Review() = %v", err)
	}
	if verdicts[0] == nil || len(verdicts[0]) != 0 {
		t.Errorf("verdict = %#v, want reviewed with nothing kept", verdicts[0])
	}
}
