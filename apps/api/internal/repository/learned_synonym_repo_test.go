//go:build integration

package repository

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/santialemarino/coti/apps/api/internal/domain"
)

func seedCorrection(t *testing.T, db *DB, accountID, productID uuid.UUID, phrase string, support int) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := db.CrossAccount().QueryRow(context.Background(),
		`INSERT INTO quote_correction_memory
		   (account_id, kind, source_text, normalized_source, product_id, support_count)
		 VALUES ($1, 'CATALOG', $2, $3, $4, $5)
		 RETURNING id`, accountID, phrase, normalizeCorrectionSource(phrase), productID, support).Scan(&id); err != nil {
		t.Fatalf("seed correction: %v", err)
	}
	t.Cleanup(func() {
		mustCleanup(t, db.CrossAccount(), `DELETE FROM quote_correction_memory WHERE id = $1`, id)
	})
	return id
}

// A correction becomes a suggestion once sellers repeated it often enough, to an active product,
// unless it is the product's name, already its synonym (case and spacing aside), or dismissed.
func TestQuoteCorrectionRepository_ListSynonymSuggestions_KeepsOnlyNewRepeatedPhrases(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	accountID := seedAccount(t, db, "Learned synonyms")
	cement := seedProduct(t, db, accountID, "Cemento Avellaneda 50kg")
	inactive := seedProduct(t, db, accountID, "Cal vieja")
	spaced := seedProduct(t, db, accountID, "\tCal\u00a0 HIDRATADA ")
	if _, err := db.CrossAccount().Exec(ctx, `UPDATE product SET is_active = FALSE WHERE id = $1`, inactive); err != nil {
		t.Fatalf("deactivate: %v", err)
	}
	if _, err := db.CrossAccount().Exec(ctx, `INSERT INTO product_synonym (account_id, product_id, term)
		VALUES ($1, $2, 'Cemento  AVELLANEDA')`, accountID, cement); err != nil {
		t.Fatalf("seed synonym: %v", err)
	}
	repeated := seedCorrection(t, db, accountID, cement, "cemento del gris", 4)
	seedCorrection(t, db, accountID, cement, "bolsa de portland", 2)
	seedCorrection(t, db, accountID, cement, "cemento avellaneda", 5)
	seedCorrection(t, db, accountID, cement, "Cemento Avellaneda 50kg", 5)
	seedCorrection(t, db, accountID, inactive, "cal", 9)
	seedCorrection(t, db, accountID, spaced, "cal hidratada", 6)
	seedCorrection(t, db, accountID, cement, strings.Repeat("cemento ", 32)+"x", 8)
	dismissed := seedCorrection(t, db, accountID, cement, "el de siempre", 7)
	other := seedAccount(t, db, "Learned synonyms other")
	seedCorrection(t, db, other, seedProduct(t, db, other, "Arena"), "arena", 9)
	repo := NewQuoteCorrectionRepository()
	tenant := domain.Tenant{AccountID: accountID}

	if err := db.InTenantTx(ctx, tenant, func(q Querier) error {
		return repo.DismissSynonymSuggestion(ctx, q, accountID, dismissed)
	}); err != nil {
		t.Fatalf("DismissSynonymSuggestion() = %v", err)
	}
	var suggestions []domain.LearnedSynonymSuggestion
	if err := db.InTenantTx(ctx, tenant, func(q Querier) error {
		var err error
		suggestions, err = repo.ListSynonymSuggestions(ctx, q, accountID, 3, 50)
		return err
	}); err != nil {
		t.Fatalf("ListSynonymSuggestions() = %v", err)
	}
	if len(suggestions) != 1 || suggestions[0].MemoryID != repeated || suggestions[0].Support != 4 ||
		suggestions[0].ProductName != "Cemento Avellaneda 50kg" {
		t.Errorf("suggestions = %+v, want only «cemento del gris» from four corrections", suggestions)
	}

	err := db.InTenantTx(ctx, tenant, func(q Querier) error {
		_, err := repo.GetSynonymSuggestionForUpdate(ctx, q, accountID, dismissed, 3)
		return err
	})
	if !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("a dismissed suggestion read = %v, want not found", err)
	}
	err = db.InTenantTx(ctx, tenant, func(q Querier) error {
		return repo.DismissSynonymSuggestion(ctx, q, accountID, dismissed)
	})
	if !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("dismissing twice = %v, want not found", err)
	}
}

// A learned synonym keeps the corrections that backed it, and the same term twice is a conflict.
func TestProductSynonymRepository_CreateLearned_KeepsItsSupport(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	accountID := seedAccount(t, db, "Learned synonym create")
	product := seedProduct(t, db, accountID, "Ladrillo hueco 12")
	if _, err := db.CrossAccount().Exec(ctx, `INSERT INTO product_synonym (account_id, product_id, term)
		VALUES ($1, $2, 'hueco del 12')`, accountID, product); err != nil {
		t.Fatalf("seed manual synonym: %v", err)
	}
	repo := NewProductSynonymRepository()
	tenant := domain.Tenant{AccountID: accountID}

	var created *domain.ProductSynonym
	if err := db.InTenantTx(ctx, tenant, func(q Querier) error {
		var err error
		created, err = repo.CreateLearned(ctx, q, accountID, product, "ladrillo del 12", 3)
		return err
	}); err != nil {
		t.Fatalf("CreateLearned() = %v", err)
	}
	if created.Source != domain.SynonymSourceLearned || created.LearnedSupport == nil || *created.LearnedSupport != 3 {
		t.Errorf("created = %+v, want a LEARNED synonym from three corrections", created)
	}
	err := db.InTenantTx(ctx, tenant, func(q Querier) error {
		_, err := repo.CreateLearned(ctx, q, accountID, product, "Ladrillo del 12", 4)
		return err
	})
	if !errors.Is(err, domain.ErrConflict) {
		t.Errorf("the same term again = %v, want a conflict", err)
	}
	var learned map[uuid.UUID][]domain.ProductSynonym
	if err := db.InTenantTx(ctx, tenant, func(q Querier) error {
		var err error
		learned, err = repo.ListLearnedByProductIDs(ctx, q, accountID, []uuid.UUID{product})
		return err
	}); err != nil || len(learned[product]) != 1 || learned[product][0].Term != "ladrillo del 12" {
		t.Errorf("learned synonyms = %+v, %v; want the one approved, not the manual one", learned, err)
	}
}
