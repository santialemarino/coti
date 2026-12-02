// Runtime settings read from the environment, with the defaults in one place.

const DEFAULT_PUBLIC_API_URL = 'http://localhost:8000';
const DEFAULT_REFRESH_SKEW_SECONDS = 60;
const DEFAULT_REMEMBERED_SESSION_DAYS = 30;
const DEFAULT_RESEND_COOLDOWN_SECONDS = 30;
const DEFAULT_ARCA_CERTIFICATE_RENEWAL_DAYS = 30;
const DEFAULT_IMPORT_PREVIEW_PAGE_SIZE = 25;

export const RFQ_REFRESH_INTERVAL_SECONDS = Math.max(
  1,
  readInt(process.env.NEXT_PUBLIC_RFQ_REFRESH_INTERVAL_SECONDS, 15),
);

// A hidden tab still refreshes, more slowly, so the count in its title stays true.
export const RFQ_READING_REFRESH_INTERVAL_SECONDS = Math.max(
  1,
  readInt(process.env.NEXT_PUBLIC_RFQ_READING_REFRESH_INTERVAL_SECONDS, 5),
);

export const RFQ_HIDDEN_REFRESH_INTERVAL_SECONDS = Math.max(
  1,
  readInt(process.env.NEXT_PUBLIC_RFQ_HIDDEN_REFRESH_INTERVAL_SECONDS, 60),
);

// Refresh original files while their signed links are still valid.
export const ATTACHMENT_LINK_REFRESH_MINUTES = Math.max(
  1,
  readInt(process.env.NEXT_PUBLIC_ATTACHMENT_LINK_REFRESH_MINUTES, 10),
);

export const RFQ_READING_SLOW_MINUTES = Math.max(
  1,
  readInt(process.env.NEXT_PUBLIC_RFQ_READING_SLOW_MINUTES, 5),
);

export const IMPORT_PREVIEW_PAGE_SIZE = Math.max(
  1,
  readInt(process.env.NEXT_PUBLIC_IMPORT_PREVIEW_PAGE_SIZE, DEFAULT_IMPORT_PREVIEW_PAGE_SIZE),
);

// URLs returned to the browser must stay public, while server-side fetches may use the compose network.
export const PUBLIC_API_URL = process.env.NEXT_PUBLIC_API_URL ?? DEFAULT_PUBLIC_API_URL;
export const API_URL = process.env.API_INTERNAL_URL ?? PUBLIC_API_URL;

// How long before an access token expires the session is renewed, so a request
// cannot start with a token that expires mid-flight.
export const REFRESH_SKEW_SECONDS = readInt(
  process.env.AUTH_REFRESH_SKEW_SECONDS,
  DEFAULT_REFRESH_SKEW_SECONDS,
);

// How long a remembered session's cookies survive. Mirrors the API's
// AUTH_REFRESH_REMEMBER_DAYS; the API is still what decides if the token is live.
export const REMEMBERED_SESSION_MAX_AGE_SECONDS =
  readInt(process.env.AUTH_REMEMBERED_SESSION_DAYS, DEFAULT_REMEMBERED_SESSION_DAYS) * 24 * 60 * 60;

/*
 * How many intermediaries sit in front of *this* app, used to work out the browser's address
 * so the API can rate-limit per user rather than per Next server. Zero locally, where nothing
 * is in front.
 */
export const TRUSTED_PROXY_HOPS = readInt(process.env.WEB_TRUSTED_PROXY_HOPS, 0);

/*
 * How long the "send me another link" button stays shut after a send. Read in the browser, so it
 * has to be a NEXT_PUBLIC_ key. It exists to keep a caller from spending the API's mail allowance
 * on one impatient minute — the per-address cap is 3 in a 60s window and answers 202 either way,
 * so without it the fourth click looks like it worked and no mail is sent. Tune it with that cap,
 * and keep at least two sends inside a window.
 */
export const RESEND_COOLDOWN_SECONDS = readInt(
  process.env.NEXT_PUBLIC_AUTH_RESEND_COOLDOWN_SECONDS,
  DEFAULT_RESEND_COOLDOWN_SECONDS,
);

/*
 * Whether anyone may register a corralón from /signup. Mirrors the API's SIGNUP_ENABLED, which is what
 * actually refuses: closed, every way to sign up disappears and /signup needs an invite link.
 */
export const SIGNUP_ENABLED = readBool(process.env.SIGNUP_ENABLED, true);

// Where «Pedí una demo» on the public site leads. Read on the server; the button stays hidden while both are unset.
export const LANDING_DEMO_WHATSAPP = process.env.LANDING_DEMO_WHATSAPP?.trim() || undefined;
export const LANDING_DEMO_EMAIL = process.env.LANDING_DEMO_EMAIL?.trim() || undefined;

// How many days before the ARCA certificate expires the invoicing screens ask to renew it.
export const ARCA_CERTIFICATE_RENEWAL_DAYS = readInt(
  process.env.ARCA_CERTIFICATE_RENEWAL_DAYS,
  DEFAULT_ARCA_CERTIFICATE_RENEWAL_DAYS,
);

function readBool(raw: string | undefined, fallback: boolean): boolean {
  const value = raw?.trim().toLowerCase();
  if (value === 'true') return true;
  if (value === 'false') return false;
  return fallback;
}

function readInt(raw: string | undefined, fallback: number): number {
  const parsed = Number.parseInt(raw ?? '', 10);
  return Number.isFinite(parsed) && parsed >= 0 ? parsed : fallback;
}

export const PORTAL_AVAILABILITY_DELAY_SECONDS = readInt(
  process.env.NEXT_PUBLIC_PORTAL_AVAILABILITY_DELAY_SECONDS,
  1,
);
