import { describe, expect, it } from 'vitest';

import {
  awaitsAnswer,
  daysUntil,
  expiredUnanswered,
  whatsAppURL,
} from '@/lib/utils/order-follow-up';

const TZ = 'America/Argentina/Buenos_Aires';

describe('order follow-up', () => {
  it('counts calendar days in the customer time zone', () => {
    const now = new Date('2026-11-29T23:30:00-03:00');
    expect(daysUntil('2026-11-29T23:59:00-03:00', now, TZ)).toBe(0);
    expect(daysUntil('2026-11-30T00:10:00-03:00', now, TZ)).toBe(1);
    expect(daysUntil('2026-12-02T12:00:00-03:00', now, TZ)).toBe(3);
  });

  it('separates a quote still open from one that expired, and leaves other statuses alone', () => {
    const now = new Date('2026-11-29T12:00:00Z');
    const open = { status: 'SENT', expiresAt: '2026-11-30T12:00:00Z' };
    const late = { status: 'SENT', expiresAt: '2026-11-28T12:00:00Z' };
    expect([awaitsAnswer(open, now), expiredUnanswered(open, now)]).toEqual([true, false]);
    expect([awaitsAnswer(late, now), expiredUnanswered(late, now)]).toEqual([false, true]);
    const accepted = { ...late, status: 'ACCEPTED' };
    expect([awaitsAnswer(accepted, now), expiredUnanswered(accepted, now)]).toEqual([false, false]);
  });

  it('links only an international WhatsApp number', () => {
    expect(whatsAppURL('+54 9 11 5555-0101', 'hola')).toBe('https://wa.me/5491155550101?text=hola');
    expect(whatsAppURL('11 5555-0101')).toBeNull();
  });
});
