import { render, within } from '@testing-library/react';
import { createTranslator, NextIntlClientProvider } from 'next-intl';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { ROUTES } from '@/config/routes';
import type { ClientSale } from '@/lib/api/client-profiles';
import { ApiError } from '@/lib/api/errors';
import messages from '@/translations/es.json';

vi.mock('next-intl/server', () => ({
  getTranslations: vi.fn(async (namespace: string) =>
    createTranslator({ locale: 'es', messages, namespace: namespace as never }),
  ),
}));
vi.mock('@/lib/i18n/formatters-server', () => ({
  getFormatters: vi.fn(async () => ({ dateNumeric: String, currency: String })),
}));
vi.mock('@/lib/auth/session', () => ({ getSession: vi.fn(async () => null) }));
vi.mock('@/lib/api/account', () => ({ getAccount: vi.fn() }));
vi.mock('@/lib/api/clients', () => ({
  getClient: vi.fn(),
  getClientTags: vi.fn(),
  getClientFiscal: vi.fn(),
}));
vi.mock('@/app/(protected)/_components/page-header', () => ({
  PageHeader: ({ actions }: { actions: React.ReactNode }) => <header>{actions}</header>,
}));
vi.mock('@/app/(protected)/clients/[id]/_components/client-registration-link', () => ({
  ClientRegistrationLink: () => null,
}));
vi.mock('@/components/back-link', () => ({ BackLink: () => null }));
vi.mock('@/components/client-notes-editor', () => ({
  ClientNotesEditor: ({ notes }: { notes: string | null }) => (
    <div data-testid="notes-editor">{notes}</div>
  ),
}));
vi.mock('@/app/(protected)/clients/[id]/_components/client-tag-editor', () => ({
  ClientTagEditor: () => null,
}));
vi.mock('@/app/(protected)/clients/[id]/_components/client-fiscal-form', () => ({
  ClientFiscalForm: () => <div data-testid="fiscal-form" />,
}));
vi.mock('@/app/(protected)/clients/[id]/_components/client-name-editor', () => ({
  ClientNameEditor: ({ registered }: { registered: boolean }) => (
    <div data-testid="name-editor" data-registered={String(registered)} />
  ),
}));
vi.mock('@/components/client-merge-dialog', () => ({
  ClientMergeDialog: () => <div data-testid="merge-dialog" />,
}));
vi.mock('@/app/(protected)/clients/[id]/_components/client-actions-menu', () => ({
  ClientActionsMenu: ({ canDelete }: { canDelete: boolean }) =>
    canDelete ? <button data-testid="delete-dialog" /> : null,
}));
vi.mock('@/components/client-activity-list', () => ({
  ClientActivityList: () => <div data-testid="activity" />,
}));
vi.mock('next/navigation', async (importOriginal) => ({
  ...(await importOriginal<typeof import('next/navigation')>()),
  notFound: vi.fn(() => {
    throw new Error('NEXT_NOT_FOUND');
  }),
  redirect: vi.fn((path: string) => {
    throw new Error(`NEXT_REDIRECT ${path}`);
  }),
}));

const { getAccount } = await import('@/lib/api/account');
const { getClient, getClientFiscal, getClientTags } = await import('@/lib/api/clients');
const { getSession } = await import('@/lib/auth/session');
const { default: ClientProfilePage } = await import('./page');

async function renderPage() {
  const page = await ClientProfilePage({ params: Promise.resolve({ id: 'c1' }) });
  return render(
    <NextIntlClientProvider locale="es" messages={messages}>
      {page}
    </NextIntlClientProvider>,
  );
}

beforeEach(() => {
  vi.clearAllMocks();
  vi.mocked(getSession).mockResolvedValue(null);
  vi.mocked(getClient).mockResolvedValue({
    client: { id: 'c1', name: 'Obra Norte', phone: null, email: null },
    registered: false,
    tags: [],
    sales: [],
  } as never);
  vi.mocked(getClientTags).mockResolvedValue([]);
  vi.mocked(getClientFiscal).mockResolvedValue({} as never);
});

describe('ClientProfilePage fiscal data', () => {
  // A client's fiscal data only serves invoicing with Coti, so off it is neither read nor shown.
  it('leaves the fiscal form out while invoicing is off', async () => {
    vi.mocked(getAccount).mockResolvedValue({ invoicingEnabled: false } as never);

    const view = await renderPage();

    expect(view.queryByTestId('fiscal-form')).toBeNull();
    expect(getClientFiscal).not.toHaveBeenCalled();
  });

  it('shows the fiscal form while invoicing is on', async () => {
    vi.mocked(getAccount).mockResolvedValue({ invoicingEnabled: true } as never);

    const view = await renderPage();

    expect(view.getByTestId('fiscal-form')).toBeTruthy();
    expect(getClientFiscal).toHaveBeenCalledWith('c1');
  });
});

describe('ClientProfilePage accepted sales', () => {
  const profile = messages.clients.profile;
  const SALES: ClientSale[] = [
    {
      quoteId: 'q1',
      rfqId: 'r1',
      quoteNumber: 42,
      branchId: 'b1',
      branchName: 'Morón',
      total: '1210.00',
      acceptedAt: '2026-10-05T12:00:00Z',
      invoiceStatus: 'PENDING',
    },
    {
      quoteId: 'q2',
      rfqId: 'r2',
      quoteNumber: 43,
      branchId: 'b1',
      branchName: 'Morón',
      total: '800.00',
      acceptedAt: '2026-10-04T12:00:00Z',
      invoiceStatus: 'WAIVED',
    },
  ];

  beforeEach(() => {
    vi.mocked(getClient).mockResolvedValue({
      client: { id: 'c1', name: 'Obra Norte', phone: null, email: null },
      registered: false,
      tags: [],
      sales: SALES,
    } as never);
  });

  // The whole row opens the order through one real link, so the keyboard reaches it once per row.
  it('opens each order from a single link stretched over its row', async () => {
    vi.mocked(getAccount).mockResolvedValue({ invoicingEnabled: false } as never);

    const view = await renderPage();

    const rows = view.getAllByRole('row').slice(1);
    const links = within(rows[0]!).getAllByRole('link');
    expect(links).toHaveLength(1);
    expect(links[0]!.getAttribute('href')).toBe(ROUTES.rfqsDetail('r1'));
    expect(links[0]!.textContent).toBe('#42');
    expect(links[0]!.className).toContain('after:inset-0');
    expect(rows[0]!.className).toContain('relative');
  });

  it('says where each sale stands with its invoice only while invoicing is on', async () => {
    vi.mocked(getAccount).mockResolvedValue({ invoicingEnabled: true } as never);

    const view = await renderPage();

    expect(view.getByRole('columnheader', { name: profile.table.invoice })).toBeTruthy();
    const rows = view.getAllByRole('row').slice(1);
    expect(within(rows[0]!).getByText(profile.invoiceStatuses.PENDING)).toBeTruthy();
    expect(within(rows[1]!).getByText(profile.invoiceStatuses.WAIVED)).toBeTruthy();
  });

  it('leaves the invoice column out while invoicing is off', async () => {
    vi.mocked(getAccount).mockResolvedValue({ invoicingEnabled: false } as never);

    const view = await renderPage();

    expect(view.queryByRole('columnheader', { name: profile.table.invoice })).toBeNull();
    expect(view.queryByText(profile.invoiceStatuses.PENDING)).toBeNull();
  });
});

describe('ClientProfilePage seller actions', () => {
  beforeEach(() => {
    vi.mocked(getAccount).mockResolvedValue({ invoicingEnabled: true } as never);
  });

  it('offers rename and merge on a profile without a customer account', async () => {
    const view = await renderPage();

    expect(view.getByTestId('name-editor').dataset.registered).toBe('false');
    expect(view.getByTestId('merge-dialog')).toBeTruthy();
  });

  it('places profile actions in the header and keeps activity with the profile', async () => {
    const view = await renderPage();

    expect(
      view.getByTestId('merge-dialog').compareDocumentPosition(view.getByTestId('notes-editor')) &
        Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    expect(view.getByText('Actividad')).toBeTruthy();
  });

  it.each([
    { role: 'ADMIN', registered: false, offered: true },
    { role: 'ADMIN', registered: true, offered: false },
    { role: 'SELLER', registered: false, offered: false },
  ])('offers deletion=$offered for $role with registered=$registered', async (scenario) => {
    vi.mocked(getSession).mockResolvedValue({ role: scenario.role } as never);
    const profile = await getClient('c1');
    vi.mocked(getClient).mockResolvedValue({
      ...profile,
      registered: scenario.registered,
      deletable: true,
    });

    const view = await renderPage();

    expect(view.queryByTestId('delete-dialog') !== null).toBe(scenario.offered);
  });

  it('lists missing data for a provisional profile without offering deletion for a linked profile', async () => {
    const profile = await getClient('c1');
    vi.mocked(getClient).mockResolvedValue({
      ...profile,
      registered: false,
      deletable: false,
      namePending: true,
    });
    const view = await renderPage();
    expect(view.getByText('Nombre por confirmar')).toBeTruthy();
    expect(view.getByText('Sin cuenta en el portal')).toBeTruthy();
    expect(view.queryByTestId('delete-dialog')).toBeNull();
  });

  // A registered profile's name is its customer's; a seller can still merge another profile into it.
  it('shows internal notes and merge actions on a registered profile with a locked name', async () => {
    vi.mocked(getClient).mockResolvedValue({
      client: {
        id: 'c1',
        name: 'Obra Norte',
        phone: null,
        email: null,
        taxId: '20123456786',
        notes: 'Call before delivery',
      },
      registered: true,
      tags: [],
      sales: [],
    } as never);

    const view = await renderPage();

    expect(view.getByTestId('name-editor').dataset.registered).toBe('true');
    expect(view.getByTestId('notes-editor').textContent).toBe('Call before delivery');
    expect(view.getByTestId('merge-dialog')).toBeTruthy();
  });

  // A CUIT a seller recorded is not an account: the profile stays the seller's to tidy.
  it('offers both on a profile whose CUIT has no customer account', async () => {
    vi.mocked(getClient).mockResolvedValue({
      client: { id: 'c1', name: 'Obra Norte', phone: null, email: null, taxId: '20123456786' },
      registered: false,
      tags: [],
      sales: [],
    } as never);

    const view = await renderPage();

    expect(view.getByTestId('name-editor').dataset.registered).toBe('false');
    expect(view.getByTestId('merge-dialog')).toBeTruthy();
  });

  // An old link to a merged profile lands on the profile it was merged into.
  it('redirects a merged profile to its survivor', async () => {
    vi.mocked(getClient).mockResolvedValue({
      client: { id: 'survivor', name: 'Obra Norte', phone: null, email: null },
      tags: [],
      sales: [],
    } as never);
    vi.mocked(getClientFiscal).mockRejectedValue(new ApiError('NOT_FOUND', 404));

    await expect(renderPage()).rejects.toThrow(`NEXT_REDIRECT ${ROUTES.clientDetail('survivor')}`);
  });
});
