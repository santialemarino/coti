import { NextRequest, NextResponse } from 'next/server';

import { markPublicQuoteViewed } from '@/lib/api/public-quotes';
import { getCustomerToken } from '@/lib/auth/customer-session';
import { isSameOrigin } from '@/lib/auth/same-origin';

/*
 * The quote page calls this once the quote has rendered, so the seller sees when the customer saw
 * it. The browser cannot call the API (no CORS), so it goes through this same-origin route.
 */
export async function POST(request: NextRequest) {
  if (!isSameOrigin(request)) return NextResponse.json({ error: 'FORBIDDEN' }, { status: 403 });
  if (!(await getCustomerToken()))
    return NextResponse.json({ error: 'UNAUTHENTICATED' }, { status: 401 });
  const body = (await request.json().catch(() => null)) as { token?: unknown } | null;
  if (!body || typeof body.token !== 'string' || body.token === '') {
    return NextResponse.json({ error: 'BAD_REQUEST' }, { status: 400 });
  }
  const recorded = await markPublicQuoteViewed(body.token).catch(() => false);
  return new NextResponse(null, { status: recorded ? 204 : 502 });
}
