# Zenao Roadmap

This roadmap is grounded in the current codebase state (Next.js 15 / React 19, Go 1.26.12 ConnectRPC, SQLite / Turso LibSQL with Atlas migrations, Clerk auth, Stripe Connect paid ticketing v1, Kura IPFS pinning, and the Kodera fee-only product release).

---

## Now — vNext Release Stabilization & Audit Remediation

Focus: ship the Kodera vNext release and Phase 1 cross-perspective audit hardening cleanly to staging and production.

- **Security & Payment Integrity**: Centralized per-`(IP, eventID)` guarded-event password rate limiting with out-of-tx Argon2id, verified-email guest promotion, ConnectRPC body/rate limits, zero-eval frontmatter parsing (`lib/serialization.ts`), production CSP without `'unsafe-eval'`, `otelgorm.WithoutQueryVariables()`, and idempotent Stripe Checkout / outbox email recovery.
- **Core UX & Reliability**: Unblocked public event SSR, request-scoped TanStack Query caches, persistent IANA event timezones across draft/edit/display flows, QR scanner camera error recovery, graceful `SIGTERM` shutdown, and batched `EntitiesWithRoles` SQL lookups.
- **WCAG 2.1 AA Accessibility & i18n Parity**: Semantic keyboard-accessible user menu & image upload triggers, AA-compliant Kodera light/dark destructive and vermilion contrast tokens, visible focus rings across forms and navigation, accurate unlisted-event copy across EN/FR/ES, fixed data-table pagination, and deterministic locale-aware price formatting.

---

## Next — Post-vNext Engineering & Organizer Milestones

Focus: address structural database, organizer workflow, and test-harness gaps identified during the Phase 1 audit.

- **Dedicated Atlas Composite-Index Migration PR**: Ship a standalone, migration-verified PR adding targeted composite indexes on hot query paths (`entity_roles`, `sold_tickets`, `orders`, `events`) with `atlas migrate diff` + staging soak, kept strictly separate from application PRs.
- **Team Member Management UI**: Build full dashboard UI on top of existing `EditTeam` / `GetUserTeams` RPCs so team owners can invite, review, and remove co-organizers and edit team metadata without leaving the dashboard.
- **Multi-Tier Ticketing & Checkout**: Extend `EventRegistrationForm` and `StartTicketPayment` so buyers can pick across multiple price groups/tiers in a single order (e.g. Early Bird + Regular + Supporter) with accurate per-tier capacity hold checks before checkout redirect.
- **Paid-Event Refunds**: Implement organizer-initiated (and policy-governed) refunds through Stripe APIs with idempotent order status transitions, ticket invalidation, and localized email notifications.
- **Node 22 / 24 LTS Upgrade**: Upgrade `.nvmrc`, `Makefile`, CI workflows, and Docker/Netlify build images from pinned Node `20.13.1` to an active LTS release (`22.x` or `24.x`) with lockfile regeneration and full E2E verification.
- **`i18n-check` AST Overhaul**: Replace regex-based `t()` extraction in `packages/i18n-check/i18n-report.ts` with a TypeScript AST analyzer that understands aliases, `getTranslations`, dynamic namespaces, and nested object keys with zero false positives.
- **Vitest + Mobile 390px E2E Suite**: Consolidate standalone `tsx` specs (`lib/*-spec.ts`) onto Vitest with component/accessibility tests (`@testing-library/react`, axe checks), and add a dedicated `390×844` mobile viewport run to the Cypress E2E suite covering registration, tickets, and QR door scanning.

---

## Later — Scale, Resilience & Ecosystem

Focus: deepen community operations and self-sovereign portability once core event & ticketing workflows are battle-tested.

- **Organizer Analytics & Export Improvements**: Attendance funnels, check-in velocity timelines, and payout reconciliation summaries per event/community.
- **Calendar Sync & Reminders**: Automated pre-event reminder jobs via the existing Resend outbox infrastructure and subscribable iCal feeds for communities.
- **Portable Community & Identity Exports**: Clean data portability exports (events, posts, attendee rosters, media CIDs) aligned with Zenao's open-source, anti-lock-in ethos.
- **Progressive Governance Extensions**: Optional role-based polls and community decision workflows built incrementally on real organizer demand.

---

## Explicit Non-Goals

To protect product focus, security posture, and operational simplicity, Zenao explicitly avoids:

- **Monthly Organizer Subscriptions or Pro Paywalls**: Zenao uses a transparent **fee-only** model—free events, teams, gatekeepers, and broadcasts remain unrestricted without recurring SaaS tiers.
- **Speculative Token / Mandatory On-Chain Dependencies on the Critical Path**: Event creation, RSVPs, ticket purchases, and check-ins must stay fast, reliable, and accessible to non-technical attendees without requiring crypto wallets or blockchain transactions.
- **Dynamic Client-Side `eval` or Untrusted YAML Execution**: Production CSP disallows `'unsafe-eval'`; serialization stays strictly declarative JSON with safe bounded parsing.
- **Implicit Unverified Account Takeover**: Guest ticket records are never auto-linked to unverified auth provider accounts.
- **Mixing Schema DDL into Routine Application PRs**: Database migrations and composite indexes ship in dedicated, isolated Atlas migration PRs with explicit rollback planning.
