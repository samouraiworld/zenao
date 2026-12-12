# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/).

---

## [Unreleased]

### Security

- **Role directory & guarded-event authorization hardening**: added optional `password` to `EntityRolesRequest` and `EntitiesWithRolesRequest`, enforced event privacy/unlock checks on `EntitiesWithRoles`, `EntityRoles`, and team directories, prevented `PromoteGuestUser` from hijacking accounts when `EmailUnverified` is set, bounded Argon2id verification concurrency (`passwordHashSem`) with per-`(peer, eventID)` password rate limiting (`ValidatePassword`), authorized callers prior to external Clerk provisioning in event/community/team mutations, enforced URI scheme allowlists (`https`/`http` virtual, `https`/`http`/`ipfs` media) on both backend and frontend, removed plaintext content from post/poll info logs, clamped list limits, deterministically closed temporary files in PDF generation, added bounded `singleflight` caching and batch limits to Clerk lookups, and upgraded `packages/i18n-check` dependencies plus CI security auditing.
- **Server-side redaction for password-guarded events**: redacted `description` and `location` on `EventPrivacy_Guarded` events in `GetEvent`, `ListEvents`, and `ListEventsByUserRoles` until unlocked by a valid password (`GetEventRequest.password`) or authenticated event/self role, gated guarded-event feed/post/poll reads (`GetFeedPosts`, `GetPost`, `GetChildrenPosts`, `GetPoll`, and standalone post SSR) by event membership or password, validated cross-feed reply parents in `CreatePost`, enforced password length & outside-transaction verification on `GetEvent`/`ValidatePassword`, restricted `ListEvents` to discoverable non-guarded geo results, skipped Discord webhook broadcasts for guarded/unlisted events, and wired client unlock/member fetching cleanly without leaking details in SSR payloads.
- **CSV formula injection protection**: prefixed spreadsheet formula-triggering values (`=`, `+`, `-`, `@`, leading tab/CR) in `ExportParticipants` CSV cells.
- **Sentry query & request body scrubbing**: extended `lib/sentry-scrub.ts` to filter sensitive query parameters (`__clerk_handshake*`, `__clerk_db_jwt`, tokens/secrets) and drop `request.data`.

### Added

- **Public discovery feature gate**: added `NEXT_PUBLIC_ENABLE_DISCOVERY` (`false` by default in production; set to `true` in `.env.example` for local/E2E coverage). When disabled, `/discover` and `/communities` are hidden from navigation and `sitemap.xml`, marked `noindex, nofollow`, and redirected to `/`, while direct `/event/[id]`, `/community/[id]`, and `/dashboard` links remain accessible.
- **Security & architecture documentation**: added [SECURITY.md](./SECURITY.md), [docs/ARCHITECTURE.md](./docs/ARCHITECTURE.md), and [docs/legacy-ipfs-migration.md](./docs/legacy-ipfs-migration.md), and reconciled `.env.example`, `README.md`, and `CONTRIBUTING.md`.

### Fixed

- **Paid events, notifications, polls, & UX/accessibility**: allowed guest checkout without requiring a Clerk session token, rejected `CancelParticipation` on paid tickets (`AmountMinor > 0`) while preserving free-event self-cancellation and localizing UI copy, fixed `GetUserOrders` buyer query (`actor.UserID()`), preserved existing co-organizers when `EditEvent` omits `organizers`, omitted blank `timezone` overwrites on virtual event edits, included human guest participants in `CancelEvent` / `BroadcastEvent` notifications, enforced poll duration deadlines in `VotePoll`, restored active nav matching & focus rings, fixed `/votes` post link path, added pagination controls to `/communities`, improved WCAG 2.2 AA contrast & PWA icon/splash paths, added `rel="noopener noreferrer"` on external markdown/Stripe links, fixed EN/FR/ES i18n JSON key parity checks, and guarded optional `ipfs` container startup in `emergency-clear-maintenance.yml`.
- **Hygiene cleanup**: removed unused `lib/cford32.ts`, `lib/utils/data-table-utils.ts`, dead CLI flags/buffers, `.env.local` Docker context exception, and replaced `public/zenao-profile.png` with a compact fallback asset.

### Changed

- **File storage on Kura**: production uploads go to Kura (`ZENAO_FILE_STORE=kura`, key in the `KURA_API_KEY` secret) and files are served from `https://ipfs.samourai.live`. The kubo node leaves the production compose file and deploy; it stays the default for local development and the rollback path. CIDs and `ipfs://` URIs are unchanged.

---

## [0.8.0] - 2026-12-06

### Added
- **Self-hosted IPFS storage (Kubo)** (#1092): Replaced Pinata uploads with a self-hosted Kubo node backed by nginx, migration/pinning CLI tooling (`copy-ipfs-files`), `StorageMax` DAG headroom accounting, and CAR backup automation (`scripts/ipfs-backup.sh`), while keeping read/write compatibility via `NEXT_PUBLIC_IPFS_GATEWAY_URL` and `ZENAO_IPFS_GATEWAY_URL`.
- **Paid Events v1** (#1010, #1025, #1083): End-to-end Stripe Checkout and Stripe Connect community payout onboarding — price groups & `int64` minor-unit currencies, idempotent checkout session keys (`checkout-session.order.<id>`), `pending → paid → fulfilled` order state machine, atomic `UpdateOrderConfirmationOnce`, ticket holds with capacity control and expired-hold cleanup, failure rollback (`failOrderAndReleaseHolds`), buyer order history/details UI (`/orders`, `/order/[id]`), and French checkout confirmation templates (#1105).
- **Zenao Pro CTA & UX enhancements** (#1105, #1061, #1067, #1069, #1085): Added Zenao Pro CTA, header/dashboard navigation refinements, broadcast markdown preview & HTML email rendering, organizer removal of free-event participants, community admin member removal, and QR scanner UX restoration (#1087).
- **Localization & discovery**: Cookie-based language switcher (`EN`/`FR`/`ES`) with 690-key parity (`i18n-check`), full Spanish translation, French quality review (#1021), and privacy-preserving Haversine location proximity filter on `/discover` (#1026).
- **Architecture refactor**: Split `backend/gzdb` monolith into 8 domain-focused modules (events, communities, users, tickets, feeds, pricing, roles) and added `actor_id` / `actor_plan` proto fields (`buf generate`).

### Security
- **Payment & Stripe onboarding integrity** (#1089, #1103): Persisted Stripe account-creation intent prior to external API calls with bounded idempotency keys and concurrent completion/verification fencing (`docs/stripe-onboarding-rollout.md`), atomic `TxWithSpan` payment confirmation transactions, currency/price bounds checks, and `POST /webhooks/stripe` signature verification (`ZENAO_STRIPE_WEBHOOK_SECRET`).
- **Auth & cryptographic verification** (#1104): Bounded JWK cache with background fetch protections, `Checkin` Ed25519 signature verification, HTTP `401` status on invalid Clerk tokens, `ZENAO_CLERK_AUTHORIZED_PARTIES` (`azp`) support, and removed hardcoded test keys from `backend/main.go`.
- **Input, SSRF, and upload hardening** (#1093, #1104, #1105, #1092): SSRF-hardened server-side image fetcher wired into PDF ticket generation with decoded pixel bounds (`maxTicketImageSide = 4096`), bounded concurrent uploads with raster image & ISO BMFF audio magic-byte validation (blocking SVG/HTML/XML/PDF/video containers), `4 MiB` ConnectRPC/webhook request body caps, HTML sanitization & markdown link allowlists, JSON-LD XSS escaping (`lib/json-ld.ts`), open-redirect return-path validation (`lib/return-path.ts`), and strict host/scheme image allowlisting (`lib/image-allowlist.ts`).
- **Frontend CSP, HSTS, & Sentry scoping** (#1105): 13-directive Content-Security-Policy (Clerk custom domain, self-hosted Sentry, backend origin), HSTS (`1 year + preload`), `Permissions-Policy`, Sentry allowed-domain restriction (`zenao.io`, `*.zenao.io`, `localhost`), and redacted `LoggingInterceptor` payloads.
- **Pre-auth & proxy-aware rate limiting** (#1113): Enforced per-IP rate limiting before `auth.WithAuth()` on ConnectRPC endpoints (`10 req/s`, burst `20`, anonymous `Health` probes exempt) and `/files` uploads (`2 req/s`, burst `10`), added opt-in `ZENAO_TRUSTED_PROXIES` / `ZENAO_CLIENT_IP_HEADER` real-IP resolution with IPv6 `/64` bucketing and bounded limiter cache, and bound Docker backend ports strictly to `127.0.0.1:4242`.
- **Dependency & toolchain CVE remediation** (#1105): Upgraded `go.mod` to Go `1.26.11`, Next.js `15.5.x`, React `19.x`, Clerk `6.x`, `@sentry/nextjs` `10.40.0`, `go.opentelemetry.io/otel` `v1.47.0`, `pgx/v5` `v5.9.2`, `brotli` `v1.2.7`, `klauspost/compress` `v1.20.2`, `react-email`, `serialize-javascript`, and `golangci-lint` / `govulncheck` clean verification.

### Fixed
- **Live Sentry crash & route validation hardening** (#1113): Added `uint64` bounds validation (`lib/route-id.ts`) before backend RPC calls in event, community, and profile layouts/pages (`notFound()` for non-numeric and out-of-range IDs), rejected backslash relative paths in `lib/image-allowlist.ts`, switched `/communities` to `useInfiniteQuery` with loading and localized retry states, hardened SSR prefetch/dehydration, and stabilized dashboard hydration.
- **SSR & discovery stability** (#1037, #1040, #1046, #1058, #1060, #1071, #1073, #1074, #1075, #1077, #1079, #1081): Replaced `BigInt` schema fields causing `/discover` dehydration 500s, wrapped `prefetchInfiniteQuery` on `/discover`, capped `/event/sitemap.xml`, eliminated N+1 community admin/role calls, fixed organizer/gatekeeper dashboard redirects & crashes, hid cancelled events on `/tickets`, fixed deterministic skeleton widths (#1014), and cleaned up `/discover` 404 regression.
- **Production media & asset hygiene** (#1032, #1048, #1050, #1052, #1091): Replaced hardcoded fallback IPFS CIDs with local static assets, updated Next image optimizer routing, removed legacy manifesto/Base references (#1056), and removed unreferenced `app/old-favicon.ico`.

### Changed
- **Backend & DB hardening** (#1102, #1104): Updated SQLite concurrency configuration, server timeouts via `http.Protocols` (replacing deprecated `h2c`), paginated/clamped `ListEvents` and `ListCommunities*` limits (`max 100`, fixing `ListCommunitiesByEvent` double-offset pagination), removed deprecated `NEXT_PUBLIC_PAID_EVENTS_ENABLED`, and sanitized `.env.example` & CI dummy fixtures.
- **Documentation**: Documented Kubo IPFS architecture, `ZENAO_CLERK_AUTHORIZED_PARTIES`, `ZENAO_STRIPE_WEBHOOK_SECRET`, `/webhooks/stripe`, pre-auth rate limiting, and `make pre-push` / `make lint-buf` in `README.md`.

### CI/CD
- **Deployment safety & secret hygiene** (#1090, #1102, #1092): Removed GitHub secret interpolation from deployment shell bodies, added migration-failure rollback (`--maintenance` recovery via `emergency-clear-maintenance.yml` and pre-PR Kubo rollback guard in `deploy-staging.yml` / `deploy-prod.yml`), waited on backend container healthcheck readiness during deploy upgrades, migrated workflow date output off deprecated `::set-output`, pinned Atlas `v1.1.0` & normalized deterministic `schema.hcl`, and added Python deploy-script unit tests (`scripts/tests/test_deploy_secrets.py`).
- **CI toolchain upgrades** (#1098): Upgraded Cypress `15.x` + `@clerk/testing` `2.x` for Chrome 158, stabilized `cypress/e2e/main.cy.ts` (#1105), added Go `-race` test CI and `dummy-credential-fixtures` checks.
