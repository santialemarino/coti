package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/santialemarino/coti/apps/api/internal/domain"
)

const quoteColumns = `id, account_id, number, branch_id, client_id, rfq_id, seller_id,
	current_version_id, current_status, expires_at, archived_at, needs_followup,
	followup_flagged_at, created_at, updated_at, paid_at, paid_by_user_id, invoice_waived_at,
	invoice_waived_by_user_id, acceptance_unconfirmed_at`

const quoteVersionColumns = `id, account_id, quote_id, author_id, version_number, currency, total,
	is_immutable, frozen_at, comment, created_at`

const quoteItemColumns = `id, account_id, version_id, product_id, requested_description,
	quantity, unit, unit_price_snapshot, min_price_snapshot, subtotal, confidence_score,
	match_status, quantity_rationale, created_at, source_item_id`

// ListItemsWithProduct joins product, whose id and unit columns would collide with the
// unqualified ones, so this projection carries its table prefix.
const quoteItemColumnsPrefixed = `qi.id, qi.account_id, qi.version_id, qi.product_id,
	qi.requested_description, qi.quantity, qi.unit, qi.unit_price_snapshot,
	qi.min_price_snapshot, qi.subtotal, qi.confidence_score, qi.match_status,
	qi.quantity_rationale, qi.created_at, qi.source_item_id`

const quoteStatusChangeColumns = `id, account_id, quote_id, previous_status, new_status,
	user_id, changed_at, created_at`

// The catalog identity trails the row's own columns: it is joined from product, which a combo
// alternative points at with nothing, so all three come back empty there.
const quoteItemAlternativeColumns = `alternative.id, alternative.account_id,
	alternative.quote_item_id, alternative.product_id, alternative.combo_id, alternative.type,
	alternative.recommendation_type, alternative.origin, alternative.rank, alternative.confidence_score,
	alternative.price_snapshot, alternative.min_price_snapshot, alternative.approved_by_seller, alternative.chosen_by_client,
	alternative.created_at, product.code, product.canonical_name, product.unit`

const quoteRFQIndex = "uq_quote_rfq"
const quoteVersionIndex = "uq_quote_version"
const quoteVersionDraftIndex = "uq_quote_version_draft"

// QuoteRepository owns persistence for quotes, versions, items, and status history.
type QuoteRepository struct{}

// NewQuoteRepository builds a QuoteRepository.
func NewQuoteRepository() *QuoteRepository {
	return &QuoteRepository{}
}

// GetByID loads one quote, scoped to the account and to the branch it belongs to. Filtering the
// branch is load-bearing: row level security guards the account boundary only, so a branch taken
// from a request and left out of the predicate would read another branch of the caller's account.
func (r *QuoteRepository) GetByID(
	ctx context.Context, q Querier, accountID, branchID, id uuid.UUID,
) (*domain.Quote, error) {
	return scanQuote(q.QueryRow(ctx,
		`SELECT `+quoteColumns+`
		 FROM quote
		 WHERE account_id = $1 AND branch_id = $2 AND id = $3`,
		accountID, branchID, id))
}

// HasLiveInvoice reports whether the quote has an invoice or credit note in flight with ARCA, or an
// invoice issued in env or in production that no issued credit note cancelled.
func (r *QuoteRepository) HasLiveInvoice(
	ctx context.Context, q Querier, accountID, branchID, quoteID uuid.UUID, env domain.ARCAEnvironment,
) (bool, error) {
	var live bool
	err := q.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM invoice i WHERE account_id = $1 AND quote_id = $2 AND branch_id = $3
		   AND (status = 'PENDING' OR (status = 'ISSUED' AND kind = 'INVOICE'
		     AND (environment = $4 OR environment = 'PRODUCTION') AND NOT `+invoiceCredited+`)))`,
		accountID, quoteID, branchID, env).Scan(&live)
	return live, err
}

// GetByIDForUpdate locks one branch-scoped quote while a delivery operation is prepared.
func (r *QuoteRepository) GetByIDForUpdate(
	ctx context.Context, q Querier, accountID, branchID, id uuid.UUID,
) (*domain.Quote, error) {
	return scanQuote(q.QueryRow(ctx,
		`SELECT `+quoteColumns+`
		 FROM quote
		 WHERE account_id = $1 AND branch_id = $2 AND id = $3
		 FOR UPDATE`, accountID, branchID, id))
}

// GetByIDForUpdateInAccount locks a quote found by id within the account alone, for background
// work that starts from a row already scoped to the account rather than from a request.
func (r *QuoteRepository) GetByIDForUpdateInAccount(
	ctx context.Context, q Querier, accountID, id uuid.UUID,
) (*domain.Quote, error) {
	return scanQuote(q.QueryRow(ctx,
		`SELECT `+quoteColumns+`
		 FROM quote
		 WHERE account_id = $1 AND id = $2
		 FOR UPDATE`, accountID, id))
}

// GetByVersionID loads the quote a version belongs to, scoped to the account. It is what a public
// token resolves through: the token names a send, the send names a version, and the customer's
// answer has to reach the quote. Branch is not filtered because it is not known yet — the quote is
// where it is read from.
func (r *QuoteRepository) GetByVersionID(
	ctx context.Context, q Querier, accountID, versionID uuid.UUID,
) (*domain.Quote, error) {
	return scanQuote(q.QueryRow(ctx,
		`SELECT `+quoteColumns+`
		 FROM quote
		 WHERE account_id = $1
		   AND id = (SELECT quote_id FROM quote_version WHERE id = $2 AND account_id = $1)`,
		accountID, versionID))
}

// LockOrderRevision locks the revision of a quote already scoped by its caller.
func (r *QuoteRepository) LockOrderRevision(ctx context.Context, q Querier, accountID, rfqID uuid.UUID) (int64, error) {
	var revision int64
	err := q.QueryRow(ctx, `SELECT revision FROM rfq_revision WHERE account_id = $1 AND rfq_id = $2 FOR UPDATE`,
		accountID, rfqID).Scan(&revision)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return revision, err
}

// GetByRFQID loads the quote associated with an RFQ, scoped to the account. Branch filtering
// is not needed here because RFQ→quote is 1-to-1 and the RFQ already validated the branch.
func (r *QuoteRepository) GetByRFQID(
	ctx context.Context, q Querier, accountID, rfqID uuid.UUID,
) (*domain.Quote, error) {
	return scanQuote(q.QueryRow(ctx, quoteByRFQIDSQL, accountID, rfqID))
}

const quoteByRFQIDSQL = `SELECT ` + quoteColumns + `
		 FROM quote
		 WHERE account_id = $1 AND rfq_id = $2`

// Create inserts a quote shell.
func (r *QuoteRepository) Create(
	ctx context.Context, q Querier, accountID uuid.UUID, in domain.NewQuote,
) (*domain.Quote, error) {
	quote, err := scanQuote(q.QueryRow(ctx,
		`WITH allocated AS (
		   INSERT INTO quote_number_counter (account_id, last_number)
		   VALUES ($1, 1)
		   ON CONFLICT (account_id) DO UPDATE
		     SET last_number = quote_number_counter.last_number + 1, updated_at = now()
		   RETURNING last_number
		 )
		 INSERT INTO quote (account_id, number, branch_id, client_id, rfq_id, seller_id,
		                    current_status, expires_at)
		 SELECT $1, allocated.last_number, $2, $3, $4, $5, $6, $7 FROM allocated
		 RETURNING `+quoteColumns,
		accountID, in.BranchID, in.ClientID, in.RFQID, in.SellerID, in.CurrentStatus, in.ExpiresAt))
	if isUniqueViolation(err, quoteRFQIndex) {
		return nil, domain.ErrConflict
	}
	return quote, err
}

// UpdateCurrentVersion writes the quote's current version pointer.
func (r *QuoteRepository) UpdateCurrentVersion(
	ctx context.Context, q Querier, accountID, quoteID, versionID uuid.UUID,
) (*domain.Quote, error) {
	return scanQuote(q.QueryRow(ctx,
		`UPDATE quote
		 SET current_version_id = $3
		 WHERE account_id = $1 AND id = $2
		 RETURNING `+quoteColumns,
		accountID, quoteID, versionID))
}

// UpdateStatus moves the quote's derived status, and only from the status the caller read. Matching
// no row is a conflict rather than an absence: the transition is atomic because of that predicate.
// Leaving ACCEPTED drops a pending confirmation with it.
func (r *QuoteRepository) UpdateStatus(
	ctx context.Context, q Querier, accountID, branchID, quoteID uuid.UUID,
	from, to domain.QuoteStatus,
) (*domain.Quote, error) {
	quote, err := scanQuote(q.QueryRow(ctx,
		`UPDATE quote
		 SET current_status = $5,
		     acceptance_unconfirmed_at = CASE WHEN $5::quote_status = 'ACCEPTED'
		       THEN acceptance_unconfirmed_at END
		 WHERE account_id = $1 AND branch_id = $2 AND id = $3 AND current_status = $4
		 RETURNING `+quoteColumns,
		accountID, branchID, quoteID, from, to))
	if errors.Is(err, domain.ErrNotFound) {
		return nil, domain.ErrConflict
	}
	return quote, err
}

// SetAcceptanceUnconfirmed marks an accepted quote as waiting for the seller's confirmation, or
// clears the mark when at is nil.
func (r *QuoteRepository) SetAcceptanceUnconfirmed(
	ctx context.Context, q Querier, accountID, branchID, quoteID uuid.UUID, at *time.Time,
) (*domain.Quote, error) {
	return scanQuote(q.QueryRow(ctx,
		`UPDATE quote SET acceptance_unconfirmed_at = $4
		 WHERE account_id = $1 AND branch_id = $2 AND id = $3 AND current_status = 'ACCEPTED'
		 RETURNING `+quoteColumns,
		accountID, branchID, quoteID, at))
}

// DeleteDraftVersion removes a quote's mutable version once nothing points at it: its lines,
// alternatives and discounts are the caller's to remove first.
func (r *QuoteRepository) DeleteDraftVersion(
	ctx context.Context, q Querier, accountID, quoteID, versionID uuid.UUID,
) error {
	if _, err := q.Exec(ctx,
		`DELETE FROM quote_representation
		 WHERE account_id = $1 AND quote_id = $2 AND version_id = $3`,
		accountID, quoteID, versionID); err != nil {
		return err
	}
	tag, err := q.Exec(ctx,
		`DELETE FROM quote_version
		 WHERE account_id = $1 AND quote_id = $2 AND id = $3 AND is_immutable = FALSE`,
		accountID, quoteID, versionID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return domain.ErrConflict
	}
	return nil
}

// Archive flags a quote as archived in whatever status it is. Archived is an orthogonal flag, not
// a transition: it sets the timestamp without touching current_status. It refuses (no row
// matched) when the quote is absent or already archived.
func (r *QuoteRepository) Archive(
	ctx context.Context, q Querier, accountID, branchID, quoteID uuid.UUID,
) (*domain.Quote, error) {
	quote, err := scanQuote(q.QueryRow(ctx,
		`UPDATE quote
		 SET archived_at = now()
		 WHERE account_id = $1 AND branch_id = $2 AND id = $3
		   AND archived_at IS NULL
		 RETURNING `+quoteColumns,
		accountID, branchID, quoteID))
	if errors.Is(err, domain.ErrNotFound) {
		return nil, domain.ErrConflict
	}
	return quote, err
}

// Unarchive clears the archived timestamp, returning the quote to the list.
func (r *QuoteRepository) Unarchive(
	ctx context.Context, q Querier, accountID, branchID, quoteID uuid.UUID,
) (*domain.Quote, error) {
	quote, err := scanQuote(q.QueryRow(ctx,
		`UPDATE quote
		 SET archived_at = NULL
		 WHERE account_id = $1 AND branch_id = $2 AND id = $3 AND archived_at IS NOT NULL
		 RETURNING `+quoteColumns,
		accountID, branchID, quoteID))
	if errors.Is(err, domain.ErrNotFound) {
		return nil, domain.ErrConflict
	}
	return quote, err
}

// ClaimForEdit locks a quote for an edit and records the edit as activity, in one statement: the
// row lock keeps the inactivity sweep from archiving it between the guard and the write, and the
// touched updated_at is what the sweep measures. A refused edit rolls both back with its transaction.
func (r *QuoteRepository) ClaimForEdit(
	ctx context.Context, q Querier, accountID, branchID, quoteID uuid.UUID,
) (*domain.Quote, error) {
	return scanQuote(q.QueryRow(ctx,
		`UPDATE quote
		 SET updated_at = now()
		 WHERE account_id = $1 AND branch_id = $2 AND id = $3
		 RETURNING `+quoteColumns,
		accountID, branchID, quoteID))
}

// SetPaid marks the quote paid by userID now, or clears the mark when userID is nil. A quote
// already in the asked state is returned untouched, so a repeat neither moves updated_at nor
// rewrites who marked it.
func (r *QuoteRepository) SetPaid(
	ctx context.Context, q Querier, accountID, branchID, quoteID uuid.UUID, userID *uuid.UUID,
) (*domain.Quote, error) {
	quote, err := scanQuote(q.QueryRow(ctx,
		`UPDATE quote
		 SET paid_at = CASE WHEN $4::uuid IS NULL THEN NULL ELSE now() END, paid_by_user_id = $4
		 WHERE account_id = $1 AND branch_id = $2 AND id = $3
		   AND (paid_by_user_id IS NULL) <> ($4::uuid IS NULL)
		 RETURNING `+quoteColumns,
		accountID, branchID, quoteID, userID))
	if errors.Is(err, domain.ErrNotFound) {
		return r.GetByID(ctx, q, accountID, branchID, quoteID)
	}
	return quote, err
}

// SetInvoiceWaived records «No requiere factura» by userID now, or clears it when userID is nil.
// A quote already in the asked state is returned untouched.
func (r *QuoteRepository) SetInvoiceWaived(
	ctx context.Context, q Querier, accountID, branchID, quoteID uuid.UUID, userID *uuid.UUID,
) (*domain.Quote, error) {
	quote, err := scanQuote(q.QueryRow(ctx,
		`UPDATE quote
		 SET invoice_waived_at = CASE WHEN $4::uuid IS NULL THEN NULL ELSE now() END,
		     invoice_waived_by_user_id = $4
		 WHERE account_id = $1 AND branch_id = $2 AND id = $3
		   AND (invoice_waived_by_user_id IS NULL) <> ($4::uuid IS NULL)
		 RETURNING `+quoteColumns,
		accountID, branchID, quoteID, userID))
	if errors.Is(err, domain.ErrNotFound) {
		return r.GetByID(ctx, q, accountID, branchID, quoteID)
	}
	return quote, err
}

// ArchiveInactiveCrossAccount archives up to limit quotes, across every account, that sit in one of
// statuses and whose row has not changed since before; a SENT one also needs its offer to have
// lapsed by now, so a live link is never withdrawn. Inactivity is quote.updated_at, which every
// transition, send, assignment, line edit and unarchive moves. It runs on a scheduled job's owner
// connection.
func (r *QuoteRepository) ArchiveInactiveCrossAccount(
	ctx context.Context, q Querier, statuses []domain.QuoteStatus, before, now time.Time, limit int,
) ([]domain.ArchivedQuote, error) {
	names := make([]string, len(statuses))
	for i, status := range statuses {
		names[i] = string(status)
	}
	// SKIP LOCKED leaves a quote a seller is writing right now for the next firing.
	rows, err := q.Query(ctx,
		`WITH stale AS (
		   SELECT id, updated_at FROM quote
		   WHERE archived_at IS NULL
		     AND current_status = ANY($1::quote_status[])
		     AND updated_at < $2
		     AND (current_status <> 'SENT' OR expires_at < $4)
		   ORDER BY updated_at, id
		   LIMIT $3
		   FOR UPDATE SKIP LOCKED
		 )
		 UPDATE quote
		 SET archived_at = now()
		 FROM stale
		 WHERE quote.id = stale.id
		 RETURNING quote.account_id, quote.branch_id, quote.id, quote.number,
		           quote.current_status, stale.updated_at`,
		names, before, limit, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	archived := make([]domain.ArchivedQuote, 0)
	for rows.Next() {
		var quote domain.ArchivedQuote
		if err := rows.Scan(&quote.AccountID, &quote.BranchID, &quote.QuoteID, &quote.Number,
			&quote.Status, &quote.LastActivityAt); err != nil {
			return nil, err
		}
		archived = append(archived, quote)
	}
	return archived, rows.Err()
}

// ArchiveExpiredSentCrossAccount archives sent offers that expired before the cutoff.
func (r *QuoteRepository) ArchiveExpiredSentCrossAccount(ctx context.Context, q Querier, before time.Time, limit int) (int, error) {
	result, err := q.Exec(ctx, `WITH expired AS (
		SELECT account_id, branch_id, id
		FROM quote
		WHERE current_status='SENT' AND archived_at IS NULL AND expires_at < $1
		ORDER BY expires_at, id
		LIMIT $2
		FOR UPDATE SKIP LOCKED
	)
	UPDATE quote SET archived_at = now()
	FROM expired
	WHERE quote.account_id = expired.account_id AND quote.branch_id = expired.branch_id AND quote.id = expired.id`, before, limit)
	return int(result.RowsAffected()), err
}

// FlagStalledCrossAccount raises the follow-up flag on up to limit quotes, across every account,
// that sit unarchived and unflagged in one of statuses and whose row has not changed since before.
// The flag write leaves quote.updated_at alone (set_quote_updated_at), and the next write to the
// quote clears it. It runs on a scheduled job's owner connection.
func (r *QuoteRepository) FlagStalledCrossAccount(
	ctx context.Context, q Querier, statuses []domain.QuoteStatus, before time.Time, limit int,
) ([]domain.FlaggedQuote, error) {
	names := make([]string, len(statuses))
	for i, status := range statuses {
		names[i] = string(status)
	}
	// SKIP LOCKED leaves a quote a seller is writing right now for the next firing.
	rows, err := q.Query(ctx,
		`WITH stale AS (
		   SELECT id, updated_at FROM quote
		   WHERE archived_at IS NULL
		     AND NOT needs_followup
		     AND current_status = ANY($1::quote_status[])
		     AND (current_status <> 'SENT' OR expires_at IS NULL OR expires_at > now())
		     AND updated_at < $2
		   ORDER BY updated_at, id
		   LIMIT $3
		   FOR UPDATE SKIP LOCKED
		 )
		 UPDATE quote
		 SET needs_followup = TRUE, followup_flagged_at = now()
		 FROM stale
		 WHERE quote.id = stale.id
		 RETURNING quote.account_id, quote.branch_id, quote.id, quote.number,
		           quote.current_status, stale.updated_at`,
		names, before, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	flagged := make([]domain.FlaggedQuote, 0)
	for rows.Next() {
		var quote domain.FlaggedQuote
		if err := rows.Scan(&quote.AccountID, &quote.BranchID, &quote.QuoteID, &quote.Number,
			&quote.Status, &quote.LastActivityAt); err != nil {
			return nil, err
		}
		flagged = append(flagged, quote)
	}
	return flagged, rows.Err()
}

// ArchiveClosedCrossAccount archives up to limit closed outcomes, across every account, whose row
// has not changed since before: a REJECTED quote, or an ACCEPTED sale complete as
// domain.SaleComplete defines it, with an invoice counted in env or in production. It runs on a
// scheduled job's owner connection.
func (r *QuoteRepository) ArchiveClosedCrossAccount(
	ctx context.Context, q Querier, env domain.ARCAEnvironment, before time.Time, limit int,
) ([]domain.ArchivedQuote, error) {
	// SKIP LOCKED leaves a quote a seller is writing right now for the next firing.
	rows, err := q.Query(ctx,
		`WITH closed AS (
		   SELECT q.id, q.updated_at FROM quote q
		   JOIN account a ON a.id = q.account_id
		   WHERE q.archived_at IS NULL
		     AND q.updated_at < $1
		     AND (q.current_status = 'REJECTED'
		          OR (q.current_status = 'ACCEPTED' AND q.paid_at IS NOT NULL
		              AND NOT EXISTS (SELECT 1 FROM invoice p
		                WHERE p.account_id = q.account_id AND p.quote_id = q.id AND p.status = 'PENDING')
		              AND (q.invoice_waived_at IS NOT NULL OR NOT a.invoicing_enabled
		                   OR EXISTS (SELECT 1 FROM invoice i
		                     WHERE i.account_id = q.account_id AND i.quote_id = q.id
		                       AND i.kind = 'INVOICE' AND i.status = 'ISSUED'
		                       AND (i.environment::text = $3 OR i.environment = 'PRODUCTION')
		                       AND NOT `+invoiceCredited+`))))
		   ORDER BY q.updated_at, q.id
		   LIMIT $2
		   FOR UPDATE OF q SKIP LOCKED
		 )
		 UPDATE quote
		 SET archived_at = now()
		 FROM closed
		 WHERE quote.id = closed.id
		 RETURNING quote.account_id, quote.branch_id, quote.id, quote.number,
		           quote.current_status, closed.updated_at`,
		before, limit, string(env))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	archived := make([]domain.ArchivedQuote, 0)
	for rows.Next() {
		var quote domain.ArchivedQuote
		if err := rows.Scan(&quote.AccountID, &quote.BranchID, &quote.QuoteID, &quote.Number,
			&quote.Status, &quote.LastActivityAt); err != nil {
			return nil, err
		}
		archived = append(archived, quote)
	}
	return archived, rows.Err()
}

// SetClient attaches the same account-scoped client used by the quote's RFQ.
func (r *QuoteRepository) SetClient(
	ctx context.Context, q Querier, accountID, branchID, quoteID, clientID uuid.UUID,
) error {
	tag, err := q.Exec(ctx, `UPDATE quote SET client_id = $4
		WHERE account_id = $1 AND branch_id = $2 AND id = $3
		  AND EXISTS (SELECT 1 FROM client WHERE account_id = $1 AND id = $4)`,
		accountID, branchID, quoteID, clientID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// SetExpiry stores the current public validity window on the quote.
func (r *QuoteRepository) SetExpiry(
	ctx context.Context, q Querier, accountID, branchID, quoteID uuid.UUID, expiresAt time.Time,
) error {
	tag, err := q.Exec(ctx, `UPDATE quote SET expires_at = $4
		WHERE account_id = $1 AND branch_id = $2 AND id = $3`,
		accountID, branchID, quoteID, expiresAt)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

const currentQuoteVersionSQL = `SELECT ` + quoteVersionColumns + `
  FROM quote_version
  WHERE account_id = $1 AND id = (
    SELECT current_version_id FROM quote WHERE account_id = $1 AND branch_id = $2 AND id = $3
  )`

// ReadCurrentVersion loads the current version in a read snapshot.
func (r *QuoteRepository) ReadCurrentVersion(ctx context.Context, q Querier, accountID, branchID, quoteID uuid.UUID) (*domain.QuoteVersion, error) {
	return scanQuoteVersion(q.QueryRow(ctx, currentQuoteVersionSQL, accountID, branchID, quoteID))
}

// GetCurrentVersion locks the current version of the scoped quote for a write.
func (r *QuoteRepository) GetCurrentVersion(ctx context.Context, q Querier, accountID, branchID, quoteID uuid.UUID) (*domain.QuoteVersion, error) {
	return scanQuoteVersion(q.QueryRow(ctx, currentQuoteVersionSQL+" FOR UPDATE", accountID, branchID, quoteID))
}

// GetPreviousVersion loads the newest frozen version older than the given number for
// a quote, which the change-request diff compares against the mutable draft. Returns
// domain.ErrNotFound when no frozen predecessor exists.
func (r *QuoteRepository) GetPreviousVersion(
	ctx context.Context, q Querier, accountID, branchID, quoteID uuid.UUID, versionNumber int,
) (*domain.QuoteVersion, error) {
	return scanQuoteVersion(q.QueryRow(ctx,
		`SELECT `+quoteVersionColumns+`
		 FROM quote_version
		 WHERE account_id = $1
		   AND quote_id = (SELECT id FROM quote
		                   WHERE account_id = $1 AND branch_id = $2 AND id = $3)
		   AND version_number < $4
		   AND is_immutable = TRUE
		 ORDER BY version_number DESC
		 LIMIT 1`,
		accountID, branchID, quoteID, versionNumber))
}

// FreezeVersion makes the selected current version permanently immutable.
func (r *QuoteRepository) FreezeVersion(
	ctx context.Context, q Querier, accountID, branchID, quoteID, versionID uuid.UUID,
) (*domain.QuoteVersion, error) {
	return scanQuoteVersion(q.QueryRow(ctx, `UPDATE quote_version version
		SET is_immutable = TRUE, frozen_at = COALESCE(frozen_at, now())
		FROM quote
		WHERE version.account_id = $1 AND version.id = $4
		  AND quote.account_id = $1 AND quote.branch_id = $2 AND quote.id = $3
		  AND quote.current_version_id = $4 AND quote.archived_at IS NULL
		RETURNING version.id, version.account_id, version.quote_id, version.author_id,
		  version.version_number, version.currency, version.total, version.is_immutable,
		  version.frozen_at, version.comment,
		  version.created_at`, accountID, branchID, quoteID, versionID))
}

// CreateVersion inserts a quote version.
func (r *QuoteRepository) CreateVersion(
	ctx context.Context, q Querier, accountID uuid.UUID, in domain.NewQuoteVersion,
) (*domain.QuoteVersion, error) {
	version, err := scanQuoteVersion(q.QueryRow(ctx,
		`INSERT INTO quote_version (account_id, quote_id, author_id, version_number, currency, total,
		                            is_immutable, frozen_at, comment)
		 VALUES ($1, $2, $3, $4, COALESCE(NULLIF($5, ''), 'ARS'), $6, $7,
		         CASE WHEN $7 THEN now() ELSE NULL END, $8)
		 RETURNING `+quoteVersionColumns,
		accountID, in.QuoteID, in.AuthorID, in.VersionNumber, in.Currency, in.Total, in.IsImmutable,
		in.Comment))
	if isUniqueViolation(err, quoteVersionIndex) || isUniqueViolation(err, quoteVersionDraftIndex) {
		return nil, domain.ErrConflict
	}
	return version, err
}

// UpdateVersionTotal writes the version's total.
func (r *QuoteRepository) UpdateVersionTotal(
	ctx context.Context, q Querier, accountID, versionID uuid.UUID, total decimal.Decimal,
) (*domain.QuoteVersion, error) {
	return scanQuoteVersion(q.QueryRow(ctx,
		`UPDATE quote_version
		 SET total = $3
		 WHERE account_id = $1 AND id = $2 AND is_immutable = FALSE
		 RETURNING `+quoteVersionColumns,
		accountID, versionID, total))
}

// UpdateVersionValuation writes the total and its single frozen currency together.
func (r *QuoteRepository) UpdateVersionValuation(
	ctx context.Context, q Querier, accountID, versionID uuid.UUID, total decimal.Decimal,
	currency string,
) (*domain.QuoteVersion, error) {
	return scanQuoteVersion(q.QueryRow(ctx,
		`UPDATE quote_version
		 SET total = $3, currency = $4
		 WHERE account_id = $1 AND id = $2 AND is_immutable = FALSE
		 RETURNING `+quoteVersionColumns,
		accountID, versionID, total, currency))
}

// ListItems loads a version's lines in the order they were written: each batch steps created_at
// per line, and the id settles lines that predate that.
func (r *QuoteRepository) ListItems(
	ctx context.Context, q Querier, accountID, versionID uuid.UUID,
) ([]domain.QuoteItem, error) {
	rows, err := q.Query(ctx,
		`SELECT `+quoteItemColumns+`
		 FROM quote_item
		 WHERE account_id = $1 AND version_id = $2
		 ORDER BY created_at, id`,
		accountID, versionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []domain.QuoteItem
	for rows.Next() {
		item, scanErr := scanQuoteItemRow(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, *item)
	}
	return items, rows.Err()
}

// CreateItems inserts a quote version's line items in one statement, in the order given — the
// order the client listed the materials in.
func (r *QuoteRepository) CreateItems(
	ctx context.Context, q Querier, accountID, versionID uuid.UUID, items []domain.NewQuoteItem,
) ([]domain.QuoteItem, error) {
	// The caller names each line so its candidates can reference it. Left unset, every line would
	// insert the all-zeros uuid: the first order writes it as a real key and the next one collides.
	for i, item := range items {
		if item.ID == uuid.Nil {
			return nil, fmt.Errorf("quote item %d carries no id", i)
		}
	}
	payload, err := json.Marshal(quoteItemPayloads(items))
	if err != nil {
		return nil, err
	}

	rows, err := q.Query(ctx,
		`WITH incoming AS (
		   SELECT *
		   FROM jsonb_to_recordset($3::jsonb) AS x(
		     id uuid,
		     product_id uuid,
		     requested_description text,
		     quantity numeric,
		     unit text,
		     unit_price_snapshot numeric,
		     min_price_snapshot numeric,
		     subtotal numeric,
		     confidence_score numeric,
		     match_status text,
		     quantity_rationale text,
		     source_item_id uuid,
		     position int
		   )
		 )
		 INSERT INTO quote_item (
		   id, account_id, version_id, product_id, requested_description, quantity, unit,
		   unit_price_snapshot, min_price_snapshot, subtotal, confidence_score,
		   match_status, quantity_rationale, source_item_id, created_at
		 )
		 SELECT incoming.id, $1, version.id, incoming.product_id, incoming.requested_description,
		        incoming.quantity, incoming.unit, incoming.unit_price_snapshot,
		        incoming.min_price_snapshot, incoming.subtotal, incoming.confidence_score,
		        incoming.match_status::item_match_status, incoming.quantity_rationale,
		        incoming.source_item_id,
		        -- One instant per line, so the lines keep the caller's order however they are rewritten.
		        now() + incoming.position * interval '1 microsecond'
		 FROM incoming
		 JOIN quote_version version ON version.account_id = $1 AND version.id = $2
		 ORDER BY incoming.position
		 RETURNING `+quoteItemColumns,
		accountID, versionID, payload)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	created := make([]domain.QuoteItem, 0, len(items))
	for rows.Next() {
		item, scanErr := scanQuoteItemRow(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		created = append(created, *item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// The join is what refuses a version of another account: the foreign key alone would accept
	// one, and the row would land in this tenant pointing at somebody else's quote.
	if len(created) != len(items) {
		return nil, domain.ErrNotFound
	}
	return created, nil
}

// DeleteAlternativesByItemIDs removes stale candidate options from mutable version lines.
func (r *QuoteRepository) DeleteAlternativesByItemIDs(
	ctx context.Context, q Querier, accountID, versionID uuid.UUID, itemIDs []uuid.UUID,
) error {
	if len(itemIDs) == 0 {
		return nil
	}
	_, err := q.Exec(ctx,
		`DELETE FROM quote_item_alternative alternative
		 USING quote_item item, quote_version version
		 WHERE alternative.account_id = $1
		   AND alternative.quote_item_id = item.id
		   AND item.account_id = $1 AND item.version_id = $2 AND item.id = ANY($3)
		   AND version.account_id = $1 AND version.id = $2 AND version.is_immutable = FALSE`,
		accountID, versionID, itemIDs)
	return err
}

// DeleteItems removes lines from a mutable quote version in one account-scoped statement.
func (r *QuoteRepository) DeleteItems(
	ctx context.Context, q Querier, accountID, versionID uuid.UUID, itemIDs []uuid.UUID,
) error {
	if len(itemIDs) == 0 {
		return nil
	}
	if err := r.DeleteAlternativesByItemIDs(ctx, q, accountID, versionID, itemIDs); err != nil {
		return err
	}
	if err := deleteItemDiscountLinks(ctx, q, accountID, versionID, itemIDs); err != nil {
		return err
	}
	tag, err := q.Exec(ctx,
		`DELETE FROM quote_item item
		 USING quote_version version
		 WHERE item.account_id = $1 AND item.version_id = $2 AND item.id = ANY($3)
		   AND version.account_id = $1 AND version.id = $2 AND version.is_immutable = FALSE`,
		accountID, versionID, itemIDs)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != int64(len(itemIDs)) {
		return domain.ErrNotFound
	}
	return nil
}

// UpdateItemQuantities applies the handler's quantity proposals to one mutable version.
func (r *QuoteRepository) UpdateItemQuantities(
	ctx context.Context, q Querier, accountID, versionID uuid.UUID,
	updates []domain.QuoteItemQuantityUpdate,
) error {
	if len(updates) == 0 {
		return nil
	}
	payload, err := json.Marshal(quoteItemQuantityUpdatePayloads(updates))
	if err != nil {
		return err
	}
	tag, err := q.Exec(ctx,
		`WITH incoming AS (
		   SELECT * FROM jsonb_to_recordset($3::jsonb) AS x(item_id uuid, quantity numeric)
		 )
		 UPDATE quote_item item
		 SET quantity = incoming.quantity,
		     quantity_rationale = CASE WHEN item.quantity = incoming.quantity
		                               THEN item.quantity_rationale END,
		     subtotal = CASE WHEN item.unit_price_snapshot IS NULL THEN NULL
		                     ELSE incoming.quantity * item.unit_price_snapshot END
		 FROM incoming, quote_version version
		 WHERE item.account_id = $1 AND item.version_id = $2 AND item.id = incoming.item_id
		   AND version.account_id = $1 AND version.id = $2 AND version.is_immutable = FALSE`,
		accountID, versionID, payload)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != int64(len(updates)) {
		return domain.ErrNotFound
	}
	return nil
}

// ReplaceItems applies matched or unmatched material replacements to one mutable quote version.
func (r *QuoteRepository) ReplaceItems(
	ctx context.Context, q Querier, accountID, versionID uuid.UUID,
	replacements []domain.QuoteItemReplacement,
) error {
	if len(replacements) == 0 {
		return nil
	}
	payload, err := json.Marshal(quoteItemReplacementPayloads(replacements))
	if err != nil {
		return err
	}
	tag, err := q.Exec(ctx,
		`WITH incoming AS (
		   SELECT * FROM jsonb_to_recordset($3::jsonb) AS x(
		     item_id uuid, product_id uuid, requested_description text, quantity numeric, unit text,
		     confidence_score numeric, match_status text
		   )
		 )
		 UPDATE quote_item item
		 SET product_id = incoming.product_id,
		     requested_description = incoming.requested_description,
		     quantity = incoming.quantity,
		     unit = incoming.unit,
		     unit_price_snapshot = NULL,
		     min_price_snapshot = NULL,
		     subtotal = NULL,
		     confidence_score = incoming.confidence_score,
		     match_status = incoming.match_status::item_match_status,
		     quantity_rationale = NULL
		 FROM incoming, quote_version version
		 WHERE item.account_id = $1 AND item.version_id = $2 AND item.id = incoming.item_id
		   AND version.account_id = $1 AND version.id = $2 AND version.is_immutable = FALSE
		   AND (incoming.product_id IS NULL OR EXISTS (
		     SELECT 1 FROM product WHERE product.account_id = $1 AND product.id = incoming.product_id
		   ))`,
		accountID, versionID, payload)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != int64(len(replacements)) {
		return domain.ErrNotFound
	}
	return nil
}

// ApplyPricing freezes every line's valuation in one statement, keyed by line id, the empty ones
// included. The row count is what turns a predicate that matched nothing into an error.
func (r *QuoteRepository) ApplyPricing(
	ctx context.Context, q Querier, accountID, versionID uuid.UUID,
	pricings []domain.QuoteItemPricing,
) error {
	payload, err := json.Marshal(quoteItemPricingPayloads(pricings))
	if err != nil {
		return err
	}

	tag, err := q.Exec(ctx,
		`WITH incoming AS (
		   SELECT *
		   FROM jsonb_to_recordset($3::jsonb) AS x(
		     item_id uuid,
		     unit_price_snapshot numeric,
		     min_price_snapshot numeric,
		     subtotal numeric
		   )
		 )
		 UPDATE quote_item item
		 SET unit_price_snapshot = incoming.unit_price_snapshot,
		     min_price_snapshot = incoming.min_price_snapshot,
		     subtotal = incoming.subtotal
		 FROM incoming
		 JOIN quote_version version ON version.account_id = $1 AND version.id = $2
		 WHERE item.account_id = $1
		   AND item.version_id = version.id
		   AND item.id = incoming.item_id`,
		accountID, versionID, payload)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != int64(len(pricings)) {
		return domain.ErrNotFound
	}
	return nil
}

// ApplyAlternativePricing freezes every candidate product price in one statement.
func (r *QuoteRepository) ApplyAlternativePricing(
	ctx context.Context, q Querier, accountID, versionID uuid.UUID,
	pricings []domain.QuoteItemAlternativePricing,
) error {
	if len(pricings) == 0 {
		return nil
	}
	type payload struct {
		AlternativeID    uuid.UUID `json:"alternative_id"`
		PriceSnapshot    *string   `json:"price_snapshot"`
		MinPriceSnapshot *string   `json:"min_price_snapshot"`
	}
	rows := make([]payload, len(pricings))
	for i, pricing := range pricings {
		rows[i] = payload{AlternativeID: pricing.AlternativeID,
			PriceSnapshot:    nullDecimalString(pricing.PriceSnapshot),
			MinPriceSnapshot: nullDecimalString(pricing.MinPriceSnapshot)}
	}
	encoded, err := json.Marshal(rows)
	if err != nil {
		return err
	}
	tag, err := q.Exec(ctx, `WITH incoming AS (
		  SELECT * FROM jsonb_to_recordset($3::jsonb) AS x(
		    alternative_id uuid, price_snapshot numeric, min_price_snapshot numeric
		  )
		)
		UPDATE quote_item_alternative alternative
		SET price_snapshot = incoming.price_snapshot,
		    min_price_snapshot = incoming.min_price_snapshot
		FROM incoming
		JOIN quote_item item ON item.account_id = $1 AND item.version_id = $2
		WHERE alternative.account_id = $1 AND alternative.id = incoming.alternative_id
		  AND item.id = alternative.quote_item_id`,
		accountID, versionID, encoded)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != int64(len(pricings)) {
		return domain.ErrNotFound
	}
	return nil
}

// ListBoughtProductIDs returns which of productIDs the client bought on another quote they accepted,
// within the sales the seller can see in the client's history: their branches, and for a seller,
// their own quotes and unassigned ones.
func (r *QuoteRepository) ListBoughtProductIDs(ctx context.Context, q Querier, tenant domain.Tenant,
	clientID, exceptQuoteID uuid.UUID, productIDs []uuid.UUID,
) ([]uuid.UUID, error) {
	if len(productIDs) == 0 {
		return nil, nil
	}
	rows, err := q.Query(ctx, `SELECT DISTINCT item.product_id
		FROM quote
		JOIN quote_item item ON item.account_id = quote.account_id
		  AND item.version_id = quote.current_version_id
		WHERE quote.account_id = $1 AND quote.client_id = $2 AND quote.id <> $3
		  AND quote.current_status = 'ACCEPTED' AND item.product_id = ANY($4)
		  AND ($5::uuid[] IS NULL OR quote.branch_id = ANY($5::uuid[]))
		  AND ($6::uuid IS NULL OR quote.seller_id = $6 OR quote.seller_id IS NULL)`,
		tenant.AccountID, clientID, exceptQuoteID, productIDs, tenant.BranchFilter(), sellerParam(tenant))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// ConfirmSuggested settles the AMBIGUOUS lines among itemIDs that carry a proposed product, as
// confirming each one would, and returns the ones it settled.
func (r *QuoteRepository) ConfirmSuggested(ctx context.Context, q Querier, accountID, versionID uuid.UUID,
	itemIDs []uuid.UUID,
) ([]uuid.UUID, error) {
	rows, err := q.Query(ctx, `UPDATE quote_item item
		SET match_status = 'MATCHED', confidence_score = NULL
		FROM quote_version version
		WHERE item.account_id = $1 AND item.version_id = $2 AND item.id = ANY($3)
		  AND item.match_status = 'AMBIGUOUS' AND item.product_id IS NOT NULL
		  AND version.account_id = $1 AND version.id = $2 AND version.is_immutable = FALSE
		RETURNING item.id`, accountID, versionID, itemIDs)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// TouchActivity records seller activity on a quote outside Coti; like any write, it clears the
// follow-up flag (set_quote_updated_at) and restarts the time it counts from.
func (r *QuoteRepository) TouchActivity(ctx context.Context, q Querier, accountID, branchID,
	quoteID uuid.UUID,
) error {
	tag, err := q.Exec(ctx, `UPDATE quote SET updated_at = now()
		WHERE account_id = $1 AND branch_id = $2 AND id = $3 AND archived_at IS NULL`,
		accountID, branchID, quoteID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

const quoteAlternativesForAccount = `SELECT ` + quoteItemAlternativeColumns + `
		 FROM quote_item_alternative alternative
		 LEFT JOIN product ON product.account_id = alternative.account_id
		                  AND product.id = alternative.product_id
		 WHERE alternative.account_id = $1 `

// ListAlternativesByItemIDs loads the candidates offered for the given lines, keyed by line and
// ranked best first. The catalog identity is joined rather than frozen, so a product renamed since
// the match reads under its current name — the same as the product the line itself matched.
func (r *QuoteRepository) ListAlternativesByItemIDs(
	ctx context.Context, q Querier, accountID uuid.UUID, itemIDs []uuid.UUID,
) (map[uuid.UUID][]domain.QuoteItemAlternative, error) {
	if len(itemIDs) == 0 {
		return make(map[uuid.UUID][]domain.QuoteItemAlternative), nil
	}

	rows, err := q.Query(ctx,
		quoteAlternativesForAccount+`AND alternative.quote_item_id = ANY($2)
		 ORDER BY alternative.rank`,
		accountID, itemIDs)
	if err != nil {
		return nil, err
	}
	return scanQuoteAlternatives(rows)
}

func scanQuoteAlternatives(rows pgx.Rows) (map[uuid.UUID][]domain.QuoteItemAlternative, error) {
	byItem := make(map[uuid.UUID][]domain.QuoteItemAlternative)
	defer rows.Close()

	for rows.Next() {
		var alternative domain.QuoteItemAlternative
		if scanErr := rows.Scan(&alternative.ID, &alternative.AccountID, &alternative.QuoteItemID,
			&alternative.ProductID, &alternative.ComboID, &alternative.Type, &alternative.RecommendationType,
			&alternative.Origin,
			&alternative.Rank, &alternative.ConfidenceScore, &alternative.PriceSnapshot, &alternative.MinPriceSnapshot,
			&alternative.ApprovedBySeller, &alternative.ChosenByClient, &alternative.CreatedAt,
			&alternative.Code, &alternative.CanonicalName, &alternative.Unit,
		); scanErr != nil {
			return nil, scanErr
		}
		byItem[alternative.QuoteItemID] = append(byItem[alternative.QuoteItemID], alternative)
	}
	return byItem, rows.Err()
}

// GetAlternative loads one candidate through its current-version item.
func (r *QuoteRepository) GetAlternative(
	ctx context.Context, q Querier, accountID, versionID, itemID, alternativeID uuid.UUID,
) (*domain.QuoteItemAlternative, error) {
	row := q.QueryRow(ctx, `SELECT `+quoteItemAlternativeColumns+`
		FROM quote_item_alternative alternative
		JOIN quote_item item ON item.account_id = $1 AND item.version_id = $2
		                    AND item.id = $3 AND item.id = alternative.quote_item_id
		LEFT JOIN product ON product.account_id = alternative.account_id
		                 AND product.id = alternative.product_id
		WHERE alternative.account_id = $1 AND alternative.id = $4`,
		accountID, versionID, itemID, alternativeID)
	return scanQuoteItemAlternative(row)
}

// CreateAlternatives inserts the candidates offered for a version's lines in one statement. The
// row count is what turns a line of another account into an error: its foreign key would accept
// one, and the row would land in this tenant pointing at somebody else's quote.
func (r *QuoteRepository) CreateAlternatives(
	ctx context.Context, q Querier, accountID uuid.UUID,
	alternatives []domain.NewQuoteItemAlternative,
) error {
	if len(alternatives) == 0 {
		return nil
	}
	payload, err := json.Marshal(quoteItemAlternativePayloads(alternatives))
	if err != nil {
		return err
	}

	tag, err := q.Exec(ctx,
		`WITH incoming AS (
		   SELECT *
		   FROM jsonb_to_recordset($2::jsonb) AS x(
		     quote_item_id uuid,
		     product_id uuid,
		     combo_id uuid,
		     type text,
		     recommendation_type text,
		     origin text,
		     rank int,
		     confidence_score numeric,
		     price_snapshot numeric,
		     min_price_snapshot numeric
		   )
		 )
		 INSERT INTO quote_item_alternative (
		   account_id, quote_item_id, product_id, combo_id, type, recommendation_type, origin, rank,
		   confidence_score, price_snapshot, min_price_snapshot
		 )
		 SELECT $1, item.id, incoming.product_id, incoming.combo_id,
		        incoming.type::quote_item_alternative_type,
		        incoming.recommendation_type::product_alternative_type,
		        incoming.origin::quote_item_alternative_origin,
		        incoming.rank, incoming.confidence_score, incoming.price_snapshot, incoming.min_price_snapshot
		 FROM incoming
		 JOIN quote_item item ON item.account_id = $1 AND item.id = incoming.quote_item_id`,
		accountID, payload)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != int64(len(alternatives)) {
		return domain.ErrNotFound
	}
	return nil
}

// SetRecommendationAlternative replaces one ECONOMY or PREMIUM slot on a mutable quote item.
func (r *QuoteRepository) SetRecommendationAlternative(
	ctx context.Context, q Querier, accountID, versionID, itemID, productID uuid.UUID,
	recommendationType domain.ProductAlternativeType, priceSnapshot, minPriceSnapshot decimal.NullDecimal,
) (*domain.QuoteItemAlternative, error) {
	// The slot is emptied first, in its own statement: the slot's unique index checks each row as
	// it is inserted, before an unreferenced DELETE in the same statement has run.
	if _, err := q.Exec(ctx, `DELETE FROM quote_item_alternative alternative
		USING quote_item item, quote_version version
		WHERE alternative.account_id = $1
		  AND alternative.quote_item_id = $3
		  AND alternative.recommendation_type = $4::product_alternative_type
		  AND item.account_id = $1 AND item.id = $3 AND item.version_id = $2
		  AND version.account_id = $1 AND version.id = $2 AND version.is_immutable = FALSE`,
		accountID, versionID, itemID, recommendationType); err != nil {
		return nil, err
	}
	row := q.QueryRow(ctx, `WITH created AS (
		INSERT INTO quote_item_alternative (
		  account_id, quote_item_id, product_id, type, recommendation_type, origin, rank,
		  price_snapshot, min_price_snapshot
		)
		SELECT $1, item.id, $4, 'PRODUCT', $5::product_alternative_type, 'SELLER', 1, $6, $7
		FROM quote_item item
		JOIN quote_version version ON version.account_id = $1 AND version.id = $2
		WHERE item.account_id = $1 AND item.id = $3 AND item.version_id = $2
		  AND version.is_immutable = FALSE
		RETURNING *
	)
	SELECT created.id, created.account_id, created.quote_item_id, created.product_id,
	       created.combo_id, created.type, created.recommendation_type, created.origin,
	       created.rank, created.confidence_score, created.price_snapshot, created.min_price_snapshot,
	       created.approved_by_seller, created.chosen_by_client, created.created_at, product.code,
	       product.canonical_name, product.unit
	FROM created
	LEFT JOIN product ON product.account_id = created.account_id AND product.id = created.product_id`,
		accountID, versionID, itemID, productID, recommendationType, priceSnapshot, minPriceSnapshot)
	return recommendationSlotWrite(scanQuoteItemAlternative(row))
}

// UpdateAlternativeApproval records the seller's decision on a candidate of a mutable version.
func (r *QuoteRepository) UpdateAlternativeApproval(
	ctx context.Context, q Querier, accountID, versionID, itemID, alternativeID uuid.UUID,
	approved bool,
) (*domain.QuoteItemAlternative, error) {
	row := q.QueryRow(ctx, `WITH changed AS (
		UPDATE quote_item_alternative alternative
		SET approved_by_seller = $5
		FROM quote_item item, quote_version version
		WHERE alternative.account_id = $1 AND alternative.id = $4
		  AND item.account_id = $1 AND item.version_id = $2 AND item.id = $3
		  AND item.id = alternative.quote_item_id
		  AND version.account_id = $1 AND version.id = $2 AND version.is_immutable = FALSE
		RETURNING alternative.*
	)
	SELECT changed.id, changed.account_id, changed.quote_item_id, changed.product_id,
	       changed.combo_id, changed.type, changed.recommendation_type, changed.origin, changed.rank,
	       changed.confidence_score, changed.price_snapshot, changed.min_price_snapshot, changed.approved_by_seller,
	       changed.chosen_by_client, changed.created_at, product.code,
	       product.canonical_name, product.unit
	FROM changed
	LEFT JOIN product ON product.account_id = changed.account_id AND product.id = changed.product_id`,
		accountID, versionID, itemID, alternativeID, approved)
	return scanQuoteItemAlternative(row)
}

// RefreshMutableRecommendationPrice updates editable customer options at one branch.
func (r *QuoteRepository) RefreshMutableRecommendationPrice(
	ctx context.Context, q Querier, accountID, branchID uuid.UUID, price domain.ProductPrice,
) error {
	// Lock both rows so freezing cannot race a catalog price change.
	_, err := q.Exec(ctx, `WITH mutable_versions AS MATERIALIZED (
		SELECT quote.id, version.id AS version_id, version.currency
		FROM quote
		JOIN quote_version version ON version.account_id=$1 AND version.id=quote.current_version_id
		WHERE quote.account_id=$1 AND quote.branch_id=$2 AND quote.archived_at IS NULL
		  AND quote.current_status IN ('DRAFT','CHANGE_REQUESTED','QUOTED')
		  AND version.is_immutable=FALSE
		  AND EXISTS (
		    SELECT 1 FROM quote_item item
		    JOIN quote_item_alternative alternative ON alternative.account_id=$1 AND alternative.quote_item_id=item.id
		    WHERE item.account_id=$1 AND item.version_id=version.id
		      AND alternative.product_id=$3
		      AND alternative.recommendation_type IN ('ECONOMY','PREMIUM')
		  )
		ORDER BY quote.id
		FOR UPDATE OF quote, version
	), priced AS (
		SELECT alternative.id,
		       CASE WHEN product.is_active AND availability.is_active AND version.currency=$6
		            THEN $4::numeric END AS price,
		       CASE WHEN product.is_active AND availability.is_active AND version.currency=$6
		            THEN $5::numeric END AS min_price
		FROM mutable_versions version
		JOIN quote_item item ON item.account_id=$1 AND item.version_id=version.version_id
		JOIN quote_item_alternative alternative ON alternative.account_id=$1 AND alternative.quote_item_id=item.id
		JOIN product product ON product.account_id=$1 AND product.id=alternative.product_id
		LEFT JOIN branch_product availability ON availability.account_id=$1 AND availability.branch_id=$2
		  AND availability.product_id=product.id
		WHERE alternative.product_id=$3
		  AND alternative.recommendation_type IN ('ECONOMY','PREMIUM')
	)
	UPDATE quote_item_alternative alternative
	SET price_snapshot=priced.price, min_price_snapshot=priced.min_price, approved_by_seller=FALSE
	FROM priced
	WHERE alternative.account_id=$1 AND alternative.id=priced.id
	  AND (alternative.price_snapshot, alternative.min_price_snapshot)
	      IS DISTINCT FROM (priced.price, priced.min_price)`, accountID, branchID, price.ProductID,
		price.Price, price.MinPrice, price.Currency)
	return err
}

// UnapproveAlternatives removes invalid customer options from a mutable version.
func (r *QuoteRepository) UnapproveAlternatives(
	ctx context.Context, q Querier, accountID, versionID uuid.UUID, ids []uuid.UUID,
) error {
	if len(ids) == 0 {
		return nil
	}
	tag, err := q.Exec(ctx, `UPDATE quote_item_alternative alternative SET approved_by_seller = FALSE
		FROM quote_item item, quote_version version
		WHERE alternative.account_id = $1 AND alternative.id = ANY($3)
		  AND item.account_id = $1 AND item.id = alternative.quote_item_id AND item.version_id = $2
		  AND version.account_id = $1 AND version.id = $2 AND version.is_immutable = FALSE`, accountID, versionID, ids)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != int64(len(ids)) {
		return domain.ErrConflict
	}
	return nil
}

// MarkAlternativesChosenByClient stores the customer's answer as response metadata on the sent version.
func (r *QuoteRepository) MarkAlternativesChosenByClient(
	ctx context.Context, q Querier, accountID, versionID uuid.UUID,
	selections []domain.ClientAlternativeSelection,
) error {
	if len(selections) == 0 {
		return nil
	}
	payload, err := json.Marshal(selections)
	if err != nil {
		return err
	}
	tag, err := q.Exec(ctx, `WITH incoming AS (
		SELECT * FROM jsonb_to_recordset($3::jsonb) AS x(item_id uuid, alternative_id uuid)
	)
	UPDATE quote_item_alternative alternative
	SET chosen_by_client = TRUE
	FROM incoming
	JOIN quote_item item ON item.account_id = $1 AND item.version_id = $2
	                    AND item.id = incoming.item_id
	WHERE alternative.account_id = $1
	  AND alternative.quote_item_id = item.id
	  AND alternative.id = incoming.alternative_id`, accountID, versionID, payload)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != int64(len(selections)) {
		return domain.ErrNotFound
	}
	return nil
}

// AppendStatusChange records a quote lifecycle transition.
func (r *QuoteRepository) AppendStatusChange(
	ctx context.Context, q Querier, accountID, quoteID uuid.UUID, previousStatus *domain.QuoteStatus,
	newStatus domain.QuoteStatus, userID *uuid.UUID,
) (*domain.QuoteStatusChange, error) {
	return scanQuoteStatusChange(q.QueryRow(ctx,
		`INSERT INTO quote_status_change (account_id, quote_id, previous_status, new_status, user_id)
		 VALUES ($1, $2, $3, $4, $5)
		 RETURNING `+quoteStatusChangeColumns,
		accountID, quoteID, previousStatus, newStatus, userID))
}

const quoteStatusChangesSQL = `SELECT change.id, change.account_id, change.quote_id, change.previous_status,
		        change.new_status, change.user_id, change.changed_at, change.created_at
		 FROM quote_status_change change
		 JOIN quote ON quote.account_id = change.account_id AND quote.id = change.quote_id
		 WHERE change.account_id = $1 AND quote.branch_id = $2 AND change.quote_id = $3
		 ORDER BY change.changed_at, change.created_at, change.id`

// ListStatusChanges loads the quote transition log, narrowed to the quote's branch.
func (r *QuoteRepository) ListStatusChanges(
	ctx context.Context, q Querier, accountID, branchID, quoteID uuid.UUID,
) ([]domain.QuoteStatusChange, error) {
	rows, err := q.Query(ctx, quoteStatusChangesSQL, accountID, branchID, quoteID)
	if err != nil {
		return nil, err
	}
	return scanQuoteStatusChanges(rows)
}

func scanQuoteStatusChanges(rows pgx.Rows) ([]domain.QuoteStatusChange, error) {
	defer rows.Close()

	changes := make([]domain.QuoteStatusChange, 0)
	for rows.Next() {
		change, scanErr := scanQuoteStatusChange(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		changes = append(changes, *change)
	}
	return changes, rows.Err()
}

type quoteItemPayload struct {
	// Position rides the payload because the caller's order is the client's order, and
	// jsonb_to_recordset promises none of its own.
	Position             int        `json:"position"`
	ID                   uuid.UUID  `json:"id"`
	ProductID            *uuid.UUID `json:"product_id"`
	RequestedDescription string     `json:"requested_description"`
	Quantity             string     `json:"quantity"`
	Unit                 *string    `json:"unit"`
	UnitPriceSnapshot    *string    `json:"unit_price_snapshot"`
	MinPriceSnapshot     *string    `json:"min_price_snapshot"`
	Subtotal             *string    `json:"subtotal"`
	ConfidenceScore      *string    `json:"confidence_score"`
	MatchStatus          string     `json:"match_status"`
	QuantityRationale    *string    `json:"quantity_rationale"`
	SourceItemID         *uuid.UUID `json:"source_item_id"`
}

type quoteItemPricingPayload struct {
	ItemID            uuid.UUID `json:"item_id"`
	UnitPriceSnapshot *string   `json:"unit_price_snapshot"`
	MinPriceSnapshot  *string   `json:"min_price_snapshot"`
	Subtotal          *string   `json:"subtotal"`
}

type quoteItemQuantityUpdatePayload struct {
	ItemID   uuid.UUID `json:"item_id"`
	Quantity string    `json:"quantity"`
}

type quoteItemReplacementPayload struct {
	ItemID               uuid.UUID  `json:"item_id"`
	ProductID            *uuid.UUID `json:"product_id"`
	RequestedDescription string     `json:"requested_description"`
	Quantity             string     `json:"quantity"`
	Unit                 *string    `json:"unit"`
	ConfidenceScore      *string    `json:"confidence_score"`
	MatchStatus          string     `json:"match_status"`
}

type quoteItemAlternativePayload struct {
	QuoteItemID        uuid.UUID  `json:"quote_item_id"`
	ProductID          *uuid.UUID `json:"product_id"`
	ComboID            *uuid.UUID `json:"combo_id"`
	Type               string     `json:"type"`
	RecommendationType *string    `json:"recommendation_type"`
	Origin             string     `json:"origin"`
	Rank               int        `json:"rank"`
	ConfidenceScore    *string    `json:"confidence_score"`
	PriceSnapshot      *string    `json:"price_snapshot"`
	MinPriceSnapshot   *string    `json:"min_price_snapshot"`
}

func quoteItemPayloads(items []domain.NewQuoteItem) []quoteItemPayload {
	payloads := make([]quoteItemPayload, 0, len(items))
	for i, item := range items {
		payloads = append(payloads, quoteItemPayload{
			Position:             i,
			ID:                   item.ID,
			ProductID:            item.ProductID,
			RequestedDescription: item.RequestedDescription,
			Quantity:             item.Quantity.String(),
			Unit:                 item.Unit,
			UnitPriceSnapshot:    nullDecimalString(item.UnitPriceSnapshot),
			MinPriceSnapshot:     nullDecimalString(item.MinPriceSnapshot),
			Subtotal:             nullDecimalString(item.Subtotal),
			ConfidenceScore:      nullDecimalString(item.ConfidenceScore),
			MatchStatus:          string(item.MatchStatus),
			QuantityRationale:    item.QuantityRationale,
			SourceItemID:         item.SourceItemID,
		})
	}
	return payloads
}

func quoteItemPricingPayloads(pricings []domain.QuoteItemPricing) []quoteItemPricingPayload {
	payloads := make([]quoteItemPricingPayload, 0, len(pricings))
	for _, pricing := range pricings {
		payloads = append(payloads, quoteItemPricingPayload{
			ItemID:            pricing.ItemID,
			UnitPriceSnapshot: nullDecimalString(pricing.UnitPriceSnapshot),
			MinPriceSnapshot:  nullDecimalString(pricing.MinPriceSnapshot),
			Subtotal:          nullDecimalString(pricing.Subtotal),
		})
	}
	return payloads
}

func quoteItemQuantityUpdatePayloads(
	updates []domain.QuoteItemQuantityUpdate,
) []quoteItemQuantityUpdatePayload {
	payloads := make([]quoteItemQuantityUpdatePayload, 0, len(updates))
	for _, update := range updates {
		payloads = append(payloads, quoteItemQuantityUpdatePayload{
			ItemID: update.ItemID, Quantity: update.Quantity.String(),
		})
	}
	return payloads
}

func quoteItemReplacementPayloads(
	replacements []domain.QuoteItemReplacement,
) []quoteItemReplacementPayload {
	payloads := make([]quoteItemReplacementPayload, 0, len(replacements))
	for _, replacement := range replacements {
		payloads = append(payloads, quoteItemReplacementPayload{
			ItemID:               replacement.ItemID,
			ProductID:            replacement.ProductID,
			RequestedDescription: replacement.RequestedDescription,
			Quantity:             replacement.Quantity.String(),
			Unit:                 replacement.Unit,
			ConfidenceScore:      nullDecimalString(replacement.ConfidenceScore),
			MatchStatus:          string(replacement.MatchStatus),
		})
	}
	return payloads
}

func quoteItemAlternativePayloads(
	alternatives []domain.NewQuoteItemAlternative,
) []quoteItemAlternativePayload {
	payloads := make([]quoteItemAlternativePayload, 0, len(alternatives))
	for _, alternative := range alternatives {
		var recommendationType *string
		if alternative.RecommendationType != nil {
			value := string(*alternative.RecommendationType)
			recommendationType = &value
		}
		payloads = append(payloads, quoteItemAlternativePayload{
			QuoteItemID:        alternative.QuoteItemID,
			ProductID:          alternative.ProductID,
			ComboID:            alternative.ComboID,
			Type:               string(alternative.Type),
			RecommendationType: recommendationType,
			Origin:             string(alternative.Origin),
			Rank:               alternative.Rank,
			ConfidenceScore:    nullDecimalString(alternative.ConfidenceScore),
			PriceSnapshot:      nullDecimalString(alternative.PriceSnapshot),
			MinPriceSnapshot:   nullDecimalString(alternative.MinPriceSnapshot),
		})
	}
	return payloads
}

// deleteItemDiscountLinks unties lines of a mutable version from the discounts that cover them, so
// the lines can go. A line discount left covering nothing goes with them: it was put on those lines.
func deleteItemDiscountLinks(
	ctx context.Context, q Querier, accountID, versionID uuid.UUID, itemIDs []uuid.UUID,
) error {
	rows, err := q.Query(ctx,
		`DELETE FROM quote_discount_item qdi
		 USING quote_item qi, quote_version qv
		 WHERE qv.account_id = $1 AND qv.id = $2 AND qv.is_immutable = FALSE
		   AND qi.account_id = $1 AND qi.version_id = qv.id AND qi.id = ANY($3)
		   AND qdi.account_id = $1 AND qdi.quote_item_id = qi.id
		 RETURNING qdi.quote_discount_id`,
		accountID, versionID, itemIDs)
	if err != nil {
		return err
	}
	var touched []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		touched = append(touched, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(touched) == 0 {
		return err
	}
	_, err = q.Exec(ctx,
		`DELETE FROM quote_discount qd
		 WHERE qd.account_id = $1 AND qd.quote_version_id = $2 AND qd.id = ANY($3)
		   AND qd.scope <> 'TOTAL'::discount_scope
		   AND NOT EXISTS (SELECT 1 FROM quote_discount_item qdi
		                   WHERE qdi.account_id = $1 AND qdi.quote_discount_id = qd.id)`,
		accountID, versionID, touched)
	return err
}

func nullDecimalString(amount decimal.NullDecimal) *string {
	if !amount.Valid {
		return nil
	}
	value := amount.Decimal.String()
	return &value
}

func scanQuote(row pgx.Row) (*domain.Quote, error) {
	var quote domain.Quote
	err := row.Scan(&quote.ID, &quote.AccountID, &quote.Number, &quote.BranchID, &quote.ClientID, &quote.RFQID,
		&quote.SellerID, &quote.CurrentVersionID, &quote.CurrentStatus, &quote.ExpiresAt,
		&quote.ArchivedAt, &quote.NeedsFollowup, &quote.FollowupFlaggedAt, &quote.CreatedAt,
		&quote.UpdatedAt, &quote.PaidAt, &quote.PaidByUserID, &quote.InvoiceWaivedAt,
		&quote.InvoiceWaivedByUserID, &quote.AcceptanceUnconfirmedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &quote, nil
}

func scanQuoteVersion(row pgx.Row) (*domain.QuoteVersion, error) {
	var version domain.QuoteVersion
	err := row.Scan(&version.ID, &version.AccountID, &version.QuoteID, &version.AuthorID,
		&version.VersionNumber, &version.Currency, &version.Total, &version.IsImmutable,
		&version.FrozenAt, &version.Comment, &version.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &version, nil
}

func scanQuoteItemRow(row pgx.Row) (*domain.QuoteItem, error) {
	var item domain.QuoteItem
	err := row.Scan(&item.ID, &item.AccountID, &item.VersionID, &item.ProductID,
		&item.RequestedDescription, &item.Quantity, &item.Unit, &item.UnitPriceSnapshot,
		&item.MinPriceSnapshot, &item.Subtotal, &item.ConfidenceScore, &item.MatchStatus,
		&item.QuantityRationale, &item.CreatedAt, &item.SourceItemID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

// itemProductColumns are the catalog identity a line is read with, and whether a seller taught
// this exact wording that product: the same normalisation the correction memory keys on.
const itemProductColumns = `p.code, p.canonical_name, p.unit,
	EXISTS (SELECT 1 FROM quote_correction_memory m
	        WHERE m.account_id = qi.account_id AND m.kind = 'CATALOG' AND m.status = 'READY'
	          AND m.product_id = qi.product_id
	          AND m.normalized_source =
	              lower(regexp_replace(btrim(qi.requested_description), '\s+', ' ', 'g')))`

const quoteItemsWithProductSQL = `SELECT ` + quoteItemColumnsPrefixed + `, ` + itemProductColumns + `
		 FROM quote_item qi
		 LEFT JOIN product p ON p.account_id = qi.account_id AND p.id = qi.product_id
		 WHERE qi.account_id = $1 AND qi.version_id = $2
		 ORDER BY qi.created_at, qi.id`

// ListItemsWithProduct loads a version's lines joined with product catalog identity. The product
// columns populate QuoteItem.ProductCode/Product Name/ProductUnit; bare ListItems leaves them nil.
func (r *QuoteRepository) ListItemsWithProduct(
	ctx context.Context, q Querier, accountID, versionID uuid.UUID,
) ([]domain.QuoteItem, error) {
	rows, err := q.Query(ctx, quoteItemsWithProductSQL, accountID, versionID)
	if err != nil {
		return nil, err
	}
	return scanQuoteItemsWithProduct(rows)
}

func scanQuoteItemsWithProduct(rows pgx.Rows) ([]domain.QuoteItem, error) {
	defer rows.Close()

	var items []domain.QuoteItem
	for rows.Next() {
		item, scanErr := scanQuoteItemWithProductRow(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, *item)
	}
	return items, rows.Err()
}

// GetItem loads one quote item by ID, scoped to the account and version.
func (r *QuoteRepository) GetItem(
	ctx context.Context, q Querier, accountID, versionID, itemID uuid.UUID,
) (*domain.QuoteItem, error) {
	return scanQuoteItemRow(q.QueryRow(ctx,
		`SELECT `+quoteItemColumns+`
		 FROM quote_item
		 WHERE account_id = $1 AND version_id = $2 AND id = $3`,
		accountID, versionID, itemID))
}

// UpdateItem patches a draft quote item's mutable fields. Only non-nil fields in the update are
// written; the version must not be frozen. Setting the product resolves the line as MATCHED.
func (r *QuoteRepository) UpdateItem(
	ctx context.Context, q Querier, accountID, versionID, itemID uuid.UUID,
	in domain.QuoteItemUpdate,
) (*domain.QuoteItem, error) {
	setClauses := []string{}
	args := []any{accountID, versionID, itemID}
	argIdx := 4

	if in.ProductID != nil {
		setClauses = append(setClauses, fmt.Sprintf("product_id = $%d", argIdx))
		args = append(args, *in.ProductID)
		argIdx++
		// A person choosing the product settles the line, and the matcher's score described
		// whatever it had proposed instead.
		setClauses = append(setClauses, "match_status = 'MATCHED'", "confidence_score = NULL")
		if in.MinPriceSnapshot != nil {
			setClauses = append(setClauses, fmt.Sprintf("min_price_snapshot = $%d", argIdx))
			args = append(args, *in.MinPriceSnapshot)
			argIdx++
		} else {
			setClauses = append(setClauses, "min_price_snapshot = NULL")
		}
		if in.UnitPriceSnapshot == nil {
			setClauses = append(setClauses, "unit_price_snapshot = NULL", "subtotal = NULL")
		}
	}
	if in.ConfirmMatch && in.ProductID == nil {
		setClauses = append(setClauses, "match_status = 'MATCHED'", "confidence_score = NULL")
	}
	if in.RequestedDescription != nil {
		setClauses = append(setClauses, fmt.Sprintf("requested_description = $%d", argIdx))
		args = append(args, *in.RequestedDescription)
		argIdx++
	}
	if in.Quantity != nil {
		// A changed quantity is no longer the one its reason explained.
		setClauses = append(setClauses, fmt.Sprintf("quantity = $%d", argIdx),
			fmt.Sprintf("quantity_rationale = CASE WHEN quantity = $%d THEN quantity_rationale END", argIdx))
		args = append(args, *in.Quantity)
		argIdx++
	}
	if in.Unit != nil {
		setClauses = append(setClauses, fmt.Sprintf("unit = $%d", argIdx))
		args = append(args, *in.Unit)
		argIdx++
	}
	if in.UnitPriceSnapshot != nil {
		setClauses = append(setClauses, fmt.Sprintf("unit_price_snapshot = $%d", argIdx))
		args = append(args, decimal.NewNullDecimal(*in.UnitPriceSnapshot))
	}

	if len(setClauses) == 0 {
		return r.GetItem(ctx, q, accountID, versionID, itemID)
	}

	// The UPDATE joins quote_version to refuse a frozen version, so RETURNING must read the item
	// table alone: the plain projection collides with the version's id and account_id.
	query := fmt.Sprintf(
		`UPDATE quote_item qi
		 SET %s
		 FROM quote_version qv
		 WHERE qi.account_id = $1 AND qi.version_id = $2 AND qi.id = $3
		   AND qv.account_id = $1 AND qv.id = $2 AND qv.is_immutable = FALSE
		 RETURNING `+quoteItemColumnsPrefixed,
		joinSetClauses(setClauses))

	if _, err := q.Exec(ctx, query, args...); err != nil {
		return nil, err
	}

	// Recompute the subtotal after the column update so it multiplies the new quantity and price;
	// folding it into the SET above would read the pre-update row and leave the total stale. The
	// update is deliberately a second statement so it sees the just-written line.
	if in.Quantity != nil || in.UnitPriceSnapshot != nil {
		if _, err := q.Exec(ctx,
			`UPDATE quote_item
			 SET subtotal = quantity * unit_price_snapshot
			 FROM quote_version qv
			 WHERE quote_item.account_id = $1 AND quote_item.version_id = $2
			   AND quote_item.id = $3 AND quote_item.unit_price_snapshot IS NOT NULL
			   AND qv.account_id = $1 AND qv.id = $2 AND qv.is_immutable = FALSE`,
			accountID, versionID, itemID); err != nil {
			return nil, err
		}
	}

	return r.GetItem(ctx, q, accountID, versionID, itemID)
}

// DeleteItem removes a draft quote item. The version must not be frozen. Returns ErrNotFound if
// the item or a mutable version does not exist.
func (r *QuoteRepository) DeleteItem(
	ctx context.Context, q Querier, accountID, versionID, itemID uuid.UUID,
) error {
	if err := r.DeleteAlternativesByItemIDs(ctx, q, accountID, versionID, []uuid.UUID{itemID}); err != nil {
		return err
	}
	if err := deleteItemDiscountLinks(ctx, q, accountID, versionID, []uuid.UUID{itemID}); err != nil {
		return err
	}
	tag, err := q.Exec(ctx,
		`DELETE FROM quote_item qi
		 USING quote_version qv
		 WHERE qi.account_id = $1 AND qi.version_id = $2 AND qi.id = $3
		   AND qv.account_id = $1 AND qv.id = $2 AND qv.is_immutable = FALSE`,
		accountID, versionID, itemID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// CreateSingleItem adds one line to a draft quote version. The version must not be frozen.
func (r *QuoteRepository) CreateSingleItem(
	ctx context.Context, q Querier, accountID, versionID uuid.UUID, in domain.QuoteItemCreate,
) (*domain.QuoteItem, error) {
	return scanQuoteItemRow(q.QueryRow(ctx,
		`INSERT INTO quote_item (account_id, version_id, product_id, requested_description,
		        quantity, unit, match_status)
		 SELECT $1, qv.id, $3::uuid, $4::text, $5::numeric, $6::text,
		        CASE WHEN $3::uuid IS NOT NULL THEN 'MATCHED'::item_match_status
		             ELSE 'NO_MATCH'::item_match_status
		        END
		 FROM quote_version qv
		 WHERE qv.account_id = $1 AND qv.id = $2 AND qv.is_immutable = FALSE
		 RETURNING `+quoteItemColumns,
		accountID, versionID,
		in.ProductID, in.RequestedDescription, in.Quantity, in.Unit))
}

func joinSetClauses(clauses []string) string {
	result := clauses[0]
	for i := 1; i < len(clauses); i++ {
		result += ", " + clauses[i]
	}
	return result
}

func scanQuoteItemWithProductRow(row pgx.Row) (*domain.QuoteItem, error) {
	var item domain.QuoteItem
	err := row.Scan(&item.ID, &item.AccountID, &item.VersionID, &item.ProductID,
		&item.RequestedDescription, &item.Quantity, &item.Unit, &item.UnitPriceSnapshot,
		&item.MinPriceSnapshot, &item.Subtotal, &item.ConfidenceScore, &item.MatchStatus,
		&item.QuantityRationale, &item.CreatedAt, &item.SourceItemID,
		&item.ProductCode, &item.ProductName, &item.ProductUnit, &item.TaughtBySeller)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

func scanQuoteItemAlternative(row pgx.Row) (*domain.QuoteItemAlternative, error) {
	var alternative domain.QuoteItemAlternative
	err := row.Scan(&alternative.ID, &alternative.AccountID, &alternative.QuoteItemID,
		&alternative.ProductID, &alternative.ComboID, &alternative.Type, &alternative.RecommendationType,
		&alternative.Origin,
		&alternative.Rank, &alternative.ConfidenceScore, &alternative.PriceSnapshot, &alternative.MinPriceSnapshot,
		&alternative.ApprovedBySeller, &alternative.ChosenByClient, &alternative.CreatedAt,
		&alternative.Code, &alternative.CanonicalName, &alternative.Unit)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &alternative, nil
}

func scanQuoteStatusChange(row pgx.Row) (*domain.QuoteStatusChange, error) {
	var change domain.QuoteStatusChange
	err := row.Scan(&change.ID, &change.AccountID, &change.QuoteID, &change.PreviousStatus,
		&change.NewStatus, &change.UserID, &change.ChangedAt, &change.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &change, nil
}
