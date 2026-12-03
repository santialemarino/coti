'use client';

import { useState, useTransition } from 'react';
import { useRouter } from 'next/navigation';
import { useTranslations } from 'next-intl';
import { toast } from 'sonner';

import { Button, Callout, PendingButton } from '@repo/ui/components';
import { ClientMergeDialog } from '@/components/client-merge-dialog';
import { useApiErrorMessage } from '@/hooks/use-api-error-message';
import type { Client } from '@/lib/api/client-profiles';
import { renameClient } from '@/lib/api/clients-client';
import { errorCodeOf } from '@/lib/api/errors';
import type { RfqNameSuggestion } from '@/lib/api/rfqs';
import { dismissRfqNameSuggestion } from '@/lib/api/rfqs-client';

export interface NameSuggestionContext {
  rfqId: string;
  clientId: string;
  branchId: string;
  suggestion: RfqNameSuggestion;
}

interface RfqNameSuggestionProps {
  context: NameSuggestionContext;
  client: Client;
  disabled?: boolean;
  onApplied?: (client: Client) => void;
  onMerged?: (survivorId: string) => void;
}

export function RfqNameSuggestionCallout({
  context,
  client,
  disabled,
  onApplied,
  onMerged,
}: RfqNameSuggestionProps) {
  const t = useTranslations('clients.context');
  const message = useApiErrorMessage('clients.context');
  const router = useRouter();
  const [hidden, setHidden] = useState(false);
  const [pending, start] = useTransition();
  const { rfqId, branchId, suggestion } = context;
  const twin = suggestion.twin_client_id;
  const normalized = (name?: string | null) =>
    name?.trim().normalize('NFD').replace(/\p{M}/gu, '').toLocaleLowerCase('es-AR');
  if (
    hidden ||
    context.clientId !== client.id ||
    normalized(client.name) === normalized(suggestion.name)
  )
    return null;

  function change(action: 'apply' | 'dismiss') {
    start(async () => {
      try {
        if (action === 'apply') {
          const saved = await renameClient(client.id, suggestion.name);
          onApplied?.(saved);
        } else {
          await dismissRfqNameSuggestion(rfqId, branchId);
        }
        setHidden(true);
        router.refresh();
      } catch (error) {
        toast.error(message(errorCodeOf(error)));
      }
    });
  }

  return (
    <Callout tone="info" title={t('nameSuggestion', { name: suggestion.name })}>
      {twin ? <p>{t('nameSuggestionTwin')}</p> : null}
      <div className="mt-2 flex flex-wrap gap-2">
        {twin ? (
          <ClientMergeDialog
            clientId={client.id}
            name={client.name ?? suggestion.name}
            taxId={client.taxId ?? null}
            presetOtherId={twin}
            triggerLabel={t('nameSuggestionMerge')}
            disabled={disabled || pending}
            variant="outline"
            size="sm"
            onMerged={(id) => {
              setHidden(true);
              onMerged?.(id);
              router.refresh();
            }}
          />
        ) : (
          <PendingButton
            type="button"
            variant="outline"
            size="sm"
            disabled={disabled}
            pending={pending}
            pendingLabel={t('nameSuggestionSaving')}
            onClick={() => change('apply')}
          >
            {t('nameSuggestionUse')}
          </PendingButton>
        )}
        <Button
          type="button"
          variant="ghost"
          size="sm"
          disabled={disabled || pending}
          onClick={() => change('dismiss')}
        >
          {t('nameSuggestionDismiss')}
        </Button>
      </div>
    </Callout>
  );
}
