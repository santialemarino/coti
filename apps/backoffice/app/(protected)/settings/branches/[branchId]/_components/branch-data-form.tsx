'use client';

import { useMemo, useTransition } from 'react';
import { useRouter } from 'next/navigation';
import { zodResolver } from '@hookform/resolvers/zod';
import { useTranslations } from 'next-intl';
import { useForm } from 'react-hook-form';
import { toast } from 'sonner';

import {
  Card,
  CardContent,
  CardHeader,
  CardTitle,
  Form,
  FormRootMessage,
  PendingButton,
} from '@repo/ui/components';
import { BranchCoreFields } from '@/app/(protected)/settings/branches/_components/branch-core-fields';
import { updateBranch } from '@/app/(protected)/settings/branches/actions';
import { branchSchema, type BranchValues } from '@/app/(protected)/settings/branches/form-schema';
import { useApiErrorMessage } from '@/hooks/use-api-error-message';
import type { Branch } from '@/lib/api/branches';
import { FORM_VALIDATION } from '@/lib/forms/options';

interface BranchDataFormProps {
  branch: Branch;
}

// The branch's data, edited in place. Its email is edited on the email card, the one place for it.
export function BranchDataForm({ branch }: BranchDataFormProps) {
  const t = useTranslations('branches');
  const tErrors = useTranslations('common.form.errors');
  const message = useApiErrorMessage('branches');
  const router = useRouter();
  const schema = useMemo(() => branchSchema({ field: t, shared: tErrors }), [t, tErrors]);
  const [saving, startSave] = useTransition();

  const form = useForm<BranchValues>({
    ...FORM_VALIDATION,
    resolver: zodResolver(schema),
    defaultValues: {
      name: branch.name,
      address: branch.address ?? '',
      email: branch.email ?? '',
      defaultExpiryDays: String(branch.defaultExpiryDays),
    },
  });

  function onSubmit(values: BranchValues) {
    form.clearErrors('root');
    startSave(async () => {
      try {
        const result = await updateBranch(branch.id, { ...values, email: branch.email ?? '' });
        if (!result.ok) {
          form.setError('root', { message: message(result.error) });
          return;
        }
        toast.success(t('updated', { name: values.name }));
        form.reset(values);
        router.refresh();
      } catch {
        form.setError('root', { message: message('UNREACHABLE') });
      }
    });
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>
          <h2>{t('detail.data')}</h2>
        </CardTitle>
      </CardHeader>
      <CardContent>
        <Form {...form}>
          <form onSubmit={form.handleSubmit(onSubmit)} noValidate className="flex flex-col gap-y-5">
            <BranchCoreFields control={form.control} pending={saving} />
            <FormRootMessage>{form.formState.errors.root?.message}</FormRootMessage>
            <div className="flex justify-end">
              <PendingButton
                type="submit"
                pending={saving}
                pendingLabel={t('edit.submitting')}
                disabled={!form.formState.isDirty}
              >
                {t('edit.submit')}
              </PendingButton>
            </div>
          </form>
        </Form>
      </CardContent>
    </Card>
  );
}
