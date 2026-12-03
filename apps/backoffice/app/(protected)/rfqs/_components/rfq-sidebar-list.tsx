'use client';

import { useEffect, useMemo, useState } from 'react';
import { InboxIcon } from 'lucide-react';
import { LayoutGroup } from 'motion/react';
import { useTranslations } from 'next-intl';

import { EmptyState } from '@repo/ui/components';
import { NonOrderMessages } from '@/app/(protected)/rfqs/_components/non-order-messages';
import { useRfqList } from '@/app/(protected)/rfqs/_components/rfq-list-context';
import { RfqQueueGroup } from '@/app/(protected)/rfqs/_components/rfq-queue-group';
import {
  groupQueue,
  queueStackOf,
  type QueueStack,
} from '@/app/(protected)/rfqs/_components/rfq-queue-groups';
import {
  SaleClosureDialogs,
  type ClosingTarget,
} from '@/app/(protected)/rfqs/_components/sale-closure-dialogs';
import { useNow } from '@/hooks/use-now';
import type { RfqRecord } from '@/lib/api/rfqs';

interface RfqSidebarListProps {
  records: RfqRecord[];
  activeRfqId: string | null;
}

/*
 * The queue rail: the open orders grouped by who has to act, every group folded into a stack until
 * it is opened, and the closed outcomes folded away at the foot. Archived orders are left out — they
 * are archived precisely so they stop appearing here; the dashboard's status filter is where they
 * are found again.
 *
 * The column outlives navigation, so which groups are open survives moving between orders and
 * sections; a reload folds them all again but the open order's.
 */
export function RfqSidebarList({ records, activeRfqId }: RfqSidebarListProps) {
  const t = useTranslations('rfqs');
  const { reload, requestArchived, activeBranchId } = useRfqList();
  const now = useNow();
  useEffect(() => {
    requestArchived();
  }, [requestArchived]);

  const groups = useMemo(() => groupQueue(records, now), [records, now]);
  const activeRecord = records.find((rfq) => rfq.id === activeRfqId && !rfq.archived);
  const activeStack = activeRecord ? queueStackOf(activeRecord) : null;

  const [expanded, setExpanded] = useState<ReadonlySet<QueueStack>>(
    () => new Set(activeStack ? [activeStack] : []),
  );
  const [closing, setClosing] = useState<ClosingTarget | null>(null);
  /*
   * The open order's group unfolds whenever another order opens or the open one changes stack —
   * from the table, the rail or a transition — so the selection is never buried in a stack.
   * Adjusted during render rather than in an effect, so the group is never painted folded first.
   */
  const [seen, setSeen] = useState({ id: activeRfqId, stack: activeStack });
  if (seen.id !== activeRfqId || seen.stack !== activeStack) {
    setSeen({ id: activeRfqId, stack: activeStack });
    if (activeStack && !expanded.has(activeStack)) {
      setExpanded(new Set(expanded).add(activeStack));
    }
  }

  function toggle(stack: QueueStack) {
    setExpanded((previous) => {
      const next = new Set(previous);
      if (!next.delete(stack)) next.add(stack);
      return next;
    });
  }

  const nonOrders = activeBranchId ? (
    <NonOrderMessages branchId={activeBranchId} refreshKey={records} onOrderCreated={reload} />
  ) : null;

  if (groups.length === 0) {
    return (
      <>
        {/* On the column's gutter, where the heading and the rows start. */}
        <EmptyState size="inline" icon={InboxIcon} title={t('list.empty.title')} className="px-6" />
        {nonOrders ? <div className="px-3 pb-3 empty:hidden max-lg:px-6">{nonOrders}</div> : null}
      </>
    );
  }

  return (
    // Below lg the list is a page, so its cards keep the page's gutter.
    <nav
      className="flex flex-col px-3 pb-3 gap-y-4 max-lg:px-6 max-lg:pb-10"
      aria-label={t('list.title')}
    >
      {nonOrders}
      <LayoutGroup>
        {groups.map((group) => (
          <RfqQueueGroup
            key={group.stack}
            group={group}
            expanded={expanded.has(group.stack)}
            activeRfqId={activeRfqId}
            onToggle={() => toggle(group.stack)}
            onClosingStep={(record, action) => setClosing({ record, action })}
          />
        ))}
      </LayoutGroup>
      <SaleClosureDialogs target={closing} onClose={() => setClosing(null)} onDone={reload} />
    </nav>
  );
}
