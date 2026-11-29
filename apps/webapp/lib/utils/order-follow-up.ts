const WHATSAPP_CHAT_URL = 'https://wa.me/';

// wa.me needs the full international number as digits; anything stored without the country code
// is shown but not linked, because the link would open a chat with someone else.
export function whatsAppURL(number: string, text?: string): string | null {
  if (!number.trim().startsWith('+')) return null;
  const digits = number.replace(/\D/g, '');
  if (!digits) return null;
  return WHATSAPP_CHAT_URL + digits + (text ? `?text=${encodeURIComponent(text)}` : '');
}

export function mailURL(email: string, subject: string): string {
  return `mailto:${email}?subject=${encodeURIComponent(subject)}`;
}

// The calendar date of an instant in a time zone, as YYYY-MM-DD.
function calendarDate(instant: Date, timeZone: string): string {
  return new Intl.DateTimeFormat('en-CA', { timeZone, dateStyle: 'short' }).format(instant);
}

// Whole calendar days from now until the instant, in the customer's time zone: 0 is today.
export function daysUntil(expiresAt: string, now: Date, timeZone: string): number {
  const from = Date.parse(calendarDate(now, timeZone));
  const to = Date.parse(calendarDate(new Date(expiresAt), timeZone));
  return Math.round((to - from) / 86_400_000);
}

interface QuotedOrder {
  status: string;
  expiresAt: string | null;
}

// A sent quote the customer can still answer.
export function awaitsAnswer(order: QuotedOrder, now: Date): boolean {
  return (
    order.status === 'SENT' &&
    order.expiresAt !== null &&
    Date.parse(order.expiresAt) > now.getTime()
  );
}

// A sent quote whose validity ran out before the customer answered.
export function expiredUnanswered(order: QuotedOrder, now: Date): boolean {
  return (
    order.status === 'SENT' &&
    order.expiresAt !== null &&
    Date.parse(order.expiresAt) <= now.getTime()
  );
}
