import 'server-only';

import { unstable_rethrow } from 'next/navigation';

import { apiRequest } from '@/lib/api/client';
import {
  mapRfqAttachments,
  type RfqAttachmentListRaw,
  type RfqAttachmentSnapshot,
} from '@/lib/api/rfq-attachments';

export async function listRfqAttachmentsServer(
  rfqId: string,
  branchId: string,
): Promise<RfqAttachmentSnapshot | null> {
  try {
    const data = await apiRequest<RfqAttachmentListRaw>({
      path: `/v1/rfqs/${encodeURIComponent(rfqId)}/attachments`,
      branchId,
    });
    return { files: mapRfqAttachments(data), fetchedAt: Date.now() };
  } catch (error) {
    unstable_rethrow(error);
    return null;
  }
}
