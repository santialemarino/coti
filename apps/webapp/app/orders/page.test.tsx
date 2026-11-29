import { render, screen } from '@testing-library/react';
import { createTranslator } from 'next-intl';
import { beforeEach, expect, it, vi } from 'vitest';

import OrdersPage from '@/app/orders/page';
import { getCustomerOrders, type CustomerOrder } from '@/lib/api/customer-orders';
import { getCustomerProfile } from '@/lib/api/customer-profile';
import messages from '@/translations/es.json';

vi.mock('next-intl/server', () => ({
  getTranslations: async () =>
    createTranslator({ locale: 'es-AR', messages, namespace: 'customerOrders' }),
  getTimeZone: async () => 'America/Argentina/Buenos_Aires',
}));
vi.mock('@/lib/api/customer-orders', () => ({ getCustomerOrders: vi.fn() }));
vi.mock('@/lib/api/customer-profile', () => ({ getCustomerProfile: vi.fn() }));
vi.mock('@/lib/auth/customer-flow', () => ({ requireCustomer: vi.fn() }));
vi.mock('@/lib/i18n/formatters-server', () => ({
  getFormatters: async () => ({
    timestamp: () => 'Date',
    date: () => '20/11/2026',
    currency: (amount: string) => `$ ${amount}`,
  }),
}));
vi.mock('@/app/login/actions', () => ({ signOutCustomer: vi.fn() }));
vi.mock('@/components/customer-header', () => ({ CustomerHeader: () => null }));
vi.mock('@/components/customer-footer', () => ({ CustomerFooter: () => null }));
vi.mock('@/lib/api/customer-auth-options', () => ({
  getCustomerAuthOptions: async () => ({
    supplierName: 'Corralón',
    passwordMinLength: 12,
    googleClientId: '',
  }),
}));

beforeEach(() => {
  vi.clearAllMocks();
  vi.mocked(getCustomerOrders).mockResolvedValue({ orders: [], hasMore: false });
  vi.mocked(getCustomerProfile).mockResolvedValue({
    clientId: 'profile',
    taxId: '20123456786',
    name: 'Customer',
    ownershipUnproved: true,
    contacts: [{ kind: 'EMAIL', value: 'customer@example.test', primary: true, verified: false }],
  });
});

it('explains how to unlock an earlier profile instead of claiming it has no orders', async () => {
  render(await OrdersPage({ searchParams: Promise.resolve({}) }));
  expect(screen.getByText(messages.customerOrders.proveEarlierContact)).toBeDefined();
  expect(screen.queryByText(messages.customerOrders.empty)).toBeNull();
  expect(
    screen.getByRole('link', { name: messages.customerOrders.verifyContacts }).getAttribute('href'),
  ).toBe('/profile');
});

it('asks a customer with no verified contact to verify the one on the order', async () => {
  vi.mocked(getCustomerProfile).mockResolvedValue({
    clientId: 'profile',
    taxId: '20123456786',
    name: 'Customer',
    ownershipUnproved: false,
    contacts: [{ kind: 'EMAIL', value: 'customer@example.test', primary: true, verified: false }],
  });
  render(await OrdersPage({ searchParams: Promise.resolve({}) }));
  expect(screen.getByText(messages.customerOrders.emptyUnverified)).toBeDefined();
  expect(screen.getByText(messages.customerOrders.verifyContactHint)).toBeDefined();
  expect(screen.queryByText(messages.customerOrders.proveEarlierContact)).toBeNull();
});

it('keeps the regular empty state after profile and contact verification', async () => {
  vi.mocked(getCustomerProfile).mockResolvedValue({
    clientId: 'profile',
    taxId: '20123456786',
    name: 'Customer',
    ownershipUnproved: false,
    contacts: [{ kind: 'EMAIL', value: 'customer@example.test', primary: true, verified: true }],
  });
  render(await OrdersPage({ searchParams: Promise.resolve({}) }));
  expect(screen.getByText(messages.customerOrders.empty)).toBeDefined();
  expect(screen.queryByRole('link', { name: messages.customerOrders.verifyContacts })).toBeNull();
});

it('loads existing orders without blocking them on the profile verification state', async () => {
  vi.mocked(getCustomerOrders).mockResolvedValue({ orders: [order], hasMore: false });
  render(await OrdersPage({ searchParams: Promise.resolve({}) }));
  expect(screen.getByRole('link', { name: /Branch/ }).getAttribute('href')).toBe('/orders/order');
  expect(getCustomerProfile).not.toHaveBeenCalled();
});

it('offers the next page only when the API says there is one', async () => {
  vi.mocked(getCustomerOrders).mockResolvedValue({ orders: [order], hasMore: false });
  const { unmount } = render(await OrdersPage({ searchParams: Promise.resolve({ page: '2' }) }));
  expect(screen.queryByRole('link', { name: messages.customerOrders.next })).toBeNull();
  expect(
    screen.getByRole('link', { name: messages.customerOrders.previous }).getAttribute('href'),
  ).toBe('/orders?page=1');
  unmount();

  vi.mocked(getCustomerOrders).mockResolvedValue({ orders: [order], hasMore: true });
  render(await OrdersPage({ searchParams: Promise.resolve({ page: '2' }) }));
  expect(
    screen.getByRole('link', { name: messages.customerOrders.next }).getAttribute('href'),
  ).toBe('/orders?page=3');
});

it('names a finished sale and never shows a status key it has no copy for', async () => {
  vi.mocked(getCustomerOrders).mockResolvedValue({
    orders: [
      { ...order, id: 'done', status: 'COMPLETED' },
      { ...order, id: 'future', status: 'SOMETHING_NEW' },
    ],
    hasMore: false,
  });
  render(await OrdersPage({ searchParams: Promise.resolve({}) }));
  expect(screen.getByText(messages.customerOrders.statuses.COMPLETED)).toBeDefined();
  expect(screen.queryByText(/SOMETHING_NEW/)).toBeNull();
  expect(screen.getAllByRole('link', { name: /Branch/ })).toHaveLength(2);
});

const order: CustomerOrder = {
  id: 'order',
  branchName: 'Branch',
  receivedAt: '2026-11-09T00:00:00Z',
  status: 'RECEIVED',
  originalText: '',
  deliveryToken: 'delivery',
  reference: null,
  total: null,
  currency: null,
  expiresAt: null,
  branchWhatsApp: null,
  branchEmail: null,
};

const DAY = 86_400_000;

function sent(
  id: string,
  expiresInMs: number,
  contacts: Partial<CustomerOrder> = {},
): CustomerOrder {
  return {
    ...order,
    id,
    status: 'SENT',
    reference: 'COT-000042',
    total: '125000.00',
    currency: 'ARS',
    expiresAt: new Date(Date.now() + expiresInMs).toISOString(),
    ...contacts,
  };
}

it('puts the quotes waiting for an answer first, with their total and days left', async () => {
  vi.mocked(getCustomerOrders).mockResolvedValue({
    orders: [order, sent('waiting', 3 * DAY + 60_000, { branchWhatsApp: '+5491155550101' })],
    hasMore: false,
  });
  render(await OrdersPage({ searchParams: Promise.resolve({}) }));

  const waiting = screen.getByRole('region', { name: messages.customerOrders.waitingTitle });
  expect(waiting.textContent).toContain('Cotización COT-000042');
  expect(waiting.textContent).toContain('$ 125000.00');
  expect(waiting.textContent).toMatch(/Vence en 3 días|Vence en 4 días/);
  expect(
    screen.getByRole('link', { name: messages.customerOrders.askOnWhatsApp }).getAttribute('href'),
  ).toBe(
    'https://wa.me/5491155550101?text=' +
      encodeURIComponent('Hola, les escribo por la cotización COT-000042.'),
  );
  expect(screen.getByRole('region', { name: messages.customerOrders.otherOrders })).toBeDefined();
  expect(screen.getByText(messages.customerOrders.nextSteps.RECEIVED)).toBeDefined();
});

it('offers an expired quote a way to ask for an updated one', async () => {
  vi.mocked(getCustomerOrders).mockResolvedValue({
    orders: [
      sent('chat', -DAY, { branchWhatsApp: '+5491155550101', branchEmail: 'ventas@corralon.test' }),
      sent('mail', -DAY, { branchEmail: 'ventas@corralon.test' }),
      sent('portal', -DAY),
    ],
    hasMore: false,
  });
  render(await OrdersPage({ searchParams: Promise.resolve({}) }));

  expect(screen.queryByRole('region', { name: messages.customerOrders.waitingTitle })).toBeNull();
  const requests = screen
    .getAllByRole('link', { name: messages.customerOrders.requestUpdate })
    .map((link) => link.getAttribute('href'));
  expect(requests).toEqual([
    'https://wa.me/5491155550101?text=' +
      encodeURIComponent(
        'Hola, les escribo por la cotización COT-000042, que venció. ¿Me pueden enviar una actualizada?',
      ),
    'mailto:ventas@corralon.test?subject=' +
      encodeURIComponent('Pedido de cotización actualizada: COT-000042'),
    '/new-request',
  ]);
  expect(screen.getAllByText(messages.customerOrders.statuses.EXPIRED)).toHaveLength(3);
});

it('tells an accepted order what happens next', async () => {
  vi.mocked(getCustomerOrders).mockResolvedValue({
    orders: [{ ...sent('accepted', DAY), status: 'ACCEPTED' }],
    hasMore: false,
  });
  render(await OrdersPage({ searchParams: Promise.resolve({}) }));
  expect(screen.getByText(messages.customerOrders.nextSteps.ACCEPTED)).toBeDefined();
  expect(screen.queryByRole('region', { name: messages.customerOrders.waitingTitle })).toBeNull();
});
