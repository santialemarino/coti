package repository

import (
	"context"

	"github.com/google/uuid"

	"github.com/santialemarino/coti/apps/api/internal/domain"
)

// productAlternativeColumns keeps the SELECT list, the scan order, and the struct in one place.
const productAlternativeColumns = `id, account_id, base_product_id, alternative_product_id,
	type, created_at`

// productAlternativePair is the constraint behind "one link per ordered pair".
const productAlternativePair = "uq_product_alternative"

// One statement per direction, so each keeps a plain equality predicate and stays
// index-friendly.
const (
	alternativesOutgoing = `SELECT pa.id, pa.account_id, pa.base_product_id,
		pa.alternative_product_id, pa.type, pa.created_at,
		p.id, p.account_id, p.code, p.canonical_name, p.description, p.unit, p.family_id, p.subgroup_id,
		p.is_active, p.created_at, p.updated_at
	 FROM product_alternative pa
	 JOIN product p ON p.id = pa.alternative_product_id AND p.account_id = pa.account_id
	 WHERE pa.account_id = $1 AND pa.base_product_id = $2
	 ORDER BY pa.type, p.canonical_name`

	alternativesIncoming = `SELECT pa.id, pa.account_id, pa.base_product_id,
		pa.alternative_product_id, pa.type, pa.created_at,
		p.id, p.account_id, p.code, p.canonical_name, p.description, p.unit, p.family_id, p.subgroup_id,
		p.is_active, p.created_at, p.updated_at
	 FROM product_alternative pa
	 JOIN product p ON p.id = pa.base_product_id AND p.account_id = pa.account_id
	 WHERE pa.account_id = $1 AND pa.alternative_product_id = $2
	 ORDER BY pa.type, p.canonical_name`
)

// ProductAlternativeRepository owns persistence for product_alternative.
type ProductAlternativeRepository struct{}

// NewProductAlternativeRepository builds a ProductAlternativeRepository.
func NewProductAlternativeRepository() *ProductAlternativeRepository {
	return &ProductAlternativeRepository{}
}

// List returns the product's alternative links anchored on the requested end of the
// relation, with the product on the far end joined in.
func (r *ProductAlternativeRepository) List(
	ctx context.Context, q Querier, accountID, productID uuid.UUID,
	direction domain.AlternativeDirection,
) ([]domain.ProductAlternativeView, error) {
	sql := alternativesOutgoing
	if direction == domain.AlternativeDirectionIncoming {
		sql = alternativesIncoming
	}

	rows, err := q.Query(ctx, sql, accountID, productID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var views []domain.ProductAlternativeView
	for rows.Next() {
		var v domain.ProductAlternativeView
		if err := rows.Scan(&v.Link.ID, &v.Link.AccountID, &v.Link.BaseProductID,
			&v.Link.AlternativeProductID, &v.Link.Type, &v.Link.CreatedAt,
			&v.Product.ID, &v.Product.AccountID, &v.Product.Code, &v.Product.CanonicalName,
			&v.Product.Description, &v.Product.Unit, &v.Product.FamilyID, &v.Product.SubgroupID, &v.Product.IsActive,
			&v.Product.CreatedAt, &v.Product.UpdatedAt); err != nil {
			return nil, err
		}
		views = append(views, v)
	}
	return views, rows.Err()
}

// ListByBaseProductIDs returns each base product's alternatives of one type, keyed by the base,
// with the alternative product joined in: only active ones sold in the base product's unit.
func (r *ProductAlternativeRepository) ListByBaseProductIDs(
	ctx context.Context, q Querier, accountID uuid.UUID, baseProductIDs []uuid.UUID,
	kind domain.ProductAlternativeType,
) (map[uuid.UUID][]domain.ProductAlternativeView, error) {
	views := make(map[uuid.UUID][]domain.ProductAlternativeView, len(baseProductIDs))
	if len(baseProductIDs) == 0 {
		return views, nil
	}
	rows, err := q.Query(ctx,
		`SELECT pa.id, pa.account_id, pa.base_product_id,
			pa.alternative_product_id, pa.type, pa.created_at,
			p.id, p.account_id, p.code, p.canonical_name, p.description, p.unit, p.family_id, p.subgroup_id,
			p.is_active, p.created_at, p.updated_at
		 FROM product_alternative pa
		 JOIN product p ON p.id = pa.alternative_product_id AND p.account_id = pa.account_id
		 JOIN product b ON b.id = pa.base_product_id AND b.account_id = pa.account_id
		 WHERE pa.account_id = $1 AND pa.base_product_id = ANY($2) AND pa.type = $3
		   AND p.is_active = TRUE
		   AND ((pa.type NOT IN ('ECONOMY', 'PREMIUM') AND lower(p.unit) IS NOT DISTINCT FROM lower(b.unit))
		     OR (pa.type IN ('ECONOMY', 'PREMIUM') AND p.family_id = b.family_id AND p.subgroup_id = b.subgroup_id
		       AND NULLIF(btrim(p.unit), '') IS NOT NULL AND lower(btrim(p.unit)) = lower(btrim(b.unit))))
		 ORDER BY pa.base_product_id, p.canonical_name, p.id`,
		accountID, baseProductIDs, kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var v domain.ProductAlternativeView
		if err := rows.Scan(&v.Link.ID, &v.Link.AccountID, &v.Link.BaseProductID,
			&v.Link.AlternativeProductID, &v.Link.Type, &v.Link.CreatedAt,
			&v.Product.ID, &v.Product.AccountID, &v.Product.Code, &v.Product.CanonicalName,
			&v.Product.Description, &v.Product.Unit, &v.Product.FamilyID, &v.Product.SubgroupID, &v.Product.IsActive,
			&v.Product.CreatedAt, &v.Product.UpdatedAt); err != nil {
			return nil, err
		}
		views[v.Link.BaseProductID] = append(views[v.Link.BaseProductID], v)
	}
	return views, rows.Err()
}

// ListLinksByBaseProductIDs returns every link leaving the given products, of any type, as stored.
func (r *ProductAlternativeRepository) ListLinksByBaseProductIDs(
	ctx context.Context, q Querier, accountID uuid.UUID, baseProductIDs []uuid.UUID,
) ([]domain.ProductAlternative, error) {
	rows, err := q.Query(ctx,
		`SELECT `+productAlternativeColumns+`
		 FROM product_alternative
		 WHERE account_id = $1 AND base_product_id = ANY($2)`,
		accountID, baseProductIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var links []domain.ProductAlternative
	for rows.Next() {
		var a domain.ProductAlternative
		if err := rows.Scan(&a.ID, &a.AccountID, &a.BaseProductID, &a.AlternativeProductID, &a.Type,
			&a.CreatedAt); err != nil {
			return nil, err
		}
		links = append(links, a)
	}
	return links, rows.Err()
}

// suggestionPool is every product that can take part in a suggestion at the branch: active, sold
// there with a price in force, embedded, and with the family, subgroup and unit the rule compares.
const suggestionPool = `WITH price AS (
	SELECT DISTINCT ON (pp.product_id) pp.product_id, pp.price, pp.currency
	FROM product_price pp
	JOIN branch_product bp
	  ON bp.account_id = $1 AND bp.branch_id = $2 AND bp.product_id = pp.product_id AND bp.is_active
	WHERE pp.account_id = $1 AND pp.branch_id = $2
	  AND pp.valid_from <= statement_timestamp()
	  AND (pp.valid_to IS NULL OR pp.valid_to > statement_timestamp())
	ORDER BY pp.product_id, pp.valid_from DESC
), pool AS (
	SELECT p.id, p.code, p.canonical_name, p.description, p.unit, p.family_id, p.subgroup_id,
	       p.embedding, pr.price, pr.currency,
	       NOT EXISTS (SELECT 1 FROM product_alternative pa WHERE pa.account_id = $1
	                   AND pa.base_product_id = p.id AND pa.type = 'ECONOMY') AS needs_economy,
	       NOT EXISTS (SELECT 1 FROM product_alternative pa WHERE pa.account_id = $1
	                   AND pa.base_product_id = p.id AND pa.type = 'PREMIUM') AS needs_premium
	FROM product p
	JOIN price pr ON pr.product_id = p.id
	WHERE p.account_id = $1 AND p.is_active AND p.embedding IS NOT NULL
	  AND p.family_id IS NOT NULL AND p.subgroup_id IS NOT NULL AND btrim(coalesce(p.unit, '')) <> ''
)`

// suggestionFits is the catalog's alternative rule between base b and candidate c, short of price:
// same family, subgroup and unit, the same currency, and no link between the two yet.
const suggestionFits = `c.id <> b.id AND c.family_id = b.family_id AND c.subgroup_id = b.subgroup_id
	AND lower(btrim(c.unit)) = lower(btrim(b.unit)) AND c.currency = b.currency
	AND NOT EXISTS (SELECT 1 FROM product_alternative pa WHERE pa.account_id = $1
	                AND pa.base_product_id = b.id AND pa.alternative_product_id = c.id)`

// ListSuggestionBases returns up to limit products, in name order after the given one, with an
// empty ECONOMY or PREMIUM slot that some compatible product could fill at the branch's prices,
// each with its perSlot nearest candidates per empty slot by embedding distance.
func (r *ProductAlternativeRepository) ListSuggestionBases(
	ctx context.Context, q Querier, accountID, branchID uuid.UUID, after *uuid.UUID, limit, perSlot int,
) ([]domain.AlternativeSuggestionBase, error) {
	rows, err := q.Query(ctx, suggestionPool+`, bases AS (
		SELECT b.* FROM pool b
		WHERE (b.needs_economy OR b.needs_premium)
		  AND ($3::uuid IS NULL OR (b.canonical_name, b.id) >
		       (SELECT canonical_name, id FROM product WHERE account_id = $1 AND id = $3))
		  AND EXISTS (SELECT 1 FROM pool c WHERE `+suggestionFits+`
		              AND ((b.needs_economy AND c.price < b.price) OR (b.needs_premium AND c.price > b.price)))
		ORDER BY b.canonical_name, b.id
		LIMIT $4
	)
	SELECT b.id, b.code, b.canonical_name, b.description, b.unit, b.price, b.currency,
	       cand.slot, cand.id, cand.code, cand.canonical_name, cand.description, cand.unit, cand.price,
	       cand.currency
	FROM bases b
	CROSS JOIN LATERAL (
		(SELECT 'ECONOMY' AS slot, c.id, c.code, c.canonical_name, c.description, c.unit, c.price,
		        c.currency, c.embedding <=> b.embedding AS distance
		 FROM pool c WHERE b.needs_economy AND c.price < b.price AND `+suggestionFits+`
		 ORDER BY distance, c.id LIMIT $5)
		UNION ALL
		(SELECT 'PREMIUM', c.id, c.code, c.canonical_name, c.description, c.unit, c.price,
		        c.currency, c.embedding <=> b.embedding AS distance
		 FROM pool c WHERE b.needs_premium AND c.price > b.price AND `+suggestionFits+`
		 ORDER BY distance, c.id LIMIT $5)
	) cand
	ORDER BY b.canonical_name, b.id, cand.slot, cand.distance, cand.id`,
		accountID, branchID, after, limit, perSlot)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var bases []domain.AlternativeSuggestionBase
	for rows.Next() {
		var base, candidate domain.SuggestedProduct
		var slot domain.ProductAlternativeType
		if err := rows.Scan(&base.ID, &base.Code, &base.Name, &base.Description, &base.Unit,
			&base.Price, &base.Currency, &slot, &candidate.ID, &candidate.Code, &candidate.Name,
			&candidate.Description, &candidate.Unit, &candidate.Price, &candidate.Currency); err != nil {
			return nil, err
		}
		if len(bases) == 0 || bases[len(bases)-1].Product.ID != base.ID {
			bases = append(bases, domain.AlternativeSuggestionBase{Product: base})
		}
		current := &bases[len(bases)-1]
		if slot == domain.ProductAlternativeEconomy {
			current.Economy = append(current.Economy, candidate)
		} else {
			current.Premium = append(current.Premium, candidate)
		}
	}
	return bases, rows.Err()
}

// Create links a base product to an alternative. Returns domain.ErrConflict when the
// ordered pair is already linked.
func (r *ProductAlternativeRepository) Create(
	ctx context.Context, q Querier, accountID, baseProductID, alternativeProductID uuid.UUID,
	alternativeType domain.ProductAlternativeType,
) (*domain.ProductAlternative, error) {
	var a domain.ProductAlternative
	err := q.QueryRow(ctx,
		`INSERT INTO product_alternative
		   (account_id, base_product_id, alternative_product_id, type)
		 VALUES ($1, $2, $3, $4)
		 RETURNING `+productAlternativeColumns,
		accountID, baseProductID, alternativeProductID, alternativeType,
	).Scan(&a.ID, &a.AccountID, &a.BaseProductID, &a.AlternativeProductID, &a.Type, &a.CreatedAt)
	if isUniqueViolation(err, productAlternativePair) {
		return nil, domain.ErrConflict
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

// AddRecommendationIfVacant stores an ECONOMY or PREMIUM relation only while the slot is empty and
// the two products are unlinked, and reports whether it did. It never removes a link, so a
// concurrent write to the same slot or pair wins and this one is skipped.
func (r *ProductAlternativeRepository) AddRecommendationIfVacant(
	ctx context.Context, q Querier, accountID, baseProductID, alternativeProductID uuid.UUID,
	alternativeType domain.ProductAlternativeType,
) (bool, error) {
	tag, err := q.Exec(ctx,
		`INSERT INTO product_alternative (account_id, base_product_id, alternative_product_id, type)
		 VALUES ($1, $2, $3, $4)
		 ON CONFLICT DO NOTHING`,
		accountID, baseProductID, alternativeProductID, alternativeType)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// SetRecommendation replaces the base product's one ECONOMY or PREMIUM relation. Replacing a
// relation is intentional: a recommendation slot must never accumulate competing products.
func (r *ProductAlternativeRepository) SetRecommendation(
	ctx context.Context, q Querier, accountID, baseProductID, alternativeProductID uuid.UUID,
	alternativeType domain.ProductAlternativeType,
) (*domain.ProductAlternative, error) {
	if _, err := q.Exec(ctx,
		`DELETE FROM product_alternative
		 WHERE account_id = $1 AND base_product_id = $2
		   AND (type = $4 OR alternative_product_id = $3)`,
		accountID, baseProductID, alternativeProductID, alternativeType); err != nil {
		return nil, err
	}

	var a domain.ProductAlternative
	err := q.QueryRow(ctx,
		`INSERT INTO product_alternative
		   (account_id, base_product_id, alternative_product_id, type)
		 VALUES ($1, $2, $3, $4)
		 RETURNING `+productAlternativeColumns,
		accountID, baseProductID, alternativeProductID, alternativeType,
	).Scan(&a.ID, &a.AccountID, &a.BaseProductID, &a.AlternativeProductID, &a.Type, &a.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &a, nil
}

// Delete removes one link, from either end. The product id has to match one of the two, so
// a link between two other products is not deletable through a third one.
func (r *ProductAlternativeRepository) Delete(
	ctx context.Context, q Querier, accountID, productID, id uuid.UUID,
) error {
	tag, err := q.Exec(ctx,
		`DELETE FROM product_alternative
		 WHERE account_id = $1 AND id = $2
		   AND (base_product_id = $3 OR alternative_product_id = $3)`,
		accountID, id, productID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}
