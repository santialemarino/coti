import { beforeEach, describe, expect, it, vi } from 'vitest';

import {
  approveLearnedSynonym,
  dismissLearnedSynonym,
} from '@/app/(protected)/settings/catalog/learned/actions';
import { ApiError } from '@/lib/api/errors';

vi.mock('next/cache', () => ({ revalidatePath: vi.fn() }));
vi.mock('@/lib/auth/session', () => ({ requireAdmin: vi.fn() }));
vi.mock('@/lib/api/client', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/api/client')>()),
  apiRequest: vi.fn(),
}));

const { apiRequest } = await import('@/lib/api/client');
const ID = 'c0000000-0000-4000-8000-000000000001';

beforeEach(() => vi.clearAllMocks());

describe('learned synonym actions', () => {
  it('approves and dismisses through their own routes', async () => {
    vi.mocked(apiRequest).mockResolvedValue(undefined);
    await expect(approveLearnedSynonym(ID)).resolves.toEqual({ ok: true });
    await expect(dismissLearnedSynonym(ID)).resolves.toEqual({ ok: true });
    expect(apiRequest).toHaveBeenNthCalledWith(1, {
      path: `/v1/products/learned-synonyms/${ID}/approve`,
      method: 'POST',
    });
    expect(apiRequest).toHaveBeenNthCalledWith(2, {
      path: `/v1/products/learned-synonyms/${ID}/dismiss`,
      method: 'POST',
    });
  });

  it('refuses a malformed id and passes an API refusal through', async () => {
    expect(await approveLearnedSynonym('nope')).toEqual({ error: 'INVALID_BODY' });
    expect(apiRequest).not.toHaveBeenCalled();
    vi.mocked(apiRequest).mockRejectedValue(new ApiError('CONFLICT', 409));
    expect(await approveLearnedSynonym(ID)).toEqual({ error: 'CONFLICT' });
  });
});
