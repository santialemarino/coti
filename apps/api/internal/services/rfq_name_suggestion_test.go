package services

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/santialemarino/coti/apps/api/internal/domain"
	"github.com/santialemarino/coti/apps/api/internal/repository"
)

type nameSuggestionRFQs struct {
	*fakeRFQs
	db        *fakeRFQDB
	saved     []string
	outsideTx bool
	dismissed []uuid.UUID
}

func (f *nameSuggestionRFQs) GetNameSuggestion(context.Context, repository.Querier, uuid.UUID, uuid.UUID, uuid.UUID) (*domain.RFQNameSuggestion, error) {
	return nil, nil
}

func (f *nameSuggestionRFQs) SaveNameSuggestion(_ context.Context, _ repository.Querier, _, _ uuid.UUID, name string) error {
	f.saved = append(f.saved, name)
	f.outsideTx = f.outsideTx || f.db.activeTransactions == 0
	return nil
}

func (f *nameSuggestionRFQs) DismissNameSuggestion(_ context.Context, _ repository.Querier, _, _, rfqID uuid.UUID) error {
	f.dismissed = append(f.dismissed, rfqID)
	return nil
}

func TestRFQService_CreateTextDraft_KeepsOnlyAPlausibleDeclaredName(t *testing.T) {
	text := func(s string) *string { return &s }
	for _, tc := range []struct {
		declared *string
		want     []string
	}{
		{text("juan pérez"), []string{"Juan Pérez"}},
		{text("Juan Cemento"), nil},
		{text("Juan Pérez 2"), nil},
		{text("Juan"), nil},
		{nil, nil},
	} {
		h := newRFQHarness([]domain.ExtractedRFQLine{
			explicitLine("10 bolsas de cemento", "10", "bolsa", "el cliente pidió 10 bolsas"),
		})
		h.extractor.declaredName = tc.declared
		store := &nameSuggestionRFQs{fakeRFQs: h.rfqs, db: h.db}
		service := NewRFQService(h.db, store, h.quotes, h.sends, h.generations, h.channels,
			&fakeSellerReach{serves: true}, h.extractor, h.matcher, nil, testRFQConfig())
		if _, err := service.CreateTextDraft(context.Background(), rfqTenant(),
			domain.TextRFQDraftInput{ChannelID: testChannelID, RawText: "10 bolsas de cemento"}); err != nil {
			t.Fatalf("CreateTextDraft returned %v", err)
		}
		if len(store.saved) != len(tc.want) || (len(tc.want) == 1 && store.saved[0] != tc.want[0]) {
			t.Errorf("declared %v: saved %q, want %q", tc.declared, store.saved, tc.want)
		}
		if store.outsideTx {
			t.Errorf("declared %v: saved outside the draft's transaction", tc.declared)
		}
	}
}

func TestRFQService_DismissNameSuggestion_UsesTheActiveBranch(t *testing.T) {
	h := newRFQHarness(nil)
	store := &nameSuggestionRFQs{fakeRFQs: h.rfqs, db: h.db}
	service := NewRFQService(h.db, store, h.quotes, h.sends, h.generations, h.channels,
		&fakeSellerReach{serves: true}, h.extractor, h.matcher, nil, testRFQConfig())
	rfqID := uuid.New()
	if err := service.DismissNameSuggestion(context.Background(), domain.Tenant{AccountID: testAccountID}, rfqID); err == nil {
		t.Error("dismissed without an active branch; the branch scopes the write")
	}
	if err := service.DismissNameSuggestion(context.Background(), rfqTenant(), rfqID); err != nil || len(store.dismissed) != 1 {
		t.Errorf("dismiss = %v with %d writes, want one scoped write", err, len(store.dismissed))
	}
}

func TestRFQService_DismissNameSuggestion_RefusesAnOrderTheCallerCannotSee(t *testing.T) {
	h := newRFQHarness(nil)
	h.rfqs.rfqByIDErr = domain.ErrNotFound
	store := &nameSuggestionRFQs{fakeRFQs: h.rfqs, db: h.db}
	service := NewRFQService(h.db, store, h.quotes, h.sends, h.generations, h.channels,
		&fakeSellerReach{serves: true}, h.extractor, h.matcher, nil, testRFQConfig())
	err := service.DismissNameSuggestion(context.Background(), rfqTenant(), uuid.New())
	if !errors.Is(err, domain.ErrNotFound) || len(store.dismissed) != 0 {
		t.Errorf("dismiss = %v with %d writes, want ErrNotFound and none: another seller's order is out of reach", err, len(store.dismissed))
	}
}
