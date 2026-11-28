'use client';

import { useEffect } from 'react';

interface QuoteViewedBeaconProps {
  token: string;
}

// Tells the seller the customer saw the quote; it runs after the page rendered, never on a prefetch.
export function QuoteViewedBeacon({ token }: QuoteViewedBeaconProps) {
  useEffect(() => {
    void fetch('/api/public-quote-viewed', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ token }),
      keepalive: true,
    }).catch(() => undefined);
  }, [token]);

  return null;
}
