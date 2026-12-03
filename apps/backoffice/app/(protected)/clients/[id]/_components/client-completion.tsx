'use client';

import { useTranslations } from 'next-intl';

import { Button, Callout } from '@repo/ui/components';

export function ClientCompletion({
  namePending,
  hasEmail,
  hasPhone,
  editNameId,
}: {
  namePending: boolean;
  hasEmail: boolean;
  hasPhone: boolean;
  editNameId: string;
}) {
  const t = useTranslations('clients.completion');
  return (
    <Callout
      tone="info"
      title={t('title')}
      action={
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => document.getElementById(editNameId)?.focus()}
        >
          {t('rename')}
        </Button>
      }
    >
      <p>{t('description')}</p>
      <ul className="mt-1 list-disc pl-5">
        {namePending ? <li>{t('namePending')}</li> : null}
        {!hasEmail ? <li>{t('noEmail')}</li> : null}
        {!hasPhone ? <li>{t('noPhone')}</li> : null}
        <li>{t('noAccount')}</li>
      </ul>
    </Callout>
  );
}
