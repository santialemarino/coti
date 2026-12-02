package repository

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/santialemarino/coti/apps/api/internal/domain"
)

// FindByTaxID returns exact fiscal-identifier candidates without merging profiles.
func (r *ClientRepository) FindByTaxID(ctx context.Context, q Querier, accountID uuid.UUID, taxID string) ([]domain.Client, error) {
	rows, err := q.Query(ctx, `SELECT `+clientColumns+` FROM client WHERE account_id=$1 AND tax_id=$2 ORDER BY updated_at DESC,id`, accountID, taxID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]domain.Client, 0)
	for rows.Next() {
		client, err := scanClient(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, *client)
	}
	return result, rows.Err()
}

// IsNamePending reports whether a live contact has an unfinished name request.
func (r *ClientRepository) IsNamePending(ctx context.Context, q Querier, accountID, clientID uuid.UUID) (bool, error) {
	var result bool
	err := q.QueryRow(ctx, `SELECT `+namePending("c")+` FROM client c WHERE c.account_id=$1 AND c.id=$2 AND c.merged_into IS NULL`, accountID, clientID).Scan(&result)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, domain.ErrNotFound
	}
	return result, err
}

// RegisteredIDs returns registration status for live profiles in one account-scoped read.
func (r *ClientRepository) RegisteredIDs(ctx context.Context, q Querier, accountID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]bool, error) {
	result := make(map[uuid.UUID]bool, len(ids))
	if len(ids) == 0 {
		return result, nil
	}
	rows, err := q.Query(ctx, `SELECT c.id, `+registered("c")+` FROM client c WHERE c.account_id=$1 AND c.id=ANY($2::uuid[]) AND c.merged_into IS NULL`, accountID, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var active bool
		if err := rows.Scan(&id, &active); err != nil {
			return nil, err
		}
		result[id] = active
	}
	return result, rows.Err()
}

func namePending(alias string) string {
	return `EXISTS(SELECT 1 FROM client_contact cc JOIN client_contact_outbox o
 ON o.account_id=cc.account_id AND o.kind=cc.kind AND o.value=cc.value
 AND o.purpose='REQUEST_NAME' AND o.status<>'COMPLETED'
 WHERE cc.account_id=` + alias + `.account_id AND cc.client_id=` + alias + `.id AND cc.retired_at IS NULL)`
}

// DestinationsBelongToAnotherClient checks account-level contact associations for the recipient values.
func (r *ClientRepository) DestinationsBelongToAnotherClient(ctx context.Context, q Querier, accountID uuid.UUID, clientID *uuid.UUID, phones, emails []string) (bool, error) {
	var conflict bool
	err := q.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM client_contact contact
		JOIN client profile ON profile.account_id=contact.account_id AND profile.id=contact.client_id
		WHERE contact.account_id=$1 AND contact.client_id IS DISTINCT FROM $2
		  AND profile.merged_into IS NULL AND contact.verified_at IS NOT NULL AND contact.retired_at IS NULL
		  AND ((contact.kind='WHATSAPP' AND contact.value=ANY($3::text[]))
		    OR (contact.kind='EMAIL' AND contact.value=ANY($4::text[])))
	)`, accountID, clientID, phones, emails).Scan(&conflict)
	return conflict, err
}

// LockNewClientContacts serializes provisional profile creation with intake for the same contact.
func (r *ClientRepository) LockNewClientContacts(ctx context.Context, q Querier, accountID uuid.UUID, in domain.NewClient) error {
	keys := make([]string, 0, 2)
	if in.Phone != nil {
		keys = append(keys, "contact:WHATSAPP:"+*in.Phone)
	}
	if in.Email != nil {
		keys = append(keys, "contact:EMAIL:"+*in.Email)
	}
	return (&ClientContactRepository{}).Lock(ctx, q, accountID, keys...)
}

// IsRegistered reports whether the profile has a customer account: an active identity with its CUIT.
func (r *ClientRepository) IsRegistered(ctx context.Context, q Querier, accountID, clientID uuid.UUID) (bool, error) {
	var result bool
	err := q.QueryRow(ctx, `SELECT `+registered("c")+` FROM client c WHERE c.account_id=$1 AND c.id=$2`, accountID, clientID).Scan(&result)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, domain.ErrNotFound
	}
	return result, err
}

// GetRequestContact reads the original request's declared data within its account and branch.
func (r *ClientRepository) GetRequestContact(ctx context.Context, q Querier, accountID, branchID, rfqID uuid.UUID) (*domain.ClientContactHints, error) {
	var hints domain.ClientContactHints
	err := q.QueryRow(ctx, `SELECT NULLIF(m.payload->'contact'->>'tax_id',''),
 COALESCE(NULLIF(m.payload->'contact'->>'name',''),r.client_label),
 COALESCE(NULLIF(m.payload->'contact'->>'phone',''),NULLIF(w.sender_id,'')),COALESCE(NULLIF(m.payload->'contact'->>'email',''),NULLIF(e.sender_id,''))
 FROM rfq r LEFT JOIN LATERAL (
 SELECT im.payload FROM inbound_channel_message im
 JOIN channel ch ON ch.account_id=im.account_id AND ch.branch_id=im.branch_id AND ch.id=im.channel_id AND ch.type='WEBAPP'
 WHERE im.account_id=r.account_id AND im.branch_id=r.branch_id AND im.rfq_id=r.id ORDER BY im.created_at,im.id LIMIT 1
 ) m ON TRUE
 LEFT JOIN LATERAL(SELECT im.sender_id FROM inbound_channel_message im JOIN channel c ON c.account_id=im.account_id AND c.branch_id=im.branch_id AND c.id=im.channel_id AND c.type='WHATSAPP' WHERE im.account_id=r.account_id AND im.branch_id=r.branch_id AND im.rfq_id=r.id ORDER BY im.created_at,im.id LIMIT 1) w ON TRUE
 LEFT JOIN LATERAL(SELECT im.sender_id FROM inbound_channel_message im JOIN channel c ON c.account_id=im.account_id AND c.branch_id=im.branch_id AND c.id=im.channel_id AND c.type='EMAIL' WHERE im.account_id=r.account_id AND im.branch_id=r.branch_id AND im.rfq_id=r.id ORDER BY im.created_at,im.id LIMIT 1) e ON TRUE
 WHERE r.account_id=$1 AND r.branch_id=$2 AND r.id=$3`, accountID, branchID, rfqID).Scan(&hints.TaxID, &hints.Name, &hints.Phone, &hints.Email)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	return &hints, err
}
