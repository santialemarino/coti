# Scheduled jobs

Some things the product needs are nobody's request: pending attachments have to be processed,
quotes have to expire, quotes with no movement have to be flagged for follow-up, and message
windows have to close. None of them fits a request, and none of them belongs in the API process.

`cmd/scheduled-job` is where they run. This document covers the mechanism; each task is built
inside its own feature's ticket and registers itself here.

```bash
go run ./cmd/scheduled-job --list          # the registered jobs
go run ./cmd/scheduled-job --job <name>    # run one
```

## The platform owns the schedule

**How often a job runs is not in the code and not in an environment variable.** It is a job
component on the deployment platform, one per task, each with its own cron expression and its own
`--job` argument. Adding a task is a registry entry plus a component, never a new binary and never
a code change to a frequency.

That is why the process runs once and exits rather than sleeping in a loop: the schedule lives
where it can be changed without a deploy, and a process that only exists while it works cannot
drift out of step with the schedule it was compiled against.

`JOB_TIMEOUT_MINUTES` (30) is the one setting here, and it bounds a **single run** rather than the
interval between runs. Without it a job wedged on a slow query would hold its lock until something
killed the process, and every later firing would do nothing while it waited.

## It runs as the owner, across every account

A sweep is account-blind by nature: "every quote with no movement" does not belong to one corralón.
So the binary opens `repository.NewDB` and works on the owner pool, which is not subject to row
level security.

This is the deliberate opposite of `cmd/catalog-embed`, which opens `repository.NewTenantDB` and
therefore _cannot_ reach past the account it was given. Which pool a binary opens is the decision
that says whether it is allowed to cross accounts, and it is worth making explicitly each time —
see [database.md](database.md).

## A job cannot contact anyone

`Run` receives a database handle and nothing that can contact a client. The command builds no
mailer. A job may receive the embedding provider when its only external effect is materializing
internal search data, as `quote-correction-learning` does.

That is a product invariant rather than a convenience: **nothing reaches a client without a seller
deciding it should.** A scheduled process updates state — it flags, it expires, it closes — and the
seller is who acts on what it flagged.

## Two runs of one job never overlap

Each run takes a Postgres **advisory lock** keyed on the job's name. A firing that arrives while
the previous run is still going gets no lock, does nothing, and exits successfully — which is the
expected case for a job that occasionally runs longer than its interval, not an error.

The lock is **session-scoped**, so it lives on the connection that took it. That is why a run holds
one connection for its whole duration (`DB.AdminConn`) rather than working through the pool: taken
through a pool the lock would sit on whichever connection served that one call, and the release
would run on whichever served the next.

Jobs are idempotent on top of that, so a repeat changes nothing the previous run already did. The
lock stops two runs colliding; idempotency is what makes a re-run after a failure safe.

## Every run leaves a record

`job_run` holds one row per execution: the job's name, when it started and finished, how it ended,
how many rows it **scanned** and how many it **changed**, and the error if it failed.

- The row is opened **before** the work starts, so a run killed mid-flight is still visible as one
  that began rather than leaving no trace of the night it stopped.
- It is closed **whichever way the run went**, on a context detached from the caller's. A run that
  stopped because it was cancelled or timed out is exactly when the record matters, and writing it
  on the cancelled context would leave the row at `RUNNING` for good.
- Scanned and changed are separate on purpose: a run that found nothing to do reads differently
  from one that never looked.

**"Which run flagged this quote?"** is answered by the row's own timestamp — `followup_flagged_at`,
say — falling inside a run's window. There is no per-row detail table, because the changed row
already carries when it changed.

`job_run` carries **no `account_id`**: one run covers every account, so the column would have to be
a lie or a list. It is also the one table the request role cannot touch at all — the schema's
`ALTER DEFAULT PRIVILEGES` grants every new table to `coti_app`, so the migration revokes it back.
No request has any reason to read an audit trail, let alone rewrite one.

## Adding a job

1. Implement `services.Job` — `Name()` and `Run(ctx, Querier) (domain.JobReport, error)` — beside
   the service that owns the concern, not here.
2. Register it in `cmd/scheduled-job/main.go`. Two jobs answering to one name is refused at
   startup, because otherwise one of them could never run and the schedule would sweep the wrong
   thing.
3. Add its job component on the deployment platform with its cron and `--job <name>`.
4. Make it idempotent, and report what it scanned as well as what it changed.

## Configuration

| Variable                                  | Default | What for                                  |
| ----------------------------------------- | ------- | ----------------------------------------- |
| `JOB_TIMEOUT_MINUTES`                     | 30      | Bound on a single run                     |
| `ATTACHMENT_EXTRACTION_RFQ_BATCH_SIZE`    | 5       | Orders read per firing of the sweep       |
| `ATTACHMENT_EXTRACTION_RECLAIM_MINUTES`   | 15      | How long one run's claim on a file stands |
| `QUOTE_AUTO_ARCHIVE_EXPIRED_SENT_DAYS`    | 7       | Days after offer expiry, or 0 to disable  |
| `QUOTE_AUTO_ARCHIVE_INACTIVE_DAYS`        | 30      | Days without movement before archiving    |
| `QUOTE_AUTO_ARCHIVE_CLOSED_DAYS`          | 30      | The same, for a complete sale or REJECTED |
| `QUOTE_AUTO_ARCHIVE_BATCH_SIZE`           | 100     | Quotes archived per statement             |
| `QUOTE_FOLLOWUP_SELLER_IDLE_DAYS`         | 3       | Days a DRAFT/QUOTED waits before flagging |
| `QUOTE_FOLLOWUP_CUSTOMER_SILENT_DAYS`     | 3       | The same, for a SENT quote unanswered     |
| `QUOTE_FOLLOWUP_BATCH_SIZE`               | 100     | Quotes flagged per statement              |
| `CONVERSATION_MAX_ATTEMPTS`               | 3       | Failed attempts before a batch is FAILED  |
| `CONVERSATION_PROCESSING_TIMEOUT_SECONDS` | 600     | One attempt's bound; older claims reclaim |
| `CONVERSATION_SWEEP_BATCH_SIZE`           | 100     | Windows closed per page, claims per pass  |

## Registered schedules

| Job                         | DigitalOcean schedule | Purpose                                          |
| --------------------------- | --------------------- | ------------------------------------------------ |
| `quote-correction-learning` | Every 15 minutes      | Retry durable correction memories in PENDING     |
| `quote-quality-evaluation`  | Every 15 minutes      | Retry evaluations missing after a committed send |
| `attachment-extraction`     | Every 15 minutes      | Read the files an order arrived with and extract |
| `catalog-embedding`         | Every 15 minutes      | Embed products created or edited since last run  |
| `quote-auto-archive`        | Daily at 03:30 (AR)   | Archive quotes nobody has moved in a month       |
| `conversation-batches`      | Every 15 minutes      | Backstop for the API's conversation ticker       |
| `quote-followup`            | Daily at 07:00 (AR)   | Flag the quotes the seller has to chase          |

App Platform's scheduled jobs accept a cron expression and a timezone, with a **minimum interval of
every 15 minutes** — a tighter cron is not honoured, and `doctl apps spec validate --schema-only`
does not catch it because it is a platform limit rather than a schema rule.

### `attachment-extraction`

**Its unit is the order, not the file.** An order regularly arrives as a photo with a recording
explaining it, so the sweep claims every pending file of an order together, reads each one, and
runs the extraction **once** over all of it. `ATTACHMENT_EXTRACTION_RFQ_BATCH_SIZE` therefore counts
orders; a limit that cut across one order would send the model half a client's message and close
the other half out as read.

Every format is claimed. A recording, a spreadsheet and a text file yield text, which is stored on
the attachment row; an image and a PDF have no text step and reach the model as they are. A file is
held to the same limits here as at the inline intake — `RFQ_MAX_SPREADSHEET_ROWS` and
`RFQ_MAX_TEXT_CHARACTERS` — because what a file says is decided by the file, not by which door it
came through. What the order's already-processed files yielded is passed along with the new
material to an order with no draft yet, so its extraction sees the whole order. Only stored text is
reused — an earlier image or PDF is not downloaded again.

**A file WhatsApp still holds is fetched first.** An attachment keyed `whatsapp-media:<id>` is
downloaded with its order's channel token, stored under the order's key and then read like the
rest, which is why this job carries `CHANNEL_CONFIG_ENCRYPTION_KEY`. A provider outage leaves the
whole order claimed for a later run rather than closing a readable file out as failed. The API runs
the same sweep in-process, woken the moment an email or a WhatsApp file is stored, whenever a
language model is bound; the scheduled run is its backstop. An order a WhatsApp intake window is
still gathering is not claimed until the window closes (see
[whatsapp-cloud-api.md](whatsapp-cloud-api.md#intake-window)); once read, the sweep sends that
sender's acknowledgement, or files a greeting-only window as a message that is not an order.

**It also catches what the request path could not finish.** The inline file intake runs on a budget
below the platform's edge timeout (`RFQ_INLINE_PIPELINE_TIMEOUT_SECONDS`, 75s), which is smaller than
a large order costs. When it runs out — or the provider is unavailable — it returns the attachment to
this queue instead of failing the order, and the sweep finishes the job on the longer budget. See
[rfq-pipeline.md](rfq-pipeline.md).

**What the extraction is allowed to write is decided by the quote's own state**, per _the AI never
rewrites a reviewed quote_:

| Quote on the order | What happens                                                        |
| ------------------ | ------------------------------------------------------------------- |
| None               | The material drafts one, exactly as the inline intake would         |
| `DRAFT`            | The **new material's lines are added** to the draft; its own stay   |
| `QUOTED` onwards   | Nothing is written — the file is stored and surfaced for the seller |

A second quote is never created for an order: `rfq → quote` is one to one. The seller is never
recorded as the author of anything the sweep writes, because a sweep is not a person.

An attachment that cannot be read is closed `FAILED` on its own and the rest of the order is
extracted anyway; the failed row is what shows the seller which file needs their attention. An
order where nothing could be read and that has no quote is moved to `FAILED`, so it stops looking
like it is still being worked. An **extraction** that fails is the opposite case: the model may
simply have been unreachable, so the files stay claimed and the expiring claim puts them back in
the queue.

**The batch, the pipeline budget and the reclaim window are one constraint.** Each order in a batch
costs a model call, so a full batch can run for `ATTACHMENT_EXTRACTION_RFQ_BATCH_SIZE` ×
`RFQ_PIPELINE_TIMEOUT_SECONDS`. If that exceeds `ATTACHMENT_EXTRACTION_RECLAIM_MINUTES`, a run's own
claims expire while it still holds them and the next firing extracts the same orders again — paying
twice and writing two drafts. Startup refuses the combination rather than leaving it to be noticed
in a bill.

### `quote-auto-archive`

**What it archives.** Inactive open quotes and failed requests without a quote are archived after
`QUOTE_AUTO_ARCHIVE_INACTIVE_DAYS`. A sent quote must also have expired. The expired-offer
sweep uses `QUOTE_AUTO_ARCHIVE_EXPIRED_SENT_DAYS` independently of quote updates, and the
closed sweep uses `QUOTE_AUTO_ARCHIVE_CLOSED_DAYS`.

Automatic customer tags use the archive date as a lost-quote event. The expired-offer sweep can
therefore qualify a customer for the no-purchases tag sooner.

| Status                 | Archived automatically    | Why                                                          |
| ---------------------- | ------------------------- | ------------------------------------------------------------ |
| `DRAFT`, `QUOTED`      | Yes                       | Waiting on the seller                                        |
| `SENT`, lapsed         | Yes                       | The client never answered and the offer is over              |
| `SENT`, link live      | No                        | The client may still accept; archiving would lose the sale   |
| `SENT`, no expiry      | No                        | Nothing proves the offer is over; the seller decides         |
| `CHANGE_REQUESTED`     | Yes, after inactivity     | The requested revision has stopped moving                    |
| `FAILED` without quote | Yes, after inactivity     | Only the failed source is archived                           |
| `ACCEPTED`, complete   | Yes, on the closed window | Paid, and invoiced or needing no invoice: nothing left to do |
| `ACCEPTED`, still open | No                        | It may still be paid, invoiced or delivered                  |
| `REJECTED`             | Yes, on the closed window | A closed outcome nobody has touched                          |

"Complete" is `domain.SaleComplete`, written again in the sweep's SQL: accepted, paid, no voucher
pending in ARCA, and an issued invoice no credit note cancelled (in `ARCA_ENVIRONMENT` or
production), «No requiere factura», or invoicing off for the account. A sale with an invoice in
flight is never complete, so it is never swept. Turning an account's invoicing off therefore makes
every paid accepted sale of it complete, and the next run archives the ones already quiet past the
window.

**What counts as activity is `quote.updated_at`.** Every write to the quote row moves it: a
transition, a send, assigning the seller, associating the client, ARCA authorizing an invoice or a
credit note (`InvoiceService.markIssued` claims the row in the same transaction), and unarchiving —
so a quote the seller brings back starts a fresh window instead of being put away again on the next
run. A line, discount or alternative edit claims the quote row first (`ClaimForEdit`), which touches
it and holds its lock until the edit commits, so a quote being worked on is never idle and the sweep
can never archive it between the edit's archive check and its write. The follow-up flag reads the same
measure on shorter thresholds, so a quote is flagged before it is archived, and raising it is not
activity (see [`quote-followup`](#quote-followup)).

**How it runs.** One statement archives up to `QUOTE_AUTO_ARCHIVE_BATCH_SIZE` quotes across every
account and returns them; the run repeats until a batch comes back short, so a backlog clears in one
firing and each batch commits on its own. `FOR UPDATE SKIP LOCKED` leaves a quote a seller is writing
at that moment for the next run. A second run finds nothing new — an archived quote is never matched
again — and every archived quote is logged with its account, branch, number, status and last
activity.

### `quote-followup`

**What it flags.** «Requiere seguimiento» (`quote.needs_followup`, `quote.followup_flagged_at`) on a
quote not archived and not already flagged whose row has not changed in its origin's threshold:

| Origin                      | Statuses          | Threshold                             |
| --------------------------- | ----------------- | ------------------------------------- |
| The seller has not moved    | `DRAFT`, `QUOTED` | `QUOTE_FOLLOWUP_SELLER_IDLE_DAYS`     |
| The client has not answered | `SENT`            | `QUOTE_FOLLOWUP_CUSTOMER_SILENT_DAYS` |

A `SENT` quote is eligible only while its offer has not expired or has no expiry. An expired
offer requires resending rather than a reminder. Existing flags are retained until activity or archive.
`CHANGE_REQUESTED` is never flagged (the client is waiting on the seller, and the queue already
puts it first), nor any closed outcome. The flag only sorts the quote to the top of the queue and
highlights it; the job never contacts anyone and nothing is pushed to the seller. On a flagged `SENT`
quote the seller can ask for a draft message to the client on demand (see
[ai-providers.md](ai-providers.md#feature-ports-sit-on-top)); drafting writes nothing, so it does not clear the
flag.

**Flagging is not activity, and activity clears the flag.** Both live in the quote's update trigger,
`set_quote_updated_at`: a write that changes only the two flag columns keeps `updated_at` as it was,
so the archive sweep still measures from the quote's last real change; any other write stamps
`updated_at` and clears the flag in the same statement. So a seller who edits, sends, assigns or
transitions a flagged quote settles it at once, and the next run flags it again only once it has
gone quiet for the whole threshold. Startup refuses either threshold at or above
`QUOTE_AUTO_ARCHIVE_INACTIVE_DAYS`, which would archive a quote before anyone was asked to chase it.

**How it runs.** The seller's sweep and then the client's, each one statement flagging up to
`QUOTE_FOLLOWUP_BATCH_SIZE` quotes across every account, repeated until a batch comes back short.
`FOR UPDATE SKIP LOCKED` leaves a quote being written for the next run. A flagged quote is never
matched again, so a second run changes nothing, and every flagged quote is logged with its account,
branch, number, status and last activity.

### `conversation-batches`

Closes the due client message windows and processes their batches, one per quote at a time in
`closed_at` order, through the same batch change handler the API binds. The API already runs the
same sweep on its own ticker every `CONVERSATION_TICKER_SECONDS`; this job is what keeps windows
closing while the API is down or redeploying, and 15 minutes is the platform's shortest interval.
The two can run at once: the
closer skips locked rows, and a claim is a single statement guarded by `FOR UPDATE SKIP LOCKED`
and `uq_message_batch_processing`. Its run records count closed, reclaimed and claimed batches as
scanned. The full mechanics are in
[whatsapp-cloud-api.md](whatsapp-cloud-api.md#closing-and-processing-batches).
