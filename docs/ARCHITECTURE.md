# Zenao Architecture Overview

Zenao is an event and community platform built with a **Next.js 15** App Router frontend and a **Go 1.26** ConnectRPC backend backed by **SQLite / Turso LibSQL**.

## System Topology

```
Browser (Next.js App Router + React 19 + TanStack Query)
   │
   ├── Auth: Clerk JS SDK ──▶ Bearer JWT / active organization header
   ├── Media: HTTPS ─────────▶ IPFS Gateway (Kura in prod / local Kubo in dev)
   └── RPC / REST ───────────▶ Go Backend (:4242)
                                 ├── ConnectRPC Services (/zenao.v1.*, /feeds.v1.*, /polls.v1.*)
                                 ├── HTTP Handlers (/files, /webhooks/stripe, /health)
                                 ├── gzdb (GORM + LibSQL / SQLite, Atlas schema)
                                 ├── Clerk Backend SDK (JWT verification + cached lookup)
                                 ├── Stripe SDK (Checkout Sessions + Connect + webhooks)
                                 └── Kura / Kubo FileStore + Resend transactional email
```

## Core Components

### 1. Frontend (`app/`, `components/`, `lib/`)

- **Routing & Rendering**: Next.js 15 App Router with Server Components for initial prefetch/metadata and TanStack Query client hydration (`app/(general)`, `app/(dashboard)`).
- **Internationalization**: `next-intl` with complete key parity across `en.json`, `fr.json`, and `es.json` validated via `packages/i18n-check`.
- **Feature Flags**: `NEXT_PUBLIC_ENABLE_DISCOVERY` gates public listing pages (`/discover`, `/communities`) while preserving direct event, community, and organizer dashboard routes.

### 2. Backend (`backend/`)

- **Transport & Validation**: Protobuf contracts in `api/` compiled via `buf generate`. Input validation (`backend/validation.go`) enforces strict URI schemes (`https`/`http` for virtual locations, `https`/`http`/`ipfs` for images), bounded slices, clamped list limits, and normalized email/blacklist checks.
- **Authorization & Privacy**:
  - Role queries (`EntityRoles`, `EntitiesWithRoles`) enforce team membership, guarded-event unlock passwords, or explicit public org allowlists.
  - Password-guarded events redact sensitive metadata (`description`, `location`, feeds, polls) across list, detail, SSR, and webhook paths until verified via constant-time Argon2id hash comparison protected by a concurrency semaphore (`passwordHashSem`) and per-`(peer, eventID)` rate limiter.
  - Guest promotion (`PromoteGuestUser`) only links human accounts after verified email confirmation (`!user.EmailUnverified`).
- **Rate Limiting & Clerk Lookups**: Socket peer rate limiters sit in front of authentication, honoring forwarding headers only from explicit `ZENAO_TRUSTED_PROXIES`. Clerk user resolution uses a bounded TTL `singleflight` cache and chunked API queries (`<= 100` per batch).

### 3. Persistence & Migrations (`backend/gzdb/`, `migrations/`, `schema.hcl`)

- `gzdb` splits data access by domain (`db_events.go`, `db_communities.go`, `db_users.go`, `db_tickets.go`, `db_feeds.go`, `db_pricing.go`, `db_roles.go`, `stripe_onboarding.go`).
- Atlas manages schema inspection (`schema.hcl`) and deterministic SQLite/LibSQL migrations (`migrations/`).

### 4. Payments (`backend/payment/`, `backend/start_ticket_payment.go`, `backend/confirm_ticket_payment.go`)

- Stripe Connect onboarding and Stripe Checkout operate over integer minor units (`AmountMinor`), bounded idempotency keys, short-lived capacity holds, atomic order confirmation transactions, and signed `/webhooks/stripe` handlers.
- Self-cancellation (`CancelParticipation`) is restricted to unchecked-in free tickets (`AmountMinor == 0`).

### 5. Media Storage (`backend/filestore*.go`)

- Uploaded media uses content-addressed CIDv1 SHA-256 identifiers (`ipfs://<cid>`).
- Production stores files on **Kura** (`ZENAO_FILE_STORE=kura`) served through `https://ipfs.samourai.live`; local development defaults to a sandboxed Kubo container (`ZENAO_FILE_STORE=kubo`). See [legacy-ipfs-migration.md](./legacy-ipfs-migration.md) for Kubo/Pinata runbooks.
