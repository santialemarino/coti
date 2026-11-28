'use client';

import { useTranslations } from 'next-intl';
import type { Control } from 'react-hook-form';

import {
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
  Input,
} from '@repo/ui/components';
import type { BranchValues } from '@/app/(protected)/settings/branches/form-schema';
import { QuantityInput } from '@/components/quantity-input';
import { DEFAULT_EXPIRY_DAYS, EXPIRY_MIN_DAYS } from '@/lib/constants/branch';
import { TEXT_FIELD_MAX_LENGTH } from '@/lib/constants/forms';

interface BranchCoreFieldsProps {
  control: Control<BranchValues>;
  pending: boolean;
}

// The branch's own data: what opening a branch asks for and what its page edits in place.
export function BranchCoreFields({ control, pending }: BranchCoreFieldsProps) {
  const t = useTranslations('branches');

  return (
    <>
      <FormField
        control={control}
        name="name"
        render={({ field }) => (
          <FormItem>
            <FormLabel required>{t('name.label')}</FormLabel>
            <FormControl>
              <Input
                maxLength={TEXT_FIELD_MAX_LENGTH}
                placeholder={t('name.placeholder')}
                {...field}
                disabled={pending}
              />
            </FormControl>
            <FormMessage />
          </FormItem>
        )}
      />

      <FormField
        control={control}
        name="address"
        render={({ field }) => (
          <FormItem>
            <FormLabel>{t('address.label')}</FormLabel>
            <FormControl>
              <Input
                autoComplete="street-address"
                maxLength={TEXT_FIELD_MAX_LENGTH}
                placeholder={t('address.placeholder')}
                {...field}
                disabled={pending}
              />
            </FormControl>
            <FormMessage />
          </FormItem>
        )}
      />

      <FormField
        control={control}
        name="defaultExpiryDays"
        render={({ field }) => (
          <FormItem>
            <FormLabel required>{t('defaultExpiryDays.label')}</FormLabel>
            <FormControl>
              <QuantityInput
                min={EXPIRY_MIN_DAYS}
                placeholder={String(DEFAULT_EXPIRY_DAYS)}
                {...field}
                disabled={pending}
              />
            </FormControl>
            <FormDescription>
              {t('defaultExpiryDays.hint', { count: DEFAULT_EXPIRY_DAYS })}
            </FormDescription>
            <FormMessage />
          </FormItem>
        )}
      />
    </>
  );
}
