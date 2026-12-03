'use client';

import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
} from 'react';

import { actionCount } from '@/app/(protected)/rfqs/_components/rfq-queue-groups';
import { useQueuePolling } from '@/hooks/use-queue-polling';
import { useTabCount } from '@/hooks/use-tab-count';
import type { RfqRecord } from '@/lib/api/rfqs';
import { fetchQueue } from '@/lib/api/rfqs-client';

type RfqRecordPatch = Partial<RfqRecord> | ((record: RfqRecord) => RfqRecord);

// Whether the archived orders are in the list: never asked for, on their way, in, or refused.
export type ArchivedState = 'idle' | 'loading' | 'loaded' | 'failed';

interface RfqListContextValue {
  records: RfqRecord[];
  // False for a seller assigned to no branch, who has no queue to show.
  hasQueue: boolean;
  // True when the server could not read the queue; the queue screens then fail as a page would.
  loadFailed: boolean;
  queueLoading: boolean;
  activeBranchId: string | null;
  userName: string;
  // The signed-in user's id and role; the list rows stamp an assignment with them.
  userId: string;
  isAdmin: boolean;
  // The account's invoicing switch and its «Facturar también» default, for the closing actions.
  invoicingEnabled: boolean;
  invoiceOnPayment: boolean;
  archivedState: ArchivedState;
  updateRecord: (id: string, patch: RfqRecordPatch) => void;
  // Re-reads the queue; a failed read keeps the list already on screen.
  reload: () => Promise<void>;
  // Brings the archived orders into the list, and keeps them in on every later re-read.
  requestArchived: () => void;
}

const RfqListContext = createContext<RfqListContextValue>({
  records: [],
  hasQueue: false,
  loadFailed: false,
  queueLoading: false,
  activeBranchId: null,
  userName: '',
  userId: '',
  isAdmin: false,
  invoicingEnabled: false,
  invoiceOnPayment: false,
  archivedState: 'idle',
  updateRecord: () => undefined,
  reload: async () => undefined,
  requestArchived: () => undefined,
});

type RfqListProviderProps = Omit<
  RfqListContextValue,
  | 'updateRecord'
  | 'reload'
  | 'requestArchived'
  | 'loadFailed'
  | 'queueLoading'
  | 'archivedState'
  | 'invoicingEnabled'
  | 'invoiceOnPayment'
> & {
  loadFailed?: boolean;
  initialQueue?: Promise<RfqRecord[] | null>;
  // Null when the account could not be read: the last known value stands until a refresh reads it.
  invoicingEnabled?: boolean | null;
  invoiceOnPayment?: boolean | null;
  children: React.ReactNode;
};

/*
 * The server reads the open queue only; the archive is a handful of rows nobody needs until the
 * table's «Archivado» filter asks for it, and from then on every re-read brings it along.
 */
export function RfqListProvider({
  records: initialRecords,
  initialQueue,
  hasQueue,
  loadFailed: initialLoadFailed = false,
  activeBranchId,
  userName,
  userId,
  isAdmin,
  invoicingEnabled: readInvoicing = false,
  invoiceOnPayment: readOnPayment = false,
  children,
}: RfqListProviderProps) {
  const [invoicing, setInvoicing] = useState({
    enabled: readInvoicing ?? false,
    onPayment: readOnPayment ?? false,
  });
  // Adjusted during render, so the switch never paints stale once the account is read again.
  if (
    readInvoicing !== null &&
    (readInvoicing !== invoicing.enabled || (readOnPayment ?? false) !== invoicing.onPayment)
  ) {
    setInvoicing({ enabled: readInvoicing, onPayment: readOnPayment ?? false });
  }
  const invoicingEnabled = invoicing.enabled;
  const invoiceOnPayment = invoicing.onPayment;
  const [records, setRecords] = useState(initialRecords);
  useTabCount(actionCount(records));
  const [loadedSeed, setLoadedSeed] = useState<typeof initialQueue>();
  const [seedError, setSeedError] = useState<{ queue: typeof initialQueue; error: unknown }>();
  const queueLoading = initialQueue !== undefined && loadedSeed !== initialQueue;
  const [loadFailed, setLoadFailed] = useState(initialLoadFailed);
  const [archivedState, setArchivedState] = useState<ArchivedState>('idle');
  // Bumped by every newer source of truth, so a re-read that lands after one is dropped instead of
  // overwriting it — a branch switch's list, or a row a write just patched.
  const generation = useRef(0);
  const latestRequest = useRef(0);
  const tags = useRef<Partial<Record<'open' | 'all', string>>>({});
  const initialized = useRef(false);
  const withArchived = useRef(false);
  // Whether the list on screen holds the archive, which a server refresh drops.
  const archivedIn = useRef(false);

  const reload = useCallback(async () => {
    if (!hasQueue) return;
    const ticket = ++generation.current;
    latestRequest.current = ticket;
    const includeArchived = withArchived.current;
    const scope = includeArchived ? 'all' : 'open';
    try {
      const etag = tags.current[scope];
      const next = etag
        ? await fetchQueue(includeArchived, etag)
        : await fetchQueue(includeArchived);
      if (ticket !== generation.current) {
        // A row patched meanwhile drops this read, but the archive it carried is still owed.
        if (includeArchived && !archivedIn.current && latestRequest.current === ticket)
          void reload();
        return;
      }
      if (!next.unchanged) {
        tags.current[scope] = next.etag ?? undefined;
        setRecords(next.records);
      }
      setLoadFailed(false);
      if (includeArchived) {
        archivedIn.current = true;
        setArchivedState('loaded');
      }
    } catch {
      if (ticket !== generation.current) return;
      // The list on screen is still the last one the server gave; only the archive can be missing,
      // and then it is asked for again only when someone retries.
      if (includeArchived && !archivedIn.current) {
        withArchived.current = false;
        setArchivedState('failed');
      }
    }
  }, [hasQueue]);

  useQueuePolling(reload, hasQueue && !queueLoading);

  useLayoutEffect(() => {
    generation.current += 1;
    tags.current = {};
  }, [activeBranchId, userId, isAdmin]);

  const applySeed = useCallback(
    (next: RfqRecord[] | null) => {
      generation.current += 1;
      tags.current = {};
      setRecords(next ?? []);
      setLoadFailed(next === null);
      setLoadedSeed(initialQueue);
      archivedIn.current = false;
      if (withArchived.current) {
        setArchivedState('loading');
        void reload();
      }
    },
    [initialQueue, reload],
  );

  useEffect(() => {
    if (!initialQueue) return;
    let active = true;
    void Promise.resolve(initialQueue).then(
      (records) => {
        if (active) applySeed(records);
      },
      (error: unknown) => {
        if (active) setSeedError({ queue: initialQueue, error });
      },
    );
    return () => {
      active = false;
    };
  }, [initialQueue, applySeed]);

  // The server's list carries no archive, so a list that had one reads it again.
  useLayoutEffect(() => {
    if (initialQueue) return;
    if (!initialized.current) {
      initialized.current = true;
      return;
    }
    generation.current += 1;
    tags.current = {};
    setRecords(initialRecords);
    archivedIn.current = false;
    setLoadFailed(initialLoadFailed);
    if (withArchived.current) {
      setArchivedState('loading');
      void reload();
    }
  }, [initialRecords, initialLoadFailed, activeBranchId, userId, isAdmin, initialQueue, reload]);

  const updateRecord = useCallback((id: string, patch: RfqRecordPatch) => {
    generation.current += 1;
    tags.current = {};
    setRecords((previous) =>
      previous.map((record) => {
        if (record.id !== id) return record;
        return typeof patch === 'function' ? patch(record) : { ...record, ...patch };
      }),
    );
  }, []);

  const requestArchived = useCallback(() => {
    if (withArchived.current) return;
    withArchived.current = true;
    setArchivedState('loading');
    void reload();
  }, [reload]);

  const value = useMemo(
    () => ({
      records,
      hasQueue,
      loadFailed,
      queueLoading,
      activeBranchId,
      userName,
      userId,
      isAdmin,
      invoicingEnabled,
      invoiceOnPayment,
      archivedState,
      updateRecord,
      reload,
      requestArchived,
    }),
    [
      activeBranchId,
      archivedState,
      hasQueue,
      invoiceOnPayment,
      invoicingEnabled,
      loadFailed,
      queueLoading,
      records,
      updateRecord,
      reload,
      requestArchived,
      userName,
      userId,
      isAdmin,
    ],
  );

  if (seedError && seedError.queue === initialQueue) throw seedError.error;
  return <RfqListContext.Provider value={value}>{children}</RfqListContext.Provider>;
}

export function useRfqList() {
  return useContext(RfqListContext);
}
