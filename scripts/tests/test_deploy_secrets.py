"""Execute the real deployment shell blocks with dummy credentials and local stubs.

No SSH, network, Docker daemon, credential store, or user's home is accessed.
"""

import os
from pathlib import Path
import re
import shlex
import shutil
import stat
import subprocess
import tempfile
import textwrap
import unittest


ROOT = Path(__file__).resolve().parents[2]
HELPERS = ["scripts/update-stripe-env.sh", "scripts/update-backend-env.sh"]
WORKFLOWS = ROOT / ".github/workflows"
SECRET_MARKER = "sk_test_fixture_"
SECRET = f"{SECRET_MARKER}'\"|&$(touch injected)-not-a-real-key"
WEBHOOK_SECRET = f"{SECRET_MARKER}whsec_'\"|&$(touch injected)-not-a-real-secret"
KURA_SECRET = f"{SECRET_MARKER}kura-`touch injected`$HOME-not-a-real-key"


def step(file, name):
    """Extract one uniquely named step without installing a YAML dependency.

    actionlint separately validates YAML. Fail closed if the layout changes.
    """
    blocks = re.split(r"(?m)^      - ", (WORKFLOWS / file).read_text())[1:]
    matches = [b for b in blocks if b.startswith(f"name: {name}\n")]
    if len(matches) != 1:
        raise AssertionError(f"Expected one workflow step: {file}/{name}")
    return matches[0]


def literal(block, field, indent):
    lines = block.splitlines(keepends=True)
    marker = " " * indent + field + ": |\n"
    index = lines.index(marker)
    body = []
    for line in lines[index + 1 :]:
        if line.strip() and not line.startswith(" " * (indent + 2)):
            break
        body.append(line)
    return textwrap.dedent("".join(body))


def transferred_script(block, script, values):
    # Mirror drone-ssh's quoted env transfer, including the workflow's trace guard.
    prefix = literal(block, "envs_format", 10)
    names = re.search(r"(?m)^          envs: (.+)$", block).group(1).split(",")
    exports = "".join(
        prefix.replace("{NAME}", name).replace("{VALUE}", shlex.quote(values[name]))
        for name in names
    )
    return exports + script


class DeploymentSecretsTest(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.repo = self.root / "zenao"
        (self.repo / "scripts").mkdir(parents=True)
        for helper in HELPERS:
            shutil.copyfile(ROOT / helper, self.repo / helper)
        self.bin = self.root / "bin"
        self.bin.mkdir()
        self.log = self.root / "commands"
        self.env = dict(os.environ, PATH=str(self.bin) + os.pathsep + os.environ["PATH"])
        self.env["FIXTURE_COMMAND_LOG"] = str(self.log)
        self.env["STRIPE_SECRET_KEY"] = SECRET
        self.env["STRIPE_WEBHOOK_SECRET"] = WEBHOOK_SECRET
        self.env["KURA_API_KEY"] = KURA_SECRET
        for command in ["git", "docker"]:
            self.stub(command, 'printf "%s\\n" "$0 $*" >> "$FIXTURE_COMMAND_LOG"\n')

    def stub(self, name, body):
        path = self.bin / name
        path.write_text("#!/bin/sh\n" + body)
        path.chmod(0o700)

    def execute(self, script, cwd=None, env=None):
        # Start with BOTH diagnostic modes enabled. Secret transfer must turn
        # them off before exporting the dummy value, not after the export.
        result = subprocess.run(
            ["bash", "-evx", "-o", "pipefail", "-c", script],
            cwd=cwd or self.root,
            env=env or self.env,
            text=True,
            capture_output=True,
            timeout=10,
        )
        self.assertNotIn(SECRET, result.stdout + result.stderr)
        self.assertNotIn(WEBHOOK_SECRET, result.stdout + result.stderr)
        self.assertNotIn(KURA_SECRET, result.stdout + result.stderr)
        self.assertNotIn(SECRET_MARKER, result.stdout + result.stderr)
        self.assertFalse((self.root / "injected").exists())
        self.assertFalse((self.repo / "injected").exists())
        return result

    def test_actual_remote_upgrades_keep_value_data_and_deploy_order(self):
        cases = [
            (
                "deploy-prod.yml",
                "Upgrade backend",
                "prod.backend.docker-compose.yml",
                False,
                WEBHOOK_SECRET,
                f"UNRELATED=retained\nZENAO_STRIPE_SECRET_KEY={SECRET}\nZENAO_STRIPE_WEBHOOK_SECRET={WEBHOOK_SECRET}\nZENAO_KURA_API_KEY={KURA_SECRET}\nZENAO_PAID_EVENTS_ENABLED=true\n",
            ),
            (
                "deploy-prod.yml",
                "Upgrade backend",
                "prod.backend.docker-compose.yml",
                False,
                "",
                f"UNRELATED=retained\nZENAO_STRIPE_SECRET_KEY={SECRET}\nZENAO_KURA_API_KEY={KURA_SECRET}\nZENAO_PAID_EVENTS_ENABLED=true\n",
            ),
            (
                "deploy-staging.yml",
                "Upgrade services",
                "staging.docker-compose.yml",
                True,
                WEBHOOK_SECRET,
                f"UNRELATED=retained\nZENAO_STRIPE_SECRET_KEY={SECRET}\nZENAO_STRIPE_WEBHOOK_SECRET={WEBHOOK_SECRET}\nZENAO_PAID_EVENTS_ENABLED=true\nZENAO_IPFS_GATEWAY_URL=https://ipfs.staging.zenao.io\n",
            ),
            (
                "deploy-staging.yml",
                "Upgrade services",
                "staging.docker-compose.yml",
                True,
                "",
                f"UNRELATED=retained\nZENAO_STRIPE_SECRET_KEY={SECRET}\nZENAO_PAID_EVENTS_ENABLED=true\nZENAO_IPFS_GATEWAY_URL=https://ipfs.staging.zenao.io\n",
            ),
        ]
        for file, name, compose, starts_ipfs, webhook_value, expected_env in cases:
            with self.subTest(file=file, has_webhook=bool(webhook_value)):
                target = self.repo / "backend.env"
                target.write_text("UNRELATED=retained\nZENAO_STRIPE_SECRET_KEY=old\n")
                target.chmod(0o640)
                self.log.write_text("")
                block = step(file, name)
                self.assertIn("          debug: false\n", block)
                self.assertIn("          allenvs: false\n", block)
                script = transferred_script(
                    block,
                    literal(block, "script", 10),
                    {
                        "STRIPE_SECRET_KEY": SECRET,
                        "STRIPE_WEBHOOK_SECRET": webhook_value,
                        "KURA_API_KEY": KURA_SECRET,
                    },
                )
                result = self.execute(script)
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertEqual(target.read_text(), expected_env)
                self.assertEqual(stat.S_IMODE(target.stat().st_mode), 0o640)
                commands = self.log.read_text()
                self.assertNotIn(SECRET, commands)
                self.assertNotIn(WEBHOOK_SECRET, commands)
                self.assertNotIn(KURA_SECRET, commands)
                expected = [
                    f"docker compose -f {compose} up -d --wait otel-collector jaeger",
                    f"git restore {compose}",
                    f"docker compose -f {compose} up -d --build --wait --wait-timeout 120 backend",
                ] + ([f"docker compose -f {compose} up -d --wait ipfs"] if starts_ipfs else [])
                self.assertEqual([line.split("/bin/")[1] for line in commands.splitlines()], expected)

    def test_standalone_configuration_needs_no_new_remote_helper(self):
        (self.repo / "scripts/update-stripe-env.sh").unlink()
        block = step("configure-staging-stripe.yml", "Configure Stripe env vars")
        script = literal(block, "script", 10)
        script = transferred_script(block, script, {"PR_NUMBER": "123", "STRIPE_SECRET_KEY": SECRET})
        result = self.execute(script)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual((self.repo / "backend.env").read_text(), f"ZENAO_STRIPE_SECRET_KEY={SECRET}\nZENAO_PAID_EVENTS_ENABLED=true\nZENAO_APP_BASE_URL=https://deploy-preview-123--zenao.netlify.app\n")
        self.assertEqual(stat.S_IMODE((self.repo / "backend.env").stat().st_mode), 0o600)

    def test_symlink_target_is_not_overwritten(self):
        outside = self.root / "outside.env"
        outside.write_text("UNRELATED=retained\n")
        (self.repo / "backend.env").symlink_to(outside)
        result = self.execute("sh scripts/update-stripe-env.sh", cwd=self.repo)
        self.assertNotEqual(result.returncode, 0)
        self.assertEqual(outside.read_text(), "UNRELATED=retained\n")
        self.assertTrue((self.repo / "backend.env").is_symlink())

    def test_prod_validates_both_credentials_before_maintenance(self):
        workflow = (WORKFLOWS / "deploy-prod.yml").read_text()
        self.assertLess(
            workflow.index("name: Validate Stripe and Kura credentials"),
            workflow.index("name: Enable maintenance mode"),
        )
        script = literal(step("deploy-prod.yml", "Validate Stripe and Kura credentials"), "run", 8)
        self.assertNotIn("${{ secrets.", script)
        # The Kura key travels in a header on stdin, never in argv.
        self.stub("curl", 'test "$1" = -q || exit 9\ncase "$*" in *"$KURA_API_KEY"*) exit 12;; esac\nheaders=$(cat)\ncase "$headers" in *"Bearer $KURA_API_KEY"*) ;; *) exit 10;; esac\nexit "${FIXTURE_CURL_EXIT:-0}"\n')
        self.assertEqual(self.execute(script).returncode, 0)
        refused = self.execute(script, env=dict(self.env, FIXTURE_CURL_EXIT="22"))
        self.assertNotEqual(refused.returncode, 0)
        for name in ["STRIPE_SECRET_KEY", "KURA_API_KEY"]:
            for value in ["", "line1\nline2", "line1\rline2"]:
                with self.subTest(name=name, value_kind=repr(value)):
                    result = self.execute(script, env=dict(self.env, **{name: value}))
                    self.assertNotEqual(result.returncode, 0)
        for value in ["line1\nline2", "line1\rline2"]:
            with self.subTest(name="STRIPE_WEBHOOK_SECRET", value_kind=repr(value)):
                result = self.execute(script, env=dict(self.env, STRIPE_WEBHOOK_SECRET=value))
                self.assertNotEqual(result.returncode, 0)
        self.assertEqual(self.execute(script, env=dict(self.env, STRIPE_WEBHOOK_SECRET="")).returncode, 0)

        staging_workflow = (WORKFLOWS / "deploy-staging.yml").read_text()
        self.assertLess(
            staging_workflow.index("name: Validate Stripe credential"),
            staging_workflow.index("name: Enable maintenance mode"),
        )
        staging_script = literal(step("deploy-staging.yml", "Validate Stripe credential"), "run", 8)
        self.assertNotIn("${{ secrets.", staging_script)
        self.assertEqual(self.execute(staging_script, env=dict(self.env, STRIPE_WEBHOOK_SECRET="")).returncode, 0)
        self.assertEqual(self.execute(staging_script, env=self.env).returncode, 0)
        for value in ["", "line1\nline2", "line1\rline2"]:
            with self.subTest(staging_name="STRIPE_SECRET_KEY", value_kind=repr(value)):
                self.assertNotEqual(self.execute(staging_script, env=dict(self.env, STRIPE_SECRET_KEY=value)).returncode, 0)
        for value in ["line1\nline2", "line1\rline2"]:
            with self.subTest(staging_name="STRIPE_WEBHOOK_SECRET", value_kind=repr(value)):
                self.assertNotEqual(self.execute(staging_script, env=dict(self.env, STRIPE_WEBHOOK_SECRET=value)).returncode, 0)

    def test_helper_refuses_bad_names_and_keeps_original(self):
        target = self.repo / "backend.env"
        original = "UNRELATED=retained\nZENAO_KURA_API_KEY=old\nZENAO_KURA_API_KEY=duplicate\n"
        for args in ["", "ZENAO_KURA_API_KEY", "ZENAO_KURA_API_KEY 'KURA API KEY'", "'A=B' KURA_API_KEY", "1A KURA_API_KEY"]:
            with self.subTest(args=args):
                target.write_text(original)
                result = self.execute(f"sh scripts/update-backend-env.sh {args}", cwd=self.repo)
                self.assertNotEqual(result.returncode, 0)
                self.assertEqual(target.read_text(), original)
        result = self.execute("sh scripts/update-backend-env.sh ZENAO_KURA_API_KEY KURA_API_KEY", cwd=self.repo)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(target.read_text(), f"UNRELATED=retained\nZENAO_KURA_API_KEY={KURA_SECRET}\n")

    def test_invalid_or_failed_write_keeps_original_and_stops_docker(self):
        target = self.repo / "backend.env"
        original = "UNRELATED=retained\nZENAO_STRIPE_SECRET_KEY=old\n"
        block = step("deploy-prod.yml", "Upgrade backend")
        for name, value in [
            (name, value)
            for name in ["STRIPE_SECRET_KEY", "KURA_API_KEY"]
            for value in ["", "line1\nline2", "line1\rline2"]
        ] + [
            ("STRIPE_WEBHOOK_SECRET", "line1\nline2"),
            ("STRIPE_WEBHOOK_SECRET", "line1\rline2"),
        ]:
            with self.subTest(name=name, value_kind=repr(value)):
                target.write_text(original)
                self.log.write_text("")
                values = {"STRIPE_SECRET_KEY": SECRET, "STRIPE_WEBHOOK_SECRET": WEBHOOK_SECRET, "KURA_API_KEY": KURA_SECRET, name: value}
                script = transferred_script(block, literal(block, "script", 10), values)
                result = self.execute(script)
                self.assertNotEqual(result.returncode, 0)
                self.assertEqual(target.read_text(), original)
                self.assertEqual(self.log.read_text(), "")
                self.assertEqual(list(self.repo.glob("backend.env.tmp.*")), [])
        # Force the data-writing awk invocation to fail, after validation/copy.
        real_awk = shutil.which("awk")
        self.stub("awk", f'if [ "$#" -eq 1 ]; then exec {shlex.quote(real_awk)} "$@"; fi\nexit 7\n')
        target.write_text(original)
        result = self.execute(
            transferred_script(block, literal(block, "script", 10), {"STRIPE_SECRET_KEY": SECRET, "STRIPE_WEBHOOK_SECRET": WEBHOOK_SECRET, "KURA_API_KEY": KURA_SECRET})
        )
        self.assertNotEqual(result.returncode, 0)
        self.assertEqual(target.read_text(), original)
        self.assertEqual(list(self.repo.glob("backend.env.tmp.*")), [])

    def test_backup_and_atlas_receive_secrets_without_source_or_argv(self):
        for file, environment in [("deploy-prod.yml", "prod"), ("deploy-staging.yml", "staging")]:
            with self.subTest(file=file):
                # These local substitutes inspect inputs but log only booleans.
                self.stub("curl", 'test "$1" = -q || exit 9\ncase "$*" in *"$TURSO_API_TOKEN"*) exit 12;; esac\ncase "$*" in *"--output /dev/null"*) ;; *) exit 13;; esac\nheaders=$(cat)\ncase "$headers" in *"$TURSO_API_TOKEN"*) ;; *) exit 10;; esac\nexit "${FIXTURE_CURL_EXIT:-0}"\n')
                # Even a tool that echoes its full token-bearing URL on failure
                # must not leak that output through the workflow.
                self.stub("atlas", 'test -n "$TURSO_TOKEN" || exit 11\ncase "$*" in *"$TURSO_TOKEN"*) exit 12;; esac\nprintf "%s\\n" "$TURSO_TOKEN"\nprintf "%s\\n" "$TURSO_TOKEN" >&2\nexit "${FIXTURE_ATLAS_EXIT:-0}"\n')
                env = dict(self.env, TURSO_API_TOKEN=SECRET, TURSO_TOKEN=SECRET)
                for name in ["Backup DB", "Migrate DB"]:
                    block = step(file, name)
                    script = literal(block, "run", 8).replace("${{ steps.date.outputs.date }}", "fixture-date")
                    self.assertNotIn("${{ secrets.", script)
                    result = self.execute(script, env=env)
                    self.assertEqual(result.returncode, 0, result.stderr)
                    failed = dict(env, FIXTURE_CURL_EXIT="7", FIXTURE_ATLAS_EXIT="7")
                    result = self.execute(script, env=failed)
                    self.assertNotEqual(result.returncode, 0)

    def test_post_migration_rollback_stays_fail_closed(self):
        for file, compose in [
            ("deploy-prod.yml", "prod.backend.docker-compose.yml"),
            ("deploy-staging.yml", "staging.docker-compose.yml"),
        ]:
            with self.subTest(file=file):
                migrate = step(file, "Migrate DB")
                self.assertIn("        id: migrate\n", migrate)
                rollback = step(file, "Rollback maintenance on deployment failure")
                self.assertIn("steps.migrate.outcome != 'success'", rollback)

                maint_script = (
                    literal(step(file, "Enable maintenance mode"), "script", 10)
                    .replace("${{ github.run_id }}", "1001")
                    .replace("${{ github.run_attempt }}", "2")
                    .replace("${{ github.sha }}", "deadbeef")
                )
                rollback_script = (
                    literal(rollback, "script", 10)
                    .replace("${{ github.run_id }}", "1001")
                    .replace("${{ github.run_attempt }}", "2")
                )

                # Stub git, docker, and yq to simulate maintenance mode state on retry.
                self.stub(
                    "git",
                    f'if [ "$1" = "rev-parse" ]; then echo "prevsha"; exit 0; fi\n'
                    f'if [ "$1" = "restore" ] && [ "$2" = "{compose}" ]; then printf "services:\\n  backend:\\n    image: zenao-backend:latest\\n" > "{compose}"; exit 0; fi\n'
                    f'exit 0\n',
                )
                self.stub(
                    "yq",
                    'for target in "$@"; do :; done\n'
                    'case "$*" in *--maintenance*) printf "services:\\n  backend:\\n    command: --maintenance\\n    image: zenao-backend:latest\\n" > "$target" ;; esac\n',
                )

                compose_path = self.repo / compose

                # Case A: Clean container and compose before Run 2 -> rollback restores normal mode.
                self.stub(
                    "docker",
                    'if [ "$1" = "compose" ] && [ "$4" = "ps" ]; then echo "cid-1"; exit 0; fi\n'
                    'if [ "$1" = "inspect" ]; then\n'
                    '  case "$*" in *".Image"*) echo "sha256:old";; *".Config.Image"*) echo "zenao-backend:latest";; *".Config.Cmd"*) echo "start";; esac; exit 0; fi\n'
                    'exit 0\n',
                )
                compose_path.write_text("services:\n  backend:\n    image: zenao-backend:latest\n")
                self.assertEqual(self.execute(maint_script).returncode, 0)
                self.assertFalse((self.repo / ".deploy-1001-2.prev-maintenance").exists())
                self.assertEqual(self.execute(rollback_script).returncode, 0)
                self.assertNotIn("--maintenance", compose_path.read_text())

                # Case B: Compose file has --maintenance (container does not) -> rollback preserves --maintenance.
                compose_path.write_text("services:\n  backend:\n    command: --maintenance\n    image: zenao-backend:latest\n")
                self.assertEqual(self.execute(maint_script).returncode, 0)
                self.assertTrue((self.repo / ".deploy-1001-2.prev-maintenance").exists())
                self.assertEqual(self.execute(rollback_script).returncode, 0)
                self.assertIn("--maintenance", compose_path.read_text())

                # Case C: Compose file is clean, container inspect reports [--maintenance] -> rollback preserves --maintenance.
                self.stub(
                    "docker",
                    'if [ "$1" = "compose" ] && [ "$4" = "ps" ]; then echo "cid-1"; exit 0; fi\n'
                    'if [ "$1" = "inspect" ]; then\n'
                    '  case "$*" in *".Image"*) echo "sha256:old";; *".Config.Image"*) echo "zenao-backend:latest";; *".Config.Cmd"*) echo "[--maintenance]";; esac; exit 0; fi\n'
                    'exit 0\n',
                )
                compose_path.write_text("services:\n  backend:\n    image: zenao-backend:latest\n")
                self.assertEqual(self.execute(maint_script).returncode, 0)
                self.assertTrue((self.repo / ".deploy-1001-2.prev-maintenance").exists())
                self.assertEqual(self.execute(rollback_script).returncode, 0)
                self.assertIn("--maintenance", compose_path.read_text())


# The key's name in any case (expressions ignore case), or the secrets context
# used other than as `secrets.<name>`: index syntax, `toJSON(secrets)`,
# `secrets.*`. A guard against a forgotten environment, not a security
# boundary: the environment's protection rules are that boundary.
USES_PROD_SSH_KEY = re.compile(r"(?i)prod_ssh_key|\bsecrets\b(?!\s*(?:\.\s*[a-z_]|:))")
REQUIRES_PRODUCTION = re.compile(
    r"(?m)^    environment:(?: Production| *\n      name: Production)[ \t]*(?:#.*)?$"
)


def jobs(file):
    """Split a workflow's top-level jobs without installing a YAML dependency.

    actionlint separately validates YAML. Fail closed on any layout this
    splitter does not understand, and return the text outside the jobs too.
    """
    lines = (WORKFLOWS / file).read_text().replace("\r\n", "\n").splitlines(keepends=True)
    starts = [i for i, line in enumerate(lines) if re.match(r"jobs:[ \t]*(?:#.*)?$", line)]
    if len(starts) != 1:
        raise AssertionError(f"Expected one top-level jobs key: {file}")
    outside = lines[: starts[0] + 1]
    found, name = {}, None
    for line in lines[starts[0] + 1 :]:
        # A comment-like line may sit in a block scalar, where expressions
        # are still expanded: keep it in the current job, skip only for layout.
        if not line.strip() or line.lstrip().startswith("#"):
            if name is None:
                outside.append(line)
            else:
                found[name] += line
            continue
        if re.match(r"   (?! )", line):
            raise AssertionError(f"Unexpected indentation in {file}: {line!r}")
        if not line.startswith(" "):
            name = None
        elif not line.startswith("   "):
            match = re.match(r"  ([A-Za-z_][A-Za-z0-9_-]*):[ \t]*(?:#.*)?$", line)
            if not match or match.group(1) in found:
                raise AssertionError(f"Unexpected job header in {file}: {line!r}")
            name = match.group(1)
            found[name] = ""
            continue
        if name is None:
            outside.append(line)
        else:
            found[name] += line
    return found, "".join(outside)


class ProductionEnvironmentTest(unittest.TestCase):
    def test_every_job_using_the_prod_ssh_key_requires_production(self):
        users = []
        for path in sorted(WORKFLOWS.glob("*.y*ml")):
            found, outside = jobs(path.name)
            with self.subTest(file=path.name):
                self.assertNotRegex(outside, USES_PROD_SSH_KEY)
            for job, block in found.items():
                if not USES_PROD_SSH_KEY.search(block):
                    continue
                users.append(f"{path.name}/{job}")
                with self.subTest(job=f"{path.name}/{job}"):
                    self.assertRegex(block, REQUIRES_PRODUCTION)
        self.assertIn("deploy-prod.yml/deploy-prod", users)
        self.assertIn("emergency-clear-maintenance.yml/clear-maintenance-prod", users)

if __name__ == "__main__":
    unittest.main()
