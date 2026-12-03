'use client';

import { useState } from 'react';
import { useRouter } from 'next/navigation';
import { useTranslations } from 'next-intl';
import { toast } from 'sonner';

import { ConfirmDialog } from '@repo/ui/components';
import { ROUTES } from '@/config/routes';
import { deleteClient } from '@/lib/api/clients-client';
import { errorCodeOf } from '@/lib/api/errors';

interface ClientDeleteDialogProps {
  clientId: string;
  name: string;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

export function ClientDeleteDialog({
  clientId,
  name,
  open,
  onOpenChange,
}: ClientDeleteDialogProps) {
  const router = useRouter();
  const t = useTranslations('clients.delete');
  const [pending, setPending] = useState(false);

  async function handleDelete() {
    setPending(true);
    try {
      await deleteClient(clientId);
      toast.success(t('success'));
      onOpenChange(false);
      router.replace(ROUTES.clients);
      router.refresh();
    } catch (error) {
      toast.error(t(errorCodeOf(error) === 'CONFLICT' ? 'conflict' : 'error'));
    } finally {
      setPending(false);
    }
  }

  return (
    <ConfirmDialog
      open={open}
      onOpenChange={(next) => !pending && onOpenChange(next)}
      entity={name}
      title={t('title')}
      description={(name) => t('description', { name })}
      onConfirm={handleDelete}
      pending={pending}
      tone="danger"
      labels={{ confirm: t('confirm'), cancel: t('cancel'), pending: t('pending') }}
    />
  );
}
