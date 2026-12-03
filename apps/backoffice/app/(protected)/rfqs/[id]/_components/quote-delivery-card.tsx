'use client';

import { useTranslations } from 'next-intl';
import { toast } from 'sonner';

import {
  Card,
  CardContent,
  CardDescription,
  CardFooter,
  CardHeader,
  CardTitle,
  CopyButton,
} from '@repo/ui/components';
import { useRfqList } from '@/app/(protected)/rfqs/_components/rfq-list-context';
import { RfqStatusBadge } from '@/app/(protected)/rfqs/_components/rfq-status-badge';
import { SetupNotice } from '@/components/setup-notice';
import { useNow } from '@/hooks/use-now';
import type { RfqDetailResponse } from '@/lib/api/rfqs';
import { formatRfqReference, normalizeRfqStatus } from '@/lib/api/rfqs';
import { QuoteLifecycleActions } from './quote-lifecycle-actions';
import { SendQuoteDialog } from './send-quote-dialog';

// The public endpoint only resolves tokens in these states, so any other state would hand the seller
// a link the customer cannot open.
const LIVE_TRACKING_STATUSES = new Set(['SENT', 'DELIVERED', 'VIEWED']);

interface QuoteDeliveryCardProps {
  detail: RfqDetailResponse;
  onSent: () => Promise<void>;
  /* Whether the order's branch has no mailbox for a customer's reply to reach. */
  branchMissesEmail?: boolean;
  showSummary?: boolean;
}

// The statuses whose current version is the one the customer received.
const SENT_VERSION_STATUSES: ReadonlySet<string> = new Set(['SENT', 'ACCEPTED', 'REJECTED']);

/*
 * The quotation itself, as a thing the seller can act on: its reference, its version and status,
 * and the link the customer actually received. The link is the last one the public app will serve —
 * a FAILED or PENDING attempt never reached the client, and a re-send mints a token of its own.
 */
export function QuoteDeliveryCard({
  detail,
  onSent,
  branchMissesEmail = false,
  showSummary = true,
}: QuoteDeliveryCardProps) {
  const t = useTranslations('rfqs.detail.quoteCard');
  const { isAdmin } = useRfqList();
  const now = useNow();

  const quote = detail.quote;
  const version = detail.version;
  if (quote === null || version === null) return null;

  const canAct = quote.archived_at === null;
  const canSendQuote = canAct && quote.current_status === 'QUOTED';
  const expiredSent =
    quote.current_status === 'SENT' &&
    now !== null &&
    !!quote.expires_at &&
    Date.parse(quote.expires_at) <= now;

  /*
   * The API orders deliveries newest-first, so the first live one is the link the client holds. It is
   * offered only while the order is live and its current version is the one sent: past the offer's
   * expiry the page only says it expired, an archived order has nothing left to send or answer, and
   * a version still being worked on is not what that link shows.
   */
  const liveDelivery =
    canAct && SENT_VERSION_STATUSES.has(quote.current_status)
      ? (detail.deliveries ?? []).find(
          (delivery) =>
            delivery.purpose !== 'FOLLOWUP' &&
            LIVE_TRACKING_STATUSES.has(delivery.tracking_status) &&
            delivery.public_url &&
            !(now !== null && delivery.expires_at && Date.parse(delivery.expires_at) <= now),
        )
      : undefined;

  const lifecycleVisible =
    canAct &&
    (quote.current_status === 'SENT' ||
      quote.current_status === 'ACCEPTED' ||
      quote.current_status === 'REJECTED');
  if (!showSummary && !liveDelivery && !lifecycleVisible && !(canSendQuote && branchMissesEmail))
    return null;

  return (
    <Card>
      {showSummary ? (
        <CardHeader>
          <div className="flex items-start justify-between gap-x-4">
            <div className="flex min-w-0 flex-col gap-y-1">
              <CardTitle>
                {t('title', {
                  reference: formatRfqReference(detail.rfq.quote_number) ?? t('numberPending'),
                })}
              </CardTitle>
              <CardDescription>{t('version', { version: version.version_number })}</CardDescription>
            </div>
            <RfqStatusBadge status={normalizeRfqStatus(quote.current_status)} size="sm" />
          </div>
        </CardHeader>
      ) : null}
      {canSendQuote && branchMissesEmail ? (
        <CardContent>
          <SetupNotice issue="BRANCH_EMAIL" isAdmin={isAdmin} />
        </CardContent>
      ) : null}
      <CardFooter className="flex flex-wrap items-center justify-between gap-2">
        {liveDelivery && !expiredSent ? (
          <div className="flex flex-wrap items-center gap-2">
            <CopyButton
              value={liveDelivery.public_url}
              labels={{ copy: t('copyLink'), copied: t('copiedLink') }}
              onCopyError={() => toast.error(t('copyFailed'))}
            />
            {canAct && quote.current_status === 'SENT' ? (
              <>
                <SendQuoteDialog
                  detail={detail}
                  branchId={detail.rfq.branch_id}
                  onSent={onSent}
                  branchMissesEmail={branchMissesEmail}
                  mode="OTHER_MEDIUM"
                />
                <SendQuoteDialog
                  detail={detail}
                  branchId={detail.rfq.branch_id}
                  onSent={onSent}
                  branchMissesEmail={branchMissesEmail}
                  mode="RESEND"
                />
              </>
            ) : null}
          </div>
        ) : showSummary || expiredSent ? (
          <p className="text-paragraph-sm text-foreground-muted">
            {t(expiredSent ? 'expired' : 'unavailable')}
          </p>
        ) : null}
        {canAct ? (
          <div className="ml-auto flex flex-wrap items-center gap-2">
            <QuoteLifecycleActions
              revision={detail.revision ?? detail.rfq.revision}
              quoteId={quote.id}
              branchId={detail.rfq.branch_id}
              status={quote.current_status}
              expiredSent={expiredSent}
              onChanged={onSent}
            />
          </div>
        ) : null}
      </CardFooter>
    </Card>
  );
}
