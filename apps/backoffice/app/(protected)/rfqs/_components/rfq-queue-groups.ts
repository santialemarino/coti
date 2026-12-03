import type { RfqRecord, RfqStatus } from '@/lib/api/rfqs';

/*
 * A stack of the queue column. An accepted order splits in three: «Aceptada por WhatsApp ·
 * confirmar» while an acceptance read from the customer's reply waits for the seller, «Por cerrar»
 * while the sale still waits to be paid or invoiced, «Completados» once it is closed. A sent order
 * whose customer wrote without changing it leaves «Enviado» for «El cliente escribió».
 */
export type QueueStack =
  | Exclude<RfqStatus, 'ACCEPTED'>
  | 'ACCEPTANCE_TO_CONFIRM'
  | 'CUSTOMER_WROTE'
  | 'TO_CLOSE'
  | 'COMPLETED'
  | 'ARCHIVED';

// Seller work comes first, with incoming requests after priced quotes and closed outcomes last.
export const QUEUE_STACK_ORDER: readonly QueueStack[] = [
  'ACCEPTANCE_TO_CONFIRM',
  'CHANGE_REQUESTED',
  'FAILED',
  'GENERATED',
  'QUOTED',
  'RECEIVED',
  'CUSTOMER_WROTE',
  'TO_CLOSE',
  'SENT',
  'COMPLETED',
  'REJECTED',
  'ARCHIVED',
];

// Fresh seller work is counted and ordered by its current wait; stale orders follow it.
export const ACTION_STACKS: ReadonlySet<QueueStack> = new Set([
  'ACCEPTANCE_TO_CONFIRM',
  'CHANGE_REQUESTED',
  'FAILED',
  'GENERATED',
  'QUOTED',
  'CUSTOMER_WROTE',
  'TO_CLOSE',
]);

// The closed outcomes: their stacks start folded away, heading only, at the foot of the column.
export const FOLDED_STACKS: ReadonlySet<QueueStack> = new Set([
  'COMPLETED',
  'REJECTED',
  'ARCHIVED',
]);

export interface QueueStatusGroup {
  stack: QueueStack;
  records: RfqRecord[];
}

export function queueStackOf(
  record: Pick<
    RfqRecord,
    | 'status'
    | 'saleComplete'
    | 'archived'
    | 'acceptanceUnconfirmed'
    | 'customerReply'
    | 'unreadHeldMaterialAt'
  >,
): QueueStack {
  if (record.archived) return 'ARCHIVED';
  if (record.status === 'ACCEPTED' && record.acceptanceUnconfirmed) return 'ACCEPTANCE_TO_CONFIRM';
  if (record.unreadHeldMaterialAt) return 'CUSTOMER_WROTE';
  if (record.status === 'SENT' && record.customerReply) return 'CUSTOMER_WROTE';
  if (record.status !== 'ACCEPTED') return record.status;
  return record.saleComplete ? 'COMPLETED' : 'TO_CLOSE';
}

// Groups keep fresh action waits first and sent offers in their expiry priority.
export function groupQueue(
  records: readonly RfqRecord[],
  now: number | null = null,
): QueueStatusGroup[] {
  const byStack = new Map<QueueStack, RfqRecord[]>();
  for (const record of records) {
    const stack = queueStackOf(record);
    const group = byStack.get(stack);
    if (group) group.push(record);
    else byStack.set(stack, [record]);
  }
  return QUEUE_STACK_ORDER.flatMap((stack) => {
    const group = byStack.get(stack);
    if (!group) return [];
    const records = [...group].sort((a, b) => {
      let priority: number;
      if (ACTION_STACKS.has(stack)) {
        priority = Number(a.stale) - Number(b.stale);
        if (!priority) {
          priority = a.stale
            ? Date.parse(b.lastActivityAt) - Date.parse(a.lastActivityAt)
            : waitStartedAt(a, stack) - waitStartedAt(b, stack);
        }
      } else if (stack === 'SENT') {
        priority = compareSent(a, b, now);
      } else {
        priority = Date.parse(b.createdAt) - Date.parse(a.createdAt);
      }
      return priority || a.id.localeCompare(b.id);
    });
    return [{ stack, records }];
  });
}

// Fresh orders waiting on the seller, which the browser tab counts.
export function actionCount(records: readonly RfqRecord[]): number {
  return records.filter((record) => !record.stale && ACTION_STACKS.has(queueStackOf(record)))
    .length;
}

function waitStartedAt(record: RfqRecord, stack: QueueStack): number {
  if (stack !== 'CUSTOMER_WROTE') return Date.parse(record.waitingSince);
  const heldAt = record.unreadHeldMaterialAt;
  const replyAt = record.customerReply?.createdAt;
  if (heldAt && replyAt) return Math.min(Date.parse(heldAt), Date.parse(replyAt));
  return Date.parse(heldAt ?? replyAt ?? record.waitingSince);
}

function compareSent(a: RfqRecord, b: RfqRecord, now: number | null): number {
  const aExpiry = a.expiresAt ? Date.parse(a.expiresAt) : null;
  const bExpiry = b.expiresAt ? Date.parse(b.expiresAt) : null;
  const aExpired = now !== null && aExpiry !== null && aExpiry <= now;
  const bExpired = now !== null && bExpiry !== null && bExpiry <= now;
  if (aExpired !== bExpired) return Number(aExpired) - Number(bExpired);
  if (aExpired && bExpired) return bExpiry! - aExpiry!;
  if (a.needsFollowup !== b.needsFollowup) return Number(b.needsFollowup) - Number(a.needsFollowup);
  if ((aExpiry === null) !== (bExpiry === null))
    return Number(aExpiry === null) - Number(bExpiry === null);
  return a.needsFollowup && aExpiry !== null && bExpiry !== null
    ? aExpiry - bExpiry
    : Date.parse(b.waitingSince) - Date.parse(a.waitingSince);
}
