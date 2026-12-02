# Coti

Coti is a B2B SaaS platform for AI-assisted quoting at mid-sized building
materials suppliers ("corralones") in Argentina. It receives informal purchase
requests (RFQs) over WhatsApp, email, or a public web link, runs them through an
AI pipeline that extracts line items and matches them against the supplier's own
catalog and pricing, and hands the sales rep a structured, ready-to-review quote.

Human review is always in the main flow — Coti is a sales copilot, not an
autopilot.

Merges into `main` trigger the production release workflow: all CI checks must pass before
DigitalOcean deploys core, migrations and the customer portal. Development stays local; see
[deployment](docs/technical/deployment.md#automatic-production-releases) for setup and retries.

Customer portals share one deployment and use `/c/<supplier>` URLs. An administrator chooses the
available supplier name during onboarding or later in Account settings; the editor previews the
complete URL. Local portals use `http://localhost:3001/c/<supplier>`, and production can use the
DigitalOcean starter domain with no custom DNS. Each supplier has separate customer cookies and
the backend resolves the registered supplier before authenticating any request.

The customer portal includes authenticated request history and commercial profiles. Registration
requires CUIT/CUIL, full name and at least one contact; channel and seller-created profiles start
without CUIT. History requires the authenticated portal author or customer-specific contact proof;
CUIT matching alone grants no access. Unknown channel senders get a provisional profile immediately.
Customers verify new contacts before claiming their earlier requests, choose a main contact in
**My data**, and recover their account with a one-use code sent to a verified contact. See
[Client profiles](docs/technical/client-profiles.md) for identity rules, migrations, contact delivery
configuration and account recovery. Backoffice administrators configure automatic client tags
in Settings, and sellers manage manual labels and exclusions from client profiles.
An empty, unproved history links directly to contact verification; earlier seller-entered requests
require proof of a contact already on the profile.
Quotations sent to a verified contact after its proof also appear in that customer's history,
including the paired online link, without granting access to earlier sends or the whole profile.

## Stack

| Layer            | Technology                                             |
| ---------------- | ------------------------------------------------------ |
| Frontend         | Next.js (React 19) — backoffice + customer webapp      |
| Styling          | Tailwind v4 (CSS-first) + the `@repo/ui` design system |
| Backend API      | Go + Gin — REST/JSON, layered architecture             |
| Database         | PostgreSQL + `pgvector` (semantic catalog search)      |
| Monorepo         | Turborepo + pnpm workspaces                            |
| Containerization | Docker / docker-compose                                |
| CI/CD            | GitHub Actions                                         |

## Layout

```
apps/
  backoffice   Next.js — vendor & admin web app (authenticated)
  webapp       Next.js — customer portal with supplier-scoped login and request history
  api          Go + Gin — REST API, business logic, persistence, AI orchestration
packages/
  ui                 Shared design system (@repo/ui) — tokens, type scale, motion,
                     primitives; also the single Tailwind entry for the monorepo
  eslint-config      Shared ESLint flat configs (@repo/eslint-config)
  typescript-config  Shared tsconfig bases (@repo/typescript-config)
docker/        Dockerfiles for each deployable
.do/           DigitalOcean App Platform spec (names and shapes, never values)
scripts/       DB init + goose migration helpers
docs/          public/ and technical/ documentation
```

Additional shared packages (types, constants, hooks) are added under
`packages/` as the product grows.

## Prerequisites

- Node.js >= 22 (`.nvmrc` pins 22)
- pnpm 10 (`corepack enable` recommended)
- Go 1.25+ (for `apps/api`)
- Docker (for Postgres and container builds)

## Quickstart

```bash
# 1. Install JS/TS dependencies
pnpm install

# 2. Resolve Go modules
(cd apps/api && go mod tidy)

# 3. Configure environment
cp .env.example .env
cp apps/api/.env.example apps/api/.env
cp apps/backoffice/.env.example apps/backoffice/.env
cp apps/webapp/.env.example apps/webapp/.env

# 4. Start Postgres (with pgvector) and migrate the schema to head
pnpm db:init

# 5. Run everything in dev
pnpm dev
```

For the protected local demo seed, resumable embeddings and measured matching benchmark, use
`pnpm demo:catalog --dry-run`, then `pnpm demo:catalog --apply --benchmark`.
See [closing sprint QA](docs/technical/closing-sprint.md) for commands, measured results and QA limits.

API request logs include database statement counts and cumulative durations; see
[deployment measurements](docs/technical/deployment.md#request-database-measurements)
for their scope and how to establish a latency baseline.

Administrators can inspect live per-branch catalog, price and staff readiness under
**Settings → Operational setup**, even after finishing the onboarding wizard. Seller reports
show the exact preceding interval and comparative KPIs; see [reports](docs/technical/reports.md).

| App        | URL                                                         |
| ---------- | ----------------------------------------------------------- |
| backoffice | http://localhost:3000                                       |
| webapp     | http://sanmartin.localhost:3001 (registered local supplier) |
| api        | http://localhost:8000                                       |

Local quotation links preserve HTTP and the configured port for a registered `localhost` hostname.
Supplier `.localhost` hostnames use `/c/<supplier>` on the shared portal. The API reads
`CUSTOMER_PORTAL_BASE_URL` (default `http://localhost:3001` in development).

Outbound mail goes to the log by default. To read a captured message — a password-reset or
address-verification link — start the Mailpit sandbox, set these values in `apps/api/.env`,
restart the API, and open the inbox:

```bash
docker compose up -d mailpit   # included in pnpm dev:docker
```

```dotenv
MAIL_PROVIDER=smtp
MAIL_FROM_ADDRESS=dev@coti.test
MAIL_SMTP_HOST=127.0.0.1
MAIL_SMTP_PORT=1025
MAIL_SMTP_USERNAME=local
MAIL_SMTP_PASSWORD=local
MAIL_SMTP_STARTTLS=false
```

| Service      | URL                   |
| ------------ | --------------------- |
| mailpit UI   | http://localhost:8025 |
| mailpit SMTP | localhost:1025        |

To test quote delivery in development, run `pnpm db:seed` so both seeded branches have
outbound channels. Use `MAIL_PROVIDER=smtp` with Mailpit and select email in the
send dialog. Administrators configure each branch's WhatsApp number in **Settings → Branches → View
channels**. The form supports initial setup, switching to a registered real number, and rotating an
access token while keeping existing credentials. WhatsApp requires a configured Cloud API channel and app secret; see
[WhatsApp Cloud API](docs/technical/whatsapp-cloud-api.md) and the [Meta App development testing
guide](docs/technical/meta-app-development-testing.md). A console mailer does not count as delivery,
and Mailpit captures messages locally without contacting the recipient.

Accepted quotes are read without changing the sale: fresh material requests create separate
orders, while purchase-related replies remain notes. WhatsApp files on accepted quotes ask the
customer to select the previous purchase or a new order. On quotes awaiting an answer, the
question follows six hours of silence (`WHATSAPP_ORDER_CHOICE_IDLE_HOURS`); unanswered selections
become new orders after 24 hours (`WHATSAPP_ORDER_CHOICE_EXPIRY_HOURS`).

Branch mailboxes can also ingest new requests through Gmail or Google Workspace. Connecting one
requires Google OAuth credentials and an encryption key; see [Gmail intake](docs/technical/gmail-intake.md).

## Common scripts

| Command                           | What it does                                   |
| --------------------------------- | ---------------------------------------------- |
| `pnpm dev`                        | Build `@repo/ui`, then run all apps (Turbo)    |
| `pnpm build`                      | Build all apps and packages                    |
| `pnpm lint`                       | Lint all workspaces                            |
| `pnpm check`                      | Type-check the API and web apps                |
| `pnpm dev:docker`                 | Bring up the full stack via docker-compose     |
| `pnpm db:migrate`                 | Apply Go (goose) migrations                    |
| `pnpm db:create-migration <name>` | Scaffold a new migration                       |
| `pnpm db:vector-index`            | Build the catalog's vector index               |
| `pnpm signup:invite`              | Print a single-use link to register a corralón |
| `pnpm docs:api`                   | Regenerate the OpenAPI spec from handlers      |
| `pnpm test:rfq`                   | Run the RFQ engine unit suite verbosely        |
| `pnpm test:rfq:response`          | Print one representative RFQ JSON response     |
| `pnpm eval:rfq`                   | Evaluate live RFQs through the WhatsApp mock   |
| `pnpm debug:rfq`                  | Trace the complete live RFQ suite              |
| `pnpm debug:rfq:case`             | Trace one live RFQ case stage by stage         |
| `pnpm serve:rfq`                  | Serve the interactive RFQ QA Lab on port 4173  |

### RFQ engine tests

RFQ extraction separates product search terms from explicit lowest- or highest-price preferences. The
backend compares current branch prices for compatible products and leaves incomplete comparisons
for seller review. See [RFQ price selection](docs/technical/rfq-pipeline.md#explicit-price-selection).

The fast RFQ suite uses fixed AI doubles and needs no credentials or database:

```bash
pnpm test:rfq
pnpm test:rfq:response
```

The integration suite exercises real PostgreSQL, pgvector, tenant isolation, hybrid matching,
draft persistence, and quote valuation. Both database roles are required; without them the tests
skip themselves and print the reason.

```bash
TEST_DATABASE_URL=postgres://coti_app:coti_app@127.0.0.1:5432/coti?sslmode=disable \
TEST_DATABASE_ADMIN_URL=postgres://coti:coti@127.0.0.1:5432/coti?sslmode=disable \
  pnpm test:rfq:integration
```

The live evaluation runner is separate from the deterministic test gate. With the development
seed loaded and the API running with Anthropic and OpenAI enabled, it logs in as the seeded admin,
sends the versioned cases through `POST /v1/dev/whatsapp/messages`, prints each result, and writes
the full responses as JSON plus an interactive HTML dashboard under `.artifacts/rfq-eval/`:

```bash
pnpm db:seed
pnpm eval:rfq
pnpm eval:rfq --verbose
pnpm report:rfq
pnpm debug:rfq
pnpm debug:rfq:case
pnpm serve:rfq
```

Use `pnpm eval:rfq --case explicit-quantity` to repeat one scenario, or `--help` for API URL,
branch, channel, cases, report, and pricing options. The
default cases live in `scripts/fixtures/rfq-eval-cases.json`; add a case there when a model failure
is reproducible and has an observable expected result. `pnpm report:rfq` rebuilds the dashboard
from the latest JSON without calling either AI provider again.

`pnpm debug:rfq` waits for the development API on port `8001`, runs every versioned case, and
prints a colored timeline for API health, authentication, RFQ reception, AI extraction, catalog
matching, draft persistence, pricing, and contract assertions. `pnpm debug:rfq:case` limits the
same run to `explicit-quantity` for focused breakpoint work. Every HTTP step carries a request id
that also appears in the API log. The same timeline is stored in the JSON report and exposed by the
dashboard's **Trazabilidad** tab. Start `pnpm serve:rfq` and open http://localhost:4173 for the QA
Lab. From there a developer can select a deterministic component test, run the database-backed
pipeline, create a custom WhatsApp case with observable expectations, or launch a live evaluation.
Custom cases can be removed from the Lab without deleting their existing evaluation reports.
Live runs show an explicit Anthropic/OpenAI consumption warning and require confirmation. The Lab
checks the selected surface's tools, source files, database, pgvector, API, test variables, and AI
credentials before enabling execution; it reports only credential presence, never secret values.
For a live run, the Lab loads the authenticated user's active branches from `GET /v1/branches` and
passes the selected branch to the evaluator; deterministic tests keep their isolated test scope.
Go output is parsed from `go test -json` into expandable results with description, duration,
source code, and program output. The integration button delegates to the canonical
`pnpm test:rfq:integration` script, so the Lab and terminal exercise the same suite. It also keeps
recent reports and links to each detailed trace; `/latest` opens the newest one directly. The
server uses Node's standard library and does not require Python.

After installing or updating the Go extension, reload the VS Code window once. Then select **RFQ
START HERE: API + ALL TESTS** under **Run and Debug** to generate the complete dashboard. Use **RFQ
DEBUG: API + ONE CASE** for focused breakpoint work. Both start the Go API under Delve on port
`8001`; their test-only child configurations are hidden because they require an API that is already
running. Breakpoints in
`apps/api/internal/services/rfq_service.go`, `apps/api/internal/ai/rfq_extractor.go`, and
`apps/api/internal/services/catalog_match_service.go` stop the request inside the corresponding
pipeline stage.

## API specification

Generated from the handler annotations with swaggo/swag and committed under
`apps/api/docs/`; CI regenerates and fails on a diff, so the annotations stay
verified rather than decorative. With the API running, the UI is at
http://localhost:8000/swagger/index.html — it is not served in production.

See [docs/technical/api-specification.md](docs/technical/api-specification.md).

Order queue timing and inactivity configuration: [docs/technical/order-queue.md](docs/technical/order-queue.md).

## Database

Two connection roles. `DATABASE_URL` is the restricted, `NOBYPASSRLS` role the API
uses for request-scoped queries; `DATABASE_ADMIN_URL` is the owner, used by goose
migrations, the operational scripts, the follow-up cron, and the pre-auth lookups
that legitimately span accounts. Every tenant-scoped table carries `account_id` and
enforces it with a row level security policy reading a per-transaction GUC, so a
query missing its predicate returns zero rows rather than another tenant's data.

Closing or reopening a corralón is an operational script rather than an endpoint:
`pnpm db:account:deactivate --account <uuid>` cuts every session in the account, and
`pnpm db:account:activate --account <uuid>` restores it.

See [docs/technical/database.md](docs/technical/database.md).

## AI providers

Three ports in `apps/api/internal/domain` — schema-forced generation, embeddings and
transcription — with adapters under `apps/api/internal/ai/`, one subpackage per provider, bound
in `apps/api/internal/ai/provider` and nowhere else. Each capability is selected on its own (no
provider covers all three) and each arrives disabled, so a checkout with no keys still boots and
the engine refuses the calls that needed a model. Turning one on makes its key required at
startup.

See [docs/technical/ai-providers.md](docs/technical/ai-providers.md).

## The RFQ pipeline

Customer options in the quote workspace expand from their heading. Administrators can edit a
product's branch price from **Settings → Catalog → Edit product → Edit branch prices**, including
its optional discount floor. Editable alternatives take the new price and need approval again;
base quote lines and immutable offers keep their snapshots.

`POST /v1/rfqs/text-drafts` turns one informal order into a quote a seller can review: the text is
stored first, then read into materials with a forced schema, then matched against the branch's
catalog, then written as a `DRAFT` quote with one line per material. A material the message gives no
defensible quantity for comes back on the schema's escape value and is still written to the quote —
flagged for the seller, never dropped. `GET /v1/channels` lists the branch's intake routes, and a
development-only route simulates an inbound WhatsApp message through the same pipeline.

See [docs/technical/rfq-pipeline.md](docs/technical/rfq-pipeline.md).

Customer login, Google sign-in, history, supplier hostname setup and the request retry contract are documented in
[Public RFQ intake](docs/technical/public-rfq-intake.md).

## File storage

One port in `apps/api/internal/domain` — upload, download, signed link — with adapters under
`apps/api/internal/storage/`, bound in `apps/api/internal/storage/provider` and nowhere else.
`STORAGE_PROVIDER` selects one: `local` keeps objects on the filesystem and serves them through
the API's own signed-link route; `neon` and `spaces` use private remote buckets that serve signed
downloads. `local` is the default for development without a bucket. Selecting a remote provider
makes its endpoint, region, bucket and credentials required at startup. Object keys are canonical,
relative paths and all adapters refuse anything
else, so an object stored through one stays reachable through the other.

See [docs/technical/file-storage.md](docs/technical/file-storage.md).

Backoffice uploads also pass through Next Server Actions. `SERVER_ACTION_BODY_SIZE_LIMIT`
(default `16mb`) must accommodate the file and multipart envelope; the API's file limits still
apply independently. See `apps/backoffice/.env.example` for the transport, catalog-preview and seller queue refresh settings.

## Design system

`packages/ui` (`@repo/ui`) holds the tokens, type scale and motion vocabulary both web
apps consume. Its `src/styles/index.css` is the single Tailwind entry for the monorepo,
compiled to `dist/index.css`; each app's `globals.css` imports only that, so preflight
is emitted once. The colour ramp is derived from the logo — the wordmark ink, the dot
over the i, and both stops of the isotype gradient are exact tokens.

`@repo/ui` ships its CSS prebuilt, so rebuild it after changing a component's
classNames (`pnpm --filter @repo/ui build`, or its `dev` watcher). `pnpm dev` does that
first, so a cold start can't race it.

See [docs/technical/design-system.md](docs/technical/design-system.md).

## Public site

Coti's landing, privacy policy and terms live in the backoffice's `(public)` route group on the
primary domain: `/` is the landing for everyone, and a seller's home is the queue at `/inbox`.
An unknown path answers 404 for anyone.

Public signup follows `SIGNUP_ENABLED` (API and backoffice). Production keeps it off and the team
onboards each corralón with a single-use invite: `pnpm signup:invite --note "<corralón>"` locally, or
`/api/bin/invite --note "<corralón>"` from a console on the deployed api component, prints the
`/signup?invite=…` link to hand over. See
[docs/technical/accounts-and-branches.md](docs/technical/accounts-and-branches.md#closed-signup-and-invites)
and [docs/technical/public-site.md](docs/technical/public-site.md).

## Deployment

The application hosting target is DigitalOcean App Platform — three Web Services from the
three Dockerfiles, a `PRE_DEPLOY` job that applies the migration chain with goose, a `SCHEDULED`
job for the sweeps, and Managed Postgres. `.do/app.yaml` is the committed app spec, carrying
component shapes and env var names only: this repository is public, so every credential is a
`type: SECRET` entry whose value is supplied at deploy time.

Neon can provide PostgreSQL while DigitalOcean hosts the applications. See
[Neon setup](docs/technical/neon.md) for connection roles and migration requirements, and
[deployment](docs/technical/deployment.md) for the application hosting configuration.
Without a custom domain, `.do/app.neon.yaml` and `.do/portal.yaml` deploy the core and customer
portal onto separate temporary hostnames, using Neon for both PostgreSQL and private file storage.

## Branching & commits

GitFlow (simplified): `main` (production) ← `dev` (integration) ← ephemeral
`feat/*`, `fix/*`, `enhancement/*`, `refactor/*`, `hotfix/*` branches
(lowercase kebab-case). Commits follow `type: imperative description`
(`feat`, `fix`, `refactor`, `docs`, `chore`). No direct pushes to `main` or
`dev`; every PR carries a label and needs at least one approval.

## License

Proprietary — see [LICENSE](./LICENSE). All rights reserved.

Customer portal addresses are configured in onboarding or Account settings. The API owns the
base domain and validation; see [portal routing](docs/technical/public-rfq-intake.md#self-service-portal-addresses).

Seller delivery, contact defaults, reminders and failed-request archiving are documented in
[Seller delivery](docs/technical/seller-delivery.md).
