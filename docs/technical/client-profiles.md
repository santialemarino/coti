# Client profiles and verified contacts

## Identity and required data

A supplier has one active commercial profile per CUIT/CUIL. Profiles created from unknown senders
begin without a fiscal identifier; their verified phone or email identifies their channel history.
There is no stored provisional boolean. New profiles require at least one phone or email; one the
seller leaves unnamed takes the name the request carried (a WhatsApp profile name), else its phone, else its email. Seller-created profiles
and unknown channel senders never receive a CUIT from seller input or message declarations.

A contact is verified only by proof: the channel a message arrived from (`source` CHANNEL, or a
reply that joined a quote sent to that contact, which verifies the contact on the quote's profile),
or the customer's own proof (a code, a registration proof or a Google-proven address), which also
leaves a `customer_contact_ownership` row. A contact a seller typed is stored unverified
(`verified_at` has no default), so it routes no new order, and a customer who later proves it gets
the seller's profile only when the seller confirms the join: a typo alone cannot hand one customer's
history to another.

A **registered** profile is one with a customer account: an active `customer_identity` holding its
CUIT. A CUIT alone, such as one recorded on a legacy profile, does not make a profile registered.

Client lists and quotation-association matches expose `registered` using that definition. Lists
and individual profiles also expose `name_pending`: at least one non-retired contact has an account-
scoped `REQUEST_NAME` outbox entry whose status is not `COMPLETED`. Pending, sending, sent and failed
requests all count; a completed request or retired contact does not. These flags are derived on read.
Quotation associations read candidate registration in one batch, including the current client.

Phones are stored in E.164 by `domain.CanonicalPhone`, which writes a ten-digit Argentine number
(area 11, 2xx or 3xx) in the `+549` form WhatsApp reports, so `+54 11 …` and `+54 9 11 …` are one
contact everywhere: seller entry, customer profiles, inbound senders and suggestions. The rule
cannot tell a landline from a mobile: in E.164 `+54 11 …` without the 9 is a landline, so a WhatsApp
Business account on a landline is stored with the 9 too. Its own messages, which Meta reports without
the 9, go through the same rewrite and still match; a send to the stored form may not reach it.

Customer registration requires a checksum-valid CUIT/CUIL, full name, credentials and at least one
contact. Registration creates or adopts (see below) the supplier's unique fiscal profile in the same transaction
as the identity and session. Only registration assigns the CUIT. Subsequent profile, quotation-send
and fiscal edits cannot assign, replace or clear it; PostgreSQL also rejects changing a non-null
client tax identifier. Credentials remain supplier-scoped and separate from commercial contacts.

## Google sign-up

A first Google sign-in completes registration on /google-complete with the full name, the CUIT/CUIL
and at least one contact, like a password registration. The Google address is never copied to the
profile on its own: the screen offers it as an unchecked option, and only when Google's ID token
says `email_verified`; the API refuses the option for an address Google did not verify. Otherwise the
customer enters a WhatsApp or another email, which stays unverified until a code confirms it.

A checked address counts as verified only when Google proves current control of the mailbox: a
`@gmail.com` or `@googlemail.com` address, or a Google Workspace account whose `hd` (hosted domain)
claim equals the address's domain. For any other domain Google proved control only once, when the
account was created, and the mailbox may have changed hands since; that address joins as an
unverified contact and goes through the usual code. The rule lives in one function,
`googleContactEmail`. The exchange returns `signup_email_proven`, which the webapp keeps beside the
offered address so the checkbox says «(después lo verificás con un código)» when it applies.

A proven Google address goes through the same step as a confirmed code, inside the registration
transaction: it merges the provisional profile that holds the address verified, counts toward
`uq_verified_client_contact`, records the customer's ownership and becomes the main contact under
the usual default. It is the primary email even when the customer also typed another one. On an
adopted earlier profile it proves ownership exactly when the profile already had that address (see
below). An address already verified on another CUIT/CUIL's profile is refused with 409
`CONTACT_IN_USE`, and the registration is not created.

## Customer profile

GET and PUT /v1/customer/sites/{hostname}/profile authorize the exact authenticated CUIT and supplier.
A request body cannot choose another profile. The customer portal's My data page manages the name,
phones, emails, legal name, IVA condition and fiscal address. Fiscal fields are optional; the full
name and at least one contact remain mandatory. Fields are added one at a time with a plus button;
there is no declared quantity or multiple-contact switch.

The contact array contains kind, value and primary. Supported kinds are WHATSAPP and EMAIL. Phones
use E.164 and emails are trimmed and lowercased. Duplicate normalized entries are rejected. Each
populated kind has exactly one primary. Removing its primary requires a replacement unless the
whole kind is removed. Scalar client.phone and client.email project those primaries for compatibility,
except at registration: a new account's contacts stay off them until the customer proves one or saves
the profile again.

New customer-managed contacts remain unverified. Requesting a proof uses POST
/profile/contacts/verification; confirming uses POST /profile/contacts/verification/confirm under
the same supplier-scoped customer prefix. Email uses a random link capability; confirmation requires
an explicit action on /verify-contact; loading the page does not consume the capability.

WhatsApp is proved by a message the customer sends, so the number is never typed. The request needs
no `value`: it returns the customer's live WhatsApp proof, or starts one, with a six-digit `code` and
a `whatsapp_link` (`https://wa.me/<number>?text=VERIFICAR%20<code>`) to the number the quote in
`next` went out on, else its branch's, else the account's first active WhatsApp channel that shows a
number (`channel.identifier`); with none, 503 `NOT_CONFIGURED`. The code is an HMAC of the challenge
id under `AUTH_JWT_SECRET`, so GET /profile/contacts/verification/{id} shows it again while pending,
and the challenge stores only its hash, scoped to the supplier. The challenge's `value` stays empty
until the message arrives, and the code can never be typed into the confirm route.

The WhatsApp webhook intercepts a text that is exactly «VERIFICAR 123456» (case, a colon and a final
period tolerated) before conversation routing and intake, so it never becomes an order, a reply or a
non-order, and is not stored as an inbound message. The sender's number (`+` + wa_id, normalized)
joins the customer's profile if missing and goes through the same proof as a confirmed code
(merge, ownership, «Coincidencias» observations); the challenge then records that number as its
`value` and `proved_at`. The sender gets one fixed reply through the same channel: verified; code
invalid, expired or spent by another number; or the number already verified on another account
(the proof stays pending). A redelivered message gets the same answer and changes nothing.
Every wrong, expired or spent code is a failure against the sending number
(`client_contact_challenge_failure` with no challenge, migration 00092), so it counts toward the
same per-supplier lockout as a wrong typed code; a number past it gets no answer and proves
nothing, even with the right code. Rotating `AUTH_JWT_SECRET` voids the pending WhatsApp proofs,
which the customer simply requests again.

A request may carry `next`, the portal page to return to (`/quotes/{token}`, `/orders/{id}`,
`/orders`, `/new-request`, `/profile`; anything else is dropped). It is stored with the challenge
(`next_path`) and never travels in the emailed link: confirming returns it, and GET
/profile/contacts/verification/{id} tells the customer which contact a proof is for, its state
(`PENDING`, `VERIFIED`, `EXPIRED`) and where it returns. Sign-up sends the proofs at once with the
destination it came for. A quote link that the account cannot open yet leads to /verify-contact
with the quote as `next`; once a contact is proved the page continues there, and a quote still not
visible gets a screen saying so instead of a 404.

A proof born from a quote's link opens that quote at once, even when it was sent before the contact
was verified: the delivery proof in `customer_order_repo.go` also accepts a live send (`expires_at`
in the future) of the same quote to the same destination when the customer holds a proved challenge
(`proved_at`, set only on a successful confirm, never when a newer request cancels it) whose
`next_path` is `/quotes/{token}` of a send of that quote to that destination. Earlier sends to the
contact, expired sends, other destinations and other quotes keep the rule that a send must follow
the contact's verification, so they wait for «Coincidencias» or the seller's merge.

Challenges store only hashes, are bound to the customer, profile and supplier, expire, enforce a
resend cooldown and count failed attempts. Invalid attempts commit their count without transferring
history. A proof for a destination owned by another fiscal profile is refused. A verified destination
can belong to only one live profile per supplier. Pending claims do not establish ownership.

Successful proof absorbs a provisional profile only when that profile's contact originated from an
inbound message: the sender opened it by writing in (`source` CHANNEL from creation). Verification
never changes `source`, so the origin stays answerable. Where a seller typed the contact (`source`
SELLER or LEGACY), even if a reply to a quote later verified it, the profile is not merged: its
verification passes to the customer's profile, the proof raises a PENDING «Coincidencias» case from
it to the customer's profile, and the seller joins them from there (see
[Seller actions](#seller-actions-on-provisional-profiles)). Otherwise a mistyped number, a stranger's
reply and that stranger's registration would hand over the seller's history with no one confirming
it. An automatic merge retains the source
profile and its provenance, sets merged_into, retires its old contacts, unions commercial contacts
and tags, and moves RFQ, quotation and notification history to the fiscal profile. The registered
name prevails. Only the proved contact becomes verified; other newly imported contacts remain
pending. Successful proof also records customer-specific contact ownership and snapshots access
to the source orders before the merge. Delivery destinations already recorded on sends remain
immutable. Staff reach a registered profile through that confirmed join or through a seller merge
into the account, whose orders the portal holds back until the customer's proof (see
[Seller actions](#seller-actions-on-provisional-profiles)).

The source's other contacts keep routing. An inbound message from one of them attaches to the fiscal
profile, with no new provisional profile and no name question. The marker is the source's retired,
verified contact row together with `merged_into`; no column records it. Routing gives no ownership:
the contact stays pending on the fiscal profile, has no `customer_contact_ownership` row, and its
new orders reach the customer only through the profile's own history. Routing yields to a live
verified contact: once anyone in the supplier proves that destination, messages go to the profile
that proved it. Routing stops when the customer removes the pending copy from their profile, and
resumes if they add it back while no profile holds the destination verified. When several merges
retired the same destination and their survivors all hold a copy, the latest merge routes.

Every merge, whichever path ran it, also fills the target's empty DNI, legal name, IVA condition and
fiscal address from the source without overwriting a value the target holds, repoints any profile
already merged into the source so `merged_into` always names a live profile, settles any open name
question to the source's contacts (so a late reply cannot rename the target), settles pending contact
observations whose two profiles now share a survivor in every branch, and writes a
`client_merge_audit` row (source, target, `merged_by`, `merged_at`; `merged_by` is NULL when the
customer's own proof merged them; `requires_customer_proof` and `customer_confirmed_at` for a seller
merge into an account).

## Seller actions on provisional profiles

The shell reads pending contact suggestions on the server, like the order queue. An empty clients
rail therefore renders the shared empty state immediately; its background refresh can still report
and retry a failed request. The full suggestions page uses the same server read.

A profile without a customer account is the seller's to tidy, CUIT or not; a registered one belongs to
its customer.

- **Delete.** An administrator can delete an unused, unregistered profile with `DELETE /v1/clients/{id}`. A profile referenced by orders, portal ownership, or retained contact history returns `409`.
- **Rename.** `PUT /v1/clients/{id}/name` sets the name of a profile without a customer account, for
  one that kept a WhatsApp display name, and settles any open name question to its contacts so a late
  reply cannot overwrite the correction. A registered profile answers **403** `CLIENT_REGISTERED`.
  `GET /v1/clients/{id}` returns `registered`; the client detail shows the name with an inline
  editor, or, on a registered profile, a line saying the customer manages it and can join another
  profile by verifying its contact from the portal.
- **Merge.** `POST /v1/clients/{id}/merge` with `source_client_id` merges the source into the path
  profile and answers `survivor_client_id`. `GET /v1/clients/{id}/merge-candidates` lists the
  profiles a merge would accept. The profile whose orders move must be within the caller's reach:
  every order in the caller's branches and, for a seller, no quote of another seller (**403**
  `CLIENT_OUT_OF_REACH`). A profile merged elsewhere is **409** `CLIENT_MERGED`, and another
  account's is **404**; repeating a merge that already happened answers the same survivor without
  moving anything again. Both profiles are locked with the same per-profile key inbound routing
  takes, so a message arriving mid-merge routes to the survivor.
  - **Two profiles without a customer account.** The path profile survives. A CUIT never ends up on
    a merged profile: when only the source carries one the source survives instead, and two
    different CUITs are **409** `CLIENT_TAX_ID_CONFLICT` (the candidates list leaves them out). The
    source's notes are appended to the target's. Its orders, tags and notifications move; its live
    contacts retire and the target gets a copy of each that keeps its channel verification, so they
    route to the target directly and a customer who later proves one brings the whole merged history
    in.
  - **Into a customer's account.** A profile without a CUIT merges into an account whichever side
    the seller named: the account always survives. The seller sees the history together at once and
    new orders from the merged contacts route to the account, but the copies arrive unverified and
    never primary, and the merged orders are listed in `client_merge_rfq` and kept out of the
    customer's portal while the audit row's `customer_confirmed_at` is NULL. Orders a merged contact
    brings later are held the same way, and the portal profile does not list the unverified copies.
    Proving any contact the merged profile held (the portal's contact verification, or a contact the
    customer had already proved at merge time) sets `customer_confirmed_at`, and the orders appear
    whole, as with a proof merge. A wrong merge therefore never shows one person's orders to another; the
    seller still sees everything. Two accounts are **403** `CLIENT_REGISTERED`.
- **Coincidencias.** `GET /v1/client-contact-suggestions` lists the PENDING observations in the
  caller's branches, with both profiles' names and whether either is registered. Besides the shared
  contacts migrations 00062 and 00077 raised, a case opens when a seller types, for a new profile, a
  contact another live profile holds (verified or not), and when an inbound sender matches only
  unverified contacts: the sender gets its own provisional profile and the case links it to each
  profile holding the contact. One pending case per pair of profiles, whichever contact raised it,
  filed under the branch that saw it; the list shows one case per pair of surviving profiles and none
  whose two sides a merge already made one. `PUT /v1/client-contact-suggestions/{id}` takes
  `MERGE`, which runs the same merge into the candidate (or into the source when `keep_client_id`
  names it; any other id is **422**), or `SEPARATE`, which dismisses the case and every other pending
  case between the same two survivors within the caller's branch scope. Either action records the seller and
  time. A join copies the provisional profile's contacts unverified, except the proved case contact. A side merged since the case was raised is settled on
  the profile it ended up in, and a case whose two sides already share one survivor is just marked
  merged. With a customer account on one side, `MERGE` joins the other, provisional profile into the
  account, which always survives (a `keep_client_id` naming the provisional side is **403**
  `CLIENT_REGISTERED`): only once the account's customer has proved the case's contact (else **409**
  `CLIENT_CONTACT_UNPROVED`), with the provisional profile's orders in the caller's reach and no CUIT
  of its own. The join snapshots the provisional orders for that customer, as a proof merge does, and
  writes the audit row with the seller. The list's `account_join_ready` says when it is allowed: the
  backoffice then offers «Unir a la cuenta del cliente», otherwise only the dismissal and a hint that
  the customer verifies the contact from the portal first. Accounts on both sides are **403**.
  Pending observations display the current surviving profiles, including their registration state.
- **Old links.** `GET /v1/clients/{id}` on a merged profile answers with the profile it ended up in,
  and the backoffice redirects the old URL there.

## Adopting an earlier profile

A CUIT is public, so registering one that an earlier seller-entered profile already carries links
the identity to that profile without showing or changing it. The profile counts as proved once the
customer verifies a contact it had before the identity existed — the ownership row with
`includes_profile_history`, the same proof that opens the profile's earlier orders. A profile created
with or after the identity is proved from the start.

Until then the profile keeps its name, fiscal data, contacts and primaries, and the seller sees it
unchanged. `client_contact.declared_by` records which identity entered each contact. GET /profile
returns `ownership_unproved: true`, the name the customer entered (held on `customer_identity.name`)
and only the contacts it declared, ordered by value with the first of each kind shown as primary, so
neither tells which of them the profile already had. No fiscal data is returned. PUT /profile writes
the name to the identity and replaces only the customer's own contacts: an earlier contact it omits
is kept. No customer path (PUT, a portal request, a merge on proof) sets a primary on the profile or
writes `client.phone`/`client.email` before proof, since the seller quotes and routes through them.
Fiscal data is refused with 403 `PROFILE_OWNERSHIP_UNPROVED`. A verification code goes only to a
contact the customer declared, so the owner's phone or email cannot be probed by a code request
alone. A customer can still declare the owner's value and request a code to it, within the limits
under [Abuse limits](#abuse-limits). To prove ownership the customer
declares a contact the profile already had and verifies it; from then on GET and PUT work on the
whole profile, which keeps its earlier name until the customer changes it.

## Order history

When the portal history is empty and the customer's profile or contacts are still unproved,
the page links to contact verification in **Mis datos**. Sending a quotation does not grant
profile ownership: the customer must prove a contact under the rules below before earlier
seller-entered requests appear.

GET /orders lists a request when any of these holds:

- the customer authored it in the portal;
- it belongs to a profile the customer proved (`includes_profile_history`), with its whole past;
- it belonged to a provisional profile merged into theirs on proof, which the merge snapshots;
- it arrived from a contact the customer proved, at or after that proof;
- an immutable quotation was successfully sent to that customer's verified email or WhatsApp
  at or after the customer's contact proof.

It pages by `CUSTOMER_ORDER_PAGE_SIZE`, the quotes the customer can still answer first (published,
unanswered and unexpired, so none sits on a later page) and then newest first, and answers `X-Has-More: true` when a later
page exists; the portal offers «Siguiente» only then.

Each order carries the status the customer sees: `RECEIVED` until a quotation is published to them,
`SENT` while the seller works on it, then the quote's own status. An `ACCEPTED` sale reads
`COMPLETED` («Finalizado») once it is complete by the backoffice's rule (`domain.SaleComplete`):
paid, and invoiced in the server's ARCA environment or production, invoicing waived, or invoicing
off for the account — a voucher still waiting for ARCA keeps it `ACCEPTED`. The portal shows no
badge for a status it has no copy for rather than a raw key.

Once a quotation is published to the customer, the order also carries that publication's
`reference` (the quote's reference, `COT-000042`, as every customer surface spells it), `total` and `currency` (its version's total) and `expires_at`; all
four are null before. `branch_whatsapp` and `branch_email` are the branch's active WhatsApp and
email channels, where the customer writes back, or null when it has none.

A verified destination on another client profile is refused with `CONTACT_IN_USE` before dispatch. For existing sends, ordinary delivery proof is limited to verified contacts on the order’s profile. Link-specific proof for a live pre-verification send still applies when the destination is on the order’s profile.

Outgoing delivery grants only the matching send and its paired web publication (same supplier,
branch, immutable version and idempotency operation). It does not prove ownership of the whole
commercial profile or unlock older sends. The history chooses the latest publication that this
customer can access; a later send to someone else does not replace it. Failed or pending external
deliveries cannot grant access through a web publication alone. Token reads and actions use the
same recipient checks as the order list and detail.

The last rule compares the inbound message's `provider_received_at`, the provider's arrival time,
with `customer_contact_ownership.verified_at`. A phone or email that changes hands therefore opens
only what its new owner sent: an order from a recycled company number stays with the customer who
had it then, as long as that customer registered and proved it. If the earlier holder never
registered, their orders sit on a provisional profile holding the number verified, and the new owner
who proves the number merges that profile into theirs, bringing its orders along. Ownership is timed by the first proof; repeating the proof keeps that time, and
removing the contact deletes the row, so adding it again starts a new period.

## Deterministic channel onboarding

WhatsApp and Gmail intake identify senders by verified channel contact, never by a claimed CUIT or
an inferred name. A known contact uses its existing profile without asking for a name again. An
unknown sender immediately receives a provisional profile without CUIT, using the channel display
name, or the contact value if the provider supplies none. An explicit full-name declaration takes
precedence. The request continues processing while a fixed backend message (decision 79) asks for
the full name through the same channel. The text is the same for every unknown sender, so it reveals
no profile data. AI does not draft, decide or initiate this automatic onboarding request.

Every message that opens an order also gets the fixed receipt acknowledgement (decision 94),
«Recibimos tu mensaje, un vendedor te responde a la brevedad.», by the same channel. When the name
question is due too, both go as one message. `rfq.acknowledged_at` is claimed before sending, so a
retried delivery never repeats it; a reply to a quote, a name reply, a message that is not an order
and automated mail get none. By email it threads like the name prompt. An order the conversation
handler opens from a reply it reads as a separate order (an accepted sale's customer asking for more)
gets the same acknowledgement once that order exists, sent to the sender of the batch's latest
message; a failed send is logged and never re-runs the batch.

By email the prompt answers as the supplier: it goes through the platform mailer (the only address the
provider lets Coti send as) with the supplier's name as the sender name, the customer's own subject answered ("Re: <subject>", or
"Tu pedido a <supplier>" when their mail had none), Reply-To set to the branch mailbox, and
In-Reply-To/References set to the customer's Message-ID so it threads under their mail. The Gmail connection is read-only, so it cannot send from
the mailbox itself. Mail from a `no-reply`, `mailer-daemon`, `postmaster` or `bounce*` address, or
carrying `Auto-Submitted` (other than `no`), `Precedence: bulk|list|junk`, `List-Id` or
`List-Unsubscribe`, `X-Autoreply` or `X-Autorespond`, a null `Return-Path` or a `multipart/report`
body (a bounce), never gets a prompt. Contact verification and the registration link keep their
own subjects.

A message only counts as the name reply when nothing else claims it. A live quote conversation
takes an ordinary reply first, so «Confirmo» answers the quote. An explicit name reply can complete a still-pending prompt even after a quotation was sent. A bare name requires no intervening message from the contact and no later quote send. Both forms require a prompt with status SENT delivered less than 24 hours ago. The message must have no attachments and pass the rule in
`client_contact_name_reply.go`. Greeting and closing lines («Hola», «Saludos», «Gracias») and a
leading «soy», «me llamo», «mi nombre es» or «Nombre y apellido:» are dropped. Exactly one line must
then remain, of at most 60 characters, with two to five name words (particles such as «de», «la»,
«del», «van» do not count), made of letters (plus spaces, apostrophes, hyphens and periods). Its
first word must be a known given name: the rule is anchored on an allow-list, `given_names.txt`
(common Spanish and Argentine given names, lowercase and unaccented, embedded in the binary). It must
contain no digit, link or address, no order or confirmation word (quantities, units, «necesito»,
«precio», «confirmo», «cancel…», «paso», «factura», «foto», «ya», number words and edit verbs such as
«dos», «más», «agregá» or «sumale», common materials and brands such as «cemento» or «Klaukol»), and
no word of the supplier's own catalog (product names and synonyms). A
match joins the request the prompt answered, updates the provisional name and creates no RFQ.
Anything else follows the normal flow and the prompt stays pending.

The rule is anchored rather than exhaustive because its two errors do not cost the same: taking an
order change as a name loses it, while missing a name only leaves one extra RFQ draft the seller can
discard. So a reply that does not start with a known given name, such as «Agregá dos», «Todo bien»,
a nickname or an initial, is an ordinary message: it follows the normal flow and the question stays
pending. Given names that are also everyday words (days, months, «Franco», «Ángel», «Victoria»,
«Vale») are left out of the list on purpose. A name missing from the list is added to the file. In email, the quoted message
(`>` lines, «El … escribió:», «On … wrote:», forwarded/original-message markers, Outlook headers and
the rule of `_`, `-` or `=` above them), the `-- ` signature and common mobile signatures are removed
before the rule runs, and automated mail is never a reply. The thresholds are constants, not
settings: raising them lets orders through as names.

The extractor also returns `declared_customer_name`: the full name the sender gives as their own
in the order («soy Juan Pérez», «Juan Pérez de Constructora Norte», a signature), or null for a
third party, a pickup or delivery contact, a company, or a name only on an attached document. It
is never applied. Inside the transaction that writes the draft the backend title-cases it, checks it
with `plausibleCustomerName` (the reply rule's shape without the given-name anchor: two to five name
words, letters, spaces, apostrophes and hyphens only, no order vocabulary) and stores it on
`rfq.declared_customer_name`; a WhatsApp order is linked to its profile only after the draft, so
eligibility is checked on read. The order detail returns it as `name_suggestion` only while the
profile has no customer account, its `REQUEST_NAME` question is not `COMPLETED`, and the name
differs from the current one ignoring case and accents; `twin_client_id`
names another live profile of the account already carrying it, to merge with instead of renaming.
`POST /v1/rfqs/{rfqId}/name-suggestion/dismiss` reads the order as the caller sees it (a seller only
reaches their own or unassigned orders) and sets `declared_customer_name_dismissed_at`, and a
later read of the order never brings it back. With AI off or a failed extraction there is no
suggestion and the reply rule above is unchanged. The value is never logged.

Known contacts are not prompted again. Later requests do not overwrite the confirmed name; portal
requests never overwrite an existing profile name. The original request text and provider messages
are preserved. Email retains the original reply MIME without adding its name text to the extraction
queue. Event replays remain idempotent. Observations retain the source event, branch, contact,
declared name/CUIT and original text.

A durable outbox records prompt status, the time of the last status change and provider
acknowledgement. Delivery occurs after the ingestion transaction. Failed dispatch is retried on the
contact's next message. An entry left in SENDING by a crash is claimed again once it is older than
CUSTOMER_CONTACT_PROMPT_LEASE_MINUTES, so it is never stranded; a delivery still inside its lease is
not claimed twice.

Contact detection locks normalized contact keys and then fiscal/profile keys using transaction-level
PostgreSQL advisory locks, with stable ordering. Unrelated contacts of the same supplier do not
wait for each other. The account remains part of every lock key and every tenant-scoped query;
branch-scoped ingestion and quotation operations also filter the branch. Services own transactions,
repositories never commit, and tenant tables retain RLS.

## Quotation publication and invoicing

The seller includes client_association in POST /v1/quotes/{quoteId}/sends, selecting exactly one
existing client_id or new_client. A new profile requires full name and phone or email, without CUIT.
An existing profile may retain its current immutable CUIT. Validation runs before contacting delivery
providers. WhatsApp, email-only and combined sends remain available. Successful publication assigns
the same client to RFQ and quote, records delivery outcomes and moves the quote to SENT atomically.
A completed resend retains its client and idempotency fingerprint.

Only invoicing is blocked by missing required fiscal data, including registration/CUIT. The existing
invoice checks still validate legal name, IVA condition and fiscal address as applicable. Quoting,
receiving requests and sending quotations do not require the optional fiscal fields.

The seller can explicitly send a registration/profile completion link from the client detail through
the primary contact of that channel, which may be one the seller typed: the link carries no
credential. POST /v1/clients/{clientId}/registration-link requires the active branch.
The link opens login with a destination of /profile, where the customer can register or access an
existing account and complete data. It carries no credentials or claimed CUIT. Customers with an
existing CUIT add and verify the provisional contact from their existing account.

## Main contact

Each registered profile has one main contact, the one account recovery preselects. It is always a
live contact the profile's customer verified. The customer's explicit choice is stored as
`client_contact.is_main` (a partial unique index allows one per profile, and a check refuses it on an
unverified or retired row); without a choice, the main contact is the first WhatsApp the customer
verified, else the first contact, so a WhatsApp verified later becomes the default without a write.
PUT /v1/customer/sites/{hostname}/profile/main-contact accepts only a contact the customer verified
(404 otherwise); GET /profile marks it `main`. Removing it from the profile falls back to the default.

## Account recovery

Recovery sends a one-use code to a verified contact; there is no separate recovery address. The
three public routes under /v1/customer/sites/{hostname}/auth/recovery are:

- `POST /options` with the CUIT/CUIL returns the customer's verified contacts, masked
  (`+54 9 ••• ••••-0101`, `j•••@gmail.com`), the main one first. `available` is false for a channel
  no code can reach, and `preselected` marks the first available one.
- `POST /code` with the CUIT/CUIL and a listed contact sends a six-digit code, stored hashed in
  `client_contact_challenge` with purpose `RECOVER` and bound to the supplier, the customer and the
  destination. It expires after `CUSTOMER_RECOVERY_TTL_MINUTES` and counts toward the same
  cooldown, per-supplier destination cap and cross-supplier spam cap as a verification proof.
- `POST /reset` with the code and a new password checks the password policy first, redeems the
  code (constant-time compare, `CUSTOMER_CONTACT_VERIFICATION_MAX_ATTEMPTS` tries, single use, and
  the contact must still be verified), replaces the password, revokes every session and the other
  outstanding codes, and returns a new session. A wrong code is a destination failure, so it counts
  toward the per-supplier lockout. A Google-only account gains a password this way.

The CUIT/CUIL only selects the account: nothing is granted without the code, and sellers have no
role in it. **An unknown or disabled CUIT/CUIL answers exactly like an account with no verified
contact: an empty list.** A cap or lockout refusal is the same 429 `ACCOUNT_LOCKED` a verification
proof gets. What the list reveals is only what a masked list inherently does, that an
account with at least one verified contact exists. Each route is limited per caller address and per
CUIT/CUIL named (the reset per code), on the route limiter.

A WhatsApp recovery code outside the 24-hour window needs Meta's authentication template, so while
`WHATSAPP_CONTACT_CODE_TEMPLATE` is empty WhatsApp contacts are listed but not available; the rule
lives in one function (`codeDeliverable`) and switches on with the template.

## Abuse limits

Declaring a stranger's phone or email and requesting codes for it would make Coti a spam relay, and
several accounts sharing one victim's destination could brute-force its 6-digit code. Four limits
stop that:

- **Route rate limits.** Requesting and confirming a proof (`RATE_LIMIT_CONTACT_VERIFICATION_MAX`)
  and saving the profile (`RATE_LIMIT_PROFILE_MAX`) are each counted twice per window, once by
  customer and once by client address, and answer 429 `RATE_LIMITED` past either.
- **Codes per destination, per supplier.** At most `CUSTOMER_CONTACT_VERIFICATION_DESTINATION_MAX`
  proofs go from one supplier to one destination per
  `CUSTOMER_CONTACT_VERIFICATION_DESTINATION_WINDOW_HOURS`.
- **Failures per destination, per supplier.** `CUSTOMER_CONTACT_VERIFICATION_FAILURE_MAX` wrong proofs
  against one destination at one supplier inside `CUSTOMER_CONTACT_VERIFICATION_LOCKOUT_MINUTES`,
  across every challenge, lock it at that supplier: no new code is sent and even the right one is
  refused until the failures age out. Each wrong proof is a `client_contact_challenge_failure` row.
- **Codes per destination, across suppliers.** At most `CUSTOMER_CONTACT_VERIFICATION_SPAM_MAX` proofs
  reach one destination per `CUSTOMER_CONTACT_VERIFICATION_SPAM_WINDOW_HOURS` from all suppliers
  together. It is anti-spam only, so it sits well above the per-supplier cap.
- **Contacts per profile.** PUT /profile and signup refuse a save that takes a profile past
  `CUSTOMER_PROFILE_CONTACTS_MAX` contacts with 422 `CONTACT_LIMIT`. A profile a merge already took
  past the cap can still be saved with the contacts it has.

The daily cap and the lockout count per supplier because a code only works at the supplier that sent
it: pooling them across suppliers would buy nothing against brute force and would let an attacker at
one supplier lock the real owner out of every other. Within one supplier the attacker and the owner
share the counters, so an attacker who declares the owner's destination there can still exhaust them
for that supplier; that is the accepted trade-off. The cross-supplier cap has the same limit one
level up: one person registered at enough public portals (four, with the defaults of 5 per supplier
and 20 across suppliers) can spend the whole anti-spam allowance for a destination, so its real owner
gets no code from any supplier until the window passes.

The caps are read in the database, so they hold across API instances. The counts come from
`contact_destination_activity`, a `SECURITY DEFINER` function that sees every account's rows and
returns only three numbers, and refuses an account other than the transaction's own, under a transaction-scoped advisory lock on the destination so concurrent
requests cannot both pass. A refused request or confirm answers 429 `ACCOUNT_LOCKED`, the same as the
per-customer resend cooldown, so the caller cannot tell whether another supplier asked for the
destination.

The per-address rate limit only tells customers apart when the API trusts the webapp as a proxy
(`RATE_LIMIT_TRUSTED_PROXY_HOPS` and `RATE_LIMIT_TRUSTED_PROXY_CIDRS`) and the webapp forwards the
visitor's address (`WEB_TRUSTED_PROXY_HOPS`). Without them every customer shares the webapp server's
bucket, as customer login already does.

## Configuration and migrations

| Variable                                               | Default | Purpose                                            |
| ------------------------------------------------------ | ------- | -------------------------------------------------- |
| CUSTOMER_CONTACT_VERIFICATION_TTL_MINUTES              | 10      | Contact proof lifetime                             |
| CUSTOMER_CONTACT_VERIFICATION_COOLDOWN_SECONDS         | 60      | Minimum interval between proofs                    |
| CUSTOMER_CONTACT_VERIFICATION_MAX_ATTEMPTS             | 5       | Failed-attempt limit                               |
| CUSTOMER_CONTACT_VERIFICATION_DESTINATION_MAX          | 5       | Proofs one supplier sends a destination per window |
| CUSTOMER_CONTACT_VERIFICATION_DESTINATION_WINDOW_HOURS | 24      | Window of the per-destination proof cap            |
| CUSTOMER_CONTACT_VERIFICATION_FAILURE_MAX              | 10      | Wrong proofs that lock a destination at a supplier |
| CUSTOMER_CONTACT_VERIFICATION_LOCKOUT_MINUTES          | 60      | Window the failures count over                     |
| CUSTOMER_CONTACT_VERIFICATION_SPAM_MAX                 | 20      | Proofs one destination receives from all suppliers |
| CUSTOMER_CONTACT_VERIFICATION_SPAM_WINDOW_HOURS        | 24      | Window of the cross-supplier cap                   |
| CUSTOMER_PROFILE_CONTACTS_MAX                          | 10      | Contacts a customer can save on a profile          |
| RATE_LIMIT_CONTACT_VERIFICATION_MAX                    | 5       | Proof requests or confirms per window              |
| RATE_LIMIT_PROFILE_MAX                                 | 10      | Profile saves per window                           |
| CUSTOMER_CONTACT_PROMPT_LEASE_MINUTES                  | 5       | Age at which a stuck name prompt is reclaimed      |
| CUSTOMER_RECOVERY_TTL_MINUTES                          | 15      | Account recovery code lifetime                     |
| WHATSAPP_CONTACT_CODE_TEMPLATE                         | empty   | Approved Meta authentication copy-code template    |
| WHATSAPP_CONTACT_CODE_LANGUAGE                         | es_AR   | Approved template language                         |

WhatsApp proof is unavailable until its supplier channel credentials and approved template are
configured. Email uses the configured mail adapter. Local links use CUSTOMER_GOOGLE_LOCAL_ORIGIN
when set; production uses the supplier's HTTPS hostname. Tests use fake mail/contact transports.

Migration 00060 adds the supplier-scoped unique fiscal index. Migration 00061 creates contact
collections and retained observations. Migration 00062 adds contact verification, a verified-live
unique index, challenges, onboarding outbox, composite channel scope and immutable-CUIT protection.
Legacy Argentine phones (area 11, 2xx or 3xx, written nationally or after 54) are stored in the
+549 form WhatsApp reports; a value the contact normalizer would reject stays unverified, and so
does a malformed email. The rule cannot tell a landline from a mobile, so a Buenos Aires landline
written `+54 11 4xxx xxxx` becomes `+54911 4xxx xxxx`, a mobile-shaped number, and is trusted like
any other; it only routes messages that WhatsApp reports from that exact number. Each other legacy value is trusted for channel routing with one owner per account:
the profile with a CUIT, else the most recently created one. Every other copy stays unverified
and raises a PENDING observation, with no source message or CUIT, so a seller reviews the shared
contact.
Merged sources are retired.
Migration 00063 stores customer-specific ownership and proof-gated provisional history with RLS
and composite tenant foreign keys. Legacy commercial verification does not substitute for a
customer proof; My data shows those contacts as pending until this account verifies them. No shared contact is deleted
or silently merged. Migration 00064 adds `client_contact.declared_by` and attributes existing
customer-entered contacts to the identity that entered them. Migration 00065 adds the outbox's
`status_changed_at`, backfilled from `created_at`, which bounds both the reply window and the
delivery lease. Migration 00067 drops the separate recovery email and its link challenges, adds the
challenge purpose and the main-contact flag. Migration 00068 adds `client_merge_audit` with RLS.
Migration 00069 makes `contact_destination_activity` answer only for the current account, links
each observation to its message by a composite tenant foreign key (an observation whose message is
gone or belongs to another account keeps its review and loses the link), and stops the application
role deleting a client that has a CUIT.
Migration 00077 drops the `verified_at` default and keeps a contact verified only where there is
proof (a CHANNEL contact, one with a customer ownership row, or one an inbound message from either
Argentine form of it was already routed to, per its observation); other seller-typed and legacy
contacts become unverified. It rewrites Argentine phones to the `+549` form in contacts, `client.phone`,
observations, the name-question outbox, challenges and contact history. Two rows of one profile that
become the same value fold into the `+549` row, which keeps the other's proof, flags and ownership;
two live verified rows of different profiles keep one verified (the customer-proved one, else the
first), and profiles that now share a value raise a PENDING observation, as 00062 did. It also drops
`idx_client_account_tax_id`, which duplicated the unique index. Its Down restores the default and
the index; the data rewrite stays, valid under the previous schema.
Migrations are executable; the
consolidated database schema is a reference only.

Integration tests cover proof-gated history movement, contact history bounded by the ownership
period, registered-name precedence, earlier-profile
adoption hidden until proof, immutable data,
account recovery by contact (masking, attempts, single use, WhatsApp availability, supplier
isolation, the main-contact choice), retained name replies, supplier isolation, RLS and independent-contact locks.
They also cover free-form WhatsApp and quoted email name replies, short orders that stay orders, a
quote reply that stays in its conversation, refusals after a quote or for a catalog word, the
delivered-prompt and 24-hour conditions, auto-replies and automated senders, the supplier-named
email prompt and the reclaimed delivery lease; unit tests cover the reply rule and the email
stripping case by case, and a scripts test covers the 00065 backfill.

## Profiles and accepted sales

Profiles and tags are account-scoped. Every repository access includes the account; request and
quotation operations additionally enforce branch scope. PostgreSQL RLS remains enabled. Profile
lists and details continue projecting accepted sales within the caller's branch and seller reach.
Associating a client at SENT does not turn the quotation into an accepted sale.

Each accepted sale on `GET /v1/clients/{id}` carries `invoice_status`, read in the same query as the
sale: `PENDING` while any voucher waits for ARCA, otherwise `INVOICED` for an issued invoice no credit
note cancelled (in this server's environment or in production), `WAIVED` for «No requiere factura»,
and `UNINVOICED` for the rest. `domain.InvoiceStatusOf` is the one place that order lives. The
backoffice shows it as a column of the profile's sales table only while the account invoices, and the
whole row opens the order: the reference is the row's one link, stretched over the row, so a pointer
anywhere on it and a single keyboard stop both reach the order.

Sellers create and assign reusable manual tags from the profile or select them when sending a
quote. The client directory and profile also calculate two system tags from the same branch and
seller reach as accepted-sale history.

- **Recurrente** requires at least the configured number of currently accepted quotes.
- **Abandonador** requires at least the configured number of currently rejected or archived
  quotes without a sale and zero currently accepted quotes in the visible history. A rejected and
  archived quote counts once, using the later event date.

Administrators configure each rule in Settings. Both start enabled with a threshold of three
and an unlimited history. An optional rolling window uses the acceptance, rejection, or archive
timestamp, and zero days means unlimited history. The effective defaults come from
`CLIENT_TAG_RECURRING_MINIMUM`, `CLIENT_TAG_RECURRING_WINDOW_DAYS`,
`CLIENT_TAG_ABANDONER_MINIMUM`, and `CLIENT_TAG_ABANDONER_WINDOW_DAYS`.
An account's saved values override the environment. Turning off a rule hides its automatic labels.

Automatic memberships are evaluated on reads and never stored in `client_tag`. Sellers can exclude a
client from a rule or clear the exclusion to resume evaluation. Exclusions survive rule changes
and profile merges. Rules are stored on the account's tag rows, while exclusions use the
tenant-scoped `client_tag_exclusion` table. The regular tag picker and the manual-tag report
filter read only assignable tags.

Migration 88 removes the former default construction-project label and clears old manual
assignments for the reserved system tags. Other manual tag links persist.

The backoffice maps API snake_case to camelCase in its fetch boundary. The send dialog uses the
shared form controls, phone input, validation states, and semantic design tokens.

## Fiscal data

A profile's CUIT or CUIL comes from the customer, when they create their account on the supplier's
webapp; neither the seller nor the AI loads, changes or deletes it. It lives in `client.tax_id`
(11 digits). A consumidor final's DNI lives apart in `client.dni` (7 or 8 digits, not unique: one
person may have several profiles). A DNI never makes a client registered — registered means a
customer account with the CUIT — and never substitutes for the CUIT an invoice A requires.

`PUT /v1/clients/{id}/fiscal` replaces the legal name, fiscal address, IVA condition and DNI, and an
omitted field clears. It never writes `tax_id`:

- A body that carries `tax_id` is refused with **422** `TAX_ID_READ_ONLY`, so a caller still sending
  a CUIT learns it was not saved instead of reading a 200 as success.
- `dni` accepts 7 or 8 digits (separators dropped); anything else, a CUIT included, is **422**
  `INVALID_TAX_ID`.

The rest of the fiscal data stays editable by the seller, last write wins, and every invoice keeps
its own immutable copy of the receiver, which names the CUIT when there is one, else the DNI, and no
document at all for an unidentified consumidor final below the threshold described next.

Migration `00059_client_dni.sql` moved every 7–8 digit `tax_id` into `dni` and narrowed `tax_id` to
11 digits. It refuses to run, naming the count, if any `tax_id` is neither shape: no route ever
stored one, so such a value is hand-edited data for a person to settle rather than for the
migration to guess at.

An invoice A needs the receiver's CUIT, which only the customer's registered account provides, so
a DNI never satisfies it (`RECEIVER_CUIT_REQUIRED`). An invoice B at or above
`INVOICE_RECEIVER_ID_THRESHOLD_AMOUNT` needs a CUIT or a DNI (`RECEIVER_ID_REQUIRED`), and an
invoice B below it goes to an unidentified consumidor final with no document at all. An invoice C,
which an issuer that is not IVA-registered bills to everyone, follows the same threshold rule as B.
While the
preview (`GET /v1/quotes/{quoteId}/invoice`) reports either receiver issue, it also carries
`customer_signup_url`: the supplier's customer sign-up page at `https://<public_hostname>/signup`,
or under `CUSTOMER_GOOGLE_LOCAL_ORIGIN` on a local stack. An account with no `public_hostname` gets
no link, because customer sign-up resolves the supplier by its hostname; the card then says the
customer site is not configured yet (see [public RFQ intake](public-rfq-intake.md)). With a link,
the invoice card offers a copy dialog so the seller can send it through their own channel. The
client detail also offers an explicit registration-link send through a configured contact channel.
WhatsApp takes free text only within 24 hours of the customer's last message, so that send goes by
WhatsApp only while the customer wrote to one of the branch's WhatsApp channels in the last 24 hours;
otherwise it is refused with 422 `WHATSAPP_WINDOW_CLOSED`, and the seller sends it by email when the
client has one or waits for the customer to write. An account with no `public_hostname` has no portal to link to, and the send,
like a customer's verification request, answers 503 `PORTAL_NOT_CONFIGURED`.

Quotation publication cannot assign a CUIT; it creates provisional profiles or selects existing ones.

### Internal client notes and activity

Backoffice staff can edit notes on provisional and registered profiles through
`PUT /v1/clients/{clientId}/notes`. Notes use the existing 512-character profile field. The
API trims surrounding whitespace, clears the field for an empty string, and accepts line breaks.
The last saved edit wins when staff edit the same note concurrently. Internal notes are staff-only.

The client profile API returns open quotation count, confirmed accepted quotation count, last
acceptance, and average confirmed ticket. Activity uses the same account, branch, and seller
reach as the profile's sales history. Open metrics use unarchived quotes, and purchase metrics
use confirmed acceptances. PostgreSQL rounds the average to
two decimal places and the API returns it as a decimal string. The quote workspace displays
this activity, the profile's tags, and the shared notes editor for an associated client.

## Directory filters

The staff client directory starts with every profile, in the API order. Its registration scope
and text search filter the same in-memory list without changing that order or fetching again.
Provisional rows have a neutral badge; an unfinished name request is shown only while the profile
is unregistered. Empty scopes and unsuccessful searches have separate messages. List, detail and
quotation-association mappers preserve registration and pending-name flags from the API. Deploy
the API fields before the directory that consumes them.

## Client confirmation when sending

The send dialog keeps an already associated client fixed in every delivery mode. It shows the
name, registration badge and primary contact. A registered profile has no identity actions there.
On a provisional profile, sellers can complete the name through the existing rename endpoint;
only a first send also offers the shared merge dialog, including orders from the customer portal.
Later sends allow correcting the name without changing the association.

After a rename or merge, the dialog reloads the quotation association and delivery preset before
enabling send again. The merge response identifies the survivor; the dialog stays on the order and
uses the refreshed client and contacts. Contact conflicts and reach restrictions remain enforced
by the existing merge API. The client-detail page keeps its navigation after merging.

When no client is associated, contact suggestions precede the directory and a sole suggestion is
preselected. Sellers may choose another profile or create one even when suggestions exist.

The initial delivery preset loads alongside the association when the quotation already identifies
its client, or when a later delivery mode keeps that client. The directory is fetched only after
an association without a current client is resolved and a first send needs a picker. An unchanged
initial association reuses its in-flight preset; completing or merging a profile invalidates that
preset and reloads it before send is enabled. Responses from earlier dialog openings are ignored.

Single-destination clear actions keep their slot when empty, leave keyboard navigation while
hidden, and return focus to the input after clearing. The add-another action keeps its line when
the current destination is incomplete, so typing does not resize the dialog.
