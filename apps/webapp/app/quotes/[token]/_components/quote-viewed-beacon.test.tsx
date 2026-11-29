import { render } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { QuoteViewedBeacon } from '@/app/quotes/[token]/_components/quote-viewed-beacon';

afterEach(() => vi.unstubAllGlobals());

describe('QuoteViewedBeacon', () => {
  it('reports the view once the quote rendered', () => {
    const fetchMock = vi.fn().mockResolvedValue(new Response(null, { status: 204 }));
    vi.stubGlobal('fetch', fetchMock);

    render(<QuoteViewedBeacon token="tok-1" />);

    expect(fetchMock).toHaveBeenCalledTimes(1);
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(url).toBe('/api/public-quote-viewed');
    expect(JSON.parse(String(init.body))).toEqual({ token: 'tok-1' });
  });
});
