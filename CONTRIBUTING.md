# Contributing to Zenao

Thank you for contributing to Zenao. This document outlines the trunk-based development workflow and verification standards for contributors.

## Branch Strategy

Zenao uses a **trunk-based** workflow on `main`:

```
feat/* or fix/* ──→ main (production-ready trunk)
```

| Branch      | Purpose                                         | Merge policy                     |
| ----------- | ----------------------------------------------- | -------------------------------- |
| `main`      | Protected trunk. **Never push directly.**       | Squash-merge via PR + green CI   |
| `feat/*`    | Feature branches branched from `origin/main`    | PR into `main`                   |
| `fix/*`     | Bugfix & security branches from `origin/main`   | PR into `main`                   |

### Rules

1. **Never push directly to `main`** — all changes go through pull requests.
2. **All required CI checks must pass** and the branch must be strictly up to date with `main`.
3. **Resolving conversations & cross-review** — resolve all review comments before squash-merging.
4. **Conventional commit titles** — e.g., `feat:`, `fix:`, `docs:`, `ci:`, `chore:`.

## Development Workflow

### 1. Create a Branch from `main`

```bash
git checkout main
git pull --ff-only origin main
git checkout -b feat/my-feature
```

### 2. Develop & Test Locally

Requires Node.js `20.13.1` (`.nvmrc`) and Go `1.26.11+`:

```bash
make dev             # Start backend + frontend
make test            # Run Go unit tests
npm run test:unit    # Run frontend TypeScript unit specs
npm run translations # Verify EN/FR/ES i18n key parity
make lint-buf        # Lint protobuf definitions
make test-e2e        # Run Cypress E2E suite locally
```

Note: Local SQLite uses `_busy_timeout=5000&_txlock=immediate` automatically via `gzdb.SetupDB` (test databases additionally enable WAL mode). Never read or commit `.env` secrets; keep `.env.example` sanitized with placeholders (and supply your own test Clerk key locally).

### 3. Run Pre-Push Checks

Before pushing, run the local check suite:

```bash
make pre-push
```

This runs:

1. TypeScript type check (`npx tsc --noEmit`)
2. ESLint (`npm run lint`)
3. Next.js build (`npm run build`)
4. Go tests with race detection (`go test -race -p 1 ./backend/...`)
5. Go linter (`golangci-lint run ./...`)
6. Schema parity check (`make update-schema && git diff --exit-code schema.hcl`)

To run this automatically via Git hooks:

```bash
git config core.hooksPath .githooks
```

### 4. Open a Pull Request into `main`

- Target branch: `main`
- Use a conventional commit PR title
- Confirm all required CI checks pass before squash-merging.
