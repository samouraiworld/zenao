# Zenao - Zen Autonomous Organizations

An event management and community platform featuring event creation, community management, and social feeds.

## Table of Contents

- [Tech Stack](#tech-stack)
- [Prerequisites](#prerequisites)
- [Quick Start - Full Local Development](#quick-start---full-local-development)
- [Environment Variables Reference](#environment-variables-reference)
- [Testing](#testing)
- [Clerk Authentication Setup](#clerk-authentication-setup)
- [File Uploads (IPFS)](#file-uploads-ipfs)
- [Paid Events & Stripe](#paid-events--stripe)
- [Development Workflows](#development-workflows)
- [Observability (Optional)](#observability-optional)
- [Working with Staging/Production](#working-with-stagingproduction)
- [Troubleshooting](#troubleshooting)
- [Make Commands](#make-commands)
- [Project Structure](#project-structure)
- [Roadmap](./ROADMAP.md)

## Tech Stack

- **Frontend**: Next.js 15, React 19, TypeScript, TailwindCSS, Shadcn UI
- **Backend**: Go 1.26.12, Connect-RPC (gRPC-web)
- **Database**: SQLite/LibSQL (Turso), GORM, Atlas migrations
- **Auth**: Clerk
- **Payments**: Stripe (checkout sessions, Connect, webhooks)
- **Storage**: Kura IPFS pinning (production), self-hosted Kubo (local development)
- **Testing**: Go `-race`, TSX unit specs, Cypress (E2E)
- **Observability**: OpenTelemetry, Sentry
- **i18n**: next-intl (English, French, Spanish — verified key parity in CI)

## Prerequisites

- **Node.js 20.13.1** (exact version pinned in `.nvmrc` and enforced by `make check-node`; [download](https://nodejs.org/))
- **Go 1.26.12+** ([download](https://go.dev/doc/install))

> **⚠️ Important:** This project enforces **Node.js 20.13.1** (see `.nvmrc` and `Makefile`). Using a different Node version fails `make check-node` and may cause `package-lock.json` conflicts or CI failures. We strongly recommend using a Node version manager like [nvm](https://github.com/nvm-sh/nvm) or [fnm](https://github.com/Schniz/fnm) to switch to the exact version:
> ```bash
> nvm use  # or: fnm use
> ```

## Quick Start - Full Local Development

Follow these steps to run the complete stack locally (frontend + backend + database):

**Before you start:** You may need to configure these services:
- [Clerk Authentication Setup](#clerk-authentication-setup) - If the default test keys have expired
- [File Uploads (IPFS)](#file-uploads-ipfs) - Docker runs the local IPFS node needed to upload images (e.g., create events)

### Option 1: Automated Setup (Recommended)

Run the setup script to install dependencies, configure environment, and initialize the database:

```bash
make setup-dev
```

Then start the development servers:

```bash
make dev
```

That's it! The app will be running at:
- **Frontend**: [http://localhost:3000](http://localhost:3000)
- **Backend**: [http://localhost:4242](http://localhost:4242)

> **⚠️ Note:** The Go backend reads environment variables from your shell, not from `.env.local`. Export any backend key before running `make dev`:
> ```bash
> export ZENAO_CLERK_SECRET_KEY=sk_test_...        # Must match CLERK_SECRET_KEY in .env.local
> export ZENAO_STRIPE_SECRET_KEY=sk_test_...       # Required for paid events
> export ZENAO_APP_BASE_URL=http://localhost:3000  # Else Stripe redirects to prod (default: https://zenao.io/)
> ```

### Option 2: Manual Setup

If you prefer to run each step manually:

### 1. Install Dependencies

```bash
nvm use # or fnm use
npm install
```

### 2. Setup Environment Variables

Create `.env.local` from the template:

```bash
cp .env.example .env.local
```

### 3. Initialize Database

```bash
# Create and migrate the local SQLite database
make migrate-local
```

This creates a `dev.db` file in the project root.

### 4. Start Backend

In a dedicated terminal, export the Clerk secret key (if you modified the default) and start the backend:
```bash
export ZENAO_CLERK_SECRET_KEY=sk_test_...  # Must match CLERK_SECRET_KEY in .env.local
go run ./backend start
```

The backend will run on http://localhost:4242

**Optional:** Generate fake data for development:
```bash
go run ./backend fakegen
```

### 5. Start Frontend

In a new terminal:
```bash
npm run dev
```

### 6. Access the Application

- **Frontend**: [http://localhost:3000](http://localhost:3000)
- **Backend API**: [http://localhost:4242](http://localhost:4242)
- **Database**: `dev.db` (SQLite file in project root)

You can inspect the database using any SQLite client:
```bash
sqlite3 dev.db
# Or use a GUI like DB Browser for SQLite
```

## Environment Variables Reference

### Frontend (`.env.local`)

These variables are set by copying `.env.example`:

```bash
# Clerk Authentication (test keys for local development)
NEXT_PUBLIC_CLERK_PUBLISHABLE_KEY=""
CLERK_SECRET_KEY=""

# Backend Configuration
NEXT_PUBLIC_ZENAO_BACKEND_ENDPOINT=http://localhost:4242
NEXT_PUBLIC_ZENAO_NAMESPACE=zenao

# Stripe configuration
NEXT_PUBLIC_STRIPE_DASHBOARD_URL=https://dashboard.stripe.com/test

# File uploads - See README "File Uploads (IPFS)" section
NEXT_PUBLIC_IPFS_GATEWAY_URL=http://127.0.0.1:8080  # IPFS gateway, scheme included (default: https://ipfs.samourai.live)

# Observability (optional)
OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4318

# Sentry (optional — error monitoring)
NEXT_PUBLIC_SENTRY_DSN= # Your Sentry DSN (leave empty to disable)
NEXT_PUBLIC_ENV=development # Controls sourcemap upload and Sentry behavior
NEXT_PUBLIC_ENABLE_DISCOVERY=true # Default: false in production (hides /discover and /communities from nav/sitemap while keeping direct /event/[id] & /community/[id] links working)
```

### Backend (Environment Variables)

The backend reads these from the environment (prefixed with `ZENAO_`), not from `.env.local`. Most have safe local defaults, while credentials such as `ZENAO_CLERK_SECRET_KEY` default to empty (`""`, see `backend/main.go`) and must be exported in your shell for authenticated flows:

> **⚠️ Important:** Export `ZENAO_CLERK_SECRET_KEY` with the same value as `CLERK_SECRET_KEY` in `.env.local` before starting the backend.

```bash
# Backend configuration (see backend/main.go for flag/env defaults):
ZENAO_CLERK_SECRET_KEY=                               # Default: empty (required for Clerk JWT verification; match CLERK_SECRET_KEY)
ZENAO_CLERK_AUTHORIZED_PARTIES=                       # Default: empty (comma-separated allowed 'azp' origins; set in production)
ZENAO_DB=dev.db                                       # Default: dev.db
ZENAO_ALLOWED_ORIGINS=*                               # Default: * (all origins)
ZENAO_TRUSTED_PROXIES=                                # Default: empty (ignore forwarded headers; set exact proxy IP/CIDR only after verifying nginx headers)
ZENAO_CLIENT_IP_HEADER=x-forwarded-for                # Default: x-forwarded-for (x-forwarded-for or x-real-ip; consulted only from ZENAO_TRUSTED_PROXIES)
ZENAO_MAIL_SENDER=contact@mail.zenao.io               # Default: contact@mail.zenao.io
ZENAO_RESEND_SECRET_KEY=                              # Default: empty (emails disabled)
ZENAO_FREE_TEAMS_BROADCAST=true                       # Default: true (allow non-Pro organizers to create teams and send event broadcasts)
ZENAO_STRIPE_SECRET_KEY=                              # Default: empty (Stripe disabled)
ZENAO_STRIPE_WEBHOOK_SECRET=                          # Default: empty (signing secret for POST /webhooks/stripe; use `whsec_...` from `stripe listen` locally)
ZENAO_PLATFORM_FEE_BPS=0                              # Default: 0 (platform fee in basis points, 0-1000; e.g. 350 = 3.5%)
ZENAO_PAID_EVENTS_ENABLED=false                       # Default: false (paid events disabled)
ZENAO_APP_BASE_URL=                                   # Default: https://zenao.io/
DISCORD_TOKEN=                                        # Default: empty (Discord disabled)
ZENAO_FILE_STORE=kubo                                 # Default: kubo (or kura, pinata), see "File Uploads (IPFS)"
ZENAO_IPFS_API_URL=http://127.0.0.1:5001              # Default: http://127.0.0.1:5001 (kubo RPC API, never public)
ZENAO_IPFS_GATEWAY_URL=http://127.0.0.1:8080          # Default: http://127.0.0.1:8080 (local gateway for links in mails and PDFs; set in production and staging)
ZENAO_PINATA_JWT=                                     # Default: empty (only with ZENAO_FILE_STORE=pinata)
ZENAO_PINATA_GROUP=                                   # Default: empty (optional, with ZENAO_FILE_STORE=pinata)
ZENAO_KURA_API_KEY=                                   # Default: empty (required with ZENAO_FILE_STORE=kura; env only, no flag)
ZENAO_KURA_API_URL=                                   # Default: https://kura-api.samourai.app
```

## Testing

### Unit Tests

Run Go backend tests:
```bash
make test
```

### E2E Tests

Run E2E tests in headless mode (automated):
```bash
make test-e2e
```

Or run manually with the Cypress UI:

**1. Setup environment:**
```bash
cp .env.example .env.local
```

**2. Start E2E infrastructure:**
```bash
go run ./backend e2e-infra
```

This command sets up the E2E local environment:
- Applies Atlas migrations on a temporary SQLite DB (`e2e.db`)
- Generates fake data (users, events, posts, communities, etc.)
- Starts the backend
- Exposes `http://localhost:4243/reset` endpoint for test automation (deduplicates/queues concurrent reset requests)
- Prints logs from all services

**Optional:** Use the `--ci` flag to also build and start the Next.js frontend in the background (used for CI):
```bash
go run ./backend e2e-infra --ci
```

See `backend/e2e_infra.go` for implementation details.

**3. Wait for stack readiness:**
```
READY   | ----------------------------
```

**4. Start frontend (new terminal):**
```bash
npm run dev
```

**5. Open Cypress (new terminal):**
```bash
npm run cypress:e2e
```

Select a test file (e.g., `cypress/e2e/main.cy.ts`) to run. Tests auto-rerun on file changes.

## Clerk Authentication Setup

`.env.example` provides a publishable test key placeholder, while `CLERK_SECRET_KEY` and `ZENAO_CLERK_SECRET_KEY` default to empty (`""` in `backend/main.go`). Configure your own Clerk development keys to authenticate locally.

### Creating Your Own Clerk Keys

**1. Create a free Clerk account:** [clerk.com/sign-up](https://clerk.com/sign-up)

**2. Create a new application** in the Clerk dashboard

**3. Get your API keys:**
- Dashboard → **API Keys**
- Copy `NEXT_PUBLIC_CLERK_PUBLISHABLE_KEY` (starts with `pk_test_...`)
- Copy `CLERK_SECRET_KEY` (starts with `sk_test_...`)

**4. Update `.env.local`:**

```bash
NEXT_PUBLIC_CLERK_PUBLISHABLE_KEY=pk_test_your_key_here
CLERK_SECRET_KEY=sk_test_your_key_here
```

**5. Export for backend:**

```bash
export ZENAO_CLERK_SECRET_KEY=sk_test_your_key_here
```

## File Uploads (IPFS)

Uploaded files (event images, avatars, audio) are stored on IPFS and referenced in the database as
`ipfs://<CIDv1>`. The backend setting `ZENAO_FILE_STORE` picks the store:

- `kura` (production): [Kura](https://kura-api.samourai.app), the pinning service of Samourai Coop.
  Files are shown through the Kura gateway `https://ipfs.samourai.live/ipfs/<cid>`, which serves
  only the CIDs pinned on the Zenao account.
- `kubo` (default, local development and rollback): a self-hosted
  [kubo](https://github.com/ipfs/kubo) node, described below.
- `pinata`: kept for a move back to Pinata, see "Moving back to Pinata".

All stores add files with CIDv1, raw leaves, 256 KiB chunks and sha2-256, so the same file gives the
same CID on each of them, and the `ipfs://` URIs stay valid when the store changes.

How it works:

- The browser posts the file (multipart field `file`) to the backend endpoint `POST /files` with
  the Clerk session token. The backend rejects anonymous and banned users, files over 5 MiB, HTML
  files and users over 20 MiB per day, then adds the file to the store and returns
  `{"uri": "ipfs://<cid>"}`. Once all users together reach 1 GiB in a day, uploads answer HTTP 503
  and the backend logs `daily upload capacity reached`. Quotas are kept in memory: restarting the
  backend (`docker compose -f prod.backend.docker-compose.yml restart backend`, or
  `staging.docker-compose.yml` on staging) resets them. A failed
  upload counts too once its bytes reached the store, which can keep the blocks of an add whose
  client went away.
- Uploaded files are kept forever. The backend refuses uploads with HTTP 507 once the store is
  full: the Kura account quota (storage or file count), or the kubo `Datastore.StorageMax`
  (`ZENAO_IPFS_STORAGE_MAX`, default `20GB`).
- Kura: the backend sends the file under the neutral name `file`, never the user's file name. A
  file the account already holds (`409 file_already_pinned`) returns the CID of the existing file.
  The backend computes the CID of the bytes itself and refuses an answer with another CID. An
  upload succeeds once Kura has the file (`pinning`); replication on two nodes follows, and a later
  pin failure shows only in the Kura console. A refused upload (4xx, full account) gives the
  upload quotas back. Kura allows 300 requests per minute and 50 pending pins per account.
- Zenao does not remove or unpin files when content is deleted, on any store.
- kubo: the RPC API (port 5001) gives full control of the node: it is never published, and only
  the backend shares the `ipfs` Docker network with it. The node is isolated
  (`ipfs/zenao-config.sh`): it does not join the public IPFS network and its gateway serves only
  local files (`Gateway.NoFetch`), so it cannot be used as an open gateway.

### Local development

`make dev` and `make dev-otel` start the local node from `dev.docker-compose.yml` (Docker
required). To start it alone:

```bash
docker compose -f dev.docker-compose.yml up -d ipfs
```

The backend defaults to the RPC API on `http://127.0.0.1:5001`; set
`NEXT_PUBLIC_IPFS_GATEWAY_URL=http://127.0.0.1:8080` in `.env.local` (already in `.env.example`).
Use `127.0.0.1`, not `localhost`: kubo redirects `localhost` to subdomain URLs.

Integration test against the local node:

```bash
ZENAO_TEST_KUBO_API_URL=http://127.0.0.1:5001 ZENAO_TEST_KUBO_GATEWAY_URL=http://127.0.0.1:8080 \
  go test ./backend -run TestKuboFileStoreIntegration
```

### Kura in production

Production (`prod.backend.docker-compose.yml`) sets `ZENAO_FILE_STORE=kura` and
`ZENAO_IPFS_GATEWAY_URL=https://ipfs.samourai.live` in the compose file, and no longer runs kubo.

- API key: the GitHub secret `KURA_API_KEY`. The "Deploy Prod" workflow checks it before
  maintenance mode (a missing secret stops the deploy before any container change), then writes it
  to `backend.env` as `ZENAO_KURA_API_KEY`. The check also tries the key with a read-only Kura
  request, so a wrong, revoked or expired key stops the deploy too. During maintenance mode the
  backend keeps the default store: the previous image never needs the store or the key of the new
  compose file. Never
  put the key in a file of the repository. The key is valid one year: create the new key in the
  Kura client space, update the secret, run "Deploy Prod", then delete the old key.
- `ZENAO_KURA_API_URL` overrides the API URL (default `https://kura-api.samourai.app`).
- Netlify: set `NEXT_PUBLIC_IPFS_GATEWAY_URL=https://ipfs.samourai.live` (also the default) and
  redeploy the frontend together with the backend: with `https://ipfs.zenao.io` still set, new
  uploads do not render on the site.
- The former kubo container, its `ipfs-data` volume and the `ipfs.zenao.io` nginx site stay on the
  host for rollback, and so that links in mails sent before the move keep working. Remove the
  hourly `scripts/ipfs-backup.sh` cron job: the compose file no longer defines the `ipfs` service,
  so the job fails, and the node receives no new file. The deploy does
  not use `--remove-orphans`: do not add it while this rollback is kept.

**Moving back to kubo / legacy runbooks.** Kubo server setup, CAR backup/restore, and Pinata migration guides are archived in [docs/legacy-ipfs-migration.md](./docs/legacy-ipfs-migration.md). For more detail on overall system design, planned milestones, and security disclosure policies, see [docs/ARCHITECTURE.md](./docs/ARCHITECTURE.md), [ROADMAP.md](./ROADMAP.md), and [SECURITY.md](./SECURITY.md).

## Paid Events & Stripe

Zenao supports paid events with Stripe checkout. This feature is behind a feature flag and disabled by default.

### Enabling Paid Events

**1. Set the backend feature flag** (as environment variable, not from `.env.local`):
```bash
export ZENAO_PAID_EVENTS_ENABLED=true
```

> **Note:** The frontend always renders price fields when price groups exist in event data. No frontend flag is needed.

**2. Configure Stripe test keys and fee policy:**
```bash
# Backend — must be exported in your shell (not read from .env.local)
export ZENAO_STRIPE_SECRET_KEY=sk_test_your_stripe_test_key
# Optional platform commission in basis points (0-1000, default: 0)
export ZENAO_PLATFORM_FEE_BPS=0
# Local app base URL used to build the Stripe success/cancel redirect URLs.
# Without it the backend falls back to the default (https://zenao.io/) and
# Stripe sends you to production instead of localhost after payment.
export ZENAO_APP_BASE_URL=http://localhost:3000
```

```bash
# Frontend — in .env.local
NEXT_PUBLIC_STRIPE_DASHBOARD_URL=https://dashboard.stripe.com/test
```

Get test keys from [Stripe Dashboard → Developers → API keys](https://dashboard.stripe.com/test/apikeys).

**3. (For payment confirmation) Start the Stripe webhook listener and export the signing secret:**
```bash
# Install the Stripe CLI: https://stripe.com/docs/stripe-cli
stripe listen --forward-to localhost:4242/webhooks/stripe
```

Copy the webhook signing secret (`whsec_...`) printed by `stripe listen` and export it in the terminal running the Go backend:
```bash
export ZENAO_STRIPE_WEBHOOK_SECRET=whsec_...
```

This forwards and verifies signed Stripe webhook events (e.g., `checkout.session.completed`) against `POST /webhooks/stripe` on your local backend for order confirmation and ticket issuance.

### How It Works

1. **Organizer** creates an event with price groups (e.g., "General Admission — €15")
2. **Participant** clicks "Get Tickets" → redirected to Stripe Checkout
3. **Stripe** processes payment → sends webhook to backend
4. **Backend** confirms order, issues tickets, sends confirmation email
5. **Participant** sees tickets in their orders page

### Security

- Prices are validated server-side (`validatePriceGroups` rejects negatives, validates currency)
- Stripe idempotency keys prevent double charges
- Atomic order updates prevent double-confirmation
- Ticket issuance is idempotent with `ON CONFLICT DO NOTHING`
- Capacity control uses sold count + active holds + unissued paid reservations vs capacity
- Expired holds are cleaned before capacity checks

### Enabling Paid Events on Staging

Use the **Configure Staging Stripe** GitHub Actions workflow to configure Stripe on the staging server and set the correct Netlify preview URL as `ZENAO_APP_BASE_URL` (required for Stripe redirect URLs after onboarding/checkout).

1. Go to **Actions** → **Configure Staging Stripe** → **Run workflow**
2. Enter the PR number (e.g. `1083`) — the workflow builds the Netlify URL automatically
3. The workflow sets `ZENAO_STRIPE_SECRET_KEY`, `ZENAO_PAID_EVENTS_ENABLED=true`, and `ZENAO_APP_BASE_URL`, then restarts the backend

> **Note:** Re-run the workflow whenever you switch to a different PR/preview URL.

### Rate Limiting

The backend enforces pre-auth per-IP rate limiting before token verification on ConnectRPC endpoints (10 requests/second, burst of 20; anonymous `Health` probes exempt) and on `/files` uploads (2 requests/second, burst of 10). By default, forwarded headers are ignored and the socket peer address is used (fail-closed). Before enabling `ZENAO_TRUSTED_PROXIES` in `backend.env` (for example the host Docker bridge gateway `/32`), confirm via `nginx -T` that host nginx overwrites `X-Real-IP $remote_addr` and sets `X-Forwarded-For` on both `location /` and `location = /files`, and set `ZENAO_CLIENT_IP_HEADER` to match the authoritative header (`x-real-ip` or `x-forwarded-for`). This protects payment, event, upload, authentication lookup, and database endpoints against abuse.

## Development Workflows

### API Changes

Edit `.proto` files in the `api/` directories, then regenerate code:

```bash
make generate
```

This will:
- Run protobuf code generation
- Build email templates
- Format Go code

### Database Schema Updates

**1. Edit GORM models** in `./backend/gzdb` (domain-split files: `db_events.go`, `db_communities.go`, `db_users.go`, `db_tickets.go`, `db_feeds.go`, `db_pricing.go`, `db_roles.go`)

**2. Update Atlas schema:**
```bash
make update-schema
```

**3. Create migration:**
```bash
atlas migrate diff $MIGRATION_NAME \
  --dir "file://migrations" \
  --to "file://schema.hcl" \
  --dev-url "sqlite://file?mode=memory"
```

**4. Apply migration locally:**
```bash
make migrate-local
```

**5. Apply to staging/production:**
```bash
# For staging or prod, set TURSO_TOKEN with a write-enabled token
export TURSO_TOKEN=<your-token>
atlas migrate apply --dir "file://migrations" --env staging  # or prod
```

**Note:** Production tokens should be short-lived (1 day max).

## Observability (Optional)

For debugging and tracing requests across the stack, you can run an OpenTelemetry collector with Jaeger locally.

### Quick Start (Recommended)

Start the full stack with OTEL enabled:
```bash
make dev-otel
```

This starts everything together:
- **Frontend** on [http://localhost:3000](http://localhost:3000)
- **Backend** on [http://localhost:4242](http://localhost:4242)
- **OTEL Collector** on port 4318
- **Jaeger UI** on [http://localhost:16686](http://localhost:16686)

### Manual Setup

**1. Start the OTEL stack:**
```bash
docker compose -f dev.docker-compose.yml up
```

This starts:
- **OTEL Collector** on port 4318 - receives traces from the app
- **Jaeger UI** on [http://localhost:16686](http://localhost:16686) - visualize traces

**2. Enable OTEL in your environment:**

Set the OTEL endpoint in `.env.local`:
```bash
OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4318
```

**3. Restart the backend** to start sending traces.

**4. Open Jaeger UI** at [http://localhost:16686](http://localhost:16686) to view request traces.

This is useful for:
- Debugging slow requests
- Understanding request flow between frontend and backend
- Performance optimization

## Working with Staging/Production

### Using Staging Backend for Frontend Development

If you want to develop the frontend using the staging backend (instead of running the backend locally):

**1. Get staging environment variables:**

Copy the staging environment variables from your deployment platform's dashboard (Netlify, etc.) or ask a team admin for the `.env.local` file with staging credentials.

> **Note:** You need to be a team member to access staging environment variables. Contact a team admin if you don't have access.

**2. Start only the frontend:**
```bash
npm run dev
```

Now your local frontend will connect to the staging backend and use real staging data.

### Accessing Staging/Production Data

When using staging environment variables:
- You'll see **real user data** from staging
- Authentication uses the **staging Clerk instance**
- Any changes affect the **staging database**

**Use with caution** - this is real data, not test data!

## Troubleshooting

### Database connection errors
Ensure you've run migrations:
```bash
make migrate-local
```

### Cannot access database file
The database is created at `dev.db` in the project root after running `make migrate-local`.

## Make Commands

| Command | Description |
|---------|-------------|
| `make setup-dev` | Install dependencies, configure environment, run migrations, and generate fake data |
| `make dev` | Start backend and frontend servers together |
| `make dev-otel` | Start backend, frontend, and OTEL stack (Jaeger UI at localhost:16686) |
| `make test` | Run Go backend unit tests |
| `make test-e2e` | Run Cypress E2E tests in headless mode |
| `make generate` | Regenerate protobuf code and email templates |
| `make lint-buf` | Lint protobuf definitions with buf |
| `make migrate-local` | Apply database migrations to local dev.db |
| `make update-schema` | Update Atlas schema from GORM models |
| `make lint-fix` | Run ESLint with auto-fix |
| `make pre-push` | Run frontend type-check/lint/build, Go race tests, linter, and schema check |

## Project Structure

```
├── app/              # Next.js app router pages
│   └── i18n/         # Internationalization (en.json, fr.json, es.json)
├── backend/          # Go 1.26 backend (Connect-RPC handlers)
│   └── gzdb/         # Database layer (domain-split: events, communities, users, tickets, feeds, pricing, roles)
├── components/       # React components
├── cypress/          # E2E tests
├── docs/             # Architecture and runbook documentation
├── migrations/       # Atlas database migrations
├── api/              # Protobuf definitions
├── lib/              # Shared utilities
├── packages/         # Internal packages (i18n-check)
├── public/           # Static assets
├── ROADMAP.md        # Product & engineering roadmap (Now / Next / Later)
├── SECURITY.md       # Vulnerability disclosure policy
├── dev.db            # Local SQLite database (created after setup)
└── .env.local        # Environment variables (create from .env.example)
```
