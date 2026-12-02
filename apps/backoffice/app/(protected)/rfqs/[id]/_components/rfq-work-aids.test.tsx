import { fireEvent, render, screen } from '@testing-library/react';
import { NextIntlClientProvider } from 'next-intl';
import { afterEach, expect, it, vi } from 'vitest';

import { useNow } from '@/hooks/use-now';
import type { QuoteItemResponse } from '@/lib/api/rfqs';
import { RFQ_READING_SLOW_MINUTES } from '@/lib/config';
import messages from '@/translations/es.json';
import { QuoteLineIssues, SlowReadingNotice } from './rfq-work-aids';

vi.mock('@/hooks/use-now', () => ({ useNow: vi.fn() }));
const copy = messages.rfqs.detail.workAids;
const createdAt = '2026-09-21T10:00:00Z';

afterEach(() => vi.restoreAllMocks());

it('offers manual entry once the wait reaches the configured threshold', () => {
  const create = vi.fn();
  const deadline = Date.parse(createdAt) + RFQ_READING_SLOW_MINUTES * 60_000;
  const view = () => (
    <NextIntlClientProvider locale="es" messages={messages}>
      <SlowReadingNotice createdAt={createdAt} onCreate={create} />
    </NextIntlClientProvider>
  );
  vi.mocked(useNow).mockReturnValue(deadline - 1);
  const { rerender } = render(view());
  expect(screen.queryByText(copy.slow.title)).toBeNull();
  vi.mocked(useNow).mockReturnValue(deadline);
  rerender(view());
  fireEvent.click(screen.getByRole('button', { name: copy.slow.manual }));
  expect(create).toHaveBeenCalledOnce();
});

it('focuses the first product chooser or quantity input matching an issue', () => {
  const items = [
    { id: 'a', match_status: 'AMBIGUOUS', quantity: '0' },
    { id: 'b', match_status: 'AMBIGUOUS', quantity: '1' },
  ] as QuoteItemResponse[];
  render(
    <NextIntlClientProvider locale="es" messages={messages}>
      <QuoteLineIssues items={items} />
      <div id="quote-line-a" tabIndex={-1}>
        <button type="button" data-line-product>
          Producto
        </button>
        <input aria-label="Cantidad" data-line-quantity />
      </div>
    </NextIntlClientProvider>,
  );
  const row = document.getElementById('quote-line-a')!;
  row.scrollIntoView = vi.fn();
  fireEvent.click(screen.getByRole('link', { name: /2 líneas ambiguas/ }));
  expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Producto' }));
  fireEvent.click(screen.getByRole('link', { name: /A 1 línea le falta la cantidad/ }));
  expect(document.activeElement).toBe(screen.getByRole('textbox', { name: 'Cantidad' }));
  expect(row.scrollIntoView).toHaveBeenCalledTimes(2);
});
