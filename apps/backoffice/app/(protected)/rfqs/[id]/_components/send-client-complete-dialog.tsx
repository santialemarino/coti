'use client';

import { useMemo, useRef, useState } from 'react';
import { zodResolver } from '@hookform/resolvers/zod';
import { useTranslations } from 'next-intl';
import { useForm } from 'react-hook-form';
import { toast } from 'sonner';

import {
  Button,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
  Form,
  FormControl,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
  FormRootMessage,
  Input,
  PendingButton,
} from '@repo/ui/components';
import { useApiErrorMessage } from '@/hooks/use-api-error-message';
import type { Client } from '@/lib/api/client-profiles';
import { renameClient } from '@/lib/api/clients-client';
import { errorCodeOf } from '@/lib/api/errors';
import { TEXT_FIELD_MAX_LENGTH } from '@/lib/constants/forms';
import { clientNameSchema, type ClientNameValues } from '@/lib/forms/client-name';
import { FORM_VALIDATION } from '@/lib/forms/options';

interface SendClientCompleteDialogProps {
  client: Client;
  disabled: boolean;
  onCompleted: (saved: Client) => void;
}

export function SendClientCompleteDialog({
  client,
  disabled,
  onCompleted,
}: SendClientCompleteDialogProps) {
  const t = useTranslations('rfqs.detail.send');
  const tRename = useTranslations('clients.rename');
  const tErrors = useTranslations('common.form.errors');
  const message = useApiErrorMessage('clients.rename');
  const [open, setOpen] = useState(false);
  const saving = useRef(false);
  const schema = useMemo(
    () => clientNameSchema({ field: tRename, shared: tErrors }),
    [tRename, tErrors],
  );
  const form = useForm<ClientNameValues>({
    ...FORM_VALIDATION,
    resolver: zodResolver(schema),
    defaultValues: { name: client.name ?? '' },
  });
  const pending = form.formState.isSubmitting;

  function onOpenChange(next: boolean) {
    if (saving.current || disabled) return;
    if (next) form.reset({ name: client.name ?? '' });
    setOpen(next);
  }

  async function onSubmit(values: ClientNameValues) {
    if (saving.current || disabled) return;
    saving.current = true;
    try {
      const saved = await renameClient(client.id, values.name);
      toast.success(t('clientCompleteSaved', { name: saved.name ?? values.name }));
      setOpen(false);
      onCompleted(saved);
    } catch (cause) {
      form.setError('root', { message: message(errorCodeOf(cause)) });
    } finally {
      saving.current = false;
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogTrigger asChild>
        <Button variant="ghost" size="sm" disabled={disabled}>
          {t('clientComplete')}
        </Button>
      </DialogTrigger>
      <DialogContent closeOnClickOutside={!form.formState.isDirty && !pending}>
        <DialogHeader>
          <DialogTitle>{t('clientCompleteTitle')}</DialogTitle>
          <DialogDescription>{t('clientCompleteHint')}</DialogDescription>
        </DialogHeader>
        <Form {...form}>
          <form
            noValidate
            aria-label={t('clientCompleteTitle')}
            onSubmit={(event) => {
              event.stopPropagation();
              void form.handleSubmit(onSubmit)(event);
            }}
            className="flex flex-col gap-y-4"
          >
            <FormField
              control={form.control}
              name="name"
              render={({ field }) => (
                <FormItem>
                  <FormLabel required>{t('clientCompleteName')}</FormLabel>
                  <FormControl>
                    <Input
                      {...field}
                      maxLength={TEXT_FIELD_MAX_LENGTH}
                      placeholder={tRename('placeholder')}
                      disabled={pending || disabled}
                    />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormRootMessage />
            <DialogFooter>
              <Button variant="outline" disabled={pending} onClick={() => onOpenChange(false)}>
                {t('cancel')}
              </Button>
              <PendingButton
                type="submit"
                pending={pending}
                pendingLabel={t('clientCompleteSaving')}
                disabled={disabled}
              >
                {t('clientCompleteSave')}
              </PendingButton>
            </DialogFooter>
          </form>
        </Form>
      </DialogContent>
    </Dialog>
  );
}
