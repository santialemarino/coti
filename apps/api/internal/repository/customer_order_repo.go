package repository

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/santialemarino/coti/apps/api/internal/domain"
)

// customerDeliveryContactProof also covers the web publication paired with a proved recipient's send.
// A send made before the proof opens only through decision 95: a proof born from a link to that same
// quote and destination, and only while the send is live.
const customerDeliveryContactProof = `EXISTS (
 SELECT 1 FROM quote_send delivered
 JOIN channel destination_channel ON destination_channel.account_id=delivered.account_id
   AND destination_channel.id=delivered.channel_id AND destination_channel.branch_id=r.branch_id
 JOIN customer_contact_ownership ownership ON ownership.account_id=delivered.account_id AND ownership.customer_id=$2
 JOIN client_contact contact ON contact.account_id=ownership.account_id AND contact.id=ownership.contact_id
 WHERE delivered.account_id=r.account_id AND delivered.version_id=s.version_id
   AND (delivered.id=s.id OR (ch.type='WEBAPP' AND delivered.idempotency_key=s.idempotency_key))
   AND delivered.tracking_status IN ('SENT','DELIVERED','VIEWED')
   AND contact.verified_at IS NOT NULL AND contact.retired_at IS NULL AND contact.kind=destination_channel.type
   AND contact.value=CASE WHEN destination_channel.type='EMAIL' THEN lower(delivered.destination) ELSE delivered.destination END
   AND ((contact.client_id=cl.id AND delivered.sent_at>=ownership.verified_at) OR (delivered.expires_at>now()
     AND (contact.client_id=cl.id OR EXISTS (
       SELECT 1 FROM client_contact declared
       WHERE declared.account_id=cl.account_id AND declared.client_id=cl.id
         AND declared.kind=contact.kind AND declared.value=contact.value AND declared.retired_at IS NULL
     ))
     AND EXISTS (
     SELECT 1 FROM client_contact_challenge proof
     JOIN quote_send invited ON invited.account_id=proof.account_id AND invited.public_token=substr(proof.next_path,9)
     JOIN quote_version invited_version ON invited_version.account_id=invited.account_id AND invited_version.id=invited.version_id
     JOIN quote_version delivered_version ON delivered_version.account_id=delivered.account_id AND delivered_version.id=delivered.version_id
     WHERE proof.account_id=delivered.account_id AND proof.customer_id=$2 AND proof.purpose='VERIFY'
       AND proof.next_path LIKE '/quotes/%' AND proof.proved_at>=ownership.verified_at
       AND proof.kind=contact.kind AND proof.value=contact.value
       AND invited.tracking_status IN ('SENT','DELIVERED','VIEWED')
       AND contact.value=CASE WHEN destination_channel.type='EMAIL' THEN lower(invited.destination) ELSE invited.destination END
       AND invited_version.quote_id=delivered_version.quote_id
   )))
 )`

// customerOrderFrom keeps request ownership separate from access to individual published offers,
// and joins the facts that close a sale in the ARCA environment bound at envParam.
func customerOrderFrom(envParam string) string {
	return ` FROM rfq r
 JOIN branch b ON b.account_id=r.account_id AND b.id=r.branch_id
 JOIN account a ON a.id=r.account_id
 LEFT JOIN quote q ON q.account_id=r.account_id AND q.branch_id=r.branch_id AND q.rfq_id=r.id
 LEFT JOIN client cl ON cl.account_id=r.account_id AND cl.id=COALESCE(q.client_id,r.client_id)
 JOIN LATERAL (SELECT (
 EXISTS (SELECT 1 FROM inbound_channel_message own_message
   JOIN channel own_channel ON own_channel.account_id=own_message.account_id AND own_channel.branch_id=own_message.branch_id AND own_channel.id=own_message.channel_id AND own_channel.type='WEBAPP'
   WHERE own_message.account_id=$1 AND own_message.branch_id=r.branch_id AND own_message.rfq_id=r.id AND own_message.payload->>'customer_id'=$2::uuid::text)
 OR EXISTS (
   SELECT 1 FROM customer_contact_ownership ownership
   JOIN client_contact contact ON contact.account_id=ownership.account_id AND contact.id=ownership.contact_id
   WHERE ownership.account_id=$1 AND ownership.customer_id=$2 AND contact.verified_at IS NOT NULL AND contact.retired_at IS NULL
   AND (ownership.includes_profile_history AND contact.client_id=cl.id AND NOT EXISTS (
 SELECT 1 FROM client_merge_rfq held JOIN client_merge_audit hold ON hold.account_id=held.account_id AND hold.id=held.merge_audit_id
 WHERE held.account_id=$1 AND held.rfq_id=r.id AND hold.customer_confirmed_at IS NULL
 ) OR EXISTS (
 SELECT 1 FROM customer_contact_history history WHERE history.account_id=$1 AND history.customer_id=$2 AND history.rfq_id=r.id AND history.kind=contact.kind AND history.value=contact.value
 ) OR EXISTS (
     SELECT 1 FROM client_contact_observation observation
     JOIN inbound_channel_message observed ON observed.account_id=observation.account_id AND observed.id=observation.message_id
     WHERE observation.account_id=$1 AND observed.account_id=$1 AND observed.branch_id=r.branch_id AND observed.rfq_id=r.id
       AND observation.kind=contact.kind AND observation.value=contact.value AND observed.provider_received_at>=ownership.verified_at
   ))
 )) AS full_history) visibility ON TRUE
 LEFT JOIN LATERAL (
   SELECT s.public_token, s.expires_at, v.total, v.currency FROM quote_send s
   JOIN quote_version v ON v.account_id=s.account_id AND v.id=s.version_id AND v.is_immutable
   JOIN channel ch ON ch.account_id=s.account_id AND ch.branch_id=r.branch_id AND ch.id=s.channel_id
   WHERE s.account_id=r.account_id AND v.quote_id=q.id AND s.tracking_status IN ('SENT','DELIVERED','VIEWED')
     AND (visibility.full_history OR ` + customerDeliveryContactProof + `)
   ORDER BY v.version_number DESC,s.sent_at DESC,s.id DESC LIMIT 1
 ) published ON TRUE
 ` + saleInvoiceFacts(envParam) + `
 WHERE r.account_id=$1 AND (visibility.full_history OR published.public_token IS NOT NULL)`
}

const customerOrderColumns = `r.id,r.branch_id,b.name,r.received_at,
 CASE WHEN published.public_token IS NULL THEN 'RECEIVED' WHEN q.current_status IN ('DRAFT','QUOTED') THEN 'SENT'
  WHEN q.current_status = 'ACCEPTED' AND q.acceptance_unconfirmed_at IS NOT NULL THEN 'IN_REVIEW' ELSE q.current_status::text END,
 COALESCE(r.raw_text,''),published.public_token,
 q.paid_at,q.invoice_waived_at,COALESCE(closure.invoiced,FALSE),COALESCE(closure.pending,FALSE),a.invoicing_enabled,
 CASE WHEN published.public_token IS NOT NULL THEN q.number END,published.expires_at,published.total,published.currency,
 (SELECT c.identifier FROM channel c WHERE c.account_id=r.account_id AND c.branch_id=r.branch_id AND c.type='WHATSAPP'
   AND c.is_active AND c.identifier IS NOT NULL ORDER BY c.created_at,c.id LIMIT 1),
 (SELECT c.identifier FROM channel c WHERE c.account_id=r.account_id AND c.branch_id=r.branch_id AND c.type='EMAIL'
   AND c.is_active AND c.identifier IS NOT NULL ORDER BY c.created_at,c.id LIMIT 1)`

// CustomerOrderRepository reads ownership-authorized requests within one supplier.
type CustomerOrderRepository struct{}

// NewCustomerOrderRepository builds the customer history repository.
func NewCustomerOrderRepository() *CustomerOrderRepository { return &CustomerOrderRepository{} }

// awaitingAnswer is an order whose published quote the customer can still answer.
const awaitingAnswer = `COALESCE(published.public_token IS NOT NULL AND q.current_status IN ('DRAFT','QUOTED','SENT') AND published.expires_at > now(),FALSE)`

// List returns a bounded page without loading internal quote drafts: the quotes the customer can
// still answer first, so none of them sits on a later page, then newest first.
func (r *CustomerOrderRepository) List(ctx context.Context, q Querier, accountID, customerID uuid.UUID, limit, offset int, env domain.ARCAEnvironment) ([]domain.CustomerOrder, error) {
	rows, err := q.Query(ctx, `SELECT `+customerOrderColumns+customerOrderFrom("$5")+` ORDER BY `+awaitingAnswer+` DESC,r.received_at DESC,r.id DESC LIMIT $3 OFFSET $4`, accountID, customerID, limit, offset, env)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]domain.CustomerOrder, 0)
	for rows.Next() {
		item, err := scanCustomerOrder(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, *item)
	}
	return result, rows.Err()
}

// Get checks ownership independently of the caller's knowledge of a request ID.
func (r *CustomerOrderRepository) Get(ctx context.Context, q Querier, accountID, customerID uuid.UUID, id uuid.UUID, env domain.ARCAEnvironment) (*domain.CustomerOrder, error) {
	return scanCustomerOrder(q.QueryRow(ctx, `SELECT `+customerOrderColumns+customerOrderFrom("$4")+` AND r.id=$3`, accountID, customerID, id, env))
}

// GetByToken authorizes both active and expired legacy links without exposing their contents.
func (r *CustomerOrderRepository) GetByToken(ctx context.Context, q Querier, accountID, customerID uuid.UUID, token string, env domain.ARCAEnvironment) (*domain.CustomerOrder, error) {
	return scanCustomerOrder(q.QueryRow(ctx, `SELECT `+customerOrderColumns+customerOrderFrom("$4")+` AND EXISTS (
 SELECT 1 FROM quote_send s JOIN quote_version v ON v.account_id=s.account_id AND v.id=s.version_id AND v.is_immutable
 JOIN channel ch ON ch.account_id=s.account_id AND ch.branch_id=r.branch_id AND ch.id=s.channel_id
 WHERE s.account_id=r.account_id AND v.quote_id=q.id AND s.public_token=$3 AND s.tracking_status IN ('SENT','DELIVERED','VIEWED')
 AND (visibility.full_history OR `+customerDeliveryContactProof+`))`, accountID, customerID, token, env))
}

func scanCustomerOrder(row pgx.Row) (*domain.CustomerOrder, error) {
	var item domain.CustomerOrder
	err := row.Scan(&item.ID, &item.BranchID, &item.BranchName, &item.ReceivedAt, &item.Status, &item.OriginalText, &item.DeliveryToken,
		&item.Closure.PaidAt, &item.Closure.InvoiceWaivedAt, &item.Closure.Invoiced, &item.Closure.InvoicePending, &item.Closure.InvoicingEnabled,
		&item.Reference, &item.ExpiresAt, &item.Total, &item.Currency, &item.BranchWhatsApp, &item.BranchEmail)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}
