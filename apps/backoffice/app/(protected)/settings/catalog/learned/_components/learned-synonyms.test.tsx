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

  it('keeps a phrase whose dismissal failed and explains why', async () => {
    vi.mocked(dismissLearnedSynonym).mockResolvedValue({ error: 'NOT_FOUND' });
    renderList([GRAY]);

    fireEvent.click(screen.getByRole('button', { name: `Descartar «${GRAY.term}»` }));

    expect(await screen.findByText(copy.errors.NOT_FOUND)).toBeTruthy();
    expect(screen.getByText(`«${GRAY.term}»`)).toBeTruthy();
  });

  it('says how Coti learns when there is nothing to propose', () => {
    renderList([]);
    expect(screen.getByText(copy.empty)).toBeTruthy();
  });
});
