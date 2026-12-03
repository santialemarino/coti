# WhatsApp Cloud API

Coti connects each branch's `WHATSAPP` channel to Meta's Cloud API. An inbound text message either
continues the conversation of a live quote sent to that sender or creates an unassigned, reviewable
RFQ draft; sending a seller-approved quote delivers its public webapp
link through the same branch channel. The AI never sends a message or approves a quote.

For how a teammate receives least-privilege Meta access, registers a personal test phone, and
tests this shared development integration, see [Meta App development access and phone testing](meta-app-development-testing.md).

## Sender names and legacy labels

The webhook keeps the WhatsApp profile name as the sender label and stores the phone separately
in the sender identifier. Intake preserves the provider name without removing parenthesized text.
Original provider payloads remain unchanged.

Migration `00102_clean_legacy_whatsapp_labels.sql` repairs historical numeric suffixes only when
the suffix matches a live WhatsApp contact on the same account and profile. It preserves merged
profiles, empty results and numbers belonging only to another profile or account. Customer-managed
profile names remain unchanged; legacy fiscal profiles without an active identity can be repaired.
Request-label repair applies only to WhatsApp channels, including labels on registered clients'
requests. Other channels and original message bodies are preserved.

The migration changes data only and is idempotent. Its Down step is intentionally a no-op because
the former labels cannot be reconstructed. The quotation greeting keeps its legacy suffix fallback
until this repair has been deployed to production.

## Configuration

The API needs one app-level secret and every active branch channel needs its own Meta number
configuration. Keep all values in the deployment secret store or the ignored `apps/api/.env` file;
do not place them in source control, a browser client, or a log.

| Setting                | Location         | Purpose                                                  |
| ---------------------- | ---------------- | -------------------------------------------------------- |
| `WHATSAPP_APP_SECRET`  | API environment  | Validates Meta's `X-Hub-Signature-256` header.           |
| `phone_number_id`      | `channel.config` | Routes inbound events and selects Meta's sending number. |
| `access_token`         | `channel.config` | Authorizes one outbound Meta API call.                   |
| `webhook_verify_token` | `channel.config` | Matches Meta's callback verification request.            |

The two quote templates are app-wide (`WHATSAPP_QUOTE_TEMPLATE`, `WHATSAPP_FOLLOWUP_TEMPLATE` and
`WHATSAPP_QUOTE_TEMPLATE_LANGUAGE`, default `es_AR`); see
[the customer-service window](#customer-service-window) for what they carry.

`channel.config` is submitted through the admin channel API and is encrypted with
`CHANNEL_CONFIG_ENCRYPTION_KEY` before it reaches PostgreSQL. It never appears in API responses.
The channel's `identifier` is the human-facing number; Meta's `phone_number_id` is not a phone
number and belongs only in the configuration.

For a test or registered production number, configure the active `WHATSAPP` channel with its number as
`identifier` and this JSON shape, substituting local secret values:

```json
{
  "phone_number_id": "META_PHONE_NUMBER_ID",
  "business_account_id": "META_WABA_ID",
  "access_token": "META_ACCESS_TOKEN",
  "webhook_verify_token": "LOCAL_RANDOM_VERIFY_TOKEN"
}
```

The application uses `WHATSAPP_GRAPH_API_VERSION` (default `v25.0`) and
`WHATSAPP_REQUEST_TIMEOUT_SECONDS` for outbound requests. Update the version deliberately when
Meta retires the configured Graph API version.

Each new branch already has an unconfigured `WHATSAPP` channel. An authenticated administrator
finds it with `GET /v1/channels`, then configures it with
`PUT /v1/channels/{channelId}` and the selected branch's `X-Branch-Id` header. Include the
human-readable number in E.164 form as `identifier` whenever a configuration is saved:

```json
{
  "identifier": "+15551234567",
  "is_active": true,
  "config": {
    "phone_number_id": "META_PHONE_NUMBER_ID",
    "business_account_id": "META_WABA_ID",
    "access_token": "META_ACCESS_TOKEN",
    "webhook_verify_token": "LOCAL_RANDOM_VERIFY_TOKEN"
  }
}
```

Administrators open **Settings → Branches → View channels** to see the branch mailbox and WhatsApp
number. The WhatsApp form uses the administrator-only
`PATCH /v1/channels/{channelId}/whatsapp` endpoint with the selected branch header. Its flat body
accepts `identifier`, `is_active`, `phone_number_id`, `business_account_id`, `access_token`, and
`webhook_verify_token`. Omitted or null fields retain their stored values; explicitly blank settings
are rejected. The form omits fields left blank, so rotating an access token preserves the existing
webhook verifier and Meta identifiers. Credentials are never returned or prefilled.

Initial setup requires both Meta identifiers, the access token, and a webhook verification token.
Changing the number or either Meta identifier requires both Meta identifiers and an access token
together, preventing an accidental mix of two sending accounts. An existing webhook verification
token can be retained. Settings are read under a tenant-scoped row lock and merged in the same
transaction; only supplied credentials are encrypted again. The existing generic `PUT` endpoint
still replaces the entire configuration.

For a real line, register the number in WhatsApp Business and use an appropriately authorized
system-user token rather than the temporary token from API Setup. Follow
[Meta's system-user token setup](https://developers.facebook.com/documentation/business-messaging/whatsapp/get-started#step-5-create-a-system-user-and-generate-a-permanent-access-token).
Changing the Meta app also requires the deployment's app secret and public webhook configuration
to match that app. Saving this form does not register a number or configure the Meta dashboard.
Neither this form nor outbound delivery adds or removes Argentina's mobile prefix to work around
a test-recipient allowlist; the selected sending number and the provider recipient remain distinct.

Meta identifiers are numeric strings capped at 255 characters. Credential validation enforces the
API's 4096-byte UTF-8 limit, including when a verification token contains multibyte characters.

**Configured** means credentials have been saved, not that Meta has verified the number or that the
token is still valid. App-level configuration and the public Meta callback remain deployment setup.

## Meta callback

Set Meta's callback URL to:

```text
https://<api-host>/v1/webhooks/whatsapp
```

The `GET` callback verification accepts the configured `webhook_verify_token`; the `POST` endpoint
requires an HMAC-SHA256 signature made with `WHATSAPP_APP_SECRET`. Subscribe the Meta app to the
`messages` webhook field, which carries both inbound messages and delivery statuses. A deployment with no app secret returns `503` for inbound deliveries
instead of accepting an unsigned message.

The callback is public but not tenant-authenticated. It resolves `metadata.phone_number_id` on the
owner pool, then opens the tenant transaction for the exact account, branch, and channel. An
unconfigured destination is acknowledged without creating tenant data. A known active channel on an
inactive account or branch makes the delivery return `500` so Meta can retry it. Messages for other
active destinations in the same delivery are processed first and deduplicated on retry; recovery for
the unavailable destination still depends on Meta's retry window.

Inbound text messages, photos, recordings, documents and videos are materialized. Their Meta message
ID is retained in `inbound_channel_message` with a unique `(channel_id, external_message_id)`
constraint, the original provider payload, sender metadata, and exactly one target: a reserved RFQ ID
or the `quote_message` the text became (see [Conversation routing](#conversation-routing)). A retry
keeps the first delivery's target — it resumes that RFQ, or does nothing for a message already
joined — so it can create neither a second order nor a second message. Stickers, locations and
contact cards are acknowledged and never become orders.

**A file arrives as a reference.** Meta sends the media ID, not the bytes, and the download link that
ID resolves to expires within minutes, so the webhook stores the order at `RECEIVED` with the file as
a pending attachment keyed `whatsapp-media:<media id>` and the caption, when there is one, as a text
attachment, then wakes the attachment sweep. The sweep resolves the ID with the channel's own access
token, stores the file under the order's key and reads it as any other file, within
`STORAGE_MAX_FILE_SIZE_BYTES` (and 25 MB for a recording, the transcription limit): a recording is
transcribed in Spanish with the account's most-quoted product names as vocabulary; a photo or PDF
reaches the model as it is. A file with no stored object yet, or one that never got one, is listed
on the order without a download link. The format is decided by the bytes' media type, so an
image sent as a document is read as a photo. A file no format accepts (a video) leaves the order
`FAILED` with the file on it, so the seller sees it rather than nothing; Meta being unreachable
leaves the order claimed for the next run instead. A supported file whose sender has a live quote
is retained on a temporary RFQ and read by the same sweep. Its transcript or extracted material
joins the selected conversation, and the original attachments move to that order in the same
transaction. Accepted quotes retain the information for seller review without reopening the sale.
Recent media also retains the multiple-live-quote ambiguity guard, so an ambiguous recording cannot
silently accept one of several open quotes.

### Order routing and customer selection

Explicit new-order declarations in text or captions go to intake. A live quote named in the
message wins over an open intake window or a pending selection. Without a reference, an open
intake window gathers the message; otherwise SENT and CHANGE_REQUESTED quotes take precedence
over ACCEPTED quotes, newest successful send first within each group. Each message has one destination.

With a language model configured, text on an accepted quote opens a conversation batch at any
silence interval. The handler only classifies it: requests for materials, quantities or prices
create a separate order, while delivery, payment, invoice, thanks and complaint messages stay
notes. The accepted quote, its versions and commercial status do not change. Failed reading
batches can be retried by the seller. Accepted email replies use the same read-only handling.

Files on an accepted quote ask a fixed backend question about the purchase or a new order,
regardless of silence. Without a language model, recognizable purchase text also asks. On SENT
and CHANGE_REQUESTED quotes, a potential purchase asks after
`WHATSAPP_ORDER_CHOICE_IDLE_HOURS` (default `6`) since the last customer message; the latest
successful send supplies the clock when no inbound history exists. Recent text follows the
conversation handler; recent files are retained and read into the selected conversation.
A file naming a live quote uses that quote directly, without asking.

Unresolved material stays on a separate `RECEIVED` RFQ with a `whatsapp_order_choice` row.
The question accepts options such as "1", "el 1", "2, gracias", "Opcion 2", "al anterior" and
"agregalo". More material joins the held order; named-quote messages, questions, acceptances,
payment and delivery notes continue to their conversation. After
`WHATSAPP_ORDER_CHOICE_EXPIRY_HOURS` (default `24`), an unanswered choice becomes a new
order on the next attachment sweep or inbound event. Original messages and media references
are retained before the question is delivered and remain available on retries.

Option 2 resumes the intake window and extracts one new quote. Option 1 reads retained material
into the previous conversation and transfers original sources atomically. An accepted or archived
quote is never reopened automatically. While material waits for an answer, the previous open order
appears under “El cliente escribió”. Opening the order marks the material seen through the displayed
timestamp. Another arrival raises a new notice. A system message explains the pending selection.

Prompt delivery happens outside the intake transaction under the sender's advisory lock. Failed
sends let Meta retry the retained event; recorded prompts are not sent again on replay. A crash
after provider acceptance but before recording its receipt can repeat the question, without
duplicating the request. Selection metadata prevents replayed options from becoming RFQs after
source transfer. Migration `00099_whatsapp_order_choice.sql` adds the selection and expiry data;
it does not replay historical messages. Attachment extraction and expiry processing require the
configured language model; recordings also require a transcription provider.

### Intake window

A customer rarely sends an order in one message: «Hola», the list, «y 5 de cal» and a voice note
arrive as four. Each message that would start an order is stored on the order its sender is writing,
as an attachment of that order (the text as a text file, a file as its pending Meta reference), and
nothing is read until the sender stops. `rfq_intake_window` holds one row per order: the sender, when
the window opened and when it closes. Each message pushes the close to
`RFQ_INTAKE_WINDOW_IDLE_SECONDS` after it (90 by default), never past
`RFQ_INTAKE_WINDOW_MAX_SECONDS` after the first (300). The attachment sweep skips an order whose
window is still open and is woken just after it closes; it then reads the whole order at once. The idle interval is the time before processing can begin. The total time to the receipt also includes scheduling, attachment reads, and draft generation.
Messages from one sender are serialized by an advisory lock, so two delivered together never open
two windows.

If another message extends a window after the sweep claimed its earlier messages, the sweep
returns those claims to `PENDING` immediately. Claim release is scoped by account, attachment ID
and the run's claim timestamp. An order with an unexpired processing claim cannot have only its
newest pending message claimed by another run. Once the window closes, all waiting messages are
read together; provider failures retain the existing reclaim delay.

What the window gathered decides what follows:

- The closed WhatsApp intake window earns one receipt before attachment processing starts. An unknown
  sender gets the name question in the same reply. Unreadable files and non-orders receive the same
  receipt because a seller still reviews their messages.
- **No material and no file** (a greeting or a question) is filed as a message that is not an order,
  and the order the window opened is removed.
- **A file no format reads**, sent alone, opens no window and leaves the order `FAILED`, as before.

A message that arrives after the window closed joins the sender's latest order, opened within
`RFQ_SPLIT_ORDER_WINDOW_MINUTES`, while no one has quoted it (still being read, or a draft not
archived). The sweep reads the new material with the existing draft as reference context, never
creating a second draft version. Explicit additions and final-quantity replacements consolidate a
unique compatible catalog product; ambiguous intent, changed commercial terms and seller-edited
quantities remain separate flagged lines for review. The order is marked appended and the window
records both new line IDs and reversible quantity changes. Applied attachment IDs are committed
with the draft so a retry after a worker closeout failure cannot add quantities twice. The seller
sees «Se sumaron mensajes que llegaron después» with «Separar en otro pedido»
(`POST /v1/rfqs/{rfqId}/split-appended`), which removes new lines, restores pre-append quantities,
moves the later messages and files to a new order with its own processing window, and has the
sweep read it. If the seller edited an accumulated line afterwards, splitting returns a conflict
without moving material or overwriting that edit. Once the order was quoted, a
later message is a new order, shown with «Otro pedido de este cliente».

A **reaction** (👍 on a quote message) is materialized as a message whose text is the emoji, but only
when its sender has a live quote conversation: it joins that conversation like any reply, and with no
conversation it is dropped, so a reaction never becomes an order. Removing a reaction (an empty
emoji) is ignored.

## Delivery statuses

The same `messages` field carries the statuses Meta reports for messages a branch number sent. Each
one names the message by the `wamid` stored in `quote_send.provider_reference`, and moves that send
forward only: `delivered` → `DELIVERED`, `read` → `VIEWED`, `failed` → `FAILED` (from `SENT` only, so
a late failure never undoes a delivery). `sent` repeats what the send call already recorded and is
skipped. Meta may report out of order, so one delivery keeps only the furthest status per message,
and the update never moves a send backwards.

The first `read` also stamps `quote_send.viewed_at`. The portal stamps it too, and moves a sent or
delivered send to `VIEWED`, once the quote has rendered for the signed-in customer
(`POST /v1/customer/sites/{hostname}/quote-sends/{token}/viewed`); a link preview that only fetches
the page does not count. The order list reads the quote's current version only and carries the first
sight through any of its links, a follow-up's included (`viewed_at`), when its sent delivery expires
(`expires_at`), and how the latest send operation went (`last_delivery_status`, the best outcome among
the phones and addresses it reached, the portal publication left out), which is what the seller's
queue reads.

A status resolves its channel by `metadata.phone_number_id` and is applied in that channel's tenant
transaction. Statuses for a channel whose account or branch is inactive are dropped rather than
retried: they describe messages already sent, and nothing waits on them. A `wamid` that is not a
quote send on that channel (a contact code, a registration
link, a message from another number) is ignored. Error `131047` means the customer last wrote more
than 24 hours earlier, so Meta refused free text; the send shows as failed on the order's timeline
and the log records the code.

## Conversation routing

Before a message becomes an order, `ConversationService.Route` checks whether its sender is
answering a quote. Within the branch the channel resolves to, a candidate is a quote whose latest
successful `quote_send` on **the same channel** went to the sender, where that send has not expired
and the quote is `SENT`, `CHANGE_REQUESTED` or `ACCEPTED` and not archived. `client.phone` plays no part: the
send's destination is the address the quote actually reached.

- **The sender's forms.** Meta's `wa_id` is digits only, and an Argentine mobile is written both
  with and without the 9 after `54`; `domain.InboundSenderDestinations` returns `+<wa_id>` plus the
  other Argentine form, and either matches a destination. An email sender is its bare address,
  lowercased as sends store it.
- **A named quote wins.** A message naming one of the sender's live quotes by number (`COT-000027`,
  `#27`, «cotización 27», «la 27»; `domain.QuoteReferences`) joins that quote. A number that is not
  one of them, or one followed by «de» («la 9 de julio»), is ignored. The other live quotes stay
  counted, so an acceptance among several still waits for the seller.
- **Otherwise the newest send wins.** Several live quotes for one sender route to the one sent last;
  the stored `quote_message.other_live_quotes` counts the rest, so the seller can be told the message
  may belong to another quote. A batch the model reads as a separate order (`NEW_ORDER`) goes on to
  intake (see the RFQ pipeline's conversation handler).
- **Locks.** The candidate read is unlocked, so each candidate is locked (`SELECT … FOR UPDATE`, the
  same row lock the edit paths take first) and re-checked; one a seller archived or closed meanwhile is
  skipped.
- **An explicit new order** bypasses conversation routing and earlier intake windows. The shared
  affirmative-request detector also used by email recognizes declarations such as "Quiero hacer un
  pedido nuevo: 3 bolsas de cemento". Questions, negations and ordinary follow-ups retain the usual
  routing. Provider reservations and sender locks keep retries on the same new RFQ.
- **An accepted quote** still takes its customer's follow-up messages: they join its conversation as recorded
  messages that open no window, so no handler reads them and the seller sees what was said after
  the acceptance.
- **No match** creates the RFQ exactly as before.

A joined message is written in one tenant transaction with its reservation: the `CLIENT`
`quote_message`, its window, and the `inbound_channel_message` pointing at it. The router takes a
resolved route and a sender, not a WhatsApp payload, and the Gmail inbox uses it too (see
[Gmail intake](gmail-intake.md)). A `NEW_ORDER` batch becomes an order on the channel its messages
arrived through.

### Message windows

A `CLIENT` message opens the quote's `OPEN` `message_batch` or extends it, in one
`INSERT … ON CONFLICT` on `uq_message_batch_open`, so concurrent replies share one window:

```text
closes_at = min(now + CONVERSATION_WINDOW_RESET_SECONDS, opened_at + CONVERSATION_WINDOW_MAX_SECONDS)
```

`SELLER` and `SYSTEM` messages are context and never open or extend a window. Defaults are 120 s
and 600 s; startup refuses a cap that does not exceed the reset. `CONVERSATION_CONTEXT_MESSAGES`
(10) is how many earlier messages of any author travel with a batch as context. Routing never
changes `quote.current_status`.

### Closing and processing batches

A sweep closes the due windows and works the queue, across every account on the owner pool:

1. **Close.** Each page locks up to `CONVERSATION_SWEEP_BATCH_SIZE` quotes with a window due
   (`closes_at <= now`), skipping a quote another transaction holds, then in the same transaction
   moves their windows to `CLOSED` (`closed_at` from the database's clock, so instance skew cannot
   reorder the queue) and stamps every unbatched `CLIENT` message of the
   quote with the batch. The quote is locked before its window, the order routing follows too, so a
   message either lands before the close and joins the batch or after it and opens the next window.
2. **Reclaim.** A `PROCESSING` batch whose `processing_started_at` is older than
   `CONVERSATION_PROCESSING_TIMEOUT_SECONDS` plus one ticker interval lost its worker: it counts
   the attempt and returns to `CLOSED`, or `FAILED` once `attempts` reaches
   `CONVERSATION_MAX_ATTEMPTS`.
3. **Process.** One statement claims the oldest `CLOSED` batch that heads its quote's queue by
   `(closed_at, id)` on a quote with no `PROCESSING` batch (`FOR UPDATE SKIP LOCKED`), and
   `uq_message_batch_processing` refuses a second claim on one quote should two workers race (the
   loser moves on to the next batch). The
   claimed batch goes to the `ConversationBatchHandler` port with one attempt's timeout, then
   `PROCESSED`; an error counts an attempt and returns it to `CLOSED` (`last_error`), or `FAILED` at
   the limit, and the quote's next batch waits behind it until then. Each batch gets one attempt
   per pass, so retries are spaced by the cadence. A shutdown hands the claim back uncounted.

Every write that settles a claim matches its `processing_started_at`, so a worker that was reclaimed
and comes back late changes nothing; those writes outlive a shutdown but are bounded at 10 s. The
handler owns every quote write a batch causes, the `SENT` → `CHANGE_REQUESTED` move included, and
its transactions take `MessageBatchRepository.LockClaim` right after the quote's lock: a lost claim
is refused with a conflict, and a claim it holds cannot be reclaimed until it commits. Both binaries
bind the batch change handler ([rfq-pipeline.md](rfq-pipeline.md#conversation-batch-handler)). A
handler error wrapping `domain.ErrBatchUnprocessable` — the quote was archived or closed after its
window closed — spends the batch's last attempt at once and leaves it `FAILED` with the reason in
`last_error` and `failure_reason = UNPROCESSABLE`; one that ran out of attempts is
`ATTEMPTS_EXHAUSTED`, the only kind the seller can send back to the queue. Either way the failed
batch goes back to the handler, which moves a still-`SENT` quote to `CHANGE_REQUESTED` with its
draft open, so a reply nobody read still reaches the seller. The webapp's «Pedir cambios» enters the same queue as a batch closed in its own
transaction.

The API runs the sweep on an in-process ticker every `CONVERSATION_TICKER_SECONDS` (30), one pass at
a time, stopped and awaited on shutdown before the pools close. The `conversation-batches`
scheduled job runs the same sweep every 15 minutes as a backstop
([scheduled-jobs.md](scheduled-jobs.md)); the two may overlap safely.

When a seller opens the send dialog for an RFQ that entered through WhatsApp, Coti reads that
retained sender and pre-fills it as the editable WhatsApp recipient. Meta supplies it as a
digits-only `wa_id`, which Coti exposes to the UI in E.164 form. This is channel-delivery context,
not a client write: an inbound message neither creates nor updates a `client` record.

## Outbound quote delivery

`POST /v1/quotes/{quoteId}/sends` already creates a durable `quote_send` before contacting a
provider. For the selected branch's active WhatsApp channel, Coti opens that channel's encrypted
credentials only in memory, posts a text message with the public quote link to Meta, and stores
Meta's message ID as `provider_reference`. If Meta rejects the call, the individual delivery is
recorded as `FAILED`; email, when selected, still runs independently. The seller can also send
solely by email without selecting a WhatsApp destination.

When a branch has several active channels of the selected type, delivery uses the RFQ's original
channel if it is among them. This applies to both WhatsApp and email; for a different type with
several active channels, delivery is refused because no channel was selected. A single
active channel remains usable even if the original channel is no longer active.

Use a dedicated test recipient added in Meta while the app is in development. A production number
requires Meta's production registration and the usual business verification; the integration code
does not make an unregistered number sendable.

### Customer-service window

Meta accepts free text only within 24 hours of the customer's last message to that number. Before a
quote or a follow-up creates any `quote_send`, the API looks for a message from each WhatsApp
destination on the channel the send goes out through, received within the last 24 hours
(`inbound_channel_message.provider_received_at`, every form `domain.InboundSenderDestinations`
returns, with and without the plus). When one destination has none:

- **A template is configured** for that send (`WHATSAPP_QUOTE_TEMPLATE` for a quote,
  `WHATSAPP_FOLLOWUP_TEMPLATE` for a follow-up): that destination receives the approved template
  instead of the text, and destinations inside the window keep the text.
- **None is configured:** the whole request is refused with 422 `WHATSAPP_WINDOW_CLOSED` before
  anything is created or sent, and the seller sends by email instead.

Template parameters cannot hold a newline, a tab or four spaces in a row, so each value is flattened.
The templates are registered in each number's WhatsApp Business Account, category UTILITY, under the
configured name and language, with exactly these bodies (Coti fills the variables in this order and
stores the filled text, link left out, in the quote's conversation):

- **Quote:** a DOCUMENT header (the quote PDF, uploaded to Meta per send so it never needs a public
  URL; a send whose PDF cannot be read fails without calling Meta), then:

  ```text
  Hola, {{1}} te envía la cotización de tu pedido.

  Total: {{2}}
  Válida hasta el {{3}}

  Podés verla y responderla desde este enlace:
  {{4}}

  Si tenés dudas, respondé este mensaje.
  ```

  `{{1}}` supplier, `{{2}}` total, `{{3}}` validity date (`d/m/yyyy`), `{{4}}` the destination's link
  (the order, or the sign-up that returns to it).

- **Follow-up:** no header, then:

  ```text
  Hola, te escribimos de {{1}} por la cotización que te enviamos.

  {{2}}

  Podés verla desde este enlace:
  {{3}}

  Si tenés dudas, respondé este mensaje.
  ```

  `{{1}}` supplier, `{{2}}` the seller's follow-up text (at most 700 characters), `{{3}}` the link.

In WhatsApp Manager, create the Utility templates as `coti_quote` and `coti_followup` in
Spanish (Argentina), code `es_AR`. Provide sample values for each body parameter and a sample PDF
for the quote's document header. Every supplier WABA that sends outside the service window needs
its own approved copies under these same app-wide names.

After both templates show Approved in the target WABA, set `WHATSAPP_QUOTE_TEMPLATE=coti_quote`
and `WHATSAPP_FOLLOWUP_TEMPLATE=coti_followup` in the API deployment and mirror both values in
the deployment specs. Verify the quote's PDF and the follow-up text with a test recipient outside
the service window. See [Meta's template reference](https://developers.facebook.com/docs/graph-api/reference/whats-app-business-account/message_templates/).

The check happens again just before dispatch, so a send whose window closed in between still gets
the template; one that closes after Meta accepted the text comes back as error `131047` (see
[delivery statuses](#delivery-statuses)).

Meta's development recipient allow-list can reject an Argentine inbound `wa_id` (`549...`) even
when it accepts the same test recipient without the mobile prefix (`54...`). In development only,
when Meta responds with the specific recipient-not-allowed code `131030`, Coti retries once with
that alternate representation. The inbound default and production sends retain the canonical
`+549...` value; the fallback is not enabled in production.
