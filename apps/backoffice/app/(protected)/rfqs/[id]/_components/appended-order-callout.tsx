'use client';

import { useTranslations } from 'next-intl';

import { Callout, PendingButton } from '@repo/ui/components';

interface AppendedOrderCalloutProps {
  splitting: boolean;
  onSplit: () => void;
}

// A later WhatsApp message joined this drafted order; the seller can move its lines to an order of its own.
export function AppendedOrderCallout({ splitting, onSplit }: AppendedOrderCalloutProps) {
  const t = useTranslations('rfqs.detail.callouts.appendedOrder');

  return (
    <Callout
      tone="info"
      title={t('title')}
      action={
        <PendingButton
          type="button"
          variant="outline"
          size="sm"
          onClick={onSplit}
          pending={splitting}
          pendingLabel={t('splitting')}
        >
          {t('split')}
        </PendingButton>
      }
    >
      {t('description')}
    </Callout>
  );
}
