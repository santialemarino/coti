import 'server-only';

import { customerFetch } from '@/lib/api/customer-orders';
import { API_URL } from '@/lib/config';

const PUBLIC_QUOTE_PATH = '/quote-sends';

// --- Raw types (API JSON shape, snake_case) ---

interface PublicQuoteSendRaw {
  status: string;
  expires_at: string;
  quote?: QuotePayloadRaw;
  message?: string;
  pdf_url?: string;
  customer_status?: string;
  accepted_version?: boolean;
  in_review?: boolean;
}

interface PublicQuoteActionResultRaw {
  customer_status: string;
  created_at: string;
  quote_status?: string;
  total?: string;
}

interface PublicQuoteSelectionPreviewRaw {
  quote: QuotePayloadRaw;
  subtotal: string;
}

interface QuotePayloadRaw {
  reference: string;
  version_number: number;
  approved_at: string;
  currency: string;
  supplier: SupplierRaw;
  branch: BranchRaw;
  customer: { name?: string };
  items: QuoteItemRaw[];
  discounts: QuoteDiscountRaw[];
  total: string;
  validity_note: string;
}

interface SupplierRaw {
  name: string;
  legal_name?: string;
  tax_id?: string;
  brand_color: string;
  logo_url?: string;
}

interface BranchRaw {
  name: string;
  address?: string;
  whatsapp?: string;
  email?: string;
}

interface QuoteItemRaw {
  id: string;
  requested_description: string;
  product_code?: string;
  product_name: string;
  quantity: string;
  unit?: string;
  unit_price: string;
  subtotal: string;
  alternatives: QuoteAlternativeRaw[];
}

interface QuoteAlternativeRaw {
  id: string;
  code?: string;
  name: string;
  unit?: string;
  unit_price: string;
  recommendation_type?: 'EQUIVALENT' | 'PREMIUM' | 'ECONOMY';
  selectable: boolean;
}

interface QuoteDiscountRaw {
  description: string;
  amount: string;
}

// --- Frontend types (camelCase) ---

/*
 * EXPIRED and UNAVAILABLE come with no quote body. UNAVAILABLE is a live link to a quote the
 * corralón archived: the offer was withdrawn, not left to lapse.
 */
export type PublicQuoteStatus = 'ACTIVE' | 'EXPIRED' | 'UNAVAILABLE';

// The wire value of client_action_type; this is the customer's deliberate decision on the frozen
// version, so the approval pallet mirrors the backend enum exactly.
export type CustomerActionType = 'ACCEPT' | 'REQUEST_CHANGE' | 'REJECT';

export interface PublicQuoteSend {
  status: PublicQuoteStatus;
  expiresAt: string;
  quote?: QuotePayload;
  message?: string;
  pdfUrl?: string;
  customerStatus?: CustomerActionType;
  // The quote as the customer accepted it, with their chosen alternatives in place.
  acceptedVersion?: boolean;
  // An acceptance read from the customer's message that the corralón has not confirmed yet.
  inReview?: boolean;
}

export interface PublicQuoteAction {
  type: CustomerActionType;
  message?: string;
  selections?: PublicQuoteAlternativeSelection[];
}

export interface PublicQuoteAlternativeSelection {
  itemId: string;
  alternativeId: string;
}

export interface PublicQuoteActionResult {
  customerStatus: CustomerActionType;
  createdAt: string;
  quoteStatus?: string;
  total?: string;
}

export interface PublicQuoteSelectionPreview {
  quote: QuotePayload;
  subtotal: string; // backend-calculated NUMERIC(14,2) decimal string
}

export interface QuotePayload {
  reference: string;
  versionNumber: number;
  approvedAt: string;
  currency: string;
  supplier: Supplier;
  branch: Branch;
  customerName?: string;
  items: QuoteItem[];
  discounts: QuoteDiscount[];
  total: string; // NUMERIC(14,2) decimal string, never float
  validityNote: string;
}

export interface Supplier {
  name: string;
  legalName?: string;
  taxId?: string;
  brandColor: string;
  logoUrl?: string;
}

export interface Branch {
  name: string;
  address?: string;
  // The branch's own channels, frozen with the quote; absent on older snapshots.
  whatsapp?: string;
  email?: string;
}

export interface QuoteItem {
  id: string;
  requestedDescription: string;
  productCode?: string;
  productName: string;
  quantity: string; // NUMERIC(14,2) decimal string, never float
  unit?: string;
  unitPrice: string; // NUMERIC(14,2) decimal string, never float
  subtotal: string; // NUMERIC(14,2) decimal string, never float
  alternatives: QuoteAlternative[];
}

export interface QuoteAlternative {
  id: string;
  code?: string;
  name: string;
  unit?: string;
  unitPrice: string; // NUMERIC(14,2) decimal string, never float
  recommendationType?: 'EQUIVALENT' | 'PREMIUM' | 'ECONOMY';
  selectable: boolean;
}

export interface QuoteDiscount {
  description: string;
  amount: string; // NUMERIC(14,2) decimal string, never float
}

// --- Mappers ---

function mapSupplier(raw: SupplierRaw): Supplier {
  return {
    name: raw.name,
    legalName: raw.legal_name,
    taxId: raw.tax_id,
    brandColor: raw.brand_color,
    logoUrl: absoluteLogoUrl(raw.logo_url),
  };
}

function mapItem(raw: QuoteItemRaw): QuoteItem {
  return {
    id: raw.id,
    requestedDescription: raw.requested_description,
    productCode: raw.product_code,
    productName: raw.product_name,
    quantity: raw.quantity,
    unit: raw.unit,
    unitPrice: raw.unit_price,
    subtotal: raw.subtotal,
    alternatives: raw.alternatives.map(mapAlternative),
  };
}

function mapAlternative(raw: QuoteAlternativeRaw): QuoteAlternative {
  return {
    id: raw.id,
    code: raw.code,
    name: raw.name,
    unit: raw.unit,
    unitPrice: raw.unit_price,
    recommendationType: raw.recommendation_type,
    selectable: raw.selectable,
  };
}

function mapQuotePayload(raw: QuotePayloadRaw): QuotePayload {
  return {
    reference: raw.reference,
    versionNumber: raw.version_number,
    approvedAt: raw.approved_at,
    currency: raw.currency,
    supplier: mapSupplier(raw.supplier),
    branch: {
      name: raw.branch.name,
      address: raw.branch.address,
      whatsapp: raw.branch.whatsapp,
      email: raw.branch.email,
    },
    customerName: raw.customer.name,
    items: raw.items.map(mapItem),
    discounts: raw.discounts.map((discount) => ({
      description: discount.description,
      amount: discount.amount,
    })),
    total: raw.total,
    validityNote: raw.validity_note,
  };
}

function mapPublicQuoteSend(raw: PublicQuoteSendRaw): PublicQuoteSend {
  return {
    // Anything the wire adds later reads as expired rather than rendering a quote we cannot word.
    status: raw.status === 'ACTIVE' || raw.status === 'UNAVAILABLE' ? raw.status : 'EXPIRED',
    expiresAt: raw.expires_at,
    quote: raw.quote ? mapQuotePayload(raw.quote) : undefined,
    message: raw.message,
    pdfUrl: raw.pdf_url,
    customerStatus: raw.customer_status as CustomerActionType | undefined,
    ...(raw.accepted_version ? { acceptedVersion: true } : {}),
    ...(raw.in_review ? { inReview: true } : {}),
  };
}

/*
 * An account that uploaded its logo stores the API's own public path, while one that pasted a URL
 * stores that URL whole. Only the first needs the API's origin in front of it, and the browser is
 * what loads either.
 */
function absoluteLogoUrl(stored: string | undefined): string | undefined {
  if (!stored) return undefined;
  return stored.startsWith('/') ? `${API_URL}${stored}` : stored;
}

// --- API functions ---

// Returns null for a token the API does not know, which the page renders as its 404.
export async function getPublicQuoteByToken(token: string): Promise<PublicQuoteSend | null> {
  const response = await customerFetch(`${PUBLIC_QUOTE_PATH}/${encodeURIComponent(token)}`, {
    method: 'GET',
    headers: { Accept: 'application/json' },
    cache: 'no-store',
  });
  if (response.status === 404) return null;
  if (!response.ok) throw new Error(`public quote read failed with ${response.status}`);
  return mapPublicQuoteSend((await response.json()) as PublicQuoteSendRaw);
}

// Records that the customer saw the quote; false when the API refused or could not be reached.
export async function markPublicQuoteViewed(token: string): Promise<boolean> {
  const response = await customerFetch(`${PUBLIC_QUOTE_PATH}/${encodeURIComponent(token)}/viewed`, {
    method: 'POST',
    cache: 'no-store',
  });
  return response.ok;
}

// PublicQuoteActionError carries the HTTP status and the API's error code behind a refused customer
// response, so the app route can forward the right shape instead of guessing from a message string.
export class PublicQuoteActionError extends Error {
  readonly status: number;
  readonly code?: string;

  constructor(status: number, code?: string) {
    super(`public quote action failed with ${status}`);
    this.status = status;
    this.code = code;
  }
}

// PublicQuoteSelectionPreviewError retains the backend refusal for the same-origin proxy route.
export class PublicQuoteSelectionPreviewError extends Error {
  readonly status: number;

  constructor(status: number) {
    super(`public quote selection preview failed with ${status}`);
    this.status = status;
  }
}

// Prices a tentative selection with the same frozen rules the final acceptance will use.
export async function previewPublicQuoteSelection(
  token: string,
  selections: PublicQuoteAlternativeSelection[],
): Promise<PublicQuoteSelectionPreview> {
  const response = await customerFetch(
    `${PUBLIC_QUOTE_PATH}/${encodeURIComponent(token)}/preview`,
    {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
      body: JSON.stringify({
        selections: selections.map((selection) => ({
          item_id: selection.itemId,
          alternative_id: selection.alternativeId,
        })),
      }),
      cache: 'no-store',
    },
  );
  if (!response.ok) throw new PublicQuoteSelectionPreviewError(response.status);
  const raw = (await response.json()) as PublicQuoteSelectionPreviewRaw;
  return { quote: mapQuotePayload(raw.quote), subtotal: raw.subtotal };
}

/*
 * Records the customer's deliberate answer on the frozen version. Like the read above this is
 * server-only and unauthenticated: the token in the URL is the access control. The API treats a
 * repeated answer for the same send as a replay, so this is safe for the component to call twice
 * on a flaky first response.
 */
export async function submitPublicQuoteAction(
  token: string,
  action: PublicQuoteAction,
): Promise<PublicQuoteActionResult> {
  const response = await customerFetch(`${PUBLIC_QUOTE_PATH}/${encodeURIComponent(token)}/action`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
    body: JSON.stringify({
      type: action.type,
      message: action.message,
      selections: action.selections?.map((selection) => ({
        item_id: selection.itemId,
        alternative_id: selection.alternativeId,
      })),
    }),
    cache: 'no-store',
  });
  if (!response.ok) {
    const body = (await response.json().catch(() => null)) as { code?: unknown } | null;
    throw new PublicQuoteActionError(
      response.status,
      typeof body?.code === 'string' ? body.code : undefined,
    );
  }
  const raw = (await response.json()) as PublicQuoteActionResultRaw;
  return {
    customerStatus: raw.customer_status as CustomerActionType,
    createdAt: raw.created_at,
    quoteStatus: raw.quote_status,
    total: raw.total,
  };
}
