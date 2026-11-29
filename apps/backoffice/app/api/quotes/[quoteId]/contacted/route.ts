import { forwardToApi } from '@/lib/api/upstream';

// BFF proxy for POST /v1/quotes/:quoteId/contacted: the seller already wrote to the client.
export async function POST(request: Request, { params }: { params: Promise<{ quoteId: string }> }) {
  const { quoteId } = await params;
  return forwardToApi(request, { path: `/v1/quotes/${quoteId}/contacted`, method: 'POST' });
}
