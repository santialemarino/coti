import { act, fireEvent, render } from '@testing-library/react';
import { NextIntlClientProvider } from 'next-intl';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { RfqListProvider } from '@/app/(protected)/rfqs/_components/rfq-list-context';
import {
  RfqItemsTable,
  suggestionsFor,
} from '@/app/(protected)/rfqs/[id]/_components/rfq-items-table';
import { ApiError } from '@/lib/api/errors';
import type {
  QuoteDiscountResponse,
  QuoteItemAlternativeResponse,
  QuoteItemResponse,
} from '@/lib/api/rfqs';
import messages from '@/translations/es.json';

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn(), info: vi.fn() } }));

vi.mock('@/lib/api/catalog', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/api/catalog')>()),
  searchCatalog: vi.fn().mockResolvedValue([]),
  getCatalogProduct: vi.fn().mockResolvedValue({
    id: 'p0000000-0000-4000-8000-000000000001',
    code: 'LAD-HUE-12',
    name: 'Ladrillo',
    unit: 'unidad',
    familyId: 'family',
    subgroupId: 'subgroup',
  }),
}));

vi.mock('@/lib/api/rfqs-client', () => ({
  addDiscount: vi.fn(),
  confirmSuggestedItems: vi.fn(),
  addQuoteItem: vi.fn(),
  deleteDiscount: vi.fn(),
  deleteQuoteItem: vi.fn(),
  deleteQuoteRecommendation: vi.fn(),
  fillQuoteRecommendations: vi.fn(),
  setQuoteItemRecommendation: vi.fn(),
  updateDiscount: vi.fn(),
  updateQuoteAlternativeApproval: vi.fn(),
  updateQuoteItem: vi.fn(),
}));

const { toast } = await import('sonner');
const {
  confirmSuggestedItems,
  deleteQuoteItem,
  deleteQuoteRecommendation,
  fillQuoteRecommendations,
  setQuoteItemRecommendation,
  updateDiscount,
  updateQuoteAlternativeApproval,
  updateQuoteItem,
} = await import('@/lib/api/rfqs-client');
const { searchCatalog } = await import('@/lib/api/catalog');

const copy = messages.rfqs;

const BRANCH_ID = 'b0000000-0000-4000-8000-000000000001';
const QUOTE_ID = 'q0000000-0000-4000-8000-000000000001';
const ITEM_ID = 'i0000000-0000-4000-8000-000000000001';

const PRICED_ITEM: QuoteItemResponse = {
  id: ITEM_ID,
  version_id: 'v0000000-0000-4000-8000-000000000001',
  product_id: 'p0000000-0000-4000-8000-000000000001',
  product_code: 'LAD-HUE-12',
  product_name: 'Ladrillo hueco 12x18x33',
  product_unit: 'unidad',
  requested_description: 'ladrillos huecos del 12',
  quantity: '500.00',
  unit: 'unidad',
  unit_price_snapshot: '780.00',
  min_price_snapshot: '700.00',
  subtotal: '390000.00',
  confidence_score: '0.9000',
  confidence_level: 'HIGH',
  match_status: 'MATCHED',
  alternatives: [],
  pricing_unavailable: false,
  quantity_rationale: null,
  unit_mismatch: false,
  taught_by_seller: false,
  created_at: '2026-09-07T20:45:00.000Z',
};

const ECONOMY_ALTERNATIVE: QuoteItemAlternativeResponse = {
  id: 'a0000000-0000-4000-8000-000000000001',
  product_id: 'p0000000-0000-4000-8000-000000000002',
  combo_id: null,
  type: 'PRODUCT',
  recommendation_type: 'ECONOMY',
  origin: 'CATALOG',
  rank: 1,
  confidence_score: null,
  price_snapshot: '650.00',
  approved_by_seller: false,
  chosen_by_client: false,
  code: 'LAD-HUE-08',
  canonical_name: 'Ladrillo hueco 8x18x33',
  unit: 'unidad',
};

function renderItems(
  activeBranchId: string | null = BRANCH_ID,
  quoteStatus = 'QUOTED',
  items: QuoteItemResponse[] = [PRICED_ITEM],
  onItemsChange: (items: QuoteItemResponse[]) => void = vi.fn(),
  readOnly = false,
  discounts: QuoteDiscountResponse[] = [],
  expandAlternatives = true,
  learnedItems: Record<string, number> = {},
  processing = false,
  onRefresh?: () => Promise<void>,
) {
  const view = render(
    <NextIntlClientProvider
      locale="es"
      messages={messages}
      timeZone="America/Argentina/Buenos_Aires"
    >
      <RfqListProvider
        hasQueue
        records={[]}
        activeBranchId={activeBranchId}
        userName="Admin"
        userId="u-admin"
        isAdmin={true}
      >
        <RfqItemsTable
          quoteId={QUOTE_ID}
          quoteStatus={quoteStatus}
          branchId={BRANCH_ID}
          items={items}
          discounts={discounts}
          onItemsChange={onItemsChange}
          readOnly={readOnly}
          learnedItems={learnedItems}
          processing={processing}
          onRefresh={onRefresh}
        />
      </RfqListProvider>
    </NextIntlClientProvider>,
  );
  const toggle = view.queryByRole('button', { name: copy.detail.items.alternatives.title });
  if (expandAlternatives && toggle) fireEvent.click(toggle);
  return view;
}

beforeEach(() => {
  vi.clearAllMocks();
});

describe('RfqItemsTable reading and recalculation feedback', () => {
  const recalculatingLabel = 'Recalculando el total…';

  afterEach(() => {
    vi.mocked(updateQuoteItem).mockReset();
  });

  it('keeps the original metre unit in the abbreviation title', () => {
    const view = renderItems(BRANCH_ID, 'QUOTED', [
      { ...PRICED_ITEM, quantity: '10.00', unit: 'metros' },
    ]);
    expect(view.getByDisplayValue('10,00')).not.toBeNull();
    expect(view.getByTitle('metros').textContent).toBe('m');
    expect(view.getByTitle('metros').tagName).toBe('ABBR');
  });

  it('explains that an empty received order is still being read', () => {
    const view = renderItems(BRANCH_ID, 'DRAFT', [], vi.fn(), false, [], false, {}, true);
    expect(view.getByText('Coti está leyendo el pedido')).not.toBeNull();
    expect(
      view.getByText('En unos segundos vas a ver los materiales que reconoció.'),
    ).not.toBeNull();
    expect(view.queryByText(copy.detail.items.empty)).toBeNull();
  });

  it('keeps the normal empty state for an empty quote that is not processing', () => {
    const view = renderItems(BRANCH_ID, 'DRAFT', []);
    expect(view.getByText(copy.detail.items.empty)).not.toBeNull();
    expect(view.queryByText('Coti está leyendo el pedido')).toBeNull();
  });

  it.each(['quantity', 'price'] as const)(
    'keeps feedback through the %s write and refresh',
    async (field) => {
      let finishWrite!: (item: QuoteItemResponse) => void;
      let finishRefresh!: () => void;
      vi.mocked(updateQuoteItem).mockReturnValue(
        new Promise((resolve) => {
          finishWrite = resolve;
        }),
      );
      const onRefresh = vi.fn(
        () =>
          new Promise<void>((resolve) => {
            finishRefresh = resolve;
          }),
      );
      const view = renderItems(
        BRANCH_ID,
        'QUOTED',
        [PRICED_ITEM],
        vi.fn(),
        false,
        [],
        false,
        {},
        false,
        onRefresh,
      );
      const input = view.getByDisplayValue(field === 'quantity' ? '500,00' : '780,00');
      fireEvent.change(input, { target: { value: field === 'quantity' ? '10' : '900' } });
      fireEvent.blur(input);
      expect(view.getByRole('status', { name: recalculatingLabel })).not.toBeNull();
      await act(async () => {
        finishWrite(PRICED_ITEM);
      });
      expect(onRefresh).toHaveBeenCalledOnce();
      expect(view.getByRole('status', { name: recalculatingLabel })).not.toBeNull();
      await act(async () => {
        finishRefresh();
      });
      expect(view.queryByRole('status', { name: recalculatingLabel })).toBeNull();
    },
  );

  it('clears feedback when an edit fails', async () => {
    let rejectWrite!: (error: Error) => void;
    vi.mocked(updateQuoteItem).mockReturnValue(
      new Promise((_, reject) => {
        rejectWrite = reject;
      }),
    );
    const view = renderItems();
    const input = view.getByDisplayValue('780,00');
    fireEvent.change(input, { target: { value: '900' } });
    fireEvent.blur(input);
    expect(view.getByRole('status', { name: recalculatingLabel })).not.toBeNull();
    await act(async () => {
      rejectWrite(new ApiError('QUOTE_NOT_DRAFT', 409));
    });
    expect(view.queryByRole('status', { name: recalculatingLabel })).toBeNull();
    expect(toast.error).toHaveBeenCalledWith(copy.detail.items.errors.QUOTE_NOT_DRAFT);
  });

  it('keeps feedback until both overlapping edits settle', async () => {
    const finish: Array<(item: QuoteItemResponse) => void> = [];
    vi.mocked(updateQuoteItem).mockImplementation(
      () =>
        new Promise((resolve) => {
          finish.push(resolve);
        }),
    );
    const view = renderItems();
    for (const [current, value] of [
      ['500,00', '10'],
      ['780,00', '900'],
    ]) {
      const input = view.getByDisplayValue(current!);
      fireEvent.change(input, { target: { value } });
      fireEvent.blur(input);
    }
    expect(finish).toHaveLength(2);
    await act(async () => {
      finish[0]!(PRICED_ITEM);
    });
    expect(view.getByRole('status', { name: recalculatingLabel })).not.toBeNull();
    await act(async () => {
      finish[1]!(PRICED_ITEM);
    });
    expect(view.queryByRole('status', { name: recalculatingLabel })).toBeNull();
  });
});

describe('RfqItemsTable action errors', () => {
  it('shows the quote-state message instead of a generic toast', async () => {
    vi.mocked(updateQuoteItem).mockRejectedValue(new ApiError('QUOTE_NOT_DRAFT', 409));

    const view = renderItems();
    const price = view.getByDisplayValue('780,00');

    fireEvent.change(price, { target: { value: '900' } });
    fireEvent.blur(price);

    await vi.waitFor(() =>
      expect(toast.error).toHaveBeenCalledWith(copy.detail.items.errors.QUOTE_NOT_DRAFT),
    );
  });

  it('scopes the write to the order\u2019s branch even with no branch selected in the header', async () => {
    vi.mocked(updateQuoteItem).mockResolvedValue({ ...PRICED_ITEM, unit_price_snapshot: '900.00' });

    const view = renderItems(null);
    const price = view.getByDisplayValue('780,00');

    fireEvent.change(price, { target: { value: '900' } });
    fireEvent.blur(price);

    await vi.waitFor(() =>
      expect(updateQuoteItem).toHaveBeenCalledWith(QUOTE_ID, ITEM_ID, BRANCH_ID, {
        unit_price_snapshot: '900',
      }),
    );
  });
});

describe('RfqItemsTable customer alternatives', () => {
  it('starts collapsed and lets the seller show and hide all customer options', () => {
    const view = renderItems(BRANCH_ID, 'QUOTED', [PRICED_ITEM], vi.fn(), false, [], false);
    expect(
      view.queryByRole('button', { name: copy.detail.items.alternatives.addType.PREMIUM }),
    ).toBeNull();
    const toggle = view.getByRole('button', { name: copy.detail.items.alternatives.title });
    const description = view.getByText(copy.detail.items.alternatives.description);
    expect(toggle.contains(description)).toBe(true);
    expect(toggle.getAttribute('aria-expanded')).toBe('false');
    fireEvent.click(description);
    expect(
      view.getByRole('button', { name: copy.detail.items.alternatives.addType.PREMIUM }),
    ).toBeTruthy();
    expect(toggle.getAttribute('aria-expanded')).toBe('true');
    fireEvent.click(toggle);
    expect(
      view.queryByRole('button', { name: copy.detail.items.alternatives.addType.PREMIUM }),
    ).toBeNull();
  });

  it.each(['replace', 'premium'] as const)(
    'keeps the %s picker open after a missing-price refusal and allows another choice',
    async (action) => {
      vi.mocked(searchCatalog).mockResolvedValue([
        { id: 'unpriced', code: 'NO-PRICE', name: 'Sin precio', unit: 'unidad' },
        { id: 'priced', code: 'PRICED', name: 'Con precio', unit: 'unidad' },
      ]);
      vi.mocked(setQuoteItemRecommendation)
        .mockRejectedValueOnce(new ApiError('RECOMMENDATION_PRICE_UNAVAILABLE', 422))
        .mockResolvedValueOnce({ ...ECONOMY_ALTERNATIVE, product_id: 'priced' });
      const onItemsChange = vi.fn();
      const view = renderItems(
        BRANCH_ID,
        'QUOTED',
        [{ ...PRICED_ITEM, alternatives: [ECONOMY_ALTERNATIVE] }],
        onItemsChange,
      );
      fireEvent.click(
        view.getByRole('button', {
          name:
            action === 'replace'
              ? copy.detail.items.alternatives.replace
              : copy.detail.items.alternatives.addType.PREMIUM,
        }),
      );
      fireEvent.click(await view.findByText('Sin precio'));
      await vi.waitFor(() =>
        expect(toast.error).toHaveBeenCalledWith(messages.errors.RECOMMENDATION_PRICE_UNAVAILABLE),
      );
      expect(view.queryByRole('alert')).toBeNull();
      expect(view.getByRole('dialog')).toBeTruthy();
      expect(onItemsChange).not.toHaveBeenCalled();
      fireEvent.click(view.getByText('Con precio'));
      await vi.waitFor(() => expect(onItemsChange).toHaveBeenCalled());
      expect(setQuoteItemRecommendation).toHaveBeenLastCalledWith(
        QUOTE_ID,
        ITEM_ID,
        action === 'replace' ? 'ECONOMY' : 'PREMIUM',
        BRANCH_ID,
        { product_id: 'priced', save_to_catalog: false },
      );
      await vi.waitFor(() => expect(view.queryByRole('dialog')).toBeNull());
    },
  );

  it('shows existing and manual alternatives without a search recommendations button', () => {
    const view = renderItems(BRANCH_ID, 'QUOTED', [
      { ...PRICED_ITEM, alternatives: [ECONOMY_ALTERNATIVE] },
    ]);

    expect(view.queryByRole('button', { name: 'Buscar recomendaciones' })).toBeNull();
    expect(view.queryByText(copy.detail.items.alternatives.compatibilityNotice)).toBeNull();
    expect(view.getByText(ECONOMY_ALTERNATIVE.canonical_name!)).toBeTruthy();
    expect(view.getByRole('button', { name: copy.detail.items.alternatives.include })).toBeTruthy();
    expect(view.getByRole('button', { name: copy.detail.items.alternatives.replace })).toBeTruthy();
    expect(view.getByRole('button', { name: copy.detail.items.alternatives.delete })).toBeTruthy();
    expect(
      view.getByRole('button', { name: copy.detail.items.alternatives.addType.PREMIUM }),
    ).toBeTruthy();
  });

  it('fills the empty slots from the catalog and keeps what is already there', async () => {
    const onItemsChange = vi.fn();
    const premium: QuoteItemAlternativeResponse = {
      ...ECONOMY_ALTERNATIVE,
      id: 'a0000000-0000-4000-8000-000000000002',
      recommendation_type: 'PREMIUM',
      price_snapshot: '900.00',
      canonical_name: 'Ladrillo hueco 18x18x33',
    };
    vi.mocked(fillQuoteRecommendations).mockResolvedValue([
      { itemId: ITEM_ID, alternative: premium },
    ]);
    const view = renderItems(
      BRANCH_ID,
      'QUOTED',
      [{ ...PRICED_ITEM, alternatives: [ECONOMY_ALTERNATIVE] }],
      onItemsChange,
    );

    fireEvent.click(view.getByRole('button', { name: copy.detail.items.alternatives.fill.action }));

    await vi.waitFor(() => expect(onItemsChange).toHaveBeenCalled());
    expect(fillQuoteRecommendations).toHaveBeenCalledWith(QUOTE_ID, BRANCH_ID);
    expect(onItemsChange.mock.calls[0]?.[0][0].alternatives).toEqual([
      ECONOMY_ALTERNATIVE,
      premium,
    ]);
    expect(toast.success).toHaveBeenCalled();
  });

  it('locks the per-option actions while a fill is running', async () => {
    let finish: (value: never[]) => void = () => {};
    vi.mocked(fillQuoteRecommendations).mockReturnValue(
      new Promise((resolve) => {
        finish = resolve;
      }),
    );
    const view = renderItems(BRANCH_ID, 'QUOTED', [
      { ...PRICED_ITEM, alternatives: [ECONOMY_ALTERNATIVE] },
    ]);

    fireEvent.click(view.getByRole('button', { name: copy.detail.items.alternatives.fill.action }));

    const include = view.getByRole('button', { name: copy.detail.items.alternatives.include });
    await vi.waitFor(() => expect((include as HTMLButtonElement).disabled).toBe(true));
    finish([]);
    await vi.waitFor(() => expect((include as HTMLButtonElement).disabled).toBe(false));
  });

  it('replaces an option the fill promoted instead of listing it twice', async () => {
    const onItemsChange = vi.fn();
    const candidate: QuoteItemAlternativeResponse = {
      ...ECONOMY_ALTERNATIVE,
      id: 'a0000000-0000-4000-8000-000000000009',
      recommendation_type: null,
      origin: 'AI',
    };
    const promoted = { ...candidate, recommendation_type: 'ECONOMY' as const };
    vi.mocked(fillQuoteRecommendations).mockResolvedValue([
      { itemId: ITEM_ID, alternative: promoted },
    ]);
    const view = renderItems(
      BRANCH_ID,
      'QUOTED',
      [{ ...PRICED_ITEM, alternatives: [candidate] }],
      onItemsChange,
    );

    fireEvent.click(view.getByRole('button', { name: copy.detail.items.alternatives.fill.action }));

    await vi.waitFor(() => expect(onItemsChange).toHaveBeenCalled());
    expect(onItemsChange.mock.calls[0]?.[0][0].alternatives).toEqual([promoted]);
  });

  it('says so when the catalog has nothing to add', async () => {
    const onItemsChange = vi.fn();
    vi.mocked(fillQuoteRecommendations).mockResolvedValue([]);
    const view = renderItems(BRANCH_ID, 'QUOTED', [PRICED_ITEM], onItemsChange);

    fireEvent.click(view.getByRole('button', { name: copy.detail.items.alternatives.fill.action }));

    await vi.waitFor(() =>
      expect(toast.info).toHaveBeenCalledWith(copy.detail.items.alternatives.fill.nothing),
    );
    expect(onItemsChange).not.toHaveBeenCalled();
  });

  it('offers no fill once every slot is taken', () => {
    const view = renderItems(BRANCH_ID, 'QUOTED', [
      {
        ...PRICED_ITEM,
        alternatives: [
          ECONOMY_ALTERNATIVE,
          { ...ECONOMY_ALTERNATIVE, id: 'a-premium', recommendation_type: 'PREMIUM' },
        ],
      },
    ]);
    expect(
      view.queryByRole('button', { name: copy.detail.items.alternatives.fill.action }),
    ).toBeNull();
  });

  it.each(['780.00', '800.00', null])(
    'keeps an invalid or unpriced economy option visible but prevents inclusion (%s)',
    (price) => {
      const view = renderItems(BRANCH_ID, 'QUOTED', [
        { ...PRICED_ITEM, alternatives: [{ ...ECONOMY_ALTERNATIVE, price_snapshot: price }] },
      ]);

      expect(view.getByText(copy.detail.items.alternatives.invalidPrice)).toBeTruthy();
      expect(
        (
          view.getByRole('button', {
            name: copy.detail.items.alternatives.include,
          }) as HTMLButtonElement
        ).disabled,
      ).toBe(true);
      expect(
        view.getByRole('button', { name: copy.detail.items.alternatives.replace }),
      ).toBeTruthy();
      expect(
        view.getByRole('button', { name: copy.detail.items.alternatives.delete }),
      ).toBeTruthy();
    },
  );

  it('lets the seller uninclude a previously approved option whose price is now invalid', () => {
    const view = renderItems(BRANCH_ID, 'QUOTED', [
      {
        ...PRICED_ITEM,
        alternatives: [
          { ...ECONOMY_ALTERNATIVE, price_snapshot: '800.00', approved_by_seller: true },
        ],
      },
    ]);

    expect(view.getByText(copy.detail.items.alternatives.invalidPrice)).toBeTruthy();
    expect(
      (
        view.getByRole('button', {
          name: copy.detail.items.alternatives.remove,
        }) as HTMLButtonElement
      ).disabled,
    ).toBe(false);
  });

  it('removes a recommendation only after confirmation', async () => {
    vi.mocked(deleteQuoteRecommendation).mockResolvedValue(undefined);
    const onItemsChange = vi.fn();
    const view = renderItems(
      BRANCH_ID,
      'QUOTED',
      [{ ...PRICED_ITEM, alternatives: [ECONOMY_ALTERNATIVE] }],
      onItemsChange,
    );
    fireEvent.click(view.getByRole('button', { name: copy.detail.items.alternatives.delete }));
    expect(deleteQuoteRecommendation).not.toHaveBeenCalled();
    fireEvent.click(
      view.getByRole('button', { name: copy.detail.items.alternatives.deleteConfirm.confirm }),
    );
    await vi.waitFor(() =>
      expect(deleteQuoteRecommendation).toHaveBeenCalledWith(
        QUOTE_ID,
        ITEM_ID,
        ECONOMY_ALTERNATIVE.id,
        BRANCH_ID,
      ),
    );
    expect(onItemsChange.mock.calls[0]?.[0]?.[0]?.alternatives).toEqual([]);
  });
  it('lets the seller include an economical alternative in the customer quote', async () => {
    const onItemsChange = vi.fn();
    vi.mocked(updateQuoteAlternativeApproval).mockResolvedValue({
      ...ECONOMY_ALTERNATIVE,
      approved_by_seller: true,
    });
    const view = renderItems(
      BRANCH_ID,
      'QUOTED',
      [{ ...PRICED_ITEM, alternatives: [ECONOMY_ALTERNATIVE] }],
      onItemsChange,
    );

    expect(view.getByText(copy.detail.items.alternatives.title)).toBeTruthy();
    expect(view.getByText(copy.detail.items.recommendationType.ECONOMY)).toBeTruthy();
    expect(
      view.queryByRole('button', { name: copy.detail.items.alternatives.addType.ECONOMY }),
    ).toBeNull();
    expect(
      view.getByRole('button', { name: copy.detail.items.alternatives.addType.PREMIUM }),
    ).toBeTruthy();

    fireEvent.click(view.getByRole('button', { name: copy.detail.items.alternatives.include }));

    await vi.waitFor(() =>
      expect(updateQuoteAlternativeApproval).toHaveBeenCalledWith(
        QUOTE_ID,
        ITEM_ID,
        ECONOMY_ALTERNATIVE.id,
        BRANCH_ID,
        true,
      ),
    );
    const [updatedItems] = onItemsChange.mock.calls[0] ?? [];
    expect(updatedItems?.[0]?.alternatives[0]?.approved_by_seller).toBe(true);
  });

  it('hides customer alternatives once the quote has been sent', () => {
    const view = renderItems(BRANCH_ID, 'SENT', [
      { ...PRICED_ITEM, alternatives: [ECONOMY_ALTERNATIVE] },
    ]);

    expect(view.queryByText(copy.detail.items.alternatives.title)).toBeNull();
  });

  it('lets the seller replace an existing alternative for the quote', async () => {
    vi.mocked(searchCatalog).mockResolvedValue([
      { id: 'replacement', code: 'NEW', name: 'Reemplazo', unit: 'unidad' },
    ]);
    vi.mocked(setQuoteItemRecommendation).mockResolvedValue({
      ...ECONOMY_ALTERNATIVE,
      id: 'replacement-alternative',
      product_id: 'replacement',
      canonical_name: 'Reemplazo',
    });
    const onItemsChange = vi.fn();
    const view = renderItems(
      BRANCH_ID,
      'QUOTED',
      [{ ...PRICED_ITEM, alternatives: [ECONOMY_ALTERNATIVE] }],
      onItemsChange,
    );

    fireEvent.click(view.getByRole('button', { name: copy.detail.items.alternatives.replace }));
    fireEvent.click(await view.findByText('Reemplazo'));
    await vi.waitFor(() =>
      expect(setQuoteItemRecommendation).toHaveBeenCalledWith(
        QUOTE_ID,
        ITEM_ID,
        'ECONOMY',
        BRANCH_ID,
        { product_id: 'replacement', save_to_catalog: false },
      ),
    );
    const [updatedItems] = onItemsChange.mock.calls[0] ?? [];
    expect(updatedItems?.[0]?.alternatives).toHaveLength(1);
    expect(updatedItems?.[0]?.alternatives[0]?.product_id).toBe('replacement');
  });

  it('lets the seller define an economical option just for this quotation', async () => {
    vi.mocked(searchCatalog).mockResolvedValue([
      {
        id: 'p0000000-0000-4000-8000-000000000007',
        code: 'LAD-ECO-10',
        name: 'Ladrillo económico',
        unit: 'unidad',
      },
    ]);
    vi.mocked(setQuoteItemRecommendation).mockResolvedValue({
      ...ECONOMY_ALTERNATIVE,
      id: 'a0000000-0000-4000-8000-000000000007',
      product_id: 'p0000000-0000-4000-8000-000000000007',
      canonical_name: 'Ladrillo económico',
    });
    const onItemsChange = vi.fn();
    const view = renderItems(BRANCH_ID, 'QUOTED', [PRICED_ITEM], onItemsChange);

    fireEvent.click(
      view.getByRole('button', { name: copy.detail.items.alternatives.addType.ECONOMY }),
    );
    expect(
      await view.findByRole('checkbox', {
        name: copy.detail.items.alternatives.saveToCatalog,
      }),
    ).toBeTruthy();
    const candidate = await view.findByText('Ladrillo económico');
    fireEvent.click(candidate);

    await vi.waitFor(() =>
      expect(setQuoteItemRecommendation).toHaveBeenCalledWith(
        QUOTE_ID,
        ITEM_ID,
        'ECONOMY',
        BRANCH_ID,
        { product_id: 'p0000000-0000-4000-8000-000000000007', save_to_catalog: false },
      ),
    );
    const [updatedItems] = onItemsChange.mock.calls[0] ?? [];
    expect(updatedItems?.[0]?.alternatives[0]?.canonical_name).toBe('Ladrillo económico');
  });
  it('saves a newly defined alternative to the catalog after confirmation', async () => {
    vi.mocked(searchCatalog).mockResolvedValue([
      {
        id: 'p0000000-0000-4000-8000-000000000008',
        code: 'LAD-PRE-10',
        name: 'Ladrillo premium',
        unit: 'unidad',
      },
    ]);
    vi.mocked(setQuoteItemRecommendation).mockResolvedValue({
      ...ECONOMY_ALTERNATIVE,
      id: 'a0000000-0000-4000-8000-000000000008',
      product_id: 'p0000000-0000-4000-8000-000000000008',
      recommendation_type: 'PREMIUM',
      canonical_name: 'Ladrillo premium',
    });
    const view = renderItems();

    fireEvent.click(
      view.getByRole('button', { name: copy.detail.items.alternatives.addType.PREMIUM }),
    );
    const saveToCatalog = await view.findByRole('checkbox', {
      name: copy.detail.items.alternatives.saveToCatalog,
    });
    fireEvent.click(saveToCatalog);
    fireEvent.click(await view.findByText('Ladrillo premium'));

    expect(setQuoteItemRecommendation).not.toHaveBeenCalled();
    fireEvent.click(
      await view.findByRole('button', {
        name: copy.detail.items.alternatives.catalogConfirmation.confirm,
      }),
    );

    await vi.waitFor(() =>
      expect(setQuoteItemRecommendation).toHaveBeenCalledWith(
        QUOTE_ID,
        ITEM_ID,
        'PREMIUM',
        BRANCH_ID,
        { product_id: 'p0000000-0000-4000-8000-000000000008', save_to_catalog: true },
      ),
    );
  });
});

describe('RfqItemsTable read-only', () => {
  // An archived quote keeps its figures on screen and offers none of the edits its status would.
  it('shows the prices of an archived QUOTED quote without an input, a delete or a discount', () => {
    const view = renderItems(BRANCH_ID, 'QUOTED', [PRICED_ITEM], vi.fn(), true);

    expect(view.container.textContent).toContain('390.000,00');
    expect(view.queryByDisplayValue('780,00')).toBeNull();
    expect(view.queryAllByRole('textbox')).toHaveLength(0);
  });

  it('offers no product edit on an archived draft', () => {
    const view = renderItems(BRANCH_ID, 'DRAFT', [PRICED_ITEM], vi.fn(), true);

    expect(view.queryAllByRole('textbox')).toHaveLength(0);
    expect(view.queryAllByRole('button')).toHaveLength(0);
  });
});

describe('RfqItemsTable price input', () => {
  it('shows the change-request draft price without allowing a price edit', () => {
    const view = renderItems(BRANCH_ID, 'CHANGE_REQUESTED');

    expect(
      view.getByRole('columnheader', { name: copy.detail.items.columns.unitPrice }),
    ).toBeTruthy();
    expect(view.container.textContent).toContain('780,00');
    expect(view.container.textContent).toContain('390.000,00');
    expect(view.queryByDisplayValue('780,00')).toBeNull();
  });

  it('groups thousands as the seller types, without them typing a single separator', async () => {
    const view = renderItems();
    const price = view.getByDisplayValue('780,00');

    fireEvent.change(price, { target: { value: '1' } });
    expect((price as HTMLInputElement).value).toBe('1');
    fireEvent.change(price, { target: { value: '1324' } });
    expect((price as HTMLInputElement).value).toBe('1.324');
    fireEvent.change(price, { target: { value: '132467' } });
    expect((price as HTMLInputElement).value).toBe('132.467');
    fireEvent.change(price, { target: { value: '132467,8' } });
    expect((price as HTMLInputElement).value).toBe('132.467,8');
  });

  it('shows an implicit currency sign and sends an Argentine-formatted value as a decimal', async () => {
    vi.mocked(updateQuoteItem).mockResolvedValue({
      ...PRICED_ITEM,
      unit_price_snapshot: '132467.89',
    });

    const view = renderItems();
    const price = view.getByDisplayValue('780,00');
    expect(price.closest('[data-slot=input-container]')?.textContent).toContain('$');

    fireEvent.change(price, { target: { value: '132.467,89' } });
    fireEvent.blur(price);

    await vi.waitFor(() =>
      expect(updateQuoteItem).toHaveBeenCalledWith(QUOTE_ID, ITEM_ID, BRANCH_ID, {
        unit_price_snapshot: '132467.89',
      }),
    );
  });

  /*
   * Removing a line cannot be undone by the screen — re-adding the product mints a new line and
   * re-prices it — so the trash asks first and only the confirmation writes.
   */
  it('asks before removing a line, and writes only once confirmed', async () => {
    vi.mocked(deleteQuoteItem).mockResolvedValue(undefined);
    const view = renderItems();

    fireEvent.click(view.getByRole('button', { name: copy.detail.items.delete }));

    expect(deleteQuoteItem).not.toHaveBeenCalled();
    const dialog = await vi.waitFor(() => view.getByRole('dialog'));
    expect(dialog.textContent).toContain(PRICED_ITEM.requested_description);

    fireEvent.click(view.getByRole('button', { name: copy.detail.items.deleteConfirm.confirm }));

    await vi.waitFor(() =>
      expect(deleteQuoteItem).toHaveBeenCalledWith(QUOTE_ID, ITEM_ID, BRANCH_ID),
    );
  });
});

describe('RfqItemsTable confidence', () => {
  // The badge renders the API's level, so a score the old cut-offs read as medium shows whatever
  // the backend's calibration decided it is.
  it.each([
    ['HIGH', '0.7500', 'MATCHED', copy.detail.confidence.high],
    ['MEDIUM', '0.9900', 'AMBIGUOUS', copy.detail.confidence.medium],
    ['LOW', '0.5400', 'NO_MATCH', copy.detail.confidence.low],
  ] as const)('shows %s from the API rather than from the score', (level, score, status, label) => {
    const view = renderItems(BRANCH_ID, 'DRAFT', [
      { ...PRICED_ITEM, confidence_level: level, confidence_score: score, match_status: status },
    ]);

    expect(view.getByText(label)).toBeTruthy();
  });

  it('marks a line the seller chose the product for as manual', () => {
    const view = renderItems(BRANCH_ID, 'DRAFT', [
      { ...PRICED_ITEM, confidence_level: null, confidence_score: null, match_status: 'MATCHED' },
    ]);

    expect(view.getByText(copy.detail.confidence.manual)).toBeTruthy();
  });

  it('says there is no data for a line matching never scored', () => {
    const view = renderItems(BRANCH_ID, 'DRAFT', [
      { ...PRICED_ITEM, confidence_level: null, confidence_score: null, match_status: 'NO_MATCH' },
    ]);

    expect(view.getByText(copy.detail.confidence.none)).toBeTruthy();
  });
});

describe('RfqItemsTable choosing a product for a flagged line', () => {
  it('lets an unmatched line pick from the candidates matching offered for it', async () => {
    const unmatched: QuoteItemResponse = {
      ...PRICED_ITEM,
      product_id: null,
      product_code: null,
      product_name: null,
      product_unit: null,
      unit_price_snapshot: null,
      min_price_snapshot: null,
      subtotal: null,
      confidence_score: '0.4200',
      confidence_level: 'LOW',
      match_status: 'NO_MATCH',
      alternatives: [
        {
          id: 'a0000000-0000-4000-8000-000000000001',
          product_id: 'p0000000-0000-4000-8000-000000000009',
          combo_id: null,
          type: 'PRODUCT',
          recommendation_type: null,
          origin: 'AI',
          rank: 1,
          confidence_score: '0.4200',
          price_snapshot: null,
          approved_by_seller: false,
          chosen_by_client: false,
          code: 'LAD-HUE-18',
          canonical_name: 'Ladrillo hueco 18x18x33',
          unit: 'unidad',
        },
      ],
    };
    const view = renderItems(BRANCH_ID, 'DRAFT', [unmatched]);

    fireEvent.click(
      view.getByRole('button', { name: new RegExp(copy.detail.items.chooseProduct) }),
    );

    expect(await view.findByText('Ladrillo hueco 18x18x33')).toBeTruthy();
    expect(view.getByText(copy.detail.items.suggested)).toBeTruthy();
    // A line with no product has nothing to replace yet.
    expect(view.getByRole('heading', { name: copy.detail.items.chooseProduct })).toBeTruthy();
  });

  const CANDIDATE = {
    id: 'a0000000-0000-4000-8000-000000000002',
    product_id: 'p0000000-0000-4000-8000-000000000008',
    combo_id: null,
    type: 'PRODUCT',
    recommendation_type: null,
    origin: 'AI',
    rank: 1,
    confidence_score: '0.6100',
    price_snapshot: null,
    approved_by_seller: false,
    chosen_by_client: false,
    code: 'LAD-HUE-08',
    canonical_name: 'Ladrillo hueco 8x18x33',
    unit: 'unidad',
  };
  const AMBIGUOUS: QuoteItemResponse = {
    ...PRICED_ITEM,
    match_status: 'AMBIGUOUS',
    confidence_level: 'MEDIUM',
    alternatives: [CANDIDATE],
  };

  it('offers a flagged line the product it carries first, so confirming it is one click', async () => {
    const view = renderItems(BRANCH_ID, 'DRAFT', [AMBIGUOUS]);

    fireEvent.click(view.getByRole('button', { name: new RegExp(PRICED_ITEM.product_name ?? '') }));

    const rows = await view.findAllByRole('button', { name: new RegExp(copy.detail.items.select) });
    expect(rows[0]?.textContent).toContain(PRICED_ITEM.product_name);
    expect(rows[1]?.textContent).toContain(CANDIDATE.canonical_name);
  });

  it('lets an unmatched line of a revised quote choose its product too', () => {
    const view = renderItems(BRANCH_ID, 'CHANGE_REQUESTED', [
      {
        ...AMBIGUOUS,
        product_id: null,
        product_code: null,
        product_name: null,
        match_status: 'NO_MATCH',
      },
    ]);

    expect(view.getByText(copy.detail.items.matchStatus.NO_MATCH)).toBeTruthy();
    expect(
      view.getByRole('button', { name: new RegExp(copy.detail.items.chooseProduct) }),
    ).toBeTruthy();
  });

  it('keeps what matching offered for a line after the seller changes its product', async () => {
    vi.mocked(updateQuoteItem).mockResolvedValue({
      ...AMBIGUOUS,
      product_id: CANDIDATE.product_id,
      match_status: 'MATCHED',
      alternatives: [],
    });
    const onItemsChange = vi.fn();
    const view = renderItems(BRANCH_ID, 'DRAFT', [AMBIGUOUS], onItemsChange);

    fireEvent.click(view.getByRole('button', { name: new RegExp(PRICED_ITEM.product_name ?? '') }));
    fireEvent.click(await view.findByText(CANDIDATE.canonical_name));

    await vi.waitFor(() => expect(onItemsChange).toHaveBeenCalled());
    const [changed] = onItemsChange.mock.calls[0]?.[0] ?? [];
    expect(changed?.alternatives).toEqual([CANDIDATE]);
  });
});

describe('RfqItemsTable quantity', () => {
  it.each(['', '0'])(
    'preserves a missing quantity when an invalid edit is blurred (%s)',
    (value) => {
      const view = renderItems(BRANCH_ID, 'DRAFT', [{ ...PRICED_ITEM, quantity: '0.00' }]);
      const input = view.getByRole('textbox', { name: copy.detail.items.columns.quantity });
      fireEvent.change(input, { target: { value } });
      fireEvent.blur(input);
      expect(updateQuoteItem).not.toHaveBeenCalled();
      expect(view.getByText(copy.detail.items.quantityMissing)).toBeTruthy();
      expect(input.getAttribute('aria-invalid')).toBe('true');
    },
  );

  it('marks a missing quantity with the extractor explanation and an invalid field', () => {
    const reason = 'The request names the presentation but does not specify how many bags.';
    const view = renderItems(BRANCH_ID, 'DRAFT', [
      { ...PRICED_ITEM, quantity: '0.00', quantity_rationale: reason },
    ]);
    expect(view.getByText(copy.detail.items.quantityMissing).title).toBe(reason);
    expect(view.getByText(reason)).toBeTruthy();
    expect(
      view
        .getByRole('textbox', { name: copy.detail.items.columns.quantity })
        .getAttribute('aria-invalid'),
    ).toBe('true');
  });

  it('removes the missing-quantity warning after a corrected line is saved', async () => {
    const item = { ...PRICED_ITEM, quantity: '0.00' };
    const corrected = { ...item, quantity: '2.00' };
    vi.mocked(updateQuoteItem).mockResolvedValue(corrected);
    const onItemsChange = vi.fn();
    const view = renderItems(BRANCH_ID, 'DRAFT', [item], onItemsChange);
    const input = view.getByRole('textbox', { name: copy.detail.items.columns.quantity });
    fireEvent.change(input, { target: { value: '2' } });
    fireEvent.blur(input);
    await vi.waitFor(() => expect(onItemsChange).toHaveBeenCalledWith([corrected]));
    view.unmount();
    const savedView = renderItems(BRANCH_ID, 'DRAFT', [corrected]);
    expect(savedView.queryByText(copy.detail.items.quantityMissing)).toBeNull();
    expect(
      savedView
        .getByRole('textbox', { name: copy.detail.items.columns.quantity })
        .getAttribute('aria-invalid'),
    ).toBe('false');
  });

  it('keeps products and quantities editable on an approved quote', async () => {
    vi.mocked(updateQuoteItem).mockResolvedValue({ ...PRICED_ITEM, quantity: '12.50' });
    const view = renderItems(BRANCH_ID, 'QUOTED');
    expect(view.getByRole('button', { name: copy.detail.items.add })).toBeTruthy();
    const input = view.getByRole('textbox', { name: copy.detail.items.columns.quantity });
    fireEvent.change(input, { target: { value: '12,50' } });
    fireEvent.blur(input);
    await vi.waitFor(() =>
      expect(updateQuoteItem).toHaveBeenCalledWith(QUOTE_ID, ITEM_ID, BRANCH_ID, {
        quantity: '12.5',
      }),
    );
  });
  // One figure in one cell: a separate unit column opens a gap that changes width every row.
  it('reads the quantity and its unit together, under one heading', () => {
    const view = renderItems(BRANCH_ID, 'SENT');

    const quantity = view.getAllByRole('cell').find((cell) => cell.textContent?.startsWith('500'));
    expect(quantity?.textContent).toBe('500,00 u.');
    expect(quantity?.querySelector('abbr')?.title).toBe('unidad');
    expect(view.queryByRole('columnheader', { name: 'Unidad' })).toBeNull();
  });

  it('carries the abbreviated unit on the input, with the original as its title', () => {
    const view = renderItems(BRANCH_ID, 'DRAFT');

    const input = view.getByRole('textbox', { name: copy.detail.items.columns.quantity });
    const container = input.closest('[data-slot=input-container], div');
    expect(container?.textContent).toContain('u.');
    expect(container?.querySelector('abbr')?.title).toBe('unidad');
  });

  it('sizes the quantity column to its longest figure', () => {
    const view = renderItems(BRANCH_ID, 'DRAFT');

    const input = view.getByRole('textbox', { name: copy.detail.items.columns.quantity });
    const field = input.closest('[data-slot=input-container]');
    expect(field?.querySelector('[data-slot=input-sizer]')?.textContent).toBe(
      (input as HTMLInputElement).value,
    );
    fireEvent.change(input, { target: { value: '123.456.789.012,50' } });
    expect(field?.querySelector('[data-slot=input-sizer]')?.textContent).toBe('123.456.789.012,50');
  });

  it.each([false, true])(
    'shows a rationale control only on a line with a rationale (read only: %s)',
    (readOnly) => {
      const view = renderItems(
        BRANCH_ID,
        'DRAFT',
        [
          { ...PRICED_ITEM, id: 'with-rationale', quantity_rationale: 'Explicit quantity.' },
          { ...PRICED_ITEM, id: 'without-rationale', quantity_rationale: null },
        ],
        vi.fn(),
        readOnly,
      );
      expect(view.getAllByRole('button', { name: /Explicit quantity/ })).toHaveLength(1);
    },
  );
});

describe('RfqItemsTable layout', () => {
  // A quote's lines are where amounts are compared row by row, so its figures line up on the right.
  it('right-aligns its figures, unlike a list', () => {
    const view = renderItems();

    expect(view.getByRole('table').dataset.figures).toBe('end');
  });
});

describe('RfqItemsTable unresolved lines on a priced quote', () => {
  const ambiguous: QuoteItemResponse = {
    ...PRICED_ITEM,
    match_status: 'AMBIGUOUS',
    confidence_level: 'MEDIUM',
  };

  it('confirms the product the line carries, without searching for it', async () => {
    vi.mocked(updateQuoteItem).mockResolvedValue({ ...ambiguous, match_status: 'MATCHED' });
    const view = renderItems(BRANCH_ID, 'QUOTED', [ambiguous]);

    fireEvent.click(view.getByRole('button', { name: copy.detail.items.confirmMatch }));

    await vi.waitFor(() =>
      expect(updateQuoteItem).toHaveBeenCalledWith(QUOTE_ID, ITEM_ID, BRANCH_ID, {
        confirm_match: true,
      }),
    );
  });

  it('offers no confirm on a line already settled', () => {
    const view = renderItems(BRANCH_ID, 'QUOTED');

    expect(view.queryByRole('button', { name: copy.detail.items.confirmMatch })).toBeNull();
  });

  it('lets an unmatched line of a priced quote choose its product', () => {
    const unmatched: QuoteItemResponse = {
      ...PRICED_ITEM,
      product_id: null,
      product_code: null,
      product_name: null,
      match_status: 'NO_MATCH',
      unit_price_snapshot: null,
      subtotal: null,
    };
    const view = renderItems(BRANCH_ID, 'QUOTED', [unmatched]);

    expect(view.getByRole('button', { name: copy.detail.items.chooseProduct })).toBeTruthy();
  });
});

describe('RfqItemsTable discount actions', () => {
  const promotion: QuoteDiscountResponse = {
    id: 'd0000000-0000-4000-8000-000000000001',
    quote_version_id: PRICED_ITEM.version_id,
    promotion_id: 'e0000000-0000-4000-8000-000000000001',
    promotion_name: 'Compra grande',
    condition_type: 'ON_TOTAL',
    scope: 'TOTAL',
    origin: 'AUTOMATIC',
    amount: '19500.00',
    action_type: 'PERCENTAGE',
    action_value: '5.00',
    description: null,
    suppressed_by_seller: false,
    item_ids: [],
    created_at: '2026-09-07T20:45:00.000Z',
  };

  // A labelled row action, in the same place as a line's own, never a bare dash beside the amount.
  it('offers a named suppress action and sends the toggle', async () => {
    vi.mocked(updateDiscount).mockResolvedValue({ ...promotion, suppressed_by_seller: true });
    const view = renderItems(BRANCH_ID, 'QUOTED', [PRICED_ITEM], vi.fn(), false, [promotion]);

    fireEvent.click(view.getByRole('button', { name: copy.detail.items.discounts.suppress }));

    await vi.waitFor(() =>
      expect(updateDiscount).toHaveBeenCalledWith(QUOTE_ID, promotion.id, BRANCH_ID, {
        suppressed_by_seller: true,
      }),
    );
  });

  it('marks a suppressed promotion and offers to restore it', () => {
    const view = renderItems(BRANCH_ID, 'QUOTED', [PRICED_ITEM], vi.fn(), false, [
      { ...promotion, suppressed_by_seller: true },
    ]);

    expect(view.getByText(copy.detail.items.discounts.suppressed)).toBeTruthy();
    expect(view.getByRole('button', { name: copy.detail.items.discounts.restore })).toBeTruthy();
  });
});

describe('RfqItemsTable unit mismatch', () => {
  it('tells the seller the line was asked for in a unit its product is not sold in', () => {
    const view = renderItems(BRANCH_ID, 'GENERATED', [
      { ...PRICED_ITEM, unit: 'bolsa', product_unit: 'm3', unit_mismatch: true },
    ]);
    expect(view.getByText('Pedido en bolsa · se vende por m3')).toBeTruthy();
  });

  it('says why a line a seller already taught was decided', () => {
    const view = renderItems(BRANCH_ID, 'GENERATED', [{ ...PRICED_ITEM, taught_by_seller: true }]);
    expect(view.getByText('Elegido por una corrección de un vendedor')).toBeTruthy();
  });

  it('credits a line worded as a learned synonym to the corrections that taught it', () => {
    const view = renderItems(BRANCH_ID, 'GENERATED', [PRICED_ITEM], vi.fn(), false, [], true, {
      [PRICED_ITEM.id]: 4,
    });
    expect(view.getByText('Aprendido de 4 correcciones')).toBeTruthy();
  });

  it('says nothing when the units agree', () => {
    const view = renderItems();
    expect(view.queryByText(/se vende por/)).toBeNull();
    expect(view.queryByText(/corrección de un vendedor/)).toBeNull();
    expect(view.queryByText(/Aprendido de/)).toBeNull();
  });
});

describe('workspace hints', () => {
  const SUGGESTED: QuoteItemResponse = {
    ...PRICED_ITEM,
    id: 'i0000000-0000-4000-8000-000000000002',
    match_status: 'AMBIGUOUS',
    product_name: 'Cemento Avellaneda',
    requested_description: 'cemento',
    quantity_rationale: 'Pidió 2 pallets de 40 bolsas',
  };
  const UNPROPOSED: QuoteItemResponse = {
    ...PRICED_ITEM,
    id: 'i0000000-0000-4000-8000-000000000003',
    match_status: 'AMBIGUOUS',
    product_id: null,
    product_name: null,
  };

  it('lists the suggested lines first and settles them in one step', async () => {
    vi.mocked(confirmSuggestedItems).mockResolvedValue([SUGGESTED.id]);
    const view = renderItems(BRANCH_ID, 'CHANGE_REQUESTED', [PRICED_ITEM, SUGGESTED, UNPROPOSED]);

    fireEvent.click(view.getByRole('button', { name: 'Confirmar sugeridos (1)' }));
    expect(
      await view.findByText(/Se confirma 1 línea con el producto propuesto: Cemento Avellaneda/),
    ).toBeTruthy();
    fireEvent.click(view.getByRole('button', { name: 'Confirmar' }));

    await vi.waitFor(() =>
      expect(confirmSuggestedItems).toHaveBeenCalledWith(QUOTE_ID, [SUGGESTED.id], BRANCH_ID),
    );
  });

  // Approving a draft confirms its suggested lines, so the draft offers no separate step.
  it('leaves a draft without «Confirmar sugeridos»', () => {
    const view = renderItems(BRANCH_ID, 'DRAFT', [PRICED_ITEM, SUGGESTED]);

    expect(view.queryByRole('button', { name: /Confirmar sugeridos/ })).toBeNull();
  });

  it('explains a quantity the AI worked out', () => {
    const view = renderItems(BRANCH_ID, 'DRAFT', [SUGGESTED]);

    expect(
      view.getByRole('button', { name: 'Por qué esta cantidad: Pidió 2 pallets de 40 bolsas' }),
    ).toBeTruthy();
  });

  it('marks and puts first what the client bought before', () => {
    const item: QuoteItemResponse = {
      ...SUGGESTED,
      alternatives: [ECONOMY_ALTERNATIVE],
    };

    const suggestions = suggestionsFor(item, new Set([ECONOMY_ALTERNATIVE.product_id as string]));

    expect(suggestions.map((product) => [product.id, product.boughtBefore])).toEqual([
      [ECONOMY_ALTERNATIVE.product_id, true],
      [SUGGESTED.product_id, false],
    ]);
  });
});
