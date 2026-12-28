import http.server
import json
import os
import re
import subprocess
import tempfile
import textwrap
import threading
import unittest
import yaml
from pathlib import Path

WORKFLOW_PATH = Path(__file__).resolve().parent.parent.parent / "workflows" / "docker-publish-staged.yml"
CONTROL_PLANE_DOCKERFILE_PATH = Path(__file__).resolve().parent.parent.parent.parent / "Dockerfile.control-plane"
CONSOLE_DOCKERFILE_PATH = Path(__file__).resolve().parent.parent.parent.parent / "Dockerfile.console"
CONSOLE_CADDY_GO_MOD_PATH = Path(__file__).resolve().parent.parent.parent.parent / "apps/console/caddy/go.mod"
CONSOLE_CADDY_MAIN_GO_PATH = Path(__file__).resolve().parent.parent.parent.parent / "apps/console/caddy/main.go"
CONSOLE_DOCKERIGNORE_PATH = Path(__file__).resolve().parent.parent.parent.parent / "apps/console/.dockerignore"
EDGE_DOCKERFILE_PATH = Path(__file__).resolve().parent.parent.parent.parent / "Dockerfile.edge"

APT_STEPS = (
    r"apt-get update\b",
    r"apt-get\s+(?:dist-|full-)?upgrade\s+-y\b",
    r"apt-get\s+install\s+-y\s+--no-install-recommends\b",
    re.escape("rm -rf /var/lib/apt/lists/*"),
)


def load_workflow_text() -> str:
    return WORKFLOW_PATH.read_text(encoding="utf-8")


def load_control_plane_final_stage() -> str:
    text = CONTROL_PLANE_DOCKERFILE_PATH.read_text(encoding="utf-8")
    return re.split(r"^FROM\s+", text, flags=re.MULTILINE)[-1]


def extract_runtime_apt_block(stage: str) -> str:
    start = stage.index("RUN apt-get update")
    end = stage.find("\nRUN ", start + 1)
    return stage[start:] if end == -1 else stage[start:end]


def extract_job_block(text: str, job_name: str) -> str:
    lines = text.splitlines()
    job_lines: list[str] = []
    in_job = False
    for line in lines:
        if line.startswith(f"  {job_name}:"):
            in_job = True
            job_lines.append(line)
            continue
        if in_job:
            if re.match(r"^  [a-z0-9_-]+:", line):
                break
            job_lines.append(line)
    if not job_lines:
        raise ValueError(f"job {job_name} not found in workflow")
    return "\n".join(job_lines)


def extract_steps(job_text: str) -> list[str]:
    steps: list[str] = []
    lines = job_text.splitlines()
    in_steps = False
    current_step_lines: list[str] = []
    for line in lines:
        if line.startswith("    steps:"):
            in_steps = True
            continue
        if in_steps:
            if re.match(r"^    [a-z0-9_-]+:", line):
                break
            if line.startswith("      - "):
                if current_step_lines:
                    steps.append("\n".join(current_step_lines))
                    current_step_lines = []
                current_step_lines.append(line)
            elif current_step_lines and (line.startswith("        ") or not line.strip()):
                current_step_lines.append(line)
    if current_step_lines:
        steps.append("\n".join(current_step_lines))
    return steps


def extract_step_run_script(step_text: str) -> str:
    match = re.search(r"(?:^|\n)        run:\s*\|\n([\s\S]+)\Z", step_text)
    if match is None:
        raise ValueError("multiline run script not found in step")
    return textwrap.dedent(match.group(1))


class TestDockerPublishWorkflowRegression(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.workflow_text = load_workflow_text()
        cls.local_action = yaml.safe_load((WORKFLOW_PATH.parent.parent / "actions/build-scan-local/action.yml").read_text())
        cls.local_steps = cls.local_action["runs"]["steps"]
        cls.local_text = (WORKFLOW_PATH.parent.parent / "actions/build-scan-local/action.yml").read_text()
        cls.promote_block = extract_job_block(cls.workflow_text, "promote")
        cls.dispatch_block = extract_job_block(cls.workflow_text, "dispatch")
        cls.notify_block = extract_job_block(cls.workflow_text, "notify")

    def test_legacy_workflow_path_is_absent_and_recovery_uses_trusted_revision(self):
        self.assertFalse((WORKFLOW_PATH.parent / "docker-publish.yml").exists())
        self.assertIn("Require trusted recovery ref or matching release tag", self.workflow_text)
        self.assertIn("ref: ${{ github.workflow_sha }}", self.promote_block)
        self.assertIn("Require published GitHub release for manual recovery", self.workflow_text)

    def test_promote_checkout_precedes_all_component_builds(self):
        steps = extract_steps(self.promote_block)
        checkouts = [i for i, step in enumerate(steps) if "actions/checkout@" in step]
        builds = [i for i, step in enumerate(steps) if "uses: ./.publisher/.github/actions/build-scan-local" in step]
        self.assertEqual(len(checkouts), 2)
        self.assertEqual(len(builds), 4)
        self.assertLess(checkouts[-1], builds[0])

    def test_no_artifact_transport(self):
        for text in (self.workflow_text, self.local_text):
            self.assertNotIn("actions/download-artifact@", text)
            self.assertNotIn("actions/upload-artifact@", text)
        self.assertIn("write-evidence", self.local_text)
        self.assertIn('$ROOT/evidence-$COMPONENT.json', self.local_text)

    def test_promote_needs_full_local_build_scan(self):
        self.assertIn("needs: validate", self.promote_block)
        self.assertIn("group: docker-publish-promote-", self.promote_block)
        self.assertIn("cancel-in-progress: false", self.promote_block)
        self.assertIn("verify-local-set", self.promote_block)
        self.assertIn("steps.scans_complete.outcome", self.promote_block)

    def test_no_promote_if_always(self):
        job_header = self.promote_block.split("    steps:")[0]
        self.assertNotIn("if: always()", job_header)
        self.assertNotIn("always()", job_header)

    def test_exporter_outputs_and_no_build_tags(self):
        build = next(step for step in self.local_steps if step.get("id") == "build")
        self.assertNotIn("tags", build["with"])
        self.assertIn("type=oci,dest=${{ steps.paths.outputs.layout }},tar=false", build["with"]["outputs"])
        self.assertNotIn("push=true", build["with"]["outputs"])
        self.assertNotIn("cache-to", build["with"])
        self.assertNotIn("cache-from", build["with"])
        self.assertEqual(build["env"]["DOCKER_BUILD_RECORD_UPLOAD"], "false")
        self.assertEqual(build["env"]["DOCKER_BUILD_SUMMARY"], "false")

    def test_scans_local_digest_before_any_registry_upload(self):
        names = [step["name"] for step in self.local_steps]
        ordered = ["Require local disk capacity and prepare isolated component paths", "Build isolated OCI image",
                   "Verify local OCI digest", "Scan secrets", "Write local-only clean evidence"]
        self.assertEqual([names.index(name) for name in ordered], sorted(names.index(name) for name in ordered))
        for step in self.local_steps[:5]:
            self.assertNotIn("if", step)
            self.assertNotIn("continue-on-error", step)
        self.assertIn("OCI_LAYOUT: ${{ steps.paths.outputs.layout }}", self.local_text)
        self.assertIn("docker-secret-scan.py", self.local_text)
        self.assertNotIn("image-ref:", self.local_text)
        self.assertNotIn("docker/login-action", self.local_text)
        self.assertNotIn("crane push", self.local_text)
        steps = extract_steps(self.promote_block)
        positions = [next(i for i, v in enumerate(steps) if name in v) for name in
                     ("Build and scan control-plane", "Build and scan execution-plane", "Build and scan edge", "Build and scan console",
                      "Require all four clean local OCI layouts", "Log in to GHCR", "Promote scanned images")]
        self.assertEqual(positions, sorted(positions))
        for index in positions:
            self.assertNotIn("if:", steps[index])
            self.assertNotIn("continue-on-error", steps[index])

    def test_helpers_are_from_trusted_workflow_revision(self):
        self.assertIn("ref: ${{ github.workflow_sha }}", self.promote_block)
        self.assertIn("path: .publisher", self.promote_block)
        self.assertNotIn("python3 .github/scripts/docker-publish.py", self.promote_block)
        self.assertIn(".publisher/.github/scripts/docker-publish.py promote", self.promote_block)
        self.assertIn('$GITHUB_ACTION_PATH/../../scripts/docker-publish.py', self.local_text)

    def test_bounded_status_and_job_owned_cache_only(self):
        self.assertIn("id: status", self.local_text)
        self.assertIn("if: always()", self.local_text)
        self.assertIn("docker buildx prune --builder", self.local_text)
        self.assertNotIn("docker system prune", self.local_text)
        self.assertIn("6291456", self.local_text)
        self.assertIn("steps.status.outputs.result", self.local_text)
        self.assertNotIn("scanners: vuln", self.local_text)
        for component in ("cp", "ep", "edge", "console"):
            self.assertIn(f"steps.{component}.outputs.status", self.promote_block)

    def test_sequential_build_covers_exact_components(self):
        workflow = yaml.safe_load(self.workflow_text)
        steps = workflow["jobs"]["promote"]["steps"]
        components = [step["with"] for step in steps if step.get("uses") == "./.publisher/.github/actions/build-scan-local"]
        self.assertEqual([c["component"] for c in components], ["control-plane", "execution-plane", "edge", "console"])
        self.assertEqual([c["file"] for c in components], ["./Dockerfile.control-plane", "./Dockerfile.execution-plane", "./Dockerfile.edge", "./Dockerfile.console"])
        self.assertEqual([c["context"] for c in components], ["./apps/control-plane", "./apps/execution-plane", "./infra/edge", "./apps/console"])
        self.assertEqual(components[-1]["target"], "console-runtime")
        self.assertTrue(all(c["root"] == "${{ steps.local.outputs.root }}" for c in components))

    def test_validate_requires_all_four_dockerfiles(self):
        validate_block = extract_job_block(self.workflow_text, "validate")
        for dockerfile in (
            "./Dockerfile.control-plane",
            "./Dockerfile.execution-plane",
            "./Dockerfile.edge",
            "./Dockerfile.console",
        ):
            self.assertIn(dockerfile, validate_block)

    def test_promote_declares_edge_and_console_outputs(self):
        outputs_part = self.promote_block.split("    steps:")[0]
        self.assertIn("edge_reference:", outputs_part)
        self.assertIn("edge_digest:", outputs_part)
        self.assertIn("console_reference:", outputs_part)
        self.assertIn("console_digest:", outputs_part)
        self.assertIn("control_plane_reference:", outputs_part)
        self.assertIn("execution_plane_reference:", outputs_part)

    def test_promote_passes_four_local_evidence_files(self):
        for component in ("control-plane", "execution-plane", "edge", "console"):
            self.assertEqual(self.promote_block.count(f'"$OCI_ROOT/evidence-{component}.json"'), 2)
        self.assertIn('--layout-root "$OCI_ROOT"', self.promote_block)

    def test_dispatch_needs_promote_and_post_failure_exits_nonzero(self):
        self.assertIn("needs: promote", self.dispatch_block)
        steps = extract_steps(self.dispatch_block)
        self.assertEqual(len(steps), 1)
        run_script = steps[0]
        self.assertIn('if [ "${probe}" != "422" ]; then', run_script)
        self.assertIn("exit 0", run_script)
        self.assertIn('if [ "${status}" = "204" ]; then', run_script)
        self.assertIn("exit 1", run_script)

        payload_match = re.search(r"client_payload:\s*\{([^}]+)\}", run_script)
        self.assertIsNotNone(payload_match)
        payload_str = payload_match.group(1)
        keys = [item.split(":")[0].strip() for item in payload_str.split(",")]
        expected_keys = [
            "source_repository",
            "release_tag",
            "commit",
            "run_id",
            "control_plane_reference",
            "execution_plane_reference",
            "edge_reference",
        ]
        self.assertEqual(keys, expected_keys)
        self.assertNotIn("console_reference", keys)
        self.assertNotIn("console_reference", run_script)
        self.assertNotIn("repository", keys)
        self.assertNotIn("tag", keys)
        self.assertNotIn("sha", keys)

    def test_notify_always_and_includes_all_component_statuses(self):
        job_header = self.notify_block.split("    steps:")[0]
        self.assertIn("if: always()", job_header)
        self.assertNotIn("actions/download-artifact@", self.notify_block)
        notification_step = extract_steps(self.notify_block)[-1]
        self.assertIn("for component in control-plane execution-plane edge console", notification_step)
        for name in ("CONTROL_PLANE", "EXECUTION_PLANE", "EDGE", "CONSOLE"):
            self.assertIn(f'${{{name}_REF}}', notification_step)
            self.assertIn(f'${{{name}_STATUS}}', notification_step)
        self.assertIn('${component}: ${component_status}', notification_step)

    def test_notification_details_names_local_evidence_failure(self):
        notification_step = extract_steps(self.notify_block)[-1]
        self.assertIn("failure:evidence", notification_step)
        self.assertIn("failure:secret", notification_step)
        self.assertIn('${component_outcome#failure:}', notification_step)

    def test_dispatch_source_values_come_only_from_promote_outputs_without_fallbacks(self):
        env_match = re.search(r"env:\s*\n((?:\s+[A-Z0-9_]+:\s*[^\n]+\n)+)", self.dispatch_block)
        self.assertIsNotNone(env_match)
        env_lines = [line.strip() for line in env_match.group(1).splitlines() if line.strip()]
        env_dict = {k.strip(): v.strip() for k, v in (line.split(":", 1) for line in env_lines)}

        self.assertEqual(env_dict["RELEASE_TAG"], "${{ needs.promote.outputs.release_tag }}")
        self.assertEqual(env_dict["COMMIT_SHA"], "${{ needs.promote.outputs.sha }}")
        self.assertEqual(env_dict["CONTROL_PLANE_REF"], "${{ needs.promote.outputs.control_plane_reference }}")
        self.assertEqual(env_dict["EXECUTION_PLANE_REF"], "${{ needs.promote.outputs.execution_plane_reference }}")
        self.assertEqual(env_dict["EDGE_REF"], "${{ needs.promote.outputs.edge_reference }}")
        self.assertNotIn("CONSOLE_REF", env_dict)
        self.assertNotIn("|| github", self.dispatch_block)
        self.assertNotIn("||", env_match.group(1))
        self.assertNotIn("github", env_match.group(1))
        steps = extract_steps(self.dispatch_block)
        self.assertIn('if [ -z "${RELEASE_TAG}" ] || [ -z "${COMMIT_SHA}" ]', steps[0])
        self.assertNotIn("CONSOLE_REF", steps[0])

    def test_no_artifacts_and_sequential_timeout(self):
        self.assertNotIn("actions/upload-artifact@", self.workflow_text)
        self.assertNotIn("actions/download-artifact@", self.workflow_text)
        self.assertIn("timeout-minutes: 90", self.promote_block)

    def test_validate_checks_out_release_sha_or_manually_selected_tag(self):
        validate_block = extract_job_block(self.workflow_text, "validate")
        steps = extract_steps(validate_block)
        checkout_step = next(step for step in steps if "actions/checkout@" in step)
        self.assertIn(
            "ref: ${{ github.event_name == 'workflow_dispatch' && "
            "format('refs/tags/{0}', steps.resolve.outputs.tag) || github.sha }}",
            checkout_step,
        )
        publish_gate = next(step for step in steps if "Require published GitHub release" in step)
        self.assertLess(steps.index(publish_gate), steps.index(checkout_step))
        self.assertIn("if: ${{ github.event_name == 'workflow_dispatch' }}", publish_gate)
        self.assertIn("RELEASE_TAG: ${{ steps.resolve.outputs.tag }}", publish_gate)
        self.assertIn("(.draft == false and .published_at != null)", publish_gate)
        self.assertNotIn("github.event.release.tag_name", checkout_step)
        self.assertIn("fetch-depth: 0", checkout_step)
        self.assertIn("persist-credentials: false", checkout_step)

        verify_step = next(step for step in steps if "id: verify" in step)
        self.assertIn("BRANCH: ${{ steps.resolve.outputs.branch }}", verify_step)
        self.assertIn("RELEASE_TAG: ${{ steps.resolve.outputs.tag }}", verify_step)
        self.assertNotIn("github.event.release.tag_name", verify_step)
        self.assertIn("HEAD^{commit}", verify_step)
        self.assertIn("refs/tags/${RELEASE_TAG}^{commit}", verify_step)

    def test_no_redundant_validate_image_output(self):
        validate_block = extract_job_block(self.workflow_text, "validate")
        outputs_part = validate_block.split("    steps:")[0]
        self.assertIn("image_base:", outputs_part)
        self.assertNotIn("image:", outputs_part)
        steps = extract_steps(validate_block)
        resolve_step = next(step for step in steps if "id: resolve" in step)
        self.assertIn('echo "image_base=${image_base}"', resolve_step)
        self.assertNotIn('echo "image=${image_base}"', resolve_step)

    def test_build_scan_wires_target_and_container_version_from_validated_version(self):
        build_step = next(step for step in self.local_steps if step.get("id") == "build")
        self.assertEqual(build_step["with"]["target"], "${{ inputs.target }}")
        self.assertIn("VERSION=${{ inputs.version }}", build_step["with"]["build-args"])
        self.assertIn("REVISION=${{ inputs.sha }}", build_step["with"]["build-args"])
        self.assertIn("DIGITALYGO_CONTAINER_VERSION=${{ inputs.version }}", build_step["with"]["build-args"])

    def test_all_shipped_dockerfiles_retain_container_version_and_labels(self):
        repo_root = WORKFLOW_PATH.parent.parent.parent
        for name in (
            "Dockerfile.control-plane",
            "Dockerfile.execution-plane",
            "Dockerfile.edge",
            "Dockerfile.console",
        ):
            text = (repo_root / name).read_text(encoding="utf-8")
            self.assertIn("ARG VERSION=dev", text, name)
            self.assertIn("ARG REVISION=local", text, name)
            self.assertIn("ARG DIGITALYGO_CONTAINER_VERSION=${VERSION}", text, name)
            self.assertIn('DIGITALYGO_CONTAINER_VERSION="${DIGITALYGO_CONTAINER_VERSION}"', text, name)
            self.assertIn('org.opencontainers.image.version="${VERSION}"', text, name)
            self.assertIn('org.opencontainers.image.revision="${REVISION}"', text, name)

        console_text = (repo_root / "Dockerfile.console").read_text(encoding="utf-8")
        console_build_stage = console_text.split("FROM console-tooling AS console-build", 1)[1].split(
            "FROM golang:", 1
        )[0]
        self.assertNotIn("DIGITALYGO_CONTAINER_VERSION", console_build_stage)

    def test_console_caddy_is_built_from_source_with_patched_dependencies(self):
        edge_text = EDGE_DOCKERFILE_PATH.read_text(encoding="utf-8")
        builder_pin = re.search(r"^FROM (golang:[^ ]+) AS builder", edge_text, flags=re.MULTILINE)
        self.assertIsNotNone(builder_pin)
        alpine_pin = re.search(r"^FROM (alpine:\S+)$", edge_text, flags=re.MULTILINE)
        self.assertIsNotNone(alpine_pin)
        console_text = CONSOLE_DOCKERFILE_PATH.read_text(encoding="utf-8")
        self.assertNotIn("FROM caddy:", console_text)
        self.assertIn(f"FROM {builder_pin.group(1)} AS console-caddy-builder", console_text)
        builder_stage = console_text.split("AS console-caddy-builder", 1)[1].split(
            "FROM alpine:", 1
        )[0]
        self.assertIn("GOTOOLCHAIN=local", builder_stage)
        self.assertIn("COPY caddy/go.mod caddy/go.sum ./", builder_stage)
        self.assertIn("go mod download", builder_stage)
        self.assertIn("go mod verify", builder_stage)
        self.assertIn("COPY caddy/main.go ./", builder_stage)
        self.assertIn("go build -mod=readonly", builder_stage)
        self.assertIn("CGO_ENABLED=0", builder_stage)
        self.assertIn("-o /out/caddy", builder_stage)
        runtime_stage = console_text.split(f"FROM {alpine_pin.group(1)} AS console-runtime-base", 1)[1].split(
            "FROM console-runtime-base AS", 1
        )[0]
        self.assertIn("COPY --from=console-caddy-builder /out/caddy /usr/bin/caddy", runtime_stage)
        self.assertIn("apk upgrade --no-cache", runtime_stage)
        self.assertIn("ca-certificates", runtime_stage)
        self.assertIn('test -z "$(getcap /usr/bin/caddy)"', runtime_stage)
        self.assertNotIn("setcap cap_", runtime_stage)
        self.assertIn("mkdir -p /etc/caddy /srv", runtime_stage)
        self.assertIn("EXPOSE 8080", runtime_stage)
        self.assertIn('HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 CMD wget', runtime_stage)
        self.assertIn('ENTRYPOINT ["caddy"]', runtime_stage)
        self.assertIn('CMD ["run", "--config", "/etc/caddy/Caddyfile", "--adapter", "caddyfile"]', runtime_stage)
        self.assertIn("USER 0:0", runtime_stage)
        final_stage = console_text.split("FROM console-runtime-base AS console-runtime", 1)[1]
        self.assertIn("USER 65534:65534", final_stage)
        self.assertIn("COPY --from=console-build", final_stage)

    def test_console_caddy_module_pins_patched_versions_and_standard_modules(self):
        go_mod = CONSOLE_CADDY_GO_MOD_PATH.read_text(encoding="utf-8")
        self.assertIn("module github.com/digitalygo/envai-teams/apps/console/caddy", go_mod)
        self.assertIn("go 1.26.12", go_mod)
        self.assertIn("require github.com/caddyserver/caddy/v2 v2.11.9", go_mod)
        self.assertIn("golang.org/x/net v0.64.0", go_mod)
        self.assertNotIn("golang.org/x/net v0.60.0", go_mod)
        main_go = CONSOLE_CADDY_MAIN_GO_PATH.read_text(encoding="utf-8")
        self.assertIn('caddycmd "github.com/caddyserver/caddy/v2/cmd"', main_go)
        self.assertIn('_ "github.com/caddyserver/caddy/v2/modules/standard"', main_go)
        self.assertIn("caddycmd.Main()", main_go)
        dockerignore = CONSOLE_DOCKERIGNORE_PATH.read_text(encoding="utf-8")
        self.assertIn("!caddy", dockerignore)
        self.assertIn("!caddy/**", dockerignore)
        self.assertTrue((CONSOLE_CADDY_GO_MOD_PATH.parent / "go.sum").is_file())

    def test_ci_spec_documents_scoped_docker_publish_exception(self):
        ci_spec_path = WORKFLOW_PATH.parent.parent / "ci-spec.md"
        self.assertTrue(ci_spec_path.is_file())
        spec_text = ci_spec_path.read_text(encoding="utf-8")
        for expected in (
            "digitalygo/envai-teams",
            ".github/workflows/docker-publish-staged.yml",
            "validate, promote, dispatch, notify",
            "ubuntu-24.04",
            "2026-11-28",
            "console-runtime",
            "DIGITALYGO_CONTAINER_VERSION",
        ):
            self.assertIn(expected, spec_text)


class TestKChatNotificationExecution(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        notify_block = extract_job_block(load_workflow_text(), "notify")
        cls.script = extract_step_run_script(extract_steps(notify_block)[-1])

    def setUp(self):
        self.temp_dir = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp_dir.cleanup)
        self.work_dir = Path(self.temp_dir.name)

        self.requests: list[dict] = []
        self.response_status = 200
        test_case = self

        class Handler(http.server.BaseHTTPRequestHandler):
            def do_POST(self):
                length = int(self.headers.get("Content-Length", "0"))
                body = self.rfile.read(length).decode("utf-8")
                test_case.requests.append(
                    {
                        "path": self.path,
                        "content_type": self.headers.get("Content-Type"),
                        "body": json.loads(body),
                    }
                )
                self.send_response(test_case.response_status)
                self.end_headers()

            def log_message(self, format, *args):
                return

        self.server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        self.thread = threading.Thread(target=self.server.serve_forever, daemon=True)
        self.thread.start()
        self.addCleanup(self._stop_server)
        self.webhook_url = f"http://127.0.0.1:{self.server.server_port}/webhook"

    def _stop_server(self):
        self.server.shutdown()
        self.server.server_close()
        self.thread.join(timeout=5)

    def run_notify(self, overrides: dict[str, str] | None = None) -> subprocess.CompletedProcess[str]:
        env = {
            "PATH": os.environ["PATH"],
            "GITHUB_REPOSITORY": "digitalygo/1-1-5-envai-aaas",
            "KCHAT_WEBHOOK_URL": self.webhook_url,
            "RELEASE_TAG": "v1.2.3",
            "BRANCH": "main",
            "COMMIT_SHA": "0123456789abcdef0123456789abcdef01234567",
            "VALIDATE_RESULT": "success",
            "BUILD_SCAN_RESULT": "success",
            "PROMOTE_RESULT": "success",
            "DISPATCH_RESULT": "success",
            "CONTROL_PLANE_REF": "",
            "EXECUTION_PLANE_REF": "",
            "EDGE_REF": "",
            "CONSOLE_REF": "",
            "CONTROL_PLANE_STATUS": "success",
            "EXECUTION_PLANE_STATUS": "success",
            "EDGE_STATUS": "success",
            "CONSOLE_STATUS": "success",
        }
        if overrides:
            env.update(overrides)
        return subprocess.run(
            ["bash", "-e", "-c", self.script],
            cwd=self.work_dir,
            env=env,
            capture_output=True,
            text=True,
            timeout=10,
            check=False,
        )

    def test_success_chain_sends_literal_green_check_prefix_and_component_details(self):
        result = self.run_notify(
            {
                "CONTROL_PLANE_REF": "ghcr.io/digitalygo/1-1-5-envai-aaas-control-plane@sha256:" + "a" * 64,
                "EXECUTION_PLANE_REF": "ghcr.io/digitalygo/1-1-5-envai-aaas-execution-plane@sha256:" + "b" * 64,
                "EDGE_REF": "ghcr.io/digitalygo/1-1-5-envai-aaas-edge@sha256:" + "c" * 64,
                "CONSOLE_REF": "ghcr.io/digitalygo/1-1-5-envai-aaas-console@sha256:" + "d" * 64,
            }
        )
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(len(self.requests), 1)
        self.assertEqual(self.requests[0]["content_type"], "application/json")
        text = self.requests[0]["body"]["text"]
        self.assertTrue(text.startswith("✅"), f"expected ✅ prefix, got: {text!r}")
        self.assertIn(
            "✅ Docker publish success for digitalygo/1-1-5-envai-aaas v1.2.3 (main) at 0123456789abcdef0123456789abcdef01234567",
            text,
        )
        self.assertIn("control-plane: success (ghcr.io/digitalygo/1-1-5-envai-aaas-control-plane@sha256:", text)
        self.assertIn("console: success (ghcr.io/digitalygo/1-1-5-envai-aaas-console@sha256:", text)

    def test_failed_chain_sends_literal_red_cross_prefix_and_failed_step_detail(self):
        result = self.run_notify(
            {
                "BUILD_SCAN_RESULT": "failure",
                "PROMOTE_RESULT": "failure",
                "DISPATCH_RESULT": "skipped",
                "CONTROL_PLANE_STATUS": "failure:secret",
                "EXECUTION_PLANE_STATUS": "skipped",
                "EDGE_STATUS": "success",
                "CONSOLE_STATUS": "skipped",
            }
        )
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(len(self.requests), 1)
        text = self.requests[0]["body"]["text"]
        self.assertTrue(text.startswith("❌"), f"expected ❌ prefix, got: {text!r}")
        self.assertIn(
            "❌ Docker publish failed for digitalygo/1-1-5-envai-aaas v1.2.3 (main) at 0123456789abcdef0123456789abcdef01234567",
            text,
        )
        self.assertIn("control-plane: failed (secret)", text)
        self.assertIn("execution-plane: not run", text)
        self.assertIn("edge: success (scanned)", text)

    def test_missing_webhook_url_skips_without_failing(self):
        result = self.run_notify({"KCHAT_WEBHOOK_URL": ""})
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(self.requests, [])
        self.assertIn("KChat notification skipped: KCHAT_WEBHOOK_URL is not configured", result.stdout)

    def test_webhook_http_error_is_non_blocking(self):
        self.response_status = 500
        result = self.run_notify()
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(len(self.requests), 1)
        self.assertIn("::warning::KChat notification delivery failed with HTTP 500; continuing", result.stdout)


class TestValidateReleaseExecution(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        validate_block = extract_job_block(load_workflow_text(), "validate")
        steps = extract_steps(validate_block)
        resolve_step = next(step for step in steps if "id: resolve" in step)
        verify_step = next(step for step in steps if "id: verify" in step)
        cls.resolve_script = extract_step_run_script(resolve_step)
        cls.verify_script = extract_step_run_script(verify_step)

    def setUp(self):
        self.temp_dir = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp_dir.cleanup)
        self.base_dir = Path(self.temp_dir.name)
        self.origin_dir = self.base_dir / "origin.git"
        self.repo_dir = self.base_dir / "repo"
        self.github_output = self.base_dir / "github_output.txt"
        self.github_output.write_text("", encoding="utf-8")
        self._git(self.base_dir, "init", "--bare", "--initial-branch=main", str(self.origin_dir))
        self._git(self.base_dir, "clone", str(self.origin_dir), str(self.repo_dir))
        self._git(self.repo_dir, "config", "user.name", "Test Bot")
        self._git(self.repo_dir, "config", "user.email", "test@example.invalid")

    def _git(self, cwd: Path, *args: str) -> str:
        proc = subprocess.run(
            ["git", *args],
            cwd=cwd,
            capture_output=True,
            text=True,
            timeout=10,
            check=True,
        )
        return proc.stdout.strip()

    def _commit_file(self, name: str, content: str, message: str) -> str:
        (self.repo_dir / name).write_text(content, encoding="utf-8")
        self._git(self.repo_dir, "add", name)
        self._git(self.repo_dir, "commit", "-m", message)
        return self._git(self.repo_dir, "rev-parse", "HEAD")

    def _run_step(self, script: str, extra_env: dict[str, str]) -> subprocess.CompletedProcess[str]:
        env = {
            "PATH": os.environ["PATH"],
            "GITHUB_OUTPUT": str(self.github_output),
            "GITHUB_REPOSITORY": "digitalygo/1-1-5-envai-aaas",
        }
        env.update(extra_env)
        return subprocess.run(
            ["bash", "-euo", "pipefail", "-c", script],
            cwd=self.repo_dir,
            env=env,
            capture_output=True,
            text=True,
            timeout=10,
            check=False,
        )

    def _parse_github_output(self) -> dict[str, str]:
        outputs: dict[str, str] = {}
        for line in self.github_output.read_text(encoding="utf-8").splitlines():
            if "=" in line:
                key, value = line.split("=", 1)
                outputs[key] = value
        return outputs

    def test_matching_annotated_tag_succeeds_even_with_decoy_branch(self):
        release_sha = self._commit_file("app.txt", "v1", "release commit")
        self._git(self.repo_dir, "push", "origin", "main")
        self._git(self.repo_dir, "tag", "-a", "v1.2.3", "-m", "Release v1.2.3", release_sha)
        self._git(self.repo_dir, "push", "origin", "refs/tags/v1.2.3")

        self._git(self.repo_dir, "checkout", "-b", "v1.2.3")
        decoy_sha = self._commit_file("decoy.txt", "branch", "decoy commit on same-named branch")
        self._git(self.repo_dir, "push", "origin", "refs/heads/v1.2.3")
        self.assertNotEqual(release_sha, decoy_sha)

        self._git(self.repo_dir, "checkout", "--detach", release_sha)

        resolve_proc = self._run_step(self.resolve_script, {"RELEASE_TAG": "v1.2.3"})
        self.assertEqual(resolve_proc.returncode, 0, resolve_proc.stderr)
        outputs = self._parse_github_output()
        self.assertEqual(outputs["tag"], "v1.2.3")
        self.assertEqual(outputs["branch"], "main")

        verify_proc = self._run_step(
            self.verify_script,
            {"BRANCH": outputs["branch"], "RELEASE_TAG": outputs["tag"]},
        )
        self.assertEqual(verify_proc.returncode, 0, verify_proc.stdout + verify_proc.stderr)
        outputs = self._parse_github_output()
        self.assertEqual(outputs["sha"], release_sha)
        self.assertEqual(outputs["short_sha"], release_sha[:12])

    def test_head_on_same_named_branch_fails_closed_on_tag_mismatch(self):
        tag_sha = self._commit_file("app.txt", "v1", "release commit")
        self._git(self.repo_dir, "push", "origin", "main")
        self._git(self.repo_dir, "tag", "-a", "v1.2.3", "-m", "Release v1.2.3", tag_sha)
        self._git(self.repo_dir, "push", "origin", "refs/tags/v1.2.3")

        self._git(self.repo_dir, "checkout", "-b", "v1.2.3")
        branch_sha = self._commit_file("decoy.txt", "branch", "branch commit")
        self._git(self.repo_dir, "push", "origin", "refs/heads/v1.2.3")
        self._git(self.repo_dir, "checkout", "--detach", branch_sha)

        verify_proc = self._run_step(
            self.verify_script,
            {"BRANCH": "main", "RELEASE_TAG": "v1.2.3"},
        )
        self.assertNotEqual(verify_proc.returncode, 0)
        self.assertIn("does not match refs/tags/v1.2.3", verify_proc.stdout + verify_proc.stderr)
        self.assertNotIn("sha", self._parse_github_output())

    def test_missing_tag_fails_closed_even_when_branch_exists(self):
        main_sha = self._commit_file("app.txt", "v1", "main commit")
        self._git(self.repo_dir, "push", "origin", "main")
        self._git(self.repo_dir, "checkout", "-b", "v1.2.3", main_sha)
        self._git(self.repo_dir, "push", "origin", "v1.2.3")
        self._git(self.repo_dir, "checkout", "--detach", main_sha)

        verify_proc = self._run_step(
            self.verify_script,
            {"BRANCH": "main", "RELEASE_TAG": "v1.2.3"},
        )
        self.assertNotEqual(verify_proc.returncode, 0)
        self.assertIn("refs/tags/v1.2.3", verify_proc.stdout + verify_proc.stderr)
        self.assertNotIn("sha", self._parse_github_output())

    def test_tag_not_reachable_from_release_branch_fails_closed(self):
        self._commit_file("app.txt", "v1", "main commit")
        self._git(self.repo_dir, "push", "origin", "main")
        self._git(self.repo_dir, "checkout", "-b", "side")
        side_sha = self._commit_file("side.txt", "side", "unmerged commit")
        self._git(self.repo_dir, "tag", "-a", "v1.2.3", "-m", "Unmerged release", side_sha)
        self._git(self.repo_dir, "push", "origin", "refs/tags/v1.2.3")
        self._git(self.repo_dir, "checkout", "--detach", side_sha)

        verify_proc = self._run_step(
            self.verify_script,
            {"BRANCH": "main", "RELEASE_TAG": "v1.2.3"},
        )
        self.assertNotEqual(verify_proc.returncode, 0)
        self.assertIn("is not reachable from release branch 'main'", verify_proc.stdout + verify_proc.stderr)
        self.assertNotIn("sha", self._parse_github_output())

    def test_missing_release_branch_fails_closed(self):
        release_sha = self._commit_file("app.txt", "v1", "main commit")
        self._git(self.repo_dir, "push", "origin", "main")
        self._git(self.repo_dir, "tag", "-a", "v1.2.3-beta.1", "-m", "Beta release", release_sha)
        self._git(self.repo_dir, "push", "origin", "refs/tags/v1.2.3-beta.1")
        self._git(self.repo_dir, "checkout", "--detach", release_sha)

        verify_proc = self._run_step(
            self.verify_script,
            {"BRANCH": "beta", "RELEASE_TAG": "v1.2.3-beta.1"},
        )
        self.assertNotEqual(verify_proc.returncode, 0)
        self.assertIn("Release branch 'beta' was not found", verify_proc.stdout + verify_proc.stderr)
        self.assertNotIn("sha", self._parse_github_output())


class TestControlPlaneRuntimeAptOrdering(unittest.TestCase):
    def test_runtime_apt_block_orders_update_upgrade_install_cleanup(self):
        block = extract_runtime_apt_block(load_control_plane_final_stage())
        previous = -1
        for pattern in APT_STEPS:
            match = re.search(pattern, block)
            self.assertIsNotNone(match, f"missing apt step: {pattern}")
            self.assertGreater(match.start(), previous)
            previous = match.start()


if __name__ == "__main__":
    unittest.main()
