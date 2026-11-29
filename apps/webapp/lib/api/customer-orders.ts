import 'server-only';

import { headers } from 'next/headers';

import { forwardedClientAddress } from '@/lib/api/forwarded-address';
import { customerApiPath, CustomerAuthError, getCustomerToken } from '@/lib/auth/customer-session';
import { API_INTERNAL_URL } from '@/lib/config/server';

interface CustomerOrderRaw {
  id: string;
  branch_name: string;
  received_at: string;
  status: string;
  original_text: string;
  delivery_token: string | null;
  reference: string | null;
  total: string | null;
  currency: string | null;
  expires_at: string | null;
  branch_whatsapp: string | null;
  branch_email: string | null;
}
export interface CustomerOrder {
  id: string;
  branchName: string;
  receivedAt: string;
  status: string;
  originalText: string;
  deliveryToken: string | null;
  // The quote the customer was sent; null until there is one.
  reference: string | null;
  total: string | null;
  currency: string | null;
  expiresAt: string | null;
  // Where the customer writes to the branch; null when it has no such channel.
  branchWhatsApp: string | null;
  branchEmail: string | null;
}

function mapOrder(raw: CustomerOrderRaw): CustomerOrder {
  return {
    id: raw.id,
    branchName: raw.branch_name,
    receivedAt: raw.received_at,
    status: raw.status,
    originalText: raw.original_text,
    deliveryToken: raw.delivery_token,
    reference: raw.reference ?? null,
    total: raw.total ?? null,
    currency: raw.currency ?? null,
    expiresAt: raw.expires_at ?? null,
    branchWhatsApp: raw.branch_whatsapp ?? null,
    branchEmail: raw.branch_email ?? null,
  };
}

export async function customerFetch(path: string, options?: RequestInit): Promise<Response> {
  const token = await getCustomerToken();
  if (!token) throw new CustomerAuthError(401);
  // The API's per-address limits would otherwise count every customer as this server.
  const callerAddress = forwardedClientAddress(await headers());
  return fetch(await customerApiPath(path), {
    ...options,
    cache: 'no-store',
    headers: {
      ...options?.headers,
      Authorization: `Bearer ${token}`,
      ...(callerAddress ? { 'X-Forwarded-For': callerAddress } : {}),
    },
  });
}

export interface CustomerOrderPage {
  orders: CustomerOrder[];
  hasMore: boolean;
}

export async function getCustomerOrders(page: number): Promise<CustomerOrderPage> {
  const response = await customerFetch(`/orders?page=${page}`);
  if (!response.ok) throw new CustomerAuthError(response.status);
  return {
    orders: ((await response.json()) as CustomerOrderRaw[]).map(mapOrder),
    hasMore: response.headers.get('X-Has-More') === 'true',
  };
}

export async function getCustomerOrder(id: string): Promise<CustomerOrder | null> {
  const response = await customerFetch(`/orders/${encodeURIComponent(id)}`);
  if (response.status === 404) return null;
  if (!response.ok) throw new CustomerAuthError(response.status);
  return mapOrder((await response.json()) as CustomerOrderRaw);
}

export async function getCustomerOrderByToken(token: string): Promise<CustomerOrder | null> {
  const response = await customerFetch(`/quote-sends/${encodeURIComponent(token)}/order`);
  if (response.status === 404) return null;
  if (!response.ok) throw new CustomerAuthError(response.status);
  return mapOrder((await response.json()) as CustomerOrderRaw);
}

export async function getDeliveryHostname(token: string): Promise<string | null> {
  const response = await fetch(
    API_INTERNAL_URL + '/v1/public/quote-sends/' + encodeURIComponent(token) + '/site',
    { cache: 'no-store' },
  );
  if (response.status === 404) return null;
  if (!response.ok) throw new Error('Delivery supplier routing unavailable');
  const raw = (await response.json()) as { hostname: string };
  return raw.hostname;
}
