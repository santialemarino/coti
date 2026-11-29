'use client';

import { useState } from 'react';
import { GraduationCapIcon } from 'lucide-react';
import { useTranslations } from 'next-intl';
import { toast } from 'sonner';

import { Badge, Callout, Card, CardContent, EmptyState, PendingButton } from '@repo/ui/components';
import {
  approveLearnedSynonym,
  dismissLearnedSynonym,
  type LearnedSynonymResult,
} from '@/app/(protected)/settings/catalog/learned/actions';
import { useApiErrorMessage } from '@/hooks/use-api-error-message';
import type { LearnedSynonym } from '@/lib/api/learned-synonyms';

type Settlement = 'approve' | 'dismiss';

interface LearnedSynonymsProps {
  suggestions: LearnedSynonym[];
}

// The phrases sellers keep correcting to the same product, for the administrator to keep or drop.
export function LearnedSynonyms({ suggestions }: LearnedSynonymsProps) {
  const t = useTranslations('learnedSynonyms');
  const message = useApiErrorMessage('learnedSynonyms');
  const [items, setItems] = useState(suggestions);
  // Each row settles on its own, so several can be in flight at once.
  const [settling, setSettling] = useState<Record<string, Settlement>>({});
  const [error, setError] = useState<string | null>(null);

  async function settle(suggestion: LearnedSynonym, action: Settlement) {
    setError(null);
    setSettling((current) => ({ ...current, [suggestion.id]: action }));
    const run = action === 'approve' ? approveLearnedSynonym : dismissLearnedSynonym;
    const result = await run(suggestion.id).catch(
      (): LearnedSynonymResult => ({ error: 'UNREACHABLE' }),
    );
    setSettling((current) => {
      const next = { ...current };
      delete next[suggestion.id];
      return next;
    });
    // A suggestion settled elsewhere is gone either way, so it leaves the list with the message.
    if (result.ok || result.error === 'NOT_FOUND') {
      setItems((current) => current.filter((item) => item.id !== suggestion.id));
    }
    if (!result.ok) {
      setError(message(result.error));
      return;
    }
    toast.success(
      t(action === 'approve' ? 'approved' : 'dismissed', {
        term: suggestion.term,
        name: suggestion.productName,
      }),
    );
  }

  const empty = (
    <EmptyState icon={GraduationCapIcon} title={t('emptyTitle')} description={t('empty')} />
  );
  if (items.length === 0 && !error) {
    return <Card className="px-6">{empty}</Card>;
  }

  return (
    <Card>
      <CardContent className="flex flex-col gap-y-4">
        {error ? <Callout tone="danger">{error}</Callout> : null}
        {items.length === 0 ? empty : null}
        <ul className="flex flex-col gap-y-3 empty:hidden">
          {items.map((item) => {
            const action = settling[item.id];
            return (
              <li
                key={item.id}
                className="flex flex-col gap-3 rounded-lg border border-border p-4 sm:flex-row sm:items-center sm:justify-between"
              >
                <div className="flex min-w-0 flex-col items-start gap-y-1">
                  <p className="text-paragraph-sm-medium text-foreground wrap-anywhere">
                    «{item.term}»
                  </p>
                  <p className="text-paragraph-sm text-foreground-muted wrap-anywhere">
                    {t('product', { name: item.productName })}
                  </p>
                  <Badge tone="brand" size="sm">
                    {t('support', { count: item.support })}
                  </Badge>
                </div>
                <div className="flex shrink-0 gap-x-2">
                  <PendingButton
                    pending={action === 'approve'}
                    pendingLabel={t('approving')}
                    disabled={action !== undefined}
                    aria-label={t('approveLabel', { term: item.term, name: item.productName })}
                    onClick={() => void settle(item, 'approve')}
                  >
                    {t('approve')}
                  </PendingButton>
                  <PendingButton
                    variant="ghost"
                    pending={action === 'dismiss'}
                    pendingLabel={t('dismissing')}
                    disabled={action !== undefined}
                    aria-label={t('dismissLabel', { term: item.term })}
                    onClick={() => void settle(item, 'dismiss')}
                  >
                    {t('dismiss')}
                  </PendingButton>
                </div>
              </li>
            );
          })}
        </ul>
      </CardContent>
    </Card>
  );
}
