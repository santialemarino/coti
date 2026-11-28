import { describe, expect, it } from 'vitest';

import {
  deliveryState,
  elapsedSince,
  expiryUrgency,
} from '@/app/(protected)/rfqs/_components/queue-urgency';

const NOW = new Date(2026, 10, 28, 15, 0).getTime();

describe('elapsedSince', () => {
  it('reads minutes, hours and days', () => {
    expect(elapsedSince(new Date(NOW - 20_000).toISOString(), NOW)).toEqual({
      unit: 'minutes',
      count: 1,
    });
    expect(elapsedSince(new Date(NOW - 5 * 3_600_000).toISOString(), NOW)).toEqual({
      unit: 'hours',
      count: 5,
    });
    expect(elapsedSince(new Date(NOW - 3 * 86_400_000).toISOString(), NOW)).toEqual({
      unit: 'days',
      count: 3,
    });
  });
});

describe('expiryUrgency', () => {
  it('flags today, tomorrow and expired, and nothing later', () => {
    expect(expiryUrgency(new Date(2026, 10, 28, 22, 0).toISOString(), NOW)).toBe('today');
    expect(expiryUrgency(new Date(2026, 10, 29, 9, 0).toISOString(), NOW)).toBe('tomorrow');
    expect(expiryUrgency(new Date(2026, 10, 28, 14, 0).toISOString(), NOW)).toBe('expired');
    expect(expiryUrgency(new Date(2026, 10, 30, 9, 0).toISOString(), NOW)).toBeNull();
    expect(expiryUrgency(null, NOW)).toBeNull();
  });
});

describe('deliveryState', () => {
  it('tells a read quote from one that never arrived', () => {
    expect(deliveryState('VIEWED')).toBe('read');
    expect(deliveryState('FAILED')).toBe('notDelivered');
    expect(deliveryState('DELIVERED')).toBe('delivered');
    expect(deliveryState(null)).toBeNull();
  });
});
