'use client';

import { useTranslations } from 'next-intl';

import { Badge, Button, MetaList } from '@repo/ui/components';
import { cn } from '@repo/ui/lib';
import {
  CUSTOMER_REPLY_TONES,
  customerReplyKind,
} from '@/app/(protected)/rfqs/_components/customer-reply';
import { FollowupBadge, followupDue } from '@/app/(protected)/rfqs/_components/followup-badge';
import {
  deliveryState,
  elapsedSince,
  expiryUrgency,
} from '@/app/(protected)/rfqs/_components/queue-urgency';
import { useRfqList } from '@/app/(protected)/rfqs/_components/rfq-list-context';
import { RfqStatusBadge } from '@/app/(protected)/rfqs/_components/rfq-status-badge';
import { saleNextStep, type SaleNextStep } from '@/app/(protected)/rfqs/_components/sale-closure';
import { ROUTES } from '@/config/routes';
import { useNow } from '@/hooks/use-now';
import { usePendingRouter } from '@/hooks/use-pending-router';
import { formatRfqReference, type RfqRecord } from '@/lib/api/rfqs';
import { useFormatters } from '@/lib/i18n/formatters';

const DAY_MS = 24 * 60 * 60 * 1000;

interface RfqQueueCardProps {
  rfq: RfqRecord;
  active: boolean;
  // Set while the card tops a folded stack: how many orders the stack holds. A press then unfolds it.
  stackCount?: number;
  // The card peeks from behind the top of a stack, so it offers nothing of its own.
  behind?: boolean;
  onExpand: () => void;
  onClosingStep: (record: RfqRecord, step: SaleNextStep) => void;
}

/*
 * One order in the queue column: enough to pick the next one without leaving the one in hand. The
 * group heading already names the status, so the card only carries the ingestion spinner, which is
 * live news rather than a repeat of it, and what a reply seems to say. An accepted sale still open
 * also offers its next step.
 */
export function RfqQueueCard({
  rfq,
  active,
  stackCount,
  behind = false,
  onExpand,
  onClosingStep,
}: RfqQueueCardProps) {
  const router = usePendingRouter();
  const fmt = useFormatters();
  const t = useTranslations('rfqs');
  const { invoicingEnabled } = useRfqList();

  const reference = formatRfqReference(rfq.quoteNumber) ?? t('list.numberPending');
  const stacked = stackCount !== undefined;
  const step = behind ? null : saleNextStep(rfq, invoicingEnabled);
  // The stack says the customer wrote; the card says what they seem to want.
  const reply =
    rfq.status === 'SENT' && rfq.customerReply ? customerReplyKind(rfq.customerReply) : null;
  // Null on the server: what the time decides renders in the browser only, in the seller's day.
  const now = useNow();
  const heldAge =
    rfq.unreadHeldMaterialAt && now !== null ? elapsedSince(rfq.unreadHeldMaterialAt, now) : null;
  const age = now === null ? null : elapsedSince(rfq.createdAt, now);
  const inactiveDays =
    now === null ? null : Math.max(0, Math.floor((now - Date.parse(rfq.lastActivityAt)) / DAY_MS));
  const sent = rfq.status === 'SENT' && !behind && now !== null;
  const seen = sent && rfq.viewedAt && now !== null ? elapsedSince(rfq.viewedAt, now) : null;
  const expiry = sent && now !== null ? expiryUrgency(rfq.expiresAt ?? null, now) : null;
  const followup = followupDue(rfq.needsFollowup, rfq.status, Boolean(rfq.archived));
  // A chased quote says whether the customer read it or never got it.
  const delivery = sent && followup ? deliveryState(rfq.lastDeliveryStatus ?? null) : null;

  /*
   * The step is a sibling laid over the card's own button, never inside it: a button cannot hold
   * another, and the rest of the card has to stay one target that opens the order. The card keeps
   * an empty row of the step's height so the step never sits on the card's content.
   */
  return (
    <div className="relative size-full">
      {/*
       * The selected order is a brand-tinted fill with the reference in the accent ink, so selection
       * differs from a hovered card by hue as well as by weight; hover alone is neutral.
       */}
      <button
        type="button"
        aria-current={active ? 'page' : undefined}
        onClick={stacked ? onExpand : () => router.push(ROUTES.rfqsDetail(rfq.id))}
        className={cn(
          'flex size-full flex-col px-3 py-2.5 gap-y-1.5 border rounded-lg shadow-e1 text-left outline-none',
          'transition-[color,background-color,border-color,box-shadow] duration-150 ease-out-soft',
          'focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/45',
          active
            ? 'bg-accent-strong border-accent-strong active:bg-accent-stronger'
            : 'bg-background border-border hover:bg-surface-hover active:bg-surface-active',
        )}
      >
        {/* MetaList, not a hand-typed dash: a counter order has no client to put after it. The client
            is wrapped only when there is one, or the separator would survive an empty wrapper. */}
        <MetaList
          singleLine
          className={cn(
            'text-paragraph-sm-medium',
            active ? 'text-accent-foreground' : 'text-foreground',
          )}
          items={[
            reference,
            rfq.client ? (
              <span key="client" title={rfq.client}>
                {rfq.client}
              </span>
            ) : null,
          ]}
        />
        {rfq.stale ? (
          <span
            className={cn(
              'text-paragraph-xs',
              active ? 'text-accent-foreground' : 'text-foreground-subtle',
            )}
          >
            {inactiveDays === null ? '\u00a0' : t('list.stale', { days: inactiveDays })}
          </span>
        ) : null}
        <span className="flex flex-wrap items-center gap-x-2 gap-y-1 empty:hidden">
          {rfq.processing || rfq.status === 'RECEIVED' ? (
            <RfqStatusBadge status={rfq.status} processing={rfq.processing} size="sm" />
          ) : null}
          {followup ? <FollowupBadge flaggedAt={rfq.followupFlaggedAt} size="sm" /> : null}
          {delivery ? (
            <Badge tone={delivery === 'notDelivered' ? 'danger' : 'neutral'} size="sm">
              {t(`list.delivery.${delivery}`)}
            </Badge>
          ) : null}
          {seen && delivery !== 'read' ? (
            <Badge tone="brand" size="sm">
              {t('list.seen', { when: t(`list.age.${seen.unit}`, { count: seen.count }) })}
            </Badge>
          ) : null}
          {expiry ? (
            <Badge tone={expiry === 'expired' ? 'danger' : 'warning'} size="sm">
              {t(`list.expiry.${expiry}`)}
            </Badge>
          ) : null}
          {reply ? (
            <Badge tone={CUSTOMER_REPLY_TONES[reply]} size="sm">
              {t(`list.reply.${reply}`)}
            </Badge>
          ) : null}
          {rfq.unreadHeldMaterialAt ? (
            <Badge tone="brand" size="sm">
              {t('list.groups.stacks.CUSTOMER_WROTE')}
              {heldAge ? ' · ' + t('list.age.' + heldAge.unit, { count: heldAge.count }) : null}
            </Badge>
          ) : null}
          {rfq.reviewCount > 0 ? (
            <Badge tone="warning" size="sm">
              {t('list.toReview', { count: rfq.reviewCount })}
            </Badge>
          ) : null}
        </span>
        <span className="flex items-center gap-x-2">
          <span
            title={fmt.timestamp(rfq.createdAt)}
            className="whitespace-nowrap text-paragraph-mini text-foreground-muted tabular-nums"
          >
            {age ? t(`list.age.${age.unit}`, { count: age.count }) : fmt.dateNumeric(rfq.createdAt)}
          </span>
          {rfq.total ? (
            <span className="whitespace-nowrap text-paragraph-mini text-foreground-muted tabular-nums">
              {fmt.currency(rfq.total)}
            </span>
          ) : null}
        </span>
        {step ? <span aria-hidden="true" className="h-8 shrink-0" /> : null}
        {stacked && rfq.status !== 'RECEIVED' ? (
          <span className="sr-only">{t('list.groups.stackHint', { count: stackCount })}</span>
        ) : null}
      </button>
      {step ? (
        <Button
          variant="outline"
          size="sm"
          aria-label={t('list.closing.labelled', {
            action: t(`list.closing.${step}`),
            id: reference,
          })}
          onClick={() => onClosingStep(rfq, step)}
          className="absolute bottom-2.5 left-3"
        >
          {t(`list.closing.${step}`)}
        </Button>
      ) : null}
    </div>
  );
}
