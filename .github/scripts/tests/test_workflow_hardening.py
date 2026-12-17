import re
import shutil
import subprocess
import tempfile
import textwrap
import unittest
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
SMOKE_WORKFLOW_FILES = ("self-hosted-runner-smoke.yml",)
PROTECTED_SECURITY_WORKFLOW_FILES = ("dev-candidate-publish.yml", "weekly-vulnerability-monitoring.yml")
SMOKE_WORKFLOW = SMOKE_WORKFLOW_FILES[0]
SMOKE_RUNNER_GROUP = "ci-contabo"
SMOKE_RUNNER_NAME = "ci-contabo-01"
SMOKE_RUNNER_LABELS = ("self-hosted", "Linux", "X64", "ci-contabo")
SMOKE_SUCCESS_MARKER = "self-hosted runner smoke test passed"
BASH = shutil.which("bash") or "/bin/bash"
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
VULNERABILITY_SCAN_REQUIRED = (
    "id: vuln",
    "TRIVY_USERNAME: ${{ github.actor }}",
    "TRIVY_PASSWORD: ${{ secrets.GITHUB_TOKEN }}",
    "TRIVY_IMAGE_SRC: remote",
    "scan-type: image",
    "image-ref: ${{ steps.digest.outputs.reference }}",
    "scanners: vuln",
    "vuln-type: os,library",
    "severity: HIGH,CRITICAL",
    "ignore-unfixed: true",
    "format: table",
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
    if len(references) != 2:
        violations.append(f"{path.name}: expected 2 trivy-action references, found {len(references)}")
    for reference in references:
        if reference != TRIVY_ACTION_PIN:
            violations.append(f"{path.name}: trivy-action pin {reference} is not the approved commit")
    if DEPRECATED_TRIVY_PIN in text:
        violations.append(f"{path.name}: deprecated trivy-action pin present")
    return violations


def scan_step_blocks(text: str) -> dict[str, str]:
    blocks: dict[str, str] = {}
    for name in ("Scan vulnerabilities", "Scan secrets"):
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
    for name, required in (
        ("Scan vulnerabilities", VULNERABILITY_SCAN_REQUIRED),
        ("Scan secrets", SECRET_SCAN_REQUIRED),
    ):
        block = blocks.get(name)
        if block is None:
            violations.append(f"{path.name}: missing step {name}")
            continue
        if f"aquasecurity/trivy-action@{TRIVY_ACTION_PIN}" not in block:
            violations.append(f"{path.name}: {name} does not use the approved trivy-action commit")
        for token in required:
            if token not in block:
                violations.append(f"{path.name}: {name} is missing {token}")
        if re.findall(r"exit-code:\s*'([^']*)'", block) != ["1"]:
            violations.append(f"{path.name}: {name} does not fail with exit-code 1")
        if f"version: {TRIVY_CLI_VERSION}" not in block:
            violations.append(f"{path.name}: {name} does not pin Trivy CLI {TRIVY_CLI_VERSION}")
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


def workflow_run_script(text: str) -> str:
    job_block = extract_job_block(text, "smoke-test")
    lines = job_block.splitlines()
    for index, line in enumerate(lines):
        if line.strip() != "run: |":
            continue
        run_indent = len(line) - len(line.lstrip(" "))
        script_lines: list[str] = []
        for script_line in lines[index + 1:]:
            if script_line.strip() == "":
                script_lines.append("")
                continue
            if len(script_line) - len(script_line.lstrip(" ")) <= run_indent:
                break
            script_lines.append(script_line)
        return textwrap.dedent("\n".join(script_lines)).strip("\n") + "\n"
    raise ValueError("run block not found")


class TestRunnerLabels(unittest.TestCase):
    def test_all_workflow_jobs_pin_ubuntu_24_04(self):
        total = 0
        for name in WORKFLOW_FILES:
            self.assertEqual([], runner_violations(WORKFLOWS_DIR / name), name)
            labels = runner_labels(read_workflow(name))
            self.assertEqual(RUNNER_LABEL_COUNTS[name], len(labels), name)
            total += len(labels)
        self.assertEqual(15, total)

    def test_no_workflow_uses_ubuntu_latest(self):
        for name in WORKFLOW_FILES:
            self.assertNotIn("ubuntu-latest", read_workflow(name), name)

    def test_workflow_directory_contains_only_the_owned_files(self):
        discovered = sorted(path.name for path in WORKFLOWS_DIR.glob("*.yml"))
        self.assertEqual(sorted(WORKFLOW_FILES + SMOKE_WORKFLOW_FILES + PROTECTED_SECURITY_WORKFLOW_FILES), discovered)


class TestSelfHostedRunnerSmokeWorkflowContract(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.text = read_workflow(SMOKE_WORKFLOW)
        cls.job = extract_job_block(cls.text, "smoke-test")

    def test_workflow_is_manual_dispatch_only(self):
        self.assertEqual("on:\n  workflow_dispatch:", workflow_section(self.text, "on"))
        self.assertNotRegex(
            self.text,
            r"(?m)^  (?:push|pull_request|schedule|workflow_call|repository_dispatch|workflow_run):",
        )

    def test_workflow_denies_all_token_permissions(self):
        self.assertEqual("permissions: {}", workflow_section(self.text, "permissions"))
        self.assertEqual(1, len(re.findall(r"(?m)^\s*permissions:", self.text)))
        self.assertNotIn("token", self.text.lower())

    def test_workflow_has_one_job_on_exact_runner_group_and_labels(self):
        self.assertEqual(["smoke-test"], job_names(self.text))
        self.assertEqual(1, self.text.count("runs-on:"))
        expected_runner = "\n".join(
            (
                "    runs-on:",
                f"      group: {SMOKE_RUNNER_GROUP}",
                "      labels:",
                *(f"        - {label}" for label in SMOKE_RUNNER_LABELS),
            )
        )
        self.assertIn(expected_runner, self.job)

    def test_workflow_is_bounded_and_does_not_cancel_other_runs(self):
        self.assertEqual(
            "\n".join(
                (
                    "concurrency:",
                    "  group: self-hosted-runner-smoke-test",
                    "  cancel-in-progress: false",
                )
            ),
            workflow_section(self.text, "concurrency"),
        )
        timeouts = re.findall(r"(?m)^    timeout-minutes:\s*(\d+)$", self.job)
        self.assertEqual(1, len(timeouts))
        self.assertLessEqual(int(timeouts[0]), 3)

    def test_workflow_has_no_actions_secrets_or_dangerous_configuration(self):
        for token in (
            "uses:",
            "checkout",
            "secrets",
            "token",
            "container:",
            "services:",
            "environment:",
            "needs:",
            "env:",
            "defaults:",
            "sudo",
            "docker",
            "apt-get",
            "apt ",
            "dnf ",
            "yum ",
            "apk ",
            "curl",
            "wget",
            "pip install",
            "npm install",
            "composer",
            "go install",
            "go build",
            "go test",
            "git clone",
            "git fetch",
            "git pull",
            "ssh",
            "scp",
            "deploy",
            "make ",
            "build",
            "install",
        ):
            self.assertNotIn(token, self.text.lower())
        self.assertNotIn("${{", self.text)
        self.assertNotIn("$GITHUB_WORKSPACE", self.text)
        self.assertNotIn("github.workspace", self.text)

    def test_workflow_run_step_is_fixed_bash_and_ends_with_success_marker(self):
        script = workflow_run_script(self.text)
        self.assertEqual(1, self.job.count("      - name:"))
        self.assertEqual(1, self.job.count("run: |"))
        self.assertIn("set -euo pipefail", script)
        self.assertIn(SMOKE_SUCCESS_MARKER, script)
        self.assertEqual(f'echo "{SMOKE_SUCCESS_MARKER}"', script.rstrip().splitlines()[-1])
        for expected in (
            "required_runner_name=ci-contabo-01",
            "runner_name=${RUNNER_NAME:-}",
            'if [[ "${kernel_name}" != "Linux" ]]',
            'if [[ "${machine}" != "x86_64" ]]',
            'if [[ "${runner_user}" != "github-runner" ]]',
            'if [[ "${runner_uid}" == "0" ]]',
            "git_version=$(git --version 2>&1)",
            "python_version=$(python3 --version 2>&1)",
        ):
            self.assertIn(expected, script)
        for forbidden in (
            "printenv",
            "hostname",
            "systemctl",
            "journalctl",
            "ps aux",
            "ps -",
            "cat /etc",
            "env\n",
            "id\n",
        ):
            self.assertNotIn(forbidden, script)


class TestSelfHostedRunnerSmokeExecution(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.script = workflow_run_script(read_workflow(SMOKE_WORKFLOW))

    def setUp(self):
        self.temporary_directory = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary_directory.cleanup)
        self.bin_directory = Path(self.temporary_directory.name)
        self.install_commands()

    def write_command(self, name: str, body: str) -> None:
        command = self.bin_directory / name
        command.write_text(f"#!/bin/sh\n{body}\n", encoding="utf-8")
        command.chmod(0o755)

    def install_commands(self) -> None:
        self.write_command(
            "uname",
            """case "$1" in
  -s) printf '%s\\n' "${FIXTURE_UNAME_S:-Linux}" ;;
  -m) printf '%s\\n' "${FIXTURE_UNAME_M:-x86_64}" ;;
  *) exit 2 ;;
esac""",
        )
        self.write_command(
            "id",
            """case "$1" in
  -un) printf '%s\\n' "${FIXTURE_USER:-github-runner}" ;;
  -u) printf '%s\\n' "${FIXTURE_UID:-1001}" ;;
  *) exit 2 ;;
esac""",
        )
        self.write_command("git", """printf '%s\\n' 'git version 2.47.3'""")
        self.write_command("python3", """printf '%s\\n' 'Python 3.14.7'""")

    def run_script(self, overrides: dict[str, str | None] | None = None):
        environment = {
            "PATH": str(self.bin_directory),
            "RUNNER_NAME": SMOKE_RUNNER_NAME,
        }
        for name, value in (overrides or {}).items():
            if value is None:
                environment.pop(name, None)
            else:
                environment[name] = value
        return subprocess.run(
            [BASH, "-c", self.script],
            capture_output=True,
            text=True,
            env=environment,
            timeout=10,
            check=False,
        )

    def assert_failed_closed(
        self,
        result: subprocess.CompletedProcess[str],
        expected_error: str | None = None,
    ) -> None:
        self.assertNotEqual(0, result.returncode, result.stderr)
        self.assertNotIn(SMOKE_SUCCESS_MARKER, result.stdout)
        if expected_error is not None:
            self.assertIn(expected_error, result.stderr)

    def test_actual_inline_script_passes_with_expected_identity(self):
        result = self.run_script()
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertIn(SMOKE_SUCCESS_MARKER, result.stdout)
        self.assertEqual(SMOKE_SUCCESS_MARKER, result.stdout.rstrip().splitlines()[-1])
        self.assertIn(f"runner name: {SMOKE_RUNNER_NAME}", result.stdout)
        self.assertIn("kernel: Linux", result.stdout)
        self.assertIn("machine: x86_64", result.stdout)
        self.assertIn("service user: github-runner", result.stdout)
        self.assertIn("service uid: 1001", result.stdout)
        self.assertIn("git version 2.47.3", result.stdout)
        self.assertIn("Python 3.14.7", result.stdout)

    def test_actual_inline_script_rejects_wrong_runner_name(self):
        result = self.run_script({"RUNNER_NAME": "ci-contabo-02"})
        self.assert_failed_closed(result, "unexpected runner name")

    def test_actual_inline_script_rejects_unset_or_empty_runner_name(self):
        for runner_name in (None, ""):
            with self.subTest(runner_name=runner_name):
                result = self.run_script({"RUNNER_NAME": runner_name})
                self.assert_failed_closed(result, "RUNNER_NAME is not set")

    def test_actual_inline_script_rejects_wrong_operating_system(self):
        result = self.run_script({"FIXTURE_UNAME_S": "Darwin"})
        self.assert_failed_closed(result, "unexpected kernel")

    def test_actual_inline_script_rejects_wrong_architecture(self):
        result = self.run_script({"FIXTURE_UNAME_M": "aarch64"})
        self.assert_failed_closed(result, "unexpected architecture")

    def test_actual_inline_script_rejects_wrong_service_user(self):
        result = self.run_script({"FIXTURE_USER": "root"})
        self.assert_failed_closed(result, "unexpected service user")

    def test_actual_inline_script_rejects_root_user_id(self):
        result = self.run_script({"FIXTURE_UID": "0"})
        self.assert_failed_closed(result, "service user must not be root")

    def test_actual_inline_script_fails_closed_when_tools_are_missing_or_failing(self):
        scenarios = (
            ("git", None),
            ("python3", "exit 9"),
            ("uname", None),
            ("id", "exit 7"),
        )
        for command, replacement in scenarios:
            with self.subTest(command=command):
                self.install_commands()
                if replacement is None:
                    (self.bin_directory / command).unlink()
                else:
                    self.write_command(command, replacement)
                result = self.run_script()
                self.assert_failed_closed(result)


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
        self.assertEqual([TRIVY_ACTION_PIN, TRIVY_ACTION_PIN], trivy_references(self.workflow_text))
        self.assertRegex(TRIVY_ACTION_PIN, r"^[0-9a-f]{40}$")
        self.assertNotIn(DEPRECATED_TRIVY_PIN, self.workflow_text)

    def test_deprecated_trivy_action_pin_is_absent(self):
        self.assertNotIn(f"trivy-action@{DEPRECATED_TRIVY_PIN}", self.workflow_text)

    def test_scan_steps_keep_full_enforcement_gates(self):
        self.assertEqual([], scan_gate_violations(self.workflow_path))
        self.assertEqual({"Scan vulnerabilities", "Scan secrets"}, set(scan_step_blocks(self.workflow_text)))

    def test_trivy_cache_is_not_disabled_and_setup_is_not_skipped(self):
        self.assertNotIn("skip-setup-trivy:", self.workflow_text)
        self.assertNotIn("cache: 'false'", self.workflow_text)
        self.assertNotIn('cache: "false"', self.workflow_text)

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


if __name__ == "__main__":
    unittest.main()
