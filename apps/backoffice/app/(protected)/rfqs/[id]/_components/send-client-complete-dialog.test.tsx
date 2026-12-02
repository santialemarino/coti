import type { FormEvent } from 'react';
import { fireEvent, render, waitFor } from '@testing-library/react';
import { NextIntlClientProvider } from 'next-intl';
import { beforeEach, expect, it, vi } from 'vitest';

import { SendClientCompleteDialog } from '@/app/(protected)/rfqs/[id]/_components/send-client-complete-dialog';
import type { Client } from '@/lib/api/client-profiles';
import { renameClient } from '@/lib/api/clients-client';
import messages from '@/translations/es.json';

vi.mock('@/lib/api/clients-client', () => ({ renameClient: vi.fn() }));
vi.mock('sonner', () => ({ toast: { success: vi.fn() } }));
const copy = messages.rfqs.detail.send;
const client: Client = {
  id: 'client',
  name: 'Original name',
  taxId: null,
  email: 'buyer@example.test',
  phone: null,
  notes: null,
  originChannel: 'EMAIL',
  createdAt: '2026-12-02',
  updatedAt: '2026-12-02',
};

function setup() {
  const onCompleted = vi.fn();
  const parentSubmit = vi.fn((event: FormEvent) => event.preventDefault());
  const view = render(
    <NextIntlClientProvider locale="es" messages={messages}>
      <form onSubmit={parentSubmit}>
        <SendClientCompleteDialog client={client} disabled={false} onCompleted={onCompleted} />
      </form>
    </NextIntlClientProvider>,
  );
  fireEvent.click(view.getByRole('button', { name: copy.clientComplete }));
  return { ...view, onCompleted, parentSubmit };
}

beforeEach(() => vi.resetAllMocks());

it('validates an empty name inline without submitting the outer send form', async () => {
  const view = setup();
  fireEvent.change(await view.findByRole('textbox', { name: copy.clientCompleteName }), {
    target: { value: ' ' },
  });
  fireEvent.click(view.getByRole('button', { name: copy.clientCompleteSave }));
  await view.findByText(messages.clients.rename.required);
  expect(renameClient).not.toHaveBeenCalled();
  expect(view.parentSubmit).not.toHaveBeenCalled();
});

it('keeps API failures in the form and resets discarded input on reopening', async () => {
  vi.mocked(renameClient).mockRejectedValue(new Error('offline'));
  const view = setup();
  fireEvent.change(await view.findByRole('textbox', { name: copy.clientCompleteName }), {
    target: { value: 'Unsaved name' },
  });
  fireEvent.click(view.getByRole('button', { name: copy.clientCompleteSave }));
  await waitFor(() => expect(renameClient).toHaveBeenCalledWith('client', 'Unsaved name'));
  await waitFor(() => expect(view.getByRole('alert').textContent).toBeTruthy());
  expect(view.onCompleted).not.toHaveBeenCalled();
  expect(view.parentSubmit).not.toHaveBeenCalled();
  fireEvent.click(view.getByRole('button', { name: copy.cancel }));
  await waitFor(() => expect(view.queryByRole('dialog')).toBeNull());
  expect(document.activeElement).toBe(view.getByRole('button', { name: copy.clientComplete }));
  fireEvent.click(view.getByRole('button', { name: copy.clientComplete }));
  expect(
    ((await view.findByRole('textbox', { name: copy.clientCompleteName })) as HTMLInputElement)
      .value,
  ).toBe('Original name');
});
