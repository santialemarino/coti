'use client';

import { useCallback, useEffect, useRef, useState } from 'react';
import Link from 'next/link';
import { isValidPhoneNumber } from 'libphonenumber-js/min';
import { MailIcon, MessageCircleIcon, RefreshCwIcon, SendIcon, XIcon } from 'lucide-react';
import { useTranslations } from 'next-intl';
import { toast } from 'sonner';

import {
  Button,
  Callout,
  Checkbox,
  CopyButton,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Input,
  Label,
  MultiCombobox,
  PendingButton,
  RowActionButton,
  Spinner,
  Textarea,
} from '@repo/ui/components';
import { cn } from '@repo/ui/lib';
import { useRfqList } from '@/app/(protected)/rfqs/_components/rfq-list-context';
import { SendClientForm } from '@/app/(protected)/rfqs/[id]/_components/send-client-form';
import { PhoneInput } from '@/components/phone-input';
import { SetupNotice } from '@/components/setup-notice';
import { ROUTES } from '@/config/routes';
import { useApiErrorMessage } from '@/hooks/use-api-error-message';
import { errorCodeOf } from '@/lib/api/errors';
import {
  formatRfqReference,
  type QuoteDeliveryMode,
  type QuoteDeliveryPreset,
  type QuoteDeliveryResponse,
  type RfqDetailResponse,
  type SendClientSelection,
} from '@/lib/api/rfqs';
import { draftQuoteFollowup, fetchDeliveryPreset, sendQuote } from '@/lib/api/rfqs-client';
import { useFormatters } from '@/lib/i18n/formatters';

const EMAIL_PATTERN = /^[^\s@]+@[^\s@]+\.[^\s@]+$/;

export interface Contacts {
  phones: string[];
  emails: string[];
}

export interface DeliverySelection extends Contacts {
  whatsapp: boolean;
  email: boolean;
}

/*
 * The one rule every send dialog starts from. A preset (this quote's earlier destinations, or the
 * client's last quote) selects exactly what it names. Without one, each medium is prefilled with its
 * first known value and only WhatsApp is checked when it has a number, else email; a medium
 * the cycle already reached is never checked in «otro medio», and nothing is checked with no data.
 */
export function initialSelection(
  contacts: Contacts,
  preset: QuoteDeliveryPreset | null,
  mode: QuoteDeliveryMode,
): DeliverySelection {
  if (preset && preset.source !== 'NONE' && mode !== 'OTHER_MEDIUM') {
    return {
      phones: preset.phones,
      emails: preset.emails,
      whatsapp: preset.phones.length > 0,
      email: preset.emails.length > 0,
    };
  }
  const usedWhatsApp = mode === 'OTHER_MEDIUM' && (preset?.usedPhones.length ?? 0) > 0;
  const usedEmail = mode === 'OTHER_MEDIUM' && (preset?.usedEmails.length ?? 0) > 0;
  const phones = contacts.phones.slice(0, 1);
  const emails = contacts.emails.slice(0, 1);
  const whatsapp = !usedWhatsApp && phones.length > 0;
  return { phones, emails, whatsapp, email: !whatsapp && !usedEmail && emails.length > 0 };
}

interface SendQuoteDialogProps {
  detail: RfqDetailResponse;
  branchId: string;
  onSent: () => Promise<void>;
  mode?: QuoteDeliveryMode;
  branchMissesEmail?: boolean;
}

export function SendQuoteDialog({
  detail,
  branchId,
  onSent,
  mode = 'FIRST',
  branchMissesEmail = false,
}: SendQuoteDialogProps) {
  const fmt = useFormatters();
  const t = useTranslations('rfqs.detail.send');
  const tf = useTranslations('rfqs.detail.callouts.followup');
  const tChannel = useTranslations('rfqs.channels');
  const message = useApiErrorMessage('rfqs.detail.send');
  const { isAdmin } = useRfqList();
  const [open, setOpen] = useState(false);
  const [clientReady, setClientReady] = useState(false);
  const [associationRevision, setAssociationRevision] = useState(0);
  const [initialPresetReady, setInitialPresetReady] = useState(false);
  const [clientSelection, setClientSelection] = useState<SendClientSelection | null>(null);
  const [contacts, setContacts] = useState<Contacts>({ phones: [], emails: [] });
  const [preset, setPreset] = useState<QuoteDeliveryPreset | null>(null);
  const [selection, setSelection] = useState<DeliverySelection>({
    phones: [],
    emails: [],
    whatsapp: false,
    email: false,
  });
  const [sending, setSending] = useState(false);
  const [loadingTemplate, setLoadingTemplate] = useState(false);
  const [draft, setDraft] = useState('');
  const [templateConfigured, setTemplateConfigured] = useState(true);
  const [editing, setEditing] = useState(false);
  const touched = useRef(false);
  const presetRequest = useRef(0);
  const presetKey = useRef<string | null>(null);
  const presetClientId = useRef<string | null>(null);
  const associationResolved = useRef(false);
  const templateRequest = useRef(0);
  const reviewedOrder = useRef<{ revision: number; versionId: string } | undefined>(undefined);
  const keepDestinations = useRef(false);
  const sendAttempt = useRef<{ payload: string; key: string } | null>(null);
  const followup = mode === 'FOLLOWUP';
  const quoteId = detail.quote?.id ?? null;
  const usedPhones = mode === 'OTHER_MEDIUM' ? (preset?.usedPhones ?? []) : [];
  const usedEmails = mode === 'OTHER_MEDIUM' ? (preset?.usedEmails ?? []) : [];
  const blockedWhatsApp = usedPhones.length > 0;
  const blockedEmail = usedEmails.length > 0;
  const allUsed = mode === 'OTHER_MEDIUM' && blockedWhatsApp && blockedEmail;
  const phoneOptions = [...new Set([...contacts.phones, ...(preset?.phones ?? [])])];
  const emailOptions = [...new Set([...contacts.emails, ...(preset?.emails ?? [])])];
  const canSend =
    !!quoteId &&
    preset !== null &&
    clientReady &&
    !loadingTemplate &&
    (clientSelection !== null || mode !== 'FIRST') &&
    (selection.whatsapp || selection.email) &&
    (!selection.whatsapp ||
      (!blockedWhatsApp &&
        selection.phones.length > 0 &&
        selection.phones.every((p) => isValidPhoneNumber(p)))) &&
    (!selection.email ||
      (!blockedEmail &&
        selection.emails.length > 0 &&
        selection.emails.every((e) => EMAIL_PATTERN.test(e)))) &&
    (!followup || draft.trim().length > 0);

  const adoptContacts = useCallback(
    (incoming: Contacts) => {
      const fallbackPhone = detail.inbound_whatsapp_phone || detail.publicRequest?.phone;
      const fallbackEmail = detail.inbound_email || detail.publicRequest?.email;
      const hasContacts = incoming.phones.length > 0 || incoming.emails.length > 0;
      setContacts(
        hasContacts
          ? incoming
          : {
              phones: fallbackPhone ? [fallbackPhone] : [],
              emails: fallbackEmail ? [fallbackEmail] : [],
            },
      );
    },
    [detail.inbound_whatsapp_phone, detail.inbound_email, detail.publicRequest],
  );

  const invalidatePreset = useCallback(() => {
    ++presetRequest.current;
    setPreset(null);
    setAssociationRevision((revision) => revision + 1);
  }, []);

  // The client chosen in the dialog decides a first send's preset; later modes keep the quote's.
  const chosenClientId =
    mode === 'FIRST' ? (clientSelection?.clientId ?? detail.quote?.client_id ?? null) : null;
  const knownClient = mode !== 'FIRST' || !!detail.quote?.client_id;
  const ready = clientReady && preset !== null && !loadingTemplate;
  useEffect(() => {
    if (!open || !quoteId) return;
    if (!clientReady && (associationResolved.current || !knownClient)) {
      if (associationResolved.current) {
        ++presetRequest.current;
        presetKey.current = null;
        setPreset(null);
      }
      return;
    }
    if (clientReady) associationResolved.current = true;
    const key = JSON.stringify([quoteId, branchId, mode, chosenClientId, associationRevision]);
    if (presetKey.current === key) return;
    presetKey.current = key;
    const request = ++presetRequest.current;
    if (presetClientId.current !== chosenClientId) touched.current = false;
    presetClientId.current = chosenClientId;
    setPreset(null);
    fetchDeliveryPreset(quoteId, branchId, mode, chosenClientId)
      .then((next) => {
        if (request !== presetRequest.current) return;
        setPreset(next);
        setInitialPresetReady(true);
      })
      .catch((error) => {
        if (request !== presetRequest.current) return;
        toast.error(message(errorCodeOf(error)));
        setOpen(false);
      });
  }, [
    open,
    quoteId,
    branchId,
    mode,
    chosenClientId,
    knownClient,
    clientReady,
    message,
    associationRevision,
  ]);

  useEffect(() => {
    if (!preset || touched.current) return;
    setSelection(initialSelection(contacts, preset, mode));
  }, [contacts, preset, mode]);

  function update(next: Partial<DeliverySelection>) {
    touched.current = true;
    setSelection((current) => ({ ...current, ...next }));
  }

  function handleOpenChange(next: boolean) {
    if (sending) return;
    ++presetRequest.current;
    const request = ++templateRequest.current;
    if (next) {
      const revision = detail.revision ?? detail.rfq.revision;
      const versionId = detail.version?.id;
      reviewedOrder.current =
        revision !== undefined && versionId ? { revision, versionId } : undefined;
      if (keepDestinations.current) {
        keepDestinations.current = false;
        setOpen(true);
        return;
      }
      touched.current = false;
      associationResolved.current = false;
      presetKey.current = null;
      sendAttempt.current = null;
      setClientSelection(null);
      setClientReady(false);
      setInitialPresetReady(false);
      setPreset(null);
      setDraft('');
      setEditing(false);
      setTemplateConfigured(true);
      adoptContacts({ phones: [], emails: [] });
      if (followup && quoteId) {
        setLoadingTemplate(true);
        void draftQuoteFollowup(quoteId, branchId)
          .then((result) => {
            if (request !== templateRequest.current) return;
            setDraft(result.message);
            setTemplateConfigured(result.templateConfigured === true);
          })
          .catch((error) => {
            if (request !== templateRequest.current) return;
            toast.error(message(errorCodeOf(error)));
            setOpen(false);
          })
          .finally(() => {
            if (request === templateRequest.current) setLoadingTemplate(false);
          });
      }
    }
    setOpen(next);
  }

  async function handleSend() {
    if (!quoteId || !canSend) return;
    setSending(true);
    try {
      const body = {
        mode,
        recipientPhones: selection.whatsapp ? selection.phones : [],
        recipientEmails: selection.email ? selection.emails.map((e) => e.trim()) : [],
        clientAssociation: mode === 'FIRST' ? (clientSelection ?? undefined) : undefined,
        ...(followup ? { followupMessage: draft.trim() } : {}),
      };
      const review = reviewedOrder.current;
      const payload = JSON.stringify({ body, review });
      const key =
        sendAttempt.current?.payload === payload ? sendAttempt.current.key : crypto.randomUUID();
      sendAttempt.current = { payload, key };
      const result = review
        ? await sendQuote(quoteId, branchId, body, key, review)
        : await sendQuote(quoteId, branchId, body, key);
      reportOutcome(result.deliveries);
      setOpen(false);
      await onSent();
    } catch (error) {
      const code = errorCodeOf(error);
      toast.error(message(code));
      if (code === 'ORDER_CHANGED') {
        keepDestinations.current = true;
        touched.current = true;
        sendAttempt.current = null;
        setOpen(false);
        await onSent();
      }
    } finally {
      setSending(false);
    }
  }

  function reportOutcome(deliveries: QuoteDeliveryResponse[]) {
    const external = deliveries.filter((d) => d.channel !== 'WEBAPP');
    const failed = external.filter((d) => d.tracking_status === 'FAILED');
    if (!failed.length) {
      toast.success(followup ? tf('sent') : t('toast.sent'));
      return;
    }
    if (failed.length === external.length) {
      toast.error(t('toast.failed'));
      return;
    }
    toast.warning(
      t('toast.partial', {
        channels: fmt.list([...new Set(failed.map((d) => tChannel(d.channel.toLowerCase())))]),
      }),
    );
  }

  const title = followup ? tf('send') : t(`modes.${mode}.title`);
  const trigger = followup ? tf('send') : t(`modes.${mode}.trigger`);
  const TriggerIcon = mode === 'RESEND' ? RefreshCwIcon : SendIcon;

  return (
    <>
      <Button
        type="button"
        variant={mode === 'FIRST' ? 'default' : 'outline'}
        size={mode === 'FIRST' ? 'default' : 'sm'}
        onClick={() => handleOpenChange(true)}
      >
        <TriggerIcon className="size-4" />
        {trigger}
      </Button>
      <Dialog open={open} onOpenChange={handleOpenChange}>
        <DialogContent className="sm:max-w-lg" closeOnClickOutside={!sending}>
          <DialogHeader>
            <DialogTitle>{title}</DialogTitle>
            <DialogDescription className="sr-only">
              {followup ? tf('description') : t('description')}
            </DialogDescription>
          </DialogHeader>
          <div className="flex flex-col gap-y-4">
            {open && quoteId ? (
              <SendClientForm
                quoteId={quoteId}
                branchId={branchId}
                suggestion={
                  detail.name_suggestion && detail.quote?.client_id
                    ? {
                        rfqId: detail.rfq.id,
                        clientId: detail.quote.client_id,
                        branchId,
                        suggestion: detail.name_suggestion,
                      }
                    : undefined
                }
                disabled={sending}
                locked={detail.rfq.channel.toLowerCase() === 'webapp'}
                readOnly={mode !== 'FIRST'}
                hideTags={mode !== 'FIRST'}
                onChange={setClientSelection}
                onReadyChange={setClientReady}
                onAssociationRefreshed={invalidatePreset}
                loadingDestinations={!initialPresetReady || loadingTemplate}
                onContactsChange={adoptContacts}
              />
            ) : null}
            {clientReady && initialPresetReady && !ready && !loadingTemplate ? (
              <Spinner size="sm" label={t('loadingDestinations')} />
            ) : null}
            <div className={ready ? 'flex flex-col gap-y-4' : 'hidden'}>
              {followup ? (
                <div className="flex flex-col gap-y-3">
                  {editing ? (
                    <Textarea
                      aria-label={tf('draft.label')}
                      maxLength={2000}
                      value={draft}
                      disabled={sending || loadingTemplate}
                      onChange={(e) => setDraft(e.target.value)}
                    />
                  ) : (
                    <p className="whitespace-pre-wrap text-paragraph-sm">
                      {loadingTemplate ? tf('loading') : draft}
                    </p>
                  )}
                  <div className="flex flex-wrap items-center gap-2">
                    <Button
                      variant="outline"
                      size="sm"
                      disabled={sending || loadingTemplate}
                      onClick={() => setEditing((v) => !v)}
                    >
                      {tf(editing ? 'doneEditing' : 'edit')}
                    </Button>
                    <CopyButton
                      value={draft}
                      labels={{ copy: tf('draft.copy'), copied: tf('draft.copied') }}
                      onCopyError={() => toast.error(tf('draft.copyFailed'))}
                    />
                    {!templateConfigured && isAdmin ? (
                      <Button asChild variant="outline" size="sm">
                        <Link href={ROUTES.accountSettings + '#followup-template'}>
                          {tf('configure')}
                        </Link>
                      </Button>
                    ) : null}
                  </div>
                </div>
              ) : null}
              {allUsed ? <Callout tone="info">{t('allUsed')}</Callout> : null}
              <fieldset disabled={sending || preset === null} className="flex flex-col gap-y-4">
                <DestinationField
                  kind="whatsapp"
                  checked={selection.whatsapp}
                  values={selection.phones}
                  options={phoneOptions}
                  used={usedPhones}
                  onCheckedChange={(whatsapp) => update({ whatsapp })}
                  onValuesChange={(phones) => update({ phones })}
                />
                <DestinationField
                  kind="email"
                  checked={selection.email}
                  values={selection.emails}
                  options={emailOptions}
                  used={usedEmails}
                  onCheckedChange={(email) => update({ email })}
                  onValuesChange={(emails) => update({ emails })}
                />
                {selection.email && branchMissesEmail ? (
                  <SetupNotice issue="BRANCH_EMAIL" isAdmin={isAdmin} />
                ) : null}
                {preset && preset.source !== 'NONE' && mode !== 'OTHER_MEDIUM' ? (
                  <p className="text-paragraph-xs text-foreground-muted">
                    {t(`presetSource.${preset.source}`)}
                  </p>
                ) : null}
              </fieldset>
            </div>
            {!followup ? (
              <div className="flex items-center justify-between p-3 bg-sunken rounded-lg text-paragraph-sm">
                <span>{formatRfqReference(detail.rfq.quote_number) ?? t('numberPending')}</span>
                <span>{fmt.currency(detail.version?.total ?? '0')}</span>
              </div>
            ) : null}
          </div>
          <DialogFooter>
            <Button variant="outline" disabled={sending} onClick={() => handleOpenChange(false)}>
              {t('cancel')}
            </Button>
            <PendingButton
              pending={sending}
              pendingLabel={t('sending')}
              disabled={!canSend}
              onClick={handleSend}
            >
              <SendIcon className="size-4" />
              {followup ? tf('confirmSend') : t('send')}
            </PendingButton>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  );
}

interface DestinationFieldProps {
  kind: 'whatsapp' | 'email';
  checked: boolean;
  values: string[];
  options: string[];
  used: string[];
  onCheckedChange: (checked: boolean) => void;
  onValuesChange: (values: string[]) => void;
}

/*
 * One medium: its checkbox, then a single field while there is at most one known value, or a
 * multi-select of the known ones. Either way a new number or address can be added, and with several
 * known a hint says only the selected ones receive it. A medium this cycle already reached shows
 * where it went instead of an editable field.
 */
function DestinationField({
  kind,
  checked,
  values,
  options,
  used,
  onCheckedChange,
  onValuesChange,
}: DestinationFieldProps) {
  const t = useTranslations('rfqs.detail.send');
  const tPhone = useTranslations('common.phone');
  const [adding, setAdding] = useState(false);
  const [draft, setDraft] = useState('');
  const whatsapp = kind === 'whatsapp';
  const id = `send-${kind}`;
  const label = t(whatsapp ? 'phoneLabel' : 'emailLabel');
  const valid = (value: string) =>
    whatsapp ? isValidPhoneNumber(value) : EMAIL_PATTERN.test(value.trim());
  const multiple = options.length > 1 || values.length > 1;
  const available = [...new Set([...values, ...options])];
  const Icon = whatsapp ? MessageCircleIcon : MailIcon;
  const filled = Boolean(values[0]);
  const canAdd = values.length > 0 && values.every(valid);
  const landlineNotice = {
    message: tPhone('landline'),
    action: (mobile: string) => tPhone('useMobile', { number: mobile }),
  };

  function remove(value: string) {
    const remaining = values.filter((selected) => selected !== value);
    onValuesChange(remaining);
    if (remaining.length === 0) onCheckedChange(false);
  }

  function add() {
    const value = draft.trim();
    if (!valid(value)) return;
    onValuesChange([...new Set([...values, value])]);
    onCheckedChange(true);
    setDraft('');
    setAdding(false);
  }

  return (
    <div className="flex flex-col gap-y-2">
      <Label className="flex items-center gap-x-2">
        <Checkbox
          checked={checked && used.length === 0}
          disabled={used.length > 0}
          onCheckedChange={(v) => onCheckedChange(v === true)}
        />
        <Icon aria-hidden="true" className="size-4" />
        {t(whatsapp ? 'sendWhatsApp' : 'alsoEmail')}
      </Label>
      {used.length > 0 ? (
        <p className="text-paragraph-xs text-foreground-muted">
          {t('usedOn', { destinations: used.join(', ') })}
        </p>
      ) : (
        <>
          {multiple ? (
            <MultiCombobox
              id={id}
              values={values}
              onValuesChange={onValuesChange}
              options={available.map((value) => ({ value, label: value }))}
              placeholder={label}
              summaryLabel={(count) => t('selectedRecipients', { count })}
              clearLabel={t('clearRecipients')}
              aria-label={label}
            />
          ) : (
            <div className="flex items-start gap-x-2">
              <div className="min-w-0 flex-1">
                {whatsapp ? (
                  <PhoneInput
                    id={id}
                    value={values[0] ?? ''}
                    onChange={(v) => onValuesChange(v ? [v] : [])}
                    aria-label={label}
                    countryLabel={tPhone('country')}
                    countrySearchPlaceholder={tPhone('countrySearch')}
                    countryEmptyLabel={tPhone('countryEmpty')}
                    landlineNotice={landlineNotice}
                  />
                ) : (
                  <Input
                    id={id}
                    type="email"
                    value={values[0] ?? ''}
                    onChange={(e) => onValuesChange(e.target.value ? [e.target.value] : [])}
                    aria-label={label}
                    placeholder={t('emailPlaceholder')}
                  />
                )}
              </div>
              <RowActionButton
                icon={XIcon}
                label={t('removeRecipient')}
                tabIndex={filled ? 0 : -1}
                aria-hidden={filled ? undefined : true}
                className={cn(
                  'transition-[color,background-color,opacity,scale] duration-150 ease-out-soft',
                  filled ? 'scale-100 opacity-100' : 'pointer-events-none scale-75 opacity-0',
                )}
                onClick={() => {
                  if (!filled) return;
                  remove(values[0]!);
                  document.getElementById(id)?.focus();
                }}
              />
            </div>
          )}
          {multiple && values.length > 0 ? (
            <ul className="flex flex-wrap gap-1">
              {values.map((value) => (
                <li
                  key={value}
                  className="flex min-w-0 items-center gap-x-1 rounded-md bg-sunken pl-2"
                >
                  <span className="min-w-0 wrap-anywhere text-paragraph-xs">{value}</span>
                  <RowActionButton
                    icon={XIcon}
                    label={t('removeNamedRecipient', { value })}
                    onClick={() => remove(value)}
                  />
                </li>
              ))}
            </ul>
          ) : null}
          {multiple ? (
            <p className="text-paragraph-xs text-foreground-muted">
              {t('onlySelected', { selected: values.length, total: available.length })}
            </p>
          ) : null}
          {adding ? (
            <div className="flex items-start gap-x-2">
              <div className="min-w-0 flex-1">
                {whatsapp ? (
                  <PhoneInput
                    value={draft}
                    onChange={setDraft}
                    aria-label={t('addPhone')}
                    countryLabel={tPhone('country')}
                    countrySearchPlaceholder={tPhone('countrySearch')}
                    countryEmptyLabel={tPhone('countryEmpty')}
                    landlineNotice={landlineNotice}
                  />
                ) : (
                  <Input
                    type="email"
                    value={draft}
                    onChange={(e) => setDraft(e.target.value)}
                    aria-label={t('addEmail')}
                    placeholder={t('emailPlaceholder')}
                  />
                )}
              </div>
              <Button variant="outline" disabled={!valid(draft)} onClick={add}>
                {t('add')}
              </Button>
            </div>
          ) : (
            <Button
              variant="ghost"
              size="sm"
              className={cn('self-start', !canAdd && 'invisible')}
              tabIndex={canAdd ? 0 : -1}
              aria-hidden={canAdd ? undefined : true}
              onClick={() => canAdd && setAdding(true)}
            >
              {t(whatsapp ? 'addPhone' : 'addEmail')}
            </Button>
          )}
        </>
      )}
    </div>
  );
}
