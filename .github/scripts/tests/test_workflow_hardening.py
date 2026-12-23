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
WORKFLOW_FILES = (
    "control-plane-ci.yml",
    "console-ci.yml",
    "docker-publish.yml",
    "execution-plane-ci.yml",
    "release-automation-ci.yml",
    "release.yml",
    "trigger-build.yml",
)
PROTECTED_SECURITY_WORKFLOW_FILES = ("weekly-vulnerability-monitoring.yml",)
RUNNER_LABEL_COUNTS = {
    "control-plane-ci.yml": 2,
    "console-ci.yml": 1,
    "docker-publish.yml": 5,
    "execution-plane-ci.yml": 3,
    "release-automation-ci.yml": 2,
    "release.yml": 1,
    "trigger-build.yml": 1,
}
SETUP_GO_BLOCK_COUNTS = {
    "control-plane-ci.yml": 0,
    "console-ci.yml": 0,
    "docker-publish.yml": 2,
    "execution-plane-ci.yml": 3,
    "release-automation-ci.yml": 0,
    "release.yml": 0,
    "trigger-build.yml": 0,
}
PINNED_RUNNER = "ubuntu-24.04"
GO_VERSION_FILE = "apps/execution-plane/go.mod"
GO_SUM_FILE = "apps/execution-plane/go.sum"
TRIVY_ACTION_PIN = "ed142fd0673e97e23eac54620cfb913e5ce36c25"
DEPRECATED_TRIVY_PIN = "57a97c7e7821a5776cebc9bb87c984fa69cba8f1"
TRIVY_CLI_VERSION = "v0.75.0"
TRIVY_IGNORE_FILES = (".trivyignore", ".trivyignore.yaml", "trivy.yaml", "trivy.yml")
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
    "TRIVY_USERNAME: ${{ github.actor }}",
    "TRIVY_PASSWORD: ${{ secrets.GITHUB_TOKEN }}",
    "TRIVY_IMAGE_SRC: remote",
    "TRIVY_IMAGE_CONFIG_SCANNERS: secret",
    "scan-type: image",
    "image-ref: ${{ steps.digest.outputs.reference }}",
    "scanners: secret",
    "severity: UNKNOWN,LOW,MEDIUM,HIGH,CRITICAL",
    "format: table",
    "cache: 'false'",
    "cache-dir: ${{ steps.trivy_cache.outputs.dir }}",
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


def trivy_references(text: str) -> list[str]:
    return re.findall(r"aquasecurity/trivy-action@([^\s#]+)", text)


def trivy_pin_violations(path: Path) -> list[str]:
    text = path.read_text(encoding="utf-8")
    violations: list[str] = []
    references = trivy_references(text)
    if len(references) != 1:
        violations.append(f"{path.name}: expected 1 trivy-action reference, found {len(references)}")
    for reference in references:
        if reference != TRIVY_ACTION_PIN:
            violations.append(f"{path.name}: trivy-action pin {reference} is not the approved commit")
    if DEPRECATED_TRIVY_PIN in text:
        violations.append(f"{path.name}: deprecated trivy-action pin present")
    return violations


def scan_step_blocks(text: str) -> dict[str, str]:
    blocks: dict[str, str] = {}
    for name in ("Scan secrets",):
        match = re.search(
            rf"      - name: {re.escape(name)}\n([\s\S]*?)(?=\n      - name: |\Z)",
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
        if f"aquasecurity/trivy-action@{TRIVY_ACTION_PIN}" not in block:
            violations.append(f"{path.name}: Scan secrets does not use the approved trivy-action commit")
        for token in SECRET_SCAN_REQUIRED:
            if token not in block:
                violations.append(f"{path.name}: Scan secrets is missing {token}")
        if re.findall(r"exit-code:\s*'([^']*)'", block) != ["1"]:
            violations.append(f"{path.name}: Scan secrets does not fail with exit-code 1")
        if f"version: {TRIVY_CLI_VERSION}" not in block:
            violations.append(f"{path.name}: Scan secrets does not pin Trivy CLI {TRIVY_CLI_VERSION}")
        if "continue-on-error" in block or "if:" in block:
            violations.append(f"{path.name}: Scan secrets must run unconditionally and fail the job")
    for token in PUBLISH_VULNERABILITY_SCAN_FORBIDDEN:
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
        self.assertEqual(17, total)

    def test_no_workflow_uses_ubuntu_latest(self):
        for name in WORKFLOW_FILES:
            self.assertNotIn("ubuntu-latest", read_workflow(name), name)

    def test_workflow_directory_contains_only_the_owned_files(self):
        discovered = sorted(path.name for path in WORKFLOWS_DIR.glob("*.yml"))
        self.assertEqual(sorted(WORKFLOW_FILES + PROTECTED_SECURITY_WORKFLOW_FILES), discovered)


class TestSetupGoCache(unittest.TestCase):
    def test_setup_go_steps_are_confined_to_go_and_docker_jobs(self):
        counts = {name: len(setup_go_blocks(read_workflow(name))) for name in WORKFLOW_FILES}
        self.assertEqual(SETUP_GO_BLOCK_COUNTS, counts)
        self.assertEqual(5, sum(counts.values()))

    def test_every_setup_go_step_declares_canonical_monorepo_cache(self):
        for name in WORKFLOW_FILES:
            self.assertEqual([], setup_go_cache_violations(WORKFLOWS_DIR / name), name)
            for block in setup_go_blocks(read_workflow(name)):
                self.assertIn(f"go-version-file: {GO_VERSION_FILE}", block, name)
                self.assertIn(f"cache-dependency-path: {GO_SUM_FILE}", block, name)

    def test_docker_publish_crane_jobs_declare_canonical_cache(self):
        text = read_workflow("docker-publish.yml")
        for job in ("build-scan", "promote"):
            blocks = setup_go_blocks(extract_job_block(text, job))
            self.assertEqual(1, len(blocks), job)
            self.assertIn(f"go-version-file: {GO_VERSION_FILE}", blocks[0], job)
            self.assertIn(f"cache-dependency-path: {GO_SUM_FILE}", blocks[0], job)

    def test_cache_targets_exist_in_a_monorepo_checkout(self):
        self.assertTrue((REPOSITORY_ROOT / GO_VERSION_FILE).is_file())
        self.assertTrue((REPOSITORY_ROOT / GO_SUM_FILE).is_file())
        self.assertTrue((REPOSITORY_ROOT / ".github" / "workflows" / "execution-plane-ci.yml").is_file())
        self.assertTrue((REPOSITORY_ROOT / ".github" / "workflows" / "docker-publish.yml").is_file())


class TestDebugUIContractGate(unittest.TestCase):
    def test_real_proxy_gateway_contract_runs_with_both_toolchains(self):
        block = extract_job_block(read_workflow("execution-plane-ci.yml"), "debug-ui-contract")
        self.assertIn("persist-credentials: false", block)
        self.assertIn("uses: actions/setup-node@249970729cb0ef3589644e2896645e5dc5ba9c38", block)
        self.assertIn("node-version: '22'", block)
        self.assertIn("package-manager-cache: false", block)
        self.assertEqual(1, len(setup_go_blocks(block)))
        self.assertIn("run: node --test debug-ui/*.test.mjs", block)
        self.assertIn("run: node debug-ui/gateway-contract.mjs -race -count=5", block)
        self.assertNotIn("continue-on-error", block)
        self.assertNotIn("if:", block)


class TestTrivyHardening(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.workflow_path = WORKFLOWS_DIR / "docker-publish.yml"
        cls.workflow_text = cls.workflow_path.read_text(encoding="utf-8")

    def test_trivy_action_pins_are_full_approved_commit_sha(self):
        self.assertEqual([], trivy_pin_violations(self.workflow_path))
        self.assertEqual([TRIVY_ACTION_PIN], trivy_references(self.workflow_text))
        self.assertRegex(TRIVY_ACTION_PIN, r"^[0-9a-f]{40}$")
        self.assertNotIn(DEPRECATED_TRIVY_PIN, self.workflow_text)

    def test_deprecated_trivy_action_pin_is_absent(self):
        self.assertNotIn(f"trivy-action@{DEPRECATED_TRIVY_PIN}", self.workflow_text)

    def test_scan_steps_keep_full_enforcement_gates(self):
        self.assertEqual([], scan_gate_violations(self.workflow_path))
        self.assertEqual({"Scan secrets"}, set(scan_step_blocks(self.workflow_text)))
        for token in PUBLISH_VULNERABILITY_SCAN_FORBIDDEN:
            self.assertNotIn(token, self.workflow_text)
        promote = extract_job_block(self.workflow_text, "promote")
        self.assertIn("- build-scan", promote.split("    steps:", 1)[0])

    def test_trivy_cache_is_disabled_job_scoped_and_setup_is_not_skipped(self):
        self.assertNotIn("skip-setup-trivy:", self.workflow_text)
        build_scan = extract_job_block(self.workflow_text, "build-scan")
        self.assertIn("id: trivy_cache", build_scan)
        self.assertIn('cache_dir="$(mktemp -d "$RUNNER_TEMP/trivy-scan.XXXXXXXX")"', build_scan)
        self.assertIn('"$RUNNER_TEMP"/trivy-scan.*', build_scan)
        self.assertNotIn(".cache/trivy", self.workflow_text)
        self.assertNotIn("actions/cache", self.workflow_text)
        for name, block in scan_step_blocks(self.workflow_text).items():
            self.assertIn("cache: 'false'", block, name)
            self.assertIn("cache-dir: ${{ steps.trivy_cache.outputs.dir }}", block, name)
        self.assertIn("cache-from: type=gha,scope=docker-publish-${{ matrix.component }}", build_scan)
        self.assertIn(
            "cache-to: type=gha,scope=docker-publish-${{ matrix.component }},mode=max,ignore-error=true",
            build_scan,
        )

    def test_weekly_trivy_scans_use_job_scoped_cache_without_scanner_cache_artifacts(self):
        name = "weekly-vulnerability-monitoring.yml"
        text = read_workflow(name)
        self.assertNotIn("actions/cache", text, name)
        self.assertIn('scratch="$(mktemp -d "$RUNNER_TEMP/teams-ci.XXXXXXXX")"', text, name)
        self.assertIn("TRIVY_CACHE_DIR=%s/trivy", text, name)
        self.assertIn('--cache-dir "$TRIVY_CACHE_DIR"', text, name)
        self.assertIn("cache: 'false'", text, name)
        self.assertNotIn("Remove job-owned scratch", text, name)
        self.assertNotIn('rm -rf -- "$TEAMS_SCRATCH"', text, name)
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
        target.write_text(mutate(read_workflow(name)), encoding="utf-8")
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
        baseline = WORKFLOWS_DIR / "docker-publish.yml"
        self.assertEqual([], setup_go_cache_violations(baseline))
        target = self.make_temp_workflow(
            "docker-publish.yml",
            lambda text: text.replace(f"cache-dependency-path: {GO_SUM_FILE}\n", ""),
        )
        violations = setup_go_cache_violations(target)
        self.assertTrue(any(GO_SUM_FILE in violation for violation in violations))

    def test_deprecated_pin_mutation_is_rejected(self):
        baseline = WORKFLOWS_DIR / "docker-publish.yml"
        self.assertEqual([], trivy_pin_violations(baseline))
        target = self.make_temp_workflow(
            "docker-publish.yml",
            lambda text: text.replace(TRIVY_ACTION_PIN, DEPRECATED_TRIVY_PIN),
        )
        violations = trivy_pin_violations(target)
        self.assertTrue(any(DEPRECATED_TRIVY_PIN in violation for violation in violations))

    def test_exit_code_downgrade_mutation_is_rejected(self):
        target = self.make_temp_workflow(
            "docker-publish.yml",
            lambda text: text.replace("exit-code: '1'", "exit-code: '0'"),
        )
        violations = scan_gate_violations(target)
        self.assertTrue(any("exit-code 1" in violation for violation in violations))

    def test_cache_enable_mutation_is_rejected(self):
        target = self.make_temp_workflow(
            "docker-publish.yml",
            lambda text: text.replace("cache: 'false'", "cache: 'true'"),
        )
        violations = scan_gate_violations(target)
        self.assertTrue(any("cache: 'false'" in violation for violation in violations))

class TestWeeklyReporterWorkflow(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.text = read_workflow("weekly-vulnerability-monitoring.yml")
        cls.workflow = yaml.safe_load(cls.text)
        cls.scan = cls.workflow["jobs"]["scan"]
        cls.report = cls.workflow["jobs"]["report"]

    def test_matrix_has_twelve_reviewed_channel_branch_legs(self):
        matrix = self.scan["strategy"]["matrix"]
        self.assertEqual(matrix["channel"], ["latest", "beta", "alpha"])
        self.assertEqual(matrix["component"], ["control-plane", "execution-plane", "edge", "console"])
        self.assertEqual(len(matrix["channel"]) * len(matrix["component"]), 12)
        env = self.scan["env"]
        self.assertEqual(env["CHANNEL"], "${{ matrix.channel }}")
        self.assertEqual(
            env["BRANCH"],
            "${{ matrix.channel == 'latest' && 'main' || matrix.channel }}",
        )
        self.assertIn("name: scan (${{ matrix.channel }}, ${{ matrix.component }})", self.text)

    def test_scan_remains_read_only_and_remote_digest_only(self):
        self.assertEqual(self.scan["permissions"], {"contents": "read", "packages": "read"})
        self.assertIn("--ignore-unfixed=false", self.text)
        self.assertIn("--ignorefile /dev/null", self.text)
        self.assertIn("--image-src remote", self.text)
        self.assertIn("--severity UNKNOWN,LOW,MEDIUM,HIGH,CRITICAL", self.text)
        self.assertIn("--exit-code 0", self.text)
        self.assertIn('crane digest --platform linux/amd64 "$IMAGE:$CHANNEL"', self.text)
        self.assertIn('test "$(crane digest "$reference")" = "$digest"', self.text)
        self.assertIn('--subject "$REFERENCE"', self.text)
        self.assertNotIn("github.sha", self.scan["env"].get("REFERENCE", ""))
        self.assertIn("weekly_vulnerability.py verify-identity", self.text)
        self.assertIn("GH_TOKEN: ${{ github.token }}", self.text)
        self.assertIn("DIGEST: ${{ steps.resolve.outputs.digest }}", self.text)
        self.assertIn("REFERENCE: ${{ steps.resolve.outputs.reference }}", self.text)
        self.assertIn("id: identity", self.text)

    def test_private_raw_artifacts_are_fourteen_days_and_public_is_sanitized(self):
        upload_steps = []
        for step in self.scan["steps"]:
            if "actions/upload-artifact@" in step.get("uses", ""):
                upload_steps.append(step)
        self.assertEqual(len(upload_steps), 2)
        raw = next(step for step in upload_steps if step["with"]["name"].startswith("vulnerabilities-"))
        outcome = next(step for step in upload_steps if step["with"]["name"].startswith("weekly-outcome-"))
        attempt_suffix = "-attempt-${{ github.run_attempt }}"
        self.assertEqual(
            raw["with"]["name"],
            "vulnerabilities-${{ matrix.channel }}-${{ matrix.component }}" + attempt_suffix,
        )
        self.assertEqual(
            outcome["with"]["name"],
            "weekly-outcome-${{ matrix.channel }}-${{ matrix.component }}" + attempt_suffix,
        )
        self.assertEqual(
            raw["if"],
            "always() && github.event.repository.private && steps.scan.outcome == 'success'",
        )
        self.assertEqual(outcome["if"], "always() && steps.outcome.outputs.publish == 'true'")
        self.assertEqual(raw["with"]["retention-days"], 14)
        self.assertEqual(outcome["with"]["retention-days"], 14)
        self.assertEqual(raw["with"]["if-no-files-found"], "error")
        self.assertEqual(outcome["with"]["if-no-files-found"], "error")
        self.assertEqual(raw["with"]["path"], "${{ env.TEAMS_SCRATCH }}/reports")
        self.assertEqual(
            outcome["with"]["path"],
            "${{ env.TEAMS_SCRATCH }}/outcome/weekly-outcome-${{ matrix.channel }}-${{ matrix.component }}"
            "-attempt-${{ github.run_attempt }}.json",
        )
        self.assertNotIn("reports", outcome["with"]["path"])

    def test_separate_trusted_reporter_runs_only_on_actual_scan_failure(self):
        self.assertEqual(self.report["needs"], "scan")
        condition = self.report["if"]
        self.assertIn("always()", condition)
        self.assertIn("needs.scan.result == 'failure'", condition)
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
        download = next(
            step for step in report_steps if "actions/download-artifact@" in step.get("uses", "")
        )
        self.assertEqual(
            download["with"]["pattern"],
            "weekly-outcome-*-attempt-${{ github.run_attempt }}",
        )
        self.assertEqual(download["with"]["path"], "weekly-outcomes")
        self.assertIs(download["with"]["merge-multiple"], True)
        self.assertNotIn("continue-on-error", download)
        self.assertNotIn("vulnerabilities-", download["with"]["pattern"])
        script = next(step for step in report_steps if "Report failed weekly scans" in step.get("name", ""))
        self.assertIn("weekly_vulnerability.py report", script["run"])
        self.assertIn("--repository \"$GITHUB_REPOSITORY\"", script["run"])
        self.assertIn("--run-id \"$GITHUB_RUN_ID\"", script["run"])
        self.assertIn("--run-attempt \"$GITHUB_RUN_ATTEMPT\"", script["run"])
        self.assertIn("--workflow-sha \"$GITHUB_SHA\"", script["run"])

    def test_weekly_trigger_scope_ref_protection_and_operational_evidence_contract(self):
        self.assertEqual(set(self.workflow[True]), {"schedule", "workflow_dispatch"})
        self.assertEqual(
            set(self.scan["strategy"]["matrix"]["component"]),
            {"control-plane", "execution-plane", "edge", "console"},
        )
        for name, job in self.workflow["jobs"].items():
            self.assertIn("github.ref_protected", job["if"], name)
            self.assertEqual(job["runs-on"], "ubuntu-24.04", name)
        self.assertEqual(self.scan["permissions"]["packages"], "read")
        self.assertIn("--ignore-unfixed=false", self.text)
        self.assertIn("--ignorefile /dev/null", self.text)
        self.assertIn("operational-error", self.text)
        self.assertIn("github.event.repository.private && steps.scan.outcome", self.text)

    def test_no_workflow_job_gains_unneeded_write_permissions(self):
        for name, job in self.workflow["jobs"].items():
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
                        self.assertIn("outcome=operational-error", output)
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
                        self.assertIn("outcome=clean", output)
                        self.assertIn("status=0", output)
        self.assertNotIn("REPOSITORY_PRIVATE", str(step.get("with", {})))


if __name__ == "__main__":
    unittest.main()
