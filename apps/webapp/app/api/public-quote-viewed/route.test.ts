import { NextRequest } from 'next/server';
import { describe, expect, it, vi } from 'vitest';

import { POST } from './route';

vi.mock('@/lib/auth/customer-session', () => ({
  getCustomerToken: async () => 'customer-session',
}));

vi.mock('@/lib/api/public-quotes', async (original) => ({
  ...(await original<typeof import('@/lib/api/public-quotes')>()),
  markPublicQuoteViewed: vi.fn(),
}));

const { markPublicQuoteViewed } = await import('@/lib/api/public-quotes');

function seen(body: unknown, origin = 'http://localhost') {
  return new NextRequest('http://localhost/api/public-quote-viewed', {
    method: 'POST',
    headers: { origin },
    body: JSON.stringify(body),
  });
}

describe('POST /api/public-quote-viewed', () => {
  it('records the view for the token', async () => {
    vi.mocked(markPublicQuoteViewed).mockResolvedValue(true);

    const response = await POST(seen({ token: 'tok-1' }));

    expect(response.status).toBe(204);
    expect(markPublicQuoteViewed).toHaveBeenCalledWith('tok-1');
  });

  it('refuses another origin and a missing token without calling the API', async () => {
    vi.mocked(markPublicQuoteViewed).mockClear();

    expect((await POST(seen({ token: 'tok-1' }, 'https://evil.example'))).status).toBe(403);
    expect((await POST(seen({}))).status).toBe(400);
    expect(markPublicQuoteViewed).not.toHaveBeenCalled();
  });

  it('reports an API refusal', async () => {
    vi.mocked(markPublicQuoteViewed).mockResolvedValue(false);

    expect((await POST(seen({ token: 'tok-1' }))).status).toBe(502);
  });
});
