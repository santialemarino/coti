'use client';

import { useEffect, useMemo, useState } from 'react';
import { zodResolver } from '@hookform/resolvers/zod';
import { isValidPhoneNumber } from 'libphonenumber-js/min';
import { useTranslations } from 'next-intl';
import { useForm, useWatch } from 'react-hook-form';
import { toast } from 'sonner';
import { z } from 'zod';

import {
  Button,
  Checkbox,
  Combobox,
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Form,
  FormControl,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
  Input,
  Label,
  Spinner,
} from '@repo/ui/components';
import { SendClientSummary } from '@/app/(protected)/rfqs/[id]/_components/send-client-summary';
import { PhoneInput } from '@/components/phone-input';
import {
  clientDisplayName,
  type Client,
  type ClientMatch,
  type QuoteClientAssociation,
} from '@/lib/api/client-profiles';
import { getClientDirectory, getQuoteClientAssociation } from '@/lib/api/clients-client';
import type { SendClientSelection } from '@/lib/api/rfqs';
import type { NameSuggestionContext } from './rfq-name-suggestion';

interface SendClientFormProps {
  quoteId: string;
  suggestion?: NameSuggestionContext;
  branchId: string;
  disabled: boolean;
  locked?: boolean;
  // A send after the first one keeps the quote's client: it is shown, never chosen.
  readOnly?: boolean;
  hideTags?: boolean;
  onReadyChange?: (ready: boolean) => void;
  onAssociationRefreshed?: () => void;
  loadingDestinations?: boolean;
  onContactsChange?: (contacts: { phones: string[]; emails: string[] }) => void;
  onChange: (selection: SendClientSelection | null) => void;
}

export function SendClientForm({
  quoteId,
  suggestion,
  branchId,
  disabled,
  readOnly = false,
  hideTags = false,
  onReadyChange,
  onAssociationRefreshed,
  loadingDestinations = false,
  onChange,
  onContactsChange,
}: SendClientFormProps) {
  const t = useTranslations('rfqs.detail.send');
  const phoneCopy = useTranslations('common.phone');
  const tClients = useTranslations('clients');
  const [newOpen, setNewOpen] = useState(false);
  const [newConfirmed, setNewConfirmed] = useState(false);
  const [context, setContext] = useState<QuoteClientAssociation | null>(null);
  const [directory, setDirectory] = useState<ClientMatch[]>([]);
  const [failed, setFailed] = useState(false);
  const [refreshing, setRefreshing] = useState(false);
  const [loadAttempt, setLoadAttempt] = useState(0);
  const schema = useMemo(
    () =>
      z
        .object({
          mode: z.enum(['existing', 'new']),
          clientId: z.string(),
          taxId: z.string(),
          name: z.string().max(255),
          email: z.string().trim(),
          phone: z.string(),
          tagIds: z.array(z.string()),
        })
        .superRefine((values, ctx) => {
          if (values.mode === 'new' && !values.email && !values.phone)
            ctx.addIssue({ code: 'custom', path: ['email'], message: t('clientContactRequired') });
          if (
            values.mode === 'new' &&
            values.email &&
            !z.email().max(255).safeParse(values.email).success
          )
            ctx.addIssue({ code: 'custom', path: ['email'], message: t('clientEmailInvalid') });
          if (values.mode === 'new' && values.phone && !isValidPhoneNumber(values.phone))
            ctx.addIssue({ code: 'custom', path: ['phone'], message: t('clientPhoneInvalid') });
          if (values.mode === 'existing' && !values.clientId)
            ctx.addIssue({ code: 'custom', path: ['clientId'], message: t('clientChoose') });
        }),
    [t],
  );
  const form = useForm<z.infer<typeof schema>>({
    resolver: zodResolver(schema),
    mode: 'onChange',
    defaultValues: {
      mode: 'existing',
      clientId: '',
      taxId: '',
      name: '',
      email: '',
      phone: '',
      tagIds: [],
    },
  });
  const values = useWatch({ control: form.control });
  const selected =
    context?.currentClient ?? directory.find((item) => item.client.id === values.clientId);
  const checked = schema.safeParse(values);
  const selection: SendClientSelection | null =
    context &&
    !refreshing &&
    !failed &&
    checked.success &&
    (checked.data.mode === 'existing' || newConfirmed)
      ? {
          taxId: checked.data.mode === 'existing' ? selected?.client.taxId || '' : '',
          ...(checked.data.mode === 'existing'
            ? { clientId: checked.data.clientId }
            : {
                newClient: {
                  ...(checked.data.name.trim() ? { name: checked.data.name.trim() } : {}),
                  ...(checked.data.email ? { email: checked.data.email } : {}),
                  ...(checked.data.phone ? { phone: checked.data.phone } : {}),
                },
              }),
          tagIds: checked.data.tagIds,
        }
      : null;
  const serialized = JSON.stringify(selection);
  const client = values.mode === 'existing' ? selected?.client : null;
  const contacts = client?.contacts ?? [];
  const phones = [
    ...new Set(
      [
        ...contacts
          .filter((c) => c.kind === 'WHATSAPP')
          .sort((a, b) => Number(b.primary) - Number(a.primary))
          .map((c) => c.value),
        client?.phone || (values.mode === 'new' && newConfirmed ? values.phone : '') || '',
      ].filter(Boolean),
    ),
  ] as string[];
  const emails = [
    ...new Set(
      [
        ...contacts
          .filter((c) => c.kind === 'EMAIL')
          .sort((a, b) => Number(b.primary) - Number(a.primary))
          .map((c) => c.value),
        client?.email || (values.mode === 'new' && newConfirmed ? values.email : '') || '',
      ].filter(Boolean),
    ),
  ] as string[];
  const serializedContacts = JSON.stringify({ phones, emails });
  useEffect(() => {
    if (context && onContactsChange) onContactsChange(JSON.parse(serializedContacts));
  }, [serializedContacts, onContactsChange, context]);

  useEffect(() => {
    onReadyChange?.(context !== null && !refreshing && !failed);
  }, [context, refreshing, failed, onReadyChange]);

  useEffect(() => {
    onChange(JSON.parse(serialized) as SendClientSelection | null);
  }, [serialized, onChange]);
  useEffect(() => {
    let active = true;
    setFailed(false);
    setRefreshing(true);
    if (loadAttempt === 0) setContext(null);
    getQuoteClientAssociation(quoteId, branchId)
      .then(async (association) => {
        if (!active) return;
        const clients =
          !readOnly && !association.currentClient ? await getClientDirectory(branchId) : [];
        if (!active) return;
        const candidates = [
          ...(association.currentClient ? [association.currentClient] : []),
          ...association.suggestions,
          ...clients,
        ];
        const unique = [...new Map(candidates.map((item) => [item.client.id, item])).values()];
        const initial =
          association.currentClient ??
          (!readOnly && association.suggestions.length === 1
            ? association.suggestions[0]
            : undefined);
        const taxId = initial?.client.taxId || '';
        setDirectory(unique);
        setContext(association);
        setRefreshing(false);
        form.reset({
          mode: 'existing',
          clientId: initial?.client.id || '',
          taxId,
          name: association.contactHints.name || '',
          email: association.contactHints.email || '',
          phone: association.contactHints.phone || '',
          tagIds: initial?.tags.map((tag) => tag.id) || [],
        });
        if (loadAttempt > 0) onAssociationRefreshed?.();
      })
      .catch(() => {
        if (active) {
          setFailed(true);
          setRefreshing(false);
          toast.error(t('clientLoadFailed'));
        }
      });
    return () => {
      active = false;
    };
  }, [quoteId, branchId, form, loadAttempt, onAssociationRefreshed, readOnly, t]);

  function selectClient(id: string) {
    const match = directory.find((item) => item.client.id === id);
    form.setValue('clientId', id, { shouldValidate: true });
    form.setValue('tagIds', match?.tags.map((tag) => tag.id) || []);
    if (match?.client.taxId) form.setValue('taxId', match.client.taxId, { shouldValidate: true });
  }

  if (failed)
    return (
      <Button variant="outline" size="sm" onClick={() => setLoadAttempt((attempt) => attempt + 1)}>
        {t('clientRetry')}
      </Button>
    );
  if (!context || loadingDestinations)
    return (
      <div
        role="status"
        className="flex items-center gap-x-2 text-paragraph-sm text-foreground-muted"
      >
        <Spinner size="sm" />
        {t(context ? 'loadingDestinations' : 'clientLoading')}
      </div>
    );
  return (
    <Form {...form}>
      <fieldset
        disabled={disabled || refreshing}
        aria-busy={refreshing}
        className="flex min-w-0 flex-col pb-4 gap-y-4 border-b border-border"
      >
        <legend className="sr-only">{t('clientTitle')}</legend>
        {context.currentClient ? (
          <SendClientSummary
            match={context.currentClient}
            suggestion={suggestion}
            disabled={disabled || refreshing}
            readOnly={readOnly}
            onCompleted={(saved: Client) => {
              setContext((current) =>
                current?.currentClient
                  ? { ...current, currentClient: { ...current.currentClient, client: saved } }
                  : current,
              );
              setLoadAttempt((attempt) => attempt + 1);
            }}
            onMerged={() => setLoadAttempt((attempt) => attempt + 1)}
          />
        ) : readOnly ? (
          <p className="text-paragraph-sm text-foreground-muted">{t('clientNone')}</p>
        ) : null}
        {values.mode === 'existing' && !context.currentClient && !readOnly ? (
          <FormField
            control={form.control}
            name="clientId"
            render={({ field }) => (
              <FormItem>
                <FormLabel required>{t('clientTitle')}</FormLabel>
                <FormControl>
                  <Combobox
                    value={field.value}
                    onValueChange={selectClient}
                    placeholder={t('clientChoose')}
                    disabled={disabled || refreshing}
                    options={directory.map((item) => ({
                      value: item.client.id,
                      label: clientDisplayName(item.client, tClients('unnamed')),
                    }))}
                  />
                </FormControl>
                <FormMessage />
              </FormItem>
            )}
          />
        ) : null}
        {!readOnly && !context.currentClient ? (
          <div className="flex flex-wrap items-center gap-2">
            {values.mode === 'new' && newConfirmed ? (
              <>
                <p className="text-paragraph-sm-medium">
                  {values.name?.trim() || values.phone || values.email}
                </p>
                <Button
                  variant="ghost"
                  size="sm"
                  onClick={() => {
                    setNewConfirmed(false);
                    form.setValue('mode', 'existing', { shouldValidate: true });
                  }}
                >
                  {t('clientChooseExisting')}
                </Button>
              </>
            ) : null}
            <Button
              variant="outline"
              size="sm"
              onClick={() => {
                form.setValue('mode', 'new');
                setNewOpen(true);
              }}
            >
              {t(values.mode === 'new' && newConfirmed ? 'clientEdit' : 'clientNew')}
            </Button>
          </div>
        ) : null}
        <Dialog
          open={newOpen}
          onOpenChange={(next) => {
            setNewOpen(next);
            if (!next && !newConfirmed) form.setValue('mode', 'existing', { shouldValidate: true });
          }}
        >
          <DialogContent>
            <DialogHeader>
              <DialogTitle>{t('clientNew')}</DialogTitle>
            </DialogHeader>
            <div className="flex flex-col gap-4">
              <FormField
                control={form.control}
                name="name"
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('clientName')}</FormLabel>
                    <FormControl>
                      <Input {...field} maxLength={255} disabled={disabled} />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />
              <FormField
                control={form.control}
                name="email"
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('clientEmail')}</FormLabel>
                    <FormControl>
                      <Input {...field} type="email" maxLength={255} disabled={disabled} />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />
              <FormField
                control={form.control}
                name="phone"
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('clientPhone')}</FormLabel>
                    <FormControl>
                      <PhoneInput
                        {...field}
                        disabled={disabled}
                        countryLabel={phoneCopy('country')}
                        countrySearchPlaceholder={phoneCopy('countrySearch')}
                        countryEmptyLabel={phoneCopy('countryEmpty')}
                        landlineNotice={{
                          message: phoneCopy('landline'),
                          action: (mobile) => phoneCopy('useMobile', { number: mobile }),
                        }}
                      />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />
            </div>
            <DialogFooter>
              <Button
                variant="outline"
                onClick={() => {
                  setNewOpen(false);
                  if (!newConfirmed) form.setValue('mode', 'existing', { shouldValidate: true });
                }}
              >
                {t('cancel')}
              </Button>
              <Button
                onClick={async () => {
                  if (await form.trigger(['name', 'phone', 'email'])) {
                    setNewConfirmed(true);
                    setNewOpen(false);
                  }
                }}
              >
                {t('clientUse')}
              </Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>
        {!hideTags && context.availableTags.length > 0 ? (
          <div className="flex flex-col gap-y-2">
            <Label>{t('clientTags')}</Label>
            <div className="flex flex-wrap gap-3">
              {context.availableTags.map((tag) => (
                <Label key={tag.id} className="flex items-center gap-x-2">
                  <Checkbox
                    checked={values.tagIds?.includes(tag.id)}
                    disabled={disabled}
                    onCheckedChange={(checked) =>
                      form.setValue(
                        'tagIds',
                        checked
                          ? [...(values.tagIds || []), tag.id]
                          : (values.tagIds || []).filter((id) => id !== tag.id),
                      )
                    }
                  />
                  {tag.name}
                </Label>
              ))}
            </div>
          </div>
        ) : null}
      </fieldset>
    </Form>
  );
}
