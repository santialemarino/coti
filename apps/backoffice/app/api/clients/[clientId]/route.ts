import { forwardToApi } from '@/lib/api/upstream';

export async function DELETE(
  request: Request,
  { params }: { params: Promise<{ clientId: string }> },
) {
  const { clientId } = await params;
  return forwardToApi(request, {
    path: `/v1/clients/${encodeURIComponent(clientId)}`,
    method: 'DELETE',
    fallbackToOnlyBranch: false,
  });
}
