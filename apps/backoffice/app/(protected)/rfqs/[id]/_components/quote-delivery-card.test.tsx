import { fireEvent, render, waitFor } from '@testing-library/react';
import { NextIntlClientProvider } from 'next-intl';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { RfqListProvider } from '@/app/(protected)/rfqs/_components/rfq-list-context';
import type { QuoteSendTrackingResponse, RfqDetailResponse } from '@/lib/api/rfqs';
import messages from '@/translations/es.json';
import { QuoteDeliveryCard } from './quote-delivery-card';
import { SendQuoteDialog } from './send-quote-dialog';

vi.mock('./send-quote-dialog', () => ({ SendQuoteDialog: vi.fn(() => null) }));

const writeText = vi.hoisted(() => vi.fn().mockResolvedValue(undefined));

const copy = messages.rfqs.detail.quoteCard;

const BASE_TIME = '2026-09-07T20:45:00.000Z';
const BRANCH_ID = 'b0000000-0000-4000-8000-000000000001';
const RFQ_ID = '10000000-0000-4000-8000-000000000002';
const QUOTE_ID = '20000000-0000-4000-8000-000000000002';
const VERSION_ID = '30000000-0000-4000-8000-000000000002';
const SELLER_ID = '50000000-0000-4000-8000-000000000001';
const PUBLIC_URL = 'https://coti.app/quotes/wa-token-a';

function tracking(overrides: Partial<QuoteSendTrackingResponse>): QuoteSendTrackingResponse {
  return {
    id: 'd-1',
    version_id: VERSION_ID,
    operation_id: 'operation-1',
    channel: 'whatsapp',
    destination: '+5491155550101',
    format: 'link',
    tracking_status: 'SENT',
    public_url: PUBLIC_URL,
    sent_at: BASE_TIME,
    expires_at: null,
    created_at: BASE_TIME,
    ...overrides,
  };
}

interface MakeDetailOptions {
  quoteStatus?: string;
  rfqStatus?: string;
  quoteNumber?: number | null;
  archived?: boolean;
  withQuote?: boolean;
  withVersion?: boolean;
  deliveries?: QuoteSendTrackingResponse[];
}

function makeDetail({
  quoteStatus = 'QUOTED',
  rfqStatus = quoteStatus,
  quoteNumber = 7,
  archived = false,
  withQuote = true,
  withVersion = true,
  deliveries = [],
}: MakeDetailOptions = {}): RfqDetailResponse {
  return {
    rfq: {
      id: RFQ_ID,
      quote_id: withQuote ? QUOTE_ID : null,
      quote_number: quoteNumber,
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
      archived_at: archived ? BASE_TIME : null,
    },
    inbound_whatsapp_phone: null,
    inbound_email: null,
    quote: withQuote
      ? {
          id: QUOTE_ID,
          branch_id: BRANCH_ID,
          client_id: null,
          rfq_id: RFQ_ID,
          seller_id: SELLER_ID,
          current_version_id: VERSION_ID,
          current_status: quoteStatus,
          expires_at: null,
          archived_at: archived ? BASE_TIME : null,
          needs_followup: false,
          followup_flagged_at: null,
          created_at: BASE_TIME,
          updated_at: BASE_TIME,
          paid_at: null,
          paid_by_user_id: null,
          invoice_waived_at: null,
          invoice_waived_by_user_id: null,
        }
      : null,
    version: withVersion
      ? {
          id: VERSION_ID,
          quote_id: QUOTE_ID,
          author_id: SELLER_ID,
          version_number: 1,
          total: '390000.00',
          is_immutable: false,
          comment: null,
          created_at: BASE_TIME,
        }
      : null,
    items: [],
    alternatives: {},
    rfq_status_history: [],
    quote_status_history: [],
    deliveries,
    discounts: [],
  };
}

function renderCard(detail: RfqDetailResponse) {
  return render(cardTree(detail));
}

function cardTree(detail: RfqDetailResponse) {
  return (
    <NextIntlClientProvider
      locale="es"
      messages={messages}
      timeZone="America/Argentina/Buenos_Aires"
    >
      <QuoteDeliveryCard detail={detail} onSent={vi.fn().mockResolvedValue(undefined)} />
    </NextIntlClientProvider>
  );
}

beforeEach(() => {
  vi.clearAllMocks();
  Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });
});

afterEach(() => {
  delete (navigator as { clipboard?: unknown }).clipboard;
});

describe('QuoteDeliveryCard rendering', () => {
  it('renders nothing while the pedido has no quote or version yet', () => {
    const fromList = renderCard(makeDetail({ withQuote: false }));
    expect(fromList.container.firstChild).toBeNull();

    const noVersion = renderCard(makeDetail({ withVersion: false }));
    expect(noVersion.container.firstChild).toBeNull();
  });

  it('shows the reference and lets the seller copy the hidden customer link', () => {
    const view = renderCard(
      makeDetail({ quoteStatus: 'SENT', deliveries: [tracking({}), tracking({ id: 'older-' })] }),
    );

    expect(view.getByText('Cotización #07')).toBeTruthy();
    expect(view.getByText('Versión 1')).toBeTruthy();
    expect(view.queryByText(PUBLIC_URL)).toBeNull();
    expect(view.queryByRole('link')).toBeNull();
    fireEvent.click(view.getByRole('button', { name: copy.copyLink }));
    expect(writeText).toHaveBeenCalledWith(PUBLIC_URL);
  });

  it('falls back to the draft copy on the badge while the quote is still internal', () => {
    const view = renderCard(makeDetail({ quoteStatus: 'DRAFT', rfqStatus: 'GENERATED' }));

    expect(view.getByText(messages.rfqs.status.GENERATED)).toBeTruthy();
  });

  it('shows the pending-number placeholder when no quote number exists yet', () => {
    const view = renderCard(makeDetail({ quoteNumber: null }));

    expect(view.getByText(`Cotización ${copy.numberPending}`)).toBeTruthy();
  });
});

describe('QuoteDeliveryCard live link', () => {
  it('copies the link and confirms inline', async () => {
    const view = renderCard(makeDetail({ quoteStatus: 'SENT', deliveries: [tracking({})] }));

    fireEvent.click(view.getByRole('button', { name: copy.copyLink }));

    await waitFor(() => expect(writeText).toHaveBeenCalledWith(PUBLIC_URL));
    expect(view.getByRole('status').textContent).toBe(copy.copiedLink);
  });

  it('ignores failed and empty-url attempts and shows the newest successful link', () => {
    const view = renderCard(
      makeDetail({
        quoteStatus: 'SENT',
        deliveries: [
          tracking({
            id: 'failed-',
            tracking_status: 'FAILED',
            public_url: 'https://coti.app/quotes/x',
          }),
          tracking({
            id: 'pending-',
            tracking_status: 'PENDING',
            public_url: 'https://coti.app/quotes/y',
          }),
          tracking({ id: 'no-url-', tracking_status: 'SENT', public_url: '' }),
          tracking({
            id: 'live-',
            tracking_status: 'DELIVERED',
            public_url: 'https://coti.app/quotes/z',
          }),
        ],
      }),
    );

    fireEvent.click(view.getByRole('button', { name: copy.copyLink }));
    expect(writeText).toHaveBeenCalledWith('https://coti.app/quotes/z');
    expect(view.queryByText(PUBLIC_URL)).toBeNull();
  });

  it('tells the seller the link is not available while nothing reached the client', () => {
    const view = renderCard(
      makeDetail({ deliveries: [tracking({ tracking_status: 'FAILED', public_url: '' })] }),
    );

    expect(view.getByText(copy.unavailable)).toBeTruthy();
    expect(view.queryByRole('link')).toBeNull();
    expect(view.queryByRole('button', { name: copy.copyLink })).toBeNull();
  });
});

describe('QuoteDeliveryCard link lifetime', () => {
  it('offers no link once the order is archived, whatever the customer answered', () => {
    const view = renderCard(
      makeDetail({ quoteStatus: 'ACCEPTED', archived: true, deliveries: [tracking({})] }),
    );
    expect(view.queryByRole('button', { name: copy.copyLink })).toBeNull();
  });

  // Back in «Cotizado» after a change request, the live link still shows the version the customer
  // asked to change; the order detail then has no card at all rather than a lone button.
  it('offers no link while a new version is being worked on', () => {
    for (const quoteStatus of ['QUOTED', 'CHANGE_REQUESTED'] as const) {
      const view = render(
        <NextIntlClientProvider
          locale="es"
          messages={messages}
          timeZone="America/Argentina/Buenos_Aires"
        >
          <QuoteDeliveryCard
            showSummary={false}
            detail={makeDetail({ quoteStatus, deliveries: [tracking({})] })}
            onSent={vi.fn().mockResolvedValue(undefined)}
          />
        </NextIntlClientProvider>,
      );
      expect(view.container.firstChild).toBeNull();
      view.unmount();
    }
  });

  it('offers no link once the offer it carries has expired', () => {
    const view = renderCard(
      makeDetail({
        quoteStatus: 'ACCEPTED',
        deliveries: [tracking({ expires_at: '2020-01-01T00:00:00.000Z' })],
      }),
    );
    expect(view.queryByRole('button', { name: copy.copyLink })).toBeNull();
  });
});

describe('QuoteDeliveryCard send action', () => {
  const SendDialog = vi.mocked(SendQuoteDialog);

  it('leaves the initial send action to the bottom of the order', () => {
    renderCard(makeDetail({ quoteStatus: 'QUOTED' }));
    expect(SendDialog).not.toHaveBeenCalled();
  });

  it('offers another medium and a resend beside the link once sent', () => {
    renderCard(makeDetail({ quoteStatus: 'SENT', deliveries: [tracking({})] }));
    const modes = new Set(SendDialog.mock.calls.map(([props]) => props.mode));
    expect(modes).toEqual(new Set(['OTHER_MEDIUM', 'RESEND']));
  });

  it('removes the old link and resend actions when the quote is expired', () => {
    const detail = makeDetail({ quoteStatus: 'SENT', deliveries: [tracking({})] });
    detail.quote!.expires_at = '2000-01-01T00:00:00Z';
    const view = renderCard(detail);
    expect(view.queryByRole('link')).toBeNull();
    expect(view.queryByRole('button', { name: copy.copyLink })).toBeNull();
  });

  it('keeps send and lifecycle actions hidden while the quote is archived', () => {
    const quoted = renderCard(makeDetail({ quoteStatus: 'QUOTED', archived: true }));
    expect(SendDialog).not.toHaveBeenCalled();
    expect(
      quoted.queryByRole('button', { name: messages.rfqs.detail.lifecycle.reactivate.button }),
    ).toBeNull();

    const accepted = renderCard(makeDetail({ quoteStatus: 'ACCEPTED', archived: true }));
    expect(
      accepted.queryByRole('button', { name: messages.rfqs.detail.lifecycle.reactivate.button }),
    ).toBeNull();
  });
});

describe('QuoteDeliveryCard without a branch mailbox', () => {
  const NOTICE = messages.common.setup.BRANCH_EMAIL.title;

  function renderWithoutMailbox(quoteStatus: string) {
    return render(
      <NextIntlClientProvider
        locale="es"
        messages={messages}
        timeZone="America/Argentina/Buenos_Aires"
      >
        <RfqListProvider
          hasQueue
          records={[]}
          activeBranchId={BRANCH_ID}
          userName="Ana"
          userId={SELLER_ID}
          isAdmin
        >
          <QuoteDeliveryCard
            detail={makeDetail({ quoteStatus })}
            onSent={vi.fn().mockResolvedValue(undefined)}
            branchMissesEmail
          />
        </RfqListProvider>
      </NextIntlClientProvider>,
    );
  }

  it('warns while the quote is still to be sent', () => {
    const view = renderWithoutMailbox('QUOTED');

    expect(view.getByText(NOTICE)).toBeTruthy();
  });

  // The notice is about a send; on a quote already out, won or lost there is none to warn about.
  it.each(['SENT', 'ACCEPTED', 'REJECTED'])('says nothing on a %s quote', (quoteStatus) => {
    const view = renderWithoutMailbox(quoteStatus);

    expect(view.queryByText(NOTICE)).toBeNull();
  });
});
