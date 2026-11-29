'use client';

import { useTranslations } from 'next-intl';

import { cn } from '@repo/ui/lib';
import type { ChannelHealth } from '@/lib/api/branch-channels';
import { useFormatters } from '@/lib/i18n/formatters';

interface ChannelHealthSignalsProps {
  health: ChannelHealth;
}

// The last message a channel received and the quote sends through it that failed recently.
export function ChannelHealthSignals({ health }: ChannelHealthSignalsProps) {
  const t = useTranslations('branchChannels.health');
  const fmt = useFormatters();
  const failed = health.recentFailedSends > 0;

  return (
    <ul className="flex flex-col gap-y-1">
      <li className="text-paragraph-sm text-foreground-muted">
        {health.lastInboundAt
          ? t('lastInbound', { when: fmt.timestamp(health.lastInboundAt) })
          : t('noInbound')}
      </li>
      <li
        className={cn(
          'text-paragraph-sm',
          failed ? 'text-danger-foreground' : 'text-foreground-muted',
        )}
      >
        {failed
          ? t('failedSends', {
              count: health.recentFailedSends,
              days: health.recentFailedSendsDays,
            })
          : t('noFailedSends', { days: health.recentFailedSendsDays })}
      </li>
    </ul>
  );
}
