import { unstable_rethrow } from 'next/navigation';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import { apiRequest } from '@/lib/api/client';
import { listRfqAttachmentsServer } from '@/lib/api/rfq-attachments-server';

vi.mock('next/navigation', () => ({ unstable_rethrow: vi.fn() }));
vi.mock('@/lib/api/client', () => ({ apiRequest: vi.fn() }));

beforeEach(() => vi.resetAllMocks());
afterEach(() => vi.restoreAllMocks());

it('scopes the attachment read to its branch and maps the prepared files', async () => {
  vi.spyOn(Date, 'now').mockReturnValue(1234);
  vi.mocked(apiRequest).mockResolvedValue({
    attachments: [
      {
        id: 'file-1',
        original_filename: 'order.jpg',
        processing_status: 'DONE',
        type: 'IMAGE',
        url: 'https://storage.example/order',
      },
    ],
  });

  expect(await listRfqAttachmentsServer('rfq/1', 'branch-1')).toEqual({
    fetchedAt: 1234,
    files: [
      {
        id: 'file-1',
        name: 'order.jpg',
        status: 'DONE',
        type: 'IMAGE',
        url: 'https://storage.example/order',
      },
    ],
  });
  expect(apiRequest).toHaveBeenCalledWith({
    path: '/v1/rfqs/rfq%2F1/attachments',
    branchId: 'branch-1',
  });
});

it('leaves a failed server read available for the client retry', async () => {
  const error = new Error('Unavailable');
  vi.mocked(apiRequest).mockRejectedValue(error);
  expect(await listRfqAttachmentsServer('rfq-1', 'branch-1')).toBeNull();
  expect(unstable_rethrow).toHaveBeenCalledWith(error);
});

it('preserves framework control flow instead of converting it to a missing snapshot', async () => {
  const redirect = new Error('Redirect');
  vi.mocked(apiRequest).mockRejectedValue(redirect);
  vi.mocked(unstable_rethrow).mockImplementationOnce(() => {
    throw redirect;
  });
  await expect(listRfqAttachmentsServer('rfq-1', 'branch-1')).rejects.toBe(redirect);
});
