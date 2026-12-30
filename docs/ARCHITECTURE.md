# Zenao Architecture Overview

Zenao is an event and community platform built with a **Next.js 15** App Router frontend and a **Go 1.26.12** ConnectRPC backend backed by **SQLite / Turso LibSQL**.

## System Topology

```
Browser (Next.js App Router + React 19 + TanStack Query)
   │
   ├── Auth: Clerk JS SDK ──▶ Bearer JWT / active organization header
   ├── Media: HTTPS ─────────▶ IPFS Gateway (Kura in prod / local Kubo in dev)
   └── RPC / REST ───────────▶ Go Backend (:4242)
                                 ├── ConnectRPC Services (/zenao.v1.*, /feeds.v1.*, /polls.v1.*)
                                 │     └── Readiness probe: /zenao.v1.ZenaoService/Health
                                 ├── HTTP Handlers (POST /files, POST /webhooks/stripe)
                                 ├── gzdb (GORM + LibSQL / SQLite + otelgorm WithoutQueryVariables, Atlas schema)
                                 ├── Clerk Backend SDK (JWT verification + cached lookup)
                                 ├── Stripe SDK (Checkout Sessions + Connect + webhooks)
                                 └── Kura / Kubo FileStore + Resend transactional email + outbox worker
```

## Core Components

### 1. Frontend (`app/`, `components/`, `lib/`)

- **Routing & Rendering**: Next.js 15 App Router with Server Components for initial prefetch/metadata and request-scoped TanStack Query client hydration (`app/(general)`, `app/(dashboard)`). Public event routes render directly without waiting on Clerk client hydration.
- **Safe Zero-Eval Serialization**: Profile and community metadata frontmatter is parsed and serialized in `lib/serialization.ts` using strict JSON with a bounded legacy YAML fallback—zero `eval`, refusing `---js` fences, YAML tags (`!!js/*`), and prototype-pollution keys. This enables removing `'unsafe-eval'` from production `script-src` CSP (`next.config.ts`).
- **Internationalization**: `next-intl` with complete key parity across `en.json`, `fr.json`, and `es.json` validated via `packages/i18n-check`, and deterministic locale-aware price/date formatting (`lib/pricing-format.ts`, `lib/event-time.ts`).
- **Feature Flags**: `NEXT_PUBLIC_ENABLE_DISCOVERY` gates public listing pages (`/discover`, `/communities`) while preserving direct event, community, and organizer dashboard routes.

### 2. Backend (`backend/`)

- **Transport, Health & Lifecycle**:
  - Protobuf contracts in `api/` compile via `buf generate`. Input validation (`backend/validation.go`) enforces strict URI schemes (`https`/`http` for virtual locations, `https`/`http`/`ipfs` for images), bounded slices, clamped list limits, and normalized email/blacklist checks.
  - Readiness probes use the ConnectRPC **`Health`** procedure (`/zenao.v1.ZenaoService/Health`, invoked in containers via `zenao healthcheck`), which pings the DB with a 2-second timeout (returning `maintenance` without failing the DB ping during `--maintenance` mode).
  - The HTTP server (`backend/main.go`) handles `SIGINT` and `SIGTERM` via `serveWithGracefulShutdown`, draining in-flight requests and background workers (order email outbox) within a 15-second shutdown timeout before exiting.
- **Authorization & Privacy**:
  - Role queries (`EntityRoles`, `EntitiesWithRoles`) enforce team membership, guarded-event unlock passwords, or explicit public org allowlists.
  - `EntitiesWithRoles` (`backend/entities_with_roles.go`) eliminates N+1 per-entity role lookups by batch-loading all matched entity roles in a single SQL query (`gzdb.EntitiesRoles`), alongside constant-query event stats aggregation (`GetEventsListStats`).
  - Password-guarded events redact sensitive metadata (`description`, `location`, feeds, polls) across list, detail, SSR, and webhook paths until verified via centralized, failure-only rate-limited Argon2id checking (`verifyEventPassword` in `backend/validate_password.go`) running strictly outside DB write transactions, bounded by a concurrency semaphore (`passwordHashSem`) and a per-`(IP, eventID)` failure token bucket (`5 failed attempts/min`, burst `10`; valid passwords do not consume tokens).
  - Guest promotion (`PromoteGuestUser`) only links human accounts after verified email confirmation (`!user.EmailUnverified`).
- **Rate Limiting & Clerk Lookups**: Socket peer rate limiters sit in front of authentication, honoring forwarding headers only from explicit `ZENAO_TRUSTED_PROXIES`. Clerk user resolution uses a bounded TTL `singleflight` cache and chunked API queries (`<= 100` email addresses or `<= 500` user IDs per batch).

### 3. Persistence, Tracing & Migrations (`backend/gzdb/`, `migrations/`, `schema.hcl`)

- `gzdb` splits data access by domain (`db_events.go`, `db_communities.go`, `db_users.go`, `db_tickets.go`, `db_feeds.go`, `db_pricing.go`, `db_roles.go`, `stripe_onboarding.go`).
- OpenTelemetry database instrumentation uses `tracing.NewPlugin(tracing.WithoutQueryVariables())` (`otelgorm`) so bind parameters (passwords, ticket secrets, emails) are never emitted in trace spans.
- Atlas manages schema inspection (`schema.hcl`) and deterministic SQLite/LibSQL migrations (`migrations/`).

### 4. Payments (`backend/payment/`, `backend/start_ticket_payment.go`, `backend/confirm_ticket_payment.go`)

- Stripe Connect onboarding and Stripe Checkout operate over integer minor units (`AmountMinor`), bounded idempotency keys, short-lived capacity holds, atomic order confirmation transactions, a persistent order-email outbox worker, and signed `POST /webhooks/stripe` handlers.
- Self-cancellation (`CancelParticipation`) is restricted to unchecked-in free tickets (`AmountMinor == 0`).

### 5. Media Storage (`backend/filestore*.go`)

- Uploaded media uses content-addressed CIDv1 SHA-256 identifiers (`ipfs://<cid>`).
- Production stores files on **Kura** (`ZENAO_FILE_STORE=kura`) served through `https://ipfs.samourai.live`; local development defaults to a sandboxed Kubo container (`ZENAO_FILE_STORE=kubo`). See [legacy-ipfs-migration.md](./legacy-ipfs-migration.md) for Kubo/Pinata runbooks.
