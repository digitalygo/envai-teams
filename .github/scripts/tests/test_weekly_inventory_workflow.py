import os
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

import yaml


REPOSITORY_ROOT = Path(__file__).resolve().parents[3]
WORKFLOW_PATH = REPOSITORY_ROOT / ".github" / "workflows" / "weekly-vulnerability-monitoring.yml"
SCRIPTS_DIR = REPOSITORY_ROOT / ".github" / "scripts"
sys.path.insert(0, str(SCRIPTS_DIR))

from trivy_inventory import SYFT_SCHEMA_VERSION, SYFT_VERSION


SYFT_VERSION_PIN = "v1.58.0"
SYFT_SHA256 = "8bf6b1b9f1cd0b9eaca595f8f4b45f5d2815850a5b0f78d31fac0023772d24e8"
COMPONENT_CATALOGERS = {
    "control-plane": [
        "dpkg-db-cataloger",
        "php-composer-installed-cataloger",
    ],
    "execution-plane": [
        "apk-db-cataloger",
        "go-module-binary-cataloger",
    ],
    "edge": [
        "apk-db-cataloger",
        "go-module-binary-cataloger",
    ],
    "console": [
        "apk-db-cataloger",
        "go-module-binary-cataloger",
    ],
}


def workflow_step(step_id):
    workflow = yaml.safe_load(WORKFLOW_PATH.read_text(encoding="utf-8"))
    return next(
        step for step in workflow["jobs"]["scan"]["steps"]
        if step.get("id") == step_id
    )


def workflow_text():
    return WORKFLOW_PATH.read_text(encoding="utf-8")


class PinnedInventoryToolTests(unittest.TestCase):
    def test_workflow_pins_verified_syft_release_and_checksum_without_cache(self):
        text = workflow_text()
        workflow = yaml.safe_load(text)
        steps = workflow["jobs"]["scan"]["steps"]
        install = next(step for step in steps if step.get("name") == "Install pinned independent inventory tool")
        self.assertEqual(install["env"]["SYFT_VERSION"], SYFT_VERSION_PIN)
        self.assertEqual(f"v{SYFT_VERSION}", SYFT_VERSION_PIN)
        self.assertEqual(install["env"]["SYFT_SHA256"], SYFT_SHA256)
        self.assertEqual(len(SYFT_SHA256), 64)
        script = install["run"]
        self.assertIn(
            "https://github.com/anchore/syft/releases/download/${SYFT_VERSION}/"
            "syft_${SYFT_VERSION#v}_linux_amd64.tar.gz",
            script,
        )
        self.assertIn("--proto '=https'", script)
        self.assertIn("--tlsv1.2", script)
        self.assertIn('sha256sum -c -', script)
        self.assertIn("tar -xzf \"$archive\" -C \"$TEAMS_SCRATCH/inventory-tools\" syft", script)
        self.assertIn('"version":[[:space:]]*"1\\.58\\.0"', script)
        self.assertNotIn("actions/cache", text)
        self.assertNotIn("cache: 'true'", text)
        self.assertNotIn("continue-on-error", install)
        self.assertEqual(SYFT_SCHEMA_VERSION, "16.1.13")

    def test_install_step_rejects_checksum_mismatch_before_exposing_syft(self):
        install = next(
            step for step in yaml.safe_load(workflow_text())["jobs"]["scan"]["steps"]
            if step.get("name") == "Install pinned independent inventory tool"
        )
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            bin_dir = root / "bin"
            bin_dir.mkdir()
            fake_uname = bin_dir / "uname"
            fake_uname.write_text(
                "#!/usr/bin/env bash\n"
                "case \"$1\" in\n"
                "  -s) echo Linux ;;\n"
                "  -m) echo x86_64 ;;\n"
                "  *) echo Linux ;;\n"
                "esac\n",
                encoding="utf-8",
            )
            fake_uname.chmod(0o755)
            fake_curl = bin_dir / "curl"
            fake_curl.write_text(
                "#!/usr/bin/env bash\n"
                "set -euo pipefail\n"
                "out=''\n"
                "while [ $# -gt 0 ]; do\n"
                "  case \"$1\" in\n"
                "    -o) out=\"$2\"; shift 2 ;;\n"
                "    *) shift ;;\n"
                "  esac\n"
                "done\n"
                "printf 'synthetic-wrong-archive' > \"$out\"\n",
                encoding="utf-8",
            )
            fake_curl.chmod(0o755)
            scratch = root / "scratch"
            (scratch / "inventory-tools").mkdir(parents=True)
            env = {
                "PATH": f"{bin_dir}:{os.environ['PATH']}",
                "TEAMS_SCRATCH": str(scratch),
                "SYFT_VERSION": install["env"]["SYFT_VERSION"],
                "SYFT_SHA256": install["env"]["SYFT_SHA256"],
            }
            proc = subprocess.run(
                ["bash", "-euo", "pipefail", "-c", install["run"]],
                env=env,
                capture_output=True,
                text=True,
                timeout=10,
                check=False,
            )
            self.assertNotEqual(proc.returncode, 0)
            self.assertFalse((scratch / "inventory-tools" / "syft").exists())


class InventoryScanWiringTests(unittest.TestCase):
    def test_inventory_scan_is_digest_bound_remote_static_and_sufficient(self):
        workflow = yaml.safe_load(workflow_text())
        steps = workflow["jobs"]["scan"]["steps"]
        inventory = next(step for step in steps if step.get("id") == "inventory")
        script = inventory["run"]
        self.assertEqual(inventory["env"]["REFERENCE"], "${{ steps.resolve.outputs.reference }}")
        self.assertEqual(inventory["env"]["DIGEST"], "${{ steps.resolve.outputs.digest }}")
        self.assertEqual(inventory["env"]["COMPONENT"], "${{ matrix.component }}")
        self.assertIn("--platform linux/amd64", script)
        self.assertIn('"registry:$REFERENCE"', script)
        self.assertIn('--output "syft-json=$TEAMS_SCRATCH/reports/syft.json"', script)
        self.assertIn(" -q \\", script)
        self.assertIn('SYFT_CACHE_DIR="$TEAMS_SCRATCH/syft" SYFT_CACHE_TTL=0', script)
        self.assertNotIn("$IMAGE:$CHANNEL", script)
        self.assertNotIn("docker run", script)
        self.assertNotIn("podman", script)
        self.assertNotIn("continue-on-error", inventory)
        for cataloger in set(value for values in COMPONENT_CATALOGERS.values() for value in values):
            self.assertIn(cataloger, script)
        self.assertLess(
            text_index(workflow_text(), "id: identity"),
            text_index(workflow_text(), "id: inventory"),
        )
        self.assertLess(
            text_index(workflow_text(), "id: scan"),
            text_index(workflow_text(), "id: inventory"),
        )
        self.assertLess(
            text_index(workflow_text(), "id: inventory"),
            text_index(workflow_text(), "id: evaluate"),
        )

    def test_inventory_scan_shell_wires_component_catalogers_and_cache(self):
        inventory = workflow_step("inventory")
        script = inventory["run"]
        digest = "sha256:" + "1" * 64
        for component, expected_catalogers in COMPONENT_CATALOGERS.items():
            with self.subTest(component=component):
                with tempfile.TemporaryDirectory() as temp:
                    root = Path(temp)
                    scratch = root / "scratch"
                    tools = scratch / "inventory-tools"
                    reports = scratch / "reports"
                    tools.mkdir(parents=True)
                    reports.mkdir()
                    args_log = root / "args.txt"
                    env_log = root / "env.txt"
                    syft = tools / "syft"
                    syft.write_text(
                        "#!/usr/bin/env bash\n"
                        "set -euo pipefail\n"
                        "printf '%s\\n' \"$@\" > \"$ARGS_LOG\"\n"
                        "printf '%s|%s\\n' \"${SYFT_CACHE_DIR:-}\" \"${SYFT_CACHE_TTL:-}\" > \"$ENV_LOG\"\n"
                        "for arg in \"$@\"; do\n"
                        "  case \"$arg\" in\n"
                        "    syft-json=*) printf '{\"ok\":true}\\n' > \"${arg#syft-json=}\" ;;\n"
                        "  esac\n"
                        "done\n",
                        encoding="utf-8",
                    )
                    syft.chmod(0o755)
                    reference = f"ghcr.io/digitalygo/envai-teams-{component}@{digest}"
                    env = {
                        "PATH": os.environ["PATH"],
                        "TEAMS_SCRATCH": str(scratch),
                        "COMPONENT": component,
                        "REFERENCE": reference,
                        "DIGEST": digest,
                        "ARGS_LOG": str(args_log),
                        "ENV_LOG": str(env_log),
                    }
                    proc = subprocess.run(
                        ["bash", "-euo", "pipefail", "-c", script],
                        env=env,
                        capture_output=True,
                        text=True,
                        timeout=10,
                        check=False,
                    )
                    self.assertEqual(proc.returncode, 0, proc.stdout + proc.stderr)
                    args = args_log.read_text(encoding="utf-8").splitlines()
                    self.assertEqual(args[0], "scan")
                    self.assertEqual(args[args.index("--platform") + 1], "linux/amd64")
                    catalogers = [
                        args[index + 1]
                        for index, value in enumerate(args)
                        if value == "--override-default-catalogers"
                    ]
                    self.assertEqual(catalogers, expected_catalogers)
                    self.assertEqual(args[args.index("-q") + 1], f"registry:{reference}")
                    output = args[args.index("--output") + 1]
                    self.assertEqual(output, f"syft-json={reports / 'syft.json'}")
                    self.assertTrue((reports / "syft.json").is_file())
                    self.assertEqual(
                        env_log.read_text(encoding="utf-8").strip(),
                        f"{scratch / 'syft'}|0",
                    )
                    for tag in (":latest", ":beta", ":alpha"):
                        self.assertNotIn(tag, " ".join(args))
                    self.assertNotIn("$IMAGE", " ".join(args))

    def test_inventory_scan_shell_fails_closed_on_wrong_digest_or_reference(self):
        inventory = workflow_step("inventory")
        script = inventory["run"]
        digest = "sha256:" + "2" * 64
        other_digest = "sha256:" + "3" * 64
        reference = f"ghcr.io/digitalygo/envai-teams-edge@{digest}"
        for label, component, ref, digest_value in (
            ("wrong digest suffix", "edge", reference, other_digest),
            ("wrong component", "console", reference, digest),
            ("tag reference", "edge", "ghcr.io/digitalygo/envai-teams-edge:latest", digest),
            ("malformed digest", "edge", reference, "sha256:short"),
        ):
            with self.subTest(label=label):
                with tempfile.TemporaryDirectory() as temp:
                    root = Path(temp)
                    scratch = root / "scratch"
                    tools = scratch / "inventory-tools"
                    reports = scratch / "reports"
                    tools.mkdir(parents=True)
                    reports.mkdir()
                    args_log = root / "args.txt"
                    syft = tools / "syft"
                    syft.write_text(
                        "#!/usr/bin/env bash\n"
                        "touch \"$ARGS_LOG\"\n",
                        encoding="utf-8",
                    )
                    syft.chmod(0o755)
                    env = {
                        "PATH": os.environ["PATH"],
                        "TEAMS_SCRATCH": str(scratch),
                        "COMPONENT": component,
                        "REFERENCE": ref,
                        "DIGEST": digest_value,
                        "ARGS_LOG": str(args_log),
                    }
                    proc = subprocess.run(
                        ["bash", "-euo", "pipefail", "-c", script],
                        env=env,
                        capture_output=True,
                        text=True,
                        timeout=10,
                        check=False,
                    )
                    self.assertNotEqual(proc.returncode, 0)
                    self.assertFalse(args_log.exists())

    def test_inventory_report_stays_private_and_evaluator_binds_it(self):
        text = workflow_text()
        workflow = yaml.safe_load(text)
        scan = workflow["jobs"]["scan"]
        uploads = [
            step for step in scan["steps"]
            if "actions/upload-artifact@" in step.get("uses", "")
        ]
        self.assertEqual(len(uploads), 2)
        for step in uploads:
            self.assertNotIn("syft", step["with"]["path"])
            self.assertNotIn("syft-cache", step["with"]["path"])
        raw = next(step for step in uploads if step["with"]["name"].startswith("vulnerabilities-"))
        self.assertEqual(
            raw["if"],
            "always() && github.event.repository.private && steps.scan.outcome == 'success'",
        )
        evaluate = next(step for step in scan["steps"] if step.get("id") == "evaluate")
        self.assertEqual(evaluate["env"]["DIGEST"], "${{ steps.resolve.outputs.digest }}")
        self.assertIn('--inventory-report "$TEAMS_SCRATCH/reports/syft.json"', evaluate["run"])
        self.assertIn('--inventory-digest "$DIGEST"', evaluate["run"])
        self.assertNotIn("continue-on-error", evaluate)


def text_index(text, marker):
    return text.index(marker)


if __name__ == "__main__":
    unittest.main()
