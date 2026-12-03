import { fireEvent, render, within } from '@testing-library/react';
import { NextIntlClientProvider } from 'next-intl';
import { describe, expect, it, vi } from 'vitest';

import { ClientTable } from '@/app/(protected)/clients/_components/client-table';
import type { ClientSummary } from '@/lib/api/client-profiles';
import messages from '@/translations/es.json';

vi.mock('next/navigation', () => ({ useRouter: () => ({ push: vi.fn() }) }));

const CLIENT: ClientSummary = {
  registered: false,
  namePending: false,
  id: 'c0000000-0000-4000-8000-000000000001',
  name: 'Constructora del Oeste',
  phone: '+5491155550002',
  email: null,
  originChannel: 'WHATSAPP',
  notes: null,
  createdAt: '2026-09-01T12:00:00Z',
  updatedAt: '2026-09-01T12:00:00Z',
  tags: [],
  acceptedQuoteCount: 1,
  lastAcceptedAt: '2026-09-29T12:00:00Z',
};

function renderTable(clients: ClientSummary[] = [CLIENT]) {
  return render(
    <NextIntlClientProvider
      locale="es"
      messages={messages}
      timeZone="America/Argentina/Buenos_Aires"
    >
      <ClientTable clients={clients} />
    </NextIntlClientProvider>,
  );
}

describe('ClientTable', () => {
  // The page's heading already says "Clientes"; the card names what it lists instead of repeating it.
  it('titles its card apart from the page heading', () => {
    const view = renderTable();

    expect(view.getByText(messages.clients.table.title)).toBeTruthy();
    expect(
      view.queryByText(messages.clients.title, { selector: '[data-slot=card-title]' }),
    ).toBeNull();
  });

  it('opens a profile through its route', () => {
    const view = renderTable();

    const link = view.getByRole('link', { name: new RegExp(messages.clients.viewProfile) });
    expect(link.getAttribute('href')).toBe(`/clients/${CLIENT.id}`);
  });
});

it('defaults to all profiles and marks only provisional profiles with a pending name', () => {
  const view = renderTable([
    { ...CLIENT, namePending: true },
    {
      ...CLIENT,
      id: 'registered',
      name: 'Registered profile',
      registered: true,
      namePending: true,
    },
  ]);
  expect(
    view.getByRole('radio', { name: messages.clients.scope.ALL }).getAttribute('aria-checked'),
  ).toBe('true');
  const provisional = view.getByText(CLIENT.name!).closest('tr')!;
  expect(within(provisional).getByText(messages.clients.provisionalBadge)).toBeTruthy();
  expect(within(provisional).getByText(messages.clients.namePending)).toBeTruthy();
  const registered = view.getByText('Registered profile').closest('tr')!;
  expect(within(registered).queryByText(messages.clients.provisionalBadge)).toBeNull();
  expect(within(registered).queryByText(messages.clients.namePending)).toBeNull();
});

it('combines registration scope and search while preserving list order', () => {
  const view = renderTable([
    { ...CLIENT, id: 'one', name: 'Build first' },
    { ...CLIENT, id: 'two', name: 'Build registered', registered: true },
    { ...CLIENT, id: 'three', name: 'Build last' },
    { ...CLIENT, id: 'four', name: 'Other' },
  ]);
  fireEvent.click(view.getByRole('radio', { name: messages.clients.scope.PROVISIONAL }));
  expect(view.queryByText('Build registered')).toBeNull();
  fireEvent.change(view.getByRole('searchbox'), { target: { value: 'Build' } });
  expect(view.queryByText('Other')).toBeNull();
  const rows = view.getAllByRole('row').slice(1);
  expect(rows.map((row) => within(row).getByRole('link').getAttribute('href'))).toEqual([
    '/clients/one',
    '/clients/three',
  ]);
  fireEvent.click(view.getByRole('radio', { name: messages.clients.scope.REGISTERED }));
  expect(view.getByText('Build registered')).toBeTruthy();
  expect(view.queryByText('Build first')).toBeNull();
  fireEvent.click(view.getByRole('radio', { name: messages.clients.scope.REGISTERED }));
  expect(
    view
      .getByRole('radio', { name: messages.clients.scope.REGISTERED })
      .getAttribute('aria-checked'),
  ).toBe('true');
});

it('distinguishes an empty provisional scope from an unsuccessful search', () => {
  const view = renderTable([{ ...CLIENT, registered: true }]);
  fireEvent.click(view.getByRole('radio', { name: messages.clients.scope.PROVISIONAL }));
  expect(view.getByText(messages.clients.noProvisional.title)).toBeTruthy();
  fireEvent.change(view.getByRole('searchbox'), { target: { value: 'Missing' } });
  expect(view.getByText(messages.clients.noResults.title)).toBeTruthy();
  expect(view.queryByText(messages.clients.noProvisional.title)).toBeNull();
});

it('names an empty registered scope without claiming the whole directory is empty', () => {
  const view = renderTable();
  fireEvent.click(view.getByRole('radio', { name: messages.clients.scope.REGISTERED }));
  expect(view.getByText(messages.clients.noRegistered.title)).toBeTruthy();
  expect(view.queryByText(messages.clients.empty.title)).toBeNull();
});
