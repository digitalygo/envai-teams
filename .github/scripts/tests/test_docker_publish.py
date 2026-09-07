import contextlib
import importlib.util
import io
import os
import sys
import tempfile
import unittest
from pathlib import Path
from types import SimpleNamespace

HELPER_PATH = Path(__file__).resolve().parent.parent / "docker-publish.py"
HELPER_SPEC = importlib.util.spec_from_file_location("docker_publish", HELPER_PATH)
assert HELPER_SPEC is not None and HELPER_SPEC.loader is not None
helper = importlib.util.module_from_spec(HELPER_SPEC)
sys.modules[HELPER_SPEC.name] = helper
HELPER_SPEC.loader.exec_module(helper)

IMAGE = "ghcr.io/example/envai-api"
DIGEST = "sha256:" + "ab12" * 16
OTHER = "sha256:" + "cd34" * 16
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
            return SimpleNamespace(returncode=1, stdout="", stderr="missing stub")
        outcome = responses[key]
        if isinstance(outcome, list):
            code, out = outcome.pop(0) if len(outcome) > 1 else outcome[0]
        else:
            code, out = outcome
        return SimpleNamespace(returncode=code, stdout=out, stderr="" if code == 0 else out)

    fake.calls = calls
    return fake


def digest_runner(digest=DIGEST, manifest=MANIFEST):
    ref = f"{IMAGE}@{digest}"
    return runner_for(
        {
            ("manifest", "--platform", "linux/amd64", ref): (0, manifest),
            ("digest", "--platform", "linux/amd64", ref): (0, digest + "\n"),
        }
    )


class TestDigestValidation(unittest.TestCase):
    def test_accepts_canonical_digest(self):
        check = helper.parse_digest("  " + DIGEST + "\n", IMAGE)
        self.assertEqual(check.reference, f"{IMAGE}@{DIGEST}")

    def test_rejects_malformed_digests(self):
        bad_digests = [
            "", "sha256:xyz", "sha256:" + "AB12" * 16, "sha256:" + "ab12" * 15,
            "latest", "sha256:" + "ab12" * 16 + "00",
        ]
        for bad in bad_digests:
            with self.subTest(bad=bad):
                with self.assertRaises(helper.DockerPublishError):
                    helper.parse_digest(bad, IMAGE)

    def test_rejects_bad_image(self):
        bad_images = ["", "ghcr.io/", "image:tag", "ghcr.io//repo", "ghcr.io/owner/repo extra", "-bad/image"]
        for bad in bad_images:
            with self.subTest(bad=bad):
                with self.assertRaises(helper.DockerPublishError):
                    helper.parse_digest(DIGEST, bad)

    def test_verify_digest_success(self):
        check = helper.parse_digest(DIGEST, IMAGE)
        self.assertEqual(helper.verify_digest(check, digest_runner()), check)

    def test_verify_digest_mismatch(self):
        check = helper.parse_digest(DIGEST, IMAGE)
        ref = f"{IMAGE}@{DIGEST}"
        fake = runner_for(
            {
                ("manifest", "--platform", "linux/amd64", ref): (0, MANIFEST),
                ("digest", "--platform", "linux/amd64", ref): (0, OTHER + "\n"),
            }
        )
        with self.assertRaises(helper.DockerPublishError):
            helper.verify_digest(check, fake)

    def test_verify_digest_rejects_index_and_garbage(self):
        check = helper.parse_digest(DIGEST, IMAGE)
        ref = f"{IMAGE}@{DIGEST}"
        index = '{"mediaType":"application/vnd.oci.image.index.v1+json","manifests":[]}'
        no_layers = MANIFEST.replace('"layers"', '"fsLayers"')
        bare = '{"mediaType":"application/vnd.oci.image.manifest.v1+json"}'
        cases = ["not json", "[1,2]", index, bare, no_layers]
        for manifest in cases:
            with self.subTest(manifest=manifest[:20]):
                fake = runner_for(
                    {
                        ("manifest", "--platform", "linux/amd64", ref): (0, manifest),
                        ("digest", "--platform", "linux/amd64", ref): (0, DIGEST),
                    }
                )
                with self.assertRaises(helper.DockerPublishError):
                    helper.verify_digest(check, fake)

    def test_verify_digest_crane_failure(self):
        check = helper.parse_digest(DIGEST, IMAGE)
        with self.assertRaises(helper.DockerPublishError):
            helper.verify_digest(check, runner_for({}))

    def test_crane_os_error(self):
        def boom(cmd, **kwargs):
            raise OSError("no crane")

        check = helper.parse_digest(DIGEST, IMAGE)
        with self.assertRaises(helper.DockerPublishError):
            helper.verify_digest(check, boom)
        with self.assertRaises(helper.DockerPublishError):
            helper.verify_promotion(check=check, tags=[helper.PromotionTarget(IMAGE, "latest")], runner=boom)


class TestPromotionTags(unittest.TestCase):
    def test_stable_with_aliases(self):
        tags = helper.promotion_tags(
            image=IMAGE, release_tag="v1.2.3", channel="stable", short_sha="a1b2c3d4e5f6", alias_eligible=True
        )
        self.assertEqual([t.tag for t in tags], ["1.2.3", "1.2.3-a1b2c3d4e5f6", "1.2", "1", "latest"])

    def test_stable_without_aliases(self):
        tags = helper.promotion_tags(
            image=IMAGE, release_tag="v1.2.3", channel="stable", short_sha="a1b2c3d4e5f6", alias_eligible=False
        )
        self.assertEqual([t.tag for t in tags], ["1.2.3", "1.2.3-a1b2c3d4e5f6"])

    def test_prerelease_channels(self):
        for channel in ("alpha", "beta"):
            with self.subTest(channel=channel):
                tags = helper.promotion_tags(
                    image=IMAGE, release_tag="v2.0.0", channel=channel,
                    short_sha="a1b2c3d4e5f6", alias_eligible=True,
                )
                self.assertEqual([t.tag for t in tags], ["2.0.0", "2.0.0-a1b2c3d4e5f6", channel])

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
                        image=IMAGE, release_tag=release_tag, channel=channel,
                        short_sha=short_sha, alias_eligible=True,
                    )
        with self.assertRaises(helper.DockerPublishError):
            helper.promotion_tags(
                image="bad image", release_tag="v1.2.3", channel="stable",
                short_sha="a1b2c3d4e5f6", alias_eligible=False,
            )


class TestVerifyPromotion(unittest.TestCase):
    def promote(self, tags, responses, output=None):
        check = helper.parse_digest(DIGEST, IMAGE)
        targets = [helper.PromotionTarget(IMAGE, tag) for tag in tags]
        kwargs = {"runner": runner_for(responses)}
        if output is not None:
            kwargs["output_path"] = output
        return helper.verify_promotion(check=check, tags=targets, **kwargs)

    def test_tags_and_verifies(self):
        ref = f"{IMAGE}@{DIGEST}"
        responses = {
            ("digest", f"{IMAGE}:1.2.3"): [(1, "not found"), (0, DIGEST + "\n")],
            ("tag", ref, "1.2.3"): (0, ""),
        }
        pushed = self.promote(["1.2.3"], responses)
        self.assertEqual(pushed, [f"{IMAGE}:1.2.3"])

    def test_idempotent_same_digest(self):
        fake = runner_for({("digest", f"{IMAGE}:latest"): (0, DIGEST + "\n")})
        pushed = helper.verify_promotion(
            check=helper.parse_digest(DIGEST, IMAGE),
            tags=[helper.PromotionTarget(IMAGE, "latest")],
            runner=fake,
        )
        self.assertEqual(pushed, [f"{IMAGE}:latest"])
        self.assertEqual(fake.calls, [["crane", "digest", f"{IMAGE}:latest"]])

    def test_rejects_pin_overwrite(self):
        for pin in ("1.2.3-a1b2c3d4e5f6", "1.0.0-alpha.1-a1b2c3d4e5f6"):
            with self.subTest(pin=pin):
                fake = runner_for({("digest", f"{IMAGE}:{pin}"): (0, OTHER + "\n")})
                with self.assertRaises(helper.DockerPublishError):
                    helper.verify_promotion(
                        check=helper.parse_digest(DIGEST, IMAGE),
                        tags=[helper.PromotionTarget(IMAGE, pin)],
                        runner=fake,
                    )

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
        ref = f"{IMAGE}@{DIGEST}"
        fake = runner_for(
            {
                ("digest", f"{IMAGE}:1.0.0-alpha.1"): [(0, OTHER + "\n"), (0, DIGEST + "\n")],
                ("tag", ref, "1.0.0-alpha.1"): (0, ""),
            }
        )
        pushed = helper.verify_promotion(
            check=helper.parse_digest(DIGEST, IMAGE),
            tags=[helper.PromotionTarget(IMAGE, "1.0.0-alpha.1")],
            runner=fake,
        )
        self.assertEqual(pushed, [f"{IMAGE}:1.0.0-alpha.1"])
        self.assertIn(["crane", "tag", ref, "1.0.0-alpha.1"], fake.calls)

    def test_tag_and_verify_failures(self):
        ref = f"{IMAGE}@{DIGEST}"
        cases = [
            (
                "tag denied",
                {
                    ("digest", f"{IMAGE}:latest"): (1, "missing"),
                    ("tag", ref, "latest"): (1, "denied"),
                },
                "denied",
            ),
            (
                "probe fails after tag",
                {
                    ("digest", f"{IMAGE}:latest"): [(1, "missing"), (1, "gone")],
                    ("tag", ref, "latest"): (0, ""),
                },
                "failed",
            ),
            (
                "mismatch",
                {
                    ("digest", f"{IMAGE}:latest"): [(1, "missing"), (0, OTHER)],
                    ("tag", ref, "latest"): (0, ""),
                },
                "resolved elsewhere",
            ),
            (
                "malformed",
                {
                    ("digest", f"{IMAGE}:latest"): [(1, "missing"), (0, "not-a-digest")],
                    ("tag", ref, "latest"): (0, ""),
                },
                "canonical sha256",
            ),
        ]
        for name, responses, fragment in cases:
            with self.subTest(name=name):
                with self.assertRaises(helper.DockerPublishError) as ctx:
                    self.promote(["latest"], responses)
                self.assertIn(fragment, str(ctx.exception))

    def test_rejects_empty_and_bad_names(self):
        check = helper.parse_digest(DIGEST, IMAGE)
        with self.assertRaises(helper.DockerPublishError):
            helper.verify_promotion(check=check, tags=[], runner=runner_for({}))
        for bad in ("bad/tag", "bad tag", ""):
            with self.subTest(bad=bad):
                with self.assertRaises(helper.DockerPublishError):
                    helper.verify_promotion(
                        check=check, tags=[helper.PromotionTarget(IMAGE, bad)], runner=runner_for({})
                    )

    def test_writes_output_file(self):
        ref = f"{IMAGE}@{DIGEST}"
        responses = {
            ("digest", f"{IMAGE}:latest"): [(1, "missing"), (0, DIGEST)],
            ("tag", ref, "latest"): (0, ""),
        }
        with tempfile.TemporaryDirectory() as tmp:
            path = os.path.join(tmp, "out.txt")
            self.promote(["latest"], responses, output=path)
            self.assertEqual(Path(path).read_text(encoding="utf-8"), f"promoted={IMAGE}:latest\n")
        with self.assertRaises(OSError):
            self.promote(
                ["latest"],
                {("digest", f"{IMAGE}:latest"): (0, DIGEST)},
                output="/nonexistent-dir/out.txt",
            )

    def test_ignores_non_pin_overwrite_for_alias(self):
        ref = f"{IMAGE}@{DIGEST}"
        responses = {
            ("digest", f"{IMAGE}:latest"): [(0, OTHER + "\n"), (0, DIGEST)],
            ("tag", ref, "latest"): (0, ""),
        }
        pushed = self.promote(["latest"], responses)
        self.assertEqual(pushed, [f"{IMAGE}:latest"])

    def test_promote_duplicate_pair(self):
        check = helper.parse_digest(DIGEST, IMAGE)
        ref = f"{IMAGE}@{DIGEST}"
        tag_responses = {
            ("digest", f"{IMAGE}:dup-two"): [(1, "missing"), (0, DIGEST)],
            ("tag", ref, "dup-two"): (0, ""),
        }
        with self.assertRaises(helper.DockerPublishError) as ctx:
            helper.verify_promotion(
                check=check,
                tags=[helper.PromotionTarget(IMAGE, "dup-two"), helper.PromotionTarget(IMAGE, "dup-two")],
                runner=runner_for(tag_responses),
            )
        self.assertIn("seen twice", str(ctx.exception))


class TestCli(unittest.TestCase):
    def test_verify_digest_command(self):
        from unittest import mock

        out = io.StringIO()
        with mock.patch.object(helper, "verify_digest", return_value=helper.parse_digest(DIGEST, IMAGE)):
            with contextlib.redirect_stdout(out):
                status = helper.main(["verify-digest", "--image", IMAGE, "--digest", DIGEST])
        self.assertEqual(status, 0)
        self.assertIn(DIGEST, out.getvalue())

    def test_verify_digest_command_failure(self):
        err = io.StringIO()
        with contextlib.redirect_stderr(err):
            status = helper.main(["verify-digest", "--image", IMAGE, "--digest", "nope"])
        self.assertEqual(status, 1)
        self.assertIn("error:", err.getvalue())

    def test_promote_lists_tags(self):
        from unittest import mock

        out = io.StringIO()
        with tempfile.TemporaryDirectory() as tmp:
            path = os.path.join(tmp, "out.txt")
            with mock.patch.object(helper, "verify_promotion", return_value=[f"{IMAGE}:1.2.3"]):
                with contextlib.redirect_stdout(out):
                    status = helper.main(
                    [
                        "promote",
                        "--image", IMAGE,
                        "--digest", DIGEST,
                        "--release-tag", "v1.2.3",
                        "--channel", "stable",
                        "--short-sha", "a1b2c3d4e5f6",
                        "--github-output", path,
                    ]
                )
        self.assertEqual(status, 0)
        self.assertIn(f"{IMAGE}:1.2.3", out.getvalue())

    def test_promote_command_failure(self):
        err = io.StringIO()
        with contextlib.redirect_stderr(err):
            status = helper.main(
                [
                    "promote",
                    "--image", IMAGE,
                    "--digest", DIGEST,
                    "--release-tag", "v1.2",
                    "--channel", "stable",
                    "--short-sha", "a1b2c3d4e5f6",
                ]
            )
        self.assertEqual(status, 1)
        self.assertIn("error:", err.getvalue())

    def test_promote_rejects_unknown_channel(self):
        from unittest import mock

        with mock.patch.object(helper, "verify_promotion", side_effect=AssertionError("must not promote")):
            with self.assertRaises(SystemExit):
                helper.main(
                [
                    "promote",
                    "--image", IMAGE,
                    "--digest", DIGEST,
                    "--release-tag", "v1.2.3",
                    "--channel", "dev",
                    "--short-sha", "a1b2c3d4e5f6",
                ]
            )

    def test_promote_alias_flag(self):
        from unittest import mock

        out = io.StringIO()
        with mock.patch.object(helper, "verify_promotion", return_value=[f"{IMAGE}:alpha"]):
            with contextlib.redirect_stdout(out):
                status = helper.main(
                [
                    "promote",
                    "--image", IMAGE,
                    "--digest", DIGEST,
                    "--release-tag", "v1.0.0-alpha.1",
                    "--channel", "alpha",
                    "--short-sha", "a1b2c3d4e5f6",
                    "--alias-eligible",
                ]
            )
        self.assertEqual(status, 0)
        self.assertIn(f"{IMAGE}:alpha", out.getvalue())


if __name__ == "__main__":
    unittest.main()
