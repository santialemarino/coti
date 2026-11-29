import { notFound } from 'next/navigation';
import { getTranslations } from 'next-intl/server';

import { Callout } from '@repo/ui/components';
import { PageHeader } from '@/app/(protected)/_components/page-header';
import { BranchDataForm } from '@/app/(protected)/settings/branches/[branchId]/_components/branch-data-form';
import { BranchEmailSettings } from '@/app/(protected)/settings/branches/[branchId]/channels/_components/branch-email-settings';
import { WhatsAppChannelSettings } from '@/app/(protected)/settings/branches/[branchId]/channels/_components/whatsapp-channel-settings';
import { getBranchChannels, getWhatsAppSignupSettings } from '@/lib/api/branch-channels';
import { getBranches } from '@/lib/api/branches';
import { requireAdmin } from '@/lib/auth/session';
import { generatePageMetadata } from '@/lib/utils/page';

export const generateMetadata = () => generatePageMetadata('branchDetail');

interface BranchDetailPageProps {
  params: Promise<{ branchId: string }>;
  searchParams: Promise<{ gmail?: string }>;
}

// One branch: its data, edited in place, and the channels it takes orders and sends quotes through.
export default async function BranchDetailPage({ params, searchParams }: BranchDetailPageProps) {
  await requireAdmin();
  const t = await getTranslations('branches');
  const tChannels = await getTranslations('branchChannels');
  const { branchId } = await params;
  const branches = await getBranches();
  const branch = branches.find((item) => item.id === branchId);
  if (!branch) notFound();
  const channels = await getBranchChannels(branch.id);
  const whatsappChannels = channels.filter((item) => item.type === 'WHATSAPP');
  const mailbox = channels.find(
    (item) =>
      item.type === 'EMAIL' &&
      item.isActive &&
      !!branch.email &&
      item.identifier?.toLowerCase() === branch.email.toLowerCase(),
  );
  const signups = await Promise.all(
    whatsappChannels.map((channel) =>
      getWhatsAppSignupSettings(branch.id, channel.id).catch(() => null),
    ),
  );
  const gmail = (await searchParams).gmail;

  return (
    <main className="flex flex-col gap-y-8">
      <PageHeader title={branch.name} description={t('detail.description')} />
      {gmail === 'connected' || gmail === 'failed' ? (
        <Callout tone={gmail === 'connected' ? 'success' : 'danger'}>
          {t(gmail === 'connected' ? 'gmail.connected' : 'gmail.failed')}
        </Callout>
      ) : null}
      <section className="flex max-w-4xl flex-col gap-y-4">
        <BranchDataForm branch={branch} />
      </section>
      <section className="flex flex-col gap-y-4">
        <h2 className="text-heading-4">{t('detail.channels')}</h2>
        <div className="grid max-w-4xl items-start gap-6 xl:grid-cols-2">
          <BranchEmailSettings branch={branch} health={mailbox?.health ?? null} />
          {whatsappChannels.map((channel, index) => (
            <WhatsAppChannelSettings
              key={channel.id}
              branchName={branch.name}
              channel={channel}
              signup={signups[index] ?? undefined}
              signupFailed={signups[index] === null}
            />
          ))}
          {whatsappChannels.length === 0 ? (
            <Callout tone="warning">{tChannels('noWhatsAppChannel')}</Callout>
          ) : null}
        </div>
      </section>
    </main>
  );
}
