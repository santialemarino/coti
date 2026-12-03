import { throwApiError } from '@/lib/api/errors';
import type {
  CreateDiscountBody,
  FileRfqDraftResponse,
  QuoteDeliveryMode,
  QuoteDeliveryPreset,
  QuoteDeliveryPresetSource,
  QuoteDiscountResponse,
  QuoteFollowupDraftResponse,
  QuoteItemAlternativeResponse,
  QuoteItemResponse,
  QuoteReactivationMode,
  QuoteResponse,
  QuoteSendBody,
  QuoteSendResponse,
  QuoteVersionResponse,
  RfqDetailResponse,
  RfqListItem,
  RfqRecord,
  UpdateDiscountBody,
} from '@/lib/api/rfqs';
import { mapListItem, mapRfqDetail } from '@/lib/api/rfqs';

// One catalog alternative the API added to an empty slot, with the quote item it belongs to.
export interface FilledRecommendation {
  itemId: string;
  alternative: QuoteItemAlternativeResponse;
}

/*
 * Fills every empty economy and premium slot of the quote from the catalog, unapproved. Slots the
 * seller already decided are never replaced, so it is safe to run again after editing lines.
 */
export async function fillQuoteRecommendations(
  quoteId: string,
  branchId: string,
): Promise<FilledRecommendation[]> {
  const response = await fetch(`/api/quotes/${quoteId}/recommendations/fill`, {
    method: 'POST',
    headers: branchHeaders(branchId, true),
    body: '{}',
    cache: 'no-store',
  });
  if (!response.ok) await throwApiError(response);
  const body = (await response.json()) as {
    items: { item_id: string; alternative: QuoteItemAlternativeResponse }[];
  };
  return body.items.map((item) => ({ itemId: item.item_id, alternative: item.alternative }));
}

interface CreateRfqBody {
  replaces_failed_rfq_id?: string;
  client_label?: string | null;
  work_type?: string | null;
  seller_id?: string | null;
  items: {
    product_id?: string | null;
    requested_description: string;
    quantity: string;
    unit?: string | null;
  }[];
}

export interface CreateRfqResponse {
  rfq: {
    id: string;
    branch_id: string;
    client_label: string | null;
    channel_id: string;
    raw_text: string | null;
    status: string;
    work_type: string | null;
    received_at: string;
    created_at: string;
  };
  quote: {
    id: string;
    number: number;
    branch_id: string;
    rfq_id: string;
    seller_id: string | null;
    current_version_id: string | null;
    current_status: string;
    created_at: string;
    updated_at: string;
  };
}

/*
 * Client-side RFQ creation. Posts to the internal BFF route that reads the
 * session and branch cookies server-side and forwards them as auth headers.
 * This module has no server-only imports and is safe to use from Client Components.
 */
export async function createRfq(
  body: CreateRfqBody,
  branchId?: string,
): Promise<CreateRfqResponse> {
  const response = await fetch('/api/rfqs', {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      ...(branchId ? { 'X-Branch-Id': branchId } : {}),
    },
    body: JSON.stringify(body),
    cache: 'no-store',
  });

  if (!response.ok) {
    await throwApiError(response);
  }

  return response.json() as Promise<CreateRfqResponse>;
}

export interface FileRfqDraftFields {
  channelId: string;
  clientLabel?: string;
  workType?: string;
  note?: string;
}

/*
 * Run an order that arrived as a file through the AI pipeline. The API reads the file — a
 * photo, a PDF, a spreadsheet or a voice note — stores it against the RFQ, and answers with
 * the same seller-reviewable draft the text flow produces.
 */
export async function createFileRfqDraft(
  file: File,
  fields: FileRfqDraftFields,
  branchId: string | null,
): Promise<FileRfqDraftResponse> {
  const body = new FormData();
  body.set('file', file);
  body.set('channel_id', fields.channelId);
  if (fields.clientLabel) body.set('client_label', fields.clientLabel);
  if (fields.workType) body.set('work_type', fields.workType);
  if (fields.note) body.set('note', fields.note);

  const response = await fetch('/api/rfqs/file-drafts', {
    method: 'POST',
    headers: branchId ? { 'X-Branch-Id': branchId } : undefined,
    body,
    cache: 'no-store',
  });

  if (!response.ok) {
    await throwApiError(response);
  }
  return response.json() as Promise<FileRfqDraftResponse>;
}

export async function dismissRfqNameSuggestion(rfqId: string, branchId: string): Promise<void> {
  const response = await fetch(`/api/rfqs/${encodeURIComponent(rfqId)}/name-suggestion/dismiss`, {
    method: 'POST',
    headers: branchHeaders(branchId),
  });
  if (!response.ok) await throwApiError(response);
}

// The queue read again from the browser; archived orders come down only when asked for.
export type QueueRead =
  | { unchanged: true }
  | { unchanged: false; records: RfqRecord[]; etag: string | null };

export async function fetchQueue(includeArchived = false, etag?: string): Promise<QueueRead> {
  const path = includeArchived ? '/api/rfqs?include_archived=true' : '/api/rfqs';
  const response = await fetch(path, {
    method: 'GET',
    cache: 'no-store',
    headers: etag ? { 'If-None-Match': etag } : undefined,
  });
  if (response.status === 304 && etag) return { unchanged: true };
  if (!response.ok) {
    await throwApiError(response);
  }
  const items = (await response.json()) as RfqListItem[] | null;
  return {
    unchanged: false,
    records: (items ?? []).map(mapListItem),
    etag: response.headers.get('ETag'),
  };
}

/*
 * Client-side RFQ detail fetch. Calls the internal BFF route that reads the
 * session and branch cookies server-side and forwards them as auth headers.
 */
export async function fetchRfqDetail(id: string): Promise<RfqDetailResponse> {
  const response = await fetch(`/api/rfqs/${id}`, {
    method: 'GET',
    cache: 'no-store',
  });

  if (!response.ok) {
    await throwApiError(response);
  }

  return mapRfqDetail(await response.json());
}

/*
 * The branch a write is scoped to. An order belongs to exactly one branch, and the header
 * switcher is a filter over the list — it sits on "todas las sucursales" by default — so a
 * screen acting on one order names that order's branch instead of the current filter.
 */
function branchHeaders(branchId: string, json = false): Record<string, string> {
  return {
    'X-Branch-Id': branchId,
    ...(json ? { 'Content-Type': 'application/json' } : {}),
  };
}

/*
 * Claim an unassigned order for the signed-in seller. The backend answers 409
 * when a peer took it first; the caller surfaces that as a conflict toast.
 */
export async function assignRfqSeller(rfqId: string, branchId?: string): Promise<QuoteResponse> {
  const response = await fetch(`/api/rfqs/${rfqId}/assign`, {
    method: 'POST',
    headers: branchId ? branchHeaders(branchId) : undefined,
    cache: 'no-store',
  });

  if (!response.ok) {
    await throwApiError(response);
  }
  return response.json() as Promise<QuoteResponse>;
}

/*
 * Admin steering of an order's owner: seller_id names the seller to put on the order, or null
 * clears the assignment. The backend is admin-only and refuses a seller who does not serve the
 * order's own branch.
 */
export async function setRfqSeller(rfqId: string, sellerId: string | null): Promise<QuoteResponse> {
  const response = await fetch(`/api/rfqs/${rfqId}/seller`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ seller_id: sellerId }),
    cache: 'no-store',
  });

  if (!response.ok) {
    await throwApiError(response);
  }
  return response.json() as Promise<QuoteResponse>;
}

/*
 * Archive an order out of the queue, or put it back. Archivado is a flag on the quote, not a
 * lifecycle state, so both directions leave the order's real status untouched.
 *
 * Branch-scoped like every other quote write: the header switcher sits on "todas las sucursales" by
 * default, and a write that arrives without a branch is refused — so the row names its own.
 */
export async function setQuoteArchived(
  quoteId: string,
  archived: boolean,
  branchId: string,
): Promise<void> {
  const response = await fetch(`/api/quotes/${quoteId}/archive`, {
    method: archived ? 'POST' : 'DELETE',
    headers: branchHeaders(branchId),
    cache: 'no-store',
  });

  if (!response.ok) {
    await throwApiError(response);
  }
}

// Marks an accepted sale paid, or takes the mark back. A fact on the sale, never a status change.
export async function setQuotePaid(
  quoteId: string,
  paid: boolean,
  branchId: string,
): Promise<QuoteResponse> {
  const response = await fetch(`/api/quotes/${encodeURIComponent(quoteId)}/payment`, {
    method: paid ? 'POST' : 'DELETE',
    headers: branchHeaders(branchId),
    cache: 'no-store',
  });
  if (!response.ok) await throwApiError(response);
  return (await response.json()) as QuoteResponse;
}

// Marks an accepted sale as needing no invoice, or puts it back to wait for one.
export async function setInvoiceWaived(
  quoteId: string,
  waived: boolean,
  branchId: string,
): Promise<QuoteResponse> {
  const response = await fetch(`/api/quotes/${encodeURIComponent(quoteId)}/invoice-waiver`, {
    method: waived ? 'POST' : 'DELETE',
    headers: branchHeaders(branchId),
    cache: 'no-store',
  });
  if (!response.ok) await throwApiError(response);
  return (await response.json()) as QuoteResponse;
}

// Settles the chosen ambiguous lines with their proposed products; returns the lines it settled.
export async function confirmSuggestedItems(
  quoteId: string,
  itemIds: string[],
  branchId: string,
): Promise<string[]> {
  const response = await fetch(
    `/api/quotes/${encodeURIComponent(quoteId)}/items/confirm-suggested`,
    {
      method: 'POST',
      headers: branchHeaders(branchId, true),
      body: JSON.stringify({ item_ids: itemIds }),
      cache: 'no-store',
    },
  );
  if (!response.ok) await throwApiError(response);
  const body = (await response.json()) as { item_ids: string[] };
  return body.item_ids;
}

// Records that the seller already wrote to the client outside Coti, which clears the follow-up.
export async function markClientContacted(quoteId: string, branchId: string): Promise<void> {
  const response = await fetch(`/api/quotes/${encodeURIComponent(quoteId)}/contacted`, {
    method: 'POST',
    headers: branchHeaders(branchId, true),
    body: '{}',
    cache: 'no-store',
  });
  if (!response.ok) await throwApiError(response);
}

/*
 * Patch an editable quote item. Only provided fields are written.
 */
export async function updateQuoteItem(
  quoteId: string,
  itemId: string,
  branchId: string,
  body: {
    product_id?: string | null;
    requested_description?: string;
    quantity?: string;
    unit?: string | null;
    unit_price_snapshot?: string;
    // Settles a flagged line on the product it already carries.
    confirm_match?: boolean;
  },
): Promise<QuoteItemResponse> {
  const response = await fetch(`/api/quotes/${quoteId}/items/${itemId}`, {
    method: 'PATCH',
    headers: branchHeaders(branchId, true),
    body: JSON.stringify(body),
    cache: 'no-store',
  });

  if (!response.ok) {
    await throwApiError(response);
  }
  return response.json() as Promise<QuoteItemResponse>;
}

/*
 * Delete a draft quote item.
 */
export async function deleteQuoteItem(
  quoteId: string,
  itemId: string,
  branchId: string,
): Promise<void> {
  const response = await fetch(`/api/quotes/${quoteId}/items/${itemId}`, {
    method: 'DELETE',
    headers: branchHeaders(branchId),
    cache: 'no-store',
  });

  if (!response.ok) {
    await throwApiError(response);
  }
}

/*
 * Add a new item to a draft quote version.
 */
export async function addQuoteItem(
  quoteId: string,
  branchId: string,
  body: {
    product_id?: string | null;
    requested_description: string;
    quantity: string;
    unit?: string | null;
  },
): Promise<QuoteItemResponse> {
  const response = await fetch(`/api/quotes/${quoteId}/items`, {
    method: 'POST',
    headers: branchHeaders(branchId, true),
    body: JSON.stringify(body),
    cache: 'no-store',
  });

  if (!response.ok) {
    await throwApiError(response);
  }
  return response.json() as Promise<QuoteItemResponse>;
}

export async function deleteQuoteRecommendation(
  quoteId: string,
  itemId: string,
  alternativeId: string,
  branchId: string,
): Promise<void> {
  const response = await fetch(
    `/api/quotes/${quoteId}/items/${itemId}/alternatives/${alternativeId}`,
    { method: 'DELETE', headers: branchHeaders(branchId), cache: 'no-store' },
  );
  if (!response.ok) await throwApiError(response);
}

/*
 * Controls which price-qualified product alternatives are carried into the customer's frozen
 * offer. The API owns the immutable-version guard and validates the alternative's catalog identity.
 */
export async function updateQuoteAlternativeApproval(
  quoteId: string,
  itemId: string,
  alternativeId: string,
  branchId: string,
  approvedBySeller: boolean,
): Promise<QuoteItemAlternativeResponse> {
  const response = await fetch(
    `/api/quotes/${quoteId}/items/${itemId}/alternatives/${alternativeId}`,
    {
      method: 'PATCH',
      headers: branchHeaders(branchId, true),
      body: JSON.stringify({ approved_by_seller: approvedBySeller }),
      cache: 'no-store',
    },
  );

  if (!response.ok) {
    await throwApiError(response);
  }
  return response.json() as Promise<QuoteItemAlternativeResponse>;
}

/*
 * Replaces one commercial recommendation slot on a priced line. The seller may keep the choice
 * local to this quote or make it the default relation in the account catalog.
 */
export async function setQuoteItemRecommendation(
  quoteId: string,
  itemId: string,
  recommendationType: 'ECONOMY' | 'PREMIUM',
  branchId: string,
  body: { product_id: string; save_to_catalog: boolean },
): Promise<QuoteItemAlternativeResponse> {
  const response = await fetch(
    `/api/quotes/${quoteId}/items/${itemId}/recommendations/${recommendationType}`,
    {
      method: 'PUT',
      headers: branchHeaders(branchId, true),
      body: JSON.stringify(body),
      cache: 'no-store',
    },
  );

  if (!response.ok) {
    await throwApiError(response);
  }
  return response.json() as Promise<QuoteItemAlternativeResponse>;
}

/*
 * Generate (price) a draft quote. Calls the existing accept-materials endpoint.
 */
export async function generateQuote(
  quoteId: string,
  branchId: string,
): Promise<{ quote: QuoteResponse; version: QuoteVersionResponse; items: QuoteItemResponse[] }> {
  const response = await fetch(`/api/quotes/${quoteId}/generate`, {
    method: 'POST',
    headers: branchHeaders(branchId),
    cache: 'no-store',
  });

  if (!response.ok) {
    await throwApiError(response);
  }
  return response.json();
}

/*
 * Add a seller-typed discount. The backend computes the amount from the rule (action_type + value +
 * scope + item_ids) and recomputes the version total.
 */
export async function addDiscount(
  quoteId: string,
  branchId: string,
  body: CreateDiscountBody,
): Promise<QuoteDiscountResponse> {
  const response = await fetch(`/api/quotes/${quoteId}/discounts`, {
    method: 'POST',
    headers: branchHeaders(branchId, true),
    body: JSON.stringify(body),
    cache: 'no-store',
  });

  if (!response.ok) {
    await throwApiError(response);
  }
  return response.json() as Promise<QuoteDiscountResponse>;
}

/*
 * Patch a discount application. Only present fields are written; a suppression toggle leaves
 * the amount alone.
 */
export async function updateDiscount(
  quoteId: string,
  discountId: string,
  branchId: string,
  body: UpdateDiscountBody,
): Promise<QuoteDiscountResponse> {
  const response = await fetch(`/api/quotes/${quoteId}/discounts/${discountId}`, {
    method: 'PATCH',
    headers: branchHeaders(branchId, true),
    body: JSON.stringify(body),
    cache: 'no-store',
  });

  if (!response.ok) {
    await throwApiError(response);
  }
  return response.json() as Promise<QuoteDiscountResponse>;
}

/*
 * Delete a MANUAL_SELLER discount for good. The backend refuses deleting an engine-applied
 * discount; those are suppressed instead.
 */
export async function deleteDiscount(
  quoteId: string,
  discountId: string,
  branchId: string,
): Promise<void> {
  const response = await fetch(`/api/quotes/${quoteId}/discounts/${discountId}`, {
    method: 'DELETE',
    headers: branchHeaders(branchId),
    cache: 'no-store',
  });

  if (!response.ok) {
    await throwApiError(response);
  }
}

/*
 * Deliver an approved quote to its client. The API freezes the version, always attempts
 * WhatsApp with the public link, and attempts email independently when an address is given —
 * each destination reports its own outcome, so a failed one does not hide a delivered one.
 */
export async function sendQuote(
  quoteId: string,
  branchId: string,
  body: QuoteSendBody,
  idempotencyKey: string = crypto.randomUUID(),
  review?: { revision: number; versionId: string },
): Promise<QuoteSendResponse> {
  const response = await fetch(`/api/quotes/${quoteId}/sends`, {
    method: 'POST',
    headers: {
      ...branchHeaders(branchId, true),
      'Idempotency-Key': idempotencyKey,
      ...(review ? { 'If-Match': JSON.stringify(String(review.revision)) } : {}),
    },
    body: JSON.stringify({
      mode: body.mode,
      version_id: review?.versionId,
      recipient_phone: body.recipient_phone,
      recipient_phones: body.recipientPhones,
      recipient_emails: body.recipientEmails,
      other_channels_only: body.otherChannelsOnly,
      followup_message: body.followupMessage,
      email_delivery: body.email_delivery,
      expiry_days: body.expiry_days,
      ...(body.clientAssociation
        ? {
            client_association: {
              tax_id: body.clientAssociation.taxId,
              client_id: body.clientAssociation.clientId,
              new_client: body.clientAssociation.newClient,
              tag_ids: body.clientAssociation.tagIds,
            },
          }
        : {}),
    }),
    cache: 'no-store',
  });

  if (!response.ok) {
    await throwApiError(response);
  }
  return response.json() as Promise<QuoteSendResponse>;
}

// Read what a send dialog preselects for mode; clientId is the client chosen in the dialog.
export async function fetchDeliveryPreset(
  quoteId: string,
  branchId: string,
  mode: QuoteDeliveryMode,
  clientId?: string | null,
): Promise<QuoteDeliveryPreset> {
  const qs = new URLSearchParams({ mode });
  if (clientId) qs.append('client_id', clientId);
  const response = await fetch(`/api/quotes/${quoteId}/delivery-preset?${qs}`, {
    headers: branchHeaders(branchId),
    cache: 'no-store',
  });

  if (!response.ok) {
    await throwApiError(response);
  }
  const raw = (await response.json()) as {
    source: QuoteDeliveryPresetSource;
    phones: string[] | null;
    emails: string[] | null;
    used_phones: string[] | null;
    used_emails: string[] | null;
  };
  return {
    source: raw.source,
    phones: raw.phones ?? [],
    emails: raw.emails ?? [],
    usedPhones: raw.used_phones ?? [],
    usedEmails: raw.used_emails ?? [],
  };
}

function quoteReviewHeaders(branchId: string, revision?: number) {
  const headers = new Headers(branchHeaders(branchId, true));
  if (revision !== undefined) headers.set('If-Match', '"' + revision + '"');
  return headers;
}

// Record an offline customer outcome from the seller workspace.
export async function transitionQuote(
  quoteId: string,
  branchId: string,
  status: 'ACCEPTED' | 'REJECTED',
  revision?: number,
): Promise<QuoteResponse> {
  const response = await fetch(`/api/quotes/${quoteId}/transition`, {
    method: 'POST',
    headers: quoteReviewHeaders(branchId, revision),
    body: JSON.stringify({ status }),
    cache: 'no-store',
  });

  if (!response.ok) {
    await throwApiError(response);
  }
  return response.json() as Promise<QuoteResponse>;
}

// Draft a fresh follow-up message for a sent quote; nothing is sent or stored.
export async function draftQuoteFollowup(
  quoteId: string,
  branchId: string,
): Promise<QuoteFollowupDraftResponse> {
  const response = await fetch(`/api/quotes/${quoteId}/followup-draft`, {
    method: 'POST',
    headers: branchHeaders(branchId),
    cache: 'no-store',
  });

  if (!response.ok) {
    await throwApiError(response);
  }
  const raw = (await response.json()) as { message: string; template_configured: boolean };
  return { message: raw.message, templateConfigured: raw.template_configured };
}

// Reset a change-requested draft to the version the customer last received.
export async function discardAIChanges(
  quoteId: string,
  branchId: string,
): Promise<QuoteVersionResponse> {
  const response = await fetch(`/api/quotes/${quoteId}/discard-ai-changes`, {
    method: 'POST',
    headers: branchHeaders(branchId),
    cache: 'no-store',
  });

  if (!response.ok) {
    await throwApiError(response);
  }
  return response.json() as Promise<QuoteVersionResponse>;
}

// Send a batch of customer messages that ran out of attempts back to the AI's queue.
export async function retryConversationBatch(
  quoteId: string,
  batchId: string,
  branchId: string,
): Promise<void> {
  const response = await fetch(`/api/quotes/${quoteId}/message-batches/${batchId}/retry`, {
    method: 'POST',
    headers: branchHeaders(branchId),
    cache: 'no-store',
  });

  if (!response.ok) {
    await throwApiError(response);
  }
}

// Reopen a closed quote with its frozen version or a newly editable one.
export async function reactivateQuote(
  quoteId: string,
  branchId: string,
  mode: QuoteReactivationMode,
  revision?: number,
): Promise<QuoteResponse> {
  const response = await fetch(`/api/quotes/${quoteId}/reactivate`, {
    method: 'POST',
    headers: quoteReviewHeaders(branchId, revision),
    body: JSON.stringify({ mode }),
    cache: 'no-store',
  });

  if (!response.ok) {
    await throwApiError(response);
  }
  return response.json() as Promise<QuoteResponse>;
}

// Settle an acceptance read from the customer's reply: confirm it, or take it back to sent.
export async function settleReplyAcceptance(
  quoteId: string,
  branchId: string,
  action: 'confirm' | 'undo',
): Promise<QuoteResponse> {
  const response = await fetch(`/api/quotes/${quoteId}/acceptance/${action}`, {
    method: 'POST',
    headers: branchHeaders(branchId),
    cache: 'no-store',
  });

  if (!response.ok) {
    await throwApiError(response);
  }
  return response.json() as Promise<QuoteResponse>;
}

// Accept the version the customer received, discarding the open draft of a change request.
export async function acceptSentVersion(quoteId: string, branchId: string): Promise<QuoteResponse> {
  const response = await fetch(`/api/quotes/${quoteId}/accept-sent-version`, {
    method: 'POST',
    headers: branchHeaders(branchId),
    cache: 'no-store',
  });

  if (!response.ok) {
    await throwApiError(response);
  }
  return response.json() as Promise<QuoteResponse>;
}

// Dismiss a sent quote's replies that changed nothing until the customer writes again.
// seenUntil is the newest reply the seller saw; one recorded after it stays unread.
export async function readCustomerReply(
  quoteId: string,
  branchId: string,
  seenUntil: string,
): Promise<void> {
  const response = await fetch(`/api/quotes/${quoteId}/customer-reply/read`, {
    method: 'POST',
    headers: branchHeaders(branchId, true),
    body: JSON.stringify({ seen_until: seenUntil }),
    cache: 'no-store',
  });

  if (!response.ok) {
    await throwApiError(response);
  }
}

// --- Combo suggestions ---

interface ComboItemRaw {
  product_id: string;
  quantity: string;
  product_code: string | null;
  product_name: string;
  product_unit: string | null;
}

export interface ComboSuggestionRaw {
  combo_id: string;
  name: string;
  description: string | null;
  present: ComboItemRaw[];
  missing: ComboItemRaw[];
}

export interface ComboSuggestionItem {
  productId: string;
  quantity: string;
  productCode: string | null;
  productName: string;
  productUnit: string | null;
}

export interface ComboSuggestion {
  comboId: string;
  name: string;
  description: string | null;
  present: ComboSuggestionItem[];
  missing: ComboSuggestionItem[];
}

function mapComboItem(raw: ComboItemRaw): ComboSuggestionItem {
  return {
    productId: raw.product_id,
    quantity: raw.quantity,
    productCode: raw.product_code,
    productName: raw.product_name,
    productUnit: raw.product_unit,
  };
}

// The combos the priced quote holds part of, with what each still lacks.
export async function fetchComboSuggestions(
  quoteId: string,
  branchId: string,
): Promise<ComboSuggestion[]> {
  const response = await fetch(`/api/quotes/${quoteId}/combo-suggestions`, {
    method: 'GET',
    headers: branchHeaders(branchId),
    cache: 'no-store',
  });
  if (!response.ok) await throwApiError(response);
  const body = (await response.json()) as { items: ComboSuggestionRaw[] };
  return body.items.map(mapComboSuggestion);
}

export function mapComboSuggestion(raw: ComboSuggestionRaw): ComboSuggestion {
  return {
    comboId: raw.combo_id,
    name: raw.name,
    description: raw.description,
    present: raw.present.map(mapComboItem),
    missing: raw.missing.map(mapComboItem),
  };
}

// Adds a suggested combo's missing products as priced lines; returns the lines added.
export async function addComboItems(
  quoteId: string,
  comboId: string,
  branchId: string,
): Promise<QuoteItemResponse[]> {
  const response = await fetch(`/api/quotes/${quoteId}/combo-suggestions/${comboId}/add`, {
    method: 'POST',
    headers: branchHeaders(branchId, true),
    body: '{}',
    cache: 'no-store',
  });
  if (!response.ok) await throwApiError(response);
  const body = (await response.json()) as { items: QuoteItemResponse[] };
  return body.items;
}

// Moves what later WhatsApp messages added to an order into a new order; returns its ID.
export async function readHeldMaterial(rfqId: string, branchId: string, seenThrough: string) {
  const response = await fetch('/api/rfqs/' + rfqId + '/held-material/read', {
    method: 'POST',
    headers: branchHeaders(branchId, true),
    body: JSON.stringify({ seen_through: seenThrough }),
    cache: 'no-store',
  });
  if (!response.ok) await throwApiError(response);
}

export async function splitAppendedRfq(rfqId: string, branchId: string): Promise<string> {
  const response = await fetch(`/api/rfqs/${encodeURIComponent(rfqId)}/split-appended`, {
    method: 'POST',
    headers: branchHeaders(branchId, true),
    body: '{}',
    cache: 'no-store',
  });
  if (!response.ok) await throwApiError(response);
  const body = (await response.json()) as { rfq_id: string };
  return body.rfq_id;
}

export async function setFailedRfqArchived(
  rfqId: string,
  archived: boolean,
  branchId: string,
): Promise<void> {
  const response = await fetch(`/api/rfqs/${encodeURIComponent(rfqId)}/archive`, {
    method: 'PUT',
    headers: branchHeaders(branchId, true),
    body: JSON.stringify({ archived }),
    cache: 'no-store',
  });
  if (!response.ok) await throwApiError(response);
}
