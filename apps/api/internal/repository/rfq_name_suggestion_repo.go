package repository

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/santialemarino/coti/apps/api/internal/domain"
)

// nameStillAutomatic holds for a live profile without a customer account whose name question is
// still open: a customer's reply and a seller's rename both complete it.
func nameStillAutomatic(alias string) string {
	return alias + `.merged_into IS NULL AND NOT ` + registered(alias) + `
 AND EXISTS(SELECT 1 FROM client_contact cc JOIN client_contact_outbox o ON o.account_id=cc.account_id AND o.kind=cc.kind AND o.value=cc.value
  WHERE cc.account_id=` + alias + `.account_id AND cc.client_id=` + alias + `.id AND o.purpose='REQUEST_NAME' AND o.status<>'COMPLETED')`
}

// foldedName compares names ignoring case and Spanish accents with built-ins only, so it needs no
// extension on the connection's search path.
func foldedName(expr string) string {
	return `lower(translate(` + expr + `,'ÁÉÍÓÚÜáéíóúü','AEIOUUaeiouu'))`
}

// GetNameSuggestion reads the order's declared name while it is worth offering: not dismissed,
// its profile still on the automatic name, and different from that name ignoring case and accents.
// A live profile of the account already carrying the name comes back as the twin.
func (r *RFQRepository) GetNameSuggestion(ctx context.Context, q Querier, accountID, branchID, rfqID uuid.UUID) (*domain.RFQNameSuggestion, error) {
	var suggestion domain.RFQNameSuggestion
	err := q.QueryRow(ctx, `SELECT r.declared_customer_name, twin.id
 FROM rfq r JOIN client c ON c.account_id=r.account_id AND c.id=r.client_id
 LEFT JOIN LATERAL (SELECT t.id FROM client t WHERE t.account_id=r.account_id AND t.id<>c.id AND t.merged_into IS NULL
  AND `+foldedName("t.name")+`=`+foldedName("r.declared_customer_name")+` ORDER BY t.created_at, t.id LIMIT 1) twin ON true
 WHERE r.account_id=$1 AND r.branch_id=$2 AND r.id=$3 AND r.declared_customer_name IS NOT NULL AND r.declared_customer_name_dismissed_at IS NULL
  AND `+foldedName("coalesce(c.name,'')")+`<>`+foldedName("r.declared_customer_name")+` AND `+nameStillAutomatic("c"),
		accountID, branchID, rfqID).Scan(&suggestion.Name, &suggestion.TwinClientID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &suggestion, nil
}

// SaveNameSuggestion stores the name an order declared unless the seller dismissed this order's
// suggestion. A WhatsApp order gets its profile only after the draft, so eligibility is checked when
// the suggestion is read, not here.
func (r *RFQRepository) SaveNameSuggestion(ctx context.Context, q Querier, accountID, rfqID uuid.UUID, name string) error {
	_, err := q.Exec(ctx, `UPDATE rfq SET declared_customer_name=$3
 WHERE account_id=$1 AND id=$2 AND declared_customer_name_dismissed_at IS NULL`, accountID, rfqID, name)
	return err
}

// DismissNameSuggestion records that the seller turned the order's suggestion down, for good.
func (r *RFQRepository) DismissNameSuggestion(ctx context.Context, q Querier, accountID, branchID, rfqID uuid.UUID) error {
	result, err := q.Exec(ctx, `UPDATE rfq SET declared_customer_name_dismissed_at=COALESCE(declared_customer_name_dismissed_at,now())
 WHERE account_id=$1 AND branch_id=$2 AND id=$3`, accountID, branchID, rfqID)
	if err != nil {
		return err
	}
	if result.RowsAffected() != 1 {
		return domain.ErrNotFound
	}
	return nil
}
