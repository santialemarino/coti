import type { HandlerStrategy } from '@/lib/constants/conversation';

/*
 * The statuses a seller sees and reasons about. DRAFT is deliberately absent: it is an internal
 * quote_state while the RFQ is still GENERATED, never a visible business state (see
 * docs/internal/domain/estados.md). The wire may still carry it, so every binding point shoves it
 * through normalizeRfqStatus.
 */
export type RfqStatus =
  | 'RECEIVED'
  | 'FAILED'
  | 'GENERATED'
  | 'QUOTED'
  | 'SENT'
  | 'CHANGE_REQUESTED'
  | 'ACCEPTED'
  | 'REJECTED';

/*
 * The backend merges quote.current_status into the RFQ status it hands back, so a raw response can
 * say DRAFT while the seller sees GENERATED. Normalize at the display boundary: DRAFT collapses onto
 * GENERATED, everything else passes through untouched.
 */
export function normalizeRfqStatus(status: string): RfqStatus {
  const upper = status.toUpperCase();
  if (upper === 'DRAFT' || upper === 'GENERATED') return 'GENERATED';
  return upper as RfqStatus;
}

// The channel a request arrived through; an icon and an i18n label hang off each value.
export type RfqChannel = 'whatsapp' | 'email' | 'webapp' | 'manual_entry';

export interface RfqRecord {
  revision?: number;
  id: string;
  quoteNumber: number | null;
  client: string;
  createdAt: string;
  waitingSince: string;
  lastActivityAt: string;
  stale: boolean;
  channel: RfqChannel;
  seller: string;
  // The resolved seller user id; null when the quote has none assigned yet.
  sellerId: string | null;
  branch: string;
  branchId: string;
  // The quote the order produced; null until it has one. Archiving is keyed on it.
  quoteId: string | null;
  itemCount: number;
  // Lines of the current version that matching left for the seller to settle.
  reviewCount: number;
  /*
   * Decimal string, the wire format money travels as (NUMERIC(14,2)); currency is per-account.
   * Absent until the quote exists — an uncotized request has no amount to show.
   */
  total?: string;
  status: RfqStatus;
  // Backend-set flag: the seller must chase this quote; it surfaces first and is highlighted.
  needsFollowup: boolean;
  // When the flag was raised; null while the quote is not flagged.
  followupFlaggedAt: string | null;
  processing?: boolean;
  archived?: boolean;
  // When the sale was marked paid; null while it is not.
  paidAt: string | null;
  // When it was marked as needing no invoice; null while it is not.
  invoiceWaivedAt: string | null;
  // Whether an issued invoice no credit note cancelled stands for the sale.
  invoiced: boolean;
  // Whether a voucher of the sale still waits for ARCA, so no second one is offered.
  invoicePending: boolean;
  // Accepted, paid, and invoiced or waived (or the account does not invoice), as the API derives it.
  saleComplete: boolean;
  // An acceptance read from the customer's reply that waits for the seller's confirmation.
  acceptanceUnconfirmed?: boolean;
  unreadHeldMaterialAt?: string | null;
  // The latest unread reply that left a sent quote as it was; null when there is none.
  customerReply?: CustomerReply | null;
  // When the customer first saw a delivery of the quote; null until they did.
  viewedAt?: string | null;
  // When the latest sent delivery expires; null until one was sent.
  expiresAt?: string | null;
  // How the latest message carrying the quote went; null until one was sent.
  lastDeliveryStatus?: SendTrackingStatus | null;
}

export type SendTrackingStatus = 'PENDING' | 'SENT' | 'DELIVERED' | 'VIEWED' | 'FAILED';

// The reasons a reply that changed nothing is recorded under.
export type CustomerReplyReason = Extract<
  HandlerNoMatchReason,
  'CUSTOMER_ACCEPTS' | 'CUSTOMER_REJECTS' | 'CUSTOMER_QUESTION' | 'NO_REQUEST'
>;

// What the backend made of an acceptance read from a reply; a sent quote only carries SIGNAL.
export type ReplyAcceptance = 'AUTOMATIC' | 'UNCONFIRMED' | 'SIGNAL';

export interface CustomerReply {
  reason: CustomerReplyReason;
  replyAcceptance: ReplyAcceptance | null;
  createdAt: string;
}

interface CustomerReplyRaw {
  reason: CustomerReplyReason;
  reply_acceptance: ReplyAcceptance | null;
  created_at: string;
}

// Raw shape returned by GET /v1/rfqs; mapListItem turns it into an RfqRecord.
export interface RfqListItem {
  revision?: number;
  id: string;
  quote_number: number | null;
  client: string | null;
  created_at: string;
  waiting_since: string;
  last_activity_at: string;
  stale: boolean;
  channel: string;
  seller_id: string | null;
  seller: string;
  branch: string;
  branch_id: string;
  quote_id: string | null;
  item_count: number;
  review_count: number;
  total: string | null;
  status: string;
  needs_followup: boolean;
  followup_flagged_at: string | null;
  archived_at: string | null;
  paid_at: string | null;
  // The name of whoever marked the sale paid.
  paid_by: string | null;
  invoice_waived_at: string | null;
  invoice_waived_by: string | null;
  invoiced: boolean;
  invoice_pending: boolean;
  sale_complete: boolean;
  acceptance_unconfirmed?: boolean;
  unread_held_material_at?: string | null;
  customer_reply?: CustomerReplyRaw | null;
  viewed_at?: string | null;
  expires_at?: string | null;
  last_delivery_status?: string | null;
}

export function mapListItem(item: RfqListItem): RfqRecord {
  return {
    id: item.id,
    revision: item.revision,
    quoteNumber: item.quote_number,
    client: item.client ?? '',
    createdAt: item.created_at,
    waitingSince: item.waiting_since,
    lastActivityAt: item.last_activity_at,
    stale: item.stale,
    channel: item.channel as RfqChannel,
    seller: item.seller,
    sellerId: item.seller_id,
    branch: item.branch,
    branchId: item.branch_id,
    quoteId: item.quote_id,
    itemCount: item.item_count,
    reviewCount: item.review_count,
    total: item.total ?? undefined,
    status: normalizeRfqStatus(item.status),
    needsFollowup: item.needs_followup,
    followupFlaggedAt: item.followup_flagged_at,
    archived: item.archived_at != null,
    paidAt: item.paid_at,
    invoiceWaivedAt: item.invoice_waived_at,
    invoiced: item.invoiced,
    invoicePending: item.invoice_pending,
    saleComplete: item.sale_complete,
    acceptanceUnconfirmed: item.acceptance_unconfirmed ?? false,
    unreadHeldMaterialAt: item.unread_held_material_at ?? null,
    customerReply: item.customer_reply
      ? {
          reason: item.customer_reply.reason,
          replyAcceptance: item.customer_reply.reply_acceptance,
          createdAt: item.customer_reply.created_at,
        }
      : null,
    viewedAt: item.viewed_at ?? null,
    expiresAt: item.expires_at ?? null,
    lastDeliveryStatus: (item.last_delivery_status as SendTrackingStatus | null) ?? null,
  };
}

const RFQ_REFERENCE_MIN_DIGITS = 2;

export function formatRfqReference(quoteNumber: number | null | undefined): string | null {
  if (quoteNumber == null) return null;
  return `#${String(quoteNumber).padStart(RFQ_REFERENCE_MIN_DIGITS, '0')}`;
}

// Raw shape returned by GET /v1/rfqs/:rfqId — the detail view projection.
export interface RfqDetailResponse {
  revision?: number;
  // The order exactly as it arrived, on every channel.
  originalText?: string;
  publicRequest?: PublicRfqRequest;
  rfq: RfqListItem;
  // The E.164 sender of the inbound WhatsApp message, used only as the editable send default.
  inbound_whatsapp_phone: string | null;
  inbound_email: string | null;
  name_suggestion?: RfqNameSuggestion;
  quote: QuoteResponse | null;
  version: QuoteVersionResponse | null;
  items: QuoteItemResponse[];
  alternatives: Record<string, QuoteItemAlternativeResponse[]>;
  rfq_status_history: RfqStatusChangeResponse[];
  quote_status_history: QuoteStatusChangeResponse[];
  deliveries: QuoteSendTrackingResponse[];
  discounts?: QuoteDiscountResponse[];
  changes_requested?: ChangeRequestDiff;
  client_actions?: ClientActionResponse[];
  conversation?: ConversationResponse;
  // The quote stands accepted on an acceptance read from the customer's reply.
  accepted_by_reply?: boolean;
  // The other open order the same sender opened shortly before or after this one.
  split_from?: SplitOrderResponse;
  // Products offered on doubtful lines that the client bought on another accepted quote.
  bought_product_ids?: string[];
  // Per line worded as an approved learned synonym, the seller corrections that taught it.
  learned_items?: Record<string, number>;
  // When a later WhatsApp message joined this order after it was drafted; the seller can split it out.
  intake_appended_at?: string;
  order_choice?: {
    status: 'WAITING';
    prompt_sent_at: string;
    expires_at: string;
    other_quote_number: number;
  };
}

export interface RfqNameSuggestion {
  name: string;
  twin_client_id?: string;
}

export interface SplitOrderResponse {
  rfq_id: string;
  quote_number: number | null;
  created_at: string;
}

interface PublicRfqDetailRaw extends RfqDetailResponse {
  public_contact?: { tax_id: string; name: string; email: string; phone?: string };
  original_text?: string;
  public_attachments?: { id: string; url: string }[];
}

export interface PublicRfqRequest {
  taxId: string;
  name: string;
  email: string;
  phone?: string;
  originalText?: string;
  attachments: { id: string; url: string }[];
}

export function mapRfqDetail(raw: PublicRfqDetailRaw): RfqDetailResponse {
  const {
    public_contact: contact,
    original_text: originalText,
    public_attachments: attachments,
    ...detail
  } = raw;
  return {
    ...detail,
    originalText,
    publicRequest: contact
      ? {
          taxId: contact.tax_id,
          name: contact.name,
          email: contact.email,
          phone: contact.phone,
          originalText,
          attachments: attachments ?? [],
        }
      : detail.publicRequest,
  };
}

export interface QuoteResponse {
  id: string;
  branch_id: string;
  client_id: string | null;
  rfq_id: string;
  seller_id: string | null;
  current_version_id: string | null;
  current_status: string;
  expires_at: string | null;
  archived_at: string | null;
  needs_followup: boolean;
  followup_flagged_at: string | null;
  created_at: string;
  updated_at: string;
  paid_at: string | null;
  paid_by_user_id: string | null;
  invoice_waived_at: string | null;
  invoice_waived_by_user_id: string | null;
  // Set while an acceptance read from the customer's reply waits for the seller.
  acceptance_unconfirmed_at?: string | null;
}

// A follow-up message drafted for the seller to edit and send themselves.
export interface QuoteFollowupDraftResponse {
  templateConfigured?: boolean;
  message: string;
}

export interface QuoteVersionResponse {
  id: string;
  quote_id: string;
  author_id: string | null;
  version_number: number;
  total: string;
  is_immutable: boolean;
  comment: string | null;
  created_at: string;
}

export type ConfidenceLevel = 'HIGH' | 'MEDIUM' | 'LOW';
export type RecommendationType = 'EQUIVALENT' | 'PREMIUM' | 'ECONOMY';

export interface QuoteItemResponse {
  id: string;
  version_id: string;
  product_id: string | null;
  product_code: string | null;
  product_name: string | null;
  product_unit: string | null;
  requested_description: string;
  quantity: string;
  unit: string | null;
  unit_price_snapshot: string | null;
  min_price_snapshot: string | null;
  subtotal: string | null;
  confidence_score: string | null;
  confidence_level: ConfidenceLevel | null;
  match_status: string;
  alternatives: QuoteItemAlternativeResponse[];
  pricing_unavailable: boolean | null;
  quantity_rationale: string | null;
  unit_mismatch: boolean;
  taught_by_seller: boolean;
  created_at: string;
}

export interface QuoteItemAlternativeResponse {
  id: string;
  product_id: string | null;
  combo_id: string | null;
  type: string;
  recommendation_type: RecommendationType | null;
  origin: string;
  rank: number;
  confidence_score: string | null;
  price_snapshot: string | null;
  approved_by_seller: boolean;
  chosen_by_client: boolean;
  code: string | null;
  canonical_name: string | null;
  unit: string | null;
}

export type DiscountScope = 'TOTAL' | 'ITEM' | 'ITEM_SET';
export type DiscountActionType = 'FIXED_AMOUNT' | 'PERCENTAGE';

export interface RfqStatusChangeResponse {
  id: string;
  rfq_id: string;
  previous_status: string | null;
  new_status: string;
  user_id: string | null;
  changed_at: string;
  created_at: string;
}

export interface QuoteStatusChangeResponse {
  id: string;
  quote_id: string;
  previous_status: string | null;
  new_status: string;
  user_id: string | null;
  changed_at: string;
  created_at: string;
}

export interface QuoteSendTrackingResponse {
  purpose?: 'QUOTE' | 'FOLLOWUP';
  id: string;
  version_id: string;
  operation_id: string;
  channel: string;
  destination: string;
  format: string;
  tracking_status: string;
  public_url: string;
  sent_at: string | null;
  expires_at: string | null;
  created_at: string;
}

// The three answers a customer can give on the public quote page, in the wire's snake_case words.
export type ClientActionType = 'ACCEPT' | 'REQUEST_CHANGE' | 'REJECT';

/*
 * One customer answer on the public page. version_number names the frozen version the client
 * actually looked at — the author of a later version needs it to know what they are responding to.
 */
export interface ClientActionResponse {
  id: string;
  version_id: string;
  version_number: number;
  type: ClientActionType;
  comment: string | null;
  created_at: string;
  // When the seller reactivated the quote after this answer; null while it stands.
  reopened_at: string | null;
}

/*
 * Returned by POST /v1/rfqs/file-drafts. Quote and version are absent when the model read no
 * material out of the file: the RFQ and the file are kept and the seller works it by hand.
 */
export interface FileRfqDraftResponse {
  rfq: { id: string; status: string };
  quote: QuoteResponse | null;
  version: QuoteVersionResponse | null;
  items: QuoteItemResponse[];
}

// Client identification for POST /v1/quotes/:quoteId/sends.
export interface SendClientSelection {
  taxId: string;
  clientId?: string;
  newClient?: { name?: string; phone?: string; email?: string };
  tagIds: string[];
}

// The seller action behind a send; the API enforces each mode's state and media.
export type QuoteDeliveryMode = 'FIRST' | 'OTHER_MEDIUM' | 'RESEND' | 'FOLLOWUP';

export type QuoteDeliveryPresetSource = 'VERSION' | 'PREVIOUS_VERSION' | 'CLIENT_LAST' | 'NONE';

// What a send dialog preselects for a mode, and what the current send cycle already reached.
export interface QuoteDeliveryPreset {
  source: QuoteDeliveryPresetSource;
  phones: string[];
  emails: string[];
  usedPhones: string[];
  usedEmails: string[];
}

export interface QuoteSendBody {
  mode?: QuoteDeliveryMode;
  recipientPhones?: string[];
  recipientEmails?: string[];
  otherChannelsOnly?: boolean;
  followupMessage?: string;
  clientAssociation?: SendClientSelection;
  recipient_phone?: string;
  email_delivery?: { address: string } | null;
  expiry_days?: number | null;
}

export interface QuoteSendResponse {
  quote_id: string;
  version_id: string;
  current_status: string;
  expires_at: string | null;
  deliveries: QuoteDeliveryResponse[];
}

export type QuoteReactivationMode = 'RESEND' | 'EDIT';

export interface QuoteDeliveryResponse {
  id: string;
  channel: string;
  destination: string;
  tracking_status: string;
  public_url: string;
  sent_at: string | null;
}

export type DiscountOrigin = 'AUTOMATIC' | 'AI_ADAPTATION' | 'MANUAL_SELLER';

export interface QuoteDiscountResponse {
  id: string;
  quote_version_id: string;
  promotion_id: string | null;
  promotion_name: string | null;
  condition_type: string;
  scope: DiscountScope;
  origin: DiscountOrigin;
  amount: string;
  action_type: DiscountActionType;
  // The raw rule the seller typed, null for engine-applied discounts; decimals are strings.
  action_value: string | null;
  // Lines an ITEM/ITEM_SET discount covers; empty for TOTAL and on post/patch responses.
  item_ids: string[];
  description: string | null;
  suppressed_by_seller: boolean;
  created_at: string;
}

/*
 * Create/update body for a seller-typed discount, matching the backend DTOs. The backend computes
 * the money amount from the rule (fixed ≤ scope base, percentage of the scope base) and recomputes
 * the version total; item_ids are required for ITEM/ITEM_SET scopes.
 */
export interface CreateDiscountBody {
  description: string;
  action_type: DiscountActionType;
  value: string;
  scope: DiscountScope;
  item_ids?: string[];
}

export interface UpdateDiscountBody {
  description?: string;
  action_type?: DiscountActionType;
  value?: string;
  scope?: DiscountScope;
  item_ids?: string[];
  suppressed_by_seller?: boolean;
}

export type DiffChange = 'UNCHANGED' | 'MODIFIED' | 'ADDED' | 'REMOVED';

// One side of a compared line: what the customer received, or what the draft holds now.
export interface DiffLineItem {
  description: string;
  product_name: string | null;
  quantity: string;
  unit: string | null;
  unit_price: string | null;
}

// A sent line paired with the draft line copied from it; one side is null when added or removed.
export interface DiffLine {
  change: DiffChange;
  original: DiffLineItem | null;
  requested: DiffLineItem | null;
}

export interface DiffDiscountSide {
  amount: string;
  suppressed: boolean;
  origin: DiscountOrigin;
}

export interface DiffDiscount {
  change: DiffChange;
  name: string;
  original: DiffDiscountSide | null;
  requested: DiffDiscountSide | null;
}

// Why the conversation handler left a batch to the seller instead of changing the draft.
export type HandlerNoMatchReason =
  | 'REQUIRES_SELLER'
  | 'AI_DISABLED'
  | 'PROPOSAL_REFUSED'
  | 'PIPELINE_EXHAUSTED'
  | 'PROMOTION_NOT_EARNED'
  | 'CUSTOMER_ACCEPTS'
  | 'CUSTOMER_REJECTS'
  | 'CUSTOMER_QUESTION'
  | 'NO_REQUEST'
  | 'NEW_ORDER';

// One line the AI raised to reach a promotion; quantities and totals are decimal strings.
export interface HandlerAdaptedLine {
  item_id: string;
  description: string;
  from_quantity: string;
  to_quantity: string;
  promotion_id: string;
  promotion_name: string;
}

// What reaching a promotion did to the draft. total_raised: the customer asked for that promotion
// and reaching it costs more.
export interface HandlerAdaptation {
  lines: HandlerAdaptedLine[];
  total_before: string;
  total_after: string;
  total_raised: boolean;
}

// The latest conversation handler decision on the draft: what the customer wrote and how the AI
// read it.
export interface HandlerDecisionNote {
  client_input: string;
  interpretation: string;
  outcome: 'APPLIED' | 'NO_MATCH';
  no_match_reason: HandlerNoMatchReason | null;
  seller_decision?: HandlerSellerDecision | null;
  // The recipes run for a complex goal, in run order.
  strategies_tried?: HandlerStrategy[];
  adaptation?: HandlerAdaptation | null;
  created_at: string;
}

// What the seller did with a handler run, once they sent or discarded the draft.
export type HandlerSellerDecision = 'APPROVED_AS_IS' | 'EDITED' | 'REJECTED' | 'MANUAL_OVERRIDE';

export type ConversationBatchStatus = 'CLOSED' | 'PROCESSING' | 'PROCESSED' | 'FAILED';

// Why a batch failed; only one that ran out of attempts can be retried.
export type ConversationFailureReason = 'UNPROCESSABLE' | 'ATTEMPTS_EXHAUSTED';

// Where a seller message carried the quote's public link, which is never stored.
export const QUOTE_LINK_PLACEHOLDER = '{{public_url}}';

export interface ConversationMessage {
  channel?: Uppercase<RfqChannel>;
  author: 'CLIENT' | 'SELLER' | 'SYSTEM';
  body: string;
  received_at: string;
  // How many other open quotes the client had when this message arrived.
  other_live_quotes?: number;
}

export interface ConversationDecision {
  acceptance_holds?: string[];
  interpretation: string;
  outcome: 'APPLIED' | 'NO_MATCH';
  no_match_reason: HandlerNoMatchReason | null;
  seller_decision: HandlerSellerDecision | null;
  strategies_tried?: HandlerStrategy[];
  adaptation?: HandlerAdaptation | null;
  decided_at: string | null;
  created_at: string;
}

export interface ConversationBatch {
  id: string;
  status: ConversationBatchStatus;
  closed_at: string | null;
  failure_reason: ConversationFailureReason | null;
  retryable: boolean;
  messages: ConversationMessage[];
  decision: ConversationDecision | null;
}

// A quote's messages after a send, grouped by the batch that carried them.
export interface ConversationResponse {
  batches: ConversationBatch[];
  // Messages of a window still open, not yet handed to the AI.
  pending: ConversationMessage[];
  // The quote's sends; the public link arrives as QUOTE_LINK_PLACEHOLDER.
  seller_messages: ConversationMessage[];
  can_discard_ai_changes: boolean;
}

// One message the customer wrote, as received.
export interface ClientMessage {
  body: string;
  received_at: string;
}

export interface ChangeRequestDiff {
  reason: string | null;
  handler?: HandlerDecisionNote;
  // Every message the customer sent since the version they answered went out, oldest first.
  client_messages?: ClientMessage[];
  lines: DiffLine[];
  discounts: DiffDiscount[];
  original_total: string;
  requested_total: string;
}
