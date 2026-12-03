'use client';

import { useTranslations } from 'next-intl';

import { Badge, MetaList } from '@repo/ui/components';
import { SendClientCompleteDialog } from '@/app/(protected)/rfqs/[id]/_components/send-client-complete-dialog';
import { ClientMergeDialog } from '@/components/client-merge-dialog';
import { clientDisplayName, type Client, type ClientMatch } from '@/lib/api/client-profiles';
import { RfqNameSuggestionCallout, type NameSuggestionContext } from './rfq-name-suggestion';

interface SendClientSummaryProps {
  match: ClientMatch;
  suggestion?: NameSuggestionContext;
  disabled: boolean;
  readOnly: boolean;
  onCompleted: (saved: Client) => void;
  onMerged: (survivorId: string) => void;
}

export function SendClientSummary({
  match,
  suggestion,
  disabled,
  readOnly,
  onCompleted,
  onMerged,
}: SendClientSummaryProps) {
  const t = useTranslations('rfqs.detail.send');
  const tClients = useTranslations('clients');
  const name = clientDisplayName(match.client, tClients('unnamed'));
  const primary =
    match.client.contacts?.find((contact) => contact.primary)?.value ??
    match.client.phone ??
    match.client.email;

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
        <div className="flex min-w-0 flex-col gap-y-0.5">
          <span className="text-paragraph-sm-medium text-foreground wrap-anywhere">{name}</span>
          <MetaList
            className="text-paragraph-xs wrap-anywhere"
            items={[
              <Badge key="status" tone={match.registered ? 'success' : 'neutral'} size="sm">
                {t(match.registered ? 'clientRegistered' : 'clientProvisional')}
              </Badge>,
              primary,
            ]}
          />
        </div>
        {!match.registered ? (
          <div className="flex flex-wrap gap-2">
            <SendClientCompleteDialog
              client={match.client}
              disabled={disabled}
              onCompleted={onCompleted}
            />
            {!readOnly ? (
              <ClientMergeDialog
                clientId={match.client.id}
                name={name}
                taxId={match.client.taxId ?? null}
                variant="ghost"
                size="sm"
                disabled={disabled}
                onMerged={onMerged}
              />
            ) : null}
          </div>
        ) : null}
      </div>
      {!readOnly && !match.registered && suggestion ? (
        <RfqNameSuggestionCallout
          key={suggestion.suggestion.name}
          context={suggestion}
          client={match.client}
          disabled={disabled}
          onApplied={onCompleted}
          onMerged={onMerged}
        />
      ) : null}
    </div>
  );
}
