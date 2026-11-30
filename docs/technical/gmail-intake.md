# Gmail intake

An administrator connects one Gmail or Google Workspace mailbox to each branch email channel on
the branch's page, **Settings → Branches → (branch name)**. Its email card displays the branch
address and lets the administrator edit that address alone or authorize Gmail intake; Google's
callback returns to the same branch page with the outcome. The action opens Google's permission screen so
Coti can read incoming messages and attachments and create RFQs. Reserved `.test` addresses display
a setup notice instead of offering authorization. A registered address alone does not confirm an
active Gmail connection. The Google account's primary address
must match the branch email address. The
connection is only for incoming requests; outbound quote delivery uses the configured mail
transport and requires the seller's action.

Incoming email is Gmail or Google Workspace only: a branch mailbox at Outlook, Hotmail, Yahoo or any
other provider cannot be connected, because Coti reads the mailbox through Google's API. A
forwarding address per branch that receives from any provider is planned after this release.

## Google setup

Enable the Gmail API in a Google Cloud project, configure its OAuth consent screen, and create a web
application OAuth client. Register the public API callback URL exactly as
`GMAIL_OAUTH_REDIRECT_URL`, for example `https://api.example.com/v1/public/gmail/callback`.
For local testing Google supports `http://localhost:8000/v1/public/gmail/callback`.
For the DigitalOcean App Platform ingress in this repository, the public callback is
`https://<primary-domain>/api/v1/public/gmail/callback`: ingress removes `/api` before forwarding
the request to the API.
Set `GMAIL_OAUTH_CLIENT_ID`, `GMAIL_OAUTH_CLIENT_SECRET`, `GMAIL_OAUTH_REDIRECT_URL` and the
32-byte base64 `CHANNEL_CONFIG_ENCRYPTION_KEY` on the API. With all Gmail OAuth settings empty,
the connector is disabled. The authenticated, administrator-only authorization endpoint then
returns `503 NOT_CONFIGURED`, which the backoffice explains as unavailable Gmail intake in that
environment. Keep the client secret and encryption key outside source control.

The connector requests `https://www.googleapis.com/auth/gmail.readonly`, a restricted Google scope.
Google's verification requirements and, where applicable, security assessment must be completed
before allowing external users to connect. See [Gmail API scope requirements](https://developers.google.com/workspace/gmail/api/auth/scopes)
and [Google OAuth for web applications](https://developers.google.com/identity/protocols/oauth2/web-server).
During testing, access depends on the consent screen's publishing status and authorized test users.
An external application in Google's Testing state receives refresh tokens that expire after seven
days for this scope; reconnect the mailbox from branch settings to continue the test. See Google's
[refresh token expiration rules](https://developers.google.com/identity/protocols/oauth2#expiration).

## Operation

The authorization uses a short-lived single-use state and PKCE. The refresh token is encrypted with
AES-256-GCM under `CHANNEL_CONFIG_ENCRYPTION_KEY`; credentials never reach the frontend and message
contents are not written to request logs. The branch address is checked again when authorization
finishes and each time an incoming message is persisted. Closing the channel or changing the
address stops the old mailbox from being routed to that branch.

The API polls connected mailboxes every `GMAIL_POLL_INTERVAL_SECONDS` (30 by default). It stores
the original RFC 5322 message, body and attachments before waking the existing attachment extraction
job. Unsupported or unreadable material is retained for seller review; the model never sends a
response. Each provider message is idempotent within its channel. A cursor is advanced only after
the whole page sequence is durable. When history expires, the connector lists inbox messages since
the connection and then resumes from a cursor captured before that listing, so concurrent arrivals
are not skipped. The same initial listing covers messages received during authorization.

Monitor the API log for `gmail mailbox synchronization failed`; a successful connection message
confirms the authorization completed, not that later synchronization is healthy. If authorization
expires or is revoked, reconnect the same branch mailbox. Its last durable cursor is retained so
synchronization can resume without reprocessing already recorded messages.

Automated mail — `Auto-Submitted`, `Precedence` bulk/list/junk or mailing-list headers, or a
no-reply/bounce sender — is kept as a non-order of kind `AUTOMATED` with no RFQ and no stored file.
A mail from an address a live quote was sent to continues that quote's conversation, as a WhatsApp
message does (see [Conversation routing](whatsapp-cloud-api.md#conversation-routing)): a reply goes
to the quote of its own thread's order when that quote is live and was sent to the sender, and any
other mail to the sender's newest live quote, or the one it names in its subject or text. Only the
reply's own text is kept, and the conversation handler decides whether it changes the quote, answers
it or is a new order. A reply whose thread's order is closed does not move to another quote. A mail
carrying files, and a forward, always opens an order, since a conversation keeps no files; only inline
images totalling up to `GMAIL_SIGNATURE_IMAGE_MAX_BYTES` (64 KB by default, a signature's logo) let a mail through.

Coti's own mail answers inside the customer's thread. The receipt acknowledgement and name prompt
reply to the mail that arrived; a quote or follow-up emailed to the address an order came from
replies to that order's first mail. Each carries `In-Reply-To`/`References` with the customer's
`Message-ID` and answers their subject ("Re: <subject>"), so the customer's next reply lists that
mail and reaches the order or its quote. A quote emailed anywhere else names its reference
(`COT-000027`) in the subject, which conversation routing reads.

Each stored message keeps its `Message-ID` and Gmail thread id. A reply (one carrying `In-Reply-To`
or `References`) from the same sender joins the order its thread belongs to while that order is
still open to new material: received and not yet read, or with a draft quote not yet sent. Only the
reply's own text is added, without the quoted history, and the order is marked as having received
more messages so the seller can split them apart. A reply that matches an exact earlier message wins
over one that only shares the thread. Any other inbox message, including one with the same subject
but no reply headers, is a separate request; a forward always is one, read in full.

Thread correlation has no age cutoff: a reply to an editable order from several days ago still
joins that order. For mail stored before threading was introduced, synchronization reads the Gmail
thread's message identifiers before routing a reply and fills missing identifiers only on matching
messages already stored for that sender on the same branch and channel. Outgoing quotes and
follow-ups can also look up the original message identifier directly in that branch's connected
mailbox. Both lookups use Gmail metadata only.

An explicit affirmative declaration such as `Es un pedido nuevo` or
`Necesito cotizar un pedido nuevo` in the sender's own reply opens a separate RFQ, even inside
the same thread or when the sender has a live quote. These routing declarations are recognized
deterministically before conversation/name-reply routing. Quoted history, signatures, questions,
negations and ambiguous wording do not trigger this override. Existing model-based conversation
classification handles other live-quote replies; an ambiguous unquoted-order reply stays attached
for seller review and can be split manually. Provider-message retries reuse the same RFQ.

`GMAIL_REQUEST_TIMEOUT_SECONDS` limits each provider request. `GMAIL_MAX_RAW_BYTES`,
`GMAIL_MAX_JSON_BYTES` and `GMAIL_MAX_MIME_PARTS` bound message processing. A message larger than
the configured raw or response limit stops cursor advancement and remains in Gmail for a later
retry after the limit is adjusted. Individual attachments beyond `STORAGE_MAX_FILE_SIZE_BYTES`
remain stored for review but are not sent to extraction. The scheduled extraction job remains a
backstop if the API process stops between persistence and its wake-up.

In production, all API replicas need a shared durable object store and the same encryption key.
Deploy migrations before enabling the connector. Gmail authorization and live delivery require a
real Google account and project; automated tests use provider doubles.
