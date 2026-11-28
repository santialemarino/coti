import { forwardToApi } from '@/lib/api/upstream';

/*
 * BFF proxy for POST /v1/rfqs/:rfqId/split-appended. Moves what later WhatsApp messages added to an
 * order into an order of their own.
 */
export async function POST(request: Request, { params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return forwardToApi(request, { path: `/v1/rfqs/${id}/split-appended`, method: 'POST' });
}
