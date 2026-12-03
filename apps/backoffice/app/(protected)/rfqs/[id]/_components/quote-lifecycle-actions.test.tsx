import { fireEvent, render, waitFor } from '@testing-library/react';
import { NextIntlClientProvider } from 'next-intl';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { reactivateQuote, transitionQuote } from '@/lib/api/rfqs-client';
import messages from '@/translations/es.json';
import { QuoteLifecycleActions } from './quote-lifecycle-actions';

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock('@/lib/api/rfqs-client', () => ({
  reactivateQuote: vi.fn(),
  transitionQuote: vi.fn(),
}));

const QUOTE_ID = '20000000-0000-4000-8000-000000000002';
const BRANCH_ID = 'b0000000-0000-4000-8000-000000000001';
const copy = messages.rfqs.detail.lifecycle;

function renderActions(
  status: string,
  onChanged = vi.fn().mockResolvedValue(undefined),
  expiredSent = false,
) {
  return { onChanged, view: render(actionsTree(status, onChanged, expiredSent)) };
}

function actionsTree(status: string, onChanged: () => Promise<void>, expiredSent = false) {
  return (
    <NextIntlClientProvider locale="es" messages={messages}>
      <QuoteLifecycleActions
        revision={42}
        quoteId={QUOTE_ID}
        branchId={BRANCH_ID}
        status={status}
        expiredSent={expiredSent}
        onChanged={onChanged}
      />
    </NextIntlClientProvider>
  );
}

beforeEach(() => {
  vi.clearAllMocks();
  vi.mocked(transitionQuote).mockResolvedValue({} as never);
  vi.mocked(reactivateQuote).mockResolvedValue({} as never);
});

describe('QuoteLifecycleActions', () => {
  it('asks the seller to confirm repricing an expired quote', async () => {
    const { view } = renderActions('SENT', undefined, true);
    fireEvent.click(view.getByRole('button', { name: copy.reactivate.expired.button }));
    expect(reactivateQuote).not.toHaveBeenCalled();
    fireEvent.click(view.getByRole('button', { name: copy.reactivate.expired.confirm }));
    await waitFor(() =>
      expect(reactivateQuote).toHaveBeenCalledWith(QUOTE_ID, BRANCH_ID, 'EDIT', 42),
    );
  });

  it('lets the seller record an acceptance received outside Coti', async () => {
    const { view, onChanged } = renderActions('SENT');

    fireEvent.click(view.getByRole('button', { name: copy.accept.button }));
    fireEvent.click(view.getByRole('button', { name: copy.accept.confirm }));

    await waitFor(() =>
      expect(transitionQuote).toHaveBeenCalledWith(QUOTE_ID, BRANCH_ID, 'ACCEPTED', 42),
    );
    expect(onChanged).toHaveBeenCalled();
  });

  it('keeps resend on the same version when that reactivation mode is chosen', async () => {
    const { view, onChanged } = renderActions('ACCEPTED');

    fireEvent.click(view.getByRole('button', { name: copy.reactivate.button }));
    fireEvent.click(view.getByRole('button', { name: new RegExp(copy.reactivate.resend.title) }));

    await waitFor(() =>
      expect(reactivateQuote).toHaveBeenCalledWith(QUOTE_ID, BRANCH_ID, 'RESEND', 42),
    );
    expect(onChanged).toHaveBeenCalled();
  });

  it('opens a new editable version when edit and resend is chosen', async () => {
    const { view } = renderActions('REJECTED');

    fireEvent.click(view.getByRole('button', { name: copy.reactivate.button }));
    fireEvent.click(view.getByRole('button', { name: new RegExp(copy.reactivate.edit.title) }));

    await waitFor(() =>
      expect(reactivateQuote).toHaveBeenCalledWith(QUOTE_ID, BRANCH_ID, 'EDIT', 42),
    );
  });

  // A resend lands the quote back on QUOTED, which retires the trigger that opened this dialog.
  it('keeps the reactivation dialog mounted through a status that retires its trigger', () => {
    const { view, onChanged } = renderActions('ACCEPTED');
    fireEvent.click(view.getByRole('button', { name: copy.reactivate.button }));
    view.rerender(actionsTree('QUOTED', onChanged));

    expect(view.getByRole('dialog').textContent).toContain(copy.reactivate.title);
    expect(view.queryByRole('button', { name: copy.reactivate.button })).toBeNull();
  });
});
