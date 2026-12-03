import { Suspense } from 'react';
import { unstable_rethrow } from 'next/navigation';
import { getTranslations } from 'next-intl/server';

import { RfqQueuePane } from '@/app/(protected)/rfqs/_components/rfq-queue-pane';
import { RfqDetailView } from '@/app/(protected)/rfqs/[id]/_components/rfq-detail-view';
import { getAccount } from '@/lib/api/account';
import { getBranches } from '@/lib/api/branches';
import { apiRequest } from '@/lib/api/client';
import { getClient } from '@/lib/api/clients';
import { ApiError, errorCodeOf } from '@/lib/api/errors';
import { listRfqAttachmentsServer } from '@/lib/api/rfq-attachments-server';
import {
  getInitialComboSuggestions,
  getInitialInvoicePreview,
} from '@/lib/api/rfq-detail-extras-server';
import type { RfqDetailResponse } from '@/lib/api/rfqs';
import { mapRfqDetail } from '@/lib/api/rfqs';
import { generatePageMetadata } from '@/lib/utils/page';
import { missesBranchEmail } from '@/lib/utils/setup-issues';
import { RfqClientCard } from './_components/rfq-client-card';
import type { NameSuggestionContext } from './_components/rfq-name-suggestion';

export const generateMetadata = () => generatePageMetadata('rfqs');

async function fetchRfqDetail(id: string): Promise<RfqDetailResponse | null> {
  try {
    return mapRfqDetail(await apiRequest<RfqDetailResponse>({ path: `/v1/rfqs/${id}` }));
  } catch (err) {
    if (err instanceof ApiError && errorCodeOf(err) === 'NOT_FOUND') {
      return null;
    }
    throw err;
  }
}

async function ClientProfileSection({
  clientId,
  suggestion,
}: {
  clientId: string;
  suggestion?: NameSuggestionContext;
}) {
  try {
    const profile = await getClient(clientId);
    return <RfqClientCard key={profile.client.id} profile={profile} suggestion={suggestion} />;
  } catch (error) {
    unstable_rethrow(error);
    return null;
  }
}

export default async function RfqDetailPage({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  const t = await getTranslations('rfqs');
  const [detail, branches, account] = await Promise.all([
    fetchRfqDetail(id),
    getBranches(),
    getAccount(),
  ]);

  if (!detail) {
    return (
      <RfqQueuePane>
        <div className="flex flex-col items-center justify-center gap-y-4 py-16">
          <h2 className="text-heading-3">{t('detail.notFound')}</h2>
          <p className="text-paragraph text-foreground-muted">{t('detail.notFoundDescription')}</p>
        </div>
      </RfqQueuePane>
    );
  }

  // A branch the caller no longer reaches is not theirs to report on.
  const branch = branches.find((candidate) => candidate.id === detail.rfq.branch_id);
  const clientId = detail.quote?.client_id;
  const quote = detail.quote;
  const branchId = detail.rfq.branch_id;
  const [initialAttachments, initialSuggestions, initialInvoicePreview] = await Promise.all([
    listRfqAttachmentsServer(detail.rfq.id, branchId),
    quote?.current_status === 'QUOTED' && !detail.rfq.archived_at
      ? getInitialComboSuggestions(quote.id, branchId)
      : null,
    quote?.current_status === 'ACCEPTED' &&
    account.invoicingEnabled &&
    !detail.rfq.acceptance_unconfirmed
      ? getInitialInvoicePreview(quote.id, branchId)
      : null,
  ]);
  return (
    <RfqQueuePane>
      <RfqDetailView
        detail={detail}
        initialAttachments={initialAttachments}
        initialSuggestions={initialSuggestions}
        initialInvoicePreview={initialInvoicePreview}
        clientProfileSection={
          clientId ? (
            <Suspense fallback={null}>
              <ClientProfileSection
                clientId={clientId}
                suggestion={
                  detail.name_suggestion
                    ? { rfqId: id, clientId, branchId, suggestion: detail.name_suggestion }
                    : undefined
                }
              />
            </Suspense>
          ) : null
        }
        multiBranch={branches.length > 1}
        branchMissesEmail={!!branch && missesBranchEmail(branch)}
        invoicingEnabled={account.invoicingEnabled}
        invoiceOnPayment={account.invoiceOnPayment}
      />
    </RfqQueuePane>
  );
}
