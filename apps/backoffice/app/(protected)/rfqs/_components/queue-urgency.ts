import type { SendTrackingStatus } from '@/lib/api/rfqs';

const MINUTE_MS = 60_000;
const HOUR_MS = 60 * MINUTE_MS;
const DAY_MS = 24 * HOUR_MS;

export interface Elapsed {
  unit: 'minutes' | 'hours' | 'days';
  count: number;
}

// How long ago iso was, in the largest unit that reads naturally; a minute at least.
export function elapsedSince(iso: string, now: number): Elapsed {
  const ms = Math.max(0, now - Date.parse(iso));
  if (ms < HOUR_MS) return { unit: 'minutes', count: Math.max(1, Math.floor(ms / MINUTE_MS)) };
  if (ms < DAY_MS) return { unit: 'hours', count: Math.floor(ms / HOUR_MS) };
  return { unit: 'days', count: Math.floor(ms / DAY_MS) };
}

export type ExpiryUrgency = 'expired' | 'today' | 'tomorrow';

// Whether a sent quote expires soon enough to chase: already, later today or tomorrow, by local day.
export function expiryUrgency(expiresAt: string | null, now: number): ExpiryUrgency | null {
  if (!expiresAt) return null;
  const expires = new Date(expiresAt);
  if (expires.getTime() <= now) return 'expired';
  const today = new Date(now);
  const tomorrow = new Date(today.getFullYear(), today.getMonth(), today.getDate() + 1);
  const sameDay = (a: Date, b: Date) =>
    a.getFullYear() === b.getFullYear() &&
    a.getMonth() === b.getMonth() &&
    a.getDate() === b.getDate();
  if (sameDay(expires, today)) return 'today';
  if (sameDay(expires, tomorrow)) return 'tomorrow';
  return null;
}

export type DeliveryState = 'read' | 'delivered' | 'notDelivered' | 'sent';

// How the latest message carrying the quote went, as a follow-up reads it.
export function deliveryState(status: SendTrackingStatus | null): DeliveryState | null {
  switch (status) {
    case 'VIEWED':
      return 'read';
    case 'DELIVERED':
      return 'delivered';
    case 'FAILED':
      return 'notDelivered';
    case 'SENT':
      return 'sent';
    default:
      return null;
  }
}
