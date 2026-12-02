'use client';

import { useId, useMemo, useState } from 'react';
import {
  BanIcon,
  CheckCheckIcon,
  CheckIcon,
  InfoIcon,
  PackageOpenIcon,
  PencilIcon,
  PlusIcon,
  RotateCcwIcon,
  TagIcon,
  TrashIcon,
} from 'lucide-react';
import { motion, useReducedMotion } from 'motion/react';
import { useLocale, useTranslations } from 'next-intl';
import { toast } from 'sonner';

import {
  Badge,
  Button,
  Card,
  CardHeader,
  CardTitle,
  Checkbox,
  ClampedText,
  ConfirmDialog,
  DropdownChevron,
  EmptyState,
  PendingButton,
  RowActionButton,
  Spinner,
  Table,
  TABLE_COLUMNS,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@repo/ui/components';
import { cn, SPRING } from '@repo/ui/lib';
import { AmountInput } from '@/components/amount-input';
import { ProductSearchDialog, type ProductSuggestion } from '@/components/product-search-dialog';
import { useApiErrorMessage } from '@/hooks/use-api-error-message';
import type { CatalogProduct } from '@/lib/api/catalog';
import { errorCodeOf } from '@/lib/api/errors';
import type {
  ConfidenceLevel,
  CreateDiscountBody,
  QuoteDiscountResponse,
  QuoteItemResponse,
  RecommendationType,
} from '@/lib/api/rfqs';
import {
  addDiscount,
  addQuoteItem,
  confirmSuggestedItems,
  deleteDiscount,
  deleteQuoteItem,
  deleteQuoteRecommendation,
  fillQuoteRecommendations,
  setQuoteItemRecommendation,
  updateDiscount,
  updateQuoteAlternativeApproval,
  updateQuoteItem,
} from '@/lib/api/rfqs-client';
import { useFormatters } from '@/lib/i18n/formatters';
import { formatAmountForInput } from '@/lib/i18n/numeric-input';
import { recommendationPriceValid } from '@/lib/recommendation-price';
import { shortUnit } from '@/lib/utils/units';
import { DiscountDialog } from './discount-dialog';

/*
 * Capability matrix keyed on the raw quote.current_status. GENERATED reads as DRAFT here (the
 * backend-only state while a draft quote is being worked); the seller never sees DRAFT as a
 * status, it only decides what is editable. Gaps are deliberate and map 1:1 to the status rules:
 *   GENERATED (DRAFT)      products editable, no prices shown yet
 *   CHANGE_REQUESTED       products editable, provisional prices shown
 *   QUOTED                 products, quantities, prices and discounts editable
 *   SENT/ACCEPTED/REJECTED  read-only, prices shown
 */
const PRODUCT_EDIT_STATUSES = new Set(['DRAFT', 'CHANGE_REQUESTED', 'QUOTED']);
const PRICE_EDIT_STATUSES = new Set(['QUOTED']);
const PRICED_STATUSES = new Set(['CHANGE_REQUESTED', 'QUOTED', 'SENT', 'ACCEPTED', 'REJECTED']);

// A line quantity is a measured figure, not a count — half a cubic metre is a real order line.
// Both are NUMERIC(14,2) on the wire, so entry is capped where storage is.
const QUANTITY_DECIMALS = 2;
// Quotes are priced in the account's currency; the multi-currency catalogue is a later decision.
const ACCOUNT_CURRENCY = 'ARS';
const CUSTOMER_RECOMMENDATION_TYPES = ['ECONOMY', 'PREMIUM'] as const;

// An inline text trigger: a colour shift and the underline mark focus as they mark hover, and the
// icon's bump confirms it.
const PRODUCT_TRIGGER =
  'group/product flex items-center gap-x-1 rounded-sm outline-none transition-colors duration-200 ease-out-soft hover:text-foreground hover:underline focus-visible:text-foreground focus-visible:underline text-paragraph-xs text-foreground-muted underline-offset-2';
const PRODUCT_TRIGGER_ICON = 'size-3 group-focus-visible/product:animate-focus-bump-soft';
// What a quantity field reserves beside its digits and unit: its own padding and the gap.
const QUANTITY_FIELD_PADDING = '3.5rem';
// The 32px rationale button or spacer, plus the cell's 4px gap.
const RATIONALE_SLOT = '2.25rem';

interface RfqItemsTableProps {
  quoteId: string | null;
  quoteStatus: string | null;
  // The branch that owns this order. Every write is scoped to it rather than to the header
  // switcher, which is a filter over the list and sits on "todas" by default.
  branchId: string;
  items: QuoteItemResponse[];
  discounts: QuoteDiscountResponse[];
  onItemsChange: (items: QuoteItemResponse[]) => void;
  onDiscountsChange?: (discounts: QuoteDiscountResponse[]) => void;
  onRefresh?: () => Promise<void>;
  // An archived quote shows its lines and prices but takes no edit until it is unarchived.
  readOnly?: boolean;
  processing?: boolean;
  // Products offered on doubtful lines that the client bought before: marked and listed first.
  boughtProductIds?: string[];
  // Per line worded as an approved learned synonym, the seller corrections that taught it.
  learnedItems?: Record<string, number>;
}

function isQuantityMissing(item: QuoteItemResponse): boolean {
  return Number(item.quantity) <= 0;
}

function toQuantity(value: string): string | null {
  const parsed = Number.parseFloat(value);
  if (!Number.isFinite(parsed) || parsed <= 0) return null;
  return String(parsed);
}

const CONFIDENCE_TONES: Record<ConfidenceLevel, 'success' | 'warning' | 'danger'> = {
  HIGH: 'success',
  MEDIUM: 'warning',
  LOW: 'danger',
};

// The API reads the level off its own calibration, so the badge follows the backend's thresholds.
// A matched line with no level is one a person chose the product for.
function confidenceBadge(item: QuoteItemResponse): {
  tone: 'success' | 'warning' | 'danger' | 'neutral';
  label: string;
} {
  if (item.confidence_level) {
    return {
      tone: CONFIDENCE_TONES[item.confidence_level],
      label: item.confidence_level.toLowerCase(),
    };
  }
  return { tone: 'neutral', label: item.match_status === 'MATCHED' ? 'manual' : 'none' };
}

// The products matching offered for the line, best first. A flagged line leads with the product it
// already carries, so confirming it is one click rather than a search for what is on screen; what
// the client bought before is marked and moves ahead of the rest.
export function suggestionsFor(
  item: QuoteItemResponse | undefined,
  bought: ReadonlySet<string>,
): ProductSuggestion[] {
  if (!item) return [];
  const current: ProductSuggestion[] =
    item.product_id && item.match_status !== 'MATCHED'
      ? [
          {
            id: item.product_id,
            code: item.product_code ?? '',
            name: item.product_name ?? '',
            unit: item.product_unit ?? '',
            recommendationType: null,
          },
        ]
      : [];
  const offered = [...item.alternatives]
    .filter((alternative) => alternative.product_id && alternative.product_id !== item.product_id)
    .sort((a, b) => a.rank - b.rank)
    .map((alternative) => ({
      id: alternative.product_id as string,
      code: alternative.code ?? '',
      name: alternative.canonical_name ?? '',
      unit: alternative.unit ?? '',
      recommendationType: alternative.recommendation_type,
    }));
  const marked = [...current, ...offered].map((product) => ({
    ...product,
    boughtBefore: bought.has(product.id),
  }));
  return [
    ...marked.filter((product) => product.boughtBefore),
    ...marked.filter((product) => !product.boughtBefore),
  ];
}

// The raw rule a seller-typed discount carries, e.g. "10 %" or "$ 1.500,00"; null when the
// row keeps no rule (engine-applied or pre-rule manual discounts).
function discountRuleLabel(
  discount: QuoteDiscountResponse,
  fmt: ReturnType<typeof useFormatters>,
): string | null {
  if (discount.action_value == null) return null;
  return discount.action_type === 'PERCENTAGE'
    ? `${fmt.value(Number(discount.action_value))} %`
    : fmt.currency(discount.action_value);
}

export function RfqItemsTable({
  quoteId,
  quoteStatus,
  branchId,
  items,
  discounts,
  onItemsChange,
  onDiscountsChange,
  onRefresh,
  readOnly = false,
  processing = false,
  boughtProductIds = [],
  learnedItems = {},
}: RfqItemsTableProps) {
  const locale = useLocale();
  const fmt = useFormatters();
  const t = useTranslations('rfqs');
  const tCommon = useTranslations('common');
  const message = useApiErrorMessage('rfqs.detail.items');
  const reduced = useReducedMotion();
  const alternativesId = useId();
  const [alternativesExpanded, setAlternativesExpanded] = useState(false);
  const [searchOpen, setSearchOpen] = useState(false);
  // The line awaiting confirmation, and the one whose delete is in flight.
  const [pendingDelete, setPendingDelete] = useState<QuoteItemResponse | null>(null);
  const [deleting, setDeleting] = useState<string | null>(null);
  const [editingQuantity, setEditingQuantity] = useState<Record<string, string>>({});
  const [confirmingSuggested, setConfirmingSuggested] = useState<QuoteItemResponse[] | null>(null);
  const [settlingSuggested, setSettlingSuggested] = useState(false);
  const bought = useMemo(() => new Set(boughtProductIds), [boughtProductIds]);
  const [editingPrice, setEditingPrice] = useState<Record<string, string>>({});
  const [discountDialogOpen, setDiscountDialogOpen] = useState(false);
  const [editingDiscount, setEditingDiscount] = useState<QuoteDiscountResponse | null>(null);
  const [editingProductItemId, setEditingProductItemId] = useState<string | null>(null);
  const [updatingAlternativeId, setUpdatingAlternativeId] = useState<string | null>(null);
  const [pendingRecommendationDelete, setPendingRecommendationDelete] = useState<{
    item: QuoteItemResponse;
    id: string;
    name: string;
  } | null>(null);
  const [recommendationPicker, setRecommendationPicker] = useState<{
    item: QuoteItemResponse;
    type: Extract<RecommendationType, 'ECONOMY' | 'PREMIUM'>;
    saveToCatalog: boolean;
  } | null>(null);
  const [catalogRecommendationConfirmation, setCatalogRecommendationConfirmation] = useState<{
    item: QuoteItemResponse;
    type: Extract<RecommendationType, 'ECONOMY' | 'PREMIUM'>;
    product: CatalogProduct;
  } | null>(null);
  const [updatingRecommendation, setUpdatingRecommendation] = useState<string | null>(null);
  const [filling, setFilling] = useState(false);
  const [recalculating, setRecalculating] = useState(0);

  const hasQuote = !!quoteId;
  const showPricing = hasQuote && PRICED_STATUSES.has(quoteStatus ?? '');
  const canEditProducts = hasQuote && !readOnly && PRODUCT_EDIT_STATUSES.has(quoteStatus ?? '');
  const canEditPrices = hasQuote && !readOnly && PRICE_EDIT_STATUSES.has(quoteStatus ?? '');
  const canEditDiscounts = canEditPrices;
  const canPublishAlternatives = canEditPrices;
  // Confidence belongs to the pre-quote review: visible before pricing is set, hidden once a
  // quote exists and the seller reasons about products and money.
  const showConfidence = !showPricing;
  // Whether some priced line still has an economy or premium slot the catalog could fill.
  const hasEmptySlot = items.some(
    (item) =>
      item.product_id !== null &&
      CUSTOMER_RECOMMENDATION_TYPES.some(
        (type) =>
          !item.alternatives.some((alternative) => alternative.recommendation_type === type),
      ),
  );
  // A priced quote keeps its lines, but one the catalog left unsure can still be settled.
  const canResolve = canEditProducts || canEditPrices;
  const quantityKind = canEditProducts ? 'quantityInput' : 'quantity';
  const priceKind = canEditPrices ? 'moneyInput' : 'money';
  const hasDiscounts = discounts.length > 0;

  const itemsSubtotal = useMemo(
    () => items.reduce((sum, item) => sum + Number(item.subtotal ?? 0), 0),
    [items],
  );
  const discountsTotal = useMemo(
    () =>
      discounts
        .filter((d) => !d.suppressed_by_seller)
        .reduce((sum, d) => sum + Number(d.amount), 0),
    [discounts],
  );
  const grandTotal = itemsSubtotal - discountsTotal;
  // The quantity column widens to its longest figure, so neither a number nor its unit is cut.
  const quantityMinWidth = useMemo(() => {
    const longest = Math.max(
      0,
      ...items.map((item) => {
        const unit = item.unit ?? item.product_unit;
        const quantity = canEditProducts
          ? formatAmountForInput(item.quantity, locale)
          : fmt.value(Number(item.quantity));
        return quantity.length + (unit ? shortUnit(unit).length + 1 : 0);
      }),
    );
    const rationaleSlot =
      canEditProducts || items.some((item) => item.quantity_rationale) ? RATIONALE_SLOT : '0rem';
    return `calc(${longest + 2}ch + ${QUANTITY_FIELD_PADDING} + ${rationaleSlot})`;
  }, [items, fmt, canEditProducts, locale]);

  async function whileRecalculating(work: () => Promise<void>) {
    setRecalculating((pending) => pending + 1);
    try {
      await work();
    } finally {
      setRecalculating((pending) => pending - 1);
    }
  }

  function canChooseProduct(item: QuoteItemResponse): boolean {
    return canEditProducts || (canResolve && item.match_status !== 'MATCHED');
  }

  async function handleDiscountSave(body: CreateDiscountBody) {
    if (!quoteId) return;
    await whileRecalculating(async () => {
      try {
        if (editingDiscount) {
          await updateDiscount(quoteId, editingDiscount.id, branchId, body);
          toast.success(t('detail.items.discounts.toast.updated', { name: body.description }));
        } else {
          await addDiscount(quoteId, branchId, body);
          toast.success(t('detail.items.discounts.toast.added', { name: body.description }));
        }
        await onRefresh?.();
        setDiscountDialogOpen(false);
      } catch (error) {
        toast.error(message(errorCodeOf(error)));
      }
    });
  }

  function openAddDiscount() {
    setEditingDiscount(null);
    setDiscountDialogOpen(true);
  }

  function openEditDiscount(discount: QuoteDiscountResponse) {
    setEditingDiscount(discount);
    setDiscountDialogOpen(true);
  }

  /* What a discount is called on screen: the seller's own description, else the promotion's name. */
  function discountName(discount: QuoteDiscountResponse): string {
    return discount.description ?? discount.promotion_name ?? '';
  }

  async function handleToggleDiscount(discount: QuoteDiscountResponse) {
    if (!quoteId) return;
    await whileRecalculating(async () => {
      try {
        const updated = await updateDiscount(quoteId, discount.id, branchId, {
          suppressed_by_seller: !discount.suppressed_by_seller,
        });
        // The local swap first: the refresh then brings what the sweep re-earned around it.
        onDiscountsChange?.(discounts.map((d) => (d.id === updated.id ? updated : d)));
        await onRefresh?.();
        toast.success(
          t(
            updated.suppressed_by_seller
              ? 'detail.items.discounts.toast.suppressed'
              : 'detail.items.discounts.toast.restored',
            { name: discountName(updated) },
          ),
        );
      } catch (error) {
        toast.error(message(errorCodeOf(error)));
      }
    });
  }

  async function handleDeleteDiscount(discount: QuoteDiscountResponse) {
    if (!quoteId) return;
    await whileRecalculating(async () => {
      try {
        await deleteDiscount(quoteId, discount.id, branchId);
        onDiscountsChange?.(discounts.filter((d) => d.id !== discount.id));
        await onRefresh?.();
        toast.success(t('detail.items.discounts.toast.removed', { name: discountName(discount) }));
      } catch (error) {
        toast.error(message(errorCodeOf(error)));
      }
    });
  }

  async function handleConfirmMatch(item: QuoteItemResponse) {
    if (!quoteId) return;
    await whileRecalculating(async () => {
      try {
        const updated = await updateQuoteItem(quoteId, item.id, branchId, { confirm_match: true });
        const kept =
          updated.alternatives.length > 0
            ? updated
            : { ...updated, alternatives: item.alternatives };
        onItemsChange(items.map((line) => (line.id === item.id ? kept : line)));
        await onRefresh?.();
        toast.success(
          t('detail.items.toast.confirmed', {
            name: item.product_name ?? item.requested_description,
          }),
        );
      } catch (error) {
        toast.error(message(errorCodeOf(error)));
      }
    });
  }

  // The ambiguous lines carrying a proposed product, which «Confirmar sugeridos» settles at once.
  const suggestedLines = items.filter(
    (item) => item.match_status === 'AMBIGUOUS' && item.product_id != null,
  );

  async function handleConfirmSuggested(lines: QuoteItemResponse[]) {
    if (!quoteId) return;
    setSettlingSuggested(true);
    try {
      const settled = await confirmSuggestedItems(
        quoteId,
        lines.map((line) => line.id),
        branchId,
      );
      setConfirmingSuggested(null);
      if (settled.length > 0) {
        toast.success(t('detail.items.confirmSuggested.done', { count: settled.length }));
      } else {
        toast.info(t('detail.items.confirmSuggested.none'));
      }
    } catch (error) {
      toast.error(message(errorCodeOf(error)));
      return;
    } finally {
      setSettlingSuggested(false);
    }
    // The lines are settled whatever the refresh does: it only reads them again.
    await onRefresh?.().catch(() => undefined);
  }

  function openProductSearch(itemId?: string) {
    setEditingProductItemId(itemId ?? null);
    setSearchOpen(true);
  }

  async function handleQuantityBlur(itemId: string, currentQuantity: string) {
    if (!quoteId) return;
    const raw = editingQuantity[itemId];
    if (raw === undefined) return;
    const normalized = toQuantity(raw);
    if (normalized === null || normalized === currentQuantity) {
      setEditingQuantity((prev) => {
        const next = { ...prev };
        delete next[itemId];
        return next;
      });
      return;
    }

    await whileRecalculating(async () => {
      try {
        const updated = await updateQuoteItem(quoteId, itemId, branchId, { quantity: normalized });
        onItemsChange(items.map((item) => (item.id === itemId ? updated : item)));
        // Every line change re-sweeps the promotions, so the discounts are read back too.
        await onRefresh?.();
        toast.success(t('detail.items.toast.updated', { name: updated.requested_description }));
      } catch (error) {
        toast.error(message(errorCodeOf(error)));
      }

      setEditingQuantity((prev) => {
        const next = { ...prev };
        delete next[itemId];
        return next;
      });
    });
  }

  async function handlePriceBlur(itemId: string, currentPrice: string) {
    if (!quoteId) return;
    const raw = editingPrice[itemId];
    if (raw === undefined) return;
    const normalized = raw.trim();
    // A field cleared to nothing is an edit the seller has not finished, not a price of zero.
    if (!normalized || Number(normalized) === Number(currentPrice)) {
      setEditingPrice((prev) => {
        const next = { ...prev };
        delete next[itemId];
        return next;
      });
      return;
    }

    await whileRecalculating(async () => {
      try {
        const updated = await updateQuoteItem(quoteId, itemId, branchId, {
          unit_price_snapshot: normalized,
        });
        onItemsChange(items.map((item) => (item.id === itemId ? updated : item)));
        // Every line change re-sweeps the promotions, so the discounts are read back too.
        await onRefresh?.();
        toast.success(t('detail.items.toast.updated', { name: updated.requested_description }));
      } catch (error) {
        toast.error(message(errorCodeOf(error)));
      }

      setEditingPrice((prev) => {
        const next = { ...prev };
        delete next[itemId];
        return next;
      });
    });
  }

  /*
   * Fills every empty economy and premium slot from the catalog in one request. What it adds starts
   * unapproved, so nothing reaches the customer until the seller includes it.
   */
  async function fillFromCatalog() {
    if (!quoteId || filling) return;
    setFilling(true);
    try {
      const filled = await fillQuoteRecommendations(quoteId, branchId);
      if (filled.length === 0) {
        toast.info(t('detail.items.alternatives.fill.nothing'));
        return;
      }
      onItemsChange(
        items.map((line) => {
          const added = filled
            .filter((entry) => entry.itemId === line.id)
            .map((entry) => entry.alternative);
          if (added.length === 0) return line;
          return {
            ...line,
            alternatives: [
              ...line.alternatives.filter(
                (alternative) => !added.some((entry) => entry.id === alternative.id),
              ),
              ...added,
            ],
          };
        }),
      );
      toast.success(t('detail.items.alternatives.fill.done', { count: filled.length }));
    } catch (error) {
      toast.error(message(errorCodeOf(error)));
    } finally {
      setFilling(false);
    }
  }

  async function handleAlternativeApproval(
    item: QuoteItemResponse,
    alternativeId: string,
    approved: boolean,
  ) {
    if (!quoteId || updatingAlternativeId) return;
    setUpdatingAlternativeId(alternativeId);
    try {
      const updated = await updateQuoteAlternativeApproval(
        quoteId,
        item.id,
        alternativeId,
        branchId,
        approved,
      );
      onItemsChange(
        items.map((line) =>
          line.id === item.id
            ? {
                ...line,
                alternatives: line.alternatives.map((alternative) =>
                  alternative.id === updated.id ? updated : alternative,
                ),
              }
            : line,
        ),
      );
      toast.success(
        t(
          approved
            ? 'detail.items.alternatives.toast.included'
            : 'detail.items.alternatives.toast.removed',
          { name: updated.canonical_name ?? item.requested_description },
        ),
      );
    } catch (error) {
      toast.error(message(errorCodeOf(error)));
    } finally {
      setUpdatingAlternativeId(null);
    }
  }

  async function handleDeleteRecommendation() {
    const target = pendingRecommendationDelete;
    if (!quoteId || !target || updatingAlternativeId) return;
    setUpdatingAlternativeId(target.id);
    try {
      await deleteQuoteRecommendation(quoteId, target.item.id, target.id, branchId);
      onItemsChange(
        items.map((item) =>
          item.id === target.item.id
            ? {
                ...item,
                alternatives: item.alternatives.filter(
                  (alternative) => alternative.id !== target.id,
                ),
              }
            : item,
        ),
      );
      setPendingRecommendationDelete(null);
      toast.success(t('detail.items.alternatives.toast.deleted'));
    } catch (error) {
      toast.error(message(errorCodeOf(error)));
    } finally {
      setUpdatingAlternativeId(null);
    }
  }

  async function saveRecommendation(
    item: QuoteItemResponse,
    type: Extract<RecommendationType, 'ECONOMY' | 'PREMIUM'>,
    product: CatalogProduct,
    saveToCatalog: boolean,
  ) {
    if (!quoteId || updatingRecommendation) return false;
    const key = `${item.id}:${type}`;
    setUpdatingRecommendation(key);
    try {
      const updated = await setQuoteItemRecommendation(quoteId, item.id, type, branchId, {
        product_id: product.id,
        save_to_catalog: saveToCatalog,
      });
      onItemsChange(
        items.map((current) =>
          current.id !== item.id
            ? current
            : {
                ...current,
                alternatives: [
                  ...current.alternatives.filter(
                    (alternative) => alternative.recommendation_type !== type,
                  ),
                  updated,
                ],
              },
        ),
      );
      toast.success(
        t(
          saveToCatalog
            ? 'detail.items.alternatives.toast.savedToCatalog'
            : 'detail.items.alternatives.toast.set',
          { name: product.name },
        ),
      );
      setCatalogRecommendationConfirmation(null);
      return true;
    } catch (error) {
      toast.error(message(errorCodeOf(error)));
      return false;
    } finally {
      setUpdatingRecommendation(null);
    }
  }

  async function selectRecommendationProduct(product: CatalogProduct) {
    const target = recommendationPicker;
    if (!target) return false;
    if (target.saveToCatalog) {
      setRecommendationPicker(null);
      setCatalogRecommendationConfirmation({ item: target.item, type: target.type, product });
      return true;
    }
    return saveRecommendation(target.item, target.type, product, false);
  }

  /*
   * Confirmed rather than immediate. Re-adding the product is not an undo — it mints a new line and
   * re-runs pricing, so a quote that had been reviewed could come back with a different subtotal.
   * One click of friction is the honest price for a write the screen cannot take back.
   */
  async function handleDelete(item: QuoteItemResponse) {
    if (!quoteId) return;
    setDeleting(item.id);
    await whileRecalculating(async () => {
      try {
        await deleteQuoteItem(quoteId, item.id, branchId);
        onItemsChange(items.filter((line) => line.id !== item.id));
        await onRefresh?.();
        setPendingDelete(null);
        toast.success(t('detail.items.toast.deleted', { name: item.requested_description }));
      } catch (error) {
        toast.error(message(errorCodeOf(error)));
      } finally {
        setDeleting(null);
      }
    });
  }

  async function handleAddProduct(product: CatalogProduct) {
    if (!quoteId) return;
    await whileRecalculating(async () => {
      try {
        const created = await addQuoteItem(quoteId, branchId, {
          product_id: product.id,
          requested_description: product.name,
          quantity: '1',
          unit: product.unit || null,
        });
        onItemsChange([...items, created]);
        await onRefresh?.();
        toast.success(t('detail.items.toast.added', { name: created.requested_description }));
      } catch (error) {
        toast.error(message(errorCodeOf(error)));
      }
    });
  }

  const editingItem = items.find((item) => item.id === editingProductItemId);

  async function handleModifyProduct(product: CatalogProduct) {
    if (!quoteId || !editingProductItemId) return;
    const item = items.find((i) => i.id === editingProductItemId);
    if (!item) return;
    await whileRecalculating(async () => {
      try {
        const updated = await updateQuoteItem(quoteId, item.id, branchId, {
          product_id: product.id,
          requested_description: product.name,
          unit: product.unit || null,
        });
        // The write answers with the line alone; what matching offered for it still stands.
        const kept =
          updated.alternatives.length > 0
            ? updated
            : { ...updated, alternatives: item.alternatives };
        onItemsChange(items.map((i) => (i.id === item.id ? kept : i)));
        await onRefresh?.();
        toast.success(t('detail.items.toast.updated', { name: updated.requested_description }));
      } catch (error) {
        toast.error(message(errorCodeOf(error)));
      }
    });
  }

  if (items.length === 0) {
    return (
      <Card>
        <CardHeader className="flex-row items-center justify-between">
          <CardTitle className="text-heading-5">{t('detail.items.title')}</CardTitle>
          {canEditProducts && (
            <Button type="button" variant="outline" size="sm" onClick={() => openProductSearch()}>
              <PlusIcon className="size-4" />
              {t('detail.items.add')}
            </Button>
          )}
        </CardHeader>
        <EmptyState
          icon={PackageOpenIcon}
          title={t(processing ? 'detail.items.processing' : 'detail.items.empty')}
          description={
            processing
              ? t('detail.items.processingHint')
              : canEditProducts
                ? t('detail.items.emptyHint')
                : undefined
          }
        />
        <ProductSearchDialog
          open={searchOpen}
          onOpenChange={setSearchOpen}
          onSelect={handleAddProduct}
        />
      </Card>
    );
  }

  return (
    <>
      <Card className="gap-y-0 overflow-hidden py-0">
        <CardHeader className="flex-row items-center justify-between py-4">
          <CardTitle className="text-heading-5">
            {t('detail.items.title')}
            <span className="ml-2 text-paragraph-sm text-foreground-muted">({items.length})</span>
          </CardTitle>
          {canEditProducts && (
            <div className="flex items-center gap-x-2">
              {suggestedLines.length > 0 ? (
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  onClick={() => setConfirmingSuggested(suggestedLines)}
                >
                  <CheckCheckIcon className="size-4" />
                  {t('detail.items.confirmSuggested.button', { count: suggestedLines.length })}
                </Button>
              ) : null}
              <Button type="button" variant="outline" size="sm" onClick={() => openProductSearch()}>
                <PlusIcon className="size-4" />
                {t('detail.items.add')}
              </Button>
            </div>
          )}
        </CardHeader>

        <Table figures="end" className="[&_th]:h-10 [&_td]:py-3">
          <TableHeader>
            <TableRow>
              <TableHead kind="index">#</TableHead>
              <TableHead kind="text">{t('detail.items.columns.description')}</TableHead>
              <TableHead kind="text">{t('detail.items.columns.product')}</TableHead>
              {showConfidence && (
                <TableHead kind="status">{t('detail.items.columns.confidence')}</TableHead>
              )}
              {/* Quantity and unit are one figure, so the unit never opens a gap beside the number. */}
              <TableHead kind={quantityKind} style={{ minWidth: quantityMinWidth }}>
                {t('detail.items.columns.quantity')}
              </TableHead>
              {showPricing && (
                <TableHead kind={priceKind}>{t('detail.items.columns.unitPrice')}</TableHead>
              )}
              {showPricing && (
                <TableHead kind="money">{t('detail.items.columns.subtotal')}</TableHead>
              )}
              {canResolve && (
                <TableHead kind="actions">{t('detail.items.columns.actions')}</TableHead>
              )}
            </TableRow>
          </TableHeader>
          <TableBody>
            {items.map((item, index) => {
              const quantityValue = editingQuantity[item.id] ?? item.quantity;
              const priceValue = editingPrice[item.id] ?? item.unit_price_snapshot ?? '';
              const noMatch =
                !showConfidence && item.match_status === 'NO_MATCH' && !item.product_name;
              const confidence = confidenceBadge(item);
              const unit = item.unit ?? item.product_unit;
              // The trade abbreviation on screen, the original as its title.
              const unitLabel = unit ? (
                <abbr title={unit} className="no-underline">
                  {shortUnit(unit)}
                </abbr>
              ) : null;

              return (
                <TableRow key={item.id}>
                  <TableCell kind="index" className="text-foreground-subtle">
                    {index + 1}
                  </TableCell>
                  <TableCell>
                    <ClampedText className="text-paragraph-sm-medium text-foreground">
                      {item.requested_description}
                    </ClampedText>
                    {isQuantityMissing(item) ? (
                      <div className="flex flex-col items-start mt-1 gap-y-0.5">
                        <Badge
                          tone="warning"
                          size="sm"
                          dot
                          title={item.quantity_rationale ?? undefined}
                        >
                          {t('detail.items.quantityMissing')}
                        </Badge>
                        {item.quantity_rationale ? (
                          <p className="max-w-full truncate text-paragraph-xs text-foreground-muted">
                            {item.quantity_rationale}
                          </p>
                        ) : null}
                      </div>
                    ) : null}
                  </TableCell>
                  <TableCell>
                    {item.product_name ? (
                      <div className="flex flex-col items-start gap-y-0.5">
                        {canChooseProduct(item) ? (
                          <button
                            type="button"
                            onClick={() => openProductSearch(item.id)}
                            className="group/product flex items-start gap-x-1 rounded-sm outline-none transition-colors duration-200 ease-out-soft hover:underline focus-visible:underline text-left text-paragraph-sm text-foreground underline-offset-2"
                          >
                            <ClampedText focusable={false}>{item.product_name}</ClampedText>
                            <PencilIcon className="mt-1 size-3 shrink-0 text-foreground-muted transition-colors duration-200 ease-out-soft group-hover/product:text-foreground group-focus-visible/product:text-foreground group-focus-visible/product:animate-focus-bump-soft" />
                          </button>
                        ) : (
                          <ClampedText className="text-paragraph-sm text-foreground">
                            {item.product_name}
                          </ClampedText>
                        )}
                        {item.product_code && (
                          <span className="text-paragraph-xs text-foreground-muted">
                            {item.product_code}
                          </span>
                        )}
                        {item.unit_mismatch && item.unit && item.product_unit && (
                          <span className="text-paragraph-xs text-warning-foreground">
                            {t('detail.items.unitMismatch', {
                              requested: item.unit,
                              sold: item.product_unit,
                            })}
                          </span>
                        )}
                        {item.taught_by_seller && (
                          <span className="text-paragraph-xs text-foreground-muted">
                            {t('detail.items.taughtBySeller')}
                          </span>
                        )}
                        {learnedItems[item.id] ? (
                          <span className="text-paragraph-xs text-foreground-muted">
                            {t('detail.items.learned', { count: learnedItems[item.id] ?? 0 })}
                          </span>
                        ) : null}
                        {canResolve && item.match_status === 'AMBIGUOUS' && (
                          <Button
                            type="button"
                            variant="outline"
                            size="xs"
                            className="mt-1"
                            onClick={() => void handleConfirmMatch(item)}
                          >
                            <CheckIcon aria-hidden="true" className="size-3" />
                            {t('detail.items.confirmMatch')}
                          </Button>
                        )}
                      </div>
                    ) : noMatch ? (
                      <div className="flex flex-col items-start gap-y-1">
                        <Badge tone="danger" size="sm">
                          {t('detail.items.matchStatus.NO_MATCH')}
                        </Badge>
                        {canChooseProduct(item) && (
                          <button
                            type="button"
                            onClick={() => openProductSearch(item.id)}
                            className={PRODUCT_TRIGGER}
                          >
                            {t('detail.items.chooseProduct')}
                            <PencilIcon className={PRODUCT_TRIGGER_ICON} />
                          </button>
                        )}
                      </div>
                    ) : item.product_id ? (
                      canEditProducts ? (
                        <button
                          type="button"
                          onClick={() => openProductSearch(item.id)}
                          className={PRODUCT_TRIGGER}
                        >
                          {item.product_id.slice(0, 8)}…
                          <PencilIcon className={PRODUCT_TRIGGER_ICON} />
                        </button>
                      ) : (
                        <span className="text-paragraph-xs text-foreground-muted">
                          {item.product_id.slice(0, 8)}…
                        </span>
                      )
                    ) : canEditProducts ? (
                      <button
                        type="button"
                        onClick={() => openProductSearch(item.id)}
                        className={PRODUCT_TRIGGER}
                      >
                        {t('detail.items.chooseProduct')}
                        <PencilIcon className={PRODUCT_TRIGGER_ICON} />
                      </button>
                    ) : (
                      <span className="text-foreground-subtle">—</span>
                    )}
                  </TableCell>
                  {showConfidence && (
                    <TableCell kind="status">
                      <Badge tone={confidence.tone} size="sm">
                        {t(`detail.confidence.${confidence.label}`)}
                      </Badge>
                    </TableCell>
                  )}
                  <TableCell kind={quantityKind}>
                    <span className="flex items-center justify-end gap-x-1">
                      {item.quantity_rationale ? (
                        <RowActionButton
                          type="button"
                          icon={InfoIcon}
                          tooltipClassName="max-w-[min(26rem,calc(100vw-2rem))] text-pretty"
                          label={t('detail.items.quantityRationale', {
                            reason: item.quantity_rationale,
                          })}
                        />
                      ) : canEditProducts ? (
                        <span aria-hidden="true" className="size-8 shrink-0" />
                      ) : null}
                      {canEditProducts ? (
                        <AmountInput
                          aria-label={t('detail.items.columns.quantity')}
                          aria-invalid={isQuantityMissing(item)}
                          maxDecimals={QUANTITY_DECIMALS}
                          value={quantityValue}
                          onChange={(next) =>
                            setEditingQuantity((prev) => ({ ...prev, [item.id]: next }))
                          }
                          onBlur={() => handleQuantityBlur(item.id, item.quantity)}
                          onKeyDown={(event) => {
                            if (event.key === 'Enter') {
                              (event.target as HTMLInputElement).blur();
                            }
                          }}
                          suffix={unitLabel}
                          className="text-right tabular-nums"
                        />
                      ) : (
                        <span className="text-paragraph-sm">
                          {fmt.value(Number(item.quantity))}
                          {unitLabel ? (
                            <span className="text-foreground-muted"> {unitLabel}</span>
                          ) : null}
                        </span>
                      )}
                    </span>
                  </TableCell>
                  {showPricing && (
                    <TableCell kind={priceKind} className="text-paragraph-sm">
                      {canEditPrices &&
                      (item.unit_price_snapshot != null || item.match_status === 'NO_MATCH') ? (
                        <AmountInput
                          aria-label={t('detail.items.columns.unitPrice')}
                          currency={ACCOUNT_CURRENCY}
                          prefix="$"
                          value={priceValue}
                          onChange={(next) =>
                            setEditingPrice((prev) => ({ ...prev, [item.id]: next }))
                          }
                          onBlur={() => handlePriceBlur(item.id, item.unit_price_snapshot ?? '0')}
                          onKeyDown={(event) => {
                            if (event.key === 'Enter') {
                              (event.target as HTMLInputElement).blur();
                            }
                          }}
                          className="text-right tabular-nums"
                        />
                      ) : item.unit_price_snapshot != null ? (
                        fmt.currency(item.unit_price_snapshot)
                      ) : (
                        <span className="text-foreground-subtle">—</span>
                      )}
                    </TableCell>
                  )}
                  {showPricing && (
                    <TableCell kind="money" className="text-paragraph-sm-medium">
                      {item.subtotal ? (
                        fmt.currency(item.subtotal)
                      ) : (
                        <span className="text-foreground-subtle">—</span>
                      )}
                    </TableCell>
                  )}
                  {canResolve && (
                    <TableCell kind="actions">
                      <div className="flex justify-center">
                        {/* Danger tone, like every other destructive row action — and unlike
                            archiving, removing a line is not something the screen can undo. */}
                        <RowActionButton
                          icon={TrashIcon}
                          tone="danger"
                          label={t('detail.items.delete')}
                          disabled={deleting !== null}
                          onClick={() => setPendingDelete(item)}
                        />
                      </div>
                    </TableCell>
                  )}
                </TableRow>
              );
            })}
          </TableBody>
        </Table>

        {canPublishAlternatives && items.some((item) => item.product_id !== null) && (
          <div className="flex flex-col px-4 py-4 gap-y-3 border-t border-border">
            <div className="flex flex-col gap-y-1">
              <h3>
                <button
                  type="button"
                  aria-expanded={alternativesExpanded}
                  aria-controls={alternativesId}
                  aria-labelledby={`${alternativesId}-title`}
                  aria-describedby={`${alternativesId}-description`}
                  onClick={() => setAlternativesExpanded((expanded) => !expanded)}
                  className="group/panel flex w-full items-center py-1 gap-x-2 rounded-md text-left outline-none transition-colors duration-200 ease-out-soft hover:text-primary active:text-primary focus-visible:text-primary text-foreground"
                >
                  <span className="flex flex-1 flex-col gap-y-1">
                    <span id={`${alternativesId}-title`} className="text-heading-6">
                      {t('detail.items.alternatives.title')}
                    </span>
                    <span
                      id={`${alternativesId}-description`}
                      className="text-paragraph-sm text-foreground-muted"
                    >
                      {t('detail.items.alternatives.description')}
                    </span>
                  </span>
                  <DropdownChevron
                    open={alternativesExpanded}
                    className="ml-auto size-4 group-focus-visible/panel:animate-focus-bump-soft"
                  />
                </button>
              </h3>
            </div>
            <motion.div
              id={alternativesId}
              initial={false}
              animate={{
                height: alternativesExpanded ? 'auto' : 0,
                opacity: alternativesExpanded ? 1 : 0,
              }}
              transition={
                reduced ? { duration: 0 } : alternativesExpanded ? SPRING.expand : SPRING.collapse
              }
              inert={!alternativesExpanded}
              aria-hidden={!alternativesExpanded}
              className="-mt-3 overflow-hidden"
            >
              <div className="flex flex-col pt-2 gap-y-3">
                {hasEmptySlot ? (
                  <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5">
                    <PendingButton
                      variant="outline"
                      size="sm"
                      pending={filling}
                      pendingLabel={t('detail.items.alternatives.fill.pending')}
                      disabled={updatingAlternativeId !== null || updatingRecommendation !== null}
                      onClick={() => void fillFromCatalog()}
                    >
                      {t('detail.items.alternatives.fill.action')}
                    </PendingButton>
                    <p className="min-w-0 flex-1 basis-60 text-paragraph-xs text-foreground-muted">
                      {t('detail.items.alternatives.fill.hint')}
                    </p>
                  </div>
                ) : null}
                {items
                  .filter((item) => item.product_id !== null)
                  .map((item) => {
                    const alternatives = item.alternatives.filter(
                      (alternative) => alternative.recommendation_type !== null,
                    );
                    const missingTypes = CUSTOMER_RECOMMENDATION_TYPES.filter(
                      (type) =>
                        !alternatives.some(
                          (alternative) => alternative.recommendation_type === type,
                        ),
                    );

                    return (
                      <section
                        key={item.id}
                        className="flex flex-col p-4 gap-y-3 bg-card border border-border rounded-1.5xl shadow-e1"
                      >
                        <div className="flex flex-col gap-y-0.5">
                          <h4 className="text-paragraph-sm-semibold text-foreground">
                            {t('detail.items.alternatives.forItem', {
                              name: item.product_name ?? item.requested_description,
                            })}
                          </h4>
                          <p className="text-paragraph-xs text-foreground-muted">
                            {item.product_code ?? item.requested_description}
                          </p>
                        </div>

                        {alternatives.length > 0 ? (
                          <div className="flex flex-col gap-y-2">
                            {alternatives.map((alternative) => {
                              const approved = alternative.approved_by_seller;
                              const pending = updatingAlternativeId === alternative.id;
                              const isPremium = alternative.recommendation_type === 'PREMIUM';
                              const isCommercial =
                                alternative.recommendation_type === 'ECONOMY' || isPremium;
                              const validPrice =
                                !isCommercial ||
                                recommendationPriceValid(
                                  item.unit_price_snapshot,
                                  alternative.price_snapshot,
                                  alternative.recommendation_type as 'ECONOMY' | 'PREMIUM',
                                );

                              return (
                                <div
                                  key={alternative.id}
                                  className="flex flex-col p-3 gap-y-3 bg-sunken border border-border rounded-lg sm:flex-row sm:items-center sm:justify-between sm:gap-x-4"
                                >
                                  <div className="flex min-w-0 flex-col gap-y-1">
                                    <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
                                      <Badge
                                        tone={isPremium ? 'neutral' : 'success'}
                                        size="sm"
                                        className={
                                          isPremium
                                            ? 'border-recommendation-premium-border bg-recommendation-premium-subtle text-recommendation-premium-foreground'
                                            : undefined
                                        }
                                      >
                                        {t(
                                          `detail.items.recommendationType.${alternative.recommendation_type}`,
                                        )}
                                      </Badge>
                                      <span className="text-paragraph-sm-medium text-foreground">
                                        {alternative.canonical_name}
                                      </span>
                                      {alternative.code ? (
                                        <span className="text-paragraph-xs text-foreground-muted">
                                          {alternative.code}
                                        </span>
                                      ) : null}
                                    </div>
                                    <p className="text-paragraph-xs text-foreground-muted">
                                      {alternative.price_snapshot === null
                                        ? t('detail.items.alternatives.priceUnavailable')
                                        : t('detail.items.alternatives.unitPrice', {
                                            amount: fmt.currency(alternative.price_snapshot),
                                          })}
                                    </p>
                                    {!validPrice && (
                                      <p className="text-paragraph-xs text-warning-foreground">
                                        {t('detail.items.alternatives.invalidPrice')}
                                      </p>
                                    )}
                                  </div>
                                  <div className="flex flex-wrap items-center gap-2">
                                    {(alternative.recommendation_type === 'ECONOMY' ||
                                      alternative.recommendation_type === 'PREMIUM') && (
                                      <>
                                        <PendingButton
                                          type="button"
                                          variant="outline"
                                          size="sm"
                                          disabled={
                                            filling ||
                                            updatingAlternativeId !== null ||
                                            updatingRecommendation !== null
                                          }
                                          pending={
                                            updatingRecommendation ===
                                            `${item.id}:${alternative.recommendation_type}`
                                          }
                                          pendingLabel={t('detail.items.alternatives.pending')}
                                          onClick={() => {
                                            setRecommendationPicker({
                                              item,
                                              type: alternative.recommendation_type as
                                                | 'ECONOMY'
                                                | 'PREMIUM',
                                              saveToCatalog: false,
                                            });
                                          }}
                                        >
                                          {t('detail.items.alternatives.replace')}
                                        </PendingButton>
                                        <Button
                                          type="button"
                                          variant="outline"
                                          size="sm"
                                          disabled={
                                            filling ||
                                            updatingAlternativeId !== null ||
                                            updatingRecommendation !== null
                                          }
                                          onClick={() =>
                                            setPendingRecommendationDelete({
                                              item,
                                              id: alternative.id,
                                              name: alternative.canonical_name ?? '',
                                            })
                                          }
                                        >
                                          {t('detail.items.alternatives.delete')}
                                        </Button>
                                      </>
                                    )}
                                    <PendingButton
                                      type="button"
                                      variant={approved ? 'outline' : 'default'}
                                      size="sm"
                                      disabled={
                                        filling ||
                                        updatingAlternativeId !== null ||
                                        updatingRecommendation !== null ||
                                        (!approved && !validPrice)
                                      }
                                      pending={pending}
                                      pendingLabel={t('detail.items.alternatives.pending')}
                                      onClick={() =>
                                        void handleAlternativeApproval(
                                          item,
                                          alternative.id,
                                          !approved,
                                        )
                                      }
                                    >
                                      {approved
                                        ? t('detail.items.alternatives.remove')
                                        : t('detail.items.alternatives.include')}
                                    </PendingButton>
                                  </div>
                                </div>
                              );
                            })}
                          </div>
                        ) : (
                          <EmptyState
                            icon={PackageOpenIcon}
                            size="inline"
                            title={t('detail.items.alternatives.empty')}
                          />
                        )}

                        {missingTypes.length > 0 && (
                          <div className="flex flex-col gap-y-2 border-t border-border pt-3">
                            <p className="text-paragraph-xs text-foreground-muted">
                              {t('detail.items.alternatives.addMissing')}
                            </p>
                            <div className="flex flex-wrap gap-2">
                              {missingTypes.map((type) => {
                                const pending = updatingRecommendation === `${item.id}:${type}`;
                                return (
                                  <PendingButton
                                    key={type}
                                    type="button"
                                    variant="outline"
                                    size="sm"
                                    disabled={
                                      filling ||
                                      updatingAlternativeId !== null ||
                                      updatingRecommendation !== null
                                    }
                                    pending={pending}
                                    pendingLabel={t('detail.items.alternatives.pending')}
                                    onClick={() => {
                                      setRecommendationPicker({ item, type, saveToCatalog: false });
                                    }}
                                  >
                                    <PlusIcon aria-hidden="true" className="size-4" />
                                    {t(`detail.items.alternatives.addType.${type}`)}
                                  </PendingButton>
                                );
                              })}
                            </div>
                          </div>
                        )}
                      </section>
                    );
                  })}
              </div>
            </motion.div>
          </div>
        )}

        {showPricing && (
          /* A stronger rule than the row hairlines, so the summary reads as apart from the lines. */
          <div className="px-4 py-3 border-t border-border-strong">
            <div className="flex flex-col gap-y-1.5">
              <div className="flex items-center justify-between text-paragraph-sm">
                <span className="text-foreground-muted">{t('detail.items.summary.subtotal')}</span>
                <span className="tabular-nums text-foreground">
                  {fmt.currency(String(itemsSubtotal))}
                </span>
              </div>

              {hasDiscounts && (
                <>
                  <span className="pt-1 text-paragraph-xs-semibold text-foreground-muted">
                    {t('detail.items.discounts.title')}
                  </span>
                  <div className="flex flex-col gap-y-1">
                    {discounts.map((discount) => {
                      const suppressed = discount.suppressed_by_seller;
                      return (
                        <div
                          key={discount.id}
                          className="flex items-center justify-between gap-x-2 text-paragraph-xs"
                        >
                          <div className="flex min-w-0 items-start gap-x-1.5">
                            <TagIcon
                              aria-hidden="true"
                              className={cn(
                                'mt-0.5 size-3.5 shrink-0',
                                suppressed ? 'text-foreground-subtle' : 'text-foreground-muted',
                              )}
                            />
                            <div className="flex min-w-0 flex-wrap items-center gap-x-1.5 gap-y-1">
                              <span
                                className={
                                  suppressed
                                    ? 'text-foreground-muted line-through'
                                    : 'text-foreground'
                                }
                              >
                                {discount.promotion_name ?? t('detail.items.discounts.adHoc')}
                              </span>
                              {suppressed ? (
                                <Badge tone="neutral" size="sm">
                                  {t('detail.items.discounts.suppressed')}
                                </Badge>
                              ) : null}
                              <Badge tone={suppressed ? 'neutral' : 'success'} size="sm">
                                {t(`detail.items.discounts.scope.${discount.scope}`)}
                              </Badge>
                              {discount.origin !== 'MANUAL_SELLER' && (
                                <Badge tone="neutral" size="sm">
                                  {t(`detail.items.discounts.origin.${discount.origin}`)}
                                </Badge>
                              )}
                              {discountRuleLabel(discount, fmt) && (
                                <Badge tone="neutral" size="sm">
                                  {discountRuleLabel(discount, fmt)}
                                </Badge>
                              )}
                            </div>
                          </div>
                          <div className="flex shrink-0 items-center gap-x-2">
                            <span
                              className={cn(
                                'tabular-nums',
                                suppressed
                                  ? 'text-foreground-subtle line-through'
                                  : 'text-foreground-muted',
                              )}
                            >
                              −{fmt.currency(discount.amount)}
                            </span>
                            {/* The items' actions column, so every row action sits in one place; the
                                negative margin cancels the summary's padding, as the column has none. */}
                            {canEditDiscounts && (
                              <div
                                className={cn(
                                  'flex items-center justify-center -mr-4 gap-x-1',
                                  TABLE_COLUMNS.actions.width,
                                )}
                              >
                                {discount.origin === 'MANUAL_SELLER' ? (
                                  <>
                                    <RowActionButton
                                      icon={PencilIcon}
                                      label={t('detail.items.discounts.edit')}
                                      onClick={() => openEditDiscount(discount)}
                                    />
                                    <RowActionButton
                                      icon={TrashIcon}
                                      tone="danger"
                                      label={t('detail.items.discounts.remove')}
                                      onClick={() => void handleDeleteDiscount(discount)}
                                    />
                                  </>
                                ) : (
                                  <RowActionButton
                                    icon={suppressed ? RotateCcwIcon : BanIcon}
                                    label={
                                      suppressed
                                        ? t('detail.items.discounts.restore')
                                        : t('detail.items.discounts.suppress')
                                    }
                                    onClick={() => void handleToggleDiscount(discount)}
                                  />
                                )}
                              </div>
                            )}
                          </div>
                        </div>
                      );
                    })}
                  </div>
                </>
              )}

              <div className="mt-1 flex items-center justify-between border-t border-border pt-2">
                <span className="flex items-center gap-x-2 text-paragraph-sm-semibold text-foreground">
                  {t('detail.items.total')}
                  <span className="inline-flex size-4 shrink-0">
                    {recalculating > 0 ? (
                      <Spinner size="sm" label={t('detail.items.summary.recalculating')} />
                    ) : null}
                  </span>
                </span>
                <span
                  aria-busy={recalculating > 0}
                  className={cn(
                    'transition-opacity duration-200 ease-out-soft text-paragraph-sm-semibold tabular-nums text-foreground',
                    recalculating > 0 && 'opacity-60',
                  )}
                >
                  {fmt.currency(String(Math.max(grandTotal, 0)))}
                </span>
              </div>
            </div>

            {canEditDiscounts && (
              <div className="mt-3 border-t border-border pt-3">
                <Button type="button" variant="outline" size="sm" onClick={openAddDiscount}>
                  <PlusIcon className="size-4" />
                  {t('detail.items.discounts.add')}
                </Button>
              </div>
            )}
          </div>
        )}
      </Card>

      <DiscountDialog
        open={discountDialogOpen}
        onOpenChange={setDiscountDialogOpen}
        initial={editingDiscount}
        items={items}
        onSave={handleDiscountSave}
      />

      <ProductSearchDialog
        open={searchOpen}
        onOpenChange={setSearchOpen}
        onSelect={editingProductItemId ? handleModifyProduct : handleAddProduct}
        title={
          editingItem
            ? t(
                editingItem.product_id
                  ? 'detail.items.columns.modifyProduct'
                  : 'detail.items.chooseProduct',
              )
            : undefined
        }
        suggestions={suggestionsFor(editingItem, bought)}
      />

      <ProductSearchDialog
        open={recommendationPicker !== null}
        onOpenChange={(open) => {
          if (!open && !updatingRecommendation) {
            setRecommendationPicker(null);
          }
        }}
        onSelect={selectRecommendationProduct}
        compatibilityProductId={recommendationPicker?.item.product_id}
        title={
          recommendationPicker
            ? t(`detail.items.alternatives.picker.${recommendationPicker.type}`)
            : undefined
        }
        excludedProductIds={
          recommendationPicker?.item.product_id ? [recommendationPicker.item.product_id] : []
        }
        footer={
          recommendationPicker ? (
            <label
              htmlFor={`catalog-recommendation-${recommendationPicker.item.id}-${recommendationPicker.type}`}
              className="flex cursor-pointer items-center gap-x-2 rounded-lg text-paragraph-sm text-foreground-muted transition-colors duration-200 ease-out-soft hover:text-foreground"
            >
              <Checkbox
                id={`catalog-recommendation-${recommendationPicker.item.id}-${recommendationPicker.type}`}
                checked={recommendationPicker.saveToCatalog}
                onCheckedChange={(checked) =>
                  setRecommendationPicker((current) =>
                    current ? { ...current, saveToCatalog: checked === true } : null,
                  )
                }
              />
              {t('detail.items.alternatives.saveToCatalog')}
            </label>
          ) : undefined
        }
      />

      <ConfirmDialog
        open={confirmingSuggested !== null}
        onOpenChange={(open) => !open && !settlingSuggested && setConfirmingSuggested(null)}
        entity={confirmingSuggested}
        pending={settlingSuggested}
        tone="default"
        title={t('detail.items.confirmSuggested.title')}
        description={(lines) =>
          t('detail.items.confirmSuggested.description', {
            count: lines.length,
            lines: fmt.list(lines.map((line) => line.product_name ?? line.requested_description)),
          })
        }
        onConfirm={() => {
          if (confirmingSuggested) void handleConfirmSuggested(confirmingSuggested);
        }}
        labels={{
          confirm: t('detail.items.confirmSuggested.confirm'),
          pending: t('detail.items.confirmSuggested.pending'),
          cancel: tCommon('actions.cancel'),
        }}
      />

      <ConfirmDialog
        open={pendingRecommendationDelete !== null}
        onOpenChange={(open) =>
          !open && !updatingAlternativeId && setPendingRecommendationDelete(null)
        }
        entity={pendingRecommendationDelete}
        pending={updatingAlternativeId !== null}
        title={t('detail.items.alternatives.deleteConfirm.title')}
        description={(target) =>
          t('detail.items.alternatives.deleteConfirm.description', { name: target.name })
        }
        onConfirm={() => void handleDeleteRecommendation()}
        labels={{
          confirm: t('detail.items.alternatives.deleteConfirm.confirm'),
          pending: t('detail.items.alternatives.deleteConfirm.pending'),
          cancel: tCommon('actions.cancel'),
        }}
      />

      <ConfirmDialog
        open={catalogRecommendationConfirmation !== null}
        onOpenChange={(open) =>
          !open && !updatingRecommendation && setCatalogRecommendationConfirmation(null)
        }
        entity={catalogRecommendationConfirmation}
        pending={updatingRecommendation !== null}
        tone="default"
        title={t('detail.items.alternatives.catalogConfirmation.title')}
        description={(selection) =>
          t('detail.items.alternatives.catalogConfirmation.description', {
            name: selection.product.name,
            type: t(`detail.items.recommendationType.${selection.type}`),
          })
        }
        onConfirm={() => {
          if (!catalogRecommendationConfirmation) return;
          void saveRecommendation(
            catalogRecommendationConfirmation.item,
            catalogRecommendationConfirmation.type,
            catalogRecommendationConfirmation.product,
            true,
          );
        }}
        labels={{
          confirm: t('detail.items.alternatives.catalogConfirmation.confirm'),
          pending: t('detail.items.alternatives.catalogConfirmation.pending'),
          cancel: tCommon('actions.cancel'),
        }}
      />

      <ConfirmDialog
        open={pendingDelete !== null}
        onOpenChange={(next) => !next && setPendingDelete(null)}
        entity={pendingDelete}
        pending={deleting !== null}
        title={t('detail.items.deleteConfirm.title')}
        description={(item) =>
          t('detail.items.deleteConfirm.description', { name: item.requested_description })
        }
        onConfirm={() => {
          if (pendingDelete) void handleDelete(pendingDelete);
        }}
        labels={{
          confirm: t('detail.items.deleteConfirm.confirm'),
          pending: t('detail.items.deleteConfirm.pending'),
          cancel: tCommon('actions.cancel'),
        }}
      />
    </>
  );
}
