import hashlib
import json
import tempfile
import unittest
from pathlib import Path
from types import SimpleNamespace
from unittest.mock import patch

from test_docker_publish import (
    BASE_IMAGE, MANIFEST, RELEASE, SHA, SHORT_SHA, OTHER_DIGEST,
    helper,
)

def result(stdout="", code=0, stderr=""):
    return SimpleNamespace(returncode=code, stdout=stdout, stderr=stderr)


def layout_fixture(path, *, architecture="amd64", media="application/vnd.oci.image.manifest.v1+json", payload=b"test-layer"):
    blobs = path / "blobs" / "sha256"
    blobs.mkdir(parents=True)
    (path / "oci-layout").write_text('{"imageLayoutVersion":"1.0.0"}')

    def blob(content, media_type):
        data = content if isinstance(content, bytes) else json.dumps(content, separators=(",", ":")).encode()
        digest = hashlib.sha256(data).hexdigest()
        (blobs / digest).write_bytes(data)
        return {"mediaType": media_type, "digest": "sha256:" + digest, "size": len(data)}

    config = blob({"os": "linux", "architecture": architecture}, "application/vnd.oci.image.config.v1+json")
    layer = blob(payload, "application/vnd.oci.image.layer.v1.tar")
    manifest = blob({"schemaVersion": 2, "mediaType": media, "config": config, "layers": [layer]}, media)
    (path / "index.json").write_text(json.dumps({"schemaVersion": 2, "manifests": [manifest]}))
    return manifest["digest"], layer["digest"]


class Registry:
    def __init__(self, *, error_at=None, final_mismatch=False, wrong_push=False):
        self.error_at = error_at
        self.final_mismatch = final_mismatch
        self.wrong_push = wrong_push
        self.calls = []
        self.copied = set()

    def __call__(self, cmd, **kwargs):
        self.calls.append(cmd)
        command, ref = cmd[1], cmd[-1]
        if command == "push":
            if self.error_at and self.error_at in ref:
                return result(code=1, stderr="push failed")
            self.copied.add(ref)
            return result("wrong" if self.wrong_push else ref)
        if command == "manifest":
            return result(MANIFEST) if ref in self.copied else result(code=1, stderr="MANIFEST_UNKNOWN")
        if command == "digest":
            if "@" not in ref:
                return result(code=1, stderr="MANIFEST_UNKNOWN")
            return result(OTHER_DIGEST if self.final_mismatch else ref.split("@")[1])
        return result(code=1, stderr="unexpected registry operation")

    @property
    def writes(self):
        return [cmd for cmd in self.calls if cmd[:2] in (["crane", "copy"], ["crane", "push"], ["crane", "tag"])]


class TestLocalStaging(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.evidence = {}
        for component in helper.EXPECTED_COMPONENTS:
            digest, _ = layout_fixture(self.root / component, payload=component.encode())
            self.evidence[component] = helper.BuildEvidence(component, BASE_IMAGE + "-" + component, digest, RELEASE, SHA)

    def test_only_exact_manifest_and_blob_bytes_are_accepted(self):
        with tempfile.TemporaryDirectory() as tmp:
            layout = Path(tmp)
            digest, layer = layout_fixture(layout)
            self.assertEqual(helper.verify_oci_layout(tmp, digest), digest)
            with self.assertRaises(helper.DockerPublishError):
                helper.verify_oci_layout(tmp, OTHER_DIGEST)
            (layout / "blobs" / "sha256" / layer.split(":")[1]).write_bytes(b"evil-layer")
            with self.assertRaises(helper.DockerPublishError):
                helper.verify_oci_layout(tmp, digest)

    def test_rejects_nonamd64_and_more_than_one_manifest(self):
        with tempfile.TemporaryDirectory() as tmp:
            layout = Path(tmp)
            digest, _ = layout_fixture(layout, architecture="arm64")
            with self.assertRaises(helper.DockerPublishError):
                helper.verify_oci_layout(tmp, digest)
            index = layout / "index.json"
            content = json.loads(index.read_text())
            content["manifests"] *= 2
            index.write_text(json.dumps(content))
            with self.assertRaises(helper.DockerPublishError):
                helper.verify_oci_layout(tmp, digest)

    def prepare(self, runner, components=None, release=RELEASE, channel="stable"):
        selected = components if components is not None else {
            c: helper.BuildEvidence(ev.component, ev.image, ev.digest, release, ev.sha)
            for c, ev in self.evidence.items()
        }
        return helper.prepare_local_promotion(
            selected, image_base=BASE_IMAGE, layout_root=str(self.root),
            release_tag=release, channel=channel, short_sha=SHORT_SHA, sha=SHA,
            alias_eligible=True, runner=runner,
        )

    def test_every_channel_verifies_four_local_layouts_before_four_exact_pushes(self):
        for release, channel in [
            ("v1.2.3", "stable"), ("v1.2.3-dev.1", "dev"),
            ("v1.2.3-alpha.1", "alpha"), ("v1.2.3-beta.1", "beta"),
        ]:
            with self.subTest(channel=channel):
                runner = Registry()
                self.prepare(runner, release=release, channel=channel)
                expected = [["crane", "push", str(self.root / ev.component), ev.image + "@" + ev.digest] for ev in self.evidence.values()]
                self.assertEqual(runner.writes, expected)
                first_push = runner.calls.index(expected[0])
                last_push = runner.calls.index(expected[-1])
                self.assertEqual(len([c for c in runner.calls[:first_push] if c[:2] == ["crane", "digest"]]), 4)
                for ev in self.evidence.values():
                    self.assertIn(["crane", "manifest", "--platform", "linux/amd64", ev.image + "@" + ev.digest], runner.calls[last_push + 1:])

    def test_missing_evidence_or_corrupt_last_layout_never_touches_registry(self):
        runner = Registry()
        with self.assertRaises(helper.DockerPublishError):
            self.prepare(runner, {"control-plane": self.evidence["control-plane"]})
        self.assertEqual(runner.calls, [])
        (self.root / "console" / "index.json").write_text("{}")
        with self.assertRaises(helper.DockerPublishError):
            self.prepare(runner)
        self.assertEqual(runner.calls, [])

    def test_destination_base_and_root_must_be_exact(self):
        for base in ["docker.io/example/envai-teams", BASE_IMAGE + ":latest", "ghcr.io/example/envai-teams/other"]:
            with self.subTest(base=base), self.assertRaises(helper.DockerPublishError):
                helper.verify_local_set(self.evidence, image_base=base, layout_root=str(self.root), release_tag=RELEASE, sha=SHA)
        with self.assertRaises(helper.DockerPublishError):
            helper.verify_local_set(self.evidence, image_base=BASE_IMAGE, layout_root=str(self.root/"missing"), release_tag=RELEASE, sha=SHA)

    def test_push_failure_or_destination_mismatch_cannot_reach_tagging(self):
        for runner in [Registry(error_at="execution-plane"), Registry(final_mismatch=True), Registry(wrong_push=True)]:
            with self.subTest(runner=runner), self.assertRaises(helper.DockerPublishError):
                self.prepare(runner)
            self.assertTrue(runner.writes)
            self.assertTrue(all(cmd[1] == "push" for cmd in runner.writes))

    def test_immutable_collision_blocks_all_final_pushes(self):
        runner = Registry()
        with patch.object(helper, "preflight_immutable_pins", side_effect=helper.DockerPublishError("collision")):
            with self.assertRaises(helper.DockerPublishError):
                self.prepare(runner)
        self.assertEqual(runner.writes, [])

    def test_local_set_command_never_accesses_registry(self):
        from unittest.mock import patch
        paths = []
        for component, ev in self.evidence.items():
            path = self.root / ("evidence-" + component + ".json")
            helper.write_evidence(component=component, image=ev.image, digest=ev.digest, release=RELEASE, sha=SHA, output_path=str(path))
            paths.append(str(path))
        args = ["verify-local-set", "--evidence", *paths, "--expected-image-base", BASE_IMAGE, "--layout-root", str(self.root), "--release-tag", RELEASE, "--sha", SHA]
        with patch.object(helper, "_run_crane") as crane:
            self.assertEqual(helper.main(args), 0)
            crane.assert_not_called()


if __name__ == "__main__":
    unittest.main()
