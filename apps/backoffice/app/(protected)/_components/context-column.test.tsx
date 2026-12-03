import { act, fireEvent, render, screen } from '@testing-library/react';
import { NextIntlClientProvider } from 'next-intl';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { ContextColumn } from '@/app/(protected)/_components/context-column';
import { RfqListProvider } from '@/app/(protected)/rfqs/_components/rfq-list-context';
import { ROUTES } from '@/config/routes';
import type { Onboarding } from '@/lib/api/onboarding';
import type { RfqRecord } from '@/lib/api/rfqs';
import messages from '@/translations/es.json';

const navigation = vi.hoisted(() => ({
  pathname: '/',
  router: { push: vi.fn(), prefetch: vi.fn() },
}));

vi.mock('next/navigation', () => ({
  usePathname: () => navigation.pathname,
  useRouter: () => navigation.router,
}));
vi.mock('@/lib/api/rfqs-client', () => ({
  fetchQueue: vi.fn(async () => ({ unchanged: false, records: [], etag: null })),
}));
vi.mock('@/app/(onboarding)/onboarding/actions', () => ({ resumeOnboarding: vi.fn() }));
vi.mock('@/app/(protected)/settings/onboarding/actions', () => ({ setChecklistHidden: vi.fn() }));
vi.mock('@/app/(protected)/clients/_components/client-contact-suggestions', () => ({
  ClientContactSuggestions: () => <div data-testid="client-suggestions" />,
}));

const { fetchQueue } = await import('@/lib/api/rfqs-client');

const SETTINGS_NAV = [
  { href: ROUTES.accountSettings, label: 'Cuenta' },
  { href: ROUTES.branchSettings, label: 'Sucursales' },
];

const ORDER: RfqRecord = {
  id: 'r1',
  quoteNumber: 7,
  client: 'Obra Norte',
  createdAt: '2026-10-01T12:00:00.000Z',
  waitingSince: '2026-10-01T12:00:00.000Z',
  lastActivityAt: '2026-10-01T12:00:00.000Z',
  stale: false,
  channel: 'email',
  seller: '',
  sellerId: null,
  branch: 'Morón',
  branchId: 'b1',
  quoteId: 'q1',
  itemCount: 2,
  reviewCount: 0,
  status: 'QUOTED',
  needsFollowup: false,
  followupFlaggedAt: null,
  paidAt: null,
  invoiceWaivedAt: null,
  invoiced: false,
  invoicePending: false,
  saleComplete: false,
};

const ORDERS = [ORDER];

const PENDING_SETUP: Onboarding = {
  flowVersion: 1,
  status: 'DISMISSED',
  currentStep: 'CATALOG_UPLOAD',
  steps: { BRAND: 'COMPLETED', CATALOG_UPLOAD: 'SKIPPED' },
  checklist: [
    { step: 'BRAND', done: true },
    { step: 'CATALOG_UPLOAD', done: false },
  ],
  checklistHiddenAt: null,
  completedAt: null,
};

interface TreeOptions {
  onboarding?: Onboarding | null;
  loadFailed?: boolean;
}

function tree(hasQueue: boolean, settingsNav = SETTINGS_NAV, options: TreeOptions = {}) {
  return (
    <NextIntlClientProvider locale="es" messages={messages}>
      <RfqListProvider
        records={ORDERS}
        hasQueue={hasQueue}
        loadFailed={options.loadFailed}
        activeBranchId={null}
        userName="Ana"
        userId="u1"
        isAdmin
      >
        <ContextColumn settingsNav={settingsNav} onboarding={options.onboarding ?? null} />
      </RfqListProvider>
    </NextIntlClientProvider>
  );
}

function renderAt(
  pathname: string,
  hasQueue = true,
  settingsNav = SETTINGS_NAV,
  options: TreeOptions = {},
) {
  navigation.pathname = pathname;
  const view = render(tree(hasQueue, settingsNav, options));
  return {
    column: () => view.container.firstElementChild as HTMLElement,
    navigate: (next: string) => {
      navigation.pathname = next;
      view.rerender(tree(hasQueue, settingsNav, options));
    },
  };
}

beforeEach(() => vi.clearAllMocks());
afterEach(() => vi.restoreAllMocks());

describe('ContextColumn', () => {
  it('shows client suggestions on client routes and returns to the queue after navigation', () => {
    const { column, navigate } = renderAt(ROUTES.clients);
    expect(column().dataset.open).toBe('true');
    expect(column().dataset.root).toBe('false');
    const panel = () => screen.getByTestId('client-suggestions').parentElement as HTMLElement;
    expect(panel().classList.contains('hidden')).toBe(false);
    navigate(ROUTES.home);
    expect(panel().classList.contains('hidden')).toBe(true);
  });
  it.each([ROUTES.home, ROUTES.rfqsDetail('r1')])('is open on the queue screen %s', (path) => {
    const { column } = renderAt(path);

    expect(column().dataset.open).toBe('true');
    expect(column().hasAttribute('inert')).toBe(false);
  });

  // The table lists the same orders at full width; a rail beside it would repeat it, narrower.
  it.each([ROUTES.rfqs, ROUTES.reports])('is closed on %s', (path) => {
    const { column } = renderAt(path);

    expect(column().dataset.open).toBe('false');
    expect(column().hasAttribute('inert')).toBe(true);
  });

  // A closed column marked as the page would hide the screen beside it and leave the page blank.
  it('stays closed for a caller with no queue, even on the queue screens', () => {
    const { column } = renderAt(ROUTES.home, false);

    expect(column().dataset.open).toBe('false');
    expect(column().dataset.root).toBe('false');
  });

  it('stays closed and is not the page when the queue failed to load', () => {
    const { column } = renderAt(ROUTES.home, true, SETTINGS_NAV, { loadFailed: true });

    expect(column().dataset.open).toBe('false');
    expect(column().dataset.root).toBe('false');
  });

  it('marks the order the path has open', () => {
    renderAt(ROUTES.rfqsDetail('r1'));

    expect(screen.getByRole('button', { current: 'page' }).textContent).toContain('#07');
  });

  // Losing the mark the moment the path changes would blank the row while the column slides away.
  it('keeps the order marked while the column closes', () => {
    const { navigate } = renderAt(ROUTES.rfqsDetail('r1'));

    navigate(ROUTES.clients);

    expect(screen.getByRole('button', { current: 'page', hidden: true }).textContent).toContain(
      '#07',
    );
  });

  // A layout outlives navigation, so coming back to the queue is the moment its list goes stale.
  // The shell's list is read once; staying within the orders must still bring new ones in.
  it('loads the archive once and refreshes when navigating within the orders', async () => {
    const { navigate } = renderAt(ROUTES.home);
    expect(fetchQueue).toHaveBeenCalledWith(true);

    await act(async () => navigate(ROUTES.rfqsDetail('r1')));
    await act(async () => navigate(ROUTES.rfqs));
    expect(fetchQueue).toHaveBeenCalledTimes(3);

    await act(async () => navigate(ROUTES.clients));
    expect(fetchQueue).toHaveBeenCalledTimes(3);

    await act(async () => navigate(ROUTES.home));
    expect(fetchQueue).toHaveBeenCalledTimes(4);
  });

  it('reads the queue again when the window regains focus, only within the orders', async () => {
    const { navigate } = renderAt(ROUTES.home);

    await act(async () => fireEvent.focus(window));
    expect(fetchQueue).toHaveBeenCalledTimes(2);

    navigate(ROUTES.clients);
    await act(async () => fireEvent.focus(window));
    expect(fetchQueue).toHaveBeenCalledTimes(2);
  });

  it('opens on the settings pages with their sections, the queue kept but hidden', () => {
    const { column } = renderAt(ROUTES.branchSettings);

    expect(column().dataset.open).toBe('true');
    expect(screen.getByRole('link', { name: 'Sucursales' }).getAttribute('aria-current')).toBe(
      'page',
    );
    expect(
      screen
        .getByRole('navigation', { name: messages.rfqs.list.title, hidden: true })
        .closest('.hidden'),
    ).not.toBeNull();
  });

  // Visiting settings is not coming back to the queue; only the queue showing again reads it.
  it('does not read the queue again for a move into settings', async () => {
    const { navigate } = renderAt(ROUTES.home);

    await act(async () => navigate(ROUTES.accountSettings));
    expect(fetchQueue).toHaveBeenCalledTimes(1);

    await act(async () => navigate(ROUTES.home));
    expect(fetchQueue).toHaveBeenCalledTimes(2);
  });

  // Below lg a section's landing is its list, and what the list opens takes the page instead.
  it.each([ROUTES.home, ROUTES.settings])('is the page itself below lg on %s', (path) => {
    const { column } = renderAt(path);

    expect(column().dataset.open).toBe('true');
    expect(column().classList.contains('max-lg:[--column-width:100%]')).toBe(true);
    expect(column().classList.contains('max-lg:hidden')).toBe(false);
    expect(column().dataset.root).toBe('true');
    // The screen's step-aside rule reads this element as its peer.
    expect(column().classList.contains('peer')).toBe(true);
  });

  it.each([ROUTES.rfqsDetail('r1'), ROUTES.accountSettings])(
    'steps aside below lg on %s',
    (path) => {
      const { column } = renderAt(path);

      expect(column().dataset.open).toBe('true');
      expect(column().classList.contains('max-lg:hidden')).toBe(true);
      expect(column().dataset.root).toBe('false');
    },
  );

  // On a narrow screen the list is the landing, so it carries the first action the landing had.
  it('offers creating an order from the list header, below lg only', () => {
    renderAt(ROUTES.home);

    const create = screen.getByRole('button', { name: messages.rfqs.list.create });
    expect(create.classList.contains('lg:hidden')).toBe(true);
  });

  it('is the page only on a landing, across moves', () => {
    const { column, navigate } = renderAt(ROUTES.home);
    expect(column().dataset.root).toBe('true');

    navigate(ROUTES.rfqsDetail('r1'));
    expect(column().dataset.root).toBe('false');

    navigate(ROUTES.clients);
    expect(column().dataset.root).toBe('false');
    expect(column().dataset.open).toBe('true');
  });

  // Below lg the home pane that carries the setup card steps aside, so the list carries it.
  it('carries a pending setup card on the queue landing, below lg only', () => {
    renderAt(ROUTES.home, true, SETTINGS_NAV, { onboarding: PENDING_SETUP });

    const card = screen.getByText(messages.onboarding.checklist.title).closest('.lg\\:hidden');
    expect(card).not.toBeNull();
  });

  // On a narrow screen the landing's column is the page: its main landmark and its title.
  it('is the main landmark with the page title on a narrow landing', () => {
    renderAt(ROUTES.home);

    expect(screen.getByRole('main')).toBeTruthy();
    expect(screen.getByRole('heading', { level: 1, name: messages.rfqs.list.title })).toBeTruthy();
  });

  it('stays a complementary column beside the page on a wide screen', () => {
    vi.spyOn(window, 'matchMedia').mockImplementation(
      (query) =>
        ({
          matches: true,
          media: query,
          addEventListener: () => {},
          removeEventListener: () => {},
        }) as unknown as MediaQueryList,
    );
    renderAt(ROUTES.home);

    expect(screen.queryByRole('main')).toBeNull();
    expect(screen.getByRole('heading', { level: 2, name: messages.rfqs.list.title })).toBeTruthy();
  });

  // A seller is offered no sections; their own settings pages must not open an empty column.
  it('stays closed on the settings pages for a caller with no sections', () => {
    const { column } = renderAt(ROUTES.changePassword, true, []);

    expect(column().dataset.open).toBe('false');
  });

  it('keeps the settings sections on show while the column closes', () => {
    const { column, navigate } = renderAt(ROUTES.accountSettings);

    navigate(ROUTES.reports);

    expect(column().dataset.open).toBe('false');
    expect(
      screen
        .getByRole('navigation', { name: messages.settings.title, hidden: true })
        .closest('.hidden'),
    ).toBeNull();
  });
});
