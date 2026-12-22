import os
import re
import subprocess
import tempfile
import unittest
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parents[3]
SCRIPT_PATH = REPO_ROOT / "infra" / "edge" / "edge-integration-test.sh"
CADDYFILE_PATH = REPO_ROOT / "infra" / "edge" / "Caddyfile"
EDGE_GOMOD_PATH = REPO_ROOT / "infra" / "edge" / "go.mod"
EXECUTION_PLANE_GOMOD_PATH = REPO_ROOT / "apps" / "execution-plane" / "go.mod"
EDGE_DOCKERFILE_PATH = REPO_ROOT / "Dockerfile.edge"
EXECUTION_PLANE_DOCKERFILE_PATH = REPO_ROOT / "Dockerfile.execution-plane"
CONSOLE_DOCKERFILE_PATH = REPO_ROOT / "Dockerfile.console"
CONSOLE_CADDY_GOMOD_PATH = REPO_ROOT / "apps" / "console" / "caddy" / "go.mod"
SCENARIO_GATEWAY_DOCKERFILE_PATH = REPO_ROOT / "Dockerfile.scenario-gateway"
GO_TOOLCHAIN_VERSION = "1.26.12"
GO_TOOLCHAIN_DIGEST = "331a6c8bb44067c328e5bf9b1dece056b1583432ece8f14fd160166c12fc98ef"

FUNCTION_START_PATTERN = re.compile(r"^(?P<name>[a-z_]+)\(\) \{", re.MULTILINE)
GO_DIRECTIVE_PATTERN = re.compile(r"^go\s+(?P<version>\S+)\s*$", re.MULTILINE)
CADDY_REQUIRE_PATTERN = re.compile(r"^\s*(?:require\s+)?github\.com/caddyserver/caddy/v2\s+(?P<version>\S+)\s*$", re.MULTILINE)
GOLANG_IMAGE_PATTERN = re.compile(
    r"^FROM golang:(?P<version>[0-9]+\.[0-9]+\.[0-9]+)-alpine(?P<alpine>[0-9.]+)@sha256:(?P<digest>[0-9a-f]{64})(?:\s|$)",
    re.MULTILINE,
)

VALID_GO_MOD = "module example.com/edge\n\ngo 1.26.12\n\nrequire github.com/caddyserver/caddy/v2 v2.11.7\n"
PROVENANCE_START = 'log "first-party caddy build provenance"'
PROVENANCE_END = 'log "runtime metadata and context hygiene"'


def extract_functions(text: str, names: list[str]) -> str:
    found: dict[str, str] = {}
    for match in FUNCTION_START_PATTERN.finditer(text):
        name = match.group("name")
        if name not in names:
            continue
        body_start = match.end()
        if text[body_start : body_start + 1] == "\n":
            body_end = text.index("\n}\n", body_start) + len("\n}\n")
        else:
            body_end = text.index("}\n", body_start) + len("}\n")
        found[name] = text[match.start() : body_end]
    missing = [name for name in names if name not in found]
    if missing:
        raise AssertionError(f"missing functions in edge integration test: {missing}")
    return "\n".join(found[name] for name in names)


def golang_images_in_dockerfile(path: Path) -> list[tuple[str, str, str]]:
    return [
        (match.group("version"), match.group("alpine"), match.group("digest"))
        for match in GOLANG_IMAGE_PATTERN.finditer(path.read_text(encoding="utf-8"))
    ]


class GomodEntryParsingTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.script_text = SCRIPT_PATH.read_text(encoding="utf-8")
        cls.harness = "set -euo pipefail\n" + extract_functions(cls.script_text, ["fail", "gomod_entry"])

    def run_entry(self, gomod_text: str | None, key: str, prefix: str | None = None):
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "go.mod"
            if gomod_text is not None:
                path.write_text(gomod_text, encoding="utf-8")
            command = ["bash", "-c", self.harness + '\ngomod_entry "$@"\n', "edge-test", str(path), key]
            if prefix is not None:
                command.append(prefix)
            return subprocess.run(command, text=True, capture_output=True)

    def test_go_directive_with_prefix(self):
        result = self.run_entry(VALID_GO_MOD, "go", "go")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(result.stdout, "go1.26.12")

    def test_go_directive_without_prefix(self):
        result = self.run_entry(VALID_GO_MOD, "go")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(result.stdout, "1.26.12")

    def test_single_line_require(self):
        result = self.run_entry(VALID_GO_MOD, "github.com/caddyserver/caddy/v2")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(result.stdout, "v2.11.7")

    def test_block_require(self):
        gomod = "module example.com/edge\n\ngo 1.26.12\n\nrequire (\n\tgithub.com/caddyserver/caddy/v2 v2.11.7\n)\n"
        result = self.run_entry(gomod, "github.com/caddyserver/caddy/v2")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(result.stdout, "v2.11.7")

    def test_missing_entry_fails(self):
        result = self.run_entry("module example.com/edge\n\ngo 1.26.12\n", "github.com/caddyserver/caddy/v2")
        self.assertEqual(result.returncode, 1)
        self.assertIn("exactly one", result.stderr)

    def test_duplicate_entry_fails(self):
        gomod = "module example.com/edge\n\ngo 1.26.9\ngo 1.26.12\n"
        result = self.run_entry(gomod, "go", "go")
        self.assertEqual(result.returncode, 1)
        self.assertIn("exactly one", result.stderr)

    def test_empty_value_fails(self):
        result = self.run_entry("module example.com/edge\n\ngo\n", "go", "go")
        self.assertEqual(result.returncode, 1)
        self.assertIn("empty", result.stderr)

    def test_missing_manifest_fails(self):
        result = self.run_entry(None, "go", "go")
        self.assertEqual(result.returncode, 1)
        self.assertIn("not readable", result.stderr)

    def test_real_manifest_matches_independent_parse(self):
        gomod_text = EDGE_GOMOD_PATH.read_text(encoding="utf-8")
        go_match = GO_DIRECTIVE_PATTERN.search(gomod_text)
        self.assertIsNotNone(go_match)
        go_result = self.run_entry(gomod_text, "go", "go")
        self.assertEqual(go_result.returncode, 0, go_result.stderr)
        self.assertEqual(go_result.stdout, "go" + go_match.group("version"))
        caddy_match = CADDY_REQUIRE_PATTERN.search(gomod_text)
        self.assertIsNotNone(caddy_match)
        caddy_result = self.run_entry(gomod_text, "github.com/caddyserver/caddy/v2")
        self.assertEqual(caddy_result.returncode, 0, caddy_result.stderr)
        self.assertEqual(caddy_result.stdout, caddy_match.group("version"))


class EdgeProvenanceAssertionsTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.script_text = SCRIPT_PATH.read_text(encoding="utf-8")

    def test_provenance_compares_against_derived_versions(self):
        self.assertIn('"${expected_go}" "caddy build-info go toolchain matches', self.script_text)
        self.assertIn('"${expected_caddy}" "caddy module version matches', self.script_text)
        self.assertNotIn('"go1.26.6" "caddy build-info', self.script_text)
        self.assertNotIn('"go1.26.8" "caddy build-info', self.script_text)
        self.assertNotIn('"go1.26.9" "caddy build-info', self.script_text)
        self.assertNotIn('"v2.11.4" "caddy module version', self.script_text)
        self.assertNotIn('"v2.11.7" "caddy module version', self.script_text)

    def test_security_floors_remain_enforced(self):
        for fragment in (
            'require_ge "${expected_go#go}" "1.26.12"',
            'require_ge "${expected_caddy}" "v2.11.4"',
            'require_ge "${expected_go_jose}" "v4.1.6"',
            'require_ge "$(module_version github.com/go-jose/go-jose/v4)" "v4.1.6"',
            'require_ge "$(module_version golang.org/x/crypto)" "v0.55.0"',
            'require_ge "$(module_version golang.org/x/net)" "v0.64.0"',
            'require_ge "$(module_version golang.org/x/text)" "v0.39.0"',
            'require_ge "$(module_version google.golang.org/grpc)" "v1.83.2"',
        ):
            self.assertIn(fragment, self.script_text)


class EdgeCredentialLogRedactionTests(unittest.TestCase):
    credential_headers = ("X-Envai-Turn-Proof", "X-Envai-Simulator-Device")

    @classmethod
    def setUpClass(cls):
        cls.caddyfile = CADDYFILE_PATH.read_text(encoding="utf-8")
        cls.script_text = SCRIPT_PATH.read_text(encoding="utf-8")

    def test_credential_headers_are_deleted_from_edge_access_logs(self):
        for header in self.credential_headers:
            with self.subTest(header=header):
                self.assertEqual(self.caddyfile.count(f"request>headers>{header} delete"), 1)

    def test_credential_headers_are_not_stripped_from_proxied_requests(self):
        for header in self.credential_headers:
            with self.subTest(header=header):
                for line in self.caddyfile.splitlines():
                    if header in line:
                        self.assertEqual(line.strip(), f"request>headers>{header} delete")

    def test_integration_assertions_forward_and_redact_without_echoing_values(self):
        for fragment in (
            "require_received",
            '"X-Envai-Turn-Proof: ${TURN_PROOF_SENTINEL}"',
            '"X-Envai-Simulator-Device: ${SIMULATOR_DEVICE_SENTINEL}"',
            '"X-Envai-Turn-Proof: ${FAIL_TURN_PROOF_SENTINEL}"',
            '"X-Envai-Simulator-Device: ${FAIL_SIMULATOR_DEVICE_SENTINEL}"',
            "execution upstream receives unchanged X-Envai-Turn-Proof",
            "execution upstream receives unchanged X-Envai-Simulator-Device",
            "access log redacted ${credential_label} value",
            "access log leaked ${credential_label} value",
        ):
            self.assertIn(fragment, self.script_text)
        self.assertNotIn(
            "access log redacted ${credential_label} value ${credential_value}",
            self.script_text,
        )
        self.assertNotIn(
            "access log leaked ${credential_label} value ${credential_value}",
            self.script_text,
        )


class ProvenanceGateTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        script_text = SCRIPT_PATH.read_text(encoding="utf-8")
        block = script_text[
            script_text.index(PROVENANCE_START) : script_text.index(PROVENANCE_END)
        ]
        functions = extract_functions(
            script_text,
            ["fail", "log", "pass", "require_eq", "require_ge", "version_ge", "gomod_entry"],
        )
        context_dir = REPO_ROOT / "infra" / "edge"
        cls.harness = (
            "set -euo pipefail\n"
            + functions
            + f'\nCONTEXT_DIR="${{STUB_CONTEXT_DIR:-{context_dir}}}"\nIMAGE="stub"\n'
            + 'docker() { printf "go\\t%s\\npath\\texample.com/stub\\nmod\\texample.com/stub\\t(devel)\\ndep\\tgithub.com/caddyserver/caddy/v2\\t%s\\n" "${STUB_GO}" "${STUB_CADDY}"; if [ -n "${STUB_JOSE}" ]; then printf "dep\\tgithub.com/go-jose/go-jose/v4\\t%s\\n" "${STUB_JOSE}"; fi; printf "dep\\tgolang.org/x/crypto\\tv0.57.0\\ndep\\tgolang.org/x/net\\t%s\\ndep\\tgolang.org/x/text\\tv0.42.0\\ndep\\tgoogle.golang.org/grpc\\tv1.83.2\\n" "${STUB_NET}"; }\n'
            + block
        )
        manifest = EDGE_GOMOD_PATH.read_text(encoding="utf-8")
        cls.declared_go = "go" + GO_DIRECTIVE_PATTERN.search(manifest).group("version")
        cls.declared_caddy = CADDY_REQUIRE_PATTERN.search(manifest).group("version")
        major, minor, patch = cls.declared_go[2:].split(".")
        cls.stale_go = f"go{major}.{minor}.{int(patch) + 1}"

    def run_gate(self, stub_go: str, stub_caddy: str, context_dir: Path | None = None, net_version: str = "v0.64.0", jose_version: str = "v4.1.6"):
        environment = dict(os.environ, STUB_GO=stub_go, STUB_CADDY=stub_caddy, STUB_NET=net_version, STUB_JOSE=jose_version)
        if context_dir is not None:
            environment["STUB_CONTEXT_DIR"] = str(context_dir)
        return subprocess.run(["bash", "-c", self.harness], text=True, capture_output=True, env=environment)

    def test_gate_accepts_build_matching_patched_manifest(self):
        self.assertEqual(self.declared_go, "go1.26.12")
        result = self.run_gate(self.declared_go, self.declared_caddy)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("matches infra/edge/go.mod", result.stdout)

    def test_gate_accepts_matching_future_patched_toolchain(self):
        with tempfile.TemporaryDirectory() as tmp:
            context_dir = Path(tmp)
            manifest = EDGE_GOMOD_PATH.read_text(encoding="utf-8")
            (context_dir / "go.mod").write_text(
                GO_DIRECTIVE_PATTERN.sub("go 1.26.13", manifest), encoding="utf-8"
            )
            result = self.run_gate("go1.26.13", self.declared_caddy, context_dir)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("matches infra/edge/go.mod (go1.26.13)", result.stdout)

    def test_gate_accepts_patched_jose_module(self):
        result = self.run_gate(self.declared_go, self.declared_caddy)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("go-jose/v4 is not older than v4.1.6", result.stdout)

    def test_gate_accepts_future_patched_jose_module(self):
        result = self.run_gate(self.declared_go, self.declared_caddy, jose_version="v4.1.7")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("go-jose/v4 is not older than v4.1.6", result.stdout)

    def test_gate_rejects_vulnerable_jose_module(self):
        result = self.run_gate(self.declared_go, self.declared_caddy, jose_version="v4.1.5")
        self.assertEqual(result.returncode, 1)
        self.assertIn("go-jose/v4 is not older than v4.1.6", result.stderr)
        self.assertIn("got 'v4.1.5'", result.stderr)

    def test_gate_rejects_missing_jose_module(self):
        result = self.run_gate(self.declared_go, self.declared_caddy, jose_version="")
        self.assertEqual(result.returncode, 1)
        self.assertIn("go-jose/v4 is not older than v4.1.6", result.stderr)
        self.assertIn("got ''", result.stderr)

    def test_gate_rejects_build_not_matching_manifest(self):
        result = self.run_gate(self.stale_go, self.declared_caddy)
        self.assertEqual(result.returncode, 1)
        self.assertIn("FAIL", result.stderr)
        self.assertIn(self.declared_go, result.stderr)

    def test_gate_rejects_matching_but_vulnerable_go_toolchains(self):
        for version in ("1.26.8", "1.26.9", "1.26.10", "1.26.11"):
            with self.subTest(version=version), tempfile.TemporaryDirectory() as tmp:
                context_dir = Path(tmp)
                manifest = EDGE_GOMOD_PATH.read_text(encoding="utf-8")
                (context_dir / "go.mod").write_text(
                    GO_DIRECTIVE_PATTERN.sub(f"go {version}", manifest), encoding="utf-8"
                )
                result = self.run_gate(f"go{version}", self.declared_caddy, context_dir)
            self.assertEqual(result.returncode, 1)
            self.assertIn("declared go toolchain is not older than 1.26.12", result.stderr)
            self.assertIn(f"got '{version}'", result.stderr)

    def test_gate_accepts_future_patched_network_module(self):
        result = self.run_gate(self.declared_go, self.declared_caddy, net_version="v0.65.0")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("x/net is not older than v0.64.0", result.stdout)

    def test_gate_rejects_vulnerable_network_module(self):
        for version in ("v0.59.0", "v0.60.0", "v0.61.0", "v0.62.0", "v0.63.0"):
            with self.subTest(version=version):
                result = self.run_gate(self.declared_go, self.declared_caddy, net_version=version)
                self.assertEqual(result.returncode, 1)
                self.assertIn("x/net is not older than v0.64.0", result.stderr)
                self.assertIn(f"got '{version}'", result.stderr)

    def test_gate_rejects_missing_network_module(self):
        result = self.run_gate(self.declared_go, self.declared_caddy, net_version="")
        self.assertEqual(result.returncode, 1)
        self.assertIn("x/net is not older than v0.64.0", result.stderr)
        self.assertIn("got ''", result.stderr)

    def test_gate_rejects_stale_caddy_module(self):
        result = self.run_gate(self.declared_go, "v2.11.4")
        self.assertEqual(result.returncode, 1)
        self.assertIn("FAIL", result.stderr)
        self.assertIn(self.declared_caddy, result.stderr)


class GoToolchainPinAlignmentTests(unittest.TestCase):
    def test_module_toolchains_meet_security_floor(self):
        for path in (EXECUTION_PLANE_GOMOD_PATH, EDGE_GOMOD_PATH, CONSOLE_CADDY_GOMOD_PATH):
            with self.subTest(module=path):
                directive = GO_DIRECTIVE_PATTERN.search(path.read_text(encoding="utf-8"))
                self.assertIsNotNone(directive)
                version = tuple(map(int, directive.group("version").split(".")))
                self.assertGreaterEqual(version, (1, 26, 12))

    def test_edge_network_module_meets_security_floor(self):
        manifest = EDGE_GOMOD_PATH.read_text(encoding="utf-8")
        requirement = re.search(r"^\s*golang\.org/x/net\s+v([0-9]+\.[0-9]+\.[0-9]+)\s", manifest, re.MULTILINE)
        self.assertIsNotNone(requirement)
        version = tuple(map(int, requirement.group(1).split(".")))
        self.assertGreaterEqual(version, (0, 64, 0))

    def test_execution_plane_dockerfile_matches_go_mod(self):
        directive = GO_DIRECTIVE_PATTERN.search(EXECUTION_PLANE_GOMOD_PATH.read_text(encoding="utf-8"))
        self.assertIsNotNone(directive)
        images = golang_images_in_dockerfile(EXECUTION_PLANE_DOCKERFILE_PATH)
        self.assertEqual(
            images,
            [
                (directive.group("version"), "3.24", GO_TOOLCHAIN_DIGEST),
                (directive.group("version"), "3.24", GO_TOOLCHAIN_DIGEST),
            ],
        )

    def test_edge_dockerfile_matches_go_mod(self):
        directive = GO_DIRECTIVE_PATTERN.search(EDGE_GOMOD_PATH.read_text(encoding="utf-8"))
        self.assertIsNotNone(directive)
        images = golang_images_in_dockerfile(EDGE_DOCKERFILE_PATH)
        self.assertEqual(images, [(directive.group("version"), "3.24", GO_TOOLCHAIN_DIGEST)])

    def test_console_dockerfile_matches_go_mod(self):
        directive = GO_DIRECTIVE_PATTERN.search(CONSOLE_CADDY_GOMOD_PATH.read_text(encoding="utf-8"))
        self.assertIsNotNone(directive)
        images = golang_images_in_dockerfile(CONSOLE_DOCKERFILE_PATH)
        self.assertEqual(images, [(directive.group("version"), "3.24", GO_TOOLCHAIN_DIGEST)])

    def test_scenario_gateway_dockerfile_uses_patched_go_toolchain(self):
        self.assertEqual(
            golang_images_in_dockerfile(SCENARIO_GATEWAY_DOCKERFILE_PATH),
            [(GO_TOOLCHAIN_VERSION, "3.24", GO_TOOLCHAIN_DIGEST)],
        )

    def test_all_go_dockerfiles_share_the_canonical_immutable_patch_pin(self):
        image_references = [
            *golang_images_in_dockerfile(EXECUTION_PLANE_DOCKERFILE_PATH),
            *golang_images_in_dockerfile(EDGE_DOCKERFILE_PATH),
            *golang_images_in_dockerfile(SCENARIO_GATEWAY_DOCKERFILE_PATH),
            *golang_images_in_dockerfile(CONSOLE_DOCKERFILE_PATH),
        ]
        self.assertEqual(
            image_references,
            [(GO_TOOLCHAIN_VERSION, "3.24", GO_TOOLCHAIN_DIGEST)] * 5,
        )


if __name__ == "__main__":
    unittest.main()
