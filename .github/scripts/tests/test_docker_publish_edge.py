import importlib.util
import os
import sys
import tempfile
import unittest
from pathlib import Path
from types import SimpleNamespace

TESTS_DIR = Path(__file__).resolve().parent
HELPER_PATH = TESTS_DIR.parent / "docker-publish.py"
HELPER_SPEC = importlib.util.spec_from_file_location("docker_publish_edge", HELPER_PATH)
assert HELPER_SPEC is not None and HELPER_SPEC.loader is not None
helper = importlib.util.module_from_spec(HELPER_SPEC)
sys.modules[HELPER_SPEC.name] = helper
HELPER_SPEC.loader.exec_module(helper)

RELEASE_WORKFLOW_PATH = TESTS_DIR.parent.parent / "workflows" / "release-automation-ci.yml"

BASE_IMAGE = "ghcr.io/example/envai-teams"
CP_IMAGE = f"{BASE_IMAGE}-control-plane"
EP_IMAGE = f"{BASE_IMAGE}-execution-plane"
EDGE_IMAGE = f"{BASE_IMAGE}-edge"
CONSOLE_IMAGE = f"{BASE_IMAGE}-console"
CP_DIGEST = "sha256:" + "ab12" * 16
EP_DIGEST = "sha256:" + "cd34" * 16
EDGE_DIGEST = "sha256:" + "12ab" * 16
CONSOLE_DIGEST = "sha256:" + "34cd" * 16
RELEASE = "v1.2.3"
SHA = "8360b2b7e4178fc6b538aab5b248ed3082c169d3"
SHORT_SHA = SHA[:12]


def build_evidence_set():
    return {
        "control-plane": helper.BuildEvidence("control-plane", CP_IMAGE, CP_DIGEST, RELEASE, SHA),
        "execution-plane": helper.BuildEvidence("execution-plane", EP_IMAGE, EP_DIGEST, RELEASE, SHA),
        "edge": helper.BuildEvidence("edge", EDGE_IMAGE, EDGE_DIGEST, RELEASE, SHA),
        "console": helper.BuildEvidence("console", CONSOLE_IMAGE, CONSOLE_DIGEST, RELEASE, SHA),
    }


class TestFixedComponentSet(unittest.TestCase):
    def test_expected_components_are_exactly_four_in_order(self):
        self.assertEqual(helper.EXPECTED_COMPONENTS, ("control-plane", "execution-plane", "edge", "console"))

    def test_write_read_roundtrip_includes_edge_and_console(self):
        with tempfile.TemporaryDirectory() as tmp:
            path = os.path.join(tmp, "edge.json")
            written = helper.write_evidence(
                component="edge",
                image=EDGE_IMAGE,
                digest=EDGE_DIGEST,
                release=RELEASE,
                sha=SHA,
                output_path=path,
            )
            loaded = helper.load_evidence(path)
            self.assertEqual(written.component, "edge")
            self.assertEqual(loaded.image, EDGE_IMAGE)
            self.assertEqual(loaded.digest, EDGE_DIGEST)

            console_path = os.path.join(tmp, "console.json")
            written_console = helper.write_evidence(
                component="console",
                image=CONSOLE_IMAGE,
                digest=CONSOLE_DIGEST,
                release=RELEASE,
                sha=SHA,
                output_path=console_path,
            )
            loaded_console = helper.load_evidence(console_path)
            self.assertEqual(written_console.component, "console")
            self.assertEqual(loaded_console.image, CONSOLE_IMAGE)
            self.assertEqual(loaded_console.digest, CONSOLE_DIGEST)

    def test_validate_accepts_four_component_set(self):
        validated = helper.validate_evidence_set(
            list(build_evidence_set().values()),
            expected_image_base=BASE_IMAGE,
            expected_release=RELEASE,
            expected_sha=SHA,
        )
        self.assertEqual(list(validated), ["control-plane", "execution-plane", "edge", "console"])

    def test_validate_rejects_missing_console_evidence(self):
        components = build_evidence_set()
        with self.assertRaises(helper.DockerPublishError):
            helper.validate_evidence_set(
                [components["control-plane"], components["execution-plane"], components["edge"]],
                expected_image_base=BASE_IMAGE,
                expected_release=RELEASE,
                expected_sha=SHA,
            )

    def test_load_evidence_rejects_malformed_console_evidence(self):
        with tempfile.TemporaryDirectory() as tmp:
            bad_json = os.path.join(tmp, "console-bad.json")
            Path(bad_json).write_text("{not-json", encoding="utf-8")
            with self.assertRaises(helper.DockerPublishError):
                helper.load_evidence(bad_json)

            bad_digest = os.path.join(tmp, "console-bad-digest.json")
            Path(bad_digest).write_text(
                f'{{"component":"console","image":"{CONSOLE_IMAGE}","digest":"bad","release":"{RELEASE}","sha":"{SHA}"}}',
                encoding="utf-8",
            )
            with self.assertRaises(helper.DockerPublishError):
                helper.load_evidence(bad_digest)


class TestPromotionPlan(unittest.TestCase):
    def test_plan_orders_version_and_pin_before_aliases(self):
        plan = helper.plan_promotion(
            build_evidence_set(),
            release_tag=RELEASE,
            channel="stable",
            short_sha=SHORT_SHA,
            alias_eligible=True,
        )
        actual = [(target.name, target.tag) for _, target in plan]
        expected = [
            (CP_IMAGE, "1.2.3"),
            (CP_IMAGE, f"1.2.3-{SHORT_SHA}"),
            (EP_IMAGE, "1.2.3"),
            (EP_IMAGE, f"1.2.3-{SHORT_SHA}"),
            (EDGE_IMAGE, "1.2.3"),
            (EDGE_IMAGE, f"1.2.3-{SHORT_SHA}"),
            (CONSOLE_IMAGE, "1.2.3"),
            (CONSOLE_IMAGE, f"1.2.3-{SHORT_SHA}"),
            (CP_IMAGE, "1.2"),
            (EP_IMAGE, "1.2"),
            (EDGE_IMAGE, "1.2"),
            (CONSOLE_IMAGE, "1.2"),
            (CP_IMAGE, "1"),
            (EP_IMAGE, "1"),
            (EDGE_IMAGE, "1"),
            (CONSOLE_IMAGE, "1"),
            (CP_IMAGE, "latest"),
            (EP_IMAGE, "latest"),
            (EDGE_IMAGE, "latest"),
            (CONSOLE_IMAGE, "latest"),
        ]
        self.assertEqual(actual, expected)

    def test_promotion_writes_edge_and_console_outputs(self):
        fake = _EmptyRegistryRunner()
        with tempfile.TemporaryDirectory() as tmp:
            out_file = os.path.join(tmp, "gh_out.txt")
            helper.promote_images(
                build_evidence_set(),
                release_tag=RELEASE,
                channel="stable",
                sha=SHA,
                short_sha=SHORT_SHA,
                alias_eligible=False,
                runner=fake,
                output_path=out_file,
            )
            content = Path(out_file).read_text(encoding="utf-8")
            self.assertIn(f"edge_reference={EDGE_IMAGE}@{EDGE_DIGEST}\n", content)
            self.assertIn(f"edge_digest={EDGE_DIGEST}\n", content)
            self.assertIn(f"console_reference={CONSOLE_IMAGE}@{CONSOLE_DIGEST}\n", content)
            self.assertIn(f"console_digest={CONSOLE_DIGEST}\n", content)
            self.assertIn(f"execution_plane_reference={EP_IMAGE}@{EP_DIGEST}\n", content)

    def test_promote_requires_all_four_components(self):
        components = build_evidence_set()
        del components["console"]
        fake = _EmptyRegistryRunner()
        with self.assertRaises(helper.DockerPublishError):
            helper.promote_images(
                components,
                release_tag=RELEASE,
                channel="stable",
                sha=SHA,
                short_sha=SHORT_SHA,
                alias_eligible=False,
                runner=fake,
            )
        self.assertEqual(fake.calls, [])


class _EmptyRegistryRunner:
    def __init__(self):
        self.tags = {}
        self.calls = []

    def __call__(self, cmd, **kwargs):
        self.calls.append(list(cmd))
        if cmd[1] == "digest" and "@" not in cmd[-1]:
            if cmd[-1] in self.tags:
                return SimpleNamespace(returncode=0, stdout=self.tags[cmd[-1]] + "\n", stderr="")
            return SimpleNamespace(returncode=1, stdout="", stderr="MANIFEST_UNKNOWN: manifest unknown")
        if cmd[1] == "digest":
            digest = cmd[-1].split("@", 1)[1]
            return SimpleNamespace(returncode=0, stdout=digest + "\n", stderr="")
        if cmd[1] == "tag":
            image, digest = cmd[2].split("@", 1)
            self.tags[f"{image}:{cmd[3]}"] = digest
            return SimpleNamespace(returncode=0, stdout="", stderr="")
        return SimpleNamespace(returncode=1, stdout="", stderr="unsupported")


class TestReleaseAutomationEdgeJob(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.workflow_text = RELEASE_WORKFLOW_PATH.read_text(encoding="utf-8")

    def test_python_job_is_kept(self):
        self.assertIn("  release-automation:", self.workflow_text)
        self.assertIn("python3 -m unittest discover -s .github/scripts/tests -v", self.workflow_text)

    def test_edge_image_job_runs_deterministic_test_command(self):
        self.assertIn("  edge-image:", self.workflow_text)
        self.assertIn("name: Edge image integration", self.workflow_text)
        self.assertIn("run: make test-edge", self.workflow_text)

    def test_edge_job_is_part_of_reusable_workflow(self):
        self.assertIn("workflow_call:", self.workflow_text)
        self.assertIn("actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1", self.workflow_text)


if __name__ == "__main__":
    unittest.main()
