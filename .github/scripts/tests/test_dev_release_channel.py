import base64
import contextlib
import importlib.util
import io
import json
import os
import re
import subprocess
import sys
import tempfile
import textwrap
import unittest
from pathlib import Path
from types import SimpleNamespace
from unittest import mock

import yaml
from support import FakeGitHubApi, FakeGitRunner, OWNER_REPO, commit, engine, make_github, tag_ref

TESTS_DIR = Path(__file__).resolve().parent
SCRIPTS_DIR = TESTS_DIR.parent
GITHUB_DIR = SCRIPTS_DIR.parent
REPOSITORY_ROOT = GITHUB_DIR.parent
WORKFLOWS_DIR = GITHUB_DIR / "workflows"
HELPER_PATH = SCRIPTS_DIR / "docker-publish.py"
HELPER_SPEC = importlib.util.spec_from_file_location("docker_publish_dev", HELPER_PATH)
assert HELPER_SPEC is not None and HELPER_SPEC.loader is not None
helper = importlib.util.module_from_spec(HELPER_SPEC)
sys.modules[HELPER_SPEC.name] = helper
HELPER_SPEC.loader.exec_module(helper)

BASE_IMAGE = "ghcr.io/example/envai-teams"
IMAGES = {component: f"{BASE_IMAGE}-{component}" for component in helper.EXPECTED_COMPONENTS}
COMPONENT_DIGESTS = {
    "control-plane": "sha256:" + "a1" * 32,
    "execution-plane": "sha256:" + "b2" * 32,
    "edge": "sha256:" + "c3" * 32,
    "console": "sha256:" + "d4" * 32,
}
OTHER_DIGEST = "sha256:" + "ff" * 32
RELEASE = "v3.1.1-dev.4"
SHA = "8360b2b7e4178fc6b538aab5b248ed3082c169d3"
SHORT_SHA = SHA[:12]


def read_workflow(name: str) -> str:
    return (WORKFLOWS_DIR / name).read_text(encoding="utf-8")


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


def workflow_triggers(workflow: dict) -> dict:
    return workflow.get("on", workflow.get(True))


def parse_github_output(path: Path) -> dict[str, str]:
    outputs: dict[str, str] = {}
    for line in path.read_text(encoding="utf-8").splitlines():
        if "=" in line:
            key, value = line.split("=", 1)
            outputs[key] = value
    return outputs


def make_evidence_set() -> dict[str, helper.BuildEvidence]:
    return {
        component: helper.BuildEvidence(
            component=component,
            image=IMAGES[component],
            digest=COMPONENT_DIGESTS[component],
            release=RELEASE,
            sha=SHA,
        )
        for component in helper.EXPECTED_COMPONENTS
    }


class DevRegistryRunner:
    def __init__(self, tags=None):
        self.tags = dict(tags or {})
        self.calls: list[list[str]] = []

    def __call__(self, cmd, **kwargs):
        self.calls.append(list(cmd))
        subcommand = cmd[1]
        if subcommand == "digest":
            ref = cmd[-1]
            if "@" in ref:
                return SimpleNamespace(returncode=0, stdout=ref.split("@", 1)[1] + "\n", stderr="")
            if ref in self.tags:
                return SimpleNamespace(returncode=0, stdout=self.tags[ref] + "\n", stderr="")
            return SimpleNamespace(returncode=1, stdout="", stderr="MANIFEST_UNKNOWN: manifest unknown")
        if subcommand == "tag":
            image, digest = cmd[2].split("@", 1)
            self.tags[f"{image}:{cmd[3]}"] = digest
            return SimpleNamespace(returncode=0, stdout="", stderr="")
        return SimpleNamespace(returncode=1, stdout="", stderr=f"unsupported command: {cmd}")


class TestDevReleaseEngine(unittest.TestCase):
    def test_dev_branch_channel_and_version_contract(self):
        self.assertEqual(
            engine.RELEASE_BRANCH_CHANNELS,
            {"dev": "dev", "alpha": "alpha", "beta": "beta", "main": None},
        )
        self.assertEqual(engine.parse_version_tag("v3.1.1-dev.1"), engine.Version(3, 1, 1, "dev", 1))
        version = engine.Version(3, 1, 1, "dev", 12)
        self.assertEqual(engine.format_version(version), "3.1.1-dev.12")
        self.assertEqual(engine.tag_name(version), "v3.1.1-dev.12")
        self.assertEqual(engine.parse_version_tag(engine.tag_name(version)), version)
        for invalid in ("v3.1.1-dev", "v3.1.1-dev.0", "v3.1.1-dev.-1", "v3.1.1-dev.1.2", "3.1.1-dev.1"):
            with self.subTest(invalid=invalid):
                self.assertIsNone(engine.parse_version_tag(invalid))
        self.assertLess(engine.CHANNEL_RANK["dev"], engine.CHANNEL_RANK["alpha"])
        self.assertLess(engine.CHANNEL_RANK["alpha"], engine.CHANNEL_RANK["beta"])
        ordered = [
            engine.Version(1, 0, 0, "dev", 9),
            engine.Version(1, 0, 0, "alpha", 1),
            engine.Version(1, 0, 0, "beta", 2),
            engine.Version(1, 0, 0),
            engine.Version(1, 0, 1),
        ]
        self.assertEqual(ordered, sorted(ordered, key=lambda item: item.precedence))

    def test_dev_first_release_from_stable_uses_stable_bump_and_ignores_other_channels(self):
        c0 = commit("c0", "feat: stable release", "")
        cases = (
            ("chore: trigger release and build pipeline", "3.1.1-dev.1"),
            ("fix: patch", "3.1.1-dev.1"),
            ("feat: minor", "3.2.0-dev.1"),
        )
        for subject, expected in cases:
            with self.subTest(subject=subject):
                head = commit("h", subject, "")
                tags = [
                    tag_ref("v3.1.0", "c0"),
                    tag_ref("v3.5.0-alpha.9", "c0"),
                    tag_ref("v3.6.0-beta.2", "c0"),
                ]
                api = FakeGitHubApi()
                github = make_github(api.transport)
                outputs = engine.publish(
                    OWNER_REPO,
                    "dev",
                    "h",
                    git=engine.GitClient(FakeGitRunner([head, c0], tags)),
                    github=github,
                )
                self.assertTrue(outputs.released)
                self.assertEqual(outputs.version, expected)
                self.assertEqual(outputs.tag, f"v{expected}")
                self.assertEqual(outputs.reason, "release_created")
                self.assertTrue(api.release_posts()[0]["prerelease"])

    def test_dev_first_release_without_stable_history_and_skip_branch_scope(self):
        head = commit("h", "feat: initial", "")
        runner = FakeGitRunner([head], [])
        outputs = engine.publish(
            OWNER_REPO,
            "dev",
            "h",
            git=engine.GitClient(runner),
            github=make_github(FakeGitHubApi().transport),
        )
        self.assertEqual(outputs.tag, "v1.0.0-dev.1")
        self.assertEqual(outputs.reason, "release_created")
        unsupported = engine.publish(
            OWNER_REPO,
            "develop",
            "h",
            git=engine.GitClient(runner),
            github=make_github(FakeGitHubApi().transport),
        )
        self.assertEqual(unsupported.reason, "unsupported_branch")
        self.assertFalse(unsupported.released)

    def test_dev_continued_counter_isolates_from_alpha_beta_and_stable(self):
        c0 = commit("c0", "feat: stable release", "")
        c1 = commit("c1", "fix: shipped on dev", "")
        head = commit("h", "chore: trigger release and build pipeline", "")
        tags = [
            tag_ref("v3.1.0", "c0"),
            tag_ref("v3.1.1-dev.1", "c1"),
            tag_ref("v3.2.0-alpha.3", "c1"),
            tag_ref("v3.3.0-beta.2", "c1"),
        ]
        api = FakeGitHubApi()
        outputs = engine.publish(
            OWNER_REPO,
            "dev",
            "h",
            git=engine.GitClient(FakeGitRunner([head, c1, c0], tags)),
            github=make_github(api.transport),
        )
        self.assertTrue(outputs.released)
        self.assertEqual(outputs.version, "3.1.1-dev.2")
        self.assertEqual(outputs.tag, "v3.1.1-dev.2")
        self.assertEqual(outputs.reason, "release_created")
        self.assertTrue(api.release_posts()[0]["prerelease"])

    def test_dev_collision_advances_counter_and_replays_idempotently(self):
        c0 = commit("c0", "feat: stable release", "")
        c1 = commit("c1", "fix: initial dev", "")
        head = commit("h2", "fix: next dev", "")
        tags = [tag_ref("v3.1.0", "c0"), tag_ref("v3.1.1-dev.1", "c1")]
        api = FakeGitHubApi(refs={"v3.1.1-dev.2": "other"})
        outputs = engine.publish(
            OWNER_REPO,
            "dev",
            "h2",
            git=engine.GitClient(FakeGitRunner([head, c1, c0], tags)),
            github=make_github(api.transport),
        )
        self.assertTrue(outputs.released)
        self.assertEqual(outputs.version, "3.1.1-dev.3")
        self.assertEqual(outputs.tag, "v3.1.1-dev.3")
        self.assertEqual(outputs.reason, "release_created")
        body = api.release_posts()[0]["body"]
        self.assertIn("Release 3.1.1-dev.3", body)
        self.assertNotIn("Release 3.1.1-dev.2", body)

        replay_head = commit("h", "fix: shipped", "")
        replay_tags = [tag_ref("v3.1.1-dev.4", "h")]
        replay_api = FakeGitHubApi(
            refs={"v3.1.1-dev.4": "h"},
            releases={"v3.1.1-dev.4": {"html_url": "https://api.github.com/releases/9"}},
        )
        replay = engine.publish(
            OWNER_REPO,
            "dev",
            "h",
            git=engine.GitClient(FakeGitRunner([replay_head], replay_tags)),
            github=make_github(replay_api.transport),
        )
        self.assertFalse(replay.released)
        self.assertTrue(replay.idempotent)
        self.assertEqual(replay.tag, "v3.1.1-dev.4")
        self.assertEqual(replay.reason, "already_released")

    def test_dev_tag_only_replay_recovery_preserves_prerelease(self):
        head = commit("h", "fix: shipped", "")
        tags = [tag_ref("v3.1.1-dev.4", "h")]
        api = FakeGitHubApi(refs={"v3.1.1-dev.4": "h"})
        outputs = engine.publish(
            OWNER_REPO,
            "dev",
            "h",
            git=engine.GitClient(FakeGitRunner([head], tags)),
            github=make_github(api.transport),
        )
        self.assertTrue(outputs.released)
        self.assertEqual(outputs.reason, "tag_only_recovery")
        self.assertEqual(outputs.tag, "v3.1.1-dev.4")
        self.assertTrue(api.release_posts()[0]["prerelease"])

    def test_equal_line_alpha_beta_rank_is_not_reordered_by_dev(self):
        tags = [
            tag_ref("v3.1.1-dev.9", "c-dev"),
            tag_ref("v3.1.1-alpha.1", "c-alpha"),
            tag_ref("v3.1.1-beta.2", "c-beta"),
        ]
        boundary = engine.select_boundary(tags)
        self.assertEqual(boundary.mode, "inflight")
        self.assertEqual(boundary.stop_shas, ("c-beta",))
        self.assertEqual(boundary.base, engine.Version(3, 1, 1))
        without_dev = engine.select_boundary(tags[1:])
        self.assertEqual(without_dev, boundary)
        self.assertEqual(engine.select_boundary(tags, "dev").stop_shas, ("c-dev",))
        self.assertEqual(engine.select_boundary(tags, "alpha").stop_shas, ("c-alpha",))
        self.assertEqual(engine.select_boundary(tags, "beta").stop_shas, ("c-beta",))
        stable_tags = tags + [tag_ref("v3.1.1", "c-stable")]
        stable_boundary = engine.select_boundary(stable_tags)
        self.assertEqual(stable_boundary.mode, "stable")
        self.assertEqual(stable_boundary.stop_shas, ("c-stable",))
        self.assertEqual(stable_boundary.base, engine.Version(3, 1, 1))
        self.assertEqual(engine.select_boundary(stable_tags, "dev").mode, "stable")

    def test_release_engine_channel_parity_for_dev_alpha_beta(self):
        for channel in ("dev", "alpha", "beta"):
            with self.subTest(channel=channel, case="first"):
                c0 = commit("c0", "feat: stable release", "")
                head = commit("h", "fix: patch", "")
                api = FakeGitHubApi()
                outputs = engine.publish(
                    OWNER_REPO,
                    channel,
                    "h",
                    git=engine.GitClient(FakeGitRunner([head, c0], [tag_ref("v3.1.0", "c0")])),
                    github=make_github(api.transport),
                )
                self.assertEqual(outputs.version, f"3.1.1-{channel}.1")
                self.assertEqual(outputs.tag, f"v3.1.1-{channel}.1")
                self.assertTrue(api.release_posts()[0]["prerelease"])
            with self.subTest(channel=channel, case="continued"):
                c0 = commit("c0", "feat: stable release", "")
                c1 = commit("c1", "fix: previous", "")
                head = commit("h", "chore: trigger release and build pipeline", "")
                tags = [tag_ref("v3.1.0", "c0"), tag_ref(f"v3.1.1-{channel}.1", "c1")]
                outputs = engine.publish(
                    OWNER_REPO,
                    channel,
                    "h",
                    git=engine.GitClient(FakeGitRunner([head, c1, c0], tags)),
                    github=make_github(FakeGitHubApi().transport),
                )
                self.assertEqual(outputs.version, f"3.1.1-{channel}.2")
                self.assertEqual(outputs.tag, f"v3.1.1-{channel}.2")
            with self.subTest(channel=channel, case="collision"):
                c0 = commit("c0", "feat: stable release", "")
                c1 = commit("c1", "fix: previous", "")
                head = commit("h2", "fix: next", "")
                tags = [tag_ref("v3.1.0", "c0"), tag_ref(f"v3.1.1-{channel}.1", "c1")]
                api = FakeGitHubApi(refs={f"v3.1.1-{channel}.2": "other"})
                outputs = engine.publish(
                    OWNER_REPO,
                    channel,
                    "h2",
                    git=engine.GitClient(FakeGitRunner([head, c1, c0], tags)),
                    github=make_github(api.transport),
                )
                self.assertEqual(outputs.tag, f"v3.1.1-{channel}.3")
            with self.subTest(channel=channel, case="replay"):
                head = commit("h", "fix: shipped", "")
                tag = f"v3.1.1-{channel}.4"
                api = FakeGitHubApi(
                    refs={tag: "h"},
                    releases={tag: {"html_url": "https://api.github.com/releases/5"}},
                )
                outputs = engine.publish(
                    OWNER_REPO,
                    channel,
                    "h",
                    git=engine.GitClient(FakeGitRunner([head], [tag_ref(tag, "h")])),
                    github=make_github(api.transport),
                )
                self.assertTrue(outputs.idempotent)
                self.assertEqual(outputs.reason, "already_released")

    def test_publish_release_cli_accepts_dev_branch_with_stubbed_clients(self):
        head = commit("h", "fix: initial", "")
        git_client = engine.GitClient(FakeGitRunner([head], []))
        github = make_github(FakeGitHubApi().transport)
        with tempfile.TemporaryDirectory() as tmp:
            output = Path(tmp) / "outputs.txt"
            stdout, stderr = io.StringIO(), io.StringIO()
            with (
                mock.patch.object(engine, "GitClient", lambda: git_client),
                mock.patch.object(engine, "GitHubClient", lambda **kwargs: github),
                mock.patch.dict(
                    os.environ,
                    {"RELEASE_TOKEN": "fixture-token", "GITHUB_API_URL": "https://api.github.com"},
                ),
                contextlib.redirect_stdout(stdout),
                contextlib.redirect_stderr(stderr),
            ):
                status = engine.main(
                    [
                        "publish",
                        "--repository",
                        OWNER_REPO,
                        "--branch",
                        "dev",
                        "--sha",
                        "h",
                        "--github-output",
                        str(output),
                    ]
                )
            self.assertEqual(status, 0, stderr.getvalue())
            content = output.read_text(encoding="utf-8")
            self.assertIn("released=true\n", content)
            self.assertIn("version=1.0.0-dev.1\n", content)
            self.assertIn("tag=v1.0.0-dev.1\n", content)
            self.assertIn("reason=release_created\n", content)
            self.assertIn("version=1.0.0-dev.1 tag=v1.0.0-dev.1", stdout.getvalue())


class TestDevDockerPublishHelper(unittest.TestCase):
    def test_dev_promotion_tags_and_immutable_short_sha_only(self):
        tags = helper.promotion_tags(
            image=IMAGES["control-plane"],
            release_tag=RELEASE,
            channel="dev",
            short_sha=SHORT_SHA,
            alias_eligible=True,
        )
        self.assertEqual(
            [target.tag for target in tags],
            ["3.1.1-dev.4", f"3.1.1-dev.4-{SHORT_SHA}", "dev"],
        )
        no_alias = helper.promotion_tags(
            image=IMAGES["control-plane"],
            release_tag=RELEASE,
            channel="dev",
            short_sha=SHORT_SHA,
            alias_eligible=False,
        )
        self.assertEqual(
            [target.tag for target in no_alias],
            ["3.1.1-dev.4", f"3.1.1-dev.4-{SHORT_SHA}"],
        )
        self.assertTrue(helper._is_immutable_pin(f"3.1.1-dev.4-{SHORT_SHA}"))
        for mutable in ("3.1.1-dev.4", "dev", "latest", "3.1.1-dev.4-a1b2c3d4e5f"):
            with self.subTest(mutable=mutable):
                self.assertFalse(helper._is_immutable_pin(mutable))

    def test_prerelease_channel_promotion_tags_have_identical_shape(self):
        for channel in ("dev", "alpha", "beta"):
            with self.subTest(channel=channel):
                version = f"2.0.0-{channel}.1"
                tags = helper.promotion_tags(
                    image=IMAGES["control-plane"],
                    release_tag=f"v{version}",
                    channel=channel,
                    short_sha=SHORT_SHA,
                    alias_eligible=True,
                )
                self.assertEqual(
                    [target.tag for target in tags],
                    [version, f"{version}-{SHORT_SHA}", channel],
                )
                no_alias = helper.promotion_tags(
                    image=IMAGES["control-plane"],
                    release_tag=f"v{version}",
                    channel=channel,
                    short_sha=SHORT_SHA,
                    alias_eligible=False,
                )
                self.assertEqual([target.tag for target in no_alias], [version, f"{version}-{SHORT_SHA}"])

    def test_dev_coordinate_validation_rejects_mismatches(self):
        helper.validate_coordinates(release_tag=RELEASE, channel="dev", sha=SHA, short_sha=SHORT_SHA)
        cases = (
            (RELEASE, "dev", SHA, "A1B2C3D4E5F6"),
            (RELEASE, "dev", SHA, "000000000000"),
            ("v3.1.1-alpha.4", "dev", SHA, SHORT_SHA),
            ("v3.1.1", "dev", SHA, SHORT_SHA),
            (RELEASE, "stable", SHA, SHORT_SHA),
            (RELEASE, "alpha", SHA, SHORT_SHA),
            (RELEASE, "gamma", SHA, SHORT_SHA),
        )
        for release_tag, channel, sha, short_sha in cases:
            with self.subTest(release_tag=release_tag, channel=channel, short_sha=short_sha):
                with self.assertRaises(helper.DockerPublishError):
                    helper.validate_coordinates(
                        release_tag=release_tag,
                        channel=channel,
                        sha=sha,
                        short_sha=short_sha,
                    )
        for release_tag, channel in (
            ("v3.1.1-dev.0", "dev"),
            ("v3.1.1-dev", "dev"),
            ("v3.1.1-dev.4", "alpha"),
            ("v3.1.1-alpha.4", "dev"),
            ("v3.1.1", "dev"),
        ):
            with self.subTest(release_tag=release_tag, channel=channel):
                with self.assertRaises(helper.DockerPublishError):
                    helper.promotion_tags(
                        image=IMAGES["control-plane"],
                        release_tag=release_tag,
                        channel=channel,
                        short_sha=SHORT_SHA,
                        alias_eligible=True,
                    )

    def test_dev_plan_and_promotion_use_exact_four_canonical_repositories(self):
        evidence = make_evidence_set()
        plan = helper.plan_promotion(
            evidence,
            release_tag=RELEASE,
            channel="dev",
            short_sha=SHORT_SHA,
            alias_eligible=True,
        )
        expected_pairs = []
        for component in helper.EXPECTED_COMPONENTS:
            expected_pairs.append((IMAGES[component], "3.1.1-dev.4"))
            expected_pairs.append((IMAGES[component], f"3.1.1-dev.4-{SHORT_SHA}"))
        for component in helper.EXPECTED_COMPONENTS:
            expected_pairs.append((IMAGES[component], "dev"))
        self.assertEqual([(target.name, target.tag) for _, target in plan], expected_pairs)
        self.assertEqual({target.name for _, target in plan}, set(IMAGES.values()))
        self.assertTrue(all("-dev-" not in target.name for _, target in plan))
        no_alias = helper.plan_promotion(
            evidence,
            release_tag=RELEASE,
            channel="dev",
            short_sha=SHORT_SHA,
            alias_eligible=False,
        )
        self.assertEqual(
            [target.tag for _, target in no_alias],
            ["3.1.1-dev.4", f"3.1.1-dev.4-{SHORT_SHA}"] * 4,
        )
        self.assertNotIn("dev", [target.tag for _, target in no_alias])

        runner = DevRegistryRunner()
        with tempfile.TemporaryDirectory() as tmp:
            output_path = Path(tmp) / "outputs.txt"
            pushed = helper.promote_images(
                evidence,
                release_tag=RELEASE,
                channel="dev",
                short_sha=SHORT_SHA,
                sha=SHA,
                alias_eligible=True,
                runner=runner,
                output_path=str(output_path),
            )
            self.assertEqual(len(pushed), 12)
            for component in helper.EXPECTED_COMPONENTS:
                image = IMAGES[component]
                for tag in ("3.1.1-dev.4", f"3.1.1-dev.4-{SHORT_SHA}", "dev"):
                    self.assertEqual(runner.tags[f"{image}:{tag}"], COMPONENT_DIGESTS[component])
            lines = output_path.read_text(encoding="utf-8")
            self.assertIn(f"control_plane_reference={IMAGES['control-plane']}@{COMPONENT_DIGESTS['control-plane']}\n", lines)
            self.assertIn(f"console_reference={IMAGES['console']}@{COMPONENT_DIGESTS['console']}\n", lines)
            self.assertIn("release_tag=v3.1.1-dev.4\n", lines)

    def test_dev_immutable_short_sha_is_protected_while_rolling_alias_moves(self):
        check = helper.DigestCheck(IMAGES["control-plane"], COMPONENT_DIGESTS["control-plane"])
        pin_tag = f"3.1.1-dev.4-{SHORT_SHA}"
        pin_runner = DevRegistryRunner({f"{IMAGES['control-plane']}:{pin_tag}": OTHER_DIGEST})
        with self.assertRaises(helper.DockerPublishError):
            helper.promote_tag(
                check,
                helper.PromotionTarget(IMAGES["control-plane"], pin_tag),
                runner=pin_runner,
            )
        self.assertFalse(any(call[1] == "tag" for call in pin_runner.calls))

        alias_runner = DevRegistryRunner({f"{IMAGES['control-plane']}:dev": OTHER_DIGEST})
        ref = helper.promote_tag(
            check,
            helper.PromotionTarget(IMAGES["control-plane"], "dev"),
            runner=alias_runner,
        )
        self.assertEqual(ref, f"{IMAGES['control-plane']}:dev")
        self.assertEqual(alias_runner.tags[f"{IMAGES['control-plane']}:dev"], COMPONENT_DIGESTS["control-plane"])

        collision_runner = DevRegistryRunner(
            {f"{IMAGES['edge']}:{pin_tag}": OTHER_DIGEST}
        )
        with self.assertRaises(helper.DockerPublishError):
            helper.promote_images(
                make_evidence_set(),
                release_tag=RELEASE,
                channel="dev",
                short_sha=SHORT_SHA,
                sha=SHA,
                alias_eligible=True,
                runner=collision_runner,
            )
        self.assertFalse(any(call[1] == "tag" for call in collision_runner.calls))

    def test_dev_evidence_roundtrip_and_cli_promote_scope(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            evidence_paths = []
            for component in helper.EXPECTED_COMPONENTS:
                path = root / f"evidence-{component}.json"
                helper.write_evidence(
                    component=component,
                    image=IMAGES[component],
                    digest=COMPONENT_DIGESTS[component],
                    release=RELEASE,
                    sha=SHA,
                    output_path=str(path),
                )
                evidence_paths.append(str(path))
            loaded = [helper.load_evidence(path) for path in evidence_paths]
            validated = helper.validate_evidence_set(
                loaded,
                expected_image_base=BASE_IMAGE,
                expected_release=RELEASE,
                expected_sha=SHA,
            )
            self.assertEqual(list(validated), list(helper.EXPECTED_COMPONENTS))
            self.assertEqual(validated["edge"].release, RELEASE)
            self.assertEqual(validated["edge"].sha, SHA)
            with self.assertRaises(helper.DockerPublishError):
                helper.write_evidence(
                    component="edge",
                    image=IMAGES["edge"],
                    digest=COMPONENT_DIGESTS["edge"],
                    release=RELEASE,
                    sha=SHORT_SHA,
                    output_path=str(root / "short.json"),
                )

            output_path = root / "github-output.txt"
            stdout = io.StringIO()
            pushed = [f"{IMAGES[component]}:3.1.1-dev.4" for component in helper.EXPECTED_COMPONENTS]
            with mock.patch.object(helper, "prepare_local_promotion") as prepare, mock.patch.object(helper, "promote_images", return_value=pushed) as promote:
                with contextlib.redirect_stdout(stdout):
                    status = helper.main(
                        [
                            "promote",
                            "--evidence",
                            *evidence_paths,
                            "--expected-image-base",
                            BASE_IMAGE,
                            "--layout-root",
                            str(root),
                            "--release-tag",
                            RELEASE,
                            "--channel",
                            "dev",
                            "--sha",
                            SHA,
                            "--short-sha",
                            SHORT_SHA,
                            "--alias-eligible",
                            "--github-output",
                            str(output_path),
                        ]
                    )
            self.assertEqual(status, 0)
            self.assertEqual(prepare.call_args.kwargs["channel"], "dev")
            self.assertEqual(prepare.call_args.kwargs["image_base"], BASE_IMAGE)
            kwargs = promote.call_args.kwargs
            self.assertEqual(kwargs["channel"], "dev")
            self.assertEqual(kwargs["release_tag"], RELEASE)
            self.assertEqual(kwargs["sha"], SHA)
            self.assertEqual(kwargs["short_sha"], SHORT_SHA)
            self.assertTrue(kwargs["alias_eligible"])
            self.assertEqual(kwargs["output_path"], str(output_path))
            for line in pushed:
                self.assertIn(line, stdout.getvalue())


class TestDevDockerPublishWorkflow(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.workflow_text = read_workflow("docker-publish-staged.yml")
        cls.workflow = yaml.safe_load(cls.workflow_text)
        validate_block = extract_job_block(cls.workflow_text, "validate")
        validate_steps = extract_steps(validate_block)
        cls.trust_script = extract_step_run_script(
            next(step for step in validate_steps if "Require trusted recovery ref or matching release tag" in step)
        )
        cls.resolve_script = extract_step_run_script(
            next(step for step in validate_steps if "id: resolve" in step)
        )
        cls.verify_script = extract_step_run_script(
            next(step for step in validate_steps if "id: verify" in step)
        )
        promote_block = extract_job_block(cls.workflow_text, "promote")
        cls.alias_script = extract_step_run_script(
            next(
                step for step in extract_steps(promote_block) if "Determine channel alias eligibility" in step
            )
        )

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
            "GITHUB_REPOSITORY": "digitalygo/envai-teams",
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

    def test_publication_event_ref_is_fail_closed(self):
        for event, ref, expected in (
            ("workflow_dispatch", "refs/heads/main", 0),
            ("workflow_dispatch", "refs/heads/alpha", 1),
            ("workflow_dispatch", "refs/tags/v3.1.3", 1),
            ("workflow_dispatch", "refs/heads/ci/private-staging-bootstrap", 1),
            ("release", "refs/tags/v3.1.3", 0),
            ("release", "refs/tags/v3.1.2", 1),
            ("release", "refs/heads/main", 1),
            ("push", "refs/heads/main", 1),
        ):
            with self.subTest(event=event, ref=ref):
                proc = self._run_step(self.trust_script, {
                    "GITHUB_EVENT_NAME": event,
                    "GITHUB_REF": ref,
                    "RELEASE_TAG": "v3.1.3",
                })
                self.assertEqual(expected, proc.returncode, proc.stderr)

    def test_resolve_routes_all_channels_and_rejects_invalid_dev_tags(self):
        cases = (
            ("v3.1.0", "stable", "main", "3.1.0"),
            ("v3.1.1-dev.4", "dev", "dev", "3.1.1-dev.4"),
            ("v3.1.1-alpha.2", "alpha", "alpha", "3.1.1-alpha.2"),
            ("v3.1.1-beta.2", "beta", "beta", "3.1.1-beta.2"),
        )
        for tag, channel, branch, version in cases:
            with self.subTest(tag=tag):
                self.github_output.write_text("", encoding="utf-8")
                proc = self._run_step(self.resolve_script, {"RELEASE_TAG": tag})
                self.assertEqual(proc.returncode, 0, proc.stderr)
                outputs = parse_github_output(self.github_output)
                self.assertEqual(outputs["tag"], tag)
                self.assertEqual(outputs["channel"], channel)
                self.assertEqual(outputs["branch"], branch)
                self.assertEqual(outputs["version"], version)
                self.assertEqual(outputs["image_base"], "ghcr.io/digitalygo/envai-teams")
        for tag in (
            "v3.1.1-dev.0",
            "v3.1.1-dev",
            "v3.1.1-gamma.1",
            "3.1.1-dev.1",
            "v01.1.1-dev.1",
            "v3.1.1-ALPHA.1",
        ):
            with self.subTest(tag=tag):
                self.github_output.write_text("", encoding="utf-8")
                proc = self._run_step(self.resolve_script, {"RELEASE_TAG": tag})
                self.assertNotEqual(proc.returncode, 0)
                self.assertIn("not a canonical envai release tag", proc.stdout + proc.stderr)

    def test_verify_dev_tag_reachable_from_dev_branch_and_not_other_branch(self):
        release_sha = self._commit_file("app.txt", "v1", "release commit")
        self._git(self.repo_dir, "push", "origin", "HEAD:refs/heads/dev")
        self._git(self.repo_dir, "tag", "-a", "v3.1.1-dev.4", "-m", "Dev release", release_sha)
        self._git(self.repo_dir, "push", "origin", "refs/tags/v3.1.1-dev.4")
        self._git(self.repo_dir, "fetch", "origin")
        self._git(self.repo_dir, "checkout", "--detach", release_sha)

        resolve_proc = self._run_step(self.resolve_script, {"RELEASE_TAG": "v3.1.1-dev.4"})
        self.assertEqual(resolve_proc.returncode, 0, resolve_proc.stderr)
        outputs = parse_github_output(self.github_output)
        self.assertEqual(outputs["branch"], "dev")
        self.github_output.write_text("", encoding="utf-8")

        verify_proc = self._run_step(
            self.verify_script,
            {"BRANCH": outputs["branch"], "RELEASE_TAG": outputs["tag"]},
        )
        self.assertEqual(verify_proc.returncode, 0, verify_proc.stdout + verify_proc.stderr)
        outputs = parse_github_output(self.github_output)
        self.assertEqual(outputs["sha"], release_sha)
        self.assertEqual(outputs["short_sha"], release_sha[:12])

        self._git(self.repo_dir, "checkout", "-b", "side")
        side_sha = self._commit_file("side.txt", "side", "side commit")
        self._git(self.repo_dir, "tag", "-a", "v3.1.1-dev.5", "-m", "Side release", side_sha)
        self._git(self.repo_dir, "push", "origin", "refs/tags/v3.1.1-dev.5")
        self._git(self.repo_dir, "checkout", "--detach", side_sha)
        self.github_output.write_text("", encoding="utf-8")

        rejected = self._run_step(
            self.verify_script,
            {"BRANCH": "dev", "RELEASE_TAG": "v3.1.1-dev.5"},
        )
        self.assertNotEqual(rejected.returncode, 0)
        self.assertIn(
            "is not reachable from release branch 'dev'",
            rejected.stdout + rejected.stderr,
        )
        self.assertNotIn("sha", parse_github_output(self.github_output))

    def test_channel_alias_freshness_for_dev_and_other_channels(self):
        bin_dir = self.base_dir / "bin"
        bin_dir.mkdir()
        gh = bin_dir / "gh"
        gh.write_text(
            "#!/usr/bin/env bash\n"
            "set -euo pipefail\n"
            'if [ "${FAKE_GH_FAIL:-}" = "1" ]; then\n'
            "  exit 1\n"
            "fi\n"
            'filter=""\n'
            'args=("$@")\n'
            'for ((i = 0; i < ${#args[@]}; i++)); do\n'
            '  if [ "${args[$i]}" = "--jq" ]; then\n'
            '    filter="${args[$((i + 1))]:-}"\n'
            "  fi\n"
            "done\n"
            'if [ -z "${filter}" ]; then\n'
            '  printf \'%s\\n\' "${FAKE_RELEASES_JSON:-[]}"\n'
            "  exit 0\n"
            "fi\n"
            'printf \'%s\' "${FAKE_RELEASES_JSON:-[]}" | jq -r "${filter}"\n',
            encoding="utf-8",
        )
        gh.chmod(0o755)

        def release(tag: str, draft: bool = False) -> dict:
            return {
                "tag_name": tag,
                "draft": draft,
                "published_at": None if draft else "2026-01-01T00:00:00Z",
            }

        releases = [
            release("v3.1.1-dev.9"),
            release("v3.1.1-dev.10"),
            release("v3.1.1-dev.99", draft=True),
            release("v3.2.0-alpha.1"),
            release("v3.2.0-alpha.2"),
            release("v3.3.0-beta.1"),
            release("v3.3.0-beta.2"),
            release("v3.1.1"),
            release("v3.1.2"),
        ]

        def run_alias(channel: str, release_tag: str, release_list=None, fail: str = ""):
            self.github_output.write_text("", encoding="utf-8")
            payload = json.dumps(releases if release_list is None else release_list)
            env = {
                "PATH": f"{bin_dir}:{os.environ['PATH']}",
                "GITHUB_OUTPUT": str(self.github_output),
                "GITHUB_REPOSITORY": "digitalygo/envai-teams",
                "CHANNEL": channel,
                "RELEASE_TAG": release_tag,
                "FAKE_RELEASES_JSON": payload,
                "FAKE_GH_FAIL": fail,
            }
            proc = subprocess.run(
                ["bash", "-euo", "pipefail", "-c", self.alias_script],
                cwd=self.base_dir,
                env=env,
                capture_output=True,
                text=True,
                timeout=10,
                check=False,
            )
            return proc, parse_github_output(self.github_output)

        self.assertIn("select(.draft == false and .published_at != null)", self.alias_script)
        for channel, release_tag, expected in (
            ("dev", "v3.1.1-dev.10", "true"),
            ("alpha", "v3.2.0-alpha.2", "true"),
            ("beta", "v3.3.0-beta.2", "true"),
            ("stable", "v3.1.2", "true"),
            ("dev", "v3.1.1-dev.9", "false"),
            ("alpha", "v3.2.0-alpha.1", "false"),
            ("beta", "v3.3.0-beta.1", "false"),
            ("stable", "v3.1.1", "false"),
        ):
            with self.subTest(channel=channel, release_tag=release_tag):
                proc, outputs = run_alias(channel, release_tag)
                self.assertEqual(proc.returncode, 0, proc.stdout + proc.stderr)
                self.assertEqual(outputs["eligible"], expected)
        stale_proc, _ = run_alias("dev", "v3.1.1-dev.9")
        self.assertIn("newest v3.1.1-dev.10", stale_proc.stdout + stale_proc.stderr)

        sorted_releases = [
            release("v3.9.0"),
            release("v3.10.0"),
            release("v3.1.1-dev.9"),
            release("v3.1.1-dev.10"),
            release("v3.2.0-alpha.9"),
            release("v3.2.0-alpha.10"),
            release("v3.3.0-beta.9"),
            release("v3.3.0-beta.10"),
        ]
        for channel, release_tag, expected in (
            ("stable", "v3.10.0", "true"),
            ("stable", "v3.9.0", "false"),
            ("dev", "v3.1.1-dev.10", "true"),
            ("dev", "v3.1.1-dev.9", "false"),
            ("alpha", "v3.2.0-alpha.10", "true"),
            ("alpha", "v3.2.0-alpha.9", "false"),
            ("beta", "v3.3.0-beta.10", "true"),
            ("beta", "v3.3.0-beta.9", "false"),
        ):
            with self.subTest(channel=channel, release_tag=release_tag, sorted=True):
                proc, outputs = run_alias(channel, release_tag, sorted_releases)
                self.assertEqual(proc.returncode, 0, proc.stdout + proc.stderr)
                self.assertEqual(outputs["eligible"], expected)

        other_channels = [release("v3.2.0-alpha.2"), release("v3.3.0-beta.2"), release("v3.1.2")]
        missing_cases = (
            ("dev", "v3.1.1-dev.10", [release("v3.1.1-dev.11"), release("v3.2.0-alpha.2")]),
            ("dev", "v3.1.1-dev.10", [release("v3.1.1-dev.8"), release("v3.1.1-dev.9")]),
            ("dev", "v3.1.1-dev.10", other_channels),
            ("dev", "v3.1.1-dev.10", [release("v3.1.1-dev.9"), release("v3.1.1-dev.10", draft=True)]),
        )
        for channel, release_tag, release_list in missing_cases:
            with self.subTest(channel=channel, release_tag=release_tag, missing=True):
                proc, outputs = run_alias(channel, release_tag, release_list)
                self.assertNotEqual(proc.returncode, 0)
                self.assertNotIn("eligible", outputs)
                self.assertIn("Channel alias will not be moved", proc.stdout + proc.stderr)

        no_channel_proc, _ = run_alias("dev", "v3.1.1-dev.10", other_channels)
        self.assertIn("no published release in channel 'dev'", no_channel_proc.stdout + no_channel_proc.stderr)
        missing_current_proc, _ = run_alias(
            "dev",
            "v3.1.1-dev.10",
            [release("v3.1.1-dev.11"), release("v3.1.1-dev.8"), release("v3.2.0-alpha.2")],
        )
        self.assertIn("was not found among published non-draft releases", missing_current_proc.stdout + missing_current_proc.stderr)
        unknown_proc, _ = run_alias("gamma", "v3.1.1-dev.10")
        self.assertNotEqual(unknown_proc.returncode, 0)
        self.assertIn("Unknown release channel", unknown_proc.stdout + unknown_proc.stderr)

        empty_proc, _ = run_alias("dev", "v3.1.1-dev.4", [])
        self.assertNotEqual(empty_proc.returncode, 0)
        self.assertIn("Channel alias will not be moved", empty_proc.stdout + empty_proc.stderr)
        fail_proc, _ = run_alias("dev", "v3.1.1-dev.4", fail="1")
        self.assertNotEqual(fail_proc.returncode, 0)
        self.assertIn("Failed to list GitHub releases", fail_proc.stdout + fail_proc.stderr)

    def test_stage_gates_and_same_four_ghcr_repositories_are_preserved(self):
        jobs = self.workflow["jobs"]
        self.assertEqual(jobs["promote"]["needs"], "validate")
        self.assertEqual(jobs["dispatch"]["needs"], "promote")
        self.assertEqual(jobs["notify"]["needs"], ["validate", "promote", "dispatch"])
        self.assertIn("always()", jobs["notify"]["if"])
        components = [step["with"]["component"] for step in jobs["promote"]["steps"]
                      if step.get("uses") == "./.publisher/.github/actions/build-scan-local"]
        self.assertEqual(components, list(helper.EXPECTED_COMPONENTS))
        self.assertEqual(jobs["promote"]["env"]["IMAGE_BASE"], "${{ needs.validate.outputs.image_base }}")
        self.assertIn("image_base=\"ghcr.io/", self.resolve_script)
        self.assertNotIn("envai-teams-dev", self.workflow_text)
        self.assertIn("dev) pattern='^v[0-9]+\\.[0-9]+\\.[0-9]+-dev\\.[0-9]+$'", self.workflow_text)
        local_action = yaml.safe_load((Path(__file__).resolve().parents[2] / "actions/build-scan-local/action.yml").read_text())
        build_steps = local_action["runs"]["steps"]
        self.assertNotIn("vuln", {step.get("id") for step in build_steps})
        self.assertFalse(any(step.get("name") == "Scan vulnerabilities" for step in build_steps))
        self.assertFalse(any(step.get("with", {}).get("scanners") == "vuln" for step in build_steps))
        secret = next(step for step in build_steps if step.get("id") == "secret")
        self.assertIn("docker-secret-scan.py", secret["run"])
        self.assertIn('exit "$result"', secret["run"])
        self.assertNotIn("continue-on-error", secret)
        scanner = (Path(__file__).resolve().parents[1] / "docker-secret-scan.py").read_text()
        self.assertIn('"--scanners", "secret"', scanner)
        self.assertIn('"UNKNOWN", "LOW", "MEDIUM", "HIGH", "CRITICAL"', scanner)
        self.assertIn('"--exit-code", str(FINDINGS_EXIT)', scanner)
        self.assertIn('raise SecretFindings', scanner)


class TestReleaseAndTriggerWorkflows(unittest.TestCase):
    def test_release_workflow_push_triggers_dev_and_existing_channels(self):
        workflow = yaml.safe_load(read_workflow("release.yml"))
        triggers = workflow_triggers(workflow)
        self.assertEqual(triggers["push"]["branches"], ["dev", "alpha", "beta", "main"])
        text = read_workflow("release.yml")
        self.assertIn("publish-release.py publish", text)
        self.assertIn("RELEASE_TOKEN", text)
        self.assertNotIn("envai-teams-dev", text)

    def test_credentialed_release_jobs_enforce_protected_ref_in_early_step(self):
        release_text = read_workflow("release.yml")
        release = yaml.safe_load(release_text)
        publish = release["jobs"]["publish"]
        self.assertIn("[skip ci]", publish["if"])
        self.assertNotIn("github.ref_protected", publish["if"])
        self.assertEqual(
            [step.get("name") for step in publish["steps"]],
            [
                "Require protected release ref",
                "Preflight release token",
                "Check out full history",
                "Set up exact Python",
                "Verify Python runtime",
                "Publish release",
                "Report release result",
            ],
        )
        release_guard = publish["steps"][0]
        self.assertEqual(release_guard["env"], {"REF_PROTECTED": "${{ github.ref_protected }}"})
        self.assertIn("unprotected repository ref", release_guard["run"])
        self.assertNotIn("RELEASE_TOKEN", str(release_guard))
        self.assertNotIn("uses", release_guard)
        for job_name, job in release["jobs"].items():
            block = extract_job_block(release_text, job_name)
            if "secrets.RELEASE_TOKEN" in block:
                self.assertNotIn("github.ref_protected", job.get("if", ""), job_name)
                self.assertEqual(job["steps"][0]["name"], "Require protected release ref", job_name)
                for index, step in enumerate(job["steps"]):
                    if "secrets.RELEASE_TOKEN" in str(step):
                        self.assertGreater(index, 0, job_name)
                    if "actions/checkout@" in step.get("uses", ""):
                        self.assertGreater(index, 0, job_name)

        trigger_text = read_workflow("trigger-build.yml")
        trigger = yaml.safe_load(trigger_text)
        trigger_job = trigger["jobs"]["trigger"]
        self.assertNotIn("if", trigger_job)
        self.assertEqual(
            [step.get("name") for step in trigger_job["steps"]],
            [
                "Require protected release ref",
                "Validate release branch",
                "Preflight release token",
                "Check out release branch",
                "Push empty trigger commit",
            ],
        )
        trigger_guard = trigger_job["steps"][0]
        self.assertEqual(trigger_guard["env"], {"REF_PROTECTED": "${{ github.ref_protected }}"})
        self.assertIn("unprotected repository ref", trigger_guard["run"])
        self.assertIn("dev|alpha|beta|main)", trigger_guard["run"])
        self.assertIn(
            '"${GITHUB_REF:-}" != "refs/heads/${GITHUB_REF_NAME}"',
            trigger_guard["run"],
        )
        self.assertNotIn("RELEASE_TOKEN", str(trigger_guard))
        self.assertNotIn("uses", trigger_guard)
        trigger_checkout = next(
            step
            for step in trigger_job["steps"]
            if "actions/checkout@" in step.get("uses", "")
        )
        self.assertEqual(trigger_checkout["with"]["ref"], "refs/heads/${{ github.ref_name }}")
        self.assertEqual(trigger_checkout["with"]["fetch-depth"], 1)
        self.assertIs(trigger_checkout["with"]["persist-credentials"], False)
        trigger_push_script = extract_step_run_script(
            next(
                step
                for step in extract_steps(extract_job_block(trigger_text, "trigger"))
                if "Push empty trigger commit" in step
            )
        )
        self.assertNotIn("git -c", trigger_push_script)
        self.assertNotIn("http.extraheader=${auth_header}", trigger_push_script)
        self.assertGreaterEqual(trigger_push_script.count("GIT_CONFIG_COUNT=1"), 2)
        self.assertIn("GIT_CONFIG_KEY_0=http.extraheader", trigger_push_script)
        self.assertIn('GIT_CONFIG_VALUE_0="${auth_header}" git push', trigger_push_script)
        self.assertIn('GIT_CONFIG_VALUE_0="${auth_header}" git fetch', trigger_push_script)
        self.assertIn(
            '"${GITHUB_REF:-}" != "refs/heads/${GITHUB_REF_NAME}"',
            trigger_push_script,
        )
        for job_name, job in trigger["jobs"].items():
            block = extract_job_block(trigger_text, job_name)
            if "secrets.RELEASE_TOKEN" in block:
                self.assertNotIn("github.ref_protected", job.get("if", ""), job_name)
                self.assertEqual(job["steps"][0]["name"], "Require protected release ref", job_name)
                for index, step in enumerate(job["steps"]):
                    if "secrets.RELEASE_TOKEN" in str(step):
                        self.assertGreater(index, 0, job_name)
                    if "actions/checkout@" in step.get("uses", ""):
                        self.assertGreater(index, 0, job_name)

    def test_unprotected_ref_early_guard_fails_visibly_for_all_release_branches(self):
        cases = (
            (
                "release.yml",
                "publish",
                "Refusing to publish a release from an unprotected repository ref",
            ),
            (
                "trigger-build.yml",
                "trigger",
                "Refusing to push the trigger commit from an unprotected repository ref",
            ),
        )
        for workflow_name, job_name, expected_message in cases:
            steps = extract_steps(extract_job_block(read_workflow(workflow_name), job_name))
            guard_script = extract_step_run_script(
                next(step for step in steps if "Require protected release ref" in step)
            )
            for branch in ("dev", "alpha", "beta", "main"):
                with self.subTest(workflow=workflow_name, branch=branch, ref_protected=True):
                    proc = subprocess.run(
                        ["bash", "-euo", "pipefail", "-c", guard_script],
                        env={
                            "PATH": os.environ["PATH"],
                            "GITHUB_REF": f"refs/heads/{branch}",
                            "GITHUB_REF_NAME": branch,
                            "REF_PROTECTED": "true",
                        },
                        capture_output=True,
                        text=True,
                        timeout=10,
                        check=False,
                    )
                    self.assertEqual(proc.returncode, 0, proc.stdout + proc.stderr)
                for ref_protected in ("false", None, "", "TRUE"):
                    with self.subTest(
                        workflow=workflow_name,
                        branch=branch,
                        ref_protected=ref_protected,
                    ):
                        env = {
                            "PATH": os.environ["PATH"],
                            "GITHUB_REF": f"refs/heads/{branch}",
                            "GITHUB_REF_NAME": branch,
                        }
                        if ref_protected is not None:
                            env["REF_PROTECTED"] = ref_protected
                        proc = subprocess.run(
                            ["bash", "-euo", "pipefail", "-c", guard_script],
                            env=env,
                            capture_output=True,
                            text=True,
                            timeout=10,
                            check=False,
                        )
                        self.assertNotEqual(proc.returncode, 0)
                        self.assertIn(expected_message, proc.stdout + proc.stderr)

        trigger_steps = extract_steps(extract_job_block(read_workflow("trigger-build.yml"), "trigger"))
        trigger_guard_script = extract_step_run_script(
            next(step for step in trigger_steps if "Require protected release ref" in step)
        )
        rejected_refs = (
            ("refs/tags/dev", "dev", "refs/heads/dev"),
            ("refs/tags/alpha", "alpha", "refs/heads/alpha"),
            ("refs/tags/beta", "beta", "refs/heads/beta"),
            ("refs/tags/main", "main", "refs/heads/main"),
            ("refs/heads/main", "dev", "refs/heads/dev"),
            ("refs/forge/dev", "dev", "refs/heads/dev"),
            ("", "dev", "refs/heads/dev"),
            ("refs/heads/develop", "develop", "dev, alpha, beta or main"),
            ("refs/heads/feature/dev", "feature/dev", "dev, alpha, beta or main"),
        )
        for git_ref, ref_name, expected in rejected_refs:
            with self.subTest(workflow="trigger-build.yml", trigger_ref=git_ref, trigger_ref_name=ref_name):
                proc = subprocess.run(
                    ["bash", "-euo", "pipefail", "-c", trigger_guard_script],
                    env={
                        "PATH": os.environ["PATH"],
                        "GITHUB_REF": git_ref,
                        "GITHUB_REF_NAME": ref_name,
                        "REF_PROTECTED": "true",
                    },
                    capture_output=True,
                    text=True,
                    timeout=10,
                    check=False,
                )
                self.assertNotEqual(proc.returncode, 0)
                output = proc.stdout + proc.stderr
                self.assertIn("::error::", output)
                self.assertIn(expected, output)

    def test_unprotected_release_and_trigger_paths_do_not_write(self):
        release_steps = extract_steps(extract_job_block(read_workflow("release.yml"), "publish"))
        publish_script = extract_step_run_script(
            next(step for step in release_steps if "id: publish" in step)
        )
        trigger_steps = extract_steps(extract_job_block(read_workflow("trigger-build.yml"), "trigger"))
        push_script = extract_step_run_script(
            next(step for step in trigger_steps if "Push empty trigger commit" in step)
        )
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            bin_dir = root / "bin"
            bin_dir.mkdir()
            python_log = root / "python.log"
            git_log = root / "git.log"
            python_stub = bin_dir / "python3"
            python_stub.write_text(
                "#!/usr/bin/env bash\n"
                'printf \'%s\\n\' "$*" >> "$PYTHON_LOG"\n'
                "exit 0\n",
                encoding="utf-8",
            )
            python_stub.chmod(0o755)
            git_stub = bin_dir / "git"
            git_stub.write_text(
                "#!/usr/bin/env bash\n"
                'printf \'%s\\n\' "$*" >> "$GIT_LOG"\n'
                "exit 0\n",
                encoding="utf-8",
            )
            git_stub.chmod(0o755)
            base_env = {
                "PATH": f"{bin_dir}:{os.environ['PATH']}",
                "GITHUB_REF_NAME": "dev",
                "GITHUB_REPOSITORY": "digitalygo/envai-teams",
                "GITHUB_SHA": SHA,
                "GITHUB_OUTPUT": str(root / "github-output.txt"),
                "RELEASE_TOKEN": "fixture-token",
                "PYTHON_LOG": str(python_log),
                "GIT_LOG": str(git_log),
            }
            for branch in ("dev", "alpha", "beta", "main"):
                for ref_protected in ("false", None):
                    with self.subTest(branch=branch, ref_protected=ref_protected):
                        python_log.unlink(missing_ok=True)
                        git_log.unlink(missing_ok=True)
                        env = dict(base_env)
                        env["GITHUB_REF_NAME"] = branch
                        env["GITHUB_REF"] = f"refs/heads/{branch}"
                        if ref_protected is not None:
                            env["REF_PROTECTED"] = ref_protected

                        release_proc = subprocess.run(
                            ["bash", "-euo", "pipefail", "-c", publish_script],
                            cwd=root,
                            env=env,
                            capture_output=True,
                            text=True,
                            timeout=10,
                            check=False,
                        )
                        self.assertNotEqual(release_proc.returncode, 0)
                        self.assertIn("unprotected repository ref", release_proc.stdout + release_proc.stderr)
                        self.assertFalse(python_log.exists())

                        trigger_proc = subprocess.run(
                            ["bash", "-euo", "pipefail", "-c", push_script],
                            cwd=root,
                            env=env,
                            capture_output=True,
                            text=True,
                            timeout=10,
                            check=False,
                        )
                        self.assertNotEqual(trigger_proc.returncode, 0)
                        self.assertIn("unprotected repository ref", trigger_proc.stdout + trigger_proc.stderr)
                        self.assertFalse(git_log.exists())

            for ref_name, git_ref in (
                ("dev", "refs/tags/dev"),
                ("alpha", "refs/tags/alpha"),
                ("beta", "refs/tags/beta"),
                ("main", "refs/tags/main"),
                ("dev", "refs/heads/main"),
                ("develop", "refs/heads/develop"),
            ):
                with self.subTest(ref_name=ref_name, trigger_ref=git_ref):
                    git_log.unlink(missing_ok=True)
                    env = dict(base_env)
                    env["GITHUB_REF_NAME"] = ref_name
                    env["GITHUB_REF"] = git_ref
                    env["REF_PROTECTED"] = "true"
                    trigger_proc = subprocess.run(
                        ["bash", "-euo", "pipefail", "-c", push_script],
                        cwd=root,
                        env=env,
                        capture_output=True,
                        text=True,
                        timeout=10,
                        check=False,
                    )
                    self.assertNotEqual(trigger_proc.returncode, 0)
                    self.assertIn("::error::", trigger_proc.stdout + trigger_proc.stderr)
                    self.assertFalse(git_log.exists())

    def test_trigger_build_selector_accepts_dev_and_pushes_empty_chore(self):
        text = read_workflow("trigger-build.yml")
        steps = extract_steps(extract_job_block(text, "trigger"))
        selector = extract_step_run_script(
            next(step for step in steps if "Validate release branch" in step)
        )
        for branch in ("dev", "alpha", "beta", "main"):
            with self.subTest(branch=branch):
                proc = subprocess.run(
                    ["bash", "-euo", "pipefail", "-c", selector],
                    env={"PATH": os.environ["PATH"], "GITHUB_REF_NAME": branch},
                    capture_output=True,
                    text=True,
                    timeout=10,
                    check=False,
                )
                self.assertEqual(proc.returncode, 0, proc.stdout + proc.stderr)
        for branch in ("develop", "feature/dev", "main2", ""):
            with self.subTest(branch=branch):
                proc = subprocess.run(
                    ["bash", "-euo", "pipefail", "-c", selector],
                    env={"PATH": os.environ["PATH"], "GITHUB_REF_NAME": branch},
                    capture_output=True,
                    text=True,
                    timeout=10,
                    check=False,
                )
                self.assertNotEqual(proc.returncode, 0)
                self.assertIn("dev, alpha, beta or main", proc.stdout + proc.stderr)

        push_script = extract_step_run_script(
            next(step for step in steps if "Push empty trigger commit" in step)
        )
        token = "fixture-token"
        expected_auth_header = (
            "AUTHORIZATION: basic "
            + base64.b64encode(f"x-access-token:{token}".encode()).decode()
        )
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            bin_dir = root / "bin"
            bin_dir.mkdir()
            git_stub = bin_dir / "git"
            git_stub.write_text(
                "#!/usr/bin/env bash\n"
                "set -euo pipefail\n"
                'printf "invocation\\n" >> "$GIT_LOG"\n'
                'printf "argv=%s\\n" "$*" >> "$GIT_LOG"\n'
                'printf "config_count=%s\\n" "${GIT_CONFIG_COUNT:-}" >> "$GIT_LOG"\n'
                'printf "config_key=%s\\n" "${GIT_CONFIG_KEY_0:-}" >> "$GIT_LOG"\n'
                'printf "config_value=%s\\n" "${GIT_CONFIG_VALUE_0:-}" >> "$GIT_LOG"\n'
                'if [ "${1:-}" = "push" ]; then\n'
                "  count=0\n"
                '  if [ -f "$PUSH_STATE" ]; then\n'
                '    read -r count < "$PUSH_STATE"\n'
                "  fi\n"
                "  count=$((count + 1))\n"
                '  printf "%s\\n" "$count" > "$PUSH_STATE"\n'
                '  if [ "$count" -le "${FAIL_PUSHES:-0}" ]; then\n'
                "    exit 1\n"
                "  fi\n"
                "fi\n"
                "exit 0\n",
                encoding="utf-8",
            )
            git_stub.chmod(0o755)
            for branch in ("dev", "alpha", "beta", "main"):
                for fail_pushes in (0, 1):
                    with self.subTest(branch=branch, fail_pushes=fail_pushes):
                        log_path = root / f"git-{branch}-{fail_pushes}.log"
                        push_state = root / f"push-{branch}-{fail_pushes}.state"
                        proc = subprocess.run(
                            ["bash", "-euo", "pipefail", "-c", push_script],
                            cwd=root,
                            env={
                                "PATH": f"{bin_dir}:{os.environ['PATH']}",
                                "GIT_LOG": str(log_path),
                                "PUSH_STATE": str(push_state),
                                "FAIL_PUSHES": str(fail_pushes),
                                "GITHUB_REF": f"refs/heads/{branch}",
                                "GITHUB_REF_NAME": branch,
                                "GITHUB_REPOSITORY": "digitalygo/envai-teams",
                                "RELEASE_TOKEN": token,
                                "REF_PROTECTED": "true",
                            },
                            capture_output=True,
                            text=True,
                            timeout=10,
                            check=False,
                        )
                        self.assertEqual(proc.returncode, 0, proc.stdout + proc.stderr)
                        blocks = []
                        current = None
                        for line in log_path.read_text(encoding="utf-8").splitlines():
                            if line == "invocation":
                                if current is not None:
                                    blocks.append(current)
                                current = {}
                            else:
                                key, _, value = line.partition("=")
                                self.assertIsNotNone(current)
                                current[key] = value
                        if current is not None:
                            blocks.append(current)
                        argv_lines = [block["argv"] for block in blocks]
                        self.assertIn(
                            "commit --allow-empty -m chore: trigger release and build pipeline",
                            argv_lines,
                        )
                        expected_push = (
                            "push https://github.com/digitalygo/envai-teams.git "
                            f"HEAD:refs/heads/{branch}"
                        )
                        expected_fetch = (
                            "fetch https://github.com/digitalygo/envai-teams.git "
                            f"refs/heads/{branch}"
                        )
                        push_blocks = [block for block in blocks if block["argv"].startswith("push ")]
                        fetch_blocks = [block for block in blocks if block["argv"].startswith("fetch ")]
                        self.assertEqual(len(push_blocks), 1 + fail_pushes)
                        self.assertEqual(len(fetch_blocks), fail_pushes)
                        for block in push_blocks:
                            self.assertEqual(block["argv"], expected_push)
                        for block in fetch_blocks:
                            self.assertEqual(block["argv"], expected_fetch)
                        if fail_pushes:
                            self.assertIn("rebase FETCH_HEAD", argv_lines)
                        else:
                            self.assertNotIn("rebase FETCH_HEAD", argv_lines)
                        for block in blocks:
                            self.assertNotIn(token, block["argv"])
                            self.assertNotIn("AUTHORIZATION", block["argv"])
                            self.assertNotIn("extraheader", block["argv"])
                            self.assertNotIn(expected_auth_header, block["argv"])
                            if block["argv"].startswith(("push ", "fetch ")):
                                self.assertEqual(block["config_count"], "1")
                                self.assertEqual(block["config_key"], "http.extraheader")
                                self.assertEqual(block["config_value"], expected_auth_header)
                            else:
                                self.assertEqual(block["config_count"], "")

    def test_old_special_dev_candidate_files_are_removed(self):
        for relative in (
            ".github/workflows/dev-candidate-publish.yml",
            ".github/scripts/dev_candidate.py",
            ".github/scripts/tests/test_dev_candidate.py",
        ):
            with self.subTest(relative=relative):
                self.assertFalse((REPOSITORY_ROOT / relative).exists())


if __name__ == "__main__":
    unittest.main()
