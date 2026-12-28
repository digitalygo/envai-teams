import os
import re
import subprocess
import tempfile
import textwrap
import unittest

import yaml
from pathlib import Path

REPOSITORY_ROOT = Path(__file__).resolve().parents[3]
WORKFLOWS_DIR = REPOSITORY_ROOT / ".github" / "workflows"
LOCAL_BUILD_ACTION = REPOSITORY_ROOT / ".github/actions/build-scan-local/action.yml"
WORKFLOW_FILES = (
    "control-plane-ci.yml",
    "console-ci.yml",
    "docker-publish-staged.yml",
    "execution-plane-ci.yml",
    "release-automation-ci.yml",
    "release.yml",
    "trigger-build.yml",
)
PROTECTED_SECURITY_WORKFLOW_FILES = (
    "weekly-vulnerability-monitoring.yml",
    "weekly-vulnerability-scan-leg.yml",
)
RUNNER_LABEL_COUNTS = {
    "control-plane-ci.yml": 2,
    "console-ci.yml": 1,
    "docker-publish-staged.yml": 4,
    "execution-plane-ci.yml": 3,
    "release-automation-ci.yml": 2,
    "release.yml": 1,
    "trigger-build.yml": 1,
}
SETUP_GO_BLOCK_COUNTS = {
    "control-plane-ci.yml": 0,
    "console-ci.yml": 0,
    "docker-publish-staged.yml": 1,
    "execution-plane-ci.yml": 3,
    "release-automation-ci.yml": 0,
    "release.yml": 0,
    "trigger-build.yml": 0,
}
PINNED_RUNNER = "ubuntu-24.04"
GO_VERSION_FILE = "apps/execution-plane/go.mod"
GO_SUM_FILE = "apps/execution-plane/go.sum"
TRIVY_INSTALLER = REPOSITORY_ROOT / ".github/scripts/install-release-trivy.sh"
SECRET_SCANNER = REPOSITORY_ROOT / ".github/scripts/docker-secret-scan.py"
TRIVY_ARCHIVE_SHA = "c6e65abddb348e25f10549df887045629cf28cc72453cd1c63acb717316b3f3f"
TRIVY_CLI_VERSION = "0.75.0"
TRIVY_IGNORE_FILES = (".trivyignore", ".trivyignore.yaml", "trivy.yaml", "trivy.yml", "trivy-secret.yaml")
PUBLISH_VULNERABILITY_SCAN_FORBIDDEN = (
    "Scan vulnerabilities",
    "id: vuln",
    "steps.vuln",
    "scanners: vuln",
    "vuln-type: os,library",
    "severity: HIGH,CRITICAL",
    "ignore-unfixed: true",
)
SECRET_SCAN_REQUIRED = (
    "id: secret",
    "DIGEST: ${{ steps.verified.outputs.digest }}",
    "OCI_LAYOUT: ${{ steps.paths.outputs.layout }}",
    'python3 "$GITHUB_ACTION_PATH/../../scripts/docker-secret-scan.py"',
    '--component "$COMPONENT" --layout "$OCI_LAYOUT" --digest "$DIGEST" --scratch "$OCI_ROOT"',
    'exit "$result"',
)



def read_workflow(name: str, directory: Path = WORKFLOWS_DIR) -> str:
    return (directory / name).read_text(encoding="utf-8")


def runner_labels(text: str) -> list[str]:
    return re.findall(r"^\s*runs-on:\s*(\S+)\s*$", text, re.MULTILINE)


def runner_violations(path: Path) -> list[str]:
    text = path.read_text(encoding="utf-8")
    violations: list[str] = []
    labels = runner_labels(text)
    if not labels:
        violations.append(f"{path.name}: no runs-on label found")
    if "ubuntu-latest" in text:
        violations.append(f"{path.name}: ubuntu-latest label present")
    for label in labels:
        if label != PINNED_RUNNER:
            violations.append(f"{path.name}: runner label {label} is not {PINNED_RUNNER}")
    return violations


def setup_go_blocks(text: str) -> list[str]:
    blocks: list[str] = []
    current: list[str] = []
    for line in text.splitlines():
        if "uses: actions/setup-go@" in line:
            if current:
                blocks.append("\n".join(current))
            current = [line]
            continue
        if not current:
            continue
        if line.strip() and not line.startswith("        "):
            blocks.append("\n".join(current))
            current = []
            continue
        current.append(line)
    if current:
        blocks.append("\n".join(current))
    return blocks


def setup_go_cache_violations(path: Path) -> list[str]:
    text = path.read_text(encoding="utf-8")
    violations: list[str] = []
    blocks = setup_go_blocks(text)
    for index, block in enumerate(blocks, start=1):
        if f"go-version-file: {GO_VERSION_FILE}" not in block:
            violations.append(f"{path.name}: setup-go step {index} lacks canonical {GO_VERSION_FILE}")
        if f"cache-dependency-path: {GO_SUM_FILE}" not in block:
            violations.append(f"{path.name}: setup-go step {index} lacks canonical {GO_SUM_FILE}")
    if not (REPOSITORY_ROOT / GO_VERSION_FILE).is_file():
        violations.append(f"repository is missing {GO_VERSION_FILE}")
    if not (REPOSITORY_ROOT / GO_SUM_FILE).is_file():
        violations.append(f"repository is missing {GO_SUM_FILE}")
    return violations


def trivy_pin_violations(path: Path) -> list[str]:
    text = path.read_text(encoding="utf-8")
    required = (
        "https://github.com/aquasecurity/trivy/releases/download/v0.75.0/trivy_0.75.0_Linux-64bit.tar.gz",
        TRIVY_ARCHIVE_SHA,
        "sha256sum --check",
        "Version: 0.75.0",
    )
    return [f"{path.name}: missing pinned scanner identity/check {item}" for item in required if item not in text]


def scan_step_blocks(text: str) -> dict[str, str]:
    blocks: dict[str, str] = {}
    for name in ("Scan secrets",):
        match = re.search(
            rf"(?m)^ +(?:- name: {re.escape(name)})\n([\s\S]*?)(?=\n +- name: |\Z)",
            text,
        )
        if match is not None:
            blocks[name] = match.group(0)
    return blocks


def scan_gate_violations(path: Path) -> list[str]:
    text = path.read_text(encoding="utf-8")
    violations: list[str] = []
    blocks = scan_step_blocks(text)
    block = blocks.get("Scan secrets")
    if block is None:
        violations.append(f"{path.name}: missing step Scan secrets")
    else:
        for token in SECRET_SCAN_REQUIRED:
            if token not in block:
                violations.append(f"{path.name}: Scan secrets is missing {token}")
        if "continue-on-error" in block or "if:" in block:
            violations.append(f"{path.name}: Scan secrets must run unconditionally and fail the job")
    for token in (*PUBLISH_VULNERABILITY_SCAN_FORBIDDEN, "cache-to:", "cache-from:", "actions/upload-artifact", "aquasecurity/trivy-action@"):
        if token in text:
            violations.append(f"{path.name}: publish workflow must not contain vulnerability scan token {token}")
    return violations


def extract_job_block(text: str, job_name: str) -> str:
    collected: list[str] = []
    inside = False
    for line in text.splitlines():
        if line.startswith(f"  {job_name}:"):
            inside = True
            collected.append(line)
            continue
        if inside:
            if re.match(r"^  [a-z0-9_-]+:", line):
                break
            collected.append(line)
    if not collected:
        raise ValueError(f"job {job_name} not found")
    return "\n".join(collected)


def workflow_section(text: str, key: str) -> str:
    collected: list[str] = []
    inside = False
    for line in text.splitlines():
        if not inside:
            if line.startswith(f"{key}:"):
                inside = True
                collected.append(line)
            continue
        if line and not line[0].isspace():
            break
        collected.append(line)
    return "\n".join(collected).strip()


def job_names(text: str) -> list[str]:
    return re.findall(r"(?m)^  ([a-z0-9_-]+):$", workflow_section(text, "jobs"))


class TestRunnerLabels(unittest.TestCase):
    def test_all_workflow_jobs_pin_ubuntu_24_04(self):
        total = 0
        for name in WORKFLOW_FILES:
            self.assertEqual([], runner_violations(WORKFLOWS_DIR / name), name)
            labels = runner_labels(read_workflow(name))
            self.assertEqual(RUNNER_LABEL_COUNTS[name], len(labels), name)
            total += len(labels)
        for name in PROTECTED_SECURITY_WORKFLOW_FILES:
            path = WORKFLOWS_DIR / name
            self.assertEqual([], runner_violations(path), name)
            self.assertNotRegex(path.read_text(encoding="utf-8"), r"self-hosted|ci-contabo")
            total += len(runner_labels(read_workflow(name)))
        self.assertEqual(16, total)

    def test_no_workflow_uses_ubuntu_latest(self):
        for name in WORKFLOW_FILES + PROTECTED_SECURITY_WORKFLOW_FILES:
            self.assertNotIn("ubuntu-latest", read_workflow(name), name)

    def test_workflow_directory_contains_only_the_owned_files(self):
        discovered = sorted(path.name for path in WORKFLOWS_DIR.glob("*.yml"))
        self.assertEqual(sorted(WORKFLOW_FILES + PROTECTED_SECURITY_WORKFLOW_FILES), discovered)


class TestSetupGoCache(unittest.TestCase):
    def test_setup_go_steps_are_confined_to_go_and_docker_jobs(self):
        counts = {name: len(setup_go_blocks(read_workflow(name))) for name in WORKFLOW_FILES}
        self.assertEqual(SETUP_GO_BLOCK_COUNTS, counts)
        self.assertEqual(4, sum(counts.values()))

    def test_every_setup_go_step_declares_canonical_monorepo_cache(self):
        for name in WORKFLOW_FILES:
            self.assertEqual([], setup_go_cache_violations(WORKFLOWS_DIR / name), name)
            for block in setup_go_blocks(read_workflow(name)):
                self.assertIn(f"go-version-file: {GO_VERSION_FILE}", block, name)
                self.assertIn(f"cache-dependency-path: {GO_SUM_FILE}", block, name)

    def test_docker_publish_crane_jobs_declare_canonical_cache(self):
        text = read_workflow("docker-publish-staged.yml")
        for job in ("promote",):
            blocks = setup_go_blocks(extract_job_block(text, job))
            self.assertEqual(1, len(blocks), job)
            self.assertIn(f"go-version-file: {GO_VERSION_FILE}", blocks[0], job)
            self.assertIn(f"cache-dependency-path: {GO_SUM_FILE}", blocks[0], job)

    def test_cache_targets_exist_in_a_monorepo_checkout(self):
        self.assertTrue((REPOSITORY_ROOT / GO_VERSION_FILE).is_file())
        self.assertTrue((REPOSITORY_ROOT / GO_SUM_FILE).is_file())
        self.assertTrue((REPOSITORY_ROOT / ".github" / "workflows" / "execution-plane-ci.yml").is_file())
        self.assertTrue((REPOSITORY_ROOT / ".github" / "workflows" / "docker-publish-staged.yml").is_file())


class TestExactRuntimePins(unittest.TestCase):
    def test_service_versions_and_pinned_images(self):
        text = read_workflow("control-plane-ci.yml")
        self.assertRegex(text, r"postgres:18@sha256:[0-9a-f]{64}")
        self.assertRegex(text, r"redis:8-alpine@sha256:[0-9a-f]{64}")
        self.assertIn("Verify pinned CI service versions", text)
        self.assertIn("18\\.7", text)
        self.assertIn("8\\.12\\.2", text)
        self.assertNotIn("restore-keys:", text)

    def test_python_and_go_are_verified_before_execution(self):
        for name in ("release.yml", "release-automation-ci.yml", "docker-publish-staged.yml",
                     "weekly-vulnerability-monitoring.yml", "weekly-vulnerability-scan-leg.yml"):
            text = read_workflow(name)
            self.assertIn("actions/setup-python@a309ff8b426b58ec0e2a45f0f869d46889d02405",text)
            self.assertIn("python-version: '3.12.3'",text)
            self.assertIn("platform.python_version()",text)
        text=read_workflow("execution-plane-ci.yml")
        self.assertEqual(text.count("go mod verify"),3)
        self.assertEqual(text.count("GOTOOLCHAIN=local go env GOVERSION"),3)


class TestDebugUIContractGate(unittest.TestCase):
    def test_real_proxy_gateway_contract_runs_with_both_toolchains(self):
        block = extract_job_block(read_workflow("execution-plane-ci.yml"), "debug-ui-contract")
        self.assertIn("persist-credentials: false", block)
        self.assertIn("uses: actions/setup-node@249970729cb0ef3589644e2896645e5dc5ba9c38", block)
        self.assertIn("node-version: '22.23.5'", block)
        self.assertIn("package-manager-cache: false", block)
        self.assertEqual(1, len(setup_go_blocks(block)))
        self.assertIn("run: node --test debug-ui/*.test.mjs", block)
        self.assertIn("run: node debug-ui/gateway-contract.mjs -race -count=5", block)
        self.assertNotIn("continue-on-error", block)
        self.assertNotIn("if:", block)


class TestTrivyHardening(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.workflow_path = LOCAL_BUILD_ACTION
        cls.workflow_text = cls.workflow_path.read_text(encoding="utf-8")

    def test_trivy_installer_pins_archive_hash_and_version(self):
        self.assertEqual([], trivy_pin_violations(TRIVY_INSTALLER))
        self.assertRegex(TRIVY_ARCHIVE_SHA, r"^[0-9a-f]{64}$")
        self.assertIn("bash .publisher/.github/scripts/install-release-trivy.sh", read_workflow("docker-publish-staged.yml"))
        self.assertIn("bash .github/scripts/install-release-trivy.sh", read_workflow("release-automation-ci.yml"))

    def test_legacy_trivy_action_is_absent(self):
        self.assertNotIn("aquasecurity/trivy-action@", self.workflow_text)

    def test_scan_steps_keep_full_enforcement_gates(self):
        self.assertEqual([], scan_gate_violations(self.workflow_path))
        self.assertEqual({"Scan secrets"}, set(scan_step_blocks(self.workflow_text)))
        for token in PUBLISH_VULNERABILITY_SCAN_FORBIDDEN:
            self.assertNotIn(token, self.workflow_text)
        promote = extract_job_block(read_workflow("docker-publish-staged.yml"), "promote")
        self.assertEqual(promote.count("uses: ./.publisher/.github/actions/build-scan-local"), 4)
        self.assertIn("verify-local-set", promote)

    def test_trivy_scratch_is_job_scoped_without_external_cache_or_reports(self):
        self.assertIn('"$RUNNER_TEMP"/envai-oci.*', self.workflow_text)
        self.assertIn('mkdir "$ROOT/$COMPONENT"', self.workflow_text)
        self.assertNotIn("actions/cache", self.workflow_text)
        source = SECRET_SCANNER.read_text()
        self.assertIn('tempfile.TemporaryDirectory(prefix="secret-scan-", dir=scratch_root)', source)
        self.assertIn('shutil.rmtree(scratch)', source)
        self.assertNotIn("cache-from:", self.workflow_text)
        self.assertNotIn("cache-to:", self.workflow_text)
        self.assertIn("DOCKER_BUILD_RECORD_UPLOAD: 'false'", self.workflow_text)

    def test_weekly_trivy_scans_use_job_scoped_cache_without_scanner_cache_artifacts(self):
        name = "weekly-vulnerability-scan-leg.yml"
        text = read_workflow(name)
        self.assertNotIn("actions/cache", text, name)
        self.assertIn('scratch="$(mktemp -d "$RUNNER_TEMP/teams-ci.XXXXXXXX")"', text, name)
        self.assertIn("TRIVY_CACHE_DIR=%s/trivy", text, name)
        self.assertIn('--cache-dir "$TRIVY_CACHE_DIR"', text, name)
        self.assertIn("cache: 'false'", text, name)
        self.assertNotIn("Remove job-owned scratch", text, name)
        self.assertNotIn('rm -rf -- "$TEAMS_SCRATCH"', text, name)
        for weekly_name in ("weekly-vulnerability-monitoring.yml", name):
            weekly_text = read_workflow(weekly_name)
            self.assertNotIn("actions/upload-artifact", weekly_text, weekly_name)
            self.assertNotIn("actions/download-artifact", weekly_text, weekly_name)
            self.assertNotIn("retention-days", weekly_text, weekly_name)
        for line in text.splitlines():
            if "path:" in line and ("TRIVY_CACHE_DIR" in line or "/trivy" in line):
                self.fail(f"{name} uploads scanner cache path: {line}")

    def test_no_trivy_ignore_files_exist_in_repository(self):
        for name in TRIVY_IGNORE_FILES:
            self.assertFalse((REPOSITORY_ROOT / name).exists(), name)


class TestDetectorRegressionProbes(unittest.TestCase):
    def make_temp_workflow(self, name: str, mutate) -> Path:
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        target = Path(directory.name) / name
        target.write_text(mutate(LOCAL_BUILD_ACTION.read_text() if name == "local-build-action.yml" else read_workflow(name)), encoding="utf-8")
        self.assertNotIn(REPOSITORY_ROOT, target.resolve().parents)
        return target

    def test_runner_latest_mutation_is_rejected(self):
        target = self.make_temp_workflow(
            "execution-plane-ci.yml",
            lambda text: text.replace(f"runs-on: {PINNED_RUNNER}", "runs-on: ubuntu-latest", 1),
        )
        violations = runner_violations(target)
        self.assertTrue(any("ubuntu-latest" in violation for violation in violations))

    def test_missing_cache_path_mutation_is_rejected(self):
        baseline = WORKFLOWS_DIR / "docker-publish-staged.yml"
        self.assertEqual([], setup_go_cache_violations(baseline))
        target = self.make_temp_workflow(
            "docker-publish-staged.yml",
            lambda text: text.replace(f"cache-dependency-path: {GO_SUM_FILE}\n", ""),
        )
        violations = setup_go_cache_violations(target)
        self.assertTrue(any(GO_SUM_FILE in violation for violation in violations))

    def test_unverified_scanner_mutation_is_rejected(self):
        self.assertEqual([], trivy_pin_violations(TRIVY_INSTALLER))
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        target = Path(directory.name) / "installer.sh"
        target.write_text(TRIVY_INSTALLER.read_text().replace(TRIVY_ARCHIVE_SHA, "0" * 64))
        self.assertTrue(trivy_pin_violations(target))

    def test_exit_code_downgrade_mutation_is_rejected(self):
        target = self.make_temp_workflow(
            "local-build-action.yml",
            lambda text: text.replace('exit "$result"', "exit 0"),
        )
        self.assertTrue(any("exit" in violation for violation in scan_gate_violations(target)))

    def test_external_cache_mutation_is_rejected(self):
        target = self.make_temp_workflow(
            "local-build-action.yml",
            lambda text: text.replace("provenance: false", "provenance: false\n        cache-to: type=gha"),
        )
        self.assertTrue(any("cache-to:" in violation for violation in scan_gate_violations(target)))


class TestWeeklyReporterWorkflow(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.text = read_workflow("weekly-vulnerability-monitoring.yml")
        cls.workflow = yaml.safe_load(cls.text)
        cls.leg_text = read_workflow("weekly-vulnerability-scan-leg.yml")
        cls.leg_workflow = yaml.safe_load(cls.leg_text)
        cls.scan = cls.leg_workflow["jobs"]["scan"]
        cls.report = cls.workflow["jobs"]["report"]

    def test_twelve_explicit_reviewed_channel_branch_legs(self):
        expected = {
            f"scan_{channel}_{component.replace('-', '_')}": (channel, branch, component)
            for channel, branch in (("latest", "main"), ("beta", "beta"), ("alpha", "alpha"))
            for component in ("control-plane", "execution-plane", "edge", "console")
        }
        callers = {
            name: job for name, job in self.workflow["jobs"].items() if name != "report"
        }
        self.assertEqual(set(callers), set(expected))
        self.assertEqual(len(callers), 12)
        self.assertNotIn("matrix", self.text)
        for job_id, (channel, branch, component) in expected.items():
            job = callers[job_id]
            self.assertEqual(job["uses"], "./.github/workflows/weekly-vulnerability-scan-leg.yml")
            self.assertEqual(
                job["with"],
                {"channel": channel, "branch": branch, "component": component},
            )
            self.assertEqual(job["permissions"], {"contents": "read", "packages": "read"})
            self.assertEqual(job["name"], f"scan ({channel}, {component})")
            self.assertIn("github.ref_protected", job["if"])
        self.assertEqual(
            set(self.leg_workflow[True]["workflow_call"]["inputs"]),
            {"channel", "branch", "component"},
        )
        self.assertEqual(
            self.leg_workflow[True]["workflow_call"]["outputs"]["outcome"]["value"],
            "${{ jobs.scan.outputs.outcome }}",
        )
        self.assertEqual(
            self.scan["outputs"]["outcome"], "${{ steps.outcome.outputs.outcome }}"
        )

    def test_scan_remains_read_only_and_remote_digest_only(self):
        self.assertEqual(self.scan["permissions"], {"contents": "read", "packages": "read"})
        text = self.leg_text
        self.assertIn("--ignore-unfixed=false", text)
        self.assertIn("--ignorefile /dev/null", text)
        self.assertIn("--image-src remote", text)
        self.assertIn("--severity UNKNOWN,LOW,MEDIUM,HIGH,CRITICAL", text)
        self.assertIn("--exit-code 0", text)
        self.assertIn('crane digest --platform linux/amd64 "$IMAGE:$CHANNEL"', text)
        self.assertIn('test "$(crane digest "$reference")" = "$digest"', text)
        self.assertIn('--subject "$REFERENCE"', text)
        self.assertNotIn("github.sha", self.scan["env"].get("REFERENCE", ""))
        self.assertIn("weekly_vulnerability.py verify-identity", text)
        self.assertIn("GH_TOKEN: ${{ github.token }}", text)
        self.assertIn("DIGEST: ${{ steps.resolve.outputs.digest }}", text)
        self.assertIn("REFERENCE: ${{ steps.resolve.outputs.reference }}", text)
        self.assertIn("id: identity", text)

    def test_no_artifact_upload_download_or_retention(self):
        combined = self.text + self.leg_text
        for forbidden in (
            "actions/upload-artifact",
            "actions/download-artifact",
            "retention-days",
            "vulnerabilities-${{",
            "Archive sanitized scan outcome",
            "Archive private scan evidence",
        ):
            self.assertNotIn(forbidden, combined)
        for workflow in (self.workflow, self.leg_workflow):
            for job in workflow["jobs"].values():
                for step in job.get("steps", []):
                    self.assertNotIn("upload-artifact", step.get("uses", ""))
                    self.assertNotIn("download-artifact", step.get("uses", ""))
        self.assertIn("materialize-outcomes", self.text)
        self.assertNotIn("continue-on-error", self.text)

    def test_separate_trusted_reporter_always_validates_current_attempt_outputs(self):
        expected_needs = {
            f"scan_{channel}_{component.replace('-', '_')}"
            for channel in ("latest", "beta", "alpha")
            for component in ("control-plane", "execution-plane", "edge", "console")
        }
        self.assertEqual(set(self.report["needs"]), expected_needs)
        self.assertEqual(len(self.report["needs"]), 12)
        condition = self.report["if"]
        self.assertIn("always()", condition)
        self.assertIn("!cancelled()", condition)
        self.assertNotIn("needs.scan.result", condition)
        self.assertIn("github.repository == 'digitalygo/envai-teams'", condition)
        self.assertIn("github.ref_protected", condition)
        self.assertIn("github.event.repository.default_branch", condition)
        self.assertEqual(
            self.report["permissions"],
            {"actions": "read", "contents": "read", "issues": "write"},
        )
        self.assertNotIn("issues", self.scan["permissions"])
        self.assertEqual(self.workflow["permissions"], {"contents": "read"})
        self.assertTrue(self.workflow["concurrency"]["cancel-in-progress"] is False)
        self.assertTrue(self.report["concurrency"]["cancel-in-progress"] is False)
        self.assertEqual(
            self.report["concurrency"]["group"],
            "envai-teams-weekly-vulnerability-reporter",
        )
        report_steps = self.report["steps"]
        checkout = next(step for step in report_steps if "actions/checkout@" in step.get("uses", ""))
        self.assertEqual(checkout["with"]["ref"], "${{ github.sha }}")
        self.assertIs(checkout["with"]["persist-credentials"], False)
        materialize = next(
            step for step in report_steps if step.get("name") == "Materialize sanitized scan outcomes"
        )
        expected_env = {
            f"WEEKLY_OUTCOME_{channel.upper()}_{component.upper().replace('-', '_')}": (
                f"${{{{ needs.scan_{channel}_{component.replace('-', '_')}.outputs.outcome }}}}"
            )
            for channel in ("latest", "beta", "alpha")
            for component in ("control-plane", "execution-plane", "edge", "console")
        }
        for key, value in expected_env.items():
            self.assertEqual(materialize["env"][key], value)
        self.assertEqual(materialize["env"]["RUN_ID"], "${{ github.run_id }}")
        self.assertEqual(materialize["env"]["RUN_NUMBER"], "${{ github.run_number }}")
        self.assertEqual(materialize["env"]["RUN_ATTEMPT"], "${{ github.run_attempt }}")
        self.assertNotIn("${{", materialize["run"])
        self.assertNotIn("continue-on-error", materialize)
        script = next(step for step in report_steps if "Report weekly vulnerability issues" in step.get("name", ""))
        self.assertIn("weekly_vulnerability.py report", script["run"])
        self.assertIn("--outcomes \"$RUNNER_TEMP/weekly-outcomes\"", script["run"])
        self.assertIn("--repository \"$GITHUB_REPOSITORY\"", script["run"])
        self.assertIn("--run-id \"$GITHUB_RUN_ID\"", script["run"])
        self.assertIn("--run-attempt \"$GITHUB_RUN_ATTEMPT\"", script["run"])
        self.assertIn("--workflow-sha \"$GITHUB_SHA\"", script["run"])
        self.assertNotIn("${{", script["run"])
        self.assertNotIn("needs.", script["run"])
        self.assertNotIn("continue-on-error", script)
        self.assertIn("GITHUB_RUN_NUMBER: ${{ github.run_number }}", self.text)

    def test_weekly_trigger_scope_ref_protection_and_operational_evidence_contract(self):
        self.assertEqual(set(self.workflow[True]), {"schedule", "workflow_dispatch"})
        self.assertEqual(set(self.leg_workflow[True]), {"workflow_call"})
        for name, job in self.workflow["jobs"].items():
            self.assertIn("github.ref_protected", job["if"], name)
            self.assertIn("github.repository == 'digitalygo/envai-teams'", job["if"], name)
            if name == "report":
                self.assertEqual(job["runs-on"], "ubuntu-24.04")
        self.assertEqual(self.scan["runs-on"], "ubuntu-24.04")
        self.assertIn("github.ref_protected", self.scan["if"])
        self.assertIn("github.repository == 'digitalygo/envai-teams'", self.scan["if"])
        self.assertEqual(self.scan["permissions"]["packages"], "read")
        combined = self.text + self.leg_text
        self.assertIn("--ignore-unfixed=false", combined)
        self.assertIn("--ignorefile /dev/null", combined)
        self.assertIn("operational-error", combined)
        self.assertIn('--result-output "$TEAMS_SCRATCH/reports/evaluation.json"', combined)
        self.assertIn("result=operational-error", self.leg_text)

    def test_no_workflow_job_gains_unneeded_write_permissions(self):
        for workflow in (self.workflow, self.leg_workflow):
            for name, job in workflow["jobs"].items():
                permissions = job.get("permissions", {})
                for scope, access in permissions.items():
                    if access == "write":
                        self.assertEqual((name, scope), ("report", "issues"))

    def test_evaluate_output_is_summary_only_on_public_and_fails_closed_on_unknown_visibility(self):
        step = next(step for step in self.scan["steps"] if step.get("id") == "evaluate")
        self.assertEqual(
            step["env"]["REPOSITORY_PRIVATE"],
            "${{ github.event.repository.private }}",
        )
        script = step["run"]
        self.assertIn('case "${REPOSITORY_PRIVATE:-}" in', script)
        self.assertIn("true) ;;", script)
        self.assertIn("false) summary_args=(--summary-only) ;;", script)
        self.assertIn("Repository visibility is unknown", script)
        self.assertIn('"${summary_args[@]}"', script)
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            bin_dir = root / "bin"
            bin_dir.mkdir()
            args_log = root / "python-args.txt"
            python = bin_dir / "python3"
            python.write_text(
                "#!/usr/bin/env bash\n"
                "set -euo pipefail\n"
                'printf \'%s\\n\' "$@" > "$ARGS_LOG"\n'
                "exit 0\n",
                encoding="utf-8",
            )
            python.chmod(0o755)
            scratch = root / "scratch"
            (scratch / "reports").mkdir(parents=True)
            for visibility, expected_flag, expected_code in (
                ("true", False, 0),
                ("false", True, 0),
                (None, None, 2),
                ("", None, 2),
                ("TRUE", None, 2),
                ("null", None, 2),
            ):
                with self.subTest(visibility=visibility):
                    github_output = root / "github-output.txt"
                    github_output.write_text("", encoding="utf-8")
                    args_log.unlink(missing_ok=True)
                    digest = "sha256:" + "1" * 64
                    env = {
                        "PATH": f"{bin_dir}:{os.environ['PATH']}",
                        "GITHUB_OUTPUT": str(github_output),
                        "TEAMS_SCRATCH": str(scratch),
                        "ARTIFACT_KEY": "control-plane/linux-amd64",
                        "REFERENCE": "ghcr.io/digitalygo/envai-teams-control-plane@" + digest,
                        "DIGEST": digest,
                        "ARGS_LOG": str(args_log),
                    }
                    if visibility is not None:
                        env["REPOSITORY_PRIVATE"] = visibility
                    proc = subprocess.run(
                        ["bash", "-euo", "pipefail", "-c", script],
                        env=env,
                        capture_output=True,
                        text=True,
                        timeout=10,
                        check=False,
                    )
                    self.assertEqual(proc.returncode, expected_code, proc.stdout + proc.stderr)
                    output = github_output.read_text(encoding="utf-8")
                    if expected_flag is None:
                        self.assertFalse(args_log.exists())
                        self.assertIn("result=operational-error", output)
                        self.assertIn("status=2", output)
                    else:
                        args = args_log.read_text(encoding="utf-8").splitlines()
                        self.assertEqual(args.count("--summary-only"), int(expected_flag))
                        self.assertIn("--inventory-report", args)
                        self.assertEqual(
                            args[args.index("--inventory-report") + 1],
                            str(scratch / "reports" / "syft.json"),
                        )
                        self.assertEqual(args[args.index("--inventory-digest") + 1], digest)
                        self.assertIn("--result-output", args)
                        self.assertIn("result=clean", output)
                        self.assertIn("status=0", output)
        self.assertNotIn("REPOSITORY_PRIVATE", str(step.get("with", {})))

if __name__ == "__main__":
    unittest.main()
