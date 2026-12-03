package repository

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/santialemarino/coti/apps/api/internal/domain"
)

const rfqColumns = `id, account_id, branch_id, client_id, channel_id, raw_text, status, work_type,
	received_at, created_at, updated_at, client_label, archived_at`

const rfqStatusChangeColumns = `id, account_id, rfq_id, previous_status, new_status, user_id,
	changed_at, created_at`

// RFQRepository owns persistence for RFQs, their status history, and the quote a
// manual entry materializes.
type RFQRepository struct{}

// NewRFQRepository builds an RFQRepository.
func NewRFQRepository() *RFQRepository {
	return &RFQRepository{}
}

// Create inserts an RFQ source record.
func (r *RFQRepository) Create(
	ctx context.Context, q Querier, accountID uuid.UUID, in domain.NewRFQ,
) (*domain.RFQ, error) {
	if in.Status == "" {
		in.Status = domain.RFQStatusReceived
	}
	return scanRFQ(q.QueryRow(ctx,
		`INSERT INTO rfq (id, account_id, branch_id, client_id, channel_id, raw_text, status,
		                  work_type, client_label)
		 SELECT COALESCE($1::uuid, gen_random_uuid()), $2, $3, $4, $5, $6, $7, $8, $9
		 WHERE $4::uuid IS NULL
		    OR EXISTS (SELECT 1 FROM client WHERE account_id = $2 AND id = $4::uuid)
		 RETURNING `+rfqColumns,
		in.ID, accountID, in.BranchID, in.ClientID, in.ChannelID, in.RawText, in.Status,
		in.WorkType, in.ClientLabel))
}

const rfqByIDSQL = `SELECT ` + rfqColumns + `
		   FROM rfq
		  WHERE account_id = $1 AND branch_id = $2 AND id = $3`

// GetByID loads one RFQ row, scoped to its account and branch. The sweep needs the row itself
// rather than the list projection, whose merged status answers for the quote when there is one.
func (r *RFQRepository) GetByID(
	ctx context.Context, q Querier, accountID, branchID, rfqID uuid.UUID,
) (*domain.RFQ, error) {
	return scanRFQ(q.QueryRow(ctx, rfqByIDSQL, accountID, branchID, rfqID))
}

// UpdateStatus writes the RFQ status cache and returns the stored row.
func (r *RFQRepository) UpdateStatus(
	ctx context.Context, q Querier, accountID, id uuid.UUID, status domain.RFQStatus,
) (*domain.RFQ, error) {
	return scanRFQ(q.QueryRow(ctx,
		`UPDATE rfq
		 SET status = $3
		 WHERE account_id = $1 AND id = $2
		 RETURNING `+rfqColumns,
		accountID, id, status))
}

// DeleteUnworked removes an RFQ nothing was built on yet: still RECEIVED, with no quote and no
// file. It reports whether the row was removed.
func (r *RFQRepository) DeleteUnworked(
	ctx context.Context, q Querier, accountID, branchID, rfqID uuid.UUID,
) (bool, error) {
	const unworked = `account_id = $1 AND branch_id = $2 AND id = $3 AND status = 'RECEIVED'
		AND NOT EXISTS (SELECT 1 FROM quote WHERE account_id = $1 AND rfq_id = $3)
		AND NOT EXISTS (SELECT 1 FROM rfq_attachment WHERE account_id = $1 AND rfq_id = $3)`
	for _, child := range []string{"rfq_status_change", "client_merge_rfq", "rfq_intake_window"} {
		if _, err := q.Exec(ctx, `DELETE FROM `+child+` WHERE account_id = $1 AND rfq_id = $3
			AND EXISTS (SELECT 1 FROM rfq WHERE `+unworked+`)`, accountID, branchID, rfqID); err != nil {
			return false, err
		}
	}
	tag, err := q.Exec(ctx, `DELETE FROM rfq WHERE `+unworked, accountID, branchID, rfqID)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// AppendRawText adds a later message's text to the order's original text, one per line.
func (r *RFQRepository) AppendRawText(
	ctx context.Context, q Querier, accountID, branchID, rfqID uuid.UUID, text string,
) error {
	tag, err := q.Exec(ctx, `UPDATE rfq
		SET raw_text = CASE WHEN COALESCE(raw_text, '') = '' THEN $4 ELSE raw_text || E'\n' || $4 END,
		    updated_at = now()
		WHERE account_id = $1 AND branch_id = $2 AND id = $3`, accountID, branchID, rfqID, text)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// SetClient attaches an account-scoped client to the quote's source RFQ.
func (r *RFQRepository) SetClient(
	ctx context.Context, q Querier, accountID, branchID, rfqID, clientID uuid.UUID,
) error {
	tag, err := q.Exec(ctx, `UPDATE rfq SET client_id = $4
		WHERE account_id = $1 AND branch_id = $2 AND id = $3
		  AND EXISTS (SELECT 1 FROM client WHERE account_id = $1 AND id = $4)`,
		accountID, branchID, rfqID, clientID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// AppendStatusChange records an RFQ lifecycle transition.
func (r *RFQRepository) AppendStatusChange(
	ctx context.Context, q Querier, accountID, rfqID uuid.UUID, previousStatus *domain.RFQStatus,
	newStatus domain.RFQStatus, userID *uuid.UUID,
) (*domain.RFQStatusChange, error) {
	return scanRFQStatusChange(q.QueryRow(ctx,
		`INSERT INTO rfq_status_change (account_id, rfq_id, previous_status, new_status, user_id)
		 VALUES ($1, $2, $3, $4, $5)
		 RETURNING `+rfqStatusChangeColumns,
		accountID, rfqID, previousStatus, newStatus, userID))
}

const rfqStatusChangesSQL = `SELECT change.id, change.account_id, change.rfq_id, change.previous_status,
		        change.new_status, change.user_id, change.changed_at, change.created_at
		 FROM rfq_status_change change
		 JOIN rfq ON rfq.account_id = change.account_id AND rfq.id = change.rfq_id
		 WHERE change.account_id = $1 AND rfq.branch_id = $2 AND change.rfq_id = $3
		 ORDER BY change.changed_at, change.created_at, change.id`

// ListStatusChanges loads the RFQ transition log for one branch-scoped request.
func (r *RFQRepository) ListStatusChanges(
	ctx context.Context, q Querier, accountID, branchID, rfqID uuid.UUID,
) ([]domain.RFQStatusChange, error) {
	rows, err := q.Query(ctx, rfqStatusChangesSQL, accountID, branchID, rfqID)
	if err != nil {
		return nil, err
	}
	return scanRFQStatusChanges(rows)
}

func scanRFQStatusChanges(rows pgx.Rows) ([]domain.RFQStatusChange, error) {
	defer rows.Close()

	changes := make([]domain.RFQStatusChange, 0)
	for rows.Next() {
		change, scanErr := scanRFQStatusChange(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		changes = append(changes, *change)
	}
	return changes, rows.Err()
}

// GetByRFQID returns a single RFQ scoped to the account, including its associated quote
// data when present. This is the detail view backend. A seller only reaches orders in their
// branch scope that are unassigned or their own; anything else answers not found, so the
// route does not confirm an order it refuses to show. An admin keeps their existing reach:
// account-wide, independent of any active branch.
func (r *RFQRepository) GetByRFQID(
	ctx context.Context, q Querier, tenant domain.Tenant, rfqID uuid.UUID, env domain.ARCAEnvironment, staleAfter time.Duration,
) (*domain.RfqListItem, error) {
	var branchFilter []uuid.UUID
	if !tenant.IsAdmin() {
		branchFilter = tenant.BranchFilter()
	}
	item, err := scanRfqListItem(q.QueryRow(ctx,
		`SELECT `+rfqListColumns+`
		 FROM rfq r
		 `+rfqListJoins+`
		 WHERE r.account_id = $1
		   AND ($2::uuid[] IS NULL OR r.branch_id = ANY($2::uuid[]))
		   AND r.id = $3
		   AND ($4::uuid IS NULL OR q.seller_id = $4 OR q.seller_id IS NULL)`,
		tenant.AccountID, branchFilter, rfqID, sellerParam(tenant), env, domain.CustomerReplyReasons(), staleAfter,
	))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return item, nil
}

// rfqListColumns is one order as the list and the detail read it; scanRfqListItem scans it.
const rfqListColumns = `r.id, r.client_id, COALESCE(rv.revision, 0),
		        COALESCE(cl.name, r.client_label), r.created_at,
		        activity.waiting_since, activity.last_activity_at,
		        activity.last_activity_at < now() - $7::interval,
		        lower(c.type::text),
		        q.seller_id,
		        COALESCE(u.name, ''),
		        r.branch_id,
		        b.name,
		        q.id,
		        q.number,
		        COALESCE(qt.total, 0),
		        CASE WHEN q.id IS NULL THEN r.status::text
		             ELSE q.current_status::text
		        END,
		        COALESCE(q.archived_at,r.archived_at),
		        COALESCE(q.needs_followup, FALSE),
		        q.followup_flagged_at,
		        COALESCE(lines.items, 0),
		        COALESCE(lines.to_review, 0),
		        ` + rfqClosureColumns + `,
		        q.acceptance_unconfirmed_at IS NOT NULL,
		        reply.reason, reply.reply_acceptance, reply.created_at, held.latest_at,
		        delivery.viewed_at, delivery.expires_at, operation.last_status`

// rfqListJoins reaches every table rfqListColumns reads. It binds the invoice environment at $5 and
// the record-only reply reasons at $6; rfqListColumns binds the stale interval at $7.
var rfqListJoins = `JOIN branch b ON b.id = r.branch_id AND b.account_id = r.account_id
		 LEFT JOIN rfq_revision rv ON rv.account_id = r.account_id AND rv.rfq_id = r.id
		 JOIN account a ON a.id = r.account_id
		 LEFT JOIN client cl ON cl.id = r.client_id AND cl.account_id = r.account_id
		 LEFT JOIN quote q ON q.rfq_id = r.id AND q.account_id = r.account_id
		 LEFT JOIN channel c ON c.id = r.channel_id AND c.account_id = r.account_id
		 LEFT JOIN app_user u ON u.id = q.seller_id AND u.account_id = r.account_id
		 LEFT JOIN quote_version qt ON qt.id = q.current_version_id AND qt.account_id = r.account_id
		 ` + rfqCurrentLineCounts + `
		 ` + rfqClosureJoins + `
		 ` + rfqCustomerReply + `
		 ` + rfqHeldMaterial + `
		 ` + rfqDelivery + `
		 ` + rfqActivity

const rfqHeldMaterial = `LEFT JOIN LATERAL (
		   SELECT max(COALESCE(choice.last_material_at, choice.created_at)) AS latest_material_at,
		          max(COALESCE(choice.last_material_at, choice.created_at)) FILTER (
		            WHERE choice.seller_seen_at IS NULL OR choice.seller_seen_at < COALESCE(choice.last_material_at, choice.created_at)
		          ) AS latest_at
		   FROM whatsapp_order_choice choice
		   WHERE choice.account_id = r.account_id AND choice.branch_id = r.branch_id AND choice.quote_id = q.id
		     AND q.archived_at IS NULL AND q.current_status IN ('DRAFT', 'QUOTED', 'SENT', 'CHANGE_REQUESTED', 'ACCEPTED')
		     AND ` + waitingChoice + `
		 ) held ON TRUE`

// rfqActivity separates state waiting from writes and counts replies that leave the quote unchanged.
const rfqActivity = `LEFT JOIN LATERAL (
           SELECT CASE
             WHEN q.id IS NULL THEN COALESCE((SELECT max(rc.changed_at) FROM rfq_status_change rc
               WHERE rc.account_id = r.account_id AND rc.rfq_id = r.id AND rc.new_status = r.status), r.created_at)
             WHEN q.acceptance_unconfirmed_at IS NOT NULL THEN q.acceptance_unconfirmed_at
             ELSE COALESCE((SELECT max(sc.changed_at) FROM quote_status_change sc
               WHERE sc.account_id = q.account_id AND sc.quote_id = q.id AND sc.new_status = q.current_status), q.created_at)
           END AS waiting_since,
           GREATEST(r.updated_at, q.updated_at, held.latest_material_at, (SELECT max(m.received_at) FROM quote_message m
             WHERE m.account_id = q.account_id AND m.quote_id = q.id AND m.author_type = 'CLIENT')) AS last_activity_at
         ) activity ON TRUE`

// rfqCustomerReply is the newest reply on a SENT quote's current version that changed nothing and
// the seller has not settled, read since the quote last became SENT: an undone acceptance or a
// resend leaves the replies before it behind.
const rfqCustomerReply = `LEFT JOIN LATERAL (
		   SELECT hd.ai_proposal::jsonb ->> 'no_match_reason' AS reason,
		          hd.ai_proposal::jsonb ->> 'reply_acceptance' AS reply_acceptance,
		          hd.created_at
		   FROM handler_decision hd
		   WHERE q.current_status = 'SENT'
		     AND hd.account_id = q.account_id AND hd.quote_version_id = q.current_version_id
		     AND hd.seller_decision IS NULL
		     AND hd.ai_proposal::jsonb ->> 'no_match_reason' = ANY($6::text[])
		     AND hd.created_at > COALESCE((SELECT max(sc.changed_at) FROM quote_status_change sc
		       WHERE sc.account_id = q.account_id AND sc.quote_id = q.id AND sc.new_status = 'SENT'),
		       '-infinity')
		   ORDER BY hd.created_at DESC, hd.id DESC
		   LIMIT 1
		 ) reply ON TRUE`

/*
 * rfqDelivery is what the customer did with the version they were sent, the quote's current one:
 * when they first saw it through any link (the quote's or a follow-up's), when its sent delivery
 * expires, and how the latest message went. One send operation can reach several phones and
 * addresses at once, all created together, so the latest operation reports its best outcome.
 */
const rfqDelivery = `LEFT JOIN LATERAL (
		   SELECT min(s.viewed_at) AS viewed_at,
		          max(s.expires_at) FILTER (WHERE s.sent_at IS NOT NULL AND s.purpose = 'QUOTE') AS expires_at
		   FROM quote_send s
		   WHERE s.account_id = r.account_id AND s.version_id = q.current_version_id
		 ) delivery ON TRUE
		 LEFT JOIN LATERAL (
		   SELECT (ARRAY['FAILED', 'SENT', 'DELIVERED', 'VIEWED'])[max(CASE s.tracking_status
		            WHEN 'FAILED' THEN 1 WHEN 'SENT' THEN 2 WHEN 'DELIVERED' THEN 3 WHEN 'VIEWED' THEN 4 END)]
		            AS last_status
		   FROM quote_send s
		   JOIN channel ch ON ch.account_id = s.account_id AND ch.id = s.channel_id
		   WHERE s.account_id = r.account_id AND s.version_id = q.current_version_id
		     AND ch.type <> 'WEBAPP'
		     AND s.idempotency_key = (
		       SELECT latest.idempotency_key FROM quote_send latest
		       JOIN channel lc ON lc.account_id = latest.account_id AND lc.id = latest.channel_id
		       WHERE latest.account_id = r.account_id AND latest.version_id = q.current_version_id
		         AND lc.type <> 'WEBAPP'
		       ORDER BY latest.created_at DESC, latest.id DESC LIMIT 1)
		 ) operation ON TRUE`

// rfqCurrentLineCounts counts the lines of the quote's current version, and those matching left
// for the seller: an earlier version's lines are history, not work.
const rfqCurrentLineCounts = `LEFT JOIN LATERAL (
		   SELECT count(*) AS items,
		          count(*) FILTER (WHERE qi.match_status <> 'MATCHED') AS to_review
		   FROM quote_item qi
		   WHERE qi.account_id = r.account_id AND qi.version_id = q.current_version_id
		 ) lines ON TRUE`

// rfqClosureColumns are the facts that close an accepted sale, read beside each order.
const rfqClosureColumns = `q.paid_at, payer.name, q.invoice_waived_at, waiver.name,
		        COALESCE(closure.invoiced, FALSE), COALESCE(closure.pending, FALSE), a.invoicing_enabled`

// rfqClosureJoins names who closed the sale beside its invoice facts.
var rfqClosureJoins = `LEFT JOIN app_user payer ON payer.id = q.paid_by_user_id AND payer.account_id = r.account_id
		 LEFT JOIN app_user waiver ON waiver.id = q.invoice_waived_by_user_id AND waiver.account_id = r.account_id
		 ` + saleInvoiceFacts("$5")

// saleInvoiceFacts joins, for the quote aliased q, whether an issued invoice no credit note cancelled
// stands for it in the server's environment (bound at envParam) or in production (closure.invoiced),
// and whether any voucher of the sale still waits for ARCA, in any environment (closure.pending).
// envParam is always a literal placeholder, never a value.
func saleInvoiceFacts(envParam string) string {
	return `LEFT JOIN LATERAL (
		   SELECT EXISTS (SELECT 1 FROM invoice i
		     WHERE i.account_id = q.account_id AND i.branch_id = q.branch_id AND i.quote_id = q.id
		       AND i.kind = 'INVOICE' AND i.status = 'ISSUED'
		       AND (i.environment::text = ` + envParam + ` OR i.environment = 'PRODUCTION') AND NOT ` + invoiceCredited + `) AS invoiced,
		          EXISTS (SELECT 1 FROM invoice p
		     WHERE p.account_id = q.account_id AND p.branch_id = q.branch_id AND p.quote_id = q.id
		       AND p.status = 'PENDING') AS pending
		 ) closure ON TRUE`
}

// ListByTenant returns the RFQ list the Backoffice dashboard consumes. needs_followup rows sort
// first and the client display name falls back to rfq.client_label when no ficha client is linked.
// Archived quotes are hidden unless includeArchived asks for them, which is what lets a screen
// offer "archivados" as a filter rather than as a place orders disappear into.
func (r *RFQRepository) ListByTenant(
	ctx context.Context, q Querier, tenant domain.Tenant, includeArchived bool, env domain.ARCAEnvironment, staleAfter time.Duration,
) ([]domain.RfqListItem, error) {
	rows, err := q.Query(ctx,
		`SELECT `+rfqListColumns+`
		 FROM rfq r
		 `+rfqListJoins+`
		 WHERE r.account_id = $1
		   AND ($2::uuid[] IS NULL OR r.branch_id = ANY($2::uuid[]))
		   AND ($3::uuid IS NULL OR q.seller_id = $3 OR q.seller_id IS NULL)
		   AND ($4::bool OR (q.archived_at IS NULL AND r.archived_at IS NULL))
		 ORDER BY COALESCE(q.needs_followup, FALSE) DESC, r.created_at DESC`,
		tenant.AccountID, tenant.BranchFilter(), sellerParam(tenant), includeArchived, env,
		domain.CustomerReplyReasons(), staleAfter,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []domain.RfqListItem
	for rows.Next() {
		item, err := scanRfqListItem(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	return items, rows.Err()
}

func scanRfqListItem(row pgx.Row) (*domain.RfqListItem, error) {
	var item domain.RfqListItem
	var total decimal.Decimal
	var replyReason, replyAcceptance *string
	var replyAt *time.Time
	if err := row.Scan(
		&item.ID, &item.ClientID, &item.Revision,
		&item.ClientLabel, &item.CreatedAt,
		&item.WaitingSince, &item.LastActivityAt, &item.Stale,
		&item.Channel, &item.SellerID, &item.SellerName,
		&item.BranchID, &item.BranchName,
		&item.QuoteID, &item.QuoteNumber,
		&total, &item.Status, &item.ArchivedAt, &item.NeedsFollowup, &item.FollowupFlaggedAt,
		&item.ItemCount, &item.ReviewCount,
		&item.Closure.PaidAt, &item.Closure.PaidBy, &item.Closure.InvoiceWaivedAt,
		&item.Closure.InvoiceWaivedBy, &item.Closure.Invoiced, &item.Closure.InvoicePending, &item.Closure.InvoicingEnabled,
		&item.AcceptanceUnconfirmed, &replyReason, &replyAcceptance, &replyAt, &item.UnreadHeldMaterialAt,
		&item.ViewedAt, &item.ExpiresAt, &item.LastDeliveryStatus,
	); err != nil {
		return nil, err
	}
	if item.SaleComplete() {
		item.UnreadHeldMaterialAt = nil
	}
	if !total.IsZero() {
		s := total.String()
		item.Total = &s
	}
	if replyReason != nil && replyAt != nil {
		item.CustomerReply = &domain.CustomerReply{Reason: domain.HandlerNoMatchReason(*replyReason),
			CreatedAt: *replyAt}
		if replyAcceptance != nil {
			acceptance := domain.ReplyAcceptance(*replyAcceptance)
			item.CustomerReply.ReplyAcceptance = &acceptance
		}
	}
	return &item, nil
}

// AssignSeller claims an unclaimed quote for the caller, atomically. The branch scope anchors
// the write, and seller_id IS NULL is the claim guard: two sellers racing for the same order
// leave exactly one owner. A claimed order answers ErrConflict; an order outside the caller's
// branch reach answers ErrNotFound like any other hidden resource.
func (r *RFQRepository) AssignSeller(
	ctx context.Context, q Querier, tenant domain.Tenant, rfqID uuid.UUID,
) (*domain.Quote, error) {
	// Anchoring the claim before the conditional update tells a hidden order apart from a
	// fought-over one: only the latter is allowed to read as a conflict.
	var visible bool
	err := q.QueryRow(ctx,
		`SELECT EXISTS (
			SELECT 1 FROM rfq
			WHERE account_id = $1 AND id = $2
			  AND ($3::uuid[] IS NULL OR branch_id = ANY($3::uuid[]))
		)`, tenant.AccountID, rfqID, tenant.BranchFilter(),
	).Scan(&visible)
	if err != nil {
		return nil, err
	}
	if !visible {
		return nil, domain.ErrNotFound
	}

	// The claim. Zero affected rows means a peer won the race: READ COMMITTED re-evaluates the
	// predicate on the freshly locked row, so the loser reads seller_id already set.
	var quote domain.Quote
	err = q.QueryRow(ctx,
		`UPDATE quote
		 SET seller_id = $3, updated_at = now()
		 FROM rfq r
		 WHERE quote.rfq_id = r.id
		   AND r.account_id = $1 AND r.id = $2
		   AND quote.seller_id IS NULL
		 RETURNING quote.id, quote.account_id, quote.branch_id, quote.rfq_id, quote.seller_id,
		           quote.current_version_id, quote.current_status, quote.expires_at,
		           quote.archived_at, quote.needs_followup, quote.followup_flagged_at,
		           quote.created_at, quote.updated_at`,
		tenant.AccountID, rfqID, tenant.UserID,
	).Scan(&quote.ID, &quote.AccountID, &quote.BranchID, &quote.RFQID, &quote.SellerID,
		&quote.CurrentVersionID, &quote.CurrentStatus, &quote.ExpiresAt,
		&quote.ArchivedAt, &quote.NeedsFollowup, &quote.FollowupFlaggedAt,
		&quote.CreatedAt, &quote.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrConflict
	}
	if err != nil {
		return nil, err
	}
	return &quote, nil
}

// SetSeller writes an order's owner for an admin: a named seller, the caller themself, or —
// with a nil id — no one. Unlike AssignSeller there is no claim guard: an admin replaces
// whoever owns the order. The branch scope anchors the write, and an order outside the
// caller's reach answers ErrNotFound like any other hidden resource.
func (r *RFQRepository) SetSeller(
	ctx context.Context, q Querier, tenant domain.Tenant, rfqID uuid.UUID, sellerID *uuid.UUID,
) (*domain.Quote, error) {
	// Same anchor as AssignSeller: a hidden order tells itself apart from a reachable one
	// before anything is written.
	var visible bool
	err := q.QueryRow(ctx,
		`SELECT EXISTS (
			SELECT 1 FROM rfq
			WHERE account_id = $1 AND id = $2
			  AND ($3::uuid[] IS NULL OR branch_id = ANY($3::uuid[]))
		)`, tenant.AccountID, rfqID, tenant.BranchFilter(),
	).Scan(&visible)
	if err != nil {
		return nil, err
	}
	if !visible {
		return nil, domain.ErrNotFound
	}

	var quote domain.Quote
	err = q.QueryRow(ctx,
		`UPDATE quote
		 SET seller_id = $3, updated_at = now()
		 FROM rfq r
		 WHERE quote.rfq_id = r.id
		   AND r.account_id = $1 AND r.id = $2
		 RETURNING quote.id, quote.account_id, quote.branch_id, quote.rfq_id, quote.seller_id,
		           quote.current_version_id, quote.current_status, quote.expires_at,
		           quote.archived_at, quote.needs_followup, quote.followup_flagged_at,
		           quote.created_at, quote.updated_at`,
		tenant.AccountID, rfqID, sellerID,
	).Scan(&quote.ID, &quote.AccountID, &quote.BranchID, &quote.RFQID, &quote.SellerID,
		&quote.CurrentVersionID, &quote.CurrentStatus, &quote.ExpiresAt,
		&quote.ArchivedAt, &quote.NeedsFollowup, &quote.FollowupFlaggedAt,
		&quote.CreatedAt, &quote.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &quote, nil
}

// GetManualEntryChannelID returns the branch's manual-entry channel.
func (r *RFQRepository) GetManualEntryChannelID(
	ctx context.Context, q Querier, accountID, branchID uuid.UUID,
) (uuid.UUID, error) {
	var id uuid.UUID
	err := q.QueryRow(ctx,
		`SELECT id
		 FROM channel
		 WHERE account_id = $1 AND branch_id = $2 AND type = 'MANUAL_ENTRY' AND identifier IS NULL
		 ORDER BY created_at
		 LIMIT 1`,
		accountID, branchID,
	).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, domain.ErrNotFound
	}
	if err != nil {
		return uuid.Nil, err
	}
	return id, nil
}

// CountProductsInAccount reports how many of the given ids are catalog products of the account.
func (r *RFQRepository) CountProductsInAccount(
	ctx context.Context, q Querier, accountID uuid.UUID, productIDs []uuid.UUID,
) (int, error) {
	var count int
	err := q.QueryRow(ctx,
		`SELECT count(*)
		 FROM product
		 WHERE account_id = $1 AND id = ANY($2)`,
		accountID, productIDs,
	).Scan(&count)
	if err != nil {
		return 0, err
	}
	return count, nil
}

// CreateManualEntry persists a manual RFQ and everything it needs in one transaction.
func (r *RFQRepository) CreateManualEntry(
	ctx context.Context, q Querier, tenant domain.Tenant, channelID uuid.UUID,
	in domain.NewRfq, now time.Time,
) (*domain.RfqCreation, error) {
	if in.ReplacesFailedRFQID != nil {
		result, err := q.Exec(ctx, `UPDATE rfq SET archived_at = $4
      WHERE account_id = $1 AND branch_id = $2 AND id = $3
        AND status = 'FAILED' AND archived_at IS NULL
        AND NOT EXISTS (
          SELECT 1 FROM quote WHERE account_id = $1 AND branch_id = $2 AND rfq_id = $3
        )`, tenant.AccountID, tenant.BranchID, *in.ReplacesFailedRFQID, now)
		if err != nil {
			return nil, err
		}
		if result.RowsAffected() != 1 {
			return nil, domain.ErrConflict
		}
	}
	var creation domain.RfqCreation

	err := q.QueryRow(ctx,
		`INSERT INTO rfq (account_id, branch_id, client_label, channel_id, raw_text, status, work_type, received_at)
		 VALUES ($1, $2, $3, $4, $5, 'GENERATED', $6, $7)
		 RETURNING id, received_at, created_at, updated_at`,
		tenant.AccountID, tenant.BranchID, in.ClientLabel, channelID, in.RawText, in.WorkType, now,
	).Scan(&creation.Rfq.ID, &creation.Rfq.ReceivedAt, &creation.Rfq.CreatedAt, &creation.Rfq.UpdatedAt)
	if err != nil {
		return nil, err
	}
	creation.Rfq.AccountID = tenant.AccountID
	creation.Rfq.BranchID = tenant.BranchID
	creation.Rfq.ClientLabel = in.ClientLabel
	creation.Rfq.ChannelID = channelID
	creation.Rfq.RawText = in.RawText
	creation.Rfq.Status = domain.RFQStatusGenerated
	creation.Rfq.WorkType = in.WorkType

	sellerID := in.SellerID
	if sellerID == nil {
		sellerID = nil // explicitly NULL
	}

	err = q.QueryRow(ctx,
		`WITH allocated AS (
		   INSERT INTO quote_number_counter (account_id, last_number)
		   VALUES ($1, 1)
		   ON CONFLICT (account_id) DO UPDATE
		     SET last_number = quote_number_counter.last_number + 1, updated_at = now()
		   RETURNING last_number
		 )
		 INSERT INTO quote (account_id, number, branch_id, rfq_id, seller_id, current_status)
		 SELECT $1, allocated.last_number, $2, $3, $4, 'DRAFT' FROM allocated
		 RETURNING id, number, created_at, updated_at`,
		tenant.AccountID, tenant.BranchID, creation.Rfq.ID, sellerID,
	).Scan(&creation.Quote.ID, &creation.Quote.Number, &creation.Quote.CreatedAt,
		&creation.Quote.UpdatedAt)
	if err != nil {
		return nil, err
	}
	creation.Quote.AccountID = tenant.AccountID
	creation.Quote.BranchID = tenant.BranchID
	creation.Quote.RFQID = creation.Rfq.ID
	if sellerID != nil {
		creation.Quote.SellerID = sellerID
	} else {
		creation.Quote.SellerID = nil
	}
	creation.Quote.CurrentStatus = domain.QuoteStatusDraft

	err = q.QueryRow(ctx,
		`INSERT INTO quote_version (account_id, quote_id, author_id, version_number, is_immutable)
		 VALUES ($1, $2, $3, 1, FALSE)
		 RETURNING id, created_at`,
		tenant.AccountID, creation.Quote.ID, tenant.UserID,
	).Scan(&creation.Version.ID, &creation.Version.CreatedAt)
	if err != nil {
		return nil, err
	}
	creation.Version.QuoteID = creation.Quote.ID
	creation.Version.AuthorID = &tenant.UserID
	creation.Version.VersionNumber = 1
	creation.Version.Currency = domain.DefaultCurrency
	creation.Version.Total = decimal.Zero

	if _, err := q.Exec(ctx,
		`UPDATE quote SET current_version_id = $1
		 WHERE id = $2 AND account_id = $3`,
		creation.Version.ID, creation.Quote.ID, tenant.AccountID,
	); err != nil {
		return nil, err
	}
	creation.Quote.CurrentVersionID = &creation.Version.ID

	if err := insertManualItems(ctx, q, tenant.AccountID, creation.Version.ID, in.Items); err != nil {
		return nil, err
	}

	if _, err := q.Exec(ctx,
		`INSERT INTO rfq_status_change (account_id, rfq_id, previous_status, new_status, user_id)
		 VALUES ($1, $2, 'RECEIVED', 'GENERATED', $3)`,
		tenant.AccountID, creation.Rfq.ID, tenant.UserID,
	); err != nil {
		return nil, err
	}

	if _, err := q.Exec(ctx,
		`INSERT INTO quote_status_change (account_id, quote_id, previous_status, new_status, user_id)
		 VALUES ($1, $2, NULL, 'DRAFT', $3)`,
		tenant.AccountID, creation.Quote.ID, tenant.UserID,
	); err != nil {
		return nil, err
	}

	return &creation, nil
}

func insertManualItems(
	ctx context.Context, q Querier, accountID, versionID uuid.UUID, items []domain.NewRfqItem,
) error {
	products := make([]string, len(items))
	descriptions := make([]string, len(items))
	quantities := make([]string, len(items))
	units := make([]string, len(items))
	for i, it := range items {
		if it.ProductID != nil {
			products[i] = it.ProductID.String()
		}
		descriptions[i] = it.RequestedDescription
		quantities[i] = it.Quantity.String()
		if it.Unit != nil {
			units[i] = *it.Unit
		}
	}

	_, err := q.Exec(ctx,
		`INSERT INTO quote_item
		   (account_id, version_id, product_id, requested_description, quantity, unit, match_status)
		 SELECT $1, $2,
		        NULLIF(p, '')::uuid,
		        d, qty::numeric, NULLIF(u, ''),
		        CASE WHEN p <> '' THEN 'MATCHED'::item_match_status ELSE 'NO_MATCH'::item_match_status END
		 FROM unnest($3::text[], $4::text[], $5::text[], $6::text[]) AS t(p, d, qty, u)`,
		accountID, versionID, products, descriptions, quantities, units)
	return err
}

func scanRFQ(row pgx.Row) (*domain.RFQ, error) {
	var rfq domain.RFQ
	err := row.Scan(&rfq.ID, &rfq.AccountID, &rfq.BranchID, &rfq.ClientID, &rfq.ChannelID,
		&rfq.RawText, &rfq.Status, &rfq.WorkType, &rfq.ReceivedAt, &rfq.CreatedAt,
		&rfq.UpdatedAt, &rfq.ClientLabel, &rfq.ArchivedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &rfq, nil
}

func scanRFQStatusChange(row pgx.Row) (*domain.RFQStatusChange, error) {
	var change domain.RFQStatusChange
	err := row.Scan(&change.ID, &change.AccountID, &change.RFQID, &change.PreviousStatus,
		&change.NewStatus, &change.UserID, &change.ChangedAt, &change.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &change, nil
}

// sellerParam is the user id a non-admin read must see assignments for, or nil for an
// account-wide admin read.
func sellerParam(tenant domain.Tenant) *uuid.UUID {
	if tenant.IsAdmin() {
		return nil
	}
	return &tenant.UserID
}

// SetFailedArchived archives a failed source that has no quote.
func (r *RFQRepository) SetFailedArchived(ctx context.Context, q Querier, accountID, branchID, id uuid.UUID, archived bool) error {
	result, err := q.Exec(ctx, `UPDATE rfq SET archived_at=CASE WHEN $4 THEN COALESCE(archived_at,now()) ELSE NULL END WHERE account_id=$1 AND branch_id=$2 AND id=$3 AND status='FAILED' AND NOT EXISTS(SELECT 1 FROM quote WHERE account_id=$1 AND branch_id=$2 AND rfq_id=$3)`, accountID, branchID, id, archived)
	if err != nil {
		return err
	}
	if result.RowsAffected() != 1 {
		return domain.ErrConflict
	}
	return nil
}

// ArchiveFailedInactiveCrossAccount archives unreadable requests that have no quote.
func (r *RFQRepository) ArchiveFailedInactiveCrossAccount(ctx context.Context, q Querier, before time.Time, limit int) (int, error) {
	result, err := q.Exec(ctx, `WITH idle AS (
		SELECT rfq.account_id, rfq.branch_id, rfq.id
		FROM rfq
		WHERE rfq.status = 'FAILED' AND rfq.archived_at IS NULL AND rfq.updated_at < $1
		  AND NOT EXISTS (SELECT 1 FROM quote WHERE quote.account_id = rfq.account_id
		    AND quote.branch_id = rfq.branch_id AND quote.rfq_id = rfq.id)
		ORDER BY rfq.updated_at, rfq.id
		LIMIT $2
		FOR UPDATE OF rfq SKIP LOCKED
	)
	UPDATE rfq SET archived_at = now()
	FROM idle
	WHERE rfq.account_id = idle.account_id AND rfq.branch_id = idle.branch_id AND rfq.id = idle.id`, before, limit)
	return int(result.RowsAffected()), err
}
