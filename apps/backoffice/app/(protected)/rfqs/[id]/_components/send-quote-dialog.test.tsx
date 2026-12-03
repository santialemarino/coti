import { fireEvent, render, waitFor, type RenderResult } from '@testing-library/react';
import { NextIntlClientProvider } from 'next-intl';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import {
  getClientDirectory,
  getQuoteClientAssociation,
  renameClient,
} from '@/lib/api/clients-client';
import { ApiError } from '@/lib/api/errors';
import type {
  QuoteDeliveryMode,
  QuoteDeliveryPreset,
  QuoteDeliveryResponse,
  QuoteSendResponse,
  RfqDetailResponse,
} from '@/lib/api/rfqs';
import { draftQuoteFollowup, fetchDeliveryPreset, sendQuote } from '@/lib/api/rfqs-client';
import messages from '@/translations/es.json';
import { initialSelection, SendQuoteDialog } from './send-quote-dialog';

vi.mock('@/lib/api/clients-client', () => ({
  getClientDirectory: vi.fn(),
  renameClient: vi.fn(),
  getQuoteClientAssociation: vi.fn(),
}));
vi.mock('next/navigation', async (importOriginal) => ({
  ...(await importOriginal<typeof import('next/navigation')>()),
  useRouter: () => ({ refresh: vi.fn() }),
}));
vi.mock('@/hooks/use-pending-router', () => ({ usePendingRouter: () => ({ push: vi.fn() }) }));
vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn(), warning: vi.fn() } }));
vi.mock('@/lib/api/rfqs-client', () => ({
  sendQuote: vi.fn(),
  draftQuoteFollowup: vi.fn(),
  fetchDeliveryPreset: vi.fn(),
}));
vi.mock('@/app/(protected)/rfqs/_components/rfq-list-context', () => ({
  useRfqList: () => ({ isAdmin: true }),
}));

const { toast } = await import('sonner');

const copy = messages.rfqs.detail.send;

const BASE_TIME = '2026-09-07T20:45:00.000Z';
const BRANCH_ID = 'b0000000-0000-4000-8000-000000000001';
const RFQ_ID = '10000000-0000-4000-8000-000000000002';
const QUOTE_ID = '20000000-0000-4000-8000-000000000002';
const VERSION_ID = '30000000-0000-4000-8000-000000000002';
const SELLER_ID = '50000000-0000-4000-8000-000000000001';
const PHONE = '+5491155550101';
const WHATSAPP_URL = 'https://coti.app/quotes/wa-token-a';

const writeText = vi.hoisted(() => vi.fn().mockResolvedValue(undefined));

function makeDetail(inboundWhatsAppPhone: string | null = null): RfqDetailResponse {
  return {
    rfq: {
      id: RFQ_ID,
      quote_id: QUOTE_ID,
      quote_number: 7,
      client: 'Constructora',
      created_at: BASE_TIME,
      waiting_since: BASE_TIME,
      last_activity_at: BASE_TIME,
      stale: false,
      channel: 'manual_entry',
      seller_id: SELLER_ID,
      seller: 'Admin Dev',
      branch: 'Villa Bosch',
      branch_id: BRANCH_ID,
      item_count: 1,
      review_count: 0,
      total: '390000.00',
      status: 'QUOTED',
      needs_followup: false,
      followup_flagged_at: null,
      paid_at: null,
      paid_by: null,
      invoice_waived_at: null,
      invoice_waived_by: null,
      invoiced: false,
      invoice_pending: false,
      sale_complete: false,
      archived_at: null,
    },
    inbound_whatsapp_phone: inboundWhatsAppPhone,
    inbound_email: null,
    quote: {
      id: QUOTE_ID,
      branch_id: BRANCH_ID,
      client_id: null,
      rfq_id: RFQ_ID,
      seller_id: SELLER_ID,
      current_version_id: VERSION_ID,
      current_status: 'QUOTED',
      expires_at: null,
      archived_at: null,
      needs_followup: false,
      followup_flagged_at: null,
      created_at: BASE_TIME,
      updated_at: BASE_TIME,
      paid_at: null,
      paid_by_user_id: null,
      invoice_waived_at: null,
      invoice_waived_by_user_id: null,
    },
    version: {
      id: VERSION_ID,
      quote_id: QUOTE_ID,
      author_id: SELLER_ID,
      version_number: 1,
      total: '390000.00',
      is_immutable: false,
      comment: null,
      created_at: BASE_TIME,
    },
    items: [],
    alternatives: {},
    rfq_status_history: [],
    quote_status_history: [],
    deliveries: [],
    discounts: [],
  };
}

function delivery(overrides: Partial<QuoteDeliveryResponse>): QuoteDeliveryResponse {
  return {
    id: 'd-1',
    channel: 'whatsapp',
    destination: PHONE,
    tracking_status: 'SENT',
    public_url: WHATSAPP_URL,
    sent_at: BASE_TIME,
    ...overrides,
  };
}

function sentResult(deliveries: QuoteDeliveryResponse[]): QuoteSendResponse {
  return {
    quote_id: QUOTE_ID,
    version_id: VERSION_ID,
    current_status: 'SENT',
    expires_at: '2026-09-22T12:00:00Z',
    deliveries,
  };
}

function renderDialog(
  inboundWhatsAppPhone: string | null = null,
  detail = makeDetail(inboundWhatsAppPhone),
  mode: QuoteDeliveryMode = 'FIRST',
) {
  return render(
    <NextIntlClientProvider
      locale="es"
      messages={messages}
      timeZone="America/Argentina/Buenos_Aires"
    >
      <SendQuoteDialog
        mode={mode}
        detail={detail}
        branchId={BRANCH_ID}
        onSent={vi.fn().mockResolvedValue(undefined)}
      />
    </NextIntlClientProvider>,
  );
}

function openDialog(view: RenderResult, mode: Exclude<QuoteDeliveryMode, 'FOLLOWUP'> = 'FIRST') {
  fireEvent.click(view.getByRole('button', { name: copy.modes[mode].trigger }));
}

function preset(overrides: Partial<QuoteDeliveryPreset> = {}): QuoteDeliveryPreset {
  return { source: 'NONE', phones: [], emails: [], usedPhones: [], usedEmails: [], ...overrides };
}

const client = {
  id: 'client-1',
  taxId: null,
  name: 'Constructora',
  phone: PHONE,
  email: 'compras@example.test',
  originChannel: null,
  notes: null,
  createdAt: BASE_TIME,
  updatedAt: BASE_TIME,
};
function association(
  overrides: Partial<
    Omit<typeof client, 'phone' | 'email'> & { phone: string | null; email: string | null }
  > = {},
) {
  return {
    currentClient: {
      registered: false,
      client: { ...client, ...overrides },
      tags: [],
    },
    suggestions: [],
    availableTags: [],
    contactHints: { name: null, phone: null, email: null },
  };
}
beforeEach(() => {
  vi.resetAllMocks();
  vi.mocked(getClientDirectory).mockResolvedValue([]);
  vi.mocked(getQuoteClientAssociation).mockResolvedValue(association());
  vi.mocked(sendQuote).mockResolvedValue(sentResult([delivery({ channel: 'WHATSAPP' })]));
  vi.mocked(fetchDeliveryPreset).mockResolvedValue(preset());
  vi.mocked(draftQuoteFollowup).mockResolvedValue({
    message: 'Mensaje de seguimiento',
    templateConfigured: false,
  });
  Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } });
});
afterEach(() => vi.unstubAllGlobals());
async function ready(view: RenderResult) {
  await waitFor(() =>
    expect(
      view
        .getByRole('dialog')
        .querySelector('[data-slot=dialog-footer] button:last-child')
        ?.hasAttribute('disabled'),
    ).toBe(false),
  );
}
async function submit(view: RenderResult) {
  await ready(view);
  fireEvent.click(
    view.getByRole('button', {
      name: view.queryByRole('button', { name: messages.rfqs.detail.callouts.followup.confirmSend })
        ? messages.rfqs.detail.callouts.followup.confirmSend
        : copy.send,
    }),
  );
  await waitFor(() => expect(sendQuote).toHaveBeenCalled());
}

it('keeps typed destinations while the seller reviews a newer revision', async () => {
  const detail = makeDetail();
  detail.quote!.client_id = client.id;
  const onSent = vi.fn().mockResolvedValue(undefined);
  const dialog = (revision: number) => (
    <NextIntlClientProvider
      locale="es"
      messages={messages}
      timeZone="America/Argentina/Buenos_Aires"
    >
      <SendQuoteDialog detail={{ ...detail, revision }} branchId={BRANCH_ID} onSent={onSent} />
    </NextIntlClientProvider>
  );
  vi.mocked(sendQuote).mockRejectedValueOnce(new ApiError('ORDER_CHANGED', 409));
  const view = render(dialog(4));
  openDialog(view);
  await ready(view);
  fireEvent.click(view.getByRole('button', { name: copy.addEmail }));
  fireEvent.change(view.getByLabelText(copy.addEmail), { target: { value: 'otro@example.test' } });
  fireEvent.click(view.getByRole('button', { name: copy.add }));
  await submit(view);
  await waitFor(() => expect(view.queryByRole('dialog')).toBeNull());
  expect(onSent).toHaveBeenCalledTimes(1);
  expect(vi.mocked(sendQuote).mock.calls[0]?.[4]).toEqual({ revision: 4, versionId: VERSION_ID });

  view.rerender(dialog(5));
  openDialog(view);
  expect(await view.findByRole('button', { name: 'Quitar otro@example.test' })).toBeTruthy();
  await submit(view);
  await waitFor(() => expect(sendQuote).toHaveBeenCalledTimes(2));
  expect(vi.mocked(sendQuote).mock.calls[1]?.[2].recipientEmails).toContain('otro@example.test');
  expect(vi.mocked(sendQuote).mock.calls[1]?.[4]).toEqual({ revision: 5, versionId: VERSION_ID });
});

describe('seller delivery destinations', () => {
  it('removes an added email directly in the send dialog', async () => {
    const view = renderDialog();
    openDialog(view);
    await ready(view);
    fireEvent.click(view.getByRole('button', { name: copy.addEmail }));
    fireEvent.change(view.getByLabelText(copy.addEmail), {
      target: { value: 'otro@example.test' },
    });
    fireEvent.click(view.getByRole('button', { name: copy.add }));
    fireEvent.click(await view.findByRole('button', { name: 'Quitar otro@example.test' }));
    await submit(view);
    expect(sendQuote).toHaveBeenCalledWith(
      QUOTE_ID,
      BRANCH_ID,
      expect.objectContaining({ recipientEmails: [client.email] }),
      expect.any(String),
    );
  });
  it('prefills both saved contacts and selects WhatsApp alone', async () => {
    const view = renderDialog();
    openDialog(view);
    await ready(view);
    expect(
      view.getByRole('checkbox', { name: copy.sendWhatsApp }).getAttribute('aria-checked'),
    ).toBe('true');
    expect(view.getByRole('checkbox', { name: copy.alsoEmail }).getAttribute('aria-checked')).toBe(
      'false',
    );
    expect((view.getByLabelText(copy.emailLabel) as HTMLInputElement).value).toBe(client.email);
    await submit(view);
    expect(sendQuote).toHaveBeenCalledWith(
      QUOTE_ID,
      BRANCH_ID,
      expect.objectContaining({ recipientPhones: [PHONE], recipientEmails: [] }),
      expect.any(String),
    );
  });
  it('chooses email when the client has no phone', async () => {
    vi.mocked(getQuoteClientAssociation).mockResolvedValue(association({ phone: null }));
    const view = renderDialog();
    openDialog(view);
    await ready(view);
    expect(
      view.getByRole('checkbox', { name: copy.sendWhatsApp }).getAttribute('aria-checked'),
    ).toBe('false');
    expect(view.getByRole('checkbox', { name: copy.alsoEmail }).getAttribute('aria-checked')).toBe(
      'true',
    );
  });
  it('leaves every channel unchecked when no contact exists', async () => {
    vi.mocked(getQuoteClientAssociation).mockResolvedValue(
      association({ phone: null, email: null }),
    );
    const view = renderDialog();
    openDialog(view);
    await view.findByText(client.name);
    expect(
      view.getByRole('checkbox', { name: copy.sendWhatsApp }).getAttribute('aria-checked'),
    ).toBe('false');
    expect(view.getByRole('checkbox', { name: copy.alsoEmail }).getAttribute('aria-checked')).toBe(
      'false',
    );
    expect(view.getByRole('button', { name: copy.send }).hasAttribute('disabled')).toBe(true);
  });
  it('disables every medium the send cycle reached and points to «Reenviar»', async () => {
    vi.mocked(fetchDeliveryPreset).mockResolvedValue(
      preset({ usedPhones: [PHONE], usedEmails: [client.email!] }),
    );
    const view = renderDialog(null, makeDetail(), 'OTHER_MEDIUM');
    openDialog(view, 'OTHER_MEDIUM');
    await view.findByText(client.name);
    await view.findByText(copy.allUsed);
    for (const channel of [copy.sendWhatsApp, copy.alsoEmail]) {
      const box = view.getByRole('checkbox', { name: new RegExp(channel) });
      expect(box.hasAttribute('disabled')).toBe(true);
      expect(box.getAttribute('aria-checked')).toBe('false');
    }
    expect(view.getByText(copy.usedOn.replace('{destinations}', PHONE))).toBeTruthy();
    expect(view.getByRole('button', { name: copy.send }).hasAttribute('disabled')).toBe(true);
  });
  it('offers the medium the cycle did not reach and sends it as another medium', async () => {
    vi.mocked(fetchDeliveryPreset).mockResolvedValue(preset({ usedPhones: [PHONE] }));
    const view = renderDialog(null, makeDetail(), 'OTHER_MEDIUM');
    openDialog(view, 'OTHER_MEDIUM');
    await ready(view);
    expect(view.getByRole('checkbox', { name: copy.alsoEmail }).getAttribute('aria-checked')).toBe(
      'true',
    );
    await submit(view);
    expect(fetchDeliveryPreset).toHaveBeenCalledWith(QUOTE_ID, BRANCH_ID, 'OTHER_MEDIUM', null);
    expect(sendQuote).toHaveBeenCalledWith(
      QUOTE_ID,
      BRANCH_ID,
      expect.objectContaining({
        mode: 'OTHER_MEDIUM',
        recipientPhones: [],
        recipientEmails: [client.email],
        clientAssociation: undefined,
      }),
      expect.any(String),
    );
  });
  it('preselects exactly the destinations of the previous version and says so', async () => {
    const earlier = '+5491155550999';
    vi.mocked(fetchDeliveryPreset).mockResolvedValue(
      preset({ source: 'PREVIOUS_VERSION', phones: [earlier], emails: [client.email!] }),
    );
    const view = renderDialog();
    openDialog(view);
    await ready(view);
    expect(view.getByText(copy.presetSource.PREVIOUS_VERSION)).toBeTruthy();
    for (const channel of [copy.sendWhatsApp, copy.alsoEmail]) {
      expect(view.getByRole('checkbox', { name: channel }).getAttribute('aria-checked')).toBe(
        'true',
      );
    }
    await submit(view);
    expect(sendQuote).toHaveBeenCalledWith(
      QUOTE_ID,
      BRANCH_ID,
      expect.objectContaining({
        mode: 'FIRST',
        recipientPhones: [earlier],
        recipientEmails: [client.email],
      }),
      expect.any(String),
    );
  });
  it('asks the preset of the client chosen in the dialog', async () => {
    const view = renderDialog();
    openDialog(view);
    await ready(view);
    await waitFor(() =>
      expect(fetchDeliveryPreset).toHaveBeenLastCalledWith(QUOTE_ID, BRANCH_ID, 'FIRST', client.id),
    );
  });
  it('resends to what the cycle reached, all media open', async () => {
    vi.mocked(fetchDeliveryPreset).mockResolvedValue(
      preset({ source: 'VERSION', phones: [PHONE], usedPhones: [PHONE] }),
    );
    const view = renderDialog(null, makeDetail(), 'RESEND');
    openDialog(view, 'RESEND');
    await ready(view);
    expect(view.getByRole('checkbox', { name: copy.sendWhatsApp }).hasAttribute('disabled')).toBe(
      false,
    );
    await submit(view);
    expect(sendQuote).toHaveBeenCalledWith(
      QUOTE_ID,
      BRANCH_ID,
      expect.objectContaining({ mode: 'RESEND', recipientPhones: [PHONE] }),
      expect.any(String),
    );
  });
  it('supports selecting several destinations of one channel', async () => {
    vi.mocked(getQuoteClientAssociation).mockResolvedValue({
      ...association(),
      currentClient: {
        registered: false,
        client: {
          ...client,
          contacts: [
            { kind: 'EMAIL', value: client.email!, primary: true },
            { kind: 'EMAIL', value: 'otro@example.test', primary: false },
          ],
        },
        tags: [],
      },
    });
    const view = renderDialog();
    openDialog(view);
    await ready(view);
    fireEvent.click(view.getByRole('checkbox', { name: copy.alsoEmail }));
    fireEvent.click(view.getByRole('combobox', { name: copy.emailLabel }));
    fireEvent.click(view.getByRole('option', { name: 'otro@example.test' }));
    fireEvent.keyDown(view.getByRole('combobox', { name: copy.emailLabel }), { key: 'Escape' });
    await submit(view);
    expect(sendQuote).toHaveBeenCalledWith(
      QUOTE_ID,
      BRANCH_ID,
      expect.objectContaining({ recipientEmails: [client.email, 'otro@example.test'] }),
      expect.any(String),
    );
  });
  it('keeps an idempotency key when the same request is retried after a network error', async () => {
    vi.mocked(sendQuote).mockRejectedValueOnce(new Error('offline'));
    const view = renderDialog();
    openDialog(view);
    await submit(view);
    await waitFor(() => expect(toast.error).toHaveBeenCalled());
    const key = vi.mocked(sendQuote).mock.calls[0]![3];
    await ready(view);
    // The pending label lingers in the button until its width animation ends, which jsdom never runs.
    fireEvent.click(
      view.getByRole('dialog').querySelector('[data-slot=dialog-footer] button:last-child')!,
    );
    await waitFor(() => expect(sendQuote).toHaveBeenCalledTimes(2));
    expect(vi.mocked(sendQuote).mock.calls[1]![3]).toBe(key);
  });
  it('reports partial delivery without hiding the successful channel', async () => {
    vi.mocked(sendQuote).mockResolvedValue(
      sentResult([
        delivery({ channel: 'WHATSAPP' }),
        delivery({ channel: 'EMAIL', tracking_status: 'FAILED' }),
      ]),
    );
    const view = renderDialog();
    openDialog(view);
    await submit(view);
    await waitFor(() => expect(toast.warning).toHaveBeenCalled());
  });
  it('does not expose the customer-only URL', async () => {
    const view = renderDialog();
    openDialog(view);
    await submit(view);
    expect(view.queryByText(WHATSAPP_URL)).toBeNull();
  });
});

describe('initialSelection', () => {
  const both = { phones: [PHONE], emails: [client.email!] };
  const cases: [
    string,
    Parameters<typeof initialSelection>,
    ReturnType<typeof initialSelection>,
  ][] = [
    [
      'WhatsApp alone when both are known, email still prefilled',
      [both, preset(), 'FIRST'],
      { ...both, whatsapp: true, email: false },
    ],
    [
      'email when only email is known',
      [{ phones: [], emails: both.emails }, preset(), 'FIRST'],
      { phones: [], emails: both.emails, whatsapp: false, email: true },
    ],
    [
      'nothing checked without data',
      [{ phones: [], emails: [] }, preset(), 'FIRST'],
      { phones: [], emails: [], whatsapp: false, email: false },
    ],
    [
      'a preset selects exactly what it names',
      [both, preset({ source: 'CLIENT_LAST', emails: ['otro@example.test'] }), 'FIRST'],
      { phones: [], emails: ['otro@example.test'], whatsapp: false, email: true },
    ],
    [
      'another medium skips the used one',
      [both, preset({ usedPhones: [PHONE] }), 'OTHER_MEDIUM'],
      { ...both, whatsapp: false, email: true },
    ],
  ];
  it.each(cases)('%s', (_, args, want) => {
    expect(initialSelection(...args)).toEqual(want);
  });
});

describe('seller-confirmed follow-up', () => {
  it('loads a deterministic template and sends only after confirmation, with the original recipients selected', async () => {
    vi.mocked(fetchDeliveryPreset).mockResolvedValue(
      preset({ source: 'VERSION', emails: [client.email!], usedEmails: [client.email!] }),
    );
    const view = renderDialog(null, makeDetail(), 'FOLLOWUP');
    fireEvent.click(
      view.getByRole('button', { name: messages.rfqs.detail.callouts.followup.send }),
    );
    await ready(view);
    expect(sendQuote).not.toHaveBeenCalled();
    expect(view.getByRole('checkbox', { name: copy.alsoEmail }).getAttribute('aria-checked')).toBe(
      'true',
    );
    expect(
      view.getByRole('checkbox', { name: copy.sendWhatsApp }).getAttribute('aria-checked'),
    ).toBe('false');
    fireEvent.click(
      view.getByRole('button', { name: messages.rfqs.detail.callouts.followup.edit }),
    );
    fireEvent.change(
      view.getByRole('textbox', { name: messages.rfqs.detail.callouts.followup.draft.label }),
      { target: { value: 'Mensaje personalizado' } },
    );
    await submit(view);
    expect(sendQuote).toHaveBeenCalledWith(
      QUOTE_ID,
      BRANCH_ID,
      expect.objectContaining({
        mode: 'FOLLOWUP',
        recipientEmails: [client.email],
        followupMessage: 'Mensaje personalizado',
      }),
      expect.any(String),
    );
  });
  it('shows the client read-only and never offers to create one after the first send', async () => {
    vi.mocked(getQuoteClientAssociation).mockResolvedValue({
      ...association(),
      currentClient: null,
    });
    const view = renderDialog(null, makeDetail(), 'FOLLOWUP');
    fireEvent.click(
      view.getByRole('button', { name: messages.rfqs.detail.callouts.followup.send }),
    );
    expect(await view.findByText(copy.clientNone)).toBeTruthy();
    expect(view.queryByRole('button', { name: copy.clientNew })).toBeNull();
    expect(view.queryByRole('combobox', { name: copy.clientTitle })).toBeNull();
  });
  it('offers configuration only while the account has never customized its template', async () => {
    vi.mocked(draftQuoteFollowup).mockResolvedValue({
      message: 'Personalizado',
      templateConfigured: true,
    });
    const view = renderDialog(null, makeDetail(), 'FOLLOWUP');
    fireEvent.click(
      view.getByRole('button', { name: messages.rfqs.detail.callouts.followup.send }),
    );
    await ready(view);
    expect(
      view.queryByRole('link', { name: messages.rfqs.detail.callouts.followup.configure }),
    ).toBeNull();
  });
});

it('reloads the delivery preset after completing the client and waits before sending', async () => {
  let finish!: (value: QuoteDeliveryPreset) => void;
  vi.mocked(getQuoteClientAssociation)
    .mockResolvedValueOnce(association())
    .mockResolvedValue(association({ name: 'Corrected name' }));
  vi.mocked(renameClient).mockResolvedValue({ ...client, name: 'Corrected name' });
  vi.mocked(fetchDeliveryPreset)
    .mockResolvedValueOnce(preset())
    .mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          finish = resolve;
        }),
    );
  const view = renderDialog();
  openDialog(view);
  await ready(view);
  fireEvent.click(view.getByRole('button', { name: copy.clientComplete }));
  fireEvent.change(await view.findByRole('textbox', { name: copy.clientCompleteName }), {
    target: { value: 'Corrected name' },
  });
  fireEvent.click(view.getByRole('button', { name: copy.clientCompleteSave }));
  await waitFor(() => expect(fetchDeliveryPreset).toHaveBeenCalledTimes(2));
  expect(sendQuote).not.toHaveBeenCalled();
  const sendButton = view.getByRole('button', { name: copy.send });
  expect((sendButton as HTMLButtonElement).disabled).toBe(true);
  finish(preset());
  await ready(view);
  await submit(view);
  expect(vi.mocked(sendQuote).mock.calls[0]?.[2].clientAssociation?.clientId).toBe('client-1');
});

it.each(['FIRST', 'RESEND'] as const)(
  'loads the preset in parallel with an unresolved association for %s',
  async (mode) => {
    let finish!: (value: ReturnType<typeof association>) => void;
    vi.mocked(getQuoteClientAssociation).mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          finish = resolve;
        }),
    );
    const detail = makeDetail();
    detail.quote!.client_id = 'client-1';
    const view = renderDialog(null, detail, mode);
    openDialog(view, mode);
    await waitFor(() =>
      expect(fetchDeliveryPreset).toHaveBeenCalledWith(
        QUOTE_ID,
        BRANCH_ID,
        mode,
        mode === 'FIRST' ? 'client-1' : null,
      ),
    );
    expect(view.getByRole('button', { name: copy.send }).hasAttribute('disabled')).toBe(true);
    finish(association());
    await ready(view);
    expect(fetchDeliveryPreset).toHaveBeenCalledTimes(1);
    expect(getClientDirectory).not.toHaveBeenCalled();
  },
);

it('waits for the first client choice when the order has no client', async () => {
  let finish!: (value: ReturnType<typeof association>) => void;
  vi.mocked(getQuoteClientAssociation).mockImplementationOnce(
    () =>
      new Promise((resolve) => {
        finish = resolve;
      }),
  );
  const view = renderDialog();
  openDialog(view);
  expect(fetchDeliveryPreset).not.toHaveBeenCalled();
  finish(association());
  await ready(view);
  expect(fetchDeliveryPreset).toHaveBeenCalledWith(QUOTE_ID, BRANCH_ID, 'FIRST', 'client-1');
});

it('keeps the clear slot and add-another line mounted while an email is typed and cleared', async () => {
  vi.mocked(getQuoteClientAssociation).mockResolvedValue(association({ phone: null, email: null }));
  const view = renderDialog();
  openDialog(view);
  await waitFor(() => expect(fetchDeliveryPreset).toHaveBeenCalled());
  const input = await view.findByRole('textbox', { name: copy.emailLabel });
  const clear = view.getAllByLabelText(copy.removeRecipient)[1]!;
  const add = view.getByText(copy.addEmail, { selector: 'button' });
  expect(clear.getAttribute('tabindex')).toBe('-1');
  expect(clear.getAttribute('aria-hidden')).toBe('true');
  expect(add.getAttribute('tabindex')).toBe('-1');
  fireEvent.change(input, { target: { value: 'buyer@example.test' } });
  expect(clear.getAttribute('tabindex')).toBe('0');
  expect(clear.getAttribute('aria-hidden')).toBeNull();
  expect(view.getByRole('button', { name: copy.addEmail })).toBe(add);
  fireEvent.click(clear);
  expect(document.activeElement).toBe(input);
  expect((input as HTMLInputElement).value).toBe('');
  expect(clear.isConnected).toBe(true);
  expect(clear.getAttribute('tabindex')).toBe('-1');
  expect(add.isConnected).toBe(true);
  expect(add.getAttribute('aria-hidden')).toBe('true');
});

it('ignores a preset from a dialog that was closed and reopened', async () => {
  let finish!: (value: QuoteDeliveryPreset) => void;
  vi.mocked(fetchDeliveryPreset)
    .mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          finish = resolve;
        }),
    )
    .mockResolvedValue(preset({ source: 'CLIENT_LAST', emails: ['current@example.test'] }));
  const detail = makeDetail();
  detail.quote!.client_id = 'client-1';
  const view = renderDialog(null, detail);
  openDialog(view);
  await waitFor(() => expect(fetchDeliveryPreset).toHaveBeenCalledTimes(1));
  fireEvent.click(view.getByRole('button', { name: copy.cancel }));
  await waitFor(() => expect(view.queryByRole('dialog')).toBeNull());
  openDialog(view);
  await ready(view);
  finish(preset({ source: 'CLIENT_LAST', emails: ['stale@example.test'] }));
  await submit(view);
  expect(vi.mocked(sendQuote).mock.calls[0]?.[2].recipientEmails).toEqual(['current@example.test']);
});
