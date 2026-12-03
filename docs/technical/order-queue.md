# Order queue timing

The list and detail order projections include `waiting_since`, `last_activity_at`, and
`stale`. These fields are calculated in the account-scoped query using the database clock.

`waiting_since` is the latest transition into the current RFQ state when no quote exists,
or the current quote state otherwise. Missing history falls back to the corresponding
row's creation time. An unconfirmed acceptance uses `acceptance_unconfirmed_at`.
Edits and messages do not reset the state waiting time.

`last_activity_at` is the greatest of the RFQ update, quote update, and latest client
message receipt. Messages are read directly because a reply need not update the quote,
and extending an open message batch does not change its opening time. Seller and system
conversation messages do not affect this client-message term.

`QUEUE_STALE_AFTER_DAYS` defaults to **7** and must be positive. An order becomes stale
strictly after this interval without activity; equality is still fresh. The service passes
the configured duration into the repository query as an interval parameter. This display
condition does not set a follow-up flag, change state, or archive an order.

The follow-up sweep skips expired SENT offers: they require a new send rather than a
reminder. SENT offers without an expiry remain eligible. Existing flags on expired offers
are retained until normal activity or archival settles them.

The backoffice orders fresh seller-action stacks by `waitingSince`, oldest first;
unread customer replies use their receipt time. Stale orders follow fresh work,
with the most recent activity first. They remain accessible but do not contribute
to stack counts or the browser tab's action count. Cards show days without movement
from `lastActivityAt`; only the API decides whether an order is stale.

Sent offers have three priority blocks: live follow-ups by earliest expiry, other
live offers by latest send, and expired offers by most recent expiry. An offer with
no expiry is live and comes last in its block. IDs break equal ordering keys, and
the shared browser clock re-evaluates expiry every minute. Received requests appear
after priced quotes, before unread customer replies, with no count.
