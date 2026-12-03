'use client';

import { useState } from 'react';
import { useTranslations } from 'next-intl';
import { toast } from 'sonner';

import { ConfirmDialog } from '@repo/ui/components';
import { useRfqList } from '@/app/(protected)/rfqs/_components/rfq-list-context';
import { useApiErrorMessage } from '@/hooks/use-api-error-message';
import { errorCodeOf, throwApiError } from '@/lib/api/errors';

export type RegistrationTarget = { kind: 'EMAIL' | 'WHATSAPP'; value: string };

interface ClientRegistrationLinkDialogProps {
  clientId: string;
  target: RegistrationTarget | null;
  onDismiss: () => void;
}

export function ClientRegistrationLinkDialog({
  clientId,
  target,
  onDismiss,
}: ClientRegistrationLinkDialogProps) {
  const t = useTranslations('clients.registration');
  const message = useApiErrorMessage('clients.registration');
  const { activeBranchId } = useRfqList();
  const [pending, setPending] = useState(false);
  async function send() {
    if (!target || !activeBranchId || pending) return;
    setPending(true);
    try {
      const response = await fetch(
        `/api/clients/${encodeURIComponent(clientId)}/registration-link`,
        {
          method: 'POST',
          headers: { 'Content-Type': 'application/json', 'X-Branch-Id': activeBranchId },
          body: JSON.stringify({ kind: target.kind }),
        },
      );
      if (!response.ok) await throwApiError(response);
      toast.success(t('sent'));
      onDismiss();
    } catch (cause) {
      toast.error(message(errorCodeOf(cause)));
    } finally {
      setPending(false);
    }
  }
  return (
    <ConfirmDialog
      open={target !== null}
      onOpenChange={(open) => {
        if (!open && !pending) onDismiss();
      }}
      entity={target}
      title={t('title')}
      description={(contact) => t('confirm', { contact: contact.value })}
      onConfirm={send}
      pending={pending}
      tone="default"
      labels={{ confirm: t('send'), pending: t('sending'), cancel: t('cancel') }}
    />
  );
}
