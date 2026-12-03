import { followupDue } from '@/app/(protected)/rfqs/_components/followup-badge';
import { expiryUrgency } from '@/app/(protected)/rfqs/_components/queue-urgency';
import { normalizeRfqStatus, type RfqDetailResponse, type RfqStatus } from '@/lib/api/rfqs';

function sentKind(detail: RfqDetailResponse, now: number | null) {
  if (detail.rfq.customer_reply) return 'SENT_REPLIED';
  if (followupDue(detail.rfq.needs_followup, 'SENT', !!detail.rfq.archived_at))
    return 'SENT_FOLLOWUP';
  const expires = detail.quote?.expires_at ?? detail.rfq.expires_at ?? null;
  const urgency = now === null ? null : expiryUrgency(expires, now);
  if (urgency === 'expired') return 'SENT_EXPIRED';
  return urgency ? 'SENT_EXPIRING' : 'SENT_WAITING';
}

export function detailStateOf(
  detail: RfqDetailResponse,
  now: number | null,
  hasOriginalMedia: boolean,
) {
  const status = normalizeRfqStatus(detail.rfq.status);
  const archived = detail.rfq.archived_at != null;
  const early = status === 'RECEIVED' || status === 'FAILED';
  let kind:
    | Exclude<RfqStatus, 'SENT' | 'ACCEPTED'>
    | ReturnType<typeof sentKind>
    | 'ACCEPTED_UNCONFIRMED'
    | 'ACCEPTED_OPEN'
    | 'SALE_COMPLETE';
  if (status === 'SENT') kind = sentKind(detail, now);
  else if (status === 'ACCEPTED') {
    kind = detail.rfq.acceptance_unconfirmed
      ? 'ACCEPTED_UNCONFIRMED'
      : detail.rfq.sale_complete
        ? 'SALE_COMPLETE'
        : 'ACCEPTED_OPEN';
  } else kind = status;

  const latestClientAction = detail.client_actions?.at(-1);
  const quoteStatus = detail.quote?.current_status;
  // A customer's messages reach the draft through the conversation handler, which leaves a note.
  const handlerNote = detail.changes_requested?.handler;
  const isCustomerChangeRequest =
    quoteStatus === 'CHANGE_REQUESTED' &&
    detail.version !== null &&
    (handlerNote != null ||
      (latestClientAction?.type === 'REQUEST_CHANGE' &&
        latestClientAction.version_number === detail.version.version_number - 1));
  // An acceptance read from a reply can be undone while nothing has closed the sale; the API checks
  // the send too and answers QUOTE_ACCEPTANCE_NOT_UNDOABLE when it has expired.
  const replyUndoable =
    detail.accepted_by_reply === true &&
    !detail.rfq.paid_at &&
    !detail.rfq.invoiced &&
    !detail.rfq.invoice_pending &&
    !detail.rfq.invoice_waived_at;
  // The version the customer received: the one before an open draft, or the current one.
  const sentVersion = detail.version
    ? detail.version.is_immutable
      ? detail.version.version_number
      : detail.version.version_number - 1
    : 0;

  const originalOnSurface = !archived && (early || (status === 'GENERATED' && hasOriginalMedia));
  const hasCustomer = Boolean(
    detail.quote?.client_id ||
    detail.publicRequest ||
    detail.inbound_whatsapp_phone ||
    detail.inbound_email,
  );
  return {
    kind,
    status,
    archived,
    originalOnSurface,
    isCustomerChangeRequest,
    replyUndoable,
    sentVersion,
    customerShown: hasCustomer,
    conversationShown:
      !early &&
      !(status === 'CHANGE_REQUESTED' && detail.changes_requested) &&
      !!detail.conversation,
    conversationDefault:
      kind === 'SENT_REPLIED' || (status === 'ACCEPTED' && !!detail.conversation?.pending.length),
  };
}

export type DetailState = ReturnType<typeof detailStateOf>;
