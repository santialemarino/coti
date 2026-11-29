import { beforeEach, describe, expect, it, vi } from 'vitest';

import { apiRequest } from '@/lib/api/client';
import { getLearnedSynonyms } from '@/lib/api/learned-synonyms';

vi.mock('server-only', () => ({}));
vi.mock('@/lib/api/client', () => ({ apiRequest: vi.fn() }));
beforeEach(() => vi.clearAllMocks());

describe('getLearnedSynonyms', () => {
  it('maps each suggestion to camelCase, with the phrase spaced as it will be stored', async () => {
    vi.mocked(apiRequest).mockResolvedValue({
      items: [
        {
          id: 'm1',
          term: '\tcemento  del gris ',
          support: 4,
          product_id: 'p1',
          product_code: 'CEM',
          product_name: 'Cemento Avellaneda 50kg',
          last_seen_at: '2026-11-28T12:00:00Z',
        },
      ],
    });

    await expect(getLearnedSynonyms()).resolves.toEqual([
      {
        id: 'm1',
        term: 'cemento del gris',
        support: 4,
        productId: 'p1',
        productCode: 'CEM',
        productName: 'Cemento Avellaneda 50kg',
        lastSeenAt: '2026-11-28T12:00:00Z',
      },
    ]);
    expect(apiRequest).toHaveBeenCalledWith({ path: '/v1/products/learned-synonyms' });
  });
});
