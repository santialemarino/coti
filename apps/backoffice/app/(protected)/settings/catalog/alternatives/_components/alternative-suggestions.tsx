'use client';

import { useState, useTransition } from 'react';
import { PackageOpenIcon } from 'lucide-react';
import { useTranslations } from 'next-intl';
import { toast } from 'sonner';

import {
  Badge,
  Callout,
  Card,
  CardContent,
  Checkbox,
  EmptyState,
  PendingButton,
} from '@repo/ui/components';
import {
  approveAlternatives,
  suggestAlternatives,
  type AlternativeSuggestion,
  type AlternativeSuggestionPage,
  type ApprovalResult,
  type SuggestionApproval,
  type SuggestionResult,
  type SuggestionType,
} from '@/app/(protected)/settings/catalog/alternatives/actions';
import { useApiErrorMessage } from '@/hooks/use-api-error-message';
import { useFormatters } from '@/lib/i18n/formatters';

const TYPES: readonly SuggestionType[] = ['ECONOMY', 'PREMIUM'];

function keyOf(productId: string, type: SuggestionType) {
  return `${productId}:${type}`;
}

function slotOf(suggestion: AlternativeSuggestion, type: SuggestionType) {
  return type === 'ECONOMY' ? suggestion.economy : suggestion.premium;
}

interface AlternativeSuggestionsProps {
  branchId: string;
}

// Runs the catalog review a batch at a time and stores the suggestions the administrator keeps.
export function AlternativeSuggestions({ branchId }: AlternativeSuggestionsProps) {
  const t = useTranslations('alternativeSuggestions');
  const message = useApiErrorMessage('alternativeSuggestions');
  const fmt = useFormatters();
  const [page, setPage] = useState<AlternativeSuggestionPage | null>(null);
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [error, setError] = useState<string | null>(null);
  const [skipped, setSkipped] = useState(0);
  // Whether this page's suggestions were all decided here, rather than none being found.
  const [decidedAll, setDecidedAll] = useState(false);
  const [searching, startSearch] = useTransition();
  const [approving, startApprove] = useTransition();

  function search(after?: string) {
    setError(null);
    setSkipped(0);
    setDecidedAll(false);
    startSearch(async () => {
      const result = await suggestAlternatives(branchId, after).catch(
        (): SuggestionResult => ({ error: 'UNREACHABLE' }),
      );
      if (!result.ok) {
        setError(message(result.error));
        return;
      }
      setPage(result.page);
      setSelected(
        new Set(
          result.page.items.flatMap((item) =>
            TYPES.filter((type) => slotOf(item, type)).map((type) => keyOf(item.product.id, type)),
          ),
        ),
      );
    });
  }

  function toggle(key: string, checked: boolean) {
    setSelected((current) => {
      const next = new Set(current);
      if (checked) next.add(key);
      else next.delete(key);
      return next;
    });
  }

  function approve() {
    if (!page) return;
    const approvals: SuggestionApproval[] = page.items.flatMap((item) =>
      TYPES.flatMap((type) => {
        const alternative = slotOf(item, type);
        return alternative && selected.has(keyOf(item.product.id, type))
          ? [{ productId: item.product.id, type, alternativeId: alternative.id }]
          : [];
      }),
    );
    setError(null);
    startApprove(async () => {
      const result = await approveAlternatives(branchId, approvals).catch(
        (): ApprovalResult => ({ error: 'UNREACHABLE' }),
      );
      if (!result.ok) {
        setError(message(result.error));
        return;
      }
      if (result.approved > 0) toast.success(t('approved', { count: result.approved }));
      setSkipped(result.skipped);
      // Stored or skipped, a decided slot leaves the list; the ones left unticked stay to decide.
      const decided = (item: AlternativeSuggestion, type: SuggestionType) =>
        selected.has(keyOf(item.product.id, type)) ? null : slotOf(item, type);
      const items = page.items
        .map((item) => ({
          ...item,
          economy: decided(item, 'ECONOMY'),
          premium: decided(item, 'PREMIUM'),
        }))
        .filter((item) => item.economy || item.premium);
      setPage({ ...page, items });
      setDecidedAll(items.length === 0);
      setSelected(new Set());
    });
  }

  return (
    <Card>
      <CardContent className="flex flex-col gap-y-6">
        {page ? null : (
          <div className="flex flex-col items-start gap-y-3">
            <PendingButton
              pending={searching}
              pendingLabel={t('searching')}
              onClick={() => search()}
            >
              {t('search')}
            </PendingButton>
            <p className="text-paragraph-sm text-foreground-muted">{t('searchHint')}</p>
          </div>
        )}
        {error ? <Callout tone="danger">{error}</Callout> : null}
        {skipped > 0 ? <Callout tone="warning">{t('skipped', { count: skipped })}</Callout> : null}
        {page ? (
          <>
            <p className="text-paragraph-sm text-foreground-muted" role="status">
              {t('reviewed', { count: page.reviewed })} {page.nextAfter ? null : t('done')}
            </p>
            {page.items.length === 0 ? (
              <p className="text-paragraph-sm text-foreground">
                {t(decidedAll ? 'allDecided' : 'empty')}
              </p>
            ) : (
              <ul className="flex flex-col gap-y-3">
                {page.items.map((item) => (
                  <li
                    key={item.product.id}
                    className="flex flex-col gap-y-3 rounded-lg border border-border p-4"
                  >
                    <div className="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-1">
                      <p className="text-paragraph-sm-medium text-foreground wrap-anywhere">
                        {item.product.name}
                      </p>
                      <p className="text-paragraph-sm text-foreground-muted">
                        {fmt.currency(item.product.price, item.product.currency)}
                      </p>
                    </div>
                    <div className="grid gap-3 sm:grid-cols-2">
                      {TYPES.map((type) => {
                        const alternative = slotOf(item, type);
                        const key = keyOf(item.product.id, type);
                        return (
                          <div key={type} className="flex flex-col gap-y-2 rounded-md bg-muted p-3">
                            <Badge tone={type === 'ECONOMY' ? 'success' : 'brand'} size="sm">
                              {t(`type.${type}`)}
                            </Badge>
                            {alternative ? (
                              <label className="flex items-start gap-x-3">
                                <Checkbox
                                  checked={selected.has(key)}
                                  disabled={approving}
                                  onCheckedChange={(checked) => toggle(key, checked === true)}
                                  aria-label={t('select', {
                                    type: t(`typeName.${type}`),
                                    name: alternative.name,
                                    product: item.product.name,
                                  })}
                                />
                                <span className="flex min-w-0 flex-col gap-y-0.5">
                                  <span className="text-paragraph-sm text-foreground wrap-anywhere">
                                    {alternative.name}
                                  </span>
                                  <span className="text-paragraph-xs text-foreground-muted">
                                    {fmt.currency(alternative.price, alternative.currency)}
                                  </span>
                                </span>
                              </label>
                            ) : (
                              <EmptyState icon={PackageOpenIcon} size="inline" title={t('none')} />
                            )}
                          </div>
                        );
                      })}
                    </div>
                  </li>
                ))}
              </ul>
            )}
            <div className="flex flex-wrap items-center gap-3">
              {page.items.length > 0 ? (
                <>
                  <PendingButton
                    pending={approving}
                    pendingLabel={t('approving')}
                    disabled={searching || selected.size === 0}
                    onClick={approve}
                  >
                    {t('approve')}
                  </PendingButton>
                  <p className="text-paragraph-sm text-foreground-muted">
                    {t('selected', { count: selected.size })}
                  </p>
                </>
              ) : null}
              {page.nextAfter ? (
                <PendingButton
                  variant={page.items.length > 0 ? 'outline' : 'default'}
                  pending={searching}
                  pendingLabel={t('searching')}
                  disabled={approving}
                  onClick={() => search(page.nextAfter ?? undefined)}
                >
                  {t('more')}
                </PendingButton>
              ) : null}
            </div>
          </>
        ) : null}
      </CardContent>
    </Card>
  );
}
