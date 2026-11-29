# Accounts and branches

An account is one corralón and the tenant boundary every other table hangs off. A branch is an
operating location under it. Registration creates both, plus the first administrator, in one
call.

## Live operational setup

Administrators can read `GET /v1/onboarding/readiness` and open `/settings/onboarding` after the
wizard is complete. The diagnostic is recalculated from current data on every request, scoped
to the selected branch or all authorized branches. It reports active branch catalog counts,
missing current non-negative prices, staff access and optional intake channels, without secrets.
Price validity uses the same predicate as quotation pricing; zero remains valid in the domain.
Empty catalogs are incomplete rather than proof of valid prices. Inactive products and branch
availability are excluded. A technical failure is an error, never a completed checklist.

This diagnostic does not mutate the historical wizard state or block manual operations. Its
settings entry remains available so removing configuration can be detected after setup. Price
alerts name the branch and link to the existing price manager; select that branch before fixing
prices. Branding, a second staff member and external integrations are not mandatory operating
requirements.

## Registration

`POST /v1/public/accounts` is the only write that runs with no tenant. There is no account
yet, so there is no scope for row level security to read — it therefore runs on the owner pool
through `AdminTx`, and it is the only caller that legitimately does.

Everything it creates lands in one transaction:

1. the `account`,
2. its first `branch`,
3. that branch's `MANUAL_ENTRY` channel,
4. the administrator, with the password hashed,
5. the account's resumable onboarding record.

The response carries a token pair, so the caller has a session without a second round trip.
Onboarding starts after email verification rather than extending this transaction into a longer
registration wizard. See [onboarding.md](onboarding.md).

## Closed signup and invites

`SIGNUP_ENABLED` (API and backoffice, default `true`; production sets `false`) decides whether anyone
may register. Closed, `POST /v1/public/accounts` refuses a body without `invite_token` with
`403 SIGNUP_CLOSED`, and the backoffice hides every way to sign up and sends `/signup` to the
landing's plans (`/#probar`).

The team onboards a corralón with a **single-use invite link** instead. `signup_invite` holds the
SHA-256 of the token (never the token), an optional email and note for the team's reference, the
expiry and, once used, `used_at` and the `account_id` it registered. It is pre-account, like
`job_run`: no row level security, and `coti_app` has no grant on it, so only the owner role reads it
— registration's `AdminTx`, the check route and the command below.

- **Minting:** `pnpm signup:invite [--email <address>] [--note <text>]` (`apps/api/cmd/invite`)
  stores an invite valid for `SIGNUP_INVITE_TTL_DAYS` (default 14) and prints
  `${WEB_BACKOFFICE_URL}/signup?invite=<token>` — the only copy of the token. In production run
  `/api/bin/invite --note "<corralón>"` from a console on the api component, which already carries
  the database URLs and `WEB_BACKOFFICE_URL`.
- **Checking:** `POST /v1/public/signup-invites/check` (`{"token": …}`, so the token stays out of
  request logs) answers 204 or the refusal, and redeems nothing. `/signup?invite=…` calls it before
  showing the wizard, so a dead link is told at once.
- **Redeeming:** registration locks the invite row first (`FOR UPDATE`), refuses one that is unknown
  (`SIGNUP_INVITE_INVALID`), used (`SIGNUP_INVITE_USED`) or expired (`SIGNUP_INVITE_EXPIRED`), all
  `403`, and marks it used with the new account in the same transaction. The invite is checked
  before the address, so without a usable invite a closed signup never says whether an address is
  taken. The email on the invite is a note: the administrator may register with another address.
- **Open signup still honours a link:** with `SIGNUP_ENABLED=true` the invite is optional, but one
  that is sent is validated and spent the same way.

**The administrator's address must be free across every account**, because login resolves a
user by email alone and an address therefore has to identify exactly one row.
`uq_app_user_email_global` on `lower(email)` enforces that; registration also checks it inside
its own transaction so the caller gets a precise `409` instead of a bare constraint violation.

## Every branch opens with its channels

The account settings **Access** section shows the signed-in administrator's email and verification
state. This is a user credential, separate from the branch mailbox used for customer requests.
The same page lists incoming request mailboxes by active branch above the access section, with a
link to configure each one. A listed address does not imply that Gmail authorization is complete.
The branch list displays that mailbox, and each open branch's name links to its administrator-only
page, `/settings/branches/{branchId}`: its data edited in place and its channel cards, the one place
its email is edited. The old `/settings/branches/{branchId}/channels` address redirects there. Channel reads and writes explicitly carry that branch,
independently of the branch selected in the header.

Both paths that create a branch — registration and `POST /v1/branches` — open four channels in the
same transaction as the branch: MANUAL_ENTRY, WHATSAPP, EMAIL and WEBAPP. **The manual-entry one is not
optional**: `rfq.channel_id` is `NOT NULL`, and a counter, phone or unintegrated-messaging order has
no other channel to point at. The other two are what a quote is delivered through, so a new branch
can send one without first configuring anything.

## A new branch starts with the catalog

`POST /v1/branches` also makes every active product of the account available at the new branch,
in the same transaction, so its first order can be matched. Nothing is priced there: prices are per
branch and arrive with that branch's price list.

## Branches

| Route                            | Who                      |
| -------------------------------- | ------------------------ |
| `GET /v1/branches`               | any authenticated caller |
| `POST /v1/branches`              | admin                    |
| `PUT /v1/branches/{branchId}`    | admin                    |
| `DELETE /v1/branches/{branchId}` | admin                    |

Reading is not admin-only because the branch switcher needs the list before it can send
`X-Branch-Id`; the query already narrows a seller to their assignments.

**`GET` answers two different questions, and keeping them apart is load-bearing.** By default it
returns the branches the caller may _operate in_ — active, and assigned unless they are an admin —
which is what the switcher and `X-Branch-Id` are validated against. With `include_inactive` it
returns every branch the account _has_, closed ones included, which is for administering them: the
read takes no user id at all, and the service refuses it to a seller with a **403**. A closed branch
reaching the first list would let a session pin itself to a branch every subsequent request refuses.

`DELETE` deactivates rather than removes, so the quotes and prices that reference the branch
stay explainable. **Closing the account's last active branch is refused** — an account with no
branch cannot take an order. The count runs inside the caller's transaction, so two concurrent
closes cannot both pass the check. The branch list offers no close on the only active branch and
says why beneath the table; a refusal that still happens arrives as a toast.

**Reopening is a `PUT` with `is_active` back to true.** Since `PUT` replaces the record it also
carries the name and expiry, and the last-active guard does not apply — it only runs when the flag
is being turned off. A closed branch stays fetchable by id, which is what keeps a quote that came in
through it explainable, but it is absent from the switcher and refused by the branch-access check.

**The branch mailbox is the EMAIL channel's identifier**, exposed as `email` on the branch. On
`POST`/`PUT` an omitted `email` leaves it alone and a blank one clears it — except on a configured
channel, whose credentials send from that address (422 `BRANCH_MAILBOX_REQUIRED`). A value equal to
the current one touches no channel. It is the `Reply-To` of the quote email, so a branch without one
sends quotes whose replies reach nobody, which the backoffice reports where it matters.

Omitting `default_expiry_days` on create takes `BRANCH_DEFAULT_EXPIRY_DAYS`. It lives on the
branch, not the account, because tolerance to inflation differs between locations.

## Channels

A channel is an intake route on one branch — the way an order gets in, and the way a quote goes
back out. Four types, the `channel_type` enum: `WHATSAPP`, `EMAIL`, `WEBAPP`, `MANUAL_ENTRY`.

| Route                             | Who                      |
| --------------------------------- | ------------------------ |
| `GET /v1/channels`                | any authenticated caller |
| `POST /v1/channels`               | admin                    |
| `PUT /v1/channels/{channelId}`    | admin                    |
| `DELETE /v1/channels/{channelId}` | admin                    |

Every route is branch-scoped and reads the branch from `X-Branch-Id`; a request without one is a 422. Reading is not admin-only because a text draft has to name the channel its order arrived
through — `rfq.channel_id` is `NOT NULL` — so every seller needs the list. `include_inactive`
returns the closed ones too, for administering them rather than taking an order through one, and is
refused to a seller with a **403**. That list also carries each channel's `health` for the branch's
channel cards: the Gmail mailbox's `gmail_connected_at`, `gmail_last_synced_at` and
`gmail_initial_sync_pending` (null and false without one), `recent_failed_sends` (quote sends through
the channel that failed in the last `recent_failed_sends_days`, set by `CHANNEL_HEALTH_WINDOW_DAYS`)
and `last_inbound_at`.

`DELETE` deactivates rather than removes: `rfq`, `quote_send` and `quote_message` all reference
`channel(id)`, so the orders that arrived through it stay explainable. **Closing a branch's
manual-entry channel is refused** — a counter, phone or unintegrated-messaging order has no other
route to point at — and the guard sits on the `is_active` flag as well, or `PUT` would be a way
around `DELETE`. Reopening is a `PUT` with `is_active` back to true.

The type cannot change, because the shape of the configuration depends on it.

### The identifier is a column, and stays one

A branch may hold more than one channel of the same type — two WhatsApp numbers, two mailboxes — so
`channel.identifier` carries the number or the mailbox — **it is the only place either is written** —
and uniqueness is `(branch_id, type, identifier)`. A unique constraint does not compare NULLs, so a partial index
(`uq_channel_branch_type_no_identifier`) holds the identifier-less case to one per type per branch.
Both answer **409**.

`WEBAPP` and `MANUAL_ENTRY` are one per branch, so an identifier on either is refused with
`CHANNEL_IDENTIFIER`. An `EMAIL` identifier must be a bare address, because for a mail channel it
_is_ the mailbox: a malformed one guarantees the connector fails, and a display-name form
(`Pedidos <a@b>`) beside the plain one would be two channels on one mailbox, since uniqueness is on
the column verbatim. A `WHATSAPP` number is left alone — there is no one format to hold it to, and
the provider will reject what it does not like. `WHATSAPP` and `EMAIL` may carry one or go without — the partial index allows
one of each without, which is what every channel created before this route looks like. A blank
identifier is normalized to absent: an empty string is not NULL and would slip past that index. A
control character anywhere in it is refused — trimming only reaches the ends, and an embedded newline
is not part of any number or mailbox.

**The identifier is never duplicated inside `config`.** It is a column, channel uniqueness rests on
it, and a second copy is a second thing to keep in step.

### The configuration has a declared shape per type

`channel.config` is `JSONB`, and what may be in it is a closed set of fields per type. An unknown
field is refused rather than stored: this is where credentials live, and a free-form object there
becomes a dump nobody can reason about. The shapes are Go structs in
`internal/domain/channel_config.go`; the API does not publish them.

| Type           | Field                  | Credential | Required |
| -------------- | ---------------------- | ---------- | -------- |
| `WHATSAPP`     | `phone_number_id`      | no         | yes      |
| `WHATSAPP`     | `business_account_id`  | no         | no       |
| `WHATSAPP`     | `access_token`         | **yes**    | yes      |
| `WHATSAPP`     | `webhook_verify_token` | **yes**    | no       |
| `EMAIL`        | `smtp_host`            | no         | yes      |
| `EMAIL`        | `smtp_port`            | no         | yes      |
| `EMAIL`        | `smtp_username`        | no         | yes      |
| `EMAIL`        | `smtp_password`        | **yes**    | yes      |
| `EMAIL`        | `smtp_starttls`        | no         | no       |
| `WEBAPP`       | —                      |            |          |
| `MANUAL_ENTRY` | —                      |            |          |

**Neither shape names the endpoint the credentials are for**, because that is the identifier column:
the WhatsApp fields are the provider's own references for the number, not the number, and a mail
channel carries only what sends from its mailbox. `smtp_starttls` is declared rather than negotiated,
the way `MAIL_SMTP_STARTTLS` is: a server that stops advertising STARTTLS fails the send instead of
quietly downgrading to plaintext. A readable field is bounded at 255 bytes and a credential at 4096;
the check runs on the plaintext, before sealing, and nothing revalidates a stored config.

Validation of the shape and of the identifier both run before the credentials are sealed, so a
malformed request is answered as a malformed request even on a deployment that could not have stored
it anyway.

The two rules meet in the other direction too: **a channel that holds a configuration holds its
identifier**, since credentials belong to one number or one mailbox. That is checked against what the
channel will end up holding, not against what the request sent — otherwise a `PUT` that omits the
identifier while the stored configuration stays would leave those credentials pointing at nothing.

**An absent configuration is valid for every type.** A channel exists before its credentials do, and
absent, `null` and `{}` all mean the same thing — stored as SQL `NULL`. So "is this channel
configured" is a different question from "is this channel valid", and only the second is validated
here. A configuration that is present but does not match the type is a **422** with
`CHANNEL_CONFIG_SHAPE`, at the moment the channel is saved rather than when the first message
arrives.

`PUT` **replaces the whole configuration** when one is sent, leaves the stored one alone when the
field is absent, and removes it on an explicit `null`. Absent cannot mean "remove" here, unlike
every other field on the route: the API returns no credential, so a form has nothing to send back
and editing an identifier would otherwise discard a token silently.

For WhatsApp, `PATCH /v1/channels/{channelId}/whatsapp` is the administrator-only partial update
surface. Omitted or null settings retain their stored values; explicitly blank credentials are
refused. A token can be rotated without replacing the webhook verifier. A change of sending number
or either Meta identifier requires both Meta identifiers and its access token together. The service
locks the scoped channel row before merging and preserves omitted credentials as encrypted values.
See [WhatsApp configuration](whatsapp-cloud-api.md#configuration) for initial setup and real numbers.

**The identifier does not get that exemption**, because a response does return it: `PUT` replaces
it, so **omitting it clears it** — the same rule as `address` on a branch and the logo on an
account. That matters more here than there, since `resolveWhatsAppChannel` uses it to tell one of a
branch's numbers from another, so a form editing a channel sends the identifier back every time.

### Inbound routing

An external connector arrives without a tenant session, so it resolves its destination on the owner
pool before opening a tenant transaction. `InboundRoutingService` accepts normalized identifiers in
one batch and returns the concrete channel together with its account and branch; the connector then
uses that route for RFQ persistence and catalog matching. WhatsApp resolves Meta's
`phone_number_id` from its readable channel configuration, while email resolves the lower-cased
mailbox in `channel.identifier`.

An inbound destination is eligible only while the channel, its branch, and its account are active.
The RFQ creation path checks those states again inside the tenant transaction before creating an RFQ.
A batch naming an active channel on an inactive account or branch returns the available routes with
`ErrInboundDestinationInactive`. The connector processes those routes idempotently and signals a
retryable failure for the delivery. The provider's retry policy limits how long an unavailable
destination can recover the delivery.

Two partial global indexes make active external destinations unambiguous. They do not reduce the
existing cardinality: a branch may still configure multiple WhatsApp numbers or mailboxes, provided
each has a distinct external destination. `WEBAPP` uses its opaque delivery token and is resolved by
the public delivery flow, not this inbox resolver.

Public request intake resolves an active `WEBAPP` channel by its channel ID, checks its account
and branch are active, then enters a tenant transaction. Customer declarations stay on the request;
they never resolve or overwrite a client profile. See [Public RFQ intake](public-rfq-intake.md).

#### Connector integration contract

The connector owns provider authentication, payload parsing, acknowledgement and durable
idempotency. Routing owns tenant discovery. The connector is a thin adapter over these two service
calls:

1. Extract the **destination** from the verified provider payload and call
   `InboundRoutingService.ResolveChannels` with `WHATSAPP` or `EMAIL`. WhatsApp supplies Meta's
   `metadata.phone_number_id`, never the sender's `from` value or the human-facing phone number in
   `channel.identifier`. Email supplies an envelope or final-delivery recipient, never `From` or
   `Reply-To`.
2. Use `domain.NormalizeInboundChannelIdentifier` when retrieving the returned route: email keys
   are trimmed and lower-cased; WhatsApp provider identifiers are trimmed but otherwise unchanged.
   A missing route means no tenant work must be created for that destination. If the resolver
   reports an inactive destination, process the returned routes and signal a retryable failure to
   the provider rather than acknowledging the unavailable destination as an unknown address.
3. Pass the returned `InboundChannelRoute` unchanged to
   `RFQService.CreateInboundTextDraft` with an `InboundTextRFQDraftInput`. The input deliberately
   has no channel, branch or account field: an adapter must not accept, infer or construct any of
   those identifiers from a request, header or provider payload.

`CreateInboundTextDraft` opens the tenant transaction from the resolved route and creates an
unassigned seller-review draft. It must be used instead of the authenticated
`CreateTextDraft`, which carries a seller from the caller's session. That preserves the resolved
branch for the RFQ, quote, catalog availability and branch price list.

Provider retries must be deduplicated by the connector's durable external-message identifier before
calling the draft service; replaying a delivery must not create a second RFQ. The routing service
does not retain provider event IDs, so that persistence belongs to the connector implementation.
The adapter must not read a tenant-scoped repository or open a tenant transaction before routing,
and it must never expose the resolved account, branch or channel identifiers in its provider-facing
response.

The WhatsApp Cloud API connector is documented in [WhatsApp Cloud API](whatsapp-cloud-api.md). It
uses `metadata.phone_number_id` for this routing contract, validates Meta's app-level HMAC before
routing, and reserves an RFQ against Meta's message ID before the text pipeline starts.

### Credentials are encrypted at rest, and never come back out

Every credential field is sealed with **AES-256-GCM** under `CHANNEL_CONFIG_ENCRYPTION_KEY` before
it reaches the database, under a fresh nonce, and stored as `v1.<base64>` in the same JSON key. The
readable fields stay in the clear. What this closes is a database-only compromise — a leaked backup,
a replica, a dump, a config that reaches a log — which account isolation and row level security do
not touch, since both assume the query goes through the API.

The key is its own setting and is deliberately not derived from `AUTH_JWT_SECRET`: rotating the token
secret is routine, and it would make every stored credential unreadable. Left unset the API still
boots and still serves channels; storing a credential is the one thing refused, with **503** and
`NOT_CONFIGURED`, so a deployment that never set a key cannot end up keeping a provider token in the
clear. A key that is set but not 32 bytes of base64 is a startup error, so a typo cannot quietly turn
encryption off. Rotating it makes already-sealed credentials unreadable — the envelope carries the
generation it was written under, so re-sealing is possible, but nothing does it yet.

**No response carries a configuration, whole or partial.** `ChannelResponse` has no `config` field at
all; `is_configured` is the whole surface, and it reports only that something is stored. This is
enforced a layer lower than the DTO: **no read selects the column.** Every channel query returns
`config IS NOT NULL` instead, so a `domain.Channel` cannot hold a credential and therefore cannot
leak one into a response or a `%+v` in a log line. The first connector that needs to read one adds
its own read for it.

## Account record

`GET /v1/account` returns the caller's own account and is readable by any member, because
anything naming the corralón needs it; `PUT /v1/account` replaces it and is admin-only. The route
carries no account id — it writes whatever the session resolved.

**Replaces, so an omitted optional field is cleared.** That is how a corralón removes a logo it no
longer wants on its quotes. A name that is blank once trimmed is refused with 422. The one
exception is `preferred_lower_price_strategy` (`FIND_CHEAPER_ALTERNATIVES`, the default, or
`ADAPT_TO_REACH_DISCOUNT`): it cannot be empty, so omitting it keeps the stored one. It is the
strategy the conversation handler runs first for a lower total when the customer did not say
([rfq-pipeline.md](rfq-pipeline.md#conversation-batch-handler)).

The brand pair (`brand_logo_url`, `brand_color`) is what the client webapp renders a quote with, and
both carry a format because a malformed one breaks a screen the corralón cannot see: the logo must be
an absolute URL, and the colour hexadecimal with three, four, six or eight digits behind a hash
(`#C2410C`). Either one malformed is a 400. `settings/account` in the backoffice mirrors both shapes
exactly rather than narrowing them — a form stricter than the column cannot show an account its own
stored value back.

### Invoicing with Coti

`invoicing_enabled` says whether the corralón invoices with Coti, and `has_invoices` whether ARCA ever
authorized a voucher for it — an issued invoice or credit note, test-environment ones included,
since invoice history includes those too; a pending or refused attempt is no
fiscal record and does not count. Both are read-only on the record, so every member — sellers
included — reads them from `GET /v1/account`. `PUT /v1/invoicing/enabled` (`{"enabled": bool}`, admin-only) is
the one write. It is not part of `PUT /v1/account`, which replaces the whole record, so flipping a
switch would otherwise have to resend the name and the brand.

- **Off** refuses previewing or issuing an invoice and issuing a credit note with **409**
  `ACCOUNT_INVOICING_OFF`. Listing invoices, downloading a PDF and recovering an invoice still
  waiting for ARCA stay open: they are fiscal records. ARCA setup, invoicing settings and points of
  sale stay open too, so the configuration survives a flip.
- **Turning it off is refused** with **409** `INVOICE_PENDING` while any invoice is waiting for
  ARCA's answer. It takes the account row `FOR UPDATE`; issuing reads the switch under the
  `FOR SHARE` lock it takes before writing a pending invoice, so the two cannot interleave.
- **On** connects nothing; it only reveals the ARCA connection and the invoicing settings.

The migration that added it started it on for accounts with an `arca_setup` row or any invoice, and
off for every other account. A new account starts off. `INVOICING_DISABLED` is a different thing: the
server has no ARCA encryption key, whatever the account chose.

Production web builds omit the informational test-environment badges and notes in settings,
invoice cards and invoice history. This presentation rule does not change the API's ARCA
environment, authorization, certificate setup steps, or the fiscal markings in generated documents.

The backoffice hides everything invoicing-related while it is off: the invoice card on an accepted
order, «Facturar también» and «No requiere factura» when closing a sale, a product's IVA rate, the
client's fiscal data, the setup notices and the ARCA guide (`/settings/invoicing/arca` redirects to
`/settings/invoicing`, where the switch lives) and «Por facturar», Administración's list of sales
waiting for an invoice. «Comprobantes», the invoice history, stays reachable while the account has
invoices, since those are still readable.

`invoice_on_payment` is the account default for «Facturar también» when a sale is marked paid
(false for every account). It is written through `PUT /v1/invoicing/settings` beside the other
invoicing settings — omitted, it keeps its value — and read back there and, for sellers, on
`GET /v1/account`. It only pre-ticks the box: every invoice is still confirmed by a person. See
[rfq-pipeline.md](rfq-pipeline.md#closing-a-sale-paid-and-no-requiere-factura).

## Identity

Operational setup links open catalog and price settings with an explicit `branch_id` query.
These pages validate it against the caller's active, authorized branches before rendering an
import. The header shows this branch; selecting another branch clears the page override and
returns to the session's selection. Import requests retain their own validated branch scope.
The individual-price shortcut from price settings to the catalog carries the same branch.

`GET /v1/me` returns the caller's id, name, email, role, account and branch reach. The frontend
reads it instead of decoding the access token, so token structure stays a backend concern.

## Configuration

`BRANCH_DEFAULT_EXPIRY_DAYS` (default `7`) is how many days a quote from a newly opened branch
stays valid. `config.Load()` refuses a value of zero or less.

`CHANNEL_CONFIG_ENCRYPTION_KEY` (no default) is 32 bytes of base64 — `openssl rand -base64 32` — and
seals the credential fields of `channel.config`. Unset, storing a credential is refused; malformed,
`config.Load()` refuses to start.

`CHANNEL_HEALTH_WINDOW_DAYS` (default `7`) is how far back a channel card counts failed sends.
`config.Load()` refuses a value of zero or less.

Gmail intake binds an administrator-authorized mailbox to its branch channel instead of resolving a
provider callback destination. It uses the same encryption key for mailbox credentials. See
[Gmail intake](gmail-intake.md) for the authorization and synchronization flow.
