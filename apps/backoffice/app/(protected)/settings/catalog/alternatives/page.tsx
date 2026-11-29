import { notFound } from 'next/navigation';
import { getTranslations } from 'next-intl/server';

import { Callout } from '@repo/ui/components';
import { PageHeader } from '@/app/(protected)/_components/page-header';
import { AlternativeSuggestions } from '@/app/(protected)/settings/catalog/alternatives/_components/alternative-suggestions';
import { getBranches } from '@/lib/api/branches';
import { getEffectiveBranchId } from '@/lib/auth/branch';
import { requireAdmin } from '@/lib/auth/session';
import { generatePageMetadata } from '@/lib/utils/page';

export const generateMetadata = () => generatePageMetadata('catalogAlternatives');

export default async function CatalogAlternativesPage({
  searchParams,
}: {
  searchParams: Promise<{ branch_id?: string | string[] }>;
}) {
  await requireAdmin();
  const t = await getTranslations('catalogImport');
  const tPage = await getTranslations('alternativeSuggestions');
  const branches = await getBranches();
  const requested = (await searchParams).branch_id;
  if (
    requested !== undefined &&
    (typeof requested !== 'string' || !branches.some((branch) => branch.id === requested))
  ) {
    notFound();
  }
  const branchId = requested ?? (await getEffectiveBranchId(branches));
  const branch = branches.find((candidate) => candidate.id === branchId);

  return (
    <main className="flex flex-col gap-y-8">
      <PageHeader
        title={tPage('title')}
        description={branch ? tPage('description', { branch: branch.name }) : undefined}
      />
      {branch ? (
        <AlternativeSuggestions key={branch.id} branchId={branch.id} />
      ) : (
        <Callout tone="warning" title={t('noBranch.title')}>
          {t('noBranch.description')}
        </Callout>
      )}
    </main>
  );
}
