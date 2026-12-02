'use client';

import { useState } from 'react';
import { useRouter } from 'next/navigation';
import { Trash2Icon } from 'lucide-react';
import { useTranslations } from 'next-intl';
import { toast } from 'sonner';

import { Button, ConfirmDialog } from '@repo/ui/components';
import { ROUTES } from '@/config/routes';
import { deleteClient } from '@/lib/api/clients-client';
import { errorCodeOf } from '@/lib/api/errors';

export function ClientDeleteDialog({ clientId, name }: { clientId: string; name: string }) {
  const router = useRouter();
  const t = useTranslations('clients.delete');
  const [open, setOpen] = useState(false);
  const [pending, setPending] = useState(false);

  async function handleDelete() {
    setPending(true);
    try {
      await deleteClient(clientId);
      toast.success(t('success'));
      setOpen(false);
      router.replace(ROUTES.clients);
      router.refresh();
    } catch (error) {
      toast.error(t(errorCodeOf(error) === 'CONFLICT' ? 'conflict' : 'error'));
    } finally {
      setPending(false);
    }
  }

  return (
    <>
      <Button variant="outline" size="sm" onClick={() => setOpen(true)}>
        <Trash2Icon aria-hidden="true" className="size-4" />
        {t('title')}
      </Button>
      <ConfirmDialog
        open={open}
        onOpenChange={(next) => !pending && setOpen(next)}
        entity={name}
        title={t('title')}
        description={(name) => t('description', { name })}
        onConfirm={handleDelete}
        pending={pending}
        labels={{ confirm: t('confirm'), cancel: t('cancel'), pending: t('pending') }}
      />
    </>
  );
}
