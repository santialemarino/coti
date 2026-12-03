import { fireEvent, render, waitFor } from '@testing-library/react';
import { NextIntlClientProvider } from 'next-intl';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import type { ClientMatch, QuoteClientAssociation } from '@/lib/api/client-profiles';
import {
  getClientDirectory,
  getMergeCandidates,
  getQuoteClientAssociation,
  mergeClient,
  renameClient,
} from '@/lib/api/clients-client';
import messages from '@/translations/es.json';
import { SendClientForm } from './send-client-form';

vi.mock('sonner', () => ({ toast: { error: vi.fn(), success: vi.fn() } }));

vi.mock('next/navigation', async (importOriginal) => ({
  ...(await importOriginal<typeof import('next/navigation')>()),
  useRouter: () => ({ refresh: vi.fn() }),
}));
vi.mock('@/hooks/use-pending-router', () => ({ usePendingRouter: () => ({ push: vi.fn() }) }));
const { toast } = await import('sonner');

vi.mock('@/lib/api/clients-client', () => ({
  renameClient: vi.fn(),
  getMergeCandidates: vi.fn(),
  mergeClient: vi.fn(),
  getClientDirectory: vi.fn(),
  getQuoteClientAssociation: vi.fn(),
}));
const copy = messages.rfqs.detail.send;
const taxId = '20123456786';
const candidate: ClientMatch = {
  registered: false,
  client: {
    id: 'client-1',
    taxId,
    name: 'Existing company',
    email: null,
    phone: null,
    notes: null,
    originChannel: null,
    createdAt: '2026-10-19T00:00:00Z',
    updatedAt: '2026-10-19T00:00:00Z',
  },
  tags: [],
};
const context: QuoteClientAssociation = {
  currentClient: null,
  suggestions: [],
  availableTags: [],
  contactHints: { taxId, name: 'Web customer', phone: null, email: 'customer@example.test' },
};

function renderForm(locked = false, readOnly = false, disabled = false) {
  const onChange = vi.fn();
  const onContactsChange = vi.fn();
  const view = render(
    <NextIntlClientProvider locale="es" messages={messages}>
      <SendClientForm
        quoteId="quote-1"
        branchId="branch-1"
        disabled={disabled}
        readOnly={readOnly}
        locked={locked}
        onChange={onChange}
        onContactsChange={onContactsChange}
      />
    </NextIntlClientProvider>,
  );
  return { ...view, onChange, onContactsChange };
}

beforeEach(() => {
  vi.resetAllMocks();
  vi.mocked(getQuoteClientAssociation).mockResolvedValue(context);
  vi.mocked(getClientDirectory).mockResolvedValue([]);
});

describe('send client selection', () => {
  it('shows an already associated web customer without requiring another selection or exposing the CUIT', async () => {
    vi.mocked(getQuoteClientAssociation).mockResolvedValue({
      ...context,
      currentClient: candidate,
    });
    const view = renderForm(true);
    await waitFor(() =>
      expect(view.onChange).toHaveBeenLastCalledWith({
        taxId,
        clientId: candidate.client.id,
        tagIds: [],
      }),
    );
    expect(view.getByText(candidate.client.name!)).toBeTruthy();
    expect(view.queryByRole('combobox')).toBeNull();
    expect(view.queryByText(taxId)).toBeNull();
    expect(view.queryByText(copy.clientNew)).toBeNull();
  });
  it('prefills a new profile from the web request without saving it separately', async () => {
    const view = renderForm();
    await view.findByRole('button', { name: copy.clientNew });
    expect(view.onChange).toHaveBeenLastCalledWith(null);
    fireEvent.click(view.getByRole('button', { name: copy.clientNew }));
    expect((view.getByLabelText(copy.clientName) as HTMLInputElement).value).toBe('Web customer');
    fireEvent.click(view.getByRole('button', { name: copy.clientUse }));
    await waitFor(() =>
      expect(view.onChange).toHaveBeenLastCalledWith({
        taxId: '',
        newClient: { name: 'Web customer', email: 'customer@example.test' },
        tagIds: [],
      }),
    );
    expect(getQuoteClientAssociation).toHaveBeenCalledWith('quote-1', 'branch-1');
  });
  it('creates a profile without a name, leaving the server to name it', async () => {
    vi.mocked(getQuoteClientAssociation).mockResolvedValue({
      ...context,
      contactHints: { taxId: null, name: null, phone: null, email: 'customer@example.test' },
    });
    const view = renderForm();
    fireEvent.click(await view.findByRole('button', { name: copy.clientNew }));
    fireEvent.click(view.getByRole('button', { name: copy.clientUse }));
    await waitFor(() =>
      expect(view.onChange).toHaveBeenLastCalledWith({
        taxId: '',
        newClient: { email: 'customer@example.test' },
        tagIds: [],
      }),
    );
    expect(view.getByText('customer@example.test')).toBeTruthy();
  });
  it('keeps the current registered profile and its tags', async () => {
    const tag = { id: 'tag-1', name: 'Frecuente', createdAt: '2026-10-19T00:00:00Z' };
    vi.mocked(getQuoteClientAssociation).mockResolvedValue({
      ...context,
      currentClient: { ...candidate, registered: true, tags: [tag] },
    });
    const view = renderForm();
    await waitFor(() =>
      expect(view.onChange).toHaveBeenLastCalledWith({
        taxId,
        clientId: 'client-1',
        tagIds: ['tag-1'],
      }),
    );
    expect(view.queryByLabelText(copy.clientName)).toBeNull();
  });
  it('does not claim a fiscal profile from unverified request declarations', async () => {
    vi.mocked(getClientDirectory).mockResolvedValue([candidate]);
    const view = renderForm();
    await view.findByRole('button', { name: copy.clientNew });
    expect(view.onChange).toHaveBeenLastCalledWith(null);
    expect(view.queryByLabelText(/CUIT/)).toBeNull();
  });
  it('goes back to choosing an existing client after creating a new one', async () => {
    const view = renderForm();
    await view.findByRole('button', { name: copy.clientNew });
    fireEvent.click(view.getByRole('button', { name: copy.clientNew }));
    fireEvent.click(view.getByRole('button', { name: copy.clientUse }));
    await waitFor(() =>
      expect(view.onChange).toHaveBeenLastCalledWith(
        expect.objectContaining({ newClient: expect.anything() }),
      ),
    );
    fireEvent.click(await view.findByRole('button', { name: copy.clientChooseExisting }));
    await waitFor(() => expect(view.onChange).toHaveBeenLastCalledWith(null));
    expect(view.getByRole('button', { name: copy.clientNew })).toBeTruthy();
  });
  it('requires a contact for a new provisional profile', async () => {
    const view = renderForm();
    await view.findByRole('button', { name: copy.clientNew });
    fireEvent.click(view.getByRole('button', { name: copy.clientNew }));
    fireEvent.change(view.getByLabelText(copy.clientEmail), { target: { value: '' } });
    await waitFor(() => expect(view.onChange).toHaveBeenLastCalledWith(null));
  });
  it('leaves sending unavailable when client context cannot be read', async () => {
    vi.mocked(getQuoteClientAssociation).mockRejectedValueOnce(new Error('offline'));
    const view = renderForm();
    await view.findByRole('button', { name: copy.clientRetry });
    expect(toast.error).toHaveBeenCalledWith(copy.clientLoadFailed);
    expect(view.queryByRole('alert')).toBeNull();
    expect(view.onChange).toHaveBeenLastCalledWith(null);
    fireEvent.click(view.getByRole('button', { name: copy.clientRetry }));
    await view.findByRole('button', { name: copy.clientNew });
    fireEvent.click(view.getByRole('button', { name: copy.clientNew }));
  });
});

describe('send client confirmation', () => {
  it.each([false, true])(
    'fixes a provisional client, including portal orders (locked=%s)',
    async (locked) => {
      vi.mocked(getQuoteClientAssociation).mockResolvedValue({
        ...context,
        currentClient: candidate,
      });
      const view = renderForm(locked);
      await view.findByText(copy.clientProvisional);
      expect(view.getByRole('button', { name: copy.clientComplete })).toBeTruthy();
      expect(view.getByRole('button', { name: messages.clients.merge.open })).toBeTruthy();
      expect(view.queryByRole('combobox')).toBeNull();
      expect(view.queryByRole('button', { name: copy.clientNew })).toBeNull();
    },
  );

  it('fixes a registered client without completion or merge actions', async () => {
    vi.mocked(getQuoteClientAssociation).mockResolvedValue({
      ...context,
      currentClient: { ...candidate, registered: true },
    });
    const view = renderForm();
    await view.findByText(copy.clientRegistered);
    expect(view.queryByRole('combobox')).toBeNull();
    expect(view.queryByRole('button', { name: copy.clientComplete })).toBeNull();
    expect(view.queryByRole('button', { name: messages.clients.merge.open })).toBeNull();
  });

  it.each([1, 2])('allows a new client when %s contact suggestions do not fit', async (count) => {
    const suggestions = [
      candidate,
      { ...candidate, client: { ...candidate.client, id: 'client-2', name: 'Another client' } },
    ].slice(0, count);
    vi.mocked(getQuoteClientAssociation).mockResolvedValue({ ...context, suggestions });
    const view = renderForm();
    await view.findByRole('combobox');
    expect(view.getByRole('button', { name: copy.clientNew })).toBeTruthy();
    if (count === 1)
      await waitFor(() =>
        expect(view.onChange).toHaveBeenLastCalledWith(
          expect.objectContaining({ clientId: 'client-1' }),
        ),
      );
    else expect(view.onChange).toHaveBeenLastCalledWith(null);
    fireEvent.click(view.getByRole('button', { name: copy.clientNew }));
    fireEvent.click(view.getByRole('button', { name: copy.clientUse }));
    await waitFor(() =>
      expect(view.onChange).toHaveBeenLastCalledWith(
        expect.objectContaining({ newClient: expect.anything() }),
      ),
    );
  });

  it('allows renaming, but no merge, after the first send', async () => {
    vi.mocked(getQuoteClientAssociation).mockResolvedValue({
      ...context,
      currentClient: candidate,
    });
    const view = renderForm(false, true);
    await view.findByRole('button', { name: copy.clientComplete });
    expect(view.queryByRole('button', { name: messages.clients.merge.open })).toBeNull();
    expect(getClientDirectory).not.toHaveBeenCalled();
  });

  it('saves the corrected name and reloads the association before using it', async () => {
    const renamed = { ...candidate.client, name: 'Corrected name' };
    let finish!: (value: QuoteClientAssociation) => void;
    vi.mocked(getQuoteClientAssociation)
      .mockResolvedValueOnce({ ...context, currentClient: candidate })
      .mockImplementationOnce(
        () =>
          new Promise((resolve) => {
            finish = resolve;
          }),
      );
    vi.mocked(renameClient).mockResolvedValue(renamed);
    const view = renderForm();
    fireEvent.click(await view.findByRole('button', { name: copy.clientComplete }));
    const input = await view.findByRole('textbox', { name: copy.clientCompleteName });
    expect((input as HTMLInputElement).value).toBe(candidate.client.name);
    fireEvent.change(input, { target: { value: '  Corrected name  ' } });
    fireEvent.click(view.getByRole('button', { name: copy.clientCompleteSave }));
    await waitFor(() => expect(renameClient).toHaveBeenCalledWith('client-1', 'Corrected name'));
    await waitFor(() => expect(getQuoteClientAssociation).toHaveBeenCalledTimes(2));
    expect(view.onChange).toHaveBeenLastCalledWith(null);
    expect(view.getByText('Corrected name')).toBeTruthy();
    finish({ ...context, currentClient: { ...candidate, client: renamed } });
    await waitFor(() =>
      expect(view.onChange).toHaveBeenLastCalledWith(
        expect.objectContaining({ clientId: 'client-1' }),
      ),
    );
  });

  it('adopts the registered survivor after merging without navigating away', async () => {
    const survivor = {
      ...candidate,
      registered: true,
      client: {
        ...candidate.client,
        id: 'survivor',
        name: 'Registered survivor',
        contacts: [
          {
            id: 'contact',
            kind: 'EMAIL' as const,
            value: 'survivor@example.test',
            primary: true,
            verified: true,
          },
        ],
      },
    };
    vi.mocked(getQuoteClientAssociation)
      .mockResolvedValueOnce({ ...context, currentClient: candidate })
      .mockResolvedValue({ ...context, currentClient: survivor });
    vi.mocked(getMergeCandidates).mockResolvedValue([survivor.client]);
    vi.mocked(mergeClient).mockResolvedValue('survivor');
    const view = renderForm();
    fireEvent.click(await view.findByRole('button', { name: messages.clients.merge.open }));
    fireEvent.click(
      await view.findByRole('combobox', { name: messages.clients.merge.other.label }),
    );
    fireEvent.click(await view.findByRole('option', { name: /Registered survivor/ }));
    fireEvent.click(view.getByRole('button', { name: messages.clients.merge.submit }));
    await waitFor(() =>
      expect(view.onChange).toHaveBeenLastCalledWith(
        expect.objectContaining({ clientId: 'survivor' }),
      ),
    );
    expect(view.getByText(copy.clientRegistered)).toBeTruthy();
    expect(view.onContactsChange).toHaveBeenLastCalledWith({
      phones: [],
      emails: ['survivor@example.test'],
    });
    expect(view.queryByRole('button', { name: copy.clientComplete })).toBeNull();
    expect(getQuoteClientAssociation).toHaveBeenCalledTimes(2);
  });

  it('disables summary actions during a send', async () => {
    vi.mocked(getQuoteClientAssociation).mockResolvedValue({
      ...context,
      currentClient: candidate,
    });
    const view = renderForm(false, false, true);
    const complete = await view.findByRole('button', { name: copy.clientComplete });
    expect((complete as HTMLButtonElement).disabled).toBe(true);
    expect(
      (view.getByRole('button', { name: messages.clients.merge.open }) as HTMLButtonElement)
        .disabled,
    ).toBe(true);
  });
});

it('keeps sending unavailable when association reload fails after a rename', async () => {
  vi.mocked(getQuoteClientAssociation)
    .mockResolvedValueOnce({ ...context, currentClient: candidate })
    .mockRejectedValueOnce(new Error('offline'))
    .mockResolvedValue({ ...context, currentClient: candidate });
  vi.mocked(renameClient).mockResolvedValue({ ...candidate.client, name: 'Corrected name' });
  const view = renderForm();
  fireEvent.click(await view.findByRole('button', { name: copy.clientComplete }));
  fireEvent.change(await view.findByRole('textbox', { name: copy.clientCompleteName }), {
    target: { value: 'Corrected name' },
  });
  fireEvent.click(view.getByRole('button', { name: copy.clientCompleteSave }));
  const retry = await view.findByRole('button', { name: copy.clientRetry });
  expect(view.onChange).toHaveBeenLastCalledWith(null);
  fireEvent.click(retry);
  await waitFor(() =>
    expect(view.onChange).toHaveBeenLastCalledWith(
      expect.objectContaining({ clientId: 'client-1' }),
    ),
  );
});

it('never loads the directory for an associated client, even if the directory is unavailable', async () => {
  vi.mocked(getQuoteClientAssociation).mockResolvedValue({ ...context, currentClient: candidate });
  vi.mocked(getClientDirectory).mockRejectedValue(new Error('directory offline'));
  const view = renderForm();
  await view.findByText(copy.clientProvisional);
  expect(getClientDirectory).not.toHaveBeenCalled();
  expect(view.onChange).toHaveBeenLastCalledWith(expect.objectContaining({ clientId: 'client-1' }));
});

it('waits for the association before loading a directory needed for client selection', async () => {
  let finish!: (value: QuoteClientAssociation) => void;
  vi.mocked(getQuoteClientAssociation).mockImplementationOnce(
    () =>
      new Promise((resolve) => {
        finish = resolve;
      }),
  );
  const view = renderForm();
  expect(getClientDirectory).not.toHaveBeenCalled();
  finish(context);
  await view.findByRole('combobox');
  expect(getClientDirectory).toHaveBeenCalledWith('branch-1');
});

it('identifies nameless directory entries by their contact', async () => {
  vi.mocked(getClientDirectory).mockResolvedValue([
    { ...candidate, client: { ...candidate.client, name: null, phone: '+5491155550199' } },
  ]);
  const view = renderForm();
  fireEvent.click(await view.findByRole('combobox'));
  expect(await view.findByRole('option', { name: '+5491155550199' })).toBeTruthy();
});
