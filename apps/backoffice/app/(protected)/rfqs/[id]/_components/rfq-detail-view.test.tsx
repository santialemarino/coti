import { act, fireEvent, render, screen } from '@testing-library/react';
import { NextIntlClientProvider } from 'next-intl';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { RfqListProvider, useRfqList } from '@/app/(protected)/rfqs/_components/rfq-list-context';
import { ApiError } from '@/lib/api/errors';
import type { QuoteItemResponse, RfqDetailResponse, RfqRecord } from '@/lib/api/rfqs';
import messages from '@/translations/es.json';
import { RfqDetailView } from './rfq-detail-view';
import { SendQuoteDialog } from './send-quote-dialog';

const router = vi.hoisted(() => ({
  refresh: vi.fn(),
  push: vi.fn(),
}));

vi.mock('next/navigation', () => ({
  unstable_rethrow: vi.fn(),
  useRouter: () => router,
}));

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn(), info: vi.fn() } }));
vi.mock('@/lib/api/rfqs-client', () => ({
  discardAIChanges: vi.fn(),
  fetchRfqDetail: vi.fn(),
  generateQuote: vi.fn(),
  retryConversationBatch: vi.fn(),
  setQuoteArchived: vi.fn(),
}));
// The send button's presence per status is what these tests exercise; the edit surface and header
// are stubbed out, with the send dialog left as a spy.
vi.mock('./rfq-items-table', () => ({ RfqItemsTable: vi.fn(() => null) }));
vi.mock('@/app/(protected)/rfqs/[id]/_components/combo-suggestions', () => ({
  ComboSuggestions: () => <div data-testid="combo-suggestions" />,
}));
vi.mock('./rfq-summary', () => ({ RfqSummary: () => null }));
vi.mock('./invoice-card', () => ({
  InvoiceCard: ({ readOnly }: { readOnly?: boolean }) => (
    <div data-testid="invoice-card" data-read-only={String(Boolean(readOnly))} />
  ),
}));
vi.mock('./send-quote-dialog', () => ({ SendQuoteDialog: vi.fn(() => null) }));
vi.mock('./sale-closure-card', () => ({
  SaleClosureCard: ({
    readOnly,
    invoicingEnabled,
    paidBy,
  }: {
    readOnly?: boolean;
    invoicingEnabled: boolean;
    paidBy: string | null;
  }) => (
    <div
      data-testid="sale-closure-card"
      data-read-only={String(Boolean(readOnly))}
      data-invoicing={String(invoicingEnabled)}
      data-paid-by={paidBy ?? ''}
    />
  ),
}));

const { toast } = await import('sonner');
const { discardAIChanges, fetchRfqDetail, generateQuote, setQuoteArchived } =
  await import('@/lib/api/rfqs-client');
const { RfqItemsTable } = await import('./rfq-items-table');

const copy = messages.rfqs;

const BASE_TIME = '2026-09-07T20:45:00.000Z';
const BRANCH_ID = 'b0000000-0000-4000-8000-000000000001';
const RFQ_ID = '10000000-0000-4000-8000-000000000002';
const QUOTE_ID = '20000000-0000-4000-8000-000000000002';
const VERSION_ID = '30000000-0000-4000-8000-000000000002';
const SELLER_ID = '50000000-0000-4000-8000-000000000001';

const DRAFT_ITEM: QuoteItemResponse = {
  id: '40000000-0000-4000-8000-000000000001',
  version_id: VERSION_ID,
  product_id: '60000000-0000-4000-8000-000000000001',
  product_code: 'LAD-HUE-12',
  product_name: 'Ladrillo hueco 12x18x33',
  product_unit: 'unidad',
  requested_description: 'ladrillos huecos del 12',
  quantity: '500.00',
  unit: 'unidad',
  unit_price_snapshot: null,
  min_price_snapshot: null,
  subtotal: null,
  confidence_score: '0.9000',
  confidence_level: 'HIGH',
  match_status: 'MATCHED',
  alternatives: [],
  pricing_unavailable: null,
  quantity_rationale: null,
  unit_mismatch: false,
  taught_by_seller: false,
  created_at: BASE_TIME,
};

const PRICED_ITEM: QuoteItemResponse = {
  ...DRAFT_ITEM,
  unit_price_snapshot: '780.00',
  min_price_snapshot: '700.00',
  subtotal: '390000.00',
  confidence_score: null,
  confidence_level: null,
  pricing_unavailable: false,
};

function draftRecord(): RfqRecord {
  return {
    id: RFQ_ID,
    quoteId: QUOTE_ID,
    quoteNumber: 1,
    client: 'Constructora',
    createdAt: BASE_TIME,
    waitingSince: BASE_TIME,
    lastActivityAt: BASE_TIME,
    stale: false,
    channel: 'manual_entry',
    seller: 'Admin Dev',
    sellerId: SELLER_ID,
    branch: 'Villa Bosch',
    branchId: BRANCH_ID,
    itemCount: 1,
    reviewCount: 0,
    status: 'GENERATED',
    needsFollowup: false,
    followupFlaggedAt: null,
    paidAt: null,
    invoiceWaivedAt: null,
    invoiced: false,
    invoicePending: false,
    saleComplete: false,
  };
}

function makeDetail(quoteStatus: string, rfqStatus: string = quoteStatus): RfqDetailResponse {
  const changesRequested =
    quoteStatus === 'CHANGE_REQUESTED'
      ? {
          reason: 'Precio alto',
          lines: [
            {
              change: 'MODIFIED' as const,
              original: {
                description: 'Ladrillo hueco 12x18x33',
                product_name: null,
                quantity: '500.00',
                unit: 'unidad',
                unit_price: '780.00',
              },
              requested: {
                description: 'Ladrillo hueco 12x18x33',
                product_name: null,
                quantity: '500.00',
                unit: 'unidad',
                unit_price: '760.00',
              },
            },
          ],
          discounts: [],
          original_total: '390000.00',
          requested_total: '380000.00',
        }
      : undefined;

  const draft = quoteStatus === 'DRAFT';

  return {
    rfq: {
      id: RFQ_ID,
      quote_id: QUOTE_ID,
      quote_number: 1,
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
      total: draft ? null : '390000.00',
      status: rfqStatus,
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
    inbound_whatsapp_phone: null,
    inbound_email: null,
    quote: {
      id: QUOTE_ID,
      branch_id: BRANCH_ID,
      client_id: null,
      rfq_id: RFQ_ID,
      seller_id: SELLER_ID,
      current_version_id: VERSION_ID,
      current_status: quoteStatus,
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
      total: draft ? '0.00' : '390000.00',
      is_immutable: false,
      comment: null,
      created_at: BASE_TIME,
    },
    items: [draft ? DRAFT_ITEM : PRICED_ITEM],
    alternatives: {},
    rfq_status_history: [],
    quote_status_history: [],
    deliveries: [],
    discounts: [],
    changes_requested: changesRequested,
  };
}

function pricedResponse() {
  const detail = makeDetail('DRAFT', 'GENERATED');

  return {
    quote: {
      ...detail.quote!,
      current_status: 'QUOTED',
      updated_at: '2026-09-07T20:46:00.000Z',
    },
    version: {
      ...detail.version!,
      total: '390000.00',
    },
    items: [PRICED_ITEM],
  };
}

function RecordProbe() {
  const { records } = useRfqList();
  const record = records.find((candidate) => candidate.id === RFQ_ID);

  return (
    <div>
      <output aria-label="record-status">{record?.status}</output>
      <output aria-label="record-total">{record?.total}</output>
      <output aria-label="record-items">{record?.itemCount}</output>
      <output aria-label="record-review">{record?.reviewCount}</output>
    </div>
  );
}

function renderView(
  detail: RfqDetailResponse,
  activeBranchId: string | null = BRANCH_ID,
  invoicingEnabled = true,
) {
  return render(viewTree(detail, activeBranchId, invoicingEnabled));
}

it('shows rejection feedback from its customer action, preserving prior versions', () => {
  const detail = makeDetail('REJECTED');
  detail.version!.comment = 'Internal seller note';
  detail.client_actions = [
    {
      id: 'answer-1',
      version_id: VERSION_ID,
      version_number: 1,
      type: 'REJECT',
      comment: 'Compré en otro proveedor.',
      created_at: BASE_TIME,
      reopened_at: BASE_TIME,
    },
    {
      id: 'answer-2',
      version_id: VERSION_ID,
      version_number: 2,
      type: 'REJECT',
      comment: null,
      created_at: BASE_TIME,
      reopened_at: null,
    },
  ];
  const view = renderView(detail);
  expect(view.queryByText('Compré en otro proveedor.')).toBeNull();
  expect(view.queryByText(/reabierta el/)).toBeNull();
  fireEvent.click(view.getByRole('button', { name: copy.detail.sections.history }));
  expect(view.getByText('Compré en otro proveedor.')).toBeTruthy();
  expect(view.getAllByText(copy.detail.callouts.rejected.noReason).length).toBeGreaterThan(0);
  expect(view.queryByText('Internal seller note')).toBeNull();
  // The seller reactivated the quote after the first answer: it reads as reopened, the second does not.
  expect(view.getAllByText(/reabierta el/)).toHaveLength(1);
});

function viewTree(
  detail: RfqDetailResponse,
  activeBranchId: string | null = BRANCH_ID,
  invoicingEnabled = true,
  queueRecord = draftRecord(),
) {
  return (
    <NextIntlClientProvider
      locale="es"
      messages={messages}
      timeZone="America/Argentina/Buenos_Aires"
    >
      <RfqListProvider
        hasQueue
        records={[queueRecord]}
        activeBranchId={activeBranchId}
        userName="Admin"
        userId="u-admin"
        isAdmin={true}
      >
        <RfqDetailView detail={detail} invoicingEnabled={invoicingEnabled} />
        <RecordProbe />
      </RfqListProvider>
    </NextIntlClientProvider>
  );
}

function dialogPropsFor(status: string) {
  return expect.objectContaining({
    detail: expect.objectContaining({
      quote: expect.objectContaining({ current_status: status }),
    }),
  });
}

// The bottom first send exists only while the quote waits for it; later sends live in the top card.
function sendOffered() {
  return vi
    .mocked(SendQuoteDialog)
    .mock.calls.some(([props]) => (props.mode ?? 'FIRST') === 'FIRST');
}

beforeEach(() => {
  vi.clearAllMocks();
});

it('refreshes a detail when a newer queue revision keeps the same status', async () => {
  const original = { ...makeDetail('DRAFT', 'GENERATED'), revision: 6 };
  const updated = { ...original, revision: 7, items: [] };
  vi.mocked(fetchRfqDetail).mockResolvedValue(updated);
  const view = render(viewTree(original, BRANCH_ID, true, { ...draftRecord(), revision: 6 }));
  expect(fetchRfqDetail).not.toHaveBeenCalled();

  view.rerender(viewTree(original, BRANCH_ID, true, { ...draftRecord(), revision: 7 }));
  await act(async () => {});
  expect(fetchRfqDetail).toHaveBeenCalledWith(RFQ_ID);
  expect(vi.mocked(RfqItemsTable).mock.lastCall?.[0].items).toEqual([]);
});

it('refreshes a received order without a quote when AI generation finishes', async () => {
  vi.useFakeTimers();
  try {
    const pending = makeDetail('DRAFT', 'RECEIVED');
    pending.quote = null;
    pending.version = null;
    pending.items = [];
    const generated = makeDetail('DRAFT', 'GENERATED');
    vi.mocked(fetchRfqDetail).mockResolvedValue(generated);
    renderView(pending);
    expect(vi.mocked(RfqItemsTable).mock.lastCall?.[0].processing).toBe(true);
    await act(() => vi.advanceTimersByTimeAsync(5000));
    expect(fetchRfqDetail).toHaveBeenCalledWith(RFQ_ID);
    expect(vi.mocked(RfqItemsTable).mock.lastCall?.[0].items).toEqual(generated.items);
    expect(vi.mocked(RfqItemsTable).mock.lastCall?.[0].quoteId).toBe(QUOTE_ID);
    expect(vi.mocked(RfqItemsTable).mock.lastCall?.[0].processing).toBe(false);
    expect(screen.getByRole('button', { name: copy.detail.items.generate })).toBeTruthy();
  } finally {
    vi.useRealTimers();
  }
});

it('displays a delivered WhatsApp prompt only while it can still be answered', () => {
  const detail = makeDetail('SENT');
  detail.order_choice = {
    status: 'WAITING',
    other_quote_number: 7,
    prompt_sent_at: '2000-01-01T00:00:00Z',
    expires_at: '2100-01-01T00:00:00Z',
  };
  const view = renderView(detail);
  const title = copy.detail.callouts.orderChoice.title;
  expect(view.getByText(title)).toBeTruthy();
  const expired = {
    ...detail,
    order_choice: { ...detail.order_choice, expires_at: '2000-01-02T00:00:00Z' },
  };
  view.rerender(viewTree(expired));
  expect(view.queryByText(title)).toBeNull();
});

describe('RfqDetailView tracking', () => {
  /*
   * The records fold away: the rail answers "where is this order", and these two answer "how did it
   * get here", which is not what the screen is opened for.
   */
  it('folds the delivery history away and reports it empty once opened', () => {
    const view = renderView(makeDetail('QUOTED'));

    expect(view.queryByText(copy.detail.timeline.noDeliveries)).toBeNull();

    fireEvent.click(view.getByRole('button', { name: copy.detail.sections.history }));

    expect(view.getAllByText(copy.detail.timeline.noDeliveries)).toHaveLength(1);
  });

  // Five dated steps do not fit a phone's row, so the order's rail runs down the screen there.
  it('lays the tracking rail out to run down a narrow screen', () => {
    const view = renderView(makeDetail('QUOTED'));

    expect(view.container.querySelector('[data-slot="stepper"]')).toBeNull();
    fireEvent.click(view.getByRole('button', { name: copy.detail.sections.history }));
    expect(
      view.container.querySelector('[data-slot="stepper"]')?.getAttribute('data-orientation'),
    ).toBe('adaptive');
  });
});

describe('RfqDetailView original order', () => {
  it('shows a WhatsApp order as it arrived, not only a web one', () => {
    const detail = makeDetail('GENERATED');
    detail.rfq.channel = 'whatsapp';
    detail.originalText = 'che mandame 8 bol de portland';

    const view = renderView(detail);

    expect(view.getByText(copy.originalRequest.title)).toBeTruthy();
    expect(view.queryByText('che mandame 8 bol de portland')).toBeNull();
    fireEvent.click(view.getByRole('button', { name: copy.originalRequest.title }));
    expect(view.getByText('che mandame 8 bol de portland')).toBeTruthy();
  });
});

describe('RfqDetailView send flow', () => {
  const SendDialog = vi.mocked(SendQuoteDialog);
  const card = copy.detail.changeRequest;

  it('mounts the shared send dialog on a QUOTED quote', () => {
    renderView(makeDetail('QUOTED'));

    expect(SendDialog).toHaveBeenCalledWith(dialogPropsFor('QUOTED'), undefined);
  });

  it('labels a seller-initiated editable reactivation as a new revision', () => {
    const view = renderView(makeDetail('CHANGE_REQUESTED'));

    expect(sendOffered()).toBe(false);
    expect(view.getByRole('button', { name: copy.detail.items.generate })).toBeTruthy();
    expect(view.getByText(card.revisionTitle)).toBeTruthy();
    expect(view.queryByText(card.title)).toBeNull();
  });

  it('keeps a customer change request distinct from a seller reactivation', () => {
    const detail = makeDetail('CHANGE_REQUESTED');
    detail.version = { ...detail.version!, version_number: 2, comment: 'Precio alto' };
    detail.client_actions = [
      {
        id: '70000000-0000-4000-8000-000000000001',
        version_id: VERSION_ID,
        version_number: 1,
        type: 'REQUEST_CHANGE',
        comment: 'Precio alto',
        created_at: BASE_TIME,
        reopened_at: null,
      },
    ];

    const view = renderView(detail);

    expect(view.getByText(card.title)).toBeTruthy();
    expect(view.getByText('Precio alto')).toBeTruthy();
  });

  it("reads a conversation batch as the customer's request and says how the AI took it", () => {
    const detail = makeDetail('CHANGE_REQUESTED');
    detail.version = { ...detail.version!, version_number: 2, comment: 'que sean 4' };
    detail.changes_requested = {
      ...detail.changes_requested!,
      // The API reads the reason off the draft's comment, so the two always agree.
      reason: 'que sean 4',
      handler: {
        client_input: 'que sean 4',
        interpretation: 'Pide cuatro bolsas',
        outcome: 'APPLIED',
        no_match_reason: null,
        created_at: BASE_TIME,
      },
    };

    const view = renderView(detail);

    expect(view.getByText('que sean 4')).toBeTruthy();
    expect(view.getByText('Pide cuatro bolsas')).toBeTruthy();
    expect(view.getByText(card.outcome.applied)).toBeTruthy();
    expect(view.getByText(card.title)).toBeTruthy();
  });

  it('lists every message the customer sent, not only the first batch', () => {
    const detail = makeDetail('CHANGE_REQUESTED');
    detail.version = { ...detail.version!, version_number: 2, comment: 'que sean 4' };
    detail.changes_requested = {
      ...detail.changes_requested!,
      handler: {
        client_input: 'y sumá arena',
        interpretation: 'Suma arena.',
        outcome: 'APPLIED',
        no_match_reason: null,
        created_at: BASE_TIME,
      },
      client_messages: [
        { body: 'que sean 4', received_at: BASE_TIME },
        { body: 'y sumá arena', received_at: BASE_TIME },
      ],
    };

    const view = renderView(detail);

    const quoted = view.container.querySelector('blockquote');
    expect(quoted?.textContent).toContain('que sean 4');
    expect(quoted?.textContent).toContain('y sumá arena');
    expect(view.getByText('Suma arena.')).toBeTruthy();
  });

  it('discards the AI changes only after the seller confirms', async () => {
    const detail = makeDetail('CHANGE_REQUESTED');
    detail.conversation = {
      batches: [],
      pending: [],
      seller_messages: [],
      can_discard_ai_changes: true,
    };
    vi.mocked(discardAIChanges).mockResolvedValue(detail.version!);
    vi.mocked(fetchRfqDetail).mockResolvedValue(detail);
    const discard = copy.detail.callouts.changeRequested.discard;

    const view = renderView(detail);
    fireEvent.click(view.getByRole('button', { name: card.discard }));
    expect(discardAIChanges).not.toHaveBeenCalled();

    await act(async () => {
      fireEvent.click(await view.findByRole('button', { name: discard.confirm }));
    });

    expect(discardAIChanges).toHaveBeenCalledWith(QUOTE_ID, BRANCH_ID);
    expect(toast.success).toHaveBeenCalledWith(discard.success.replace('{reference}', '#01'));
    expect(fetchRfqDetail).toHaveBeenCalledWith(RFQ_ID);
  });

  it('says the AI changes were discarded once the seller rejected them', () => {
    const detail = makeDetail('CHANGE_REQUESTED');
    detail.changes_requested = {
      ...detail.changes_requested!,
      handler: {
        client_input: 'que sean 4',
        interpretation: 'Pide cuatro bolsas',
        outcome: 'APPLIED',
        no_match_reason: null,
        seller_decision: 'REJECTED',
        created_at: BASE_TIME,
      },
    };

    const view = renderView(detail);

    expect(view.getByText(card.outcome.discarded)).toBeTruthy();
    expect(view.queryByText(card.outcome.applied)).toBeNull();
  });

  it('offers no discard when the draft carries no pending AI change', () => {
    const detail = makeDetail('CHANGE_REQUESTED');
    detail.conversation = {
      batches: [],
      pending: [],
      seller_messages: [],
      can_discard_ai_changes: false,
    };

    const view = renderView(detail);

    expect(view.queryByRole('button', { name: card.discard })).toBeNull();
  });

  it('tells the seller why the AI left the request to them', () => {
    const detail = makeDetail('CHANGE_REQUESTED');
    detail.changes_requested = {
      ...detail.changes_requested!,
      handler: {
        client_input: 'dale, acepto',
        interpretation: '',
        outcome: 'NO_MATCH',
        no_match_reason: 'AI_DISABLED',
        created_at: BASE_TIME,
      },
    };

    const view = renderView(detail);

    expect(view.getByText(card.outcome.noMatch.AI_DISABLED)).toBeTruthy();
  });

  it('keeps the send button hidden until a quote is review-ready', () => {
    for (const status of ['SENT', 'ACCEPTED', 'REJECTED', 'GENERATED']) {
      vi.clearAllMocks();
      renderView(makeDetail(status));
      expect(sendOffered(), `send offered on ${status}`).toBe(false);
    }
  });

  it('offers no archive action on a failed order: archiving happens from the list', () => {
    const detail = makeDetail('DRAFT', 'FAILED');
    detail.quote = null;
    detail.version = null;
    detail.items = [];
    const view = renderView(detail);

    expect(view.queryByRole('button', { name: copy.list.actions.archive })).toBeNull();
  });

  it('leaves the DRAFT generate action in place', () => {
    const view = renderView(makeDetail('DRAFT', 'GENERATED'));

    expect(view.getByRole('button', { name: copy.detail.items.generate })).toBeTruthy();
    expect(sendOffered()).toBe(false);
  });
});

describe('RfqDetailView client association', () => {
  it('does not offer a new association after accepting the quote', () => {
    const view = renderView(makeDetail('ACCEPTED'));

    expect(view.queryByTestId('client-association-card')).toBeNull();
  });

  it('hides the association card while the accepted quote is archived', () => {
    const detail = makeDetail('ACCEPTED');
    detail.rfq = { ...detail.rfq, archived_at: BASE_TIME };
    detail.quote = { ...detail.quote!, archived_at: BASE_TIME };
    const view = renderView(detail);

    expect(view.queryByTestId('client-association-card')).toBeNull();
  });
});

function archivedDetail(quoteStatus: string, rfqStatus: string = quoteStatus) {
  const detail = makeDetail(quoteStatus, rfqStatus);
  detail.rfq = { ...detail.rfq, archived_at: BASE_TIME };
  detail.quote = { ...detail.quote!, archived_at: BASE_TIME };
  return detail;
}

describe('RfqDetailView archived', () => {
  it('locks an archived draft: no generate, read-only lines, and a way back', async () => {
    const { RfqItemsTable } = await import('./rfq-items-table');
    const view = renderView(archivedDetail('DRAFT', 'GENERATED'));

    expect(view.getByText(copy.detail.callouts.archived.title)).toBeTruthy();
    expect(view.queryByRole('button', { name: copy.detail.items.generate })).toBeNull();
    expect(vi.mocked(RfqItemsTable).mock.lastCall?.[0].readOnly).toBe(true);
  });

  it('keeps the lines editable and says nothing while the quote is not archived', async () => {
    const { RfqItemsTable } = await import('./rfq-items-table');
    const view = renderView(makeDetail('DRAFT', 'GENERATED'));

    expect(view.queryByText(copy.detail.callouts.archived.title)).toBeNull();
    expect(vi.mocked(RfqItemsTable).mock.lastCall?.[0].readOnly).toBe(false);
  });

  it('shows no invoice on an accepted sale while invoicing with Coti is off', () => {
    const view = renderView(makeDetail('ACCEPTED'), BRANCH_ID, false);

    expect(view.getByText(copy.detail.callouts.accepted.title)).toBeTruthy();
    expect(view.queryByTestId('invoice-card')).toBeNull();
    // Closing the sale does not depend on invoicing: «Cobrado» is offered either way.
    expect(view.getByTestId('sale-closure-card').dataset.invoicing).toBe('false');
  });

  it('closes an accepted sale from its closure card, with who marked it paid', () => {
    const detail = makeDetail('ACCEPTED');
    detail.rfq = { ...detail.rfq, paid_at: BASE_TIME, paid_by: 'Ana Pérez' };
    const view = renderView(detail);

    const closure = view.getByTestId('sale-closure-card');
    expect(closure.dataset.paidBy).toBe('Ana Pérez');
    expect(closure.dataset.readOnly).toBe('false');
    expect(closure.dataset.invoicing).toBe('true');
  });

  it('offers no closure before the sale is accepted', () => {
    const view = renderView(makeDetail('SENT'));

    expect(view.queryByTestId('sale-closure-card')).toBeNull();
  });

  it('keeps the invoice of an archived sale on screen, read-only', () => {
    const view = renderView(archivedDetail('ACCEPTED'));

    expect(view.getByTestId('invoice-card').dataset.readOnly).toBe('true');
    expect(view.getByTestId('sale-closure-card').dataset.readOnly).toBe('true');
    expect(view.queryByTestId('client-association-card')).toBeNull();
  });

  it("unarchives through the order's branch and hands the lines back", async () => {
    vi.mocked(setQuoteArchived).mockResolvedValue(undefined);
    const { RfqItemsTable } = await import('./rfq-items-table');
    const view = renderView(archivedDetail('DRAFT', 'GENERATED'));

    fireEvent.click(view.getByRole('button', { name: copy.detail.callouts.archived.unarchive }));

    await vi.waitFor(() =>
      expect(view.queryByText(copy.detail.callouts.archived.title)).toBeNull(),
    );
    expect(setQuoteArchived).toHaveBeenCalledWith(QUOTE_ID, false, BRANCH_ID);
    expect(vi.mocked(RfqItemsTable).mock.lastCall?.[0].readOnly).toBe(false);
    expect(view.getByRole('button', { name: copy.detail.items.generate })).toBeTruthy();
    expect(toast.success).toHaveBeenCalled();
  });

  it('stays archived and says why when the unarchive fails', async () => {
    vi.mocked(setQuoteArchived).mockRejectedValue(new Error('boom'));
    const view = renderView(archivedDetail('DRAFT', 'GENERATED'));

    fireEvent.click(view.getByRole('button', { name: copy.detail.callouts.archived.unarchive }));

    await vi.waitFor(() => expect(toast.error).toHaveBeenCalled());
    expect(view.getByText(copy.detail.callouts.archived.title)).toBeTruthy();
  });
});

describe('RfqDetailView quote generation', () => {
  it.each([1, 2])('counts %i missing quantities without disabling approval', (count) => {
    const detail = makeDetail('DRAFT', 'GENERATED');
    detail.items = Array.from({ length: count }, (_, index) => ({
      ...DRAFT_ITEM,
      id: `missing-${index}`,
      quantity: '0.00',
    }));
    const view = renderView(detail);
    expect(
      view.getByText(
        new RegExp(`Completá la cantidad de ${count} ítem${count === 1 ? '' : 's'} para aprobar`),
      ),
    ).toBeTruthy();
    expect(
      view.getByRole('button', { name: copy.detail.items.generate }).hasAttribute('disabled'),
    ).toBe(false);
    const { onItemsChange } = vi.mocked(RfqItemsTable).mock.lastCall?.[0] ?? {};
    act(() => onItemsChange?.(detail.items.map((item) => ({ ...item, quantity: '2.00' }))));
    expect(view.queryByText(/Completá la cantidad de .* para aprobar/)).toBeNull();
    expect(view.getByLabelText('record-review').textContent).toBe('0');
  });

  it('shows the API missing-quantity refusal and leaves the quote in draft', async () => {
    vi.mocked(generateQuote).mockRejectedValue(new ApiError('QUOTE_ITEM_QUANTITY_MISSING', 422));
    const detail = makeDetail('DRAFT', 'GENERATED');
    detail.items = [{ ...DRAFT_ITEM, quantity: '0.00' }];
    const view = renderView(detail);
    fireEvent.click(view.getByRole('button', { name: copy.detail.items.generate }));
    await vi.waitFor(() =>
      expect(toast.error).toHaveBeenCalledWith(messages.errors.QUOTE_ITEM_QUANTITY_MISSING),
    );
    await vi.waitFor(() =>
      expect(view.getByRole('button', { name: copy.detail.items.generate })).toBeTruthy(),
    );
    expect(view.getByLabelText('record-status').textContent).toBe('GENERATED');
  });

  it('updates the shared RFQ list record when the draft reaches QUOTED', async () => {
    vi.mocked(generateQuote).mockResolvedValue(pricedResponse());

    const view = renderView(makeDetail('DRAFT', 'GENERATED'));

    fireEvent.click(view.getByRole('button', { name: copy.detail.items.generate }));

    await vi.waitFor(() => expect(view.getByLabelText('record-status').textContent).toBe('QUOTED'));
    expect(view.getByLabelText('record-total').textContent).toBe('390000.00');
    expect(view.getByLabelText('record-items').textContent).toBe('1');
    expect(router.refresh).toHaveBeenCalled();
  });

  // The queue beside the detail shows what is left to review, so settling a line has to reach it.
  it('recounts the queue record when the seller changes the lines', async () => {
    const { RfqItemsTable } = await import('./rfq-items-table');
    const view = renderView(makeDetail('DRAFT', 'GENERATED'));
    const { onItemsChange } = vi.mocked(RfqItemsTable).mock.lastCall?.[0] ?? {};

    act(() =>
      onItemsChange?.([
        { ...PRICED_ITEM, match_status: 'AMBIGUOUS' },
        { ...PRICED_ITEM, id: 'i-second', match_status: 'MATCHED' },
      ]),
    );

    expect(view.getByLabelText('record-items').textContent).toBe('2');
    expect(view.getByLabelText('record-review').textContent).toBe('1');
  });

  it("prices through the order's own branch even with no branch selected in the header", async () => {
    renderView(makeDetail('DRAFT', 'GENERATED'), null);

    fireEvent.click(screen.getByRole('button', { name: copy.detail.items.generate }));

    await vi.waitFor(() => expect(generateQuote).toHaveBeenCalledWith(QUOTE_ID, BRANCH_ID));
    expect(toast.error).not.toHaveBeenCalled();
  });
});

// Matches a catalog sentence whatever the formatter renders for its date.
function withDate(sentence: string) {
  const [before, after] = sentence
    .split('{date}')
    .map((part) => part.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'));
  return new RegExp(`^${before}\\S.*${after}$`);
}

function flagged(status: string, flaggedAt: string | null = BASE_TIME): RfqDetailResponse {
  const detail = makeDetail(status);
  detail.rfq = { ...detail.rfq, needs_followup: true, followup_flagged_at: flaggedAt };
  return detail;
}

describe('RfqDetailView follow-up', () => {
  const callouts = copy.detail.callouts.followup;

  it('says the customer went quiet on a sent quote, and since when', () => {
    const view = renderView(flagged('SENT'));

    expect(view.getByText(callouts.title)).toBeTruthy();
    expect(view.getByText(withDate(callouts.customer))).toBeTruthy();
  });

  // The sweep flags a quote days after it went quiet; the sentence dates the silence, not the flag.
  it('dates the stall from the last change to the quote, not from when it was flagged', () => {
    const detail = flagged('QUOTED', '2026-11-02T15:00:00Z');
    detail.quote = { ...detail.quote!, updated_at: '2026-10-01T15:00:00Z' };
    const view = renderView(detail);
    const sentence = view.getByText(withDate(callouts.seller)).textContent ?? '';

    expect(sentence).toMatch(/\b1\b.*oct/i);
    expect(sentence).not.toMatch(/nov/i);
  });

  it('says the quote stalled on the seller while it has not been sent', () => {
    const detail = flagged('QUOTED', null);
    detail.quote = null;
    const view = renderView(detail);

    expect(view.getByText(callouts.sellerUndated)).toBeTruthy();
    expect(view.queryByText(callouts.customerUndated)).toBeNull();
  });

  it('stays quiet on a quote that is not flagged', () => {
    const view = renderView(makeDetail('SENT'));

    expect(view.queryByText(callouts.title)).toBeNull();
  });

  // The client's answer clears the flag on the server; the status keeps a stale copy from showing it.
  it('stays quiet once the client has answered', () => {
    const view = renderView(flagged('ACCEPTED'));

    expect(view.queryByText(callouts.title)).toBeNull();
  });

  it('stays quiet once the quote is archived', () => {
    const detail = flagged('SENT');
    detail.rfq = { ...detail.rfq, archived_at: BASE_TIME };
    const view = renderView(detail);

    expect(view.queryByText(callouts.title)).toBeNull();
  });
});

describe('RfqDetailView after a transition', () => {
  const scrollIntoView = vi.fn();

  beforeEach(() => {
    Element.prototype.scrollIntoView = scrollIntoView;
  });

  it('adopts a refreshed detail and brings the top of the order back into view', () => {
    const view = renderView(makeDetail('QUOTED'));
    const sent = makeDetail('SENT');
    sent.quote = { ...sent.quote!, expires_at: BASE_TIME };
    view.rerender(viewTree(sent));

    expect(view.getByText(copy.detail.callouts.sent.title)).toBeTruthy();
    expect(scrollIntoView).toHaveBeenCalledOnce();
  });

  it('never scrolls for a change that keeps the status', () => {
    const view = renderView(makeDetail('QUOTED'));
    const edited = makeDetail('QUOTED');
    edited.items = [{ ...PRICED_ITEM, quantity: '600.00' }];
    view.rerender(viewTree(edited));

    expect(scrollIntoView).not.toHaveBeenCalled();
  });
});

it('places the send action before late combo suggestions', () => {
  vi.mocked(SendQuoteDialog).withImplementation(
    () => <button>Send quote</button>,
    () => {
      renderView(makeDetail('QUOTED'));
      const send = screen.getByRole('button', { name: 'Send quote' });
      const combos = screen.getByTestId('combo-suggestions');
      expect(send.compareDocumentPosition(combos) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    },
  );
});
