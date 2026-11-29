'use client';

import { useState, useTransition } from 'react';
import { useTranslations } from 'next-intl';
import { toast } from 'sonner';

import { Badge, Callout, Card, CardContent, PendingButton } from '@repo/ui/components';
import {
  approveLearnedSynonym,
  dismissLearnedSynonym,
  type LearnedSynonymResult,
} from '@/app/(protected)/settings/catalog/learned/actions';
import { useApiErrorMessage } from '@/hooks/use-api-error-message';
import type { LearnedSynonym } from '@/lib/api/learned-synonyms';

type Settling = { id: string; action: 'approve' | 'dismiss' } | null;

interface LearnedSynonymsProps {
  suggestions: LearnedSynonym[];
}

// The phrases sellers keep correcting to the same product, for the administrator to keep or drop.
export function LearnedSynonyms({ suggestions }: LearnedSynonymsProps) {
  const t = useTranslations('learnedSynonyms');
  const message = useApiErrorMessage('learnedSynonyms');
  const [items, setItems] = useState(suggestions);
  const [settling, setSettling] = useState<Settling>(null);
  const [error, setError] = useState<string | null>(null);
  const [, startSettle] = useTransition();

  function settle(suggestion: LearnedSynonym, action: 'approve' | 'dismiss') {
    setError(null);
    setSettling({ id: suggestion.id, action });
    startSettle(async () => {
      const run = action === 'approve' ? approveLearnedSynonym : dismissLearnedSynonym;
      const result = await run(suggestion.id).catch(
        (): LearnedSynonymResult => ({ error: 'UNREACHABLE' }),
      );
      setSettling(null);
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
      setItems((current) => current.filter((item) => item.id !== suggestion.id));
    });
  }

  return (
    <Card>
      <CardContent className="flex flex-col gap-y-4">
        {error ? <Callout tone="danger">{error}</Callout> : null}
        {items.length === 0 ? (
          <p className="text-paragraph-sm text-foreground-muted">{t('empty')}</p>
        ) : (
          <ul className="flex flex-col gap-y-3">
            {items.map((item) => {
              const busy = settling?.id === item.id;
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
                      pending={busy && settling?.action === 'approve'}
                      pendingLabel={t('approving')}
                      disabled={busy}
                      aria-label={t('approveLabel', { term: item.term, name: item.productName })}
                      onClick={() => settle(item, 'approve')}
                    >
                      {t('approve')}
                    </PendingButton>
                    <PendingButton
                      variant="ghost"
                      pending={busy && settling?.action === 'dismiss'}
                      pendingLabel={t('dismissing')}
                      disabled={busy}
                      aria-label={t('dismissLabel', { term: item.term })}
                      onClick={() => settle(item, 'dismiss')}
                    >
                      {t('dismiss')}
                    </PendingButton>
                  </div>
                </li>
              );
            })}
          </ul>
        )}
      </CardContent>
    </Card>
  );
}
