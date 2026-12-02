export interface RfqAttachment {
  id: string;
  name: string | null;
  type?: string;
  status: string;
  url: string;
}

export interface RfqAttachmentListRaw {
  attachments: Array<{
    id: string;
    original_filename: string | null;
    processing_status: string;
    type?: string;
    url: string;
  }>;
}

export interface RfqAttachmentSnapshot {
  files: RfqAttachment[];
  fetchedAt: number;
}

export async function listRfqAttachments(
  rfqId: string,
  branchId: string,
): Promise<RfqAttachment[]> {
  const response = await fetch(`/api/rfqs/${encodeURIComponent(rfqId)}/attachments`, {
    cache: 'no-store',
    headers: { 'X-Branch-Id': branchId },
  });
  if (!response.ok) throw new Error('Unable to load RFQ attachments');
  return mapRfqAttachments((await response.json()) as RfqAttachmentListRaw);
}

export function mapRfqAttachments(data: RfqAttachmentListRaw): RfqAttachment[] {
  return data.attachments.map((item) => ({
    id: item.id,
    name: item.original_filename,
    ...(item.type ? { type: item.type } : {}),
    status: item.processing_status,
    url: item.url,
  }));
}
