'use client';

import { useSearchParams } from 'next/navigation';

import { PageShell } from '@/app/(protected)/_components/page-shell';
import { RfqDashboard } from '@/app/(protected)/rfqs/_components/rfq-dashboard';
import { useRfqList } from '@/app/(protected)/rfqs/_components/rfq-list-context';

export default function RfqsPage() {
  const { records, activeBranchId, queueLoading } = useRfqList();
  const status = useSearchParams().get('status');

  return (
    <PageShell>
      {queueLoading ? null : (
        <RfqDashboard
          initialRecords={records}
          activeBranchId={activeBranchId}
          initialStatusFilter={status}
        />
      )}
    </PageShell>
  );
}
