import { getTranslations } from 'next-intl/server';

import { PageHeader } from '@/app/(protected)/_components/page-header';
import { LearnedSynonyms } from '@/app/(protected)/settings/catalog/learned/_components/learned-synonyms';
import { getLearnedSynonyms } from '@/lib/api/learned-synonyms';
import { requireAdmin } from '@/lib/auth/session';
import { generatePageMetadata } from '@/lib/utils/page';

export const generateMetadata = () => generatePageMetadata('catalogLearned');

export default async function CatalogLearnedPage() {
  await requireAdmin();
  const t = await getTranslations('learnedSynonyms');
  const suggestions = await getLearnedSynonyms();

  return (
    <main className="flex flex-col gap-y-8">
      <PageHeader title={t('title')} description={t('description')} />
      <LearnedSynonyms suggestions={suggestions} />
    </main>
  );
}
