package repository

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/santialemarino/coti/apps/api/internal/domain"
)

// ApplyMaterialQuantities preserves prices while changing quantities on one mutable draft.
func (r *QuoteRepository) ApplyMaterialQuantities(ctx context.Context, q Querier, accountID,
	versionID uuid.UUID, changes []domain.IntakeQuantityChange,
) error {
	if len(changes) == 0 {
		return nil
	}
	payload, err := json.Marshal(changes)
	if err != nil {
		return err
	}
	tag, err := q.Exec(ctx, `WITH incoming AS (
		SELECT * FROM jsonb_to_recordset($3::jsonb) AS x(item_id uuid, after_quantity numeric, after_rationale text)
	)
	UPDATE quote_item item SET quantity = incoming.after_quantity,
		quantity_rationale = incoming.after_rationale,
		subtotal = incoming.after_quantity * item.unit_price_snapshot
	FROM incoming, quote_version version
	WHERE item.account_id = $1 AND item.version_id = $2 AND item.id = incoming.item_id
		AND version.account_id = $1 AND version.id = $2 AND version.is_immutable = FALSE`, accountID, versionID, payload)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != int64(len(changes)) {
		return domain.ErrConflict
	}
	return nil
}
