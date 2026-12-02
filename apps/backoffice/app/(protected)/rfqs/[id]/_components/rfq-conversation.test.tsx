import { act, fireEvent, render } from '@testing-library/react';
import { NextIntlClientProvider } from 'next-intl';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import type { ConversationBatch, ConversationResponse } from '@/lib/api/rfqs';
import messages from '@/translations/es.json';
import { RfqConversation } from './rfq-conversation';

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock('@/lib/api/rfqs-client', () => ({ retryConversationBatch: vi.fn() }));

const { toast } = await import('sonner');
const { retryConversationBatch } = await import('@/lib/api/rfqs-client');

const copy = messages.rfqs.detail.conversation;
const BASE_TIME = '2026-10-15T14:00:00.000Z';
const QUOTE_ID = '20000000-0000-4000-8000-000000000002';
const BRANCH_ID = 'b0000000-0000-4000-8000-000000000001';

function batch(id: string, overrides: Partial<ConversationBatch>): ConversationBatch {
  return {
    id,
    status: 'PROCESSED',
    closed_at: BASE_TIME,
    failure_reason: null,
    retryable: false,
    messages: [{ author: 'CLIENT', body: `mensaje ${id}`, received_at: BASE_TIME }],
    decision: null,
    ...overrides,
  };
}

function renderConversation(
  conversation: ConversationResponse,
  onChanged = vi.fn(),
  embedded = true,
  accepted = false,
) {
  return render(
    <NextIntlClientProvider
      locale="es"
      messages={messages}
      timeZone="America/Argentina/Buenos_Aires"
    >
      <RfqConversation
        conversation={conversation}
        quoteId={QUOTE_ID}
        branchId={BRANCH_ID}
        onChanged={onChanged}
        embedded={embedded}
        accepted={accepted}
      />
    </NextIntlClientProvider>,
  );
}

beforeEach(() => {
  vi.clearAllMocks();
});

describe('RfqConversation', () => {
  it("shows each batch's messages, how the AI read them and what the seller did", () => {
    const view = renderConversation({
      batches: [
        batch('a', {
          decision: {
            interpretation: 'Pide 4 bolsas',
            outcome: 'APPLIED',
            no_match_reason: null,
            seller_decision: null,
            decided_at: null,
            created_at: BASE_TIME,
          },
        }),
        batch('b', {
          decision: {
            interpretation: '',
            outcome: 'NO_MATCH',
            no_match_reason: 'AI_DISABLED',
            seller_decision: 'MANUAL_OVERRIDE',
            decided_at: BASE_TIME,
            created_at: BASE_TIME,
          },
        }),
        batch('c', { status: 'CLOSED' }),
      ],
      pending: [{ author: 'CLIENT', body: 'y una carretilla', received_at: BASE_TIME }],
      seller_messages: [],
      can_discard_ai_changes: true,
    });

    expect(view.getByText('mensaje a')).toBeTruthy();
    expect(
      view.getByText(copy.decision.applied.replace('{interpretation}', 'Pide 4 bolsas')),
    ).toBeTruthy();
    expect(view.getByText(copy.sellerDecision.pending)).toBeTruthy();
    expect(view.getByText(copy.decision.noMatch.AI_DISABLED)).toBeTruthy();
    expect(view.getByText(copy.sellerDecision.MANUAL_OVERRIDE)).toBeTruthy();
    expect(view.getByText(copy.status.CLOSED)).toBeTruthy();
    expect(view.getByText('y una carretilla')).toBeTruthy();
    expect(view.getByText(copy.pending)).toBeTruthy();
  });

  it('says why a batch failed and offers a retry only when one can help', async () => {
    const onChanged = vi.fn().mockResolvedValue(undefined);
    vi.mocked(retryConversationBatch).mockResolvedValue(undefined);
    const view = renderConversation(
      {
        batches: [
          batch('closed', { status: 'FAILED', failure_reason: 'UNPROCESSABLE' }),
          batch('exhausted', {
            status: 'FAILED',
            failure_reason: 'ATTEMPTS_EXHAUSTED',
            retryable: true,
          }),
        ],
        pending: [],
        seller_messages: [],
        can_discard_ai_changes: false,
      },
      onChanged,
    );

    expect(view.getByText(copy.failure.UNPROCESSABLE)).toBeTruthy();
    expect(view.getByText(copy.failure.ATTEMPTS_EXHAUSTED)).toBeTruthy();
    const retries = view.getAllByRole('button', { name: copy.retry });
    expect(retries).toHaveLength(1);

    await act(async () => {
      fireEvent.click(retries[0]!);
    });

    expect(retryConversationBatch).toHaveBeenCalledWith(QUOTE_ID, 'exhausted', BRANCH_ID);
    expect(toast.success).toHaveBeenCalledWith(copy.retried);
    expect(onChanged).toHaveBeenCalled();
  });

  it('sets each send between the rounds it split, with the link read as a placeholder', () => {
    const at = (minutes: number) =>
      new Date(Date.parse(BASE_TIME) + minutes * 60_000).toISOString();
    const send = (minutes: number, text: string) => ({
      author: 'SELLER' as const,
      body: `${text} {{public_url}}`,
      received_at: at(minutes),
    });
    const view = renderConversation({
      batches: [
        batch('second', {
          messages: [{ author: 'CLIENT', body: 'segunda ronda', received_at: at(30) }],
        }),
        batch('first', {
          messages: [{ author: 'CLIENT', body: 'primera ronda', received_at: at(10) }],
        }),
      ],
      pending: [],
      seller_messages: [send(20, 'Te mando la v2:'), send(0, 'Te mando la v1:')],
      can_discard_ai_changes: false,
    });

    for (const trigger of view.getAllByRole('button', { name: 'Ver mensaje' })) {
      fireEvent.click(trigger);
    }
    const order = ['Te mando la v1:', 'primera ronda', 'Te mando la v2:', 'segunda ronda'].map(
      (text) => view.container.textContent!.indexOf(text),
    );
    expect(order.every((position) => position >= 0)).toBe(true);
    expect([...order].sort((a, b) => a - b)).toEqual(order);
    expect(view.getAllByText(copy.seller)).toHaveLength(2);
    expect(view.getByText(`Te mando la v1: ${copy.quoteLink}`)).toBeTruthy();
    expect(view.container.textContent).not.toContain('{{public_url}}');
  });

  it.each([
    { seconds: 30, interrupted: false, pending: false, groups: 1 },
    { seconds: 119, interrupted: false, pending: false, groups: 1 },
    { seconds: 120, interrupted: false, pending: false, groups: 2 },
    { seconds: 600, interrupted: false, pending: false, groups: 2 },
    { seconds: 30, interrupted: true, pending: false, groups: 2 },
    { seconds: 30, interrupted: true, pending: true, groups: 2 },
  ])('groups consecutive sends: %j', ({ seconds, interrupted, pending, groups }) => {
    const at = (seconds: number) => new Date(Date.parse(BASE_TIME) + seconds * 1000).toISOString();
    const reply = { author: 'CLIENT' as const, body: 'Customer reply', received_at: at(15) };
    const view = renderConversation({
      batches: interrupted && !pending ? [batch('reply', { messages: [reply] })] : [],
      pending: interrupted && pending ? [reply] : [],
      seller_messages: [
        { author: 'SELLER', channel: 'EMAIL', body: 'Same body', received_at: at(seconds) },
        { author: 'SELLER', channel: 'WHATSAPP', body: 'Same body', received_at: at(0) },
      ],
      can_discard_ai_changes: false,
    });
    expect(view.getAllByRole('button', { name: 'Ver mensaje' })).toHaveLength(groups);
    expect(view.queryByText('Same body')).toBeNull();
    if (interrupted) expect(view.getByText('Customer reply')).toBeTruthy();
    if (groups === 1) expect(view.getByText('WhatsApp y Email')).toBeTruthy();
    fireEvent.click(view.getAllByRole('button', { name: 'Ver mensaje' })[0]!);
    expect(view.getAllByText('Same body')).toHaveLength(1);
    fireEvent.click(view.getByRole('button', { name: 'Ocultar mensaje' }));
    expect(view.queryByText('Same body')).toBeNull();
  });

  it('labels different channel bodies when expanded', () => {
    const view = renderConversation({
      batches: [],
      pending: [],
      can_discard_ai_changes: false,
      seller_messages: [
        { author: 'SELLER', channel: 'WHATSAPP', body: 'WhatsApp body', received_at: BASE_TIME },
        { author: 'SELLER', channel: 'EMAIL', body: 'Email body', received_at: BASE_TIME },
      ],
    });
    fireEvent.click(view.getByRole('button', { name: 'Ver mensaje' }));
    expect(view.getByText('WhatsApp body').closest('li')?.textContent).toContain('WhatsApp');
    expect(view.getByText('Email body').closest('li')?.textContent).toContain('Email');
  });

  it('lists each channel once and preserves sends without a channel', () => {
    const view = renderConversation({
      batches: [],
      pending: [],
      can_discard_ai_changes: false,
      seller_messages: [
        { author: 'SELLER', channel: 'WHATSAPP', body: 'Same body', received_at: BASE_TIME },
        { author: 'SELLER', channel: 'WHATSAPP', body: 'Same body', received_at: BASE_TIME },
        { author: 'SELLER', body: 'Legacy body', received_at: BASE_TIME },
      ],
    });
    expect(view.getAllByText('WhatsApp')).toHaveLength(1);
    fireEvent.click(view.getByRole('button', { name: 'Ver mensaje' }));
    expect(view.getByText('Legacy body')).toBeTruthy();
  });

  it.each(['PIPELINE_EXHAUSTED', 'PROMOTION_NOT_EARNED'] as const)(
    'words the %s no-match',
    (reason) => {
      const view = renderConversation({
        batches: [
          batch('a', {
            decision: {
              interpretation: 'Lo ve caro',
              outcome: 'NO_MATCH',
              no_match_reason: reason,
              seller_decision: null,
              decided_at: null,
              created_at: BASE_TIME,
            },
          }),
        ],
        pending: [],
        seller_messages: [],
        can_discard_ai_changes: false,
      });

      expect(view.getByText(copy.decision.noMatch[reason])).toBeTruthy();
    },
  );

  // On its own card the history starts folded: it is reference, and the quote is the work.
  it('starts folded on its own card and opens on its title', async () => {
    const view = renderConversation(
      {
        batches: [batch('a', {})],
        pending: [],
        seller_messages: [],
        can_discard_ai_changes: false,
      },
      vi.fn(),
      false,
    );

    expect(view.queryByText('mensaje a')).toBeNull();
    await act(async () => {
      fireEvent.click(view.getByRole('button', { name: copy.title }));
    });
    expect(view.getByText('mensaje a')).toBeTruthy();
  });

  // On an accepted quote no window opens, so an unbatched message came after the acceptance.
  it('reads messages after an acceptance as such, open on its own card', () => {
    const view = renderConversation(
      {
        batches: [batch('a', {})],
        pending: [{ author: 'CLIENT', body: '¿cuándo llega?', received_at: BASE_TIME }],
        seller_messages: [],
        can_discard_ai_changes: false,
      },
      vi.fn(),
      false,
      true,
    );

    expect(view.getByText('¿cuándo llega?')).toBeTruthy();
    expect(view.getByText(copy.afterAcceptance)).toBeTruthy();
    expect(view.getByText(copy.afterAcceptanceNote)).toBeTruthy();
    expect(view.queryByText(copy.pending)).toBeNull();
  });
});

describe('another open quote', () => {
  it("asks whether a message was meant for the client's other open quote", () => {
    const view = renderConversation({
      batches: [
        batch('a', {
          messages: [
            { author: 'CLIENT', body: 'sumale 5', received_at: BASE_TIME, other_live_quotes: 1 },
          ],
        }),
      ],
      pending: [],
      seller_messages: [],
      can_discard_ai_changes: false,
    });

    expect(
      view.getByText('Este cliente tiene otra cotización abierta: ¿era para esa?'),
    ).toBeTruthy();
  });
});
