import { describe, expect, it } from 'vitest';

import {
  actionCount,
  FOLDED_STACKS,
  groupQueue,
} from '@/app/(protected)/rfqs/_components/rfq-queue-groups';
import type { CustomerReply, RfqRecord, RfqStatus } from '@/lib/api/rfqs';

interface OrderFacts extends Partial<RfqRecord> {
  archived?: boolean;
  saleComplete?: boolean;
  acceptanceUnconfirmed?: boolean;
  customerReply?: CustomerReply | null;
}

it('places unread held material in the existing customer message stack for open orders', () => {
  const orders = [
    { ...order('draft', 'GENERATED'), unreadHeldMaterialAt: '2026-10-02T11:00:00.000Z' },
    { ...order('quoted', 'QUOTED'), unreadHeldMaterialAt: '2026-10-02T12:00:00.000Z' },
    order('sent', 'SENT', {
      unreadHeldMaterialAt: '2026-10-02T13:00:00.000Z',
      customerReply: { ...QUESTION, createdAt: '2026-10-02T10:00:00.000Z' },
    }),
    order('seen', 'GENERATED'),
  ];
  const groups = groupQueue(orders);
  expect(
    groups.find(({ stack }) => stack === 'CUSTOMER_WROTE')?.records.map(({ id }) => id),
  ).toEqual(['sent', 'draft', 'quoted']);
  expect(groups.find(({ stack }) => stack === 'GENERATED')?.records.map(({ id }) => id)).toEqual([
    'seen',
  ]);
});

const QUESTION: CustomerReply = {
  reason: 'CUSTOMER_QUESTION',
  replyAcceptance: null,
  createdAt: '2026-10-02T12:00:00.000Z',
};

function order(
  id: string,
  status: RfqStatus,
  {
    archived = false,
    saleComplete = false,
    acceptanceUnconfirmed = false,
    customerReply = null,
    ...timing
  }: OrderFacts = {},
): RfqRecord {
  return {
    id,
    quoteNumber: null,
    client: '',
    createdAt: '2026-10-01T12:00:00.000Z',
    waitingSince: '2026-10-01T12:00:00.000Z',
    lastActivityAt: '2026-10-01T12:00:00.000Z',
    stale: false,
    channel: 'email',
    seller: '',
    sellerId: null,
    branch: 'Morón',
    branchId: 'b1',
    quoteId: null,
    itemCount: 0,
    reviewCount: 0,
    status,
    needsFollowup: false,
    followupFlaggedAt: null,
    paidAt: null,
    invoiceWaivedAt: null,
    invoiced: false,
    invoicePending: false,
    saleComplete,
    archived,
    acceptanceUnconfirmed,
    customerReply,
    ...timing,
  };
}

describe('groupQueue', () => {
  /*
   * Who has to act: an acceptance to confirm, what else waits on the seller, the replies to read,
   * the open sales, what waits on others, the closed outcomes.
   */
  it('orders the stacks by who has to act, whatever order the list came in', () => {
    const groups = groupQueue([
      order('wrote', 'SENT', { customerReply: QUESTION }),
      order('to-confirm', 'ACCEPTED', { acceptanceUnconfirmed: true }),
      order('rejected', 'REJECTED'),
      order('done', 'ACCEPTED', { saleComplete: true }),
      order('received', 'RECEIVED'),
      order('sent', 'SENT'),
      order('open', 'ACCEPTED'),
      order('quoted', 'QUOTED'),
      order('generated', 'GENERATED'),
      order('failed', 'FAILED'),
      order('change', 'CHANGE_REQUESTED'),
    ]);

    expect(groups.map((group) => group.stack)).toEqual([
      'ACCEPTANCE_TO_CONFIRM',
      'CHANGE_REQUESTED',
      'FAILED',
      'GENERATED',
      'QUOTED',
      'RECEIVED',
      'CUSTOMER_WROTE',
      'TO_CLOSE',
      'SENT',
      'COMPLETED',
      'REJECTED',
    ]);
  });

  it('splits accepted orders by whether the sale is complete', () => {
    const groups = groupQueue([
      order('a', 'ACCEPTED', { saleComplete: true }),
      order('b', 'ACCEPTED'),
      order('c', 'ACCEPTED', { saleComplete: true }),
    ]);

    expect(groups.map((group) => [group.stack, group.records.map((record) => record.id)])).toEqual([
      ['TO_CLOSE', ['b']],
      ['COMPLETED', ['a', 'c']],
    ]);
  });

  it('takes an acceptance to confirm out of the open sales, whatever its closure', () => {
    const groups = groupQueue([
      order('open', 'ACCEPTED'),
      order('confirm', 'ACCEPTED', { acceptanceUnconfirmed: true, saleComplete: true }),
    ]);

    expect(groups.map((group) => [group.stack, group.records.map((record) => record.id)])).toEqual([
      ['ACCEPTANCE_TO_CONFIRM', ['confirm']],
      ['TO_CLOSE', ['open']],
    ]);
  });

  // A reply is only news on a quote still out for an answer; elsewhere the status decides.
  it('moves a sent order with an unread reply to its own stack, and nothing else', () => {
    const groups = groupQueue([
      order('quiet', 'SENT'),
      order('wrote', 'SENT', { customerReply: QUESTION }),
      order('change', 'CHANGE_REQUESTED', { customerReply: QUESTION }),
      order('archived', 'SENT', { customerReply: QUESTION, archived: true }),
    ]);

    expect(groups.map((group) => [group.stack, group.records.map((record) => record.id)])).toEqual([
      ['CHANGE_REQUESTED', ['change']],
      ['CUSTOMER_WROTE', ['wrote']],
      ['SENT', ['quiet']],
      ['ARCHIVED', ['archived']],
    ]);
  });

  // Equal priority is stable even when a poll returns the records in a different order.
  it('breaks equal sent times by id regardless of incoming order', () => {
    const [group] = groupQueue([order('zeta', 'SENT'), order('alfa', 'SENT')]);

    expect(group?.records.map((record) => record.id)).toEqual(['alfa', 'zeta']);
  });

  // An order from five hours ago comes before one from five minutes ago in its action stack.
  it('puts what has waited longest first inside an action stack', () => {
    const recent = { ...order('recent', 'GENERATED'), waitingSince: '2026-11-28T14:55:00.000Z' };
    const old = { ...order('old', 'GENERATED'), waitingSince: '2026-11-28T10:00:00.000Z' };

    const [group] = groupQueue([recent, old]);

    expect(group?.records.map((record) => record.id)).toEqual(['old', 'recent']);
  });

  it('counts only the orders that wait on the seller', () => {
    expect(
      actionCount([
        order('a', 'GENERATED'),
        order('b', 'SENT'),
        order('c', 'CHANGE_REQUESTED'),
        order('d', 'GENERATED', { archived: true }),
      ]),
    ).toBe(2);
  });

  it('puts archived orders last in a separate folded stack', () => {
    const groups = groupQueue([order('a', 'SENT'), order('b', 'REJECTED', { archived: true })]);

    expect(groups.map((group) => group.stack)).toEqual(['SENT', 'ARCHIVED']);
    expect(FOLDED_STACKS.has('ARCHIVED')).toBe(true);
  });
});

const NOW = Date.parse('2026-12-02T12:00:00Z');
const daysAgo = (days: number) => new Date(NOW - days * 86_400_000).toISOString();
const daysAhead = (days: number) => new Date(NOW + days * 86_400_000).toISOString();

describe('queue waiting and activity', () => {
  it('ranks current-state waiting ahead of request age in every action stack', () => {
    for (const status of [
      'GENERATED',
      'FAILED',
      'QUOTED',
      'CHANGE_REQUESTED',
      'ACCEPTED',
    ] as const) {
      const old = order('old-request', status, {
        createdAt: daysAgo(14),
        waitingSince: daysAgo(1 / 24),
      });
      const waiting = order('waiting', status, { createdAt: daysAgo(2), waitingSince: daysAgo(1) });
      expect(groupQueue([old, waiting])[0]?.records.map((r) => r.id)).toEqual([
        'waiting',
        'old-request',
      ]);
    }
  });

  it('puts fresh waiting ahead of stale orders and stale activity newest first', () => {
    const records = [
      order('stale-old', 'GENERATED', {
        stale: true,
        waitingSince: daysAgo(56),
        lastActivityAt: daysAgo(56),
      }),
      order('stale-recent', 'GENERATED', {
        stale: true,
        waitingSince: daysAgo(60),
        lastActivityAt: daysAgo(30),
      }),
      order('fresh', 'GENERATED', { waitingSince: daysAgo(4) }),
    ];
    expect(groupQueue(records)[0]?.records.map((r) => r.id)).toEqual([
      'fresh',
      'stale-recent',
      'stale-old',
    ]);
    expect(actionCount(records)).toBe(1);
  });

  it('uses reply time for customer news and the supplied waiting time for acceptance', () => {
    const recent = order('old-request', 'SENT', {
      createdAt: daysAgo(14),
      waitingSince: daysAgo(14),
      customerReply: { ...QUESTION, createdAt: daysAgo(1 / 24) },
    });
    const waiting = order('waiting', 'SENT', {
      waitingSince: daysAgo(1 / 24),
      customerReply: { ...QUESTION, createdAt: daysAgo(1) },
    });
    expect(groupQueue([recent, waiting])[0]?.records.map((r) => r.id)).toEqual([
      'waiting',
      'old-request',
    ]);
    const acceptance = [
      order('b', 'ACCEPTED', { acceptanceUnconfirmed: true, waitingSince: daysAgo(1) }),
      order('a', 'ACCEPTED', { acceptanceUnconfirmed: true, waitingSince: daysAgo(2) }),
    ];
    expect(groupQueue(acceptance)[0]?.records.map((r) => r.id)).toEqual(['a', 'b']);
  });

  it('orders sent quotes by follow-up expiry, send time and expired deadlines', () => {
    const records = [
      order('expired-old', 'SENT', { needsFollowup: true, expiresAt: daysAgo(5) }),
      order('plain-old', 'SENT', { waitingSince: daysAgo(2), expiresAt: daysAhead(8) }),
      order('flag-five', 'SENT', { needsFollowup: true, expiresAt: daysAhead(5) }),
      order('plain-new', 'SENT', { waitingSince: daysAgo(1), expiresAt: daysAhead(10) }),
      order('flag-one', 'SENT', { needsFollowup: true, expiresAt: daysAhead(1) }),
      order('expired-new', 'SENT', { expiresAt: daysAgo(1) }),
      order('flag-no-expiry', 'SENT', { needsFollowup: true, expiresAt: null }),
      order('plain-no-expiry', 'SENT', { waitingSince: daysAhead(1), expiresAt: null }),
    ];
    expect(groupQueue(records, NOW)[0]?.records.map((r) => r.id)).toEqual([
      'flag-one',
      'flag-five',
      'flag-no-expiry',
      'plain-new',
      'plain-old',
      'plain-no-expiry',
      'expired-new',
      'expired-old',
    ]);
  });

  it('treats expiry at the current instant as expired and reorders as time passes', () => {
    const records = [
      order('flag', 'SENT', { needsFollowup: true, expiresAt: daysAhead(1) }),
      order('plain', 'SENT', { expiresAt: daysAhead(5) }),
    ];
    expect(groupQueue(records, NOW)[0]?.records.map((r) => r.id)).toEqual(['flag', 'plain']);
    expect(groupQueue(records, Date.parse(daysAhead(1)))[0]?.records.map((r) => r.id)).toEqual([
      'plain',
      'flag',
    ]);
  });

  it('breaks action and stale ties by id without mutating the incoming list', () => {
    for (const stale of [false, true]) {
      const records = [order('z', 'GENERATED', { stale }), order('a', 'GENERATED', { stale })];
      expect(groupQueue(records)[0]?.records.map((r) => r.id)).toEqual(['a', 'z']);
      expect(records.map((r) => r.id)).toEqual(['z', 'a']);
    }
  });
});
