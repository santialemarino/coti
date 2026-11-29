import 'server-only';

import type { ChannelType } from '@/lib/api/channels';
import { apiRequest } from '@/lib/api/client';

interface ChannelHealthRaw {
  gmail_connected_at: string | null;
  gmail_last_synced_at: string | null;
  gmail_initial_sync_pending: boolean;
  recent_failed_sends: number;
  recent_failed_sends_days: number;
  last_inbound_at: string | null;
}

interface BranchChannelRaw {
  id: string;
  branch_id: string;
  type: ChannelType;
  identifier: string | null;
  is_active: boolean;
  is_configured: boolean;
  health?: ChannelHealthRaw;
}

export interface ChannelHealth {
  gmailConnectedAt: string | null;
  gmailLastSyncedAt: string | null;
  gmailInitialSyncPending: boolean;
  recentFailedSends: number;
  recentFailedSendsDays: number;
  lastInboundAt: string | null;
}

export interface BranchChannel {
  id: string;
  branchId: string;
  type: ChannelType;
  identifier: string | null;
  isActive: boolean;
  isConfigured: boolean;
  health: ChannelHealth | null;
}

function mapHealth(raw: ChannelHealthRaw): ChannelHealth {
  return {
    gmailConnectedAt: raw.gmail_connected_at,
    gmailLastSyncedAt: raw.gmail_last_synced_at,
    gmailInitialSyncPending: raw.gmail_initial_sync_pending,
    recentFailedSends: raw.recent_failed_sends,
    recentFailedSendsDays: raw.recent_failed_sends_days,
    lastInboundAt: raw.last_inbound_at,
  };
}

function mapChannel(raw: BranchChannelRaw): BranchChannel {
  return {
    id: raw.id,
    branchId: raw.branch_id,
    type: raw.type,
    identifier: raw.identifier,
    isActive: raw.is_active,
    isConfigured: raw.is_configured,
    health: raw.health ? mapHealth(raw.health) : null,
  };
}

export async function getBranchChannels(branchId: string): Promise<BranchChannel[]> {
  const { items } = await apiRequest<{ items: BranchChannelRaw[] }>({
    path: '/v1/channels',
    branchId,
    query: { include_inactive: 'true' },
  });
  return items.map(mapChannel);
}

export interface WhatsAppSignupSettings {
  appId?: string;
  configurationId?: string;
  graphVersion?: string;
  received: boolean;
}

export async function getWhatsAppSignupSettings(
  branchId: string,
  channelId: string,
): Promise<WhatsAppSignupSettings> {
  const result = await apiRequest<{
    app_id?: string;
    configuration_id?: string;
    graph_version?: string;
    received: boolean;
  }>({ path: `/v1/channels/${channelId}/whatsapp/signup`, branchId });
  return {
    appId: result.app_id,
    configurationId: result.configuration_id,
    graphVersion: result.graph_version,
    received: result.received,
  };
}
