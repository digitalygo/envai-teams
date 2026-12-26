import hashlib
import json
import tempfile
import unittest
from pathlib import Path
from types import SimpleNamespace
from unittest.mock import patch

from test_docker_publish import (
    BASE_IMAGE, CP_DIGEST, MANIFEST, RELEASE, SHA, SHORT_SHA, OTHER_DIGEST,
    helper, make_evidence_set,
)

STAGE = BASE_IMAGE + "-staging"
METADATA = {
    "id": 123, "name": "envai-teams-staging", "package_type": "container",
    "visibility": "private", "owner": {"login": "example"},
    "repository": {"full_name": "example/envai-teams"},
}


def result(stdout="", code=0, stderr=""):
    return SimpleNamespace(returncode=code, stdout=stdout, stderr=stderr)


def layout_fixture(path, *, architecture="amd64", media="application/vnd.oci.image.manifest.v1+json"):
    blobs = path / "blobs" / "sha256"
    blobs.mkdir(parents=True)
    (path / "oci-layout").write_text('{"imageLayoutVersion":"1.0.0"}')

    def blob(content, media_type):
        data = content if isinstance(content, bytes) else json.dumps(content, separators=(",", ":")).encode()
        digest = hashlib.sha256(data).hexdigest()
        (blobs / digest).write_bytes(data)
        return {"mediaType": media_type, "digest": "sha256:" + digest, "size": len(data)}

    config = blob({"os": "linux", "architecture": architecture}, "application/vnd.oci.image.config.v1+json")
    layer = blob(b"test-layer", "application/vnd.oci.image.layer.v1.tar")
    manifest = blob({"schemaVersion": 2, "mediaType": media, "config": config, "layers": [layer]}, media)
    (path / "index.json").write_text(json.dumps({"schemaVersion": 2, "manifests": [manifest]}))
    return manifest["digest"], layer["digest"]


class Registry:
    def __init__(self, *, metadata=METADATA, error_at=None, final_mismatch=False, missing_source=None):
        self.metadata = metadata
        self.error_at = error_at
        self.final_mismatch = final_mismatch
        self.missing_source = missing_source
        self.calls = []
        self.copied = set()

    def __call__(self, cmd, **kwargs):
        self.calls.append(cmd)
        if cmd[0] == "gh":
            return result(json.dumps(self.metadata)) if self.metadata is not None else result(code=1, stderr="missing")
        command, ref = cmd[1], cmd[-1]
        if command == "push":
            return result(ref)
        if command == "copy":
            if self.error_at and self.error_at in ref:
                return result(code=1, stderr="copy failed")
            self.copied.add(ref)
            return result()
        if command == "manifest":
            if ref == self.missing_source or (not ref.startswith(STAGE + "@") and ref not in self.copied):
                return result(code=1, stderr="MANIFEST_UNKNOWN")
            return result(MANIFEST)
        if command == "digest":
            if "@" not in ref:
                return result(code=1, stderr="MANIFEST_UNKNOWN")
            return result(OTHER_DIGEST if self.final_mismatch and not ref.startswith(STAGE + "@") else ref.split("@")[1])
        return result(code=1, stderr="unexpected registry operation")

    @property
    def writes(self):
        return [cmd for cmd in self.calls if cmd[:2] in (["crane", "copy"], ["crane", "push"], ["crane", "tag"])]


class TestPrivateStaging(unittest.TestCase):
    def test_exact_package_identity_required(self):
        runner = Registry()
        self.assertEqual(helper.verify_private_staging(BASE_IMAGE, runner), STAGE)
        self.assertEqual(runner.calls, [["gh", "api", "orgs/example/packages/container/envai-teams-staging"]])
        variants = [
            None, {}, [], dict(METADATA, visibility="public"), dict(METADATA, visibility="internal"),
            dict(METADATA, name="envai-teams"), dict(METADATA, owner={"login": "other"}),
            dict(METADATA, repository={"full_name": "example/other"}),
            dict(METADATA, repository=None), dict(METADATA, package_type="npm"),
            dict(METADATA, id=True), dict(METADATA, id=0),
        ]
        for value in variants:
            with self.subTest(value=value), self.assertRaises(helper.DockerPublishError):
                helper.verify_private_staging(BASE_IMAGE, Registry(metadata=value))
        for base in ["docker.io/example/envai-teams", BASE_IMAGE + ":latest", "ghcr.io/example/envai-teams/other"]:
            with self.subTest(base=base), self.assertRaises(helper.DockerPublishError):
                helper.verify_private_staging(base, runner)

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

    def test_scan_layout_is_revalidated_and_visibility_failure_blocks_writes(self):
        with tempfile.TemporaryDirectory() as tmp:
            digest, _ = layout_fixture(Path(tmp))
            public = Registry(metadata=dict(METADATA, visibility="public"))
            with self.assertRaises(helper.DockerPublishError):
                helper.stage_scanned_layout(image_base=BASE_IMAGE, layout=tmp, digest=digest, runner=public)
            self.assertEqual(public.writes, [])
            missing = Registry(metadata=None)
            with self.assertRaises(helper.DockerPublishError):
                helper.stage_scanned_layout(image_base=BASE_IMAGE, layout=tmp, digest=digest, runner=missing)
            self.assertEqual(missing.writes, [])
            runner = Registry()
            check = helper.stage_scanned_layout(image_base=BASE_IMAGE, layout=tmp, digest=digest, runner=runner)
            self.assertEqual(check.reference, STAGE + "@" + digest)
            self.assertEqual(runner.writes, [["crane", "push", tmp, check.reference]])

    def prepare(self, runner, components=None, release=RELEASE, channel="stable"):
        return helper.prepare_staged_promotion(
            components if components is not None else make_evidence_set(release=release),
            image_base=BASE_IMAGE, release_tag=release, channel=channel,
            short_sha=SHORT_SHA, sha=SHA, alias_eligible=True, runner=runner,
        )

    def test_every_channel_verifies_four_sources_then_copies_four_exact_digests(self):
        for release, channel in [
            ("v1.2.3", "stable"), ("v1.2.3-dev.1", "dev"),
            ("v1.2.3-alpha.1", "alpha"), ("v1.2.3-beta.1", "beta"),
        ]:
            with self.subTest(channel=channel):
                runner = Registry()
                self.prepare(runner, release=release, channel=channel)
                components = make_evidence_set(release=release)
                expected = [["crane", "copy", STAGE + "@" + ev.digest, ev.image + "@" + ev.digest] for ev in components.values()]
                self.assertEqual(runner.writes, expected)
                first_copy = runner.calls.index(expected[0])
                last_copy = runner.calls.index(expected[-1])
                for ev in components.values():
                    self.assertIn(["crane", "manifest", "--platform", "linux/amd64", STAGE + "@" + ev.digest], runner.calls[:first_copy])
                    self.assertIn(["crane", "manifest", "--platform", "linux/amd64", ev.image + "@" + ev.digest], runner.calls[last_copy + 1:])

    def test_missing_evidence_source_or_private_package_never_touches_final(self):
        for runner, components in [
            (Registry(metadata=None), None),
            (Registry(metadata=dict(METADATA, visibility="public")), None),
            (Registry(missing_source=STAGE + "@" + CP_DIGEST), None),
            (Registry(), {"control-plane": make_evidence_set()["control-plane"]}),
        ]:
            with self.subTest(runner=runner), self.assertRaises(helper.DockerPublishError):
                self.prepare(runner, components)
            self.assertEqual(runner.writes, [])

    def test_copy_failure_or_destination_mismatch_cannot_reach_tagging(self):
        for runner in [Registry(error_at="execution-plane"), Registry(final_mismatch=True)]:
            with self.subTest(runner=runner), self.assertRaises(helper.DockerPublishError):
                self.prepare(runner)
            self.assertTrue(runner.writes)
            self.assertTrue(all(cmd[1] == "copy" for cmd in runner.writes))

    def test_immutable_collision_blocks_all_final_copies(self):
        runner = Registry()
        with patch.object(helper, "preflight_immutable_pins", side_effect=helper.DockerPublishError("collision")):
            with self.assertRaises(helper.DockerPublishError):
                self.prepare(runner)
        self.assertEqual(runner.writes, [])


if __name__ == "__main__":
    unittest.main()
