'use client';

import { useCallback, useEffect, useRef, useState, useTransition } from 'react';
import { useRouter } from 'next/navigation';
import { ArchiveIcon } from 'lucide-react';
import { useReducedMotion } from 'motion/react';
import { useTranslations } from 'next-intl';
import { toast } from 'sonner';

import {
  AnimatedHeight,
  Button,
  Callout,
  ConfirmDialog,
  HeightPresence,
  PendingButton,
} from '@repo/ui/components';
import { CreateRfqDialog } from '@/app/(protected)/rfqs/_components/create-rfq-dialog';
import { followupDue } from '@/app/(protected)/rfqs/_components/followup-badge';
import { useRfqList } from '@/app/(protected)/rfqs/_components/rfq-list-context';
import { ComboSuggestions } from '@/app/(protected)/rfqs/[id]/_components/combo-suggestions';
import { SendQuoteDialog } from '@/app/(protected)/rfqs/[id]/_components/send-quote-dialog';
import { ROUTES } from '@/config/routes';
import { useApiErrorMessage } from '@/hooks/use-api-error-message';
import { useNow } from '@/hooks/use-now';
import { useQueuePolling } from '@/hooks/use-queue-polling';
import { errorCodeOf } from '@/lib/api/errors';
import type { InvoicePreview } from '@/lib/api/invoicing';
import type { RfqAttachmentSnapshot } from '@/lib/api/rfq-attachments';
import type { QuoteDiscountResponse, QuoteItemResponse, RfqDetailResponse } from '@/lib/api/rfqs';
import { formatRfqReference, mapListItem, normalizeRfqStatus } from '@/lib/api/rfqs';
import {
  discardAIChanges,
  fetchRfqDetail,
  generateQuote,
  readHeldMaterial,
  setFailedRfqArchived,
  setQuoteArchived,
  splitAppendedRfq,
  type ComboSuggestion,
} from '@/lib/api/rfqs-client';
import { RFQ_READING_REFRESH_INTERVAL_SECONDS } from '@/lib/config';
import { useFormatters } from '@/lib/i18n/formatters';
import { AcceptSentVersionButton } from './accept-sent-version-button';
import { AppendedOrderCallout } from './appended-order-callout';
import { CustomerReplyCallout } from './customer-reply-callout';
import { detailStateOf } from './detail-state';
import { FollowupCallout } from './followup-callout';
import { InvoiceCard } from './invoice-card';
import { QuoteDeliveryCard } from './quote-delivery-card';
import { ReplyAcceptanceCallout } from './reply-acceptance-callout';
import { RfqChangeRequestCard } from './rfq-change-request-card';
import { RfqItemsTable } from './rfq-items-table';
import { RfqMoreActions } from './rfq-more-actions';
import { RfqOriginalRequest } from './rfq-original-request';
import { RfqReference } from './rfq-reference';
import { RfqSummary } from './rfq-summary';
import { QuoteLineIssues, SlowReadingNotice, TakeOrderButton } from './rfq-work-aids';
import { SaleClosureCard } from './sale-closure-card';
import { SplitOrderCallout } from './split-order-callout';

interface RfqDetailViewProps {
  detail: RfqDetailResponse;
  clientProfileSection?: React.ReactNode;
  initialAttachments?: RfqAttachmentSnapshot | null;
  initialSuggestions?: ComboSuggestion[] | null;
  initialInvoicePreview?: InvoicePreview | null;
  /* Whether the order's branch has no mailbox for a customer's reply to reach. */
  branchMissesEmail?: boolean;
  multiBranch?: boolean;
  /* Whether the corralón invoices with Coti; off, an accepted order shows no invoice. */
  invoicingEnabled: boolean;
  /* Whether «Marcar cobrado» starts with «Facturar también» ticked. */
  invoiceOnPayment?: boolean;
}

// What the queue shows for the order's lines, recounted whenever this screen changes them.
function lineCounts(items: QuoteItemResponse[]): { itemCount: number; reviewCount: number } {
  return {
    itemCount: items.length,
    reviewCount: items.filter((item) => item.match_status !== 'MATCHED').length,
  };
}

export function RfqDetailView({
  detail: initialDetail,
  clientProfileSection,
  initialAttachments,
  initialSuggestions,
  initialInvoicePreview,
  branchMissesEmail = false,
  multiBranch = false,
  invoicingEnabled,
  invoiceOnPayment = false,
}: RfqDetailViewProps) {
  const router = useRouter();
  const now = useNow();
  const [replacementOpen, setReplacementOpen] = useState(false);
  const [readingCreateOpen, setReadingCreateOpen] = useState(false);
  const fmt = useFormatters();
  const t = useTranslations('rfqs');
  const tCommon = useTranslations('common');
  const message = useApiErrorMessage('rfqs.detail.items');
  const { records = [], updateRecord, reload, isAdmin } = useRfqList();
  const reduced = useReducedMotion();
  const [detail, setDetail] = useState(initialDetail);
  const [items, setItems] = useState<QuoteItemResponse[]>(initialDetail.items);
  const [discounts, setDiscounts] = useState<QuoteDiscountResponse[]>(
    initialDetail.discounts ?? [],
  );
  const [shownInitial, setShownInitial] = useState(initialDetail);
  const [generating, startGenerate] = useTransition();
  const [unarchiving, startUnarchive] = useTransition();
  const [archiving, startArchive] = useTransition();
  const [splitting, startSplit] = useTransition();
  const [discardOpen, setDiscardOpen] = useState(false);
  const [discarding, setDiscarding] = useState(false);
  // Bumped when closing the sale may have issued its invoice, so the invoice card reads it again.
  const [invoiceRevision, setInvoiceRevision] = useState(0);
  const clientId = detail.quote?.client_id;
  const rootRef = useRef<HTMLDivElement>(null);
  const detailRequest = useRef(0);

  const quoteId = detail.quote?.id ?? null;
  // The order's own branch, which is what every write on this screen is scoped to.
  const branchId = detail.rfq.branch_id;
  const missingQuantityCount = items.filter((item) => Number(item.quantity) <= 0).length;
  const quoteStatus = detail.quote?.current_status ?? null;
  // Business status the seller sees: DRAFT (an internal quote_state) reads as GENERATED here.
  // A requested revision remains a mutable draft until the seller accepts its materials.
  const state = detailStateOf(
    detail,
    now,
    initialAttachments?.files.some((file) => file.type === 'IMAGE' || file.type === 'AUDIO') ??
      false,
  );
  const {
    status: rfqStatus,
    archived,
    isCustomerChangeRequest,
    replyUndoable,
    sentVersion,
  } = state;
  const isDraft = !archived && (quoteStatus === 'DRAFT' || quoteStatus === 'CHANGE_REQUESTED');
  const latestClientAction = detail.client_actions?.at(-1);
  const canDiscardAIChanges = !archived && detail.conversation?.can_discard_ai_changes === true;
  const followupOrigin = rfqStatus === 'SENT' ? 'customer' : 'seller';
  // Raising the flag is not activity and any later write clears it, so a flagged quote's
  // updated_at is when it went quiet.
  const followupQuietSince = detail.quote?.updated_at ?? null;
  const showFollowup = followupDue(
    detail.rfq.needs_followup,
    rfqStatus,
    detail.rfq.archived_at != null,
  );
  const reference = formatRfqReference(detail.rfq.quote_number) ?? t('list.numberPending');
  const { acceptanceUnconfirmed = false, customerReply } = mapListItem(detail.rfq);
  const statusKey = `${rfqStatus}:${quoteStatus}`;
  const shownStatusKey = useRef(statusKey);

  // A server refresh hands down a new detail; adopt it rather than keep the first one forever.
  if (initialDetail !== shownInitial) {
    setShownInitial(initialDetail);
    setDetail(initialDetail);
    setItems(initialDetail.items);
    setDiscounts(initialDetail.discounts ?? []);
  }

  /*
   * A transition swaps the cards above the items in place, so a seller who acted from the bottom of
   * the page is left facing blank space. Only a status change scrolls; editing lines never does.
   */
  useEffect(() => {
    if (shownStatusKey.current === statusKey) return;
    shownStatusKey.current = statusKey;
    rootRef.current?.scrollIntoView({ behavior: reduced ? 'auto' : 'smooth', block: 'start' });
  }, [statusKey, reduced]);

  /*
   * Reconcile the screen against the backend after a mutation. The discount endpoints
   * recompute the version total, so item subtotals, discounts and version.total all come
   * back together and the timeline and summary cannot drift from what is persisted.
   */
  const refreshDetail = useCallback(
    async (silent = false) => {
      const request = ++detailRequest.current;
      try {
        const fresh = await fetchRfqDetail(detail.rfq.id);
        if (detailRequest.current !== request) return;
        if (
          fresh.quote?.client_id &&
          (fresh.quote.client_id !== clientId ||
            fresh.quote.current_status !== quoteStatus ||
            (fresh.rfq.archived_at != null) !== archived)
        ) {
          router.refresh();
        }
        setDetail(fresh);
        setItems(fresh.items);
        setDiscounts(fresh.discounts ?? []);
        updateRecord(fresh.rfq.id, { ...mapListItem(fresh.rfq), ...lineCounts(fresh.items) });
      } catch {
        // The mutation itself succeeded; a failed refetch must not look like the write died.
        if (!silent) toast.error(t('detail.items.toast.error'));
      }
    },
    [archived, clientId, detail.rfq.id, quoteStatus, router, t, updateRecord],
  );

  const orderId = detail.rfq.id;
  const heldMaterialAt = detail.rfq.unread_held_material_at;
  useEffect(() => {
    if (!heldMaterialAt) return;
    let active = true;
    void readHeldMaterial(orderId, branchId, heldMaterialAt)
      .then(() => {
        if (active) void refreshDetail(true);
      })
      .catch(() => {});
    return () => {
      active = false;
    };
  }, [orderId, branchId, heldMaterialAt, refreshDetail]);

  const queueRecord = records.find((record) => record.id === detail.rfq.id);
  const queueStatus = queueRecord?.status;
  const queueRevision = queueRecord?.revision;
  const detailRevision = detail.revision ?? detail.rfq.revision;
  const queueReplyAt = queueRecord?.customerReply?.createdAt;
  const replyAt = customerReply?.createdAt;
  const queueAcceptance = queueRecord?.acceptanceUnconfirmed ?? false;
  const queueFollowup = queueRecord?.needsFollowup;
  const queueHeldMaterialAt = queueRecord?.unreadHeldMaterialAt;
  useEffect(() => {
    if (queueStatus === undefined) return;
    if (
      (queueRevision !== undefined &&
        detailRevision !== undefined &&
        queueRevision > detailRevision) ||
      queueStatus !== rfqStatus ||
      queueReplyAt !== replyAt ||
      queueAcceptance !== acceptanceUnconfirmed ||
      queueFollowup !== detail.rfq.needs_followup ||
      Boolean(queueHeldMaterialAt && queueHeldMaterialAt !== heldMaterialAt)
    ) {
      void refreshDetail(true);
    }
  }, [
    queueStatus,
    queueRevision,
    detailRevision,
    queueReplyAt,
    queueAcceptance,
    queueFollowup,
    rfqStatus,
    replyAt,
    acceptanceUnconfirmed,
    detail.rfq.needs_followup,
    refreshDetail,
    queueHeldMaterialAt,
    heldMaterialAt,
  ]);

  useQueuePolling(
    () => refreshDetail(true),
    rfqStatus === 'RECEIVED',
    RFQ_READING_REFRESH_INTERVAL_SECONDS,
  );

  const handleItemsChange = useCallback(
    (newItems: QuoteItemResponse[]) => {
      setItems(newItems);
      updateRecord(detail.rfq.id, lineCounts(newItems));
    },
    [detail.rfq.id, updateRecord],
  );

  async function handleClosureChanged() {
    await refreshDetail();
    setInvoiceRevision((revision) => revision + 1);
  }

  function handleUnarchive() {
    startUnarchive(() => setArchived(false));
  }

  function handleArchive() {
    startArchive(() => setArchived(true));
  }

  function handleSplitAppended() {
    startSplit(async () => {
      try {
        const splitId = await splitAppendedRfq(detail.rfq.id, branchId);
        toast.success(t('detail.callouts.appendedOrder.splitDone'));
        router.push(ROUTES.rfqsDetail(splitId));
      } catch (error) {
        toast.error(message(errorCodeOf(error)));
      }
    });
  }

  async function setArchived(next: boolean) {
    try {
      if (quoteId) await setQuoteArchived(quoteId, next, branchId);
      else await setFailedRfqArchived(detail.rfq.id, next, branchId);
      const archivedAt = next ? new Date().toISOString() : null;
      setDetail((prev) => ({
        ...prev,
        rfq: { ...prev.rfq, archived_at: archivedAt },
        quote: prev.quote ? { ...prev.quote, archived_at: archivedAt } : prev.quote,
      }));
      updateRecord(detail.rfq.id, { archived: next });
      toast.success(t(next ? 'list.toast.archived' : 'list.toast.unarchived', { id: reference }));
      router.refresh();
    } catch (error) {
      toast.error(message(errorCodeOf(error)));
    }
  }

  async function handleDiscard() {
    if (!quoteId) return;
    setDiscarding(true);
    try {
      await discardAIChanges(quoteId, branchId);
      toast.success(t('detail.callouts.changeRequested.discard.success', { reference }));
      setDiscardOpen(false);
      await refreshDetail();
    } catch (error) {
      toast.error(message(errorCodeOf(error)));
    } finally {
      setDiscarding(false);
    }
  }

  function handleGenerate() {
    if (!quoteId) return;
    startGenerate(async () => {
      try {
        const result = await generateQuote(quoteId, branchId);
        const status = normalizeRfqStatus(result.quote.current_status);
        toast.success(t('detail.items.toast.generated'));
        setDetail((prev) => ({
          ...prev,
          rfq: { ...prev.rfq, status, total: result.version.total },
          quote: result.quote,
          version: result.version,
        }));
        setItems(result.items);
        updateRecord(detail.rfq.id, {
          archived: result.quote.archived_at != null,
          ...lineCounts(result.items),
          needsFollowup: result.quote.needs_followup,
          followupFlaggedAt: result.quote.followup_flagged_at,
          status,
          total: result.version.total,
        });
        router.refresh();
      } catch (error) {
        toast.error(message(errorCodeOf(error)));
        router.refresh();
      }
    });
  }

  return (
    <div ref={rootRef} className="flex flex-col gap-y-4 scroll-mt-20">
      <RfqSummary
        detail={detail}
        multiBranch={multiBranch}
        {...lineCounts(items)}
        actions={
          !archived && (quoteId || rfqStatus === 'FAILED') ? (
            <RfqMoreActions onArchive={handleArchive} archiving={archiving} />
          ) : null
        }
      />

      <QuoteDeliveryCard
        showSummary={false}
        detail={detail}
        onSent={refreshDetail}
        branchMissesEmail={branchMissesEmail}
      />

      {!isAdmin && !archived && quoteId && !detail.rfq.seller_id ? (
        <div className="flex justify-end">
          <TakeOrderButton
            id={detail.rfq.id}
            branchId={branchId}
            reference={reference}
            onChanged={refreshDetail}
          />
        </div>
      ) : null}

      {!archived && rfqStatus === 'RECEIVED' ? (
        <SlowReadingNotice
          createdAt={detail.rfq.created_at}
          onCreate={() => setReadingCreateOpen(true)}
        />
      ) : null}
      {readingCreateOpen ? (
        <CreateRfqDialog
          open={readingCreateOpen}
          onOpenChange={setReadingCreateOpen}
          activeBranchId={branchId}
          readingSource
          onCreated={(rfqId) => {
            if (!rfqId) return;
            void reload();
            router.push(ROUTES.rfqsDetail(rfqId));
          }}
        />
      ) : null}

      {rfqStatus === 'GENERATED' && !archived ? <QuoteLineIssues items={items} /> : null}

      {archived ? (
        <Callout
          tone="info"
          icon={ArchiveIcon}
          title={t('detail.callouts.archived.title')}
          action={
            <PendingButton
              type="button"
              variant="outline"
              size="sm"
              onClick={handleUnarchive}
              pending={unarchiving}
              pendingLabel={t('detail.callouts.archived.unarchiving')}
            >
              {t('detail.callouts.archived.unarchive')}
            </PendingButton>
          }
        >
          {t('detail.callouts.archived.description')}
        </Callout>
      ) : null}

      {rfqStatus === 'FAILED' && !archived && !quoteId ? (
        <Callout
          tone="danger"
          title={t('detail.callouts.failed.title')}
          action={
            <Button onClick={() => setReplacementOpen(true)}>
              {t('detail.callouts.failed.manual')}
            </Button>
          }
        >
          {t('detail.callouts.failed.description')}
          {replacementOpen ? (
            <CreateRfqDialog
              open={replacementOpen}
              onOpenChange={setReplacementOpen}
              activeBranchId={branchId}
              failedSource={{ id: detail.rfq.id, clientLabel: detail.rfq.client ?? undefined }}
              onCreated={(rfqId) => {
                if (!rfqId) return;
                void reload();
                router.push(ROUTES.rfqsDetail(rfqId));
              }}
            />
          ) : null}
        </Callout>
      ) : null}

      {detail.split_from && !archived && (quoteId || rfqStatus === 'FAILED') ? (
        <SplitOrderCallout
          split={detail.split_from}
          createdAt={detail.rfq.created_at}
          archiving={archiving}
          onArchive={handleArchive}
        />
      ) : null}

      {detail.intake_appended_at && !archived && (!quoteId || quoteStatus === 'DRAFT') ? (
        <AppendedOrderCallout splitting={splitting} onSplit={handleSplitAppended} />
      ) : null}

      {!archived &&
      detail.order_choice &&
      (now === null || Date.parse(detail.order_choice.expires_at) > now) ? (
        <Callout tone="info" title={t('detail.callouts.orderChoice.title')}>
          {t('detail.callouts.orderChoice.description', {
            time: fmt.timestamp(detail.order_choice.prompt_sent_at),
            expires: fmt.timestamp(detail.order_choice.expires_at),
          })}
        </Callout>
      ) : null}

      {state.originalOnSurface ? (
        <RfqOriginalRequest
          key={`original:${detail.rfq.id}`}
          rfqId={detail.rfq.id}
          branchId={branchId}
          initialAttachments={initialAttachments}
          status={rfqStatus}
          defaultOpen
          text={detail.publicRequest?.originalText || detail.originalText}
        />
      ) : null}

      <HeightPresence show={Boolean(showFollowup)}>
        {showFollowup ? (
          <FollowupCallout
            quoteId={quoteId}
            branchId={branchId}
            origin={followupOrigin}
            quietSince={followupQuietSince}
            detail={detail}
            onSent={refreshDetail}
          />
        ) : null}
      </HeightPresence>

      <HeightPresence show={Boolean(rfqStatus === 'SENT' && customerReply && quoteId && !archived)}>
        {rfqStatus === 'SENT' && customerReply && quoteId && !archived ? (
          <CustomerReplyCallout
            revision={detail.revision ?? detail.rfq.revision}
            quoteId={quoteId}
            branchId={branchId}
            reference={reference}
            reply={customerReply}
            onChanged={refreshDetail}
          />
        ) : null}
      </HeightPresence>

      {rfqStatus === 'ACCEPTED' && (
        <>
          {quoteId && (acceptanceUnconfirmed || replyUndoable) ? (
            <ReplyAcceptanceCallout
              holds={
                detail.conversation?.batches
                  .filter((batch) => batch.decision?.acceptance_holds?.length)
                  .at(-1)?.decision?.acceptance_holds
              }
              quoteId={quoteId}
              branchId={branchId}
              reference={reference}
              unconfirmed={acceptanceUnconfirmed}
              undoable={replyUndoable}
              readOnly={archived}
              onChanged={refreshDetail}
            />
          ) : (
            <Callout tone="success" title={t('detail.callouts.accepted.title')}>
              {t('detail.callouts.accepted.description')}
            </Callout>
          )}
          {quoteId ? (
            <SaleClosureCard
              quoteId={quoteId}
              branchId={branchId}
              reference={reference}
              paidAt={detail.rfq.paid_at}
              paidBy={detail.rfq.paid_by}
              saleComplete={detail.rfq.sale_complete}
              invoicingEnabled={invoicingEnabled}
              invoiceOnPayment={invoiceOnPayment}
              invoiceWaived={detail.rfq.invoice_waived_at != null}
              readOnly={archived || acceptanceUnconfirmed}
              onChanged={handleClosureChanged}
            />
          ) : null}
          {quoteId && invoicingEnabled ? (
            <InvoiceCard
              initialPreview={initialInvoicePreview}
              quoteId={quoteId}
              branchId={branchId}
              clientId={clientId}
              readOnly={archived || acceptanceUnconfirmed}
              reference={reference}
              waiver={
                detail.rfq.invoice_waived_at
                  ? { at: detail.rfq.invoice_waived_at, by: detail.rfq.invoice_waived_by }
                  : null
              }
              onWaiverChanged={refreshDetail}
              revision={invoiceRevision}
            />
          ) : null}
        </>
      )}

      <HeightPresence show={Boolean(rfqStatus === 'REJECTED')}>
        {rfqStatus === 'REJECTED' && (
          <Callout tone="danger" title={t('detail.callouts.rejected.title')}>
            {latestClientAction?.type === 'REJECT' &&
            latestClientAction.version_id === detail.version?.id
              ? latestClientAction.comment || t('detail.callouts.rejected.noReason')
              : t('detail.callouts.rejected.description')}
          </Callout>
        )}
      </HeightPresence>

      {rfqStatus === 'CHANGE_REQUESTED' && quoteId && detail.changes_requested ? (
        <RfqChangeRequestCard
          diff={detail.changes_requested}
          conversation={detail.conversation}
          variant={isCustomerChangeRequest ? 'customer-request' : 'seller-revision'}
          quoteId={quoteId}
          branchId={branchId}
          canDiscard={canDiscardAIChanges}
          onDiscard={() => setDiscardOpen(true)}
          onChanged={refreshDetail}
        />
      ) : (
        <>
          {rfqStatus === 'CHANGE_REQUESTED' && (
            <Callout
              tone="warning"
              title={t(
                isCustomerChangeRequest
                  ? 'detail.callouts.changeRequested.title'
                  : 'detail.callouts.sellerRevision.title',
              )}
            >
              {isCustomerChangeRequest
                ? t('detail.callouts.changeRequested.description')
                : t('detail.callouts.sellerRevision.description')}
            </Callout>
          )}
        </>
      )}

      {rfqStatus === 'CHANGE_REQUESTED' && quoteId && !archived && sentVersion > 0 ? (
        <div className="flex justify-end">
          <AcceptSentVersionButton
            quoteId={quoteId}
            branchId={branchId}
            reference={reference}
            sentVersion={sentVersion}
            onChanged={refreshDetail}
          />
        </div>
      ) : null}

      <HeightPresence show={Boolean(rfqStatus === 'SENT' && detail.quote?.expires_at)}>
        {rfqStatus === 'SENT' && detail.quote?.expires_at && (
          <Callout tone="info" title={t('detail.callouts.sent.title')}>
            {t('detail.callouts.sent.description', {
              date: fmt.date(detail.quote.expires_at),
            })}
          </Callout>
        )}
      </HeightPresence>

      <AnimatedHeight trigger={items.length > 0 ? 'lines' : 'empty'}>
        <RfqItemsTable
          processing={rfqStatus === 'RECEIVED'}
          quoteId={quoteId}
          quoteStatus={quoteStatus}
          branchId={branchId}
          items={items}
          discounts={discounts}
          onItemsChange={handleItemsChange}
          onDiscountsChange={setDiscounts}
          onRefresh={refreshDetail}
          readOnly={archived || detail.version?.is_immutable === true}
          boughtProductIds={detail.bought_product_ids}
          learnedItems={detail.learned_items}
        />
      </AnimatedHeight>

      <ConfirmDialog
        open={discardOpen}
        onOpenChange={setDiscardOpen}
        entity={canDiscardAIChanges ? quoteId : null}
        title={t('detail.callouts.changeRequested.discard.title')}
        description={() => t('detail.callouts.changeRequested.discard.description')}
        onConfirm={handleDiscard}
        pending={discarding}
        tone="danger"
        labels={{
          confirm: t('detail.callouts.changeRequested.discard.confirm'),
          pending: t('detail.callouts.changeRequested.discard.pending'),
          cancel: tCommon('actions.cancel'),
        }}
      />

      {quoteId && quoteStatus === 'QUOTED' && !archived ? (
        <div className="flex justify-end">
          <SendQuoteDialog
            detail={detail}
            branchId={branchId}
            onSent={refreshDetail}
            branchMissesEmail={branchMissesEmail}
          />
        </div>
      ) : null}

      {quoteId && quoteStatus === 'QUOTED' && !archived ? (
        <ComboSuggestions
          initialSuggestions={initialSuggestions}
          quoteId={quoteId}
          branchId={branchId}
          items={items}
          onAdded={refreshDetail}
        />
      ) : null}

      {isDraft && quoteId && (
        <div className="flex flex-col items-end gap-y-2">
          <PendingButton
            type="button"
            onClick={handleGenerate}
            pending={generating}
            pendingLabel={t('detail.items.generating')}
          >
            {t('detail.items.generate')}
          </PendingButton>
          {missingQuantityCount > 0 ? (
            <p className="text-right text-paragraph-sm text-warning-foreground">
              {t('detail.items.quantityMissingHint', { count: missingQuantityCount })}
            </p>
          ) : null}
        </div>
      )}
      <RfqReference
        key={`reference:${detail.rfq.id}`}
        state={state}
        detail={detail}
        initialAttachments={initialAttachments}
        clientProfile={
          clientId && initialDetail.quote?.client_id === clientId ? clientProfileSection : null
        }
        onChanged={refreshDetail}
      />
    </div>
  );
}
