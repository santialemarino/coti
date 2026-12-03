'use client';

import { useTranslations } from 'next-intl';

import type { ClientProfile } from '@/lib/api/client-profiles';
import { useFormatters } from '@/lib/i18n/formatters';

export function ClientActivityList({ activity }: { activity: ClientProfile['activity'] }) {
  const t = useTranslations('clients');
  const fmt = useFormatters();
  const facts = [
    {
      label: t('context.lastPurchase'),
      value: activity.lastAcceptedAt
        ? fmt.dateNumeric(activity.lastAcceptedAt)
        : t('context.noPurchases'),
    },
    { label: t('context.openQuotes'), value: fmt.value(activity.openQuotes) },
    { label: t('profile.purchases'), value: fmt.value(activity.acceptedCount) },
    {
      label: t('context.averageTicket'),
      value:
        activity.averageTicket === null
          ? t('context.unavailable')
          : fmt.currency(activity.averageTicket),
    },
  ];
  return (
    <dl className="grid grid-cols-2 gap-x-6 gap-y-3">
      {facts.map((fact) => (
        <div key={fact.label}>
          <dt className="text-paragraph-xs text-foreground-muted">{fact.label}</dt>
          <dd className="text-paragraph-sm-semibold tabular-nums">{fact.value}</dd>
        </div>
      ))}
    </dl>
  );
}
