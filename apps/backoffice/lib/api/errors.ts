import { unstable_rethrow } from 'next/navigation';

/*
 * The error vocabulary the interface renders. It is the API's own `code` — the contract in
 * docs/technical/api-specification.md, "The error envelope" — plus the two the client decides
 * for itself, because the API cannot answer them: a request that never reached it, and a
 * session a re-check confirmed is over.
 *
 * A code names which rule refused the request, which the status alone cannot: one route
 * answers 422 for several reasons and the screens differ.
 */
export const API_ERROR_CODES = [
  'NOT_FOUND',
  'CONFLICT',
  'INVALID_INPUT',
  'INVALID_BODY',
  'UNAUTHENTICATED',
  'FORBIDDEN',
  'IMMUTABLE',
  'ACCOUNT_LOCKED',
  'EMAIL_NOT_VERIFIED',
  'RATE_LIMITED',
  'FILE_TOO_LARGE',
  'EMAIL_TAKEN',
  'LAST_ACTIVE_BRANCH',
  'SELF_DEACTIVATION',
  'SELF_ROLE_CHANGE',
  'SELF_EMAIL_CHANGE',
  'PASSWORD_POLICY',
  'INVALID_LINK',
  'INVITE_NOT_PENDING',
  'MAIL_NOT_CONFIGURED',
  'BRANCH_NOT_ACCESSIBLE',
  'BRANCH_MAILBOX_REQUIRED',
  'QUOTE_ARCHIVED',
  'QUOTE_NOT_DRAFT',
  'QUOTE_NOT_SENT',
  'DISCOUNT_NOT_APPLICABLE',
  'RECOMMENDATION_BASE_PRICE_MISSING',
  'RECOMMENDATION_ECONOMY_PRICE_INVALID',
  'RECOMMENDATION_PREMIUM_PRICE_INVALID',
  'RECOMMENDATION_PRICE_UNAVAILABLE',
  'QUOTE_NOT_REACTIVATABLE',
  'NO_AI_CHANGES',
  'BATCH_NOT_RETRYABLE',
  'QUOTE_NOT_SENDABLE',
  'QUOTE_ITEMS_UNRESOLVED',
  'QUOTE_ITEM_QUANTITY_MISSING',
  'DELIVERY_CHANNEL',
  'CHANNEL_ALREADY_USED',
  'CHANNEL_IDENTIFIER',
  'WHATSAPP_NUMBER_UNUSABLE',
  'CHANNEL_CONFIG_SHAPE',
  'DELIVERY_UNAVAILABLE',
  'NOT_CONFIGURED',
  'UNSUPPORTED_FILE_TYPE',
  'LEGACY_EXCEL_FILE',
  'AI_UNAVAILABLE',
  'INVOICE_NOT_READY',
  'INVOICE_REJECTED',
  'INVOICE_IN_PROGRESS',
  'INVOICE_STALE',
  'POINT_OF_SALE_TAKEN',
  'QUOTE_ALREADY_INVOICED',
  'ARCA_CREDENTIALS',
  'INVOICING_UNAVAILABLE',
  'INVALID_TAX_ID',
  'TAX_ID_READ_ONLY',
  'ACCOUNT_TAX_ID_REQUIRED',
  'ARCA_CONNECTED',
  'INVOICE_PENDING',
  'ARCA_ENVIRONMENT_MISMATCH',
  'INVOICE_NOT_CREDITABLE',
  'INVOICE_ALREADY_CREDITED',
  'CREDIT_NOTE_IN_PROGRESS',
  'ACCOUNT_INVOICING_OFF',
  'QUOTE_ALREADY_PAID',
  'QUOTE_NOT_ACCEPTED',
  'QUOTE_ACCEPTANCE_UNCONFIRMED',
  'QUOTE_ACCEPTANCE_NOT_UNDOABLE',
  'QUOTE_NOT_CHANGE_REQUESTED',
  'CLIENT_REGISTERED',
  'CLIENT_CONTACT_UNPROVED',
  'CONTACT_IN_USE',
  'CLIENT_TAX_ID_CONFLICT',
  'CLIENT_MERGED',
  'CLIENT_OUT_OF_REACH',
  'PORTAL_NOT_CONFIGURED',
  'WHATSAPP_WINDOW_CLOSED',
  'SIGNUP_CLOSED',
  'SIGNUP_INVITE_INVALID',
  'SIGNUP_INVITE_USED',
  'SIGNUP_INVITE_EXPIRED',
  'INTERNAL',
  'UNREACHABLE',
  'ORDER_CHANGED',
  'SESSION_EXPIRED',
] as const;

export type ApiErrorCode = (typeof API_ERROR_CODES)[number];

export class ApiError extends Error {
  readonly code: ApiErrorCode;
  readonly status: number;
  // What a refusal lists beside its code: the gaps that stop an invoice, or ARCA's own reasons.
  readonly issues: string[];

  constructor(code: ApiErrorCode, status: number, message?: string, issues: string[] = []) {
    super(message ?? code);
    this.name = 'ApiError';
    this.code = code;
    this.status = status;
    this.issues = issues;
  }
}

// A redirect or a notFound thrown under an action's try is rethrown, so the catch that words a
// refusal cannot swallow the navigation instead.
export function errorCodeOf(error: unknown): ApiErrorCode {
  unstable_rethrow(error);
  return error instanceof ApiError ? error.code : 'INTERNAL';
}

/*
 * The code a status implies, for a response carrying none — an error the delivery layer
 * writes before a handler is reached, or a proxy answering on the API's behalf.
 */
export function codeForStatus(status: number): ApiErrorCode {
  switch (status) {
    case 400:
      return 'INVALID_BODY';
    case 401:
      return 'UNAUTHENTICATED';
    case 403:
      return 'FORBIDDEN';
    case 404:
      return 'NOT_FOUND';
    case 409:
      return 'CONFLICT';
    case 413:
      return 'FILE_TOO_LARGE';
    case 422:
      return 'INVALID_INPUT';
    case 429:
      return 'RATE_LIMITED';
    default:
      return 'INTERNAL';
  }
}

/*
 * Turns a refused response from one of this app's route handlers into an ApiError, keeping the
 * envelope's issues: the gaps that stop an invoice, or ARCA's own reasons for a refusal.
 */
export async function throwApiError(response: Response): Promise<never> {
  let code: string | undefined;
  let detail = '';
  let issues: string[] = [];
  try {
    const payload = (await response.json()) as {
      error?: string;
      code?: string;
      detail?: string;
      issues?: string[] | null;
    };
    code = payload.code;
    detail = [payload.error, payload.detail].filter(Boolean).join(': ');
    issues = payload.issues ?? [];
  } catch {
    // A body that is not the envelope adds nothing beyond the status.
  }
  throw new ApiError(
    knownErrorCode(code) ?? codeForStatus(response.status),
    response.status,
    detail || undefined,
    issues,
  );
}

/*
 * Narrows what arrived on the wire, so a code added to the API before this app knows it falls
 * back to the status rather than reaching a catalog that has no wording for it.
 */
export function knownErrorCode(value: unknown): ApiErrorCode | undefined {
  return API_ERROR_CODES.find((code) => code === value);
}
