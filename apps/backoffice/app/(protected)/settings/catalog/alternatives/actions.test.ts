import { beforeEach, describe, expect, it, vi } from 'vitest';

import {
  approveAlternatives,
  suggestAlternatives,
} from '@/app/(protected)/settings/catalog/alternatives/actions';
import { ApiError } from '@/lib/api/errors';

vi.mock('next/cache', () => ({ revalidatePath: vi.fn() }));
vi.mock('@/lib/auth/session', () => ({ requireAdmin: vi.fn() }));
vi.mock('@/lib/api/client', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/api/client')>()),
  apiRequest: vi.fn(),
}));

const { apiRequest } = await import('@/lib/api/client');
const { revalidatePath } = await import('next/cache');

const BRANCH = 'b0000000-0000-4000-8000-000000000001';
const PRODUCT = 'c0000000-0000-4000-8000-000000000001';
const ALTERNATIVE = 'c0000000-0000-4000-8000-000000000002';

beforeEach(() => vi.clearAllMocks());

describe('suggestAlternatives', () => {
  it('reads the next batch at the branch and maps it to camelCase', async () => {
    vi.mocked(apiRequest).mockResolvedValue({
      items: [
        {
          product: {
            id: PRODUCT,
            code: 'CEM',
            name: 'Cemento',
            unit: 'bolsa',
            price: '100.00',
            currency: 'ARS',
          },
          economy: {
            id: ALTERNATIVE,
            code: null,
            name: 'Cemento B',
            unit: 'bolsa',
            price: '80.00',
            currency: 'ARS',
          },
          premium: null,
        },
      ],
      reviewed: 50,
      next_after: PRODUCT,
    });

    const result = await suggestAlternatives(BRANCH, PRODUCT);

    expect(apiRequest).toHaveBeenCalledWith({
      path: '/v1/products/alternative-suggestions',
      branchId: BRANCH,
      query: { after: PRODUCT },
    });
    expect(result).toEqual({
      ok: true,
      page: {
        items: [
          {
            product: {
              id: PRODUCT,
              code: 'CEM',
              name: 'Cemento',
              unit: 'bolsa',
              price: '100.00',
              currency: 'ARS',
            },
            economy: {
              id: ALTERNATIVE,
              code: null,
              name: 'Cemento B',
              unit: 'bolsa',
              price: '80.00',
              currency: 'ARS',
            },
            premium: null,
          },
        ],
        reviewed: 50,
        nextAfter: PRODUCT,
      },
    });
  });

  it('refuses a malformed cursor and passes an API refusal through', async () => {
    expect(await suggestAlternatives(BRANCH, 'not-a-uuid')).toEqual({ error: 'INVALID_BODY' });
    expect(apiRequest).not.toHaveBeenCalled();
    vi.mocked(apiRequest).mockRejectedValue(new ApiError('NOT_CONFIGURED', 503));
    expect(await suggestAlternatives(BRANCH)).toEqual({ error: 'NOT_CONFIGURED' });
  });
});

describe('approveAlternatives', () => {
  it('sends the approvals in snake_case, refreshes the catalog and counts the skipped ones', async () => {
    vi.mocked(apiRequest).mockResolvedValue({ approved: 1, skipped: [{}] });

    const result = await approveAlternatives(BRANCH, [
      { productId: PRODUCT, type: 'ECONOMY', alternativeId: ALTERNATIVE },
    ]);

    expect(apiRequest).toHaveBeenCalledWith({
      path: '/v1/products/alternative-suggestions/approve',
      method: 'POST',
      branchId: BRANCH,
      body: { items: [{ product_id: PRODUCT, type: 'ECONOMY', alternative_id: ALTERNATIVE }] },
    });
    expect(result).toEqual({ ok: true, approved: 1, skipped: 1 });
    expect(revalidatePath).toHaveBeenCalledWith('/settings/catalog');
  });

  it('refuses an empty or malformed approval before calling the API', async () => {
    expect(await approveAlternatives(BRANCH, [])).toEqual({ error: 'INVALID_BODY' });
    expect(
      await approveAlternatives(BRANCH, [
        { productId: PRODUCT, type: 'EQUIVALENT' as 'ECONOMY', alternativeId: ALTERNATIVE },
      ]),
    ).toEqual({ error: 'INVALID_BODY' });
    expect(apiRequest).not.toHaveBeenCalled();
  });
});
