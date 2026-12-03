'use client';

import { useTransition } from 'react';
import { useTranslations } from 'next-intl';
import { toast } from 'sonner';

import { Button, Callout, PendingButton } from '@repo/ui/components';
import { useRfqList } from '@/app/(protected)/rfqs/_components/rfq-list-context';
import { useApiErrorMessage } from '@/hooks/use-api-error-message';
import { useNow } from '@/hooks/use-now';
import { errorCodeOf } from '@/lib/api/errors';
import type { QuoteItemResponse } from '@/lib/api/rfqs';
import { assignRfqSeller } from '@/lib/api/rfqs-client';
import { RFQ_READING_SLOW_MINUTES } from '@/lib/config';

export function SlowReadingNotice({
  createdAt,
  onCreate,
}: {
  createdAt: string;
  onCreate: () => void;
}) {
  const now = useNow();
  const t = useTranslations('rfqs.detail.workAids');
  if (now === null || !(now - Date.parse(createdAt) >= RFQ_READING_SLOW_MINUTES * 60_000))
    return null;

  return (
    <Callout
      tone="warning"
      title={t('slow.title')}
      action={
        <Button type="button" size="sm" variant="outline" onClick={onCreate}>
          {t('slow.manual')}
        </Button>
      }
    >
      {t('slow.description')}
    </Callout>
  );
}

export function QuoteLineIssues({ items }: { items: QuoteItemResponse[] }) {
  const t = useTranslations('rfqs.detail.workAids');
  const issues = [
    { kind: 'ambiguous', lines: items.filter((item) => item.match_status === 'AMBIGUOUS') },
    { kind: 'unmatched', lines: items.filter((item) => item.match_status === 'NO_MATCH') },
    { kind: 'quantity', lines: items.filter((item) => Number(item.quantity) <= 0) },
  ] as const;
  const present = issues.filter((issue) => issue.lines.length > 0);
  if (present.length === 0) return null;

  return (
    <Callout tone="warning" title={t('lines.title')}>
      <ul className="flex flex-col items-start gap-y-1">
        {present.map(({ kind, lines }) => {
          const id = 'quote-line-' + lines[0]!.id;
          return (
            <li key={kind}>
              <a
                className="rounded-sm underline underline-offset-2 outline-none focus-visible:ring-2 focus-visible:ring-ring/45"
                href={'#' + id}
                onClick={(event) => {
                  const row = document.getElementById(id);
                  if (!row) return;
                  event.preventDefault();
                  row.scrollIntoView({ block: 'center' });
                  const input = row.querySelector<HTMLElement>(
                    kind === 'quantity' ? '[data-line-quantity]' : '[data-line-product]',
                  );
                  (input ?? row).focus({ preventScroll: true });
                }}
              >
                {t('lines.' + kind, { count: lines.length })}
              </a>
            </li>
          );
        })}
      </ul>
    </Callout>
  );
}

export function TakeOrderButton({
  id,
  branchId,
  reference,
  onChanged,
}: {
  id: string;
  branchId: string;
  reference: string;
  onChanged: () => Promise<void>;
}) {
  const t = useTranslations('rfqs');
  const errorMessage = useApiErrorMessage('rfqs.detail.items');
  const { userId, userName, updateRecord } = useRfqList();
  const [pending, start] = useTransition();

  return (
    <PendingButton
      type="button"
      variant="outline"
      size="sm"
      pending={pending}
      pendingLabel={t('detail.workAids.taking')}
      onClick={() =>
        start(async () => {
          try {
            await assignRfqSeller(id, branchId);
            updateRecord(id, { sellerId: userId, seller: userName });
            toast.success(t('list.toast.assigned', { id: reference, name: userName }));
            await onChanged();
          } catch (error) {
            toast.error(errorMessage(errorCodeOf(error)));
            await onChanged();
          }
        })
      }
    >
      {t('detail.workAids.take')}
    </PendingButton>
  );
}
