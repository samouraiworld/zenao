# Deployment secret handling

This source change removes credential interpolation from the production,
staging and standalone staging-Stripe shell programs. It does not deploy,
recover host access, attest the running binary, rotate a key or establish that
an earlier log leaked a secret.

Stripe values use named SSH-action environment transfer. Its explicit
`envs_format` disables verbose/xtrace before each quoted export; action debug
and implicit all-environment forwarding remain off. The shell scripts also
disable both trace modes. The writer reads the value as environment data,
rejects empty/multiline values, preserves unrelated lines and existing mode,
and replaces `backend.env` only after preparing its complete replacement. A
new file is private. The writer keeps values out of sed programs, its shell
program and its tool arguments. SSH environment bootstrap still serializes a
quoted export into the remote command; the SSH server may expose that command
through process inspection. This relies on the trusted action/host boundary and
does not promise secret-free SSH transport command text or remote process argv.
The standalone workflow embeds the same writer because it does not
perform a checkout and must not depend on a newer helper on the server.

Turso backup headers travel through curl stdin; curl configuration and response
body output are disabled. Atlas reads its token through the existing
`TURSO_TOKEN` environment contract. Its stdout/stderr are intentionally withheld
because a failed migration can include the libsql URL's authentication query.
The step retains a generic failure and triggers maintenance rollback (restoring the
previous checked-out SHA and existing backend image without rebuilding) on backup,
migration, or upgrade failure, after pre-validating the Stripe credential before entering
maintenance. This trades raw migration diagnostics for a bounded logging surface;
do not recover those diagnostics by enabling trace or printing credentials.

Hosts, SSH trust configuration, credentials, action versions, manual dispatch
triggers, maintenance/backup/migration ordering and Compose targets are retained.
No SSH trust is certified: the known production host-key mismatch, provider
rescue-mode observation, current backend/DB/platform identity, legacy onboarding
disposition and deliberate rollout review remain blockers. Do not dispatch any
deployment/configuration workflow just to test this source fix. Standalone
staging configuration no longer adds a persistent `authorized_keys` entry and retains its
backend restart behavior; it is not a read-only diagnostic (any previously installed server
keys must still be audited and revoked separately on the host).

Every job that uses `PROD_SSH_KEY` declares `environment: Production`; the
emergency workflow has one job per target so only its prod job does. Once the
key is a secret of that environment and the repository-level copy is deleted, a
run reads it only after the environment's protection rules pass (required
reviewers, allowed branches). A pending prod deploy holds the `deploy-prod`
concurrency group while it waits for approval: approve, reject or cancel it
before an emergency clear. `ProductionEnvironmentTest` fails if a job reads the
key without declaring the environment, and fails on job headers and indentation
its text parser does not understand. It guards against a forgotten
environment, not a crafted workflow: YAML aliases between jobs or multi-line
flow mappings can still mislead it. The environment's protection rules are the
security boundary.

Run `python3 -B -m unittest discover -s scripts/tests -p 'test_deploy_secrets.py' -v`
for offline dummy-secret fixtures. They execute the real shell blocks with
local git/Docker/curl/Atlas substitutes, including inherited verbose/xtrace,
metacharacters, first-file creation, permission preservation, malformed input,
forced write failure and a migration tool echoing its token on both streams.
They do not access SSH, a network, real credentials or the user's home. They
prove these bounded shell/logging paths, not all possible logging by GitHub,
third-party actions, remote startup policy or a compromised host.

The helper reads `STRIPE_SECRET_KEY`, `KURA_API_KEY`, and when provisioned, `STRIPE_WEBHOOK_SECRET` (`STRIPE_LIVE_WEBHOOK_SECRET` in production, `STRIPE_TEST_WEBHOOK_SECRET` in staging) via the same named SSH-action environment transfer (`envs_format`, `debug: false`, `allenvs: false`) into `backend.env`. When `STRIPE_WEBHOOK_SECRET` is empty prior to webhook provisioning, deploy workflows skip updating `ZENAO_STRIPE_WEBHOOK_SECRET` rather than failing; when set, multiline values are rejected before maintenance mode.

The SSH environment interface and quoting behavior are documented by
[ssh-action](https://github.com/appleboy/ssh-action/blob/v1/action.yml) and
[drone-ssh 1.8.2](https://github.com/appleboy/drone-ssh/blob/v1.8.2/plugin.go).
The inherited floating `@v1` action reference is unchanged; dependency pinning
or changing host fingerprints requires its own reviewed scope.
