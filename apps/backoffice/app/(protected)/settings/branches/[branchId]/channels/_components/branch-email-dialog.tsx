'use client';

import { useLayoutEffect, useMemo } from 'react';
import { zodResolver } from '@hookform/resolvers/zod';
import { useTranslations } from 'next-intl';
import { useForm } from 'react-hook-form';
import { z } from 'zod';

import {
  Button,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
  FormRootMessage,
  Input,
  PendingButton,
} from '@repo/ui/components';
import { TEXT_FIELD_MAX_LENGTH } from '@/lib/constants/forms';
import { FORM_VALIDATION } from '@/lib/forms/options';
import { optionalEmailAddress } from '@/lib/forms/validators';

interface BranchEmailDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  email: string | null;
  onSubmit: (email: string) => void;
  pending: boolean;
  error?: string | null;
}

// Edits the branch's email alone: the rest of the branch lives on its data card.
export function BranchEmailDialog({
  open,
  onOpenChange,
  email,
  onSubmit,
  pending,
  error,
}: BranchEmailDialogProps) {
  const t = useTranslations('branches');
  const tErrors = useTranslations('common.form.errors');
  const schema = useMemo(
    () => z.object({ email: optionalEmailAddress({ field: t, shared: tErrors }) }),
    [t, tErrors],
  );
  const form = useForm<{ email: string }>({
    ...FORM_VALIDATION,
    resolver: zodResolver(schema),
    defaultValues: { email: email ?? '' },
  });

  useLayoutEffect(() => {
    if (open) form.reset({ email: email ?? '' });
  }, [open, email, form]);

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        className="sm:max-w-md"
        closeOnClickOutside={!pending && !form.formState.isDirty}
      >
        <DialogHeader>
          <DialogTitle>{t('emailEdit.title')}</DialogTitle>
          <DialogDescription>{t('emailEdit.description')}</DialogDescription>
        </DialogHeader>
        <Form {...form}>
          <form
            onSubmit={form.handleSubmit((values) => onSubmit(values.email))}
            noValidate
            className="flex flex-col gap-y-5"
          >
            <FormField
              control={form.control}
              name="email"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('email.label')}</FormLabel>
                  <FormControl>
                    <Input
                      type="email"
                      autoComplete="email"
                      maxLength={TEXT_FIELD_MAX_LENGTH}
                      placeholder={t('email.placeholder')}
                      {...field}
                      disabled={pending}
                    />
                  </FormControl>
                  <FormDescription>{t('email.hint')}</FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormRootMessage>{error}</FormRootMessage>
            <DialogFooter>
              <Button
                type="button"
                variant="outline"
                disabled={pending}
                onClick={() => onOpenChange(false)}
              >
                {t('cancel')}
              </Button>
              <PendingButton type="submit" pending={pending} pendingLabel={t('edit.submitting')}>
                {t('edit.submit')}
              </PendingButton>
            </DialogFooter>
          </form>
        </Form>
      </DialogContent>
    </Dialog>
  );
}
