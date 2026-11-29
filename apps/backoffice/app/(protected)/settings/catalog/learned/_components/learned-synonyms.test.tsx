import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { NextIntlClientProvider } from 'next-intl';
import { toast } from 'sonner';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { LearnedSynonyms } from '@/app/(protected)/settings/catalog/learned/_components/learned-synonyms';
import {
  approveLearnedSynonym,
  dismissLearnedSynonym,
} from '@/app/(protected)/settings/catalog/learned/actions';
import type { LearnedSynonym } from '@/lib/api/learned-synonyms';
import messages from '@/translations/es.json';

vi.mock('@/app/(protected)/settings/catalog/learned/actions', () => ({
  approveLearnedSynonym: vi.fn(),
  dismissLearnedSynonym: vi.fn(),
}));
vi.mock('sonner', () => ({ toast: { success: vi.fn() } }));

const copy = messages.learnedSynonyms;

const GRAY: LearnedSynonym = {
  id: 'm1',
  term: 'cemento del gris',
  support: 4,
  productId: 'p1',
  productCode: null,
  productName: 'Cemento Avellaneda 50kg',
  lastSeenAt: '2026-11-28T12:00:00Z',
};
const BRICK: LearnedSynonym = {
  ...GRAY,
  id: 'm2',
  term: 'ladrillo del 12',
  productName: 'Ladrillo hueco 12',
};

function renderList(suggestions: LearnedSynonym[]) {
  return render(
    <NextIntlClientProvider
      locale="es"
      messages={messages}
      timeZone="America/Argentina/Buenos_Aires"
    >
      <LearnedSynonyms suggestions={suggestions} />
    </NextIntlClientProvider>,
  );
}

beforeEach(() => vi.resetAllMocks());

describe('LearnedSynonyms', () => {
  it('approves one phrase and leaves the rest to decide', async () => {
    vi.mocked(approveLearnedSynonym).mockResolvedValue({ ok: true });
    renderList([GRAY, BRICK]);
    expect(screen.getAllByText('Corregido 4 veces')).toHaveLength(2);

    fireEvent.click(
      screen.getByRole('button', {
        name: `Aprobar «${GRAY.term}» como sinónimo de «${GRAY.productName}»`,
      }),
    );

    await waitFor(() => expect(screen.queryByText(`«${GRAY.term}»`)).toBeNull());
    expect(approveLearnedSynonym).toHaveBeenCalledWith('m1');
    expect(toast.success).toHaveBeenCalledWith(
      'Agregamos «cemento del gris» como sinónimo de «Cemento Avellaneda 50kg».',
    );
    expect(screen.getByText(`«${BRICK.term}»`)).toBeTruthy();
  });

  it('keeps a phrase whose approval was refused and explains why', async () => {
    vi.mocked(approveLearnedSynonym).mockResolvedValue({ error: 'CONFLICT' });
    renderList([GRAY]);

    fireEvent.click(
      screen.getByRole('button', {
        name: `Aprobar «${GRAY.term}» como sinónimo de «${GRAY.productName}»`,
      }),
    );

    expect(await screen.findByText(copy.errors.CONFLICT)).toBeTruthy();
    expect(screen.getByText(`«${GRAY.term}»`)).toBeTruthy();
  });

  it('drops a phrase settled elsewhere, with the reason', async () => {
    vi.mocked(dismissLearnedSynonym).mockResolvedValue({ error: 'NOT_FOUND' });
    renderList([GRAY, BRICK]);

    fireEvent.click(screen.getByRole('button', { name: `Descartar «${GRAY.term}»` }));

    expect(await screen.findByText(copy.errors.NOT_FOUND)).toBeTruthy();
    expect(screen.queryByText(`«${GRAY.term}»`)).toBeNull();
  });

  // Each row waits for its own answer: a second row's click neither frees the first nor is freed by it.
  it('keeps each row busy until its own answer arrives', async () => {
    let answerGray: (value: { ok: true }) => void = () => {};
    let answerBrick: (value: { ok: true }) => void = () => {};
    vi.mocked(approveLearnedSynonym)
      .mockReturnValueOnce(new Promise((resolve) => (answerGray = resolve)))
      .mockReturnValueOnce(new Promise((resolve) => (answerBrick = resolve)));
    renderList([GRAY, BRICK]);
    const approve = (item: LearnedSynonym) =>
      screen.getByRole('button', {
        name: `Aprobar «${item.term}» como sinónimo de «${item.productName}»`,
      }) as HTMLButtonElement;

    fireEvent.click(approve(GRAY));
    fireEvent.click(approve(BRICK));
    await waitFor(() => expect(approve(GRAY).disabled && approve(BRICK).disabled).toBe(true));

    answerGray({ ok: true });
    await waitFor(() => expect(screen.queryByText(`«${GRAY.term}»`)).toBeNull());
    expect(approve(BRICK).disabled).toBe(true);
    answerBrick({ ok: true });
    await waitFor(() => expect(screen.queryByText(`«${BRICK.term}»`)).toBeNull());
  });

  it('says how Coti learns when there is nothing to propose', () => {
    renderList([]);
    expect(screen.getByText(copy.emptyTitle)).toBeTruthy();
    expect(screen.getByText(copy.empty)).toBeTruthy();
  });
});
