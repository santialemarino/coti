'use client';

import Link from 'next/link';
import { ClipboardListIcon, LinkIcon, MailIcon, MessageCircleIcon } from 'lucide-react';
import { useTranslations } from 'next-intl';

import { InlineLink, MetaList } from '@repo/ui/components';
import { cn } from '@repo/ui/lib';
import { FollowupBadge, followupDue } from '@/app/(protected)/rfqs/_components/followup-badge';
import { elapsedSince, expiryUrgency } from '@/app/(protected)/rfqs/_components/queue-urgency';
import { hasQuoteTotal, RfqStatusBadge } from '@/app/(protected)/rfqs/_components/rfq-status-badge';
import { BackLink } from '@/components/back-link';
import { ROUTES } from '@/config/routes';
import { useNow } from '@/hooks/use-now';
import type { RfqChannel, RfqDetailResponse } from '@/lib/api/rfqs';
import { formatRfqReference, normalizeRfqStatus } from '@/lib/api/rfqs';
import { useFormatters } from '@/lib/i18n/formatters';

const CHANNEL_ICON: Record<RfqChannel, typeof MailIcon> = {
  whatsapp: MessageCircleIcon,
  email: MailIcon,
  webapp: LinkIcon,
  manual_entry: ClipboardListIcon,
};

interface RfqSummaryProps {
  detail: RfqDetailResponse;
  multiBranch?: boolean;
  itemCount: number;
  reviewCount: number;
  actions?: React.ReactNode;
}

function SummaryFact({
  label,
  title,
  className,
  children,
}: {
  label: string;
  title?: string;
  className?: string;
  children: React.ReactNode;
}) {
  return (
    <div className={cn('min-w-0 flex flex-col gap-y-0.5', className)}>
      <dt className="text-paragraph-xs text-foreground-muted">{label}</dt>
      <dd className="text-paragraph-sm tabular-nums" title={title}>
        {children}
      </dd>
    </div>
  );
}

export function RfqSummary({
  detail,
  multiBranch = false,
  itemCount,
  reviewCount,
  actions,
}: RfqSummaryProps) {
  const fmt = useFormatters();
  const t = useTranslations('rfqs');
  const now = useNow();
  const { rfq, quote, version } = detail;
  const status = normalizeRfqStatus(rfq.status);
  const archived = rfq.archived_at != null;
  const channel = rfq.channel as RfqChannel;
  const ChannelIcon = CHANNEL_ICON[channel] ?? ClipboardListIcon;
  const contact =
    detail.inbound_whatsapp_phone ?? detail.inbound_email ?? detail.publicRequest?.phone;
  const client =
    rfq.client ?? detail.publicRequest?.name ?? contact ?? t('detail.summary.noClient');
  const showTotal = version && hasQuoteTotal(status);
  const sentAt = detail.deliveries?.find(
    (delivery) => delivery.purpose !== 'FOLLOWUP' && delivery.sent_at,
  )?.sent_at;
  const expiresAt = status === 'SENT' || status === 'CHANGE_REQUESTED' ? quote?.expires_at : null;
  const expiry = now === null ? null : expiryUrgency(expiresAt ?? null, now);
  const latestStatus = [...(detail.quote_status_history ?? [])]
    .reverse()
    .find((change) => change.new_status === status)?.changed_at;
  const time =
    status === 'SENT'
      ? sentAt
      : status === 'ACCEPTED' && rfq.sale_complete && rfq.paid_at
        ? rfq.paid_at
        : status === 'ACCEPTED' || status === 'REJECTED' || status === 'CHANGE_REQUESTED'
          ? latestStatus
          : rfq.created_at;
  const timeLabel =
    status === 'SENT'
      ? 'sent'
      : status === 'CHANGE_REQUESTED'
        ? 'changed'
        : status === 'REJECTED'
          ? 'rejected'
          : status === 'ACCEPTED'
            ? rfq.sale_complete && rfq.paid_at
              ? 'paid'
              : 'accepted'
            : 'arrived';

  function ageOf(iso: string) {
    if (now === null) return fmt.date(iso);
    const { unit, count } = elapsedSince(iso, now);
    return t('list.age.' + unit, { count });
  }

  return (
    <header className="flex flex-col gap-y-3">
      <div className="lg:hidden">
        <BackLink href={ROUTES.home} label={t('detail.backToList')} />
      </div>
      <div className="flex items-start justify-between gap-x-3">
        <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-2">
          <h2 className="text-heading-3 text-foreground max-lg:text-heading-2">
            {formatRfqReference(rfq.quote_number) ?? t('list.numberPending')}
          </h2>
          <RfqStatusBadge status={status} archived={archived} />
          {followupDue(rfq.needs_followup, status, archived) ? (
            <FollowupBadge flaggedAt={rfq.followup_flagged_at} />
          ) : null}
        </div>
        {actions}
      </div>
      <MetaList
        singleLine={false}
        items={[
          <span key="client" className="text-paragraph-sm-medium text-foreground">
            {quote?.client_id ? (
              <InlineLink asChild tone="muted">
                <Link href={ROUTES.clientDetail(quote.client_id)}>{client}</Link>
              </InlineLink>
            ) : (
              client
            )}
          </span>,
          <span key="channel" className="inline-flex items-center gap-x-1">
            <ChannelIcon aria-hidden="true" className="size-3.5" />
            {t('channels.' + channel)}
          </span>,
          contact && contact !== client ? contact : null,
        ]}
      />
      <dl className="grid grid-cols-2 gap-x-4 gap-y-2 sm:flex sm:flex-wrap sm:gap-x-6">
        {showTotal ? (
          <SummaryFact label={t('detail.summary.total')}>
            <span className="text-paragraph-sm-semibold">{fmt.currency(version.total)}</span>
          </SummaryFact>
        ) : status === 'GENERATED' ? (
          <SummaryFact label={t('detail.summary.materials')}>
            {t('detail.summary.lines', { count: itemCount, review: reviewCount })}
          </SummaryFact>
        ) : null}
        {version && version.version_number > 1 ? (
          <SummaryFact label={t('detail.summary.version')}>v{version.version_number}</SummaryFact>
        ) : null}
        {expiresAt ? (
          <SummaryFact label={t('detail.summary.validity')} title={fmt.timestamp(expiresAt)}>
            <span
              className={cn(
                expiry === 'expired' && 'text-danger-foreground',
                (expiry === 'today' || expiry === 'tomorrow') && 'text-warning-foreground',
              )}
            >
              {t('detail.summary.expiry.' + (expiry ?? 'date'), { date: fmt.date(expiresAt) })}
            </span>
          </SummaryFact>
        ) : null}
        {time ? (
          <SummaryFact label={t('detail.summary.time.' + timeLabel)} title={fmt.timestamp(time)}>
            {timeLabel === 'paid' || timeLabel === 'accepted' || timeLabel === 'rejected'
              ? fmt.date(time)
              : ageOf(time)}
          </SummaryFact>
        ) : null}
        {status === 'SENT' ? (
          <SummaryFact
            label={t('detail.summary.opened')}
            title={rfq.viewed_at ? fmt.timestamp(rfq.viewed_at) : undefined}
          >
            {rfq.viewed_at ? ageOf(rfq.viewed_at) : t('detail.summary.unopened')}
          </SummaryFact>
        ) : null}
        {multiBranch ? (
          <SummaryFact label={t('detail.summary.branch')}>{rfq.branch}</SummaryFact>
        ) : null}
        <SummaryFact label={t('detail.summary.seller')}>
          {rfq.seller || t('list.unassigned')}
        </SummaryFact>
      </dl>
    </header>
  );
}
