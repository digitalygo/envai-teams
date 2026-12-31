import contextlib
import importlib.util
import io
import json
import os
import sys
import tempfile
import unittest
from unittest.mock import patch
from pathlib import Path
from types import SimpleNamespace

HELPER_PATH = Path(__file__).resolve().parent.parent / "docker-publish.py"
HELPER_SPEC = importlib.util.spec_from_file_location("docker_publish", HELPER_PATH)
assert HELPER_SPEC is not None and HELPER_SPEC.loader is not None
helper = importlib.util.module_from_spec(HELPER_SPEC)
sys.modules[HELPER_SPEC.name] = helper
HELPER_SPEC.loader.exec_module(helper)

BASE_IMAGE = "ghcr.io/example/envai-teams"
CP_IMAGE = f"{BASE_IMAGE}-control-plane"
EP_IMAGE = f"{BASE_IMAGE}-execution-plane"
EDGE_IMAGE = f"{BASE_IMAGE}-edge"
CONSOLE_IMAGE = f"{BASE_IMAGE}-console"
CP_DIGEST = "sha256:" + "ab12" * 16
EP_DIGEST = "sha256:" + "cd34" * 16
EDGE_DIGEST = "sha256:" + "12ab" * 16
CONSOLE_DIGEST = "sha256:" + "34cd" * 16
OTHER_DIGEST = "sha256:" + "ef56" * 16
RELEASE = "v1.2.3"
SHA = "8360b2b7e4178fc6b538aab5b248ed3082c169d3"
SHORT_SHA = SHA[:12]
MANIFEST = (
    '{"mediaType":"application/vnd.oci.image.manifest.v1+json",'
    '"config":{"digest":"sha256:' + "ee00" * 16 + '"},'
    '"layers":[{"digest":"sha256:' + "ff11" * 16 + '"}]}'
)


def runner_for(responses):
    calls = []

    def fake(cmd, **kwargs):
        calls.append(list(cmd))
        key = tuple(cmd[1:])
        if key not in responses:
            return SimpleNamespace(returncode=1, stdout="", stderr="unclassified registry error: missing stub")
        outcome = responses[key]
        if isinstance(outcome, list):
            code, out = outcome.pop(0) if len(outcome) > 1 else outcome[0]
        else:
            code, out = outcome
        return SimpleNamespace(returncode=code, stdout=out, stderr="" if code == 0 else out)

    fake.calls = calls
    return fake


def digest_runner(image=CP_IMAGE, digest=CP_DIGEST, manifest=MANIFEST):
    ref = f"{image}@{digest}"
    return runner_for(
        {
            ("manifest", "--platform", "linux/amd64", ref): (0, manifest),
            ("digest", "--platform", "linux/amd64", ref): (0, digest + "\n"),
        }
    )


def make_evidence_set(
    base_image=BASE_IMAGE,
    release=RELEASE,
    sha=SHA,
    cp_digest=CP_DIGEST,
    ep_digest=EP_DIGEST,
    edge_digest=EDGE_DIGEST,
    console_digest=CONSOLE_DIGEST,
):
    return {
        "control-plane": helper.BuildEvidence(
            component="control-plane",
            image=f"{base_image}-control-plane",
            digest=cp_digest,
            release=release,
            sha=sha,
        ),
        "execution-plane": helper.BuildEvidence(
            component="execution-plane",
            image=f"{base_image}-execution-plane",
            digest=ep_digest,
            release=release,
            sha=sha,
        ),
        "edge": helper.BuildEvidence(
            component="edge",
            image=f"{base_image}-edge",
            digest=edge_digest,
            release=release,
            sha=sha,
        ),
        "console": helper.BuildEvidence(
            component="console",
            image=f"{base_image}-console",
            digest=console_digest,
            release=release,
            sha=sha,
        ),
    }


class StatefulRegistryRunner:
    def __init__(
        self,
        manifests=None,
        initial_tags=None,
        tag_errors=None,
        digest_errors=None,
        digest_errors_after_tag=None,
        digest_override_after_tag=None,
    ):
        self.manifests = manifests or {}
        self.tags = dict(initial_tags or {})
        self.tag_errors = tag_errors or {}
        self.digest_errors = digest_errors or {}
        self.digest_errors_after_tag = digest_errors_after_tag or {}
        self.digest_override_after_tag = digest_override_after_tag or {}
        self.calls = []

    def __call__(self, cmd, **kwargs):
        self.calls.append(list(cmd))
        subcommand = cmd[1]
        if subcommand == "manifest":
            ref = cmd[-1]
            if ref in self.manifests:
                return SimpleNamespace(returncode=0, stdout=self.manifests[ref], stderr="")
            return SimpleNamespace(returncode=1, stdout="", stderr="MANIFEST_UNKNOWN: manifest unknown")
        if subcommand == "digest":
            ref = cmd[-1]
            if ref in self.digest_errors:
                code, msg = self.digest_errors[ref]
                return SimpleNamespace(returncode=code, stdout="", stderr=msg)
            if "@" in ref:
                image, digest = ref.split("@", 1)
                return SimpleNamespace(returncode=0, stdout=digest + "\n", stderr="")
            if ref in self.digest_errors_after_tag:
                code, msg = self.digest_errors_after_tag[ref]
                return SimpleNamespace(returncode=code, stdout="", stderr=msg)
            if ref in self.digest_override_after_tag:
                return SimpleNamespace(returncode=0, stdout=self.digest_override_after_tag[ref] + "\n", stderr="")
            if ref in self.tags:
                return SimpleNamespace(returncode=0, stdout=self.tags[ref] + "\n", stderr="")
            return SimpleNamespace(returncode=1, stdout="", stderr="MANIFEST_UNKNOWN: manifest unknown")
        if subcommand == "tag":
            src_ref = cmd[2]
            new_tag = cmd[3]
            image, digest = src_ref.split("@", 1)
            target_ref = f"{image}:{new_tag}"
            if target_ref in self.tag_errors:
                code, msg = self.tag_errors[target_ref]
                return SimpleNamespace(returncode=code, stdout="", stderr=msg)
            self.tags[target_ref] = digest
            return SimpleNamespace(returncode=0, stdout="", stderr="")
        return SimpleNamespace(returncode=1, stdout="", stderr=f"unsupported command: {cmd}")


def set_runner_builder(
    components,
    release_tag=RELEASE,
    channel="stable",
    short_sha=SHORT_SHA,
    alias_eligible=True,
    existing_tags=None,
    tag_errors=None,
):
    return StatefulRegistryRunner(
        initial_tags=existing_tags,
        tag_errors=tag_errors,
    )


class TestDigestValidation(unittest.TestCase):
    def test_accepts_canonical_digest(self):
        check = helper.parse_digest("  " + CP_DIGEST + "\n", CP_IMAGE)
        self.assertEqual(check.reference, f"{CP_IMAGE}@{CP_DIGEST}")

    def test_rejects_malformed_digests(self):
        bad_digests = [
            "",
            "sha256:xyz",
            "sha256:" + "AB12" * 16,
            "sha256:" + "ab12" * 15,
            "latest",
            "sha256:" + "ab12" * 16 + "00",
        ]
        for bad in bad_digests:
            with self.subTest(bad=bad):
                with self.assertRaises(helper.DockerPublishError):
                    helper.parse_digest(bad, CP_IMAGE)

    def test_rejects_bad_image(self):
        bad_images = ["", "ghcr.io/", "image:tag", "ghcr.io//repo", "ghcr.io/owner/repo extra", "-bad/image"]
        for bad in bad_images:
            with self.subTest(bad=bad):
                with self.assertRaises(helper.DockerPublishError):
                    helper.parse_digest(CP_DIGEST, bad)

    def test_verify_digest_success(self):
        check = helper.parse_digest(CP_DIGEST, CP_IMAGE)
        self.assertEqual(helper.verify_digest(check, digest_runner()), check)

    def test_verify_digest_mismatch(self):
        check = helper.parse_digest(CP_DIGEST, CP_IMAGE)
        ref = f"{CP_IMAGE}@{CP_DIGEST}"
        fake = runner_for(
            {
                ("manifest", "--platform", "linux/amd64", ref): (0, MANIFEST),
                ("digest", "--platform", "linux/amd64", ref): (0, OTHER_DIGEST + "\n"),
            }
        )
        with self.assertRaises(helper.DockerPublishError):
            helper.verify_digest(check, fake)

    def test_verify_digest_rejects_index_and_garbage(self):
        check = helper.parse_digest(CP_DIGEST, CP_IMAGE)
        ref = f"{CP_IMAGE}@{CP_DIGEST}"
        index = '{"mediaType":"application/vnd.oci.image.index.v1+json","manifests":[]}'
        no_layers = MANIFEST.replace('"layers"', '"fsLayers"')
        bare = '{"mediaType":"application/vnd.oci.image.manifest.v1+json"}'
        cases = ["not json", "[1,2]", index, bare, no_layers]
        for manifest in cases:
            with self.subTest(manifest=manifest[:20]):
                fake = runner_for(
                    {
                        ("manifest", "--platform", "linux/amd64", ref): (0, manifest),
                        ("digest", "--platform", "linux/amd64", ref): (0, CP_DIGEST),
                    }
                )
                with self.assertRaises(helper.DockerPublishError):
                    helper.verify_digest(check, fake)

    def test_verify_digest_crane_failure(self):
        check = helper.parse_digest(CP_DIGEST, CP_IMAGE)
        with self.assertRaises(helper.DockerPublishError):
            helper.verify_digest(check, runner_for({}))

    def test_crane_os_error(self):
        def boom(cmd, **kwargs):
            raise OSError("no crane binary")

        check = helper.parse_digest(CP_DIGEST, CP_IMAGE)
        with self.assertRaises(helper.DockerPublishError):
            helper.verify_digest(check, boom)
        with self.assertRaises(helper.DockerPublishError):
            helper.promote_tag(check, helper.PromotionTarget(CP_IMAGE, "latest"), runner=boom)


class TestPromotionTags(unittest.TestCase):
    def test_stable_with_aliases(self):
        tags = helper.promotion_tags(
            image=CP_IMAGE, release_tag="v1.2.3", channel="stable", short_sha="a1b2c3d4e5f6", alias_eligible=True
        )
        self.assertEqual([t.tag for t in tags], ["1.2.3", "1.2.3-a1b2c3d4e5f6", "1.2", "1", "latest"])

    def test_stable_without_aliases(self):
        tags = helper.promotion_tags(
            image=CP_IMAGE, release_tag="v1.2.3", channel="stable", short_sha="a1b2c3d4e5f6", alias_eligible=False
        )
        self.assertEqual([t.tag for t in tags], ["1.2.3", "1.2.3-a1b2c3d4e5f6"])

    def test_prerelease_channels(self):
        for channel in ("alpha", "beta"):
            with self.subTest(channel=channel):
                tags = helper.promotion_tags(
                    image=CP_IMAGE,
                    release_tag=f"v2.0.0-{channel}.1",
                    channel=channel,
                    short_sha="a1b2c3d4e5f6",
                    alias_eligible=True,
                )
                self.assertEqual([t.tag for t in tags], [f"2.0.0-{channel}.1", f"2.0.0-{channel}.1-a1b2c3d4e5f6", channel])

    def test_channel_release_agreement(self):
        cases = [
            ("v1.2.3-alpha.1", "stable"),
            ("v1.2.3", "alpha"),
            ("v1.2.3-beta.1", "alpha"),
            ("v1.2.3-alpha.1", "beta"),
        ]
        for release_tag, channel in cases:
            with self.subTest(release_tag=release_tag, channel=channel):
                with self.assertRaises(helper.DockerPublishError):
                    helper.promotion_tags(
                        image=CP_IMAGE,
                        release_tag=release_tag,
                        channel=channel,
                        short_sha="a1b2c3d4e5f6",
                        alias_eligible=True,
                    )

    def test_rejects_bad_inputs(self):
        cases = [
            ("v1.2", "stable", "a1b2c3d4e5f6"),
            ("v01.2.3", "stable", "a1b2c3d4e5f6"),
            ("v1.2.3-gamma.1", "stable", "a1b2c3d4e5f6"),
            ("v1.2.3", "stable", "xyz"),
            ("v1.2.3", "stable", "a1b2c3d4e5f"),
            ("v1.2.3", "nope", "a1b2c3d4e5f6"),
        ]
        for release_tag, channel, short_sha in cases:
            with self.subTest(release_tag=release_tag, channel=channel):
                with self.assertRaises(helper.DockerPublishError):
                    helper.promotion_tags(
                        image=CP_IMAGE,
                        release_tag=release_tag,
                        channel=channel,
                        short_sha=short_sha,
                        alias_eligible=True,
                    )
        with self.assertRaises(helper.DockerPublishError):
            helper.promotion_tags(
                image="bad image",
                release_tag="v1.2.3",
                channel="stable",
                short_sha="a1b2c3d4e5f6",
                alias_eligible=False,
            )


class TestSingleTagPromotion(unittest.TestCase):
    def test_tags_and_verifies(self):
        check = helper.parse_digest(CP_DIGEST, CP_IMAGE)
        target = helper.PromotionTarget(CP_IMAGE, "1.2.3")
        fake = StatefulRegistryRunner()
        ref = helper.promote_tag(check, target, runner=fake)
        self.assertEqual(ref, f"{CP_IMAGE}:1.2.3")
        self.assertEqual(fake.tags[f"{CP_IMAGE}:1.2.3"], CP_DIGEST)
        self.assertIn(["crane", "tag", check.reference, "1.2.3"], fake.calls)

    def test_idempotent_same_digest(self):
        check = helper.parse_digest(CP_DIGEST, CP_IMAGE)
        target = helper.PromotionTarget(CP_IMAGE, "latest")
        fake = StatefulRegistryRunner(initial_tags={f"{CP_IMAGE}:latest": CP_DIGEST})
        ref = helper.promote_tag(check, target, runner=fake)
        self.assertEqual(ref, f"{CP_IMAGE}:latest")
        self.assertEqual(fake.calls, [["crane", "digest", f"{CP_IMAGE}:latest"]])

    def test_rejects_pin_overwrite(self):
        check = helper.parse_digest(CP_DIGEST, CP_IMAGE)
        for pin in ("1.2.3-a1b2c3d4e5f6", "1.0.0-alpha.1-a1b2c3d4e5f6"):
            with self.subTest(pin=pin):
                target = helper.PromotionTarget(CP_IMAGE, pin)
                fake = StatefulRegistryRunner(initial_tags={f"{CP_IMAGE}:{pin}": OTHER_DIGEST})
                with self.assertRaises(helper.DockerPublishError):
                    helper.promote_tag(check, target, runner=fake)

    def test_immutable_pin_classification(self):
        pins = ("1.2.3-a1b2c3d4e5f6", "1.0.0-alpha.1-a1b2c3d4e5f6", "2.0.0-beta.10-abcdef012345")
        for pin in pins:
            with self.subTest(pin=pin):
                self.assertTrue(helper._is_immutable_pin(pin))
        mutable = ("1.2.3", "1.0.0-alpha.1", "1.0.0-beta.2", "1.2", "1", "latest", "alpha", "1.2.3-a1b2c3d4e5f", "")
        for tag in mutable:
            with self.subTest(tag=tag):
                self.assertFalse(helper._is_immutable_pin(tag))

    def test_moves_prerelease_version_tag(self):
        check = helper.parse_digest(CP_DIGEST, CP_IMAGE)
        target = helper.PromotionTarget(CP_IMAGE, "1.0.0-alpha.1")
        fake = StatefulRegistryRunner(initial_tags={f"{CP_IMAGE}:1.0.0-alpha.1": OTHER_DIGEST})
        ref = helper.promote_tag(check, target, runner=fake)
        self.assertEqual(ref, f"{CP_IMAGE}:1.0.0-alpha.1")
        self.assertEqual(fake.tags[f"{CP_IMAGE}:1.0.0-alpha.1"], CP_DIGEST)
        self.assertIn(["crane", "tag", check.reference, "1.0.0-alpha.1"], fake.calls)

    def test_tag_and_verify_failures(self):
        check = helper.parse_digest(CP_DIGEST, CP_IMAGE)
        cases = [
            (
                "tag denied",
                {
                    ("digest", f"{CP_IMAGE}:latest"): (1, "not found"),
                    ("tag", check.reference, "latest"): (1, "denied"),
                },
                "denied",
            ),
            (
                "probe fails after tag",
                {
                    ("digest", f"{CP_IMAGE}:latest"): [
                        (1, "not found"),
                        (1, "unclassified error after tag"),
                    ],
                    ("tag", check.reference, "latest"): (0, ""),
                },
                "unclassified",
            ),
            (
                "mismatch",
                {
                    ("digest", f"{CP_IMAGE}:latest"): [
                        (1, "not found"),
                        (0, OTHER_DIGEST),
                    ],
                    ("tag", check.reference, "latest"): (0, ""),
                },
                "resolved elsewhere",
            ),
        ]
        for name, responses, fragment in cases:
            with self.subTest(name=name):
                fake = runner_for(responses)
                with self.assertRaises(helper.DockerPublishError) as ctx:
                    helper.promote_tag(check, helper.PromotionTarget(CP_IMAGE, "latest"), runner=fake)
                self.assertIn(fragment, str(ctx.exception))

    def _retry_fixture(self, *, probes, writes, tag="1.2.3-8360b2b7e417"):
        check = helper.parse_digest(CP_DIGEST, CP_IMAGE)
        target = helper.PromotionTarget(CP_IMAGE, tag)
        fake = runner_for({
            ("digest", f"{CP_IMAGE}:{tag}"): probes,
            ("tag", check.reference, tag): writes,
            ("manifest", "--platform", "linux/amd64", check.reference): (0, MANIFEST),
            ("digest", "--platform", "linux/amd64", check.reference): (0, CP_DIGEST),
        })
        return check, target, fake

    def test_manifest_blob_unknown_retries_same_verified_digest(self):
        check, target, fake = self._retry_fixture(
            probes=[(1, "not found"), (1, "not found"), (0, CP_DIGEST)],
            writes=[(1, "PUT manifest: MANIFEST_BLOB_UNKNOWN: blob unknown to registry"), (0, "")],
        )
        with patch.object(helper.time, "sleep") as sleep:
            self.assertEqual(helper.promote_tag(check, target, runner=fake), f"{CP_IMAGE}:{target.tag}")
        sleep.assert_called_once_with(2)
        self.assertEqual(fake.calls.count(["crane", "tag", check.reference, target.tag]), 2)
        self.assertIn(["crane", "digest", "--platform", "linux/amd64", check.reference], fake.calls)

    def test_manifest_retry_observes_completed_write(self):
        check, target, fake = self._retry_fixture(
            probes=[(1, "not found"), (0, CP_DIGEST)],
            writes=[(1, "MANIFEST_BLOB_UNKNOWN")],
        )
        with patch.object(helper.time, "sleep"):
            self.assertEqual(helper.promote_tag(check, target, runner=fake), f"{CP_IMAGE}:{target.tag}")
        self.assertEqual(fake.calls.count(["crane", "tag", check.reference, target.tag]), 1)

    def test_manifest_retry_rejects_new_conflicting_immutable_or_mutable_tags(self):
        for tag in ("1.2.3-8360b2b7e417", "alpha"):
            with self.subTest(tag=tag):
                check, target, fake = self._retry_fixture(
                    probes=[(1, "not found"), (0, OTHER_DIGEST)],
                    writes=[(1, "MANIFEST_BLOB_UNKNOWN")], tag=tag,
                )
                with patch.object(helper.time, "sleep"), self.assertRaisesRegex(helper.DockerPublishError, "changed during retry"):
                    helper.promote_tag(check, target, runner=fake)
                self.assertEqual(fake.calls.count(["crane", "tag", check.reference, target.tag]), 1)

    def test_manifest_retry_rejects_source_digest_mismatch(self):
        check = helper.parse_digest(CP_DIGEST, CP_IMAGE)
        target = helper.PromotionTarget(CP_IMAGE, "1.2.3-8360b2b7e417")
        fake = runner_for({
            ("digest", f"{CP_IMAGE}:{target.tag}"): (1, "not found"),
            ("tag", check.reference, target.tag): (1, "MANIFEST_BLOB_UNKNOWN"),
            ("manifest", "--platform", "linux/amd64", check.reference): (0, MANIFEST),
            ("digest", "--platform", "linux/amd64", check.reference): (0, OTHER_DIGEST),
        })
        with patch.object(helper.time, "sleep"), self.assertRaisesRegex(helper.DockerPublishError, "registry digest does not match"):
            helper.promote_tag(check, target, runner=fake)
        self.assertEqual(fake.calls.count(["crane", "tag", check.reference, target.tag]), 1)

    def test_manifest_retry_bounded_and_other_errors_not_retried(self):
        for error, attempts in (("MANIFEST_BLOB_UNKNOWN", 6), ("MANIFEST_BLOB_UNKNOWN: DENIED", 1), ("MANIFEST_BLOB_UNKNOWN: blob; MANIFEST_INVALID: invalid", 1), ("unauthorized", 1), ("MANIFEST_UNKNOWN", 1)):
            with self.subTest(error=error):
                check, target, fake = self._retry_fixture(
                    probes=(1, "not found"), writes=(1, error),
                )
                with patch.object(helper.time, "sleep") as sleep, self.assertRaises(helper.DockerPublishError):
                    helper.promote_tag(check, target, runner=fake)
                self.assertEqual(fake.calls.count(["crane", "tag", check.reference, target.tag]), attempts)
                self.assertEqual(sleep.call_count, attempts - 1)

    def test_rejects_bad_tag_names(self):
        check = helper.parse_digest(CP_DIGEST, CP_IMAGE)
        for bad in ("bad/tag", "bad tag", ""):
            with self.subTest(bad=bad):
                with self.assertRaises(helper.DockerPublishError):
                    helper.promote_tag(check, helper.PromotionTarget(CP_IMAGE, bad), runner=runner_for({}))


class TestEvidenceHandling(unittest.TestCase):
    def test_write_and_load_roundtrip(self):
        with tempfile.TemporaryDirectory() as tmp:
            path = os.path.join(tmp, "evidence.json")
            written = helper.write_evidence(
                component="control-plane",
                image=CP_IMAGE,
                digest=CP_DIGEST,
                release=RELEASE,
                sha=SHA,
                output_path=path,
            )
            loaded = helper.load_evidence(path)
            self.assertEqual(written, loaded)
            self.assertEqual(loaded.component, "control-plane")
            self.assertEqual(loaded.image, CP_IMAGE)
            self.assertEqual(loaded.digest, CP_DIGEST)
            self.assertEqual(loaded.release, RELEASE)
            self.assertEqual(loaded.sha, SHA)

    def test_write_evidence_rejects_invalid_inputs(self):
        with tempfile.TemporaryDirectory() as tmp:
            path = os.path.join(tmp, "evidence.json")
            with self.assertRaises(helper.DockerPublishError):
                helper.write_evidence(
                    component="unknown",
                    image=CP_IMAGE,
                    digest=CP_DIGEST,
                    release=RELEASE,
                    sha=SHA,
                    output_path=path,
                )
            with self.assertRaises(helper.DockerPublishError):
                helper.write_evidence(
                    component="control-plane",
                    image=CP_IMAGE,
                    digest=CP_DIGEST,
                    release="bad-release",
                    sha=SHA,
                    output_path=path,
                )
            with self.assertRaises(helper.DockerPublishError):
                helper.write_evidence(
                    component="control-plane",
                    image=CP_IMAGE,
                    digest=CP_DIGEST,
                    release=RELEASE,
                    sha="not-a-40-hex-sha",
                    output_path=path,
                )
            with self.assertRaises(helper.DockerPublishError):
                helper.write_evidence(
                    component="control-plane",
                    image=CP_IMAGE,
                    digest="not-a-digest",
                    release=RELEASE,
                    sha=SHA,
                    output_path=path,
                )

    def test_load_evidence_errors(self):
        with tempfile.TemporaryDirectory() as tmp:
            missing_path = os.path.join(tmp, "missing.json")
            with self.assertRaises(helper.DockerPublishError):
                helper.load_evidence(missing_path)

            invalid_json_path = os.path.join(tmp, "invalid.json")
            Path(invalid_json_path).write_text("{broken", encoding="utf-8")
            with self.assertRaises(helper.DockerPublishError):
                helper.load_evidence(invalid_json_path)

            non_dict_path = os.path.join(tmp, "list.json")
            Path(non_dict_path).write_text("[1, 2, 3]", encoding="utf-8")
            with self.assertRaises(helper.DockerPublishError):
                helper.load_evidence(non_dict_path)

            missing_field_path = os.path.join(tmp, "partial.json")
            Path(missing_field_path).write_text(json.dumps({"component": "control-plane"}), encoding="utf-8")
            with self.assertRaises(helper.DockerPublishError):
                helper.load_evidence(missing_field_path)

            bad_component_path = os.path.join(tmp, "bad_comp.json")
            Path(bad_component_path).write_text(
                json.dumps(
                    {
                        "component": "other",
                        "image": CP_IMAGE,
                        "digest": CP_DIGEST,
                        "release": RELEASE,
                        "sha": SHA,
                    }
                ),
                encoding="utf-8",
            )
            with self.assertRaises(helper.DockerPublishError):
                helper.load_evidence(bad_component_path)

            bad_release_path = os.path.join(tmp, "bad_rel.json")
            Path(bad_release_path).write_text(
                json.dumps(
                    {
                        "component": "control-plane",
                        "image": CP_IMAGE,
                        "digest": CP_DIGEST,
                        "release": "invalid-rel",
                        "sha": SHA,
                    }
                ),
                encoding="utf-8",
            )
            with self.assertRaises(helper.DockerPublishError):
                helper.load_evidence(bad_release_path)

            bad_sha_path = os.path.join(tmp, "bad_sha.json")
            Path(bad_sha_path).write_text(
                json.dumps(
                    {
                        "component": "control-plane",
                        "image": CP_IMAGE,
                        "digest": CP_DIGEST,
                        "release": RELEASE,
                        "sha": "badsha",
                    }
                ),
                encoding="utf-8",
            )
            with self.assertRaises(helper.DockerPublishError):
                helper.load_evidence(bad_sha_path)

            release_tag_key_path = os.path.join(tmp, "release_tag_key.json")
            Path(release_tag_key_path).write_text(
                json.dumps(
                    {
                        "component": "control-plane",
                        "image": CP_IMAGE,
                        "digest": CP_DIGEST,
                        "release_tag": RELEASE,
                        "sha": SHA,
                    }
                ),
                encoding="utf-8",
            )
            with self.assertRaises(helper.DockerPublishError):
                helper.load_evidence(release_tag_key_path)

    def test_write_evidence_oserror_normalized(self):
        with self.assertRaises(helper.DockerPublishError):
            helper.write_evidence(
                component="control-plane",
                image=CP_IMAGE,
                digest=CP_DIGEST,
                release=RELEASE,
                sha=SHA,
                output_path="/nonexistent-dir/cannot-write.json",
            )

    def test_promote_output_oserror_normalized(self):
        components = make_evidence_set()
        fake = StatefulRegistryRunner()
        with self.assertRaises(helper.DockerPublishError):
            helper.promote_images(
                components,
                release_tag=RELEASE,
                channel="stable",
                sha=SHA,
                short_sha=SHORT_SHA,
                alias_eligible=False,
                runner=fake,
                output_path="/nonexistent-dir/out.txt",
            )

    def test_validate_set_success(self):
        components = make_evidence_set()
        validated = helper.validate_evidence_set(
            list(components.values()),
            expected_image_base=BASE_IMAGE,
            expected_release=RELEASE,
            expected_sha=SHA,
        )
        self.assertEqual(validated["control-plane"], components["control-plane"])
        self.assertEqual(validated["execution-plane"], components["execution-plane"])
        self.assertEqual(validated["edge"], components["edge"])
        self.assertEqual(validated["console"], components["console"])

    def test_validate_set_wrong_count(self):
        components = make_evidence_set()
        with self.assertRaises(helper.DockerPublishError):
            helper.validate_evidence_set(
                [components["control-plane"]],
                expected_image_base=BASE_IMAGE,
                expected_release=RELEASE,
                expected_sha=SHA,
            )
        with self.assertRaises(helper.DockerPublishError):
            helper.validate_evidence_set(
                [components["control-plane"], components["execution-plane"], components["edge"]],
                expected_image_base=BASE_IMAGE,
                expected_release=RELEASE,
                expected_sha=SHA,
            )
        with self.assertRaises(helper.DockerPublishError):
            helper.validate_evidence_set(
                [components["control-plane"], components["execution-plane"], components["edge"], components["console"], components["control-plane"]],
                expected_image_base=BASE_IMAGE,
                expected_release=RELEASE,
                expected_sha=SHA,
            )

    def test_validate_set_duplicate_component(self):
        components = make_evidence_set()
        with self.assertRaises(helper.DockerPublishError):
            helper.validate_evidence_set(
                [components["control-plane"], components["control-plane"], components["edge"], components["console"]],
                expected_image_base=BASE_IMAGE,
                expected_release=RELEASE,
                expected_sha=SHA,
            )

    def test_validate_set_unexpected_component(self):
        components = make_evidence_set()
        rogue = helper.BuildEvidence("router", CP_IMAGE, CP_DIGEST, RELEASE, SHA)
        with self.assertRaises(helper.DockerPublishError):
            helper.validate_evidence_set(
                [components["control-plane"], components["execution-plane"], components["edge"], rogue],
                expected_image_base=BASE_IMAGE,
                expected_release=RELEASE,
                expected_sha=SHA,
            )

    def test_validate_set_mismatch(self):
        components = make_evidence_set()
        wrong_image = helper.BuildEvidence("execution-plane", CP_IMAGE, EP_DIGEST, RELEASE, SHA)
        with self.assertRaises(helper.DockerPublishError):
            helper.validate_evidence_set(
                [components["control-plane"], wrong_image, components["edge"], components["console"]],
                expected_image_base=BASE_IMAGE,
                expected_release=RELEASE,
                expected_sha=SHA,
            )
        wrong_release = helper.BuildEvidence("execution-plane", EP_IMAGE, EP_DIGEST, "v2.0.0", SHA)
        with self.assertRaises(helper.DockerPublishError):
            helper.validate_evidence_set(
                [components["control-plane"], wrong_release, components["edge"], components["console"]],
                expected_image_base=BASE_IMAGE,
                expected_release=RELEASE,
                expected_sha=SHA,
            )
        wrong_sha = helper.BuildEvidence("execution-plane", EP_IMAGE, EP_DIGEST, RELEASE, "00" * 20)
        with self.assertRaises(helper.DockerPublishError):
            helper.validate_evidence_set(
                [components["control-plane"], wrong_sha, components["edge"], components["console"]],
                expected_image_base=BASE_IMAGE,
                expected_release=RELEASE,
                expected_sha=SHA,
            )
        wrong_console_image = helper.BuildEvidence("console", EDGE_IMAGE, CONSOLE_DIGEST, RELEASE, SHA)
        with self.assertRaises(helper.DockerPublishError):
            helper.validate_evidence_set(
                [components["control-plane"], components["execution-plane"], components["edge"], wrong_console_image],
                expected_image_base=BASE_IMAGE,
                expected_release=RELEASE,
                expected_sha=SHA,
            )

    def test_validate_set_invalid_expected_parameters(self):
        components = make_evidence_set()
        with self.assertRaises(helper.DockerPublishError):
            helper.validate_evidence_set(
                list(components.values()),
                expected_image_base="bad image base",
                expected_release=RELEASE,
                expected_sha=SHA,
            )
        with self.assertRaises(helper.DockerPublishError):
            helper.validate_evidence_set(
                list(components.values()),
                expected_image_base=BASE_IMAGE,
                expected_release="bad-release",
                expected_sha=SHA,
            )
        with self.assertRaises(helper.DockerPublishError):
            helper.validate_evidence_set(
                list(components.values()),
                expected_image_base=BASE_IMAGE,
                expected_release=RELEASE,
                expected_sha="bad-sha",
            )


class TestExistingTagDigest(unittest.TestCase):
    def test_tag_found_returns_digest(self):
        fake = runner_for({("digest", f"{CP_IMAGE}:latest"): (0, CP_DIGEST + "\n")})
        res = helper._existing_tag_digest(CP_IMAGE, "latest", fake)
        self.assertEqual(res, CP_DIGEST)

    def test_tag_not_found_variants(self):
        not_found_cases = [
            (1, "MANIFEST_UNKNOWN: manifest unknown"),
            (1, "NAME_UNKNOWN: repository name not known to registry"),
            (1, "manifest unknown"),
            (1, "response 404 Not Found"),
            (1, "tag not found"),
        ]
        for code, text in not_found_cases:
            with self.subTest(text=text):
                fake = runner_for({("digest", f"{CP_IMAGE}:v1"): (code, text)})
                res = helper._existing_tag_digest(CP_IMAGE, "v1", fake)
                self.assertIsNone(res)

    def test_auth_error_fails_closed(self):
        auth_cases = [
            "UNAUTHORIZED: authentication required",
            "DENIED: requested access to the resource is denied",
            "403 Forbidden",
            "authentication required",
        ]
        for text in auth_cases:
            with self.subTest(text=text):
                fake = runner_for({("digest", f"{CP_IMAGE}:v1"): (1, text)})
                with self.assertRaises(helper.DockerPublishError) as ctx:
                    helper._existing_tag_digest(CP_IMAGE, "v1", fake)
                self.assertIn("registry or network error", str(ctx.exception))

    def test_network_error_fails_closed(self):
        network_cases = [
            "dial tcp: lookup ghcr.io: no such host",
            "dial tcp 140.82.121.34:443: i/o timeout",
            "connection refused",
            "context deadline exceeded",
            "502 Bad Gateway",
            "500 Internal Server Error",
            "429 Too Many Requests",
            "tls handshake timeout",
            "connection reset by peer",
        ]
        for text in network_cases:
            with self.subTest(text=text):
                fake = runner_for({("digest", f"{CP_IMAGE}:v1"): (1, text)})
                with self.assertRaises(helper.DockerPublishError) as ctx:
                    helper._existing_tag_digest(CP_IMAGE, "v1", fake)
                self.assertIn("registry or network error", str(ctx.exception))

    def test_tag_containing_502_is_not_network_failure(self):
        fake = runner_for({("digest", f"{CP_IMAGE}:1.2.3-a502bcdef123"): (1, "MANIFEST_UNKNOWN: manifest unknown")})
        res = helper._existing_tag_digest(CP_IMAGE, "1.2.3-a502bcdef123", fake)
        self.assertIsNone(res)

    def test_url_containing_404_and_connection_reset_is_failure(self):
        err = "GET https://ghcr.io/v2/repo/manifests/a404bcdef123: connection reset by peer"
        fake = runner_for({("digest", f"{CP_IMAGE}:latest"): (1, err)})
        with self.assertRaises(helper.DockerPublishError) as ctx:
            helper._existing_tag_digest(CP_IMAGE, "latest", fake)
        self.assertIn("registry or network error", str(ctx.exception))

    def test_unclassified_error_fails_closed(self):
        fake = runner_for({("digest", f"{CP_IMAGE}:v1"): (1, "unexpected internal server glitch without status")})
        with self.assertRaises(helper.DockerPublishError) as ctx:
            helper._existing_tag_digest(CP_IMAGE, "v1", fake)
        self.assertIn("unclassified error", str(ctx.exception))

    def test_empty_error_fails_closed(self):
        fake = runner_for({("digest", f"{CP_IMAGE}:v1"): (1, "")})
        with self.assertRaises(helper.DockerPublishError):
            helper._existing_tag_digest(CP_IMAGE, "v1", fake)

    def test_malformed_stdout_digest_fails_closed(self):
        fake = runner_for({("digest", f"{CP_IMAGE}:v1"): (0, "not-a-sha256\n")})
        with self.assertRaises(helper.DockerPublishError):
            helper._existing_tag_digest(CP_IMAGE, "v1", fake)


class TestSetPromotion(unittest.TestCase):
    def test_deterministic_promotion_order_stable_with_aliases(self):
        components = make_evidence_set()
        plan = helper.plan_promotion(
            components,
            release_tag="v1.2.3",
            channel="stable",
            short_sha="a1b2c3d4e5f6",
            alias_eligible=True,
        )
        expected_tags = [
            (CP_IMAGE, "1.2.3"),
            (CP_IMAGE, "1.2.3-a1b2c3d4e5f6"),
            (EP_IMAGE, "1.2.3"),
            (EP_IMAGE, "1.2.3-a1b2c3d4e5f6"),
            (EDGE_IMAGE, "1.2.3"),
            (EDGE_IMAGE, "1.2.3-a1b2c3d4e5f6"),
            (CONSOLE_IMAGE, "1.2.3"),
            (CONSOLE_IMAGE, "1.2.3-a1b2c3d4e5f6"),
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
        actual_tags = [(target.name, target.tag) for _, target in plan]
        self.assertEqual(actual_tags, expected_tags)

    def test_deterministic_promotion_order_stable_without_aliases(self):
        components = make_evidence_set()
        plan = helper.plan_promotion(
            components,
            release_tag="v1.2.3",
            channel="stable",
            short_sha="a1b2c3d4e5f6",
            alias_eligible=False,
        )
        expected_tags = [
            (CP_IMAGE, "1.2.3"),
            (CP_IMAGE, "1.2.3-a1b2c3d4e5f6"),
            (EP_IMAGE, "1.2.3"),
            (EP_IMAGE, "1.2.3-a1b2c3d4e5f6"),
            (EDGE_IMAGE, "1.2.3"),
            (EDGE_IMAGE, "1.2.3-a1b2c3d4e5f6"),
            (CONSOLE_IMAGE, "1.2.3"),
            (CONSOLE_IMAGE, "1.2.3-a1b2c3d4e5f6"),
        ]
        actual_tags = [(target.name, target.tag) for _, target in plan]
        self.assertEqual(actual_tags, expected_tags)

    def test_deterministic_promotion_order_prerelease_with_aliases(self):
        components = make_evidence_set()
        plan = helper.plan_promotion(
            components,
            release_tag="v1.0.0-alpha.1",
            channel="alpha",
            short_sha="a1b2c3d4e5f6",
            alias_eligible=True,
        )
        expected_tags = [
            (CP_IMAGE, "1.0.0-alpha.1"),
            (CP_IMAGE, "1.0.0-alpha.1-a1b2c3d4e5f6"),
            (EP_IMAGE, "1.0.0-alpha.1"),
            (EP_IMAGE, "1.0.0-alpha.1-a1b2c3d4e5f6"),
            (EDGE_IMAGE, "1.0.0-alpha.1"),
            (EDGE_IMAGE, "1.0.0-alpha.1-a1b2c3d4e5f6"),
            (CONSOLE_IMAGE, "1.0.0-alpha.1"),
            (CONSOLE_IMAGE, "1.0.0-alpha.1-a1b2c3d4e5f6"),
            (CP_IMAGE, "alpha"),
            (EP_IMAGE, "alpha"),
            (EDGE_IMAGE, "alpha"),
            (CONSOLE_IMAGE, "alpha"),
        ]
        actual_tags = [(target.name, target.tag) for _, target in plan]
        self.assertEqual(actual_tags, expected_tags)

    def test_regression_uppercase_or_mismatched_short_sha_causes_zero_crane_calls(self):
        components = make_evidence_set()
        cases = [
            (SHA, "A1B2C3D4E5F6"),
            (SHA, "000000000000"),
            (SHA.upper(), SHORT_SHA),
        ]
        for full_sha, short_sha in cases:
            with self.subTest(full_sha=full_sha, short_sha=short_sha):
                fake = StatefulRegistryRunner()
                with self.assertRaises(helper.DockerPublishError):
                    helper.promote_images(
                        components,
                        release_tag=RELEASE,
                        channel="stable",
                        sha=full_sha,
                        short_sha=short_sha,
                        alias_eligible=True,
                        runner=fake,
                    )
                self.assertEqual(len(fake.calls), 0)

    def test_set_preflight_collision_on_any_image_causes_zero_mutations(self):
        components = make_evidence_set()
        pin = f"1.2.3-{SHORT_SHA}"
        for colliding_image in (EP_IMAGE, EDGE_IMAGE, CONSOLE_IMAGE):
            with self.subTest(image=colliding_image):
                fake = StatefulRegistryRunner(initial_tags={f"{colliding_image}:{pin}": OTHER_DIGEST})
                with self.assertRaises(helper.DockerPublishError) as ctx:
                    helper.promote_images(
                        components,
                        release_tag="v1.2.3",
                        channel="stable",
                        sha=SHA,
                        short_sha=SHORT_SHA,
                        alias_eligible=True,
                        runner=fake,
                    )
                self.assertIn("already exists", str(ctx.exception))
                tag_calls = [cmd for cmd in fake.calls if cmd[1] == "tag"]
                self.assertEqual(len(tag_calls), 0)

    def test_set_promotion_success_and_output(self):
        components = make_evidence_set()
        fake = StatefulRegistryRunner()
        with tempfile.TemporaryDirectory() as tmp:
            out_file = os.path.join(tmp, "out.txt")
            pushed = helper.promote_images(
                components,
                release_tag=RELEASE,
                channel="stable",
                sha=SHA,
                short_sha=SHORT_SHA,
                alias_eligible=True,
                runner=fake,
                output_path=out_file,
            )
            self.assertEqual(len(pushed), 20)
            tag_calls = [cmd for cmd in fake.calls if cmd[1] == "tag"]
            self.assertEqual(len(tag_calls), 20)
            for cmd in tag_calls:
                self.assertEqual(cmd[0], "crane")
                self.assertTrue("@" in cmd[2])
            content = Path(out_file).read_text(encoding="utf-8")
            self.assertIn(f"control_plane_reference={CP_IMAGE}@{CP_DIGEST}\n", content)
            self.assertIn(f"execution_plane_reference={EP_IMAGE}@{EP_DIGEST}\n", content)
            self.assertIn(f"edge_reference={EDGE_IMAGE}@{EDGE_DIGEST}\n", content)
            self.assertIn(f"edge_digest={EDGE_DIGEST}\n", content)
            self.assertIn(f"console_reference={CONSOLE_IMAGE}@{CONSOLE_DIGEST}\n", content)
            self.assertIn(f"console_digest={CONSOLE_DIGEST}\n", content)
            self.assertIn(f"release_tag={RELEASE}\n", content)
            self.assertIn(f"sha={SHA}\n", content)
            self.assertIn("promoted=", content)

    def test_idempotent_retry_all_exist(self):
        components = make_evidence_set()
        pin = f"1.2.3-{SHORT_SHA}"
        existing = {
            f"{CP_IMAGE}:{pin}": CP_DIGEST,
            f"{EP_IMAGE}:{pin}": EP_DIGEST,
            f"{EDGE_IMAGE}:{pin}": EDGE_DIGEST,
            f"{CONSOLE_IMAGE}:{pin}": CONSOLE_DIGEST,
            f"{CP_IMAGE}:1.2.3": CP_DIGEST,
            f"{EP_IMAGE}:1.2.3": EP_DIGEST,
            f"{EDGE_IMAGE}:1.2.3": EDGE_DIGEST,
            f"{CONSOLE_IMAGE}:1.2.3": CONSOLE_DIGEST,
        }
        fake = set_runner_builder(components, alias_eligible=False, existing_tags=existing)
        pushed = helper.promote_images(
            components,
            release_tag=RELEASE,
            channel="stable",
            short_sha=SHORT_SHA,
            alias_eligible=False,
            runner=fake,
        )
        self.assertEqual(len(pushed), 8)
        tag_calls = [cmd for cmd in fake.calls if cmd[1] == "tag"]
        self.assertEqual(len(tag_calls), 0)

    def test_partial_promotion_error_visibility(self):
        components = make_evidence_set()
        fake = StatefulRegistryRunner(tag_errors={f"{EP_IMAGE}:1.2.3": (1, "permission denied")})
        with self.assertRaises(helper.DockerPublishError) as ctx:
            helper.promote_images(
                components,
                release_tag=RELEASE,
                channel="stable",
                sha=SHA,
                short_sha=SHORT_SHA,
                alias_eligible=True,
                runner=fake,
            )
        err = str(ctx.exception)
        self.assertIn(f"promotion failed on {EP_IMAGE}:1.2.3", err)
        self.assertIn("verified tags before failure:", err)
        self.assertIn(f"{CP_IMAGE}:1.2.3", err)
        self.assertIn(f"{CP_IMAGE}:1.2.3-{SHORT_SHA}", err)
        self.assertIn(f"{CP_IMAGE}:1.2.3", fake.tags)
        self.assertIn(f"{CP_IMAGE}:1.2.3-{SHORT_SHA}", fake.tags)
        self.assertNotIn(f"{EP_IMAGE}:1.2.3", fake.tags)
        self.assertNotIn(f"{EDGE_IMAGE}:1.2.3", fake.tags)
        self.assertNotIn(f"{CONSOLE_IMAGE}:1.2.3", fake.tags)

    def test_duplicate_promotion_tag_in_plan_rejected(self):
        from unittest import mock

        components = make_evidence_set()
        pin = f"1.2.3-{SHORT_SHA}"
        fake = runner_for(
            {
                ("digest", f"{CP_IMAGE}:{pin}"): (1, "not found"),
                ("digest", f"{EP_IMAGE}:{pin}"): (1, "not found"),
                ("digest", f"{EDGE_IMAGE}:{pin}"): (1, "not found"),
                ("digest", f"{CONSOLE_IMAGE}:{pin}"): (1, "not found"),
            }
        )
        dup_plan = [
            (helper.DigestCheck(CP_IMAGE, CP_DIGEST), helper.PromotionTarget(CP_IMAGE, "dup")),
            (helper.DigestCheck(CP_IMAGE, CP_DIGEST), helper.PromotionTarget(CP_IMAGE, "dup")),
        ]
        with mock.patch.object(helper, "plan_promotion", return_value=dup_plan):
            with self.assertRaises(helper.DockerPublishError) as ctx:
                helper.promote_images(
                    components,
                    release_tag=RELEASE,
                    channel="stable",
                    short_sha=SHORT_SHA,
                    alias_eligible=False,
                    runner=fake,
                )
            self.assertIn("seen twice", str(ctx.exception))


class TestCli(unittest.TestCase):
    def test_verify_digest_command(self):
        from unittest import mock

        out = io.StringIO()
        with mock.patch.object(helper, "verify_digest", return_value=helper.parse_digest(CP_DIGEST, CP_IMAGE)):
            with contextlib.redirect_stdout(out):
                status = helper.main(["verify-digest", "--image", CP_IMAGE, "--digest", CP_DIGEST])
        self.assertEqual(status, 0)
        self.assertIn(CP_DIGEST, out.getvalue())

    def test_verify_digest_command_failure(self):
        err = io.StringIO()
        with contextlib.redirect_stderr(err):
            status = helper.main(["verify-digest", "--image", CP_IMAGE, "--digest", "nope"])
        self.assertEqual(status, 1)
        self.assertIn("error:", err.getvalue())

    def test_write_evidence_command(self):
        with tempfile.TemporaryDirectory() as tmp:
            out_file = os.path.join(tmp, "evidence.json")
            status = helper.main(
                [
                    "write-evidence",
                    "--component", "control-plane",
                    "--image", CP_IMAGE,
                    "--digest", CP_DIGEST,
                    "--release", RELEASE,
                    "--sha", SHA,
                    "--output", out_file,
                ]
            )
            self.assertEqual(status, 0)
            self.assertTrue(os.path.exists(out_file))

    def test_write_evidence_command_failure(self):
        err = io.StringIO()
        with contextlib.redirect_stderr(err):
            status = helper.main(
                [
                    "write-evidence",
                    "--component", "control-plane",
                    "--image", CP_IMAGE,
                    "--digest", "bad-digest",
                    "--release", RELEASE,
                    "--sha", SHA,
                    "--output", "/tmp/out.json",
                ]
            )
        self.assertEqual(status, 1)
        self.assertIn("error:", err.getvalue())

    def test_promote_command_success(self):
        from unittest import mock

        components = make_evidence_set()
        with tempfile.TemporaryDirectory() as tmp:
            cp_file = os.path.join(tmp, "cp.json")
            ep_file = os.path.join(tmp, "ep.json")
            edge_file = os.path.join(tmp, "edge.json")
            console_file = os.path.join(tmp, "console.json")
            out_file = os.path.join(tmp, "gh_out.txt")
            helper.write_evidence(
                component="control-plane",
                image=CP_IMAGE,
                digest=CP_DIGEST,
                release=RELEASE,
                sha=SHA,
                output_path=cp_file,
            )
            helper.write_evidence(
                component="execution-plane",
                image=EP_IMAGE,
                digest=EP_DIGEST,
                release=RELEASE,
                sha=SHA,
                output_path=ep_file,
            )
            helper.write_evidence(
                component="edge",
                image=EDGE_IMAGE,
                digest=EDGE_DIGEST,
                release=RELEASE,
                sha=SHA,
                output_path=edge_file,
            )
            helper.write_evidence(
                component="console",
                image=CONSOLE_IMAGE,
                digest=CONSOLE_DIGEST,
                release=RELEASE,
                sha=SHA,
                output_path=console_file,
            )

            out = io.StringIO()
            with mock.patch.object(helper, "prepare_local_promotion") as prepare, mock.patch.object(
                helper,
                "promote_images",
                return_value=[f"{CP_IMAGE}:1.2.3", f"{EP_IMAGE}:1.2.3", f"{EDGE_IMAGE}:1.2.3", f"{CONSOLE_IMAGE}:1.2.3"],
            ):
                with contextlib.redirect_stdout(out):
                    status = helper.main(
                        [
                            "promote",
                            "--evidence", cp_file, ep_file, edge_file, console_file,
                            "--expected-image-base", BASE_IMAGE, "--layout-root", "/tmp/local-oci",
                            "--release-tag", RELEASE,
                            "--channel", "stable",
                            "--sha", SHA,
                            "--short-sha", SHORT_SHA,
                            "--alias-eligible",
                            "--github-output", out_file,
                        ]
                    )
            self.assertEqual(status, 0)
            prepare.assert_called_once()
            self.assertIn(f"{CP_IMAGE}:1.2.3", out.getvalue())
            self.assertIn(f"{EP_IMAGE}:1.2.3", out.getvalue())
            self.assertIn(f"{EDGE_IMAGE}:1.2.3", out.getvalue())
            self.assertIn(f"{CONSOLE_IMAGE}:1.2.3", out.getvalue())

    def test_promote_command_failure(self):
        err = io.StringIO()
        with contextlib.redirect_stderr(err):
            status = helper.main(
                [
                    "promote",
                    "--evidence", "missing1.json", "missing2.json",
                    "--expected-image-base", BASE_IMAGE, "--layout-root", "/tmp/local-oci",
                    "--release-tag", RELEASE,
                    "--channel", "stable",
                    "--sha", SHA,
                    "--short-sha", SHORT_SHA,
                ]
            )
        self.assertEqual(status, 1)
        self.assertIn("error:", err.getvalue())

    def test_promote_command_flat_evidence_list(self):
        ns = SimpleNamespace(
            evidence=["missing1.json", "missing2.json"],
            expected_image_base=BASE_IMAGE,
            release_tag=RELEASE,
            channel="stable",
            sha=SHA,
            short_sha=SHORT_SHA,
            alias_eligible=False,
            github_output="",
        )
        with self.assertRaises(helper.DockerPublishError):
            helper._promote_command(ns)

    def test_promote_rejects_unknown_channel(self):
        with self.assertRaises(SystemExit):
            helper.main(
                [
                    "promote",
                    "--evidence", "a.json", "b.json",
                    "--expected-image-base", BASE_IMAGE, "--layout-root", "/tmp/local-oci",
                    "--release-tag", RELEASE,
                    "--channel", "gamma",
                    "--sha", SHA,
                    "--short-sha", SHORT_SHA,
                ]
            )


if __name__ == "__main__":
    unittest.main()
