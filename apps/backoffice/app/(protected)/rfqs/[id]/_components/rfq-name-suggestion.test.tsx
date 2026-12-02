import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { NextIntlClientProvider } from 'next-intl';
import { expect, it, vi } from 'vitest';

import { renameClient } from '@/lib/api/clients-client';
import { dismissRfqNameSuggestion } from '@/lib/api/rfqs-client';
import messages from '@/translations/es.json';
import { RfqNameSuggestionCallout } from './rfq-name-suggestion';

vi.mock('next/navigation', () => ({ useRouter: () => ({ refresh: vi.fn() }) }));
vi.mock('sonner', () => ({ toast: { error: vi.fn() } }));
vi.mock('@/lib/api/clients-client', () => ({ renameClient: vi.fn() }));
vi.mock('@/lib/api/rfqs-client', () => ({ dismissRfqNameSuggestion: vi.fn() }));
vi.mock('@/components/client-merge-dialog', () => ({
  ClientMergeDialog: ({
    presetOtherId,
    triggerLabel,
  }: {
    presetOtherId: string;
    triggerLabel: string;
  }) => <button data-twin={presetOtherId}>{triggerLabel}</button>,
}));

const client = {
  id: 'c1',
  name: 'Juan',
  phone: null,
  email: null,
  originChannel: null,
  notes: null,
  createdAt: '',
  updatedAt: '',
};
const copy = messages.clients.context;
function show({ clientId = 'c1', twin = undefined as string | undefined } = {}) {
  return render(
    <NextIntlClientProvider locale="es" messages={messages}>
      <RfqNameSuggestionCallout
        client={client}
        context={{
          clientId,
          rfqId: 'r1',
          branchId: 'b1',
          suggestion: { name: 'Juan Pérez', twin_client_id: twin },
        }}
      />
    </NextIntlClientProvider>,
  );
}

it('applies a reviewed name to its linked profile', async () => {
  show();
  fireEvent.click(screen.getByRole('button', { name: copy.nameSuggestionUse }));
  await waitFor(() => expect(renameClient).toHaveBeenCalledWith('c1', 'Juan Pérez'));
});

it('hides a suggestion whose linked client changed', () => {
  show({ clientId: 'c2' });
  expect(screen.queryByRole('button', { name: copy.nameSuggestionUse })).toBeNull();
});

it('offers the matching profile for merge and dismisses through the scoped order route', async () => {
  show({ twin: 'c2' });
  expect(
    screen.getByRole('button', { name: copy.nameSuggestionMerge }).getAttribute('data-twin'),
  ).toBe('c2');
  expect(screen.queryByRole('button', { name: copy.nameSuggestionUse })).toBeNull();
  fireEvent.click(screen.getByRole('button', { name: copy.nameSuggestionDismiss }));
  await waitFor(() => expect(dismissRfqNameSuggestion).toHaveBeenCalledWith('r1', 'b1'));
});
