'use client';

import { useRef, useState } from 'react';
import {
  CheckCircle2Icon,
  PencilLineIcon,
  RotateCcwIcon,
  SendIcon,
  XCircleIcon,
} from 'lucide-react';
import { useTranslations } from 'next-intl';
import { toast } from 'sonner';

import {
  Button,
  ConfirmDialog,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Spinner,
} from '@repo/ui/components';
import { useApiErrorMessage } from '@/hooks/use-api-error-message';
import { errorCodeOf } from '@/lib/api/errors';
import type { QuoteReactivationMode } from '@/lib/api/rfqs';
import { reactivateQuote, transitionQuote } from '@/lib/api/rfqs-client';

type ClosureStatus = 'ACCEPTED' | 'REJECTED';

interface QuoteLifecycleActionsProps {
  quoteId: string;
  branchId: string;
  status: string;
  revision?: number;
  expiredSent?: boolean;
  onChanged: () => Promise<void>;
}

export function QuoteLifecycleActions({
  quoteId,
  branchId,
  status,
  revision,
  expiredSent = false,
  onChanged,
}: QuoteLifecycleActionsProps) {
  const t = useTranslations('rfqs.detail.lifecycle');
  const tCommon = useTranslations('common');
  const errorMessage = useApiErrorMessage('rfqs.detail.lifecycle.errors');
  const reviewedRevision = useRef<number | undefined>(undefined);
  const [closure, setClosure] = useState<ClosureStatus | null>(null);
  const [closing, setClosing] = useState(false);
  const [reactivateOpen, setReactivateOpen] = useState(false);
  const [reactivating, setReactivating] = useState<QuoteReactivationMode | null>(null);

  const canClose = status === 'SENT';
  const canReactivate = status === 'ACCEPTED' || status === 'REJECTED';
  const closureKey = closure === 'ACCEPTED' ? 'accept' : 'reject';

  function openClosure(next: ClosureStatus) {
    reviewedRevision.current = revision;
    setClosure(next);
  }

  function openReactivation() {
    reviewedRevision.current = revision;
    setReactivateOpen(true);
  }

  async function handleClosure() {
    if (!closure) return;
    setClosing(true);
    try {
      await transitionQuote(quoteId, branchId, closure, reviewedRevision.current);
      toast.success(t(`${closureKey}.success`));
      setClosure(null);
      await onChanged();
    } catch (error) {
      const code = errorCodeOf(error);
      toast.error(errorMessage(code));
      if (code === 'ORDER_CHANGED') {
        setClosure(null);
        await onChanged();
      }
    } finally {
      setClosing(false);
    }
  }

  async function handleReactivate(mode: QuoteReactivationMode) {
    setReactivating(mode);
    try {
      await reactivateQuote(quoteId, branchId, mode, reviewedRevision.current);
      toast.success(t(`reactivate.${mode === 'RESEND' ? 'resend' : 'edit'}.success`));
      setReactivateOpen(false);
      await onChanged();
    } catch (error) {
      const code = errorCodeOf(error);
      toast.error(errorMessage(code));
      if (code === 'ORDER_CHANGED') {
        setReactivateOpen(false);
        await onChanged();
      }
    } finally {
      setReactivating(null);
    }
  }

  // The dialogs stay mounted whatever the status: a transition that retires the trigger must not
  // cut the dialog that caused it off mid-exit.
  return (
    <>
      {expiredSent ? (
        <Button type="button" onClick={openReactivation}>
          <RotateCcwIcon />
          {t('reactivate.expired.button')}
        </Button>
      ) : null}
      {canClose ? (
        <div className="flex flex-wrap justify-end gap-2">
          <Button type="button" variant="outline" onClick={() => openClosure('REJECTED')}>
            <XCircleIcon />
            {t('reject.button')}
          </Button>
          <Button type="button" onClick={() => openClosure('ACCEPTED')}>
            <CheckCircle2Icon />
            {t('accept.button')}
          </Button>
        </div>
      ) : canReactivate ? (
        <Button type="button" variant="outline" onClick={openReactivation}>
          <RotateCcwIcon />
          {t('reactivate.button')}
        </Button>
      ) : null}

      <ConfirmDialog
        open={closure !== null}
        onOpenChange={(open) => !open && !closing && setClosure(null)}
        entity={closure}
        pending={closing}
        title={t(`${closureKey}.title`)}
        description={() => t(`${closureKey}.description`)}
        onConfirm={handleClosure}
        tone={closure === 'REJECTED' ? 'danger' : 'default'}
        labels={{
          confirm: t(`${closureKey}.confirm`),
          pending: t(`${closureKey}.pending`),
          cancel: tCommon('actions.cancel'),
        }}
      />

      <ConfirmDialog
        open={reactivateOpen && expiredSent}
        onOpenChange={(open) => !open && !reactivating && setReactivateOpen(false)}
        entity={quoteId}
        pending={reactivating !== null}
        title={t('reactivate.expired.button')}
        description={() => t('reactivate.expired.description')}
        onConfirm={() => handleReactivate('EDIT')}
        tone="default"
        labels={{
          confirm: t('reactivate.expired.confirm'),
          pending: t('reactivate.expired.pending'),
          cancel: tCommon('actions.cancel'),
        }}
      />

      <Dialog
        open={reactivateOpen && !expiredSent}
        onOpenChange={(open) => !reactivating && setReactivateOpen(open)}
      >
        <DialogContent className="sm:max-w-lg" closeOnClickOutside={!reactivating}>
          <DialogHeader>
            <DialogTitle>{t('reactivate.title')}</DialogTitle>
            <DialogDescription>{t('reactivate.description')}</DialogDescription>
          </DialogHeader>

          <div className="flex flex-col gap-y-3">
            <Button
              type="button"
              variant="outline"
              className="h-auto w-full items-start justify-start px-4 py-4 gap-x-3 whitespace-normal"
              disabled={reactivating !== null}
              onClick={() => void handleReactivate('RESEND')}
            >
              {reactivating === 'RESEND' ? (
                <Spinner size="sm" label={t('reactivate.resend.title')} />
              ) : (
                <SendIcon aria-hidden="true" className="mt-0.5 size-4 shrink-0" />
              )}
              <span className="flex min-w-0 flex-col items-start gap-y-0.5 text-left">
                <span className="text-paragraph-sm-medium">{t('reactivate.resend.title')}</span>
                <span className="text-paragraph-xs text-foreground-muted">
                  {t('reactivate.resend.description')}
                </span>
              </span>
            </Button>

            <Button
              type="button"
              variant="outline"
              className="h-auto w-full items-start justify-start px-4 py-4 gap-x-3 whitespace-normal"
              disabled={reactivating !== null}
              onClick={() => void handleReactivate('EDIT')}
            >
              {reactivating === 'EDIT' ? (
                <Spinner size="sm" label={t('reactivate.edit.title')} />
              ) : (
                <PencilLineIcon aria-hidden="true" className="mt-0.5 size-4 shrink-0" />
              )}
              <span className="flex min-w-0 flex-col items-start gap-y-0.5 text-left">
                <span className="text-paragraph-sm-medium">{t('reactivate.edit.title')}</span>
                <span className="text-paragraph-xs text-foreground-muted">
                  {t('reactivate.edit.description')}
                </span>
              </span>
            </Button>
          </div>

          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              disabled={reactivating !== null}
              onClick={() => setReactivateOpen(false)}
            >
              {tCommon('actions.cancel')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  );
}
