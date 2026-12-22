import re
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
PROTECTED_SECURITY_WORKFLOW_FILES = ("dev-candidate-publish.yml", "weekly-vulnerability-monitoring.yml")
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
        self.assertEqual(18, total)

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
