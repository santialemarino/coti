//go:build integration

package repository

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/pgvector/pgvector-go"

	"github.com/santialemarino/coti/apps/api/internal/domain"
)

type suggestionFixture struct {
	t                 *testing.T
	db                *DB
	accountID         uuid.UUID
	branchID          uuid.UUID
	family, subgroups []uuid.UUID
}

func newSuggestionFixture(t *testing.T, db *DB, name string) suggestionFixture {
	t.Helper()
	accountID := seedAccount(t, db, name)
	f := suggestionFixture{t: t, db: db, accountID: accountID, branchID: branchOf(t, db, accountID)}
	rows, err := db.CrossAccount().Query(context.Background(),
		`SELECT family_id, id FROM product_subgroup
		 WHERE family_id = (SELECT family_id FROM product_subgroup GROUP BY family_id
		                    HAVING count(*) > 1 ORDER BY family_id LIMIT 1)
		 ORDER BY sort_order LIMIT 2`)
	if err != nil {
		t.Fatalf("read subgroups: %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		var family, subgroup uuid.UUID
		if err := rows.Scan(&family, &subgroup); err != nil {
			t.Fatalf("scan subgroup: %v", err)
		}
		f.family = append(f.family, family)
		f.subgroups = append(f.subgroups, subgroup)
	}
	if len(f.subgroups) < 2 {
		t.Fatal("the seed needs a family with two subgroups")
	}
	return f
}

// product seeds a product sold at the fixture's branch; an empty price leaves it unpriced there.
func (f suggestionFixture) product(name, unit string, subgroup int, price, currency string, axis int, lean float32, active bool) uuid.UUID {
	f.t.Helper()
	return f.productAt(f.branchID, name, unit, subgroup, price, currency, axis, lean, active)
}

// productAt is product sold and priced at another branch of the account.
func (f suggestionFixture) productAt(branchID uuid.UUID, name, unit string, subgroup int, price, currency string, axis int, lean float32, active bool) uuid.UUID {
	f.t.Helper()
	id := seedProduct(f.t, f.db, f.accountID, name)
	priceCleanup(f.t, f.db, id)
	vector := make([]float32, domain.EmbeddingDimension)
	vector[0], vector[axis] = 1, lean
	if _, err := f.db.CrossAccount().Exec(context.Background(),
		`UPDATE product SET unit = $2, family_id = $3, subgroup_id = $4, embedding = $5, is_active = $6
		 WHERE id = $1`, id, unit, f.family[subgroup], f.subgroups[subgroup], pgvector.NewVector(vector),
		active); err != nil {
		f.t.Fatalf("shape product: %v", err)
	}
	if price != "" {
		f.priceAt(branchID, id, price, currency)
	}
	return id
}

// priceAt sells the product at the branch with a price in force since yesterday.
func (f suggestionFixture) priceAt(branchID, id uuid.UUID, price, currency string) {
	f.t.Helper()
	if _, err := f.db.CrossAccount().Exec(context.Background(),
		`INSERT INTO branch_product (account_id, branch_id, product_id) VALUES ($1, $2, $3)`,
		f.accountID, branchID, id); err != nil {
		f.t.Fatalf("sell product: %v", err)
	}
	if _, err := f.db.CrossAccount().Exec(context.Background(),
		`INSERT INTO product_price (account_id, branch_id, product_id, price, currency, valid_from)
		 VALUES ($1, $2, $3, $4, $5, now() - interval '1 day')`,
		f.accountID, branchID, id, price, currency); err != nil {
		f.t.Fatalf("price product: %v", err)
	}
}

func (f suggestionFixture) bases(after *uuid.UUID) []domain.AlternativeSuggestionBase {
	f.t.Helper()
	var bases []domain.AlternativeSuggestionBase
	if err := f.db.InTenantTx(context.Background(), domain.Tenant{AccountID: f.accountID, BranchID: f.branchID},
		func(q Querier) error {
			var err error
			bases, err = NewProductAlternativeRepository().ListSuggestionBases(context.Background(), q,
				f.accountID, f.branchID, after, 50, 3)
			return err
		}); err != nil {
		f.t.Fatalf("ListSuggestionBases() = %v", err)
	}
	return bases
}

func names(products []domain.SuggestedProduct) []string {
	out := make([]string, len(products))
	for i, p := range products {
		out[i] = p.Name
	}
	return out
}

// A candidate shares the family, subgroup and unit, is active and priced at the branch in the same
// currency, costs strictly less (economy) or more (premium), is not linked to the base yet, and
// comes nearest first.
func TestProductAlternativeRepository_ListSuggestionBases_AppliesTheRuleAndRanksByMeaning(t *testing.T) {
	db := testDB(t)
	f := newSuggestionFixture(t, db, "Alternative suggestions")
	base := f.product("A cemento", "bolsa", 0, "100.00", "ARS", 1, 0, true)
	f.product("B cemento cercano", "Bolsa ", 0, "80.00", "ARS", 2, 0.1, true)
	f.product("C cemento lejano", "bolsa", 0, "70.00", "ARS", 3, 0.9, true)
	f.product("D cemento caro", "bolsa", 0, "130.00", "ARS", 4, 0.2, true)
	f.product("E mismo precio", "bolsa", 0, "100.00", "ARS", 5, 0.1, true)
	f.product("F otro subgrupo", "bolsa", 1, "50.00", "ARS", 6, 0.1, true)
	f.product("G otra unidad", "kg", 0, "60.00", "ARS", 7, 0.1, true)
	f.product("H inactivo", "bolsa", 0, "60.00", "ARS", 8, 0.1, false)
	f.product("I en dólares", "bolsa", 0, "10.00", "USD", 9, 0.1, true)
	f.product("J sin precio", "bolsa", 0, "", "", 10, 0.1, true)
	linked := f.product("K ya vinculado", "bolsa", 0, "90.00", "ARS", 11, 0.05, true)
	if _, err := db.CrossAccount().Exec(context.Background(),
		`INSERT INTO product_alternative (account_id, base_product_id, alternative_product_id, type)
		 VALUES ($1, $2, $3, 'EQUIVALENT')`, f.accountID, base, linked); err != nil {
		t.Fatalf("link equivalent: %v", err)
	}
	// Another branch of the account: a product priced only there, and one that is cheaper only there.
	elsewhere := seedExtraBranch(t, db, f.accountID, "Sucursal Oeste")
	f.productAt(elsewhere, "L sólo en otra sucursal", "bolsa", 0, "60.00", "ARS", 12, 0.05, true)
	cheaperThere := f.product("M más caro acá", "bolsa", 0, "150.00", "ARS", 13, 0.05, true)
	f.priceAt(elsewhere, cheaperThere, "50.00", "ARS")
	other := newSuggestionFixture(t, db, "Alternative suggestions other")
	other.product("A otra cuenta", "bolsa", 0, "1.00", "ARS", 1, 0, true)

	bases := f.bases(nil)
	if len(bases) == 0 || bases[0].Product.ID != base {
		t.Fatalf("first base = %+v, want «A cemento»", bases)
	}
	if got := names(bases[0].Economy); len(got) != 2 || got[0] != "B cemento cercano" || got[1] != "C cemento lejano" {
		t.Errorf("economy = %v, want the two cheaper cements, nearest first", got)
	}
	if got := names(bases[0].Premium); len(got) != 2 || got[0] != "M más caro acá" || got[1] != "D cemento caro" {
		t.Errorf("premium = %v, want the two products dearer at this branch, nearest first", got)
	}
	for _, b := range bases {
		if b.Product.Name == "F otro subgrupo" || b.Product.Name == "H inactivo" || b.Product.Name == "J sin precio" {
			t.Errorf("%q is a base, but nothing can stand in for it", b.Product.Name)
		}
	}

	after := f.bases(&base)
	if len(after) == 0 || after[0].Product.Name != "B cemento cercano" {
		t.Errorf("after «A cemento» = %+v, want the page to start at «B»", after)
	}
}

// A product whose ECONOMY slot is filled is offered only premium candidates, and one with both
// slots filled is not offered at all.
func TestProductAlternativeRepository_ListSuggestionBases_OffersOnlyEmptySlots(t *testing.T) {
	db := testDB(t)
	f := newSuggestionFixture(t, db, "Alternative suggestions slots")
	half := f.product("A con económica", "bolsa", 0, "100.00", "ARS", 1, 0, true)
	full := f.product("B completo", "bolsa", 0, "100.00", "ARS", 2, 0, true)
	cheap := f.product("C barato", "bolsa", 0, "50.00", "ARS", 3, 0, true)
	dear := f.product("D caro", "bolsa", 0, "150.00", "ARS", 4, 0, true)
	for _, link := range []struct {
		base, alternative uuid.UUID
		kind              string
	}{{half, cheap, "ECONOMY"}, {full, cheap, "ECONOMY"}, {full, dear, "PREMIUM"}} {
		if _, err := db.CrossAccount().Exec(context.Background(),
			`INSERT INTO product_alternative (account_id, base_product_id, alternative_product_id, type)
			 VALUES ($1, $2, $3, $4)`, f.accountID, link.base, link.alternative, link.kind); err != nil {
			t.Fatalf("link: %v", err)
		}
	}

	bases := f.bases(nil)
	for _, b := range bases {
		switch b.Product.ID {
		case full:
			t.Error("a product with both slots filled is offered again")
		case half:
			if len(b.Economy) != 0 || len(b.Premium) != 1 {
				t.Errorf("«A con económica» = %d economy, %d premium; want premium only", len(b.Economy), len(b.Premium))
			}
		}
	}

	var links []domain.ProductAlternative
	if err := db.InTenantTx(context.Background(), domain.Tenant{AccountID: f.accountID}, func(q Querier) error {
		var err error
		links, err = NewProductAlternativeRepository().ListLinksByBaseProductIDs(context.Background(), q,
			f.accountID, []uuid.UUID{full})
		return err
	}); err != nil || len(links) != 2 {
		t.Errorf("links of «B completo» = %d, %v; want both", len(links), err)
	}
}

// Storing a suggestion never displaces a link: a filled slot or an existing pair leaves it as it was.
func TestProductAlternativeRepository_AddRecommendationIfVacant_NeverReplacesALink(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	f := newSuggestionFixture(t, db, "Alternative suggestions vacancy")
	base := f.product("A base", "bolsa", 0, "100.00", "ARS", 1, 0, true)
	kept := f.product("B guardada", "bolsa", 0, "80.00", "ARS", 2, 0, true)
	other := f.product("C otra", "bolsa", 0, "70.00", "ARS", 3, 0, true)
	equivalent := f.product("D equivalente", "bolsa", 0, "130.00", "ARS", 4, 0, true)
	dearer := f.product("E cara", "bolsa", 0, "140.00", "ARS", 5, 0, true)
	for _, link := range []struct {
		alternative uuid.UUID
		kind        string
	}{{kept, "ECONOMY"}, {equivalent, "EQUIVALENT"}} {
		if _, err := db.CrossAccount().Exec(ctx,
			`INSERT INTO product_alternative (account_id, base_product_id, alternative_product_id, type)
			 VALUES ($1, $2, $3, $4)`, f.accountID, base, link.alternative, link.kind); err != nil {
			t.Fatalf("link: %v", err)
		}
	}
	repo := NewProductAlternativeRepository()
	add := func(alternative uuid.UUID, kind domain.ProductAlternativeType) bool {
		t.Helper()
		var added bool
		if err := db.InTenantTx(ctx, domain.Tenant{AccountID: f.accountID}, func(q Querier) error {
			var err error
			added, err = repo.AddRecommendationIfVacant(ctx, q, f.accountID, base, alternative, kind)
			return err
		}); err != nil {
			t.Fatalf("AddRecommendationIfVacant() = %v", err)
		}
		return added
	}

	if add(other, domain.ProductAlternativeEconomy) {
		t.Error("a filled ECONOMY slot took another product")
	}
	if add(equivalent, domain.ProductAlternativePremium) {
		t.Error("an EQUIVALENT pair was turned into a PREMIUM one")
	}
	if !add(dearer, domain.ProductAlternativePremium) {
		t.Error("the empty PREMIUM slot was not filled")
	}
	var links int
	if err := db.CrossAccount().QueryRow(ctx, `SELECT count(*) FROM product_alternative
		WHERE base_product_id = $1 AND alternative_product_id = ANY($2)`,
		base, []uuid.UUID{kept, equivalent, dearer}).Scan(&links); err != nil || links != 3 {
		t.Errorf("links = %d (%v), want the two kept and the new premium", links, err)
	}
}
