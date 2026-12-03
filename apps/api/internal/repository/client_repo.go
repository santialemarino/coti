package repository

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/shopspring/decimal"

	"github.com/santialemarino/coti/apps/api/internal/domain"
)

const clientColumns = `id, account_id, name, phone, email, origin_channel, notes, tax_id,
	created_at, updated_at`

// ClientRepository owns account-scoped client profiles and their accepted-sale projection.
type ClientRepository struct{}

// NewClientRepository builds a ClientRepository.
func NewClientRepository() *ClientRepository { return &ClientRepository{} }

// ListSummaries returns every account client with accepted-sale activity visible to the caller.
func (r *ClientRepository) ListSummaries(
	ctx context.Context, q Querier, tenant domain.Tenant,
) ([]domain.ClientSummary, error) {
	rows, err := q.Query(ctx, `SELECT client.id, client.account_id, client.name, client.phone,
		client.email, client.origin_channel, client.notes, client.tax_id, client.created_at, client.updated_at,
		count(quote.id)::integer,
		max(COALESCE(accepted.accepted_at, quote.updated_at)),
		`+registered("client")+`, `+namePending("client")+`
		FROM client
		LEFT JOIN quote ON quote.account_id = client.account_id
		  AND quote.client_id = client.id
		  AND quote.current_status = 'ACCEPTED'
		  AND ($2::uuid[] IS NULL OR quote.branch_id = ANY($2::uuid[]))
		  AND ($3::uuid IS NULL OR quote.seller_id = $3 OR quote.seller_id IS NULL)
		LEFT JOIN LATERAL (
		  SELECT max(change.changed_at) AS accepted_at
		  FROM quote_status_change change
		  WHERE change.account_id = quote.account_id AND change.quote_id = quote.id
		    AND change.new_status = 'ACCEPTED'
		) accepted ON quote.id IS NOT NULL
		WHERE client.account_id = $1 AND client.merged_into IS NULL
		GROUP BY client.id
		ORDER BY max(COALESCE(accepted.accepted_at, quote.updated_at)) DESC NULLS LAST,
		  lower(COALESCE(client.name, client.email, client.phone, '')), client.id`,
		tenant.AccountID, tenant.BranchFilter(), sellerParam(tenant))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	summaries := make([]domain.ClientSummary, 0)
	for rows.Next() {
		var summary domain.ClientSummary
		var origin *string
		if err := rows.Scan(&summary.ID, &summary.AccountID, &summary.Name, &summary.Phone,
			&summary.Email, &origin, &summary.Notes, &summary.TaxID, &summary.CreatedAt, &summary.UpdatedAt,
			&summary.AcceptedQuoteCount, &summary.LastAcceptedAt, &summary.Registered, &summary.NamePending); err != nil {
			return nil, err
		}
		setClientOrigin(&summary.Client, origin)
		summaries = append(summaries, summary)
	}
	return summaries, rows.Err()
}

// GetByID loads one account-scoped client.
func (r *ClientRepository) GetByID(ctx context.Context, q Querier, accountID,
	clientID uuid.UUID) (*domain.Client, error) {
	return scanClient(q.QueryRow(ctx, `SELECT `+clientColumns+`
		FROM client WHERE account_id = $1 AND id = $2 AND merged_into IS NULL`, accountID, clientID))
}

// GetSurvivor returns the live profile a merged one ended up in, or the profile itself when live.
func (r *ClientRepository) GetSurvivor(ctx context.Context, q Querier, accountID,
	clientID uuid.UUID) (uuid.UUID, error) {
	var id uuid.UUID
	err := q.QueryRow(ctx, `WITH RECURSIVE chain(id, merged_into, depth) AS (
		  SELECT id, merged_into, 0 FROM client WHERE account_id = $1 AND id = $2
		  UNION ALL
		  SELECT c.id, c.merged_into, chain.depth + 1 FROM client c
		  JOIN chain ON c.account_id = $1 AND c.id = chain.merged_into
		  WHERE chain.depth < 32
		)
		SELECT id FROM chain WHERE merged_into IS NULL`, accountID, clientID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, domain.ErrNotFound
	}
	return id, err
}

// FindByContacts returns exact phone or email matches for seller confirmation.
func (r *ClientRepository) FindByContacts(
	ctx context.Context, q Querier, accountID uuid.UUID, phone, email *string,
) ([]domain.Client, error) {
	rows, err := q.Query(ctx, `SELECT `+clientColumns+`
		FROM client
		WHERE account_id=$1 AND merged_into IS NULL AND EXISTS(SELECT 1 FROM client_contact cc WHERE cc.account_id=client.account_id AND cc.client_id=client.id AND cc.verified_at IS NOT NULL AND cc.retired_at IS NULL AND ((cc.kind='WHATSAPP' AND cc.value=$2::text) OR (cc.kind='EMAIL' AND cc.value=$3::text)))
		ORDER BY updated_at DESC, id
		LIMIT 10`, accountID, phone, email)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	clients := make([]domain.Client, 0)
	for rows.Next() {
		client, scanErr := scanClient(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		clients = append(clients, *client)
	}
	return clients, rows.Err()
}

// ListAcceptedSales returns a client's accepted quotes inside the caller's branch and seller reach,
// each with its invoice facts as a server in env reads them.
func (r *ClientRepository) ListAcceptedSales(
	ctx context.Context, q Querier, tenant domain.Tenant, clientID uuid.UUID, env domain.ARCAEnvironment,
) ([]domain.ClientSale, error) {
	rows, err := q.Query(ctx, `SELECT q.id, q.rfq_id, q.number, q.branch_id,
		branch.name, version.total,
		COALESCE(accepted.accepted_at, q.updated_at),
		q.paid_at, q.invoice_waived_at, closure.invoiced, closure.pending
		FROM quote q
		JOIN branch ON branch.account_id = q.account_id AND branch.id = q.branch_id
		JOIN quote_version version ON version.account_id = q.account_id
		  AND version.id = q.current_version_id
		LEFT JOIN LATERAL (
		  SELECT max(change.changed_at) AS accepted_at
		  FROM quote_status_change change
		  WHERE change.account_id = q.account_id AND change.quote_id = q.id
		    AND change.new_status = 'ACCEPTED'
		) accepted ON TRUE
		`+saleInvoiceFacts("$5")+`
		WHERE q.account_id = $1 AND q.client_id = $2
		  AND q.current_status = 'ACCEPTED'
		  AND ($3::uuid[] IS NULL OR q.branch_id = ANY($3::uuid[]))
		  AND ($4::uuid IS NULL OR q.seller_id = $4 OR q.seller_id IS NULL)
		ORDER BY COALESCE(accepted.accepted_at, q.updated_at) DESC, q.id`,
		tenant.AccountID, clientID, tenant.BranchFilter(), sellerParam(tenant), env)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	sales := make([]domain.ClientSale, 0)
	for rows.Next() {
		var sale domain.ClientSale
		var total decimal.Decimal
		if err := rows.Scan(&sale.QuoteID, &sale.RFQID, &sale.Number, &sale.BranchID,
			&sale.BranchName, &total, &sale.AcceptedAt, &sale.Closure.PaidAt,
			&sale.Closure.InvoiceWaivedAt, &sale.Closure.Invoiced, &sale.Closure.InvoicePending); err != nil {
			return nil, err
		}
		sale.Total = total
		sales = append(sales, sale)
	}
	return sales, rows.Err()
}

// GetActivity aggregates a client's visible open and confirmed accepted quotes.
func (r *ClientRepository) GetActivity(
	ctx context.Context, q Querier, tenant domain.Tenant, clientID uuid.UUID,
) (domain.ClientActivity, error) {
	var activity domain.ClientActivity
	err := q.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE q.current_status <> 'ACCEPTED'),
		       count(*) FILTER (WHERE q.current_status = 'ACCEPTED'),
		       max(COALESCE(accepted.accepted_at, q.updated_at)) FILTER (WHERE q.current_status = 'ACCEPTED'),
		       round(avg(version.total) FILTER (WHERE q.current_status = 'ACCEPTED'), 2)::text
		FROM quote q
		LEFT JOIN quote_version version ON version.account_id = q.account_id
		  AND version.id = q.current_version_id
		LEFT JOIN LATERAL (
		  SELECT max(change.changed_at) AS accepted_at
		  FROM quote_status_change change
		  WHERE change.account_id = q.account_id AND change.quote_id = q.id
		    AND change.new_status = 'ACCEPTED'
		) accepted ON q.current_status = 'ACCEPTED'
		WHERE q.account_id = $1 AND q.client_id = $2
		  AND ($3::uuid[] IS NULL OR q.branch_id = ANY($3::uuid[]))
		  AND ($4::uuid IS NULL OR q.seller_id = $4 OR q.seller_id IS NULL)
		  AND ((q.current_status = 'ACCEPTED' AND q.acceptance_unconfirmed_at IS NULL)
		    OR (q.current_status IN ('DRAFT', 'QUOTED', 'SENT', 'CHANGE_REQUESTED') AND q.archived_at IS NULL))`,
		tenant.AccountID, clientID, tenant.BranchFilter(), sellerParam(tenant),
	).Scan(&activity.OpenQuotes, &activity.AcceptedCount, &activity.LastAcceptedAt, &activity.AverageTicket)
	return activity, err
}

// Create adds an account-scoped client without duplicating a fiscal identifier.
func (r *ClientRepository) Create(ctx context.Context, q Querier, accountID uuid.UUID,
	in domain.NewClient) (*domain.Client, error) {
	client, err := scanClient(q.QueryRow(ctx, `INSERT INTO client
		(account_id, name, phone, email, origin_channel, tax_id)
		VALUES ($1, $2, $3, $4, $5, $6) RETURNING `+clientColumns,
		accountID, in.Name, in.Phone, in.Email, in.OriginChannel, in.TaxID))
	if isUniqueViolation(err, "uq_client_account_tax_id") {
		return nil, domain.ErrConflict
	}
	return client, err
}

// UpdateNotes replaces a live client's internal notes.
func (r *ClientRepository) UpdateNotes(ctx context.Context, q Querier, accountID, clientID uuid.UUID,
	notes *string) (*domain.Client, error) {
	return scanClient(q.QueryRow(ctx, `UPDATE client SET notes = $3, updated_at = now()
		WHERE account_id = $1 AND id = $2 AND merged_into IS NULL RETURNING `+clientColumns,
		accountID, clientID, notes))
}

const clientDeletionEligibility = `target.merged_into IS NULL AND target.tax_id IS NULL
  AND NOT EXISTS (
    SELECT 1 FROM client_contact contact
    JOIN customer_contact_ownership ownership ON ownership.account_id = contact.account_id AND ownership.contact_id = contact.id
    WHERE contact.account_id = target.account_id AND contact.client_id = target.id
  )
  AND NOT EXISTS (SELECT 1 FROM client dependent WHERE dependent.account_id = target.account_id AND (dependent.merged_into = target.id))
  AND NOT EXISTS (SELECT 1 FROM client_contact_challenge dependent WHERE dependent.account_id = target.account_id AND (dependent.client_id = target.id))
  AND NOT EXISTS (SELECT 1 FROM client_contact_observation dependent WHERE dependent.account_id = target.account_id AND (dependent.source_client_id = target.id OR dependent.candidate_client_id = target.id))
  AND NOT EXISTS (SELECT 1 FROM client_merge_audit dependent WHERE dependent.account_id = target.account_id AND (dependent.source_client_id = target.id OR dependent.target_client_id = target.id))
  AND NOT EXISTS (SELECT 1 FROM client_tag dependent WHERE dependent.account_id = target.account_id AND (dependent.client_id = target.id))
  AND NOT EXISTS (SELECT 1 FROM client_tag_exclusion dependent WHERE dependent.account_id = target.account_id AND (dependent.client_id = target.id))
  AND NOT EXISTS (SELECT 1 FROM notification dependent WHERE dependent.account_id = target.account_id AND (dependent.client_id = target.id))
  AND NOT EXISTS (SELECT 1 FROM quote dependent WHERE dependent.account_id = target.account_id AND (dependent.client_id = target.id))
  AND NOT EXISTS (SELECT 1 FROM rfq dependent WHERE dependent.account_id = target.account_id AND (dependent.client_id = target.id))`

// CanDelete reports whether the profile still satisfies the same rules as deletion.
func (r *ClientRepository) CanDelete(ctx context.Context, q Querier, accountID, clientID uuid.UUID) (bool, error) {
	var allowed bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM client target
    WHERE target.account_id = $1 AND target.id = $2 AND `+clientDeletionEligibility+`)`, accountID, clientID).Scan(&allowed)
	return allowed, err
}

// Delete removes a profile only while its commercial and portal history can be preserved.
func (r *ClientRepository) Delete(ctx context.Context, q Querier, accountID, clientID uuid.UUID) error {
	tag, err := q.Exec(ctx, `DELETE FROM client target
    WHERE target.account_id = $1 AND target.id = $2 AND `+clientDeletionEligibility, accountID, clientID)
	var constraint *pgconn.PgError
	if errors.As(err, &constraint) && constraint.Code == "23503" {
		return domain.ErrConflict
	}
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		_, err := r.GetByID(ctx, q, accountID, clientID)
		if err != nil {
			return err
		}
		return domain.ErrConflict
	}
	return nil
}

func scanClient(row pgx.Row) (*domain.Client, error) {
	var client domain.Client
	var origin *string
	err := row.Scan(&client.ID, &client.AccountID, &client.Name, &client.Phone, &client.Email,
		&origin, &client.Notes, &client.TaxID, &client.CreatedAt, &client.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	setClientOrigin(&client, origin)
	return &client, nil
}

func setClientOrigin(client *domain.Client, origin *string) {
	if origin == nil {
		return
	}
	value := domain.ClientOrigin(*origin)
	client.OriginChannel = &value
}
