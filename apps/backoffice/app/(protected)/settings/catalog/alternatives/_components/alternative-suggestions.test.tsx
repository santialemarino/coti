import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { NextIntlClientProvider } from 'next-intl';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { AlternativeSuggestions } from '@/app/(protected)/settings/catalog/alternatives/_components/alternative-suggestions';
import {
  approveAlternatives,
  suggestAlternatives,
} from '@/app/(protected)/settings/catalog/alternatives/actions';
import messages from '@/translations/es.json';

vi.mock('@/app/(protected)/settings/catalog/alternatives/actions', () => ({
  approveAlternatives: vi.fn(),
  suggestAlternatives: vi.fn(),
}));
vi.mock('sonner', () => ({ toast: { success: vi.fn() } }));

const copy = messages.alternativeSuggestions;
const BRANCH = 'b0000000-0000-4000-8000-000000000001';

function product(id: string, name: string, price: string) {
  return { id, code: null, name, unit: 'bolsa', price, currency: 'ARS' };
}

const CEMENT = product('p1', 'Cemento Loma Negra 25kg', '9000.00');
const ECONOMY = product('p2', 'Cemento Holcim 25kg', '7700.00');
const PREMIUM = product('p3', 'Cemento premium 25kg', '9900.00');

function renderSuggestions() {
  return render(
    <NextIntlClientProvider
      locale="es"
      messages={messages}
      timeZone="America/Argentina/Buenos_Aires"
    >
      <AlternativeSuggestions branchId={BRANCH} />
    </NextIntlClientProvider>,
  );
}

beforeEach(() => vi.resetAllMocks());

describe('AlternativeSuggestions', () => {
  it('approves only the ticked suggestions and keeps the rest to decide', async () => {
    vi.mocked(suggestAlternatives).mockResolvedValue({
      ok: true,
      page: {
        items: [{ product: CEMENT, economy: ECONOMY, premium: PREMIUM }],
        reviewed: 50,
        nextAfter: null,
      },
    });
    vi.mocked(approveAlternatives).mockResolvedValue({ ok: true, approved: 1, skipped: 0 });
    renderSuggestions();

    fireEvent.click(screen.getByRole('button', { name: copy.search }));
    const boxes = await screen.findAllByRole('checkbox');
    expect(boxes.map((box) => box.getAttribute('aria-checked'))).toEqual(['true', 'true']);
    expect(screen.getByText(copy.done, { exact: false })).toBeTruthy();

    fireEvent.click(boxes[1]!);
    fireEvent.click(screen.getByRole('button', { name: copy.approve }));

    await waitFor(() =>
      expect(approveAlternatives).toHaveBeenCalledWith(BRANCH, [
        { productId: 'p1', type: 'ECONOMY', alternativeId: 'p2' },
      ]),
    );
    await waitFor(() => expect(screen.queryByText(ECONOMY.name)).toBeNull());
    expect(screen.getByText(PREMIUM.name)).toBeTruthy();
    // The kept suggestion starts unticked, so approving again needs a new choice.
    expect(screen.getByRole('checkbox').getAttribute('aria-checked')).toBe('false');
    expect(screen.getByText('0 seleccionadas')).toBeTruthy();
    // The button reads «Aprobando…» until the approval's transition ends.
    const approve = (await screen.findByRole('button', {
      name: copy.approve,
    })) as HTMLButtonElement;
    expect(approve.disabled).toBe(true);
  });

  it('says when an approval no longer applied', async () => {
    vi.mocked(suggestAlternatives).mockResolvedValue({
      ok: true,
      page: {
        items: [{ product: CEMENT, economy: ECONOMY, premium: null }],
        reviewed: 1,
        nextAfter: null,
      },
    });
    vi.mocked(approveAlternatives).mockResolvedValue({ ok: true, approved: 0, skipped: 1 });
    renderSuggestions();

    fireEvent.click(screen.getByRole('button', { name: copy.search }));
    fireEvent.click(await screen.findByRole('button', { name: copy.approve }));

    expect(await screen.findByText(/1 sugerencia ya no aplicaba/)).toBeTruthy();
    expect(screen.getByText(copy.allDecided)).toBeTruthy();
  });

  it('explains suggestions that are off in this environment, and reviews further pages', async () => {
    vi.mocked(suggestAlternatives).mockResolvedValue({
      ok: true,
      page: { items: [], reviewed: 3, nextAfter: null },
    });
    vi.mocked(suggestAlternatives).mockResolvedValueOnce({ error: 'NOT_CONFIGURED' });
    renderSuggestions();

    fireEvent.click(screen.getByRole('button', { name: copy.search }));
    expect(await screen.findByText(copy.errors.NOT_CONFIGURED)).toBeTruthy();

    vi.mocked(suggestAlternatives).mockResolvedValueOnce({
      ok: true,
      page: { items: [], reviewed: 50, nextAfter: 'p9' },
    });
    fireEvent.click(screen.getByRole('button', { name: copy.search }));
    fireEvent.click(await screen.findByRole('button', { name: copy.more }));
    await waitFor(() => expect(suggestAlternatives).toHaveBeenLastCalledWith(BRANCH, 'p9'));
  });
});
