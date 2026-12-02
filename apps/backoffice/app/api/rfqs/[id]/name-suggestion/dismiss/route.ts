import { forwardToApi } from '@/lib/api/upstream';

export async function POST(request: Request, { params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return forwardToApi(request, {
    path: `/v1/rfqs/${encodeURIComponent(id)}/name-suggestion/dismiss`,
    method: 'POST',
  });
}
