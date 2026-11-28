'use client';

import { useState } from 'react';
import { useTranslations } from 'next-intl';
import { toast } from 'sonner';

import { Callout, PendingButton } from '@repo/ui/components';
import { SendQuoteDialog } from '@/app/(protected)/rfqs/[id]/_components/send-quote-dialog';
import { useApiErrorMessage } from '@/hooks/use-api-error-message';
import { errorCodeOf } from '@/lib/api/errors';
import type { RfqDetailResponse } from '@/lib/api/rfqs';
import { markClientContacted } from '@/lib/api/rfqs-client';
import { useFormatters } from '@/lib/i18n/formatters';

interface FollowupCalloutProps {
  quoteId: string | null;
  branchId: string;
  origin: 'customer' | 'seller';
  quietSince: string | null;
  detail?: RfqDetailResponse;
  onSent?: () => Promise<void>;
}
export function FollowupCallout({
  quoteId,
  branchId,
  origin,
  quietSince,
  detail,
  onSent,
}: FollowupCalloutProps) {
  const t = useTranslations('rfqs.detail.callouts.followup');
  const fmt = useFormatters();
  const message = useApiErrorMessage('rfqs.detail.callouts.followup');
  const [marking, setMarking] = useState(false);

  // The seller already wrote outside Coti: the flag clears and the wait starts again.
  async function handleContacted() {
    if (!quoteId) return;
    setMarking(true);
    try {
      await markClientContacted(quoteId, branchId);
      toast.success(t('contacted.done'));
      await onSent?.();
    } catch (error) {
      toast.error(message(errorCodeOf(error)));
    } finally {
      setMarking(false);
    }
  }

  return (
    <Callout
      tone="followup"
      title={t('title')}
      action={
        origin === 'customer' && quoteId && detail && onSent ? (
          <div className="flex flex-wrap items-center gap-2">
            <PendingButton
              type="button"
              variant="outline"
              size="sm"
              onClick={() => void handleContacted()}
              pending={marking}
              pendingLabel={t('contacted.pending')}
            >
              {t('contacted.button')}
            </PendingButton>
            <SendQuoteDialog detail={detail} branchId={branchId} onSent={onSent} mode="FOLLOWUP" />
          </div>
        ) : null
      }
    >
      {quietSince ? t(origin, { date: fmt.date(quietSince) }) : t(origin + 'Undated')}
    </Callout>
  );
}
