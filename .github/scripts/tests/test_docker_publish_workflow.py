import re
import unittest
from pathlib import Path

WORKFLOW_PATH = Path(__file__).resolve().parent.parent.parent / "workflows" / "docker-publish.yml"
CONTROL_PLANE_DOCKERFILE_PATH = Path(__file__).resolve().parent.parent.parent.parent / "Dockerfile.control-plane"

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


class TestDockerPublishWorkflowRegression(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.workflow_text = load_workflow_text()
        cls.build_scan_block = extract_job_block(cls.workflow_text, "build-scan")
        cls.promote_block = extract_job_block(cls.workflow_text, "promote")
        cls.dispatch_block = extract_job_block(cls.workflow_text, "dispatch")
        cls.notify_block = extract_job_block(cls.workflow_text, "notify")

    def test_promote_checkout_precedes_evidence_download(self):
        steps = extract_steps(self.promote_block)
        checkout_idx = None
        first_download_idx = None
        for idx, step in enumerate(steps):
            if "actions/checkout@" in step and checkout_idx is None:
                checkout_idx = idx
            if "actions/download-artifact@" in step and first_download_idx is None:
                first_download_idx = idx
        self.assertIsNotNone(checkout_idx)
        self.assertIsNotNone(first_download_idx)
        self.assertLess(checkout_idx, first_download_idx)

    def test_exact_named_evidence_downloads(self):
        steps = extract_steps(self.promote_block)
        downloaded_names: list[str] = []
        for step in steps:
            if "actions/download-artifact@" in step:
                match = re.search(r"with:[\s\S]*?\bname:\s*([^\s\n]+)", step)
                if match:
                    downloaded_names.append(match.group(1))
        self.assertEqual(
            downloaded_names,
            ["evidence-control-plane", "evidence-execution-plane", "evidence-edge"],
        )

    def test_promote_needs_full_build_scan(self):
        needs_match = re.search(r"needs:\s*\n((?:\s+-\s+[^\n]+\n)+)", self.promote_block)
        self.assertIsNotNone(needs_match)
        needs_lines = needs_match.group(1)
        self.assertIn("- build-scan", needs_lines)
        self.assertIn("- validate", needs_lines)
        fail_fast_match = re.search(r"fail-fast:\s*(false|true)", self.build_scan_block)
        self.assertIsNotNone(fail_fast_match)
        self.assertEqual(fail_fast_match.group(1), "false")

    def test_no_promote_if_always(self):
        job_header = self.promote_block.split("    steps:")[0]
        self.assertNotIn("if: always()", job_header)
        self.assertNotIn("always()", job_header)

    def test_exporter_outputs_and_no_build_tags(self):
        steps = extract_steps(self.build_scan_block)
        build_step = None
        for step in steps:
            if "docker/build-push-action@" in step:
                build_step = step
                break
        self.assertIsNotNone(build_step)
        self.assertNotIn("tags:", build_step)
        self.assertIn("push-by-digest=true", build_step)
        self.assertIn("type=image", build_step)

    def test_status_capture_and_upload_always(self):
        steps = extract_steps(self.build_scan_block)
        step_ids: set[str] = set()
        for step in steps:
            match = re.search(r"id:\s*([a-zA-Z0-9_-]+)", step)
            if match:
                step_ids.add(match.group(1))
        for expected_id in ("build", "digest", "vuln", "secret", "evidence", "evidence_upload"):
            self.assertIn(expected_id, step_ids)

        status_write_step = None
        status_upload_step = None
        for step in steps:
            if "Write status artifact" in step:
                status_write_step = step
            if "Upload status artifact" in step:
                status_upload_step = step

        self.assertIsNotNone(status_write_step)
        self.assertIsNotNone(status_upload_step)
        self.assertIn("if: always()", status_write_step)
        self.assertIn("if: always()", status_upload_step)
        self.assertIn('"evidence_upload": "${{ steps.evidence_upload.outcome }}"', status_write_step)
        self.assertIn("actions/upload-artifact@043fb46d1a93c77aae656e7c1c64a875d1fc6a0a", status_upload_step)

    def test_build_scan_matrix_covers_exact_components(self):
        matrix_match = re.search(r"matrix:\s*\n\s+include:\s*\n([\s\S]*?)\n    env:", self.build_scan_block)
        self.assertIsNotNone(matrix_match)
        matrix_text = matrix_match.group(1)
        components = re.findall(r"- component:\s*([a-z0-9-]+)", matrix_text)
        self.assertEqual(components, ["control-plane", "execution-plane", "edge"])
        self.assertIn("context: ./infra/edge", matrix_text)
        self.assertIn("file: ./Dockerfile.edge", matrix_text)
        self.assertIn("file: ./Dockerfile.control-plane", matrix_text)
        self.assertIn("file: ./Dockerfile.execution-plane", matrix_text)

    def test_validate_requires_all_three_dockerfiles(self):
        validate_block = extract_job_block(self.workflow_text, "validate")
        for dockerfile in ("./Dockerfile.control-plane", "./Dockerfile.execution-plane", "./Dockerfile.edge"):
            self.assertIn(dockerfile, validate_block)

    def test_promote_declares_edge_outputs(self):
        outputs_part = self.promote_block.split("    steps:")[0]
        self.assertIn("edge_reference:", outputs_part)
        self.assertIn("edge_digest:", outputs_part)
        self.assertIn("control_plane_reference:", outputs_part)
        self.assertIn("execution_plane_reference:", outputs_part)

    def test_promote_passes_three_evidence_files(self):
        self.assertIn(
            "--evidence evidence/evidence-control-plane.json evidence/evidence-execution-plane.json evidence/evidence-edge.json",
            self.promote_block,
        )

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
        self.assertNotIn("repository", keys)
        self.assertNotIn("tag", keys)
        self.assertNotIn("sha", keys)

    def test_notify_always_and_includes_all_component_statuses(self):
        job_header = self.notify_block.split("    steps:")[0]
        self.assertIn("if: always()", job_header)
        steps = extract_steps(self.notify_block)
        downloaded_names: list[str] = []
        for step in steps:
            if "actions/download-artifact@" in step:
                self.assertIn("continue-on-error: true", step)
                self.assertIn("3e5f45b2cfb9172054b4087a40e8e0b5a5461e7c", step)
                match = re.search(r"with:[\s\S]*?\bname:\s*([^\s\n]+)", step)
                if match:
                    downloaded_names.append(match.group(1))
        self.assertEqual(
            downloaded_names,
            ["status-control-plane", "status-execution-plane", "status-edge"],
        )
        notification_step = steps[-1]
        self.assertIn("for component in control-plane execution-plane edge", notification_step)
        self.assertIn('control-plane) component_ref="${CONTROL_PLANE_REF}"', notification_step)
        self.assertIn('execution-plane) component_ref="${EXECUTION_PLANE_REF}"', notification_step)
        self.assertIn('edge) component_ref="${EDGE_REF}"', notification_step)
        self.assertIn('${component}: ${component_status}', notification_step)

    def test_notification_details_names_evidence_upload_failure(self):
        steps = extract_steps(self.notify_block)
        notification_step = steps[-1]
        self.assertIn("failed_step=", notification_step)
        import subprocess, json
        sample_status = {
            "component": "control-plane",
            "status": "failure",
            "build": "success",
            "digest": "success",
            "vuln": "success",
            "secret": "success",
            "evidence": "success",
            "evidence_upload": "failure",
        }
        proc = subprocess.run(
            ["jq", "-r", 'to_entries[] | select(.key != "component" and .key != "status" and .value == "failure") | .key'],
            input=json.dumps(sample_status),
            text=True,
            capture_output=True,
            check=True,
        )
        failed_step = proc.stdout.strip()
        self.assertEqual(failed_step, "evidence_upload")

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
        self.assertNotIn("|| github", self.dispatch_block)
        self.assertNotIn("||", env_match.group(1))
        self.assertNotIn("github", env_match.group(1))
        steps = extract_steps(self.dispatch_block)
        self.assertIn('if [ -z "${RELEASE_TAG}" ] || [ -z "${COMMIT_SHA}" ]', steps[0])

    def test_canonical_artifact_pins_and_timeout(self):
        self.assertIn("actions/upload-artifact@043fb46d1a93c77aae656e7c1c64a875d1fc6a0a", self.workflow_text)
        self.assertIn("actions/download-artifact@3e5f45b2cfb9172054b4087a40e8e0b5a5461e7c", self.workflow_text)
        self.assertNotIn("actions/upload-artifact@4cec3d8aa04e39d1a68397de0c4cd6fb9dce8ec1", self.workflow_text)
        self.assertNotIn("actions/download-artifact@fa0a91b85d4f404e444e00e005971372dc801d16", self.workflow_text)
        self.assertIn("timeout-minutes: 45", self.build_scan_block)

    def test_no_redundant_validate_image_output(self):
        validate_block = extract_job_block(self.workflow_text, "validate")
        outputs_part = validate_block.split("    steps:")[0]
        self.assertIn("image_base:", outputs_part)
        self.assertNotIn("image:", outputs_part)
        steps = extract_steps(validate_block)
        resolve_step = steps[0]
        self.assertIn('echo "image_base=${image_base}"', resolve_step)
        self.assertNotIn('echo "image=${image_base}"', resolve_step)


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
