import { redirect } from 'next/navigation';

import { ROUTES } from '@/config/routes';

// The channels live on the branch's own page now; an old link lands there.
export default async function BranchChannelsPage({
  params,
}: {
  params: Promise<{ branchId: string }>;
}) {
  const { branchId } = await params;
  redirect(ROUTES.branchDetail(branchId));
}
