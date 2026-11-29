import { beforeEach, describe, expect, it, vi } from 'vitest';

import { getBranchChannels } from '@/lib/api/branch-channels';
import { apiRequest } from '@/lib/api/client';

vi.mock('@/lib/api/client', () => ({ apiRequest: vi.fn() }));
beforeEach(() => vi.clearAllMocks());

describe('getBranchChannels', () => {
  it('pins the branch independently of the selection and exposes only channel metadata', async () => {
    vi.mocked(apiRequest).mockResolvedValue({
      items: [
        {
          id: 'c1',
          branch_id: 'b2',
          type: 'WHATSAPP',
          identifier: '+15556530731',
          is_active: false,
          is_configured: true,
          config: { access_token: 'must-not-reach-client' },
          health: {
            gmail_connected_at: null,
            gmail_last_synced_at: null,
            gmail_initial_sync_pending: false,
            recent_failed_sends: 2,
            recent_failed_sends_days: 7,
            last_inbound_at: '2026-11-28T12:00:00Z',
          },
        },
      ],
    });
    await expect(getBranchChannels('b2')).resolves.toEqual([
      {
        id: 'c1',
        branchId: 'b2',
        type: 'WHATSAPP',
        identifier: '+15556530731',
        isActive: false,
        isConfigured: true,
        health: {
          gmailConnectedAt: null,
          gmailLastSyncedAt: null,
          gmailInitialSyncPending: false,
          recentFailedSends: 2,
          recentFailedSendsDays: 7,
          lastInboundAt: '2026-11-28T12:00:00Z',
        },
      },
    ]);
    expect(apiRequest).toHaveBeenCalledWith({
      path: '/v1/channels',
      branchId: 'b2',
      query: { include_inactive: 'true' },
    });
  });
});
