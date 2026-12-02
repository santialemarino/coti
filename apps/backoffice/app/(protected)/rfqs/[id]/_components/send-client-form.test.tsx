import { fireEvent, render, waitFor } from '@testing-library/react';
import { NextIntlClientProvider } from 'next-intl';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import type { ClientMatch, QuoteClientAssociation } from '@/lib/api/client-profiles';
import { getClientDirectory, getQuoteClientAssociation } from '@/lib/api/clients-client';
import messages from '@/translations/es.json';
import { SendClientForm } from './send-client-form';

vi.mock('sonner', () => ({ toast: { error: vi.fn() } }));

const { toast } = await import('sonner');

vi.mock('@/lib/api/clients-client', () => ({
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

function renderForm(locked = false) {
  const onChange = vi.fn();
  const view = render(
    <NextIntlClientProvider locale="es" messages={messages}>
      <SendClientForm
        quoteId="quote-1"
        branchId="branch-1"
        disabled={false}
        locked={locked}
        onChange={onChange}
      />
    </NextIntlClientProvider>,
  );
  return { ...view, onChange };
}

beforeEach(() => {
  vi.clearAllMocks();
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
      currentClient: { ...candidate, tags: [tag] },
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
