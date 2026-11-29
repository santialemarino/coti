import { forwardToApi } from '@/lib/api/upstream';

// BFF proxy for POST /v1/quotes/:quoteId/items/confirm-suggested: settles several suggested lines.
export async function POST(request: Request, { params }: { params: Promise<{ quoteId: string }> }) {
  const { quoteId } = await params;
  return forwardToApi(request, {
    path: `/v1/quotes/${quoteId}/items/confirm-suggested`,
    method: 'POST',
    body: await request.text(),
  });
}
