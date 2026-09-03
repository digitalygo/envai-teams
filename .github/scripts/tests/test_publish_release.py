"""Standard-library tests for the publish-release release engine.

The engine lives at `.github/scripts/publish-release.py`; its filename
contains a hyphen so it cannot be imported by module name. This suite loads
it explicitly with `importlib.util.spec_from_file_location`, registers the
module in `sys.modules` and executes it, then exercises the planning logic
(tag parsing, commit classification, skip markers, boundary selection,
version computation) and the Git/GitHub adapters through fakes.

The tests pin actual engine behavior. Where a result looks surprising, the
assertion still documents what the engine does today and reports it instead
of skipping it. No test is skipped on purpose.
"""

import contextlib
import importlib.util
import io
import json
import os
import sys
import tempfile
import unittest
import urllib.parse
from pathlib import Path
from unittest import mock

_SCRIPT = Path(__file__).resolve().parent.parent / "publish-release.py"
_SPEC = importlib.util.spec_from_file_location("publish_release", _SCRIPT)
engine = importlib.util.module_from_spec(_SPEC)
sys.modules[_SPEC.name] = engine
assert _SPEC.loader is not None
_SPEC.loader.exec_module(engine)

OWNER_REPO = "owner/repo"
API_BASE = "https://api.github.com"


def commit(sha: str, subject: str, body: str = "") -> engine.Commit:
    return engine.Commit(sha, subject, body)


def tag_ref(name: str, at: str, version: engine.Version | None = None) -> engine.TagRef:
    if version is None:
        version = engine.parse_version_tag(name)
    return engine.TagRef(name, at, version)


def make_github(transport) -> engine.GitHubClient:
    return engine.GitHubClient("token", OWNER_REPO, transport=transport)


class FakeGitRunner:
    """Emulates the git subcommands the engine shells out to."""

    def __init__(self, history=None, tags=None):
        self.history = list(history) if history is not None else []
        self.tags = list(tags) if tags is not None else []
        self.calls = []

    def __call__(self, args: list[str]) -> str:
        self.calls.append(list(args))
        if args[0] == "for-each-ref":
            return "".join(f"{tag.name}\t{tag.commit}\t{tag.commit}\n" for tag in self.tags)
        if args[0] == "log":
            rest = args[1:]
            if "-1" in rest:
                sha = rest[-1]
                return self._format([c for c in self.history if c.sha == sha])
            stops = set()
            if "--not" in rest:
                stops = set(rest[rest.index("--not") + 1:])
            return self._format([c for c in self.history if c.sha not in stops])
        raise AssertionError(f"unexpected git invocation: {args}")

    @staticmethod
    def _format(commits: list[engine.Commit]) -> str:
        return "".join(
            f"{c.sha}{engine.FIELD_SEPARATOR}{c.subject}{engine.FIELD_SEPARATOR}"
            f"{c.body}{engine.RECORD_SEPARATOR}\n"
            for c in commits
        )


class FakeGitHubApi:
    """Emulates the GitHub REST endpoints the engine calls."""

    def __init__(self, refs=None, releases=None, base_url: str = API_BASE):
        self.refs = dict(refs or {})
        self.releases = dict(releases or {})
        self.base_url = base_url
        self.calls = []

    def transport(self, request):
        method = request.get_method()
        path = urllib.parse.urlparse(request.full_url).path
        payload = json.loads(request.data) if request.data else None
        self.calls.append((method, path, payload))
        if method == "POST" and path.endswith("/git/refs"):
            ref = payload["ref"]
            tag = ref.removeprefix("refs/tags/")
            if tag in self.refs:
                return 422, b'{"message": "Reference already exists"}'
            self.refs[tag] = payload["sha"]
            return 201, json.dumps({"ref": ref, "object": {"sha": payload["sha"]}}).encode()
        if method == "GET" and "/releases/tags/" in path:
            tag = path.rsplit("/", 1)[1]
            if tag in self.releases:
                return 200, json.dumps(self.releases[tag]).encode()
            return 404, b'{"message": "Not Found"}'
        if method == "POST" and path.endswith("/releases"):
            tag = payload["tag_name"]
            release = self.releases.setdefault(
                tag, {"tag_name": tag, "html_url": f"{self.base_url}/releases/tag/{tag}"}
            )
            return 201, json.dumps(release).encode()
        if method == "GET" and path.startswith("/repos/") and "/git/ref/tags/" in path:
            tag = path.rsplit("/", 1)[1]
            if tag in self.refs:
                return 200, json.dumps({"object": {"type": "commit", "sha": self.refs[tag]}}).encode()
            return 404, b'{"message": "Not Found"}'
        if method == "GET" and "/git/tags/" in path:
            obj_sha = path.rsplit("/", 1)[1]
            return 200, json.dumps({"object": {"type": "commit", "sha": f"deref-{obj_sha}"}}).encode()
        raise AssertionError(f"unexpected github call: {method} {path}")

    def release_posts(self) -> list[dict]:
        return [payload for method, path, payload in self.calls if method == "POST" and path.endswith("/releases")]


class RacingReleaseTransport:
    """Simulates a concurrent run creating the release between our planning
    and our own create_release call, answering with the realistic GitHub 422
    payload that carries an already_exists error code."""

    def __init__(self, api, *, insert=True):
        self.api = api
        self.insert = insert
        self.raced = False

    def __call__(self, request):
        method = request.get_method()
        path = urllib.parse.urlparse(request.full_url).path
        if method == "POST" and path.endswith("/releases") and not self.raced:
            self.raced = True
            tag = json.loads(request.data)["tag_name"]
            if self.insert:
                self.api.releases.setdefault(
                    tag, {"tag_name": tag, "html_url": f"{self.api.base_url}/releases/tag/{tag}"}
                )
            return 422, (
                b'{"message": "Validation Failed", "errors": [{"resource": "Release",'
                b' "field": "tag_name", "code": "already_exists"}]}'
            )
        return self.api.transport(request)


class TestModuleLoading(unittest.TestCase):
    def test_engine_loaded_from_script(self):
        self.assertEqual(_SPEC.name, "publish_release")
        self.assertIn("publish_release", sys.modules)
        self.assertTrue(callable(engine.publish))
        self.assertEqual(engine.MAX_CLAIM_ATTEMPTS, 50)


class TestVersionParsing(unittest.TestCase):
    def test_canonical_stable(self):
        self.assertEqual(engine.parse_version_tag("v1.2.3"), engine.Version(1, 2, 3))

    def test_canonical_prerelease(self):
        self.assertEqual(engine.parse_version_tag("v0.0.1-alpha.1"), engine.Version(0, 0, 1, "alpha", 1))
        self.assertEqual(engine.parse_version_tag("v10.20.30-beta.99"), engine.Version(10, 20, 30, "beta", 99))

    def test_zero_segments_allowed(self):
        self.assertEqual(engine.parse_version_tag("v0.0.0"), engine.Version(0, 0, 0))
        self.assertEqual(engine.parse_version_tag("v0.2.0-alpha.7"), engine.Version(0, 2, 0, "alpha", 7))

    def test_rejects_non_canonical(self):
        invalid = [
            "1.2.3",
            "v1.2",
            "v1.2.3.4",
            "v01.2.3",
            "v1.02.3",
            "v1.2.03",
            "v1.2.3-rc.1",
            "v1.2.3-alpha",
            "v1.2.3-alpha.",
            "v1.2.3-alpha.0",
            "v1.2.3-alpha.-1",
            "v1.2.3-alpha.1.2",
            "v1.2.3-ALPHA.1",
            "v1.2.3-",
            "v1.2.3-x",
            "-v1.2.3",
            "",
            "main",
        ]
        for name in invalid:
            with self.subTest(name=name):
                self.assertIsNone(engine.parse_version_tag(name))

    def test_rejects_unicode_decimal_digits(self):
        invalid = [
            "v10\u0663.2.3",
            "v1.20\u0663.3",
            "v1.2.3-alpha.1\u0662",
            "v1.2.\uff13",
            "v1.\uff12.3",
            "v\u0967.2.3",
            "v1.2.3\u0968",
        ]
        for name in invalid:
            with self.subTest(name=name):
                self.assertIsNone(engine.parse_version_tag(name))

    def test_rejects_trailing_newlines(self):
        invalid = ["v1.2.3\n", "v1.2.3\r\n", "v1.2.3-alpha.1\n", "v0.0.0\n", "v1.2.3\n\n"]
        for name in invalid:
            with self.subTest(name=name):
                self.assertIsNone(engine.parse_version_tag(name))

    def test_format_and_tag_name_roundtrip(self):
        version = engine.Version(1, 2, 3, "beta", 7)
        self.assertEqual(engine.format_version(version), "1.2.3-beta.7")
        self.assertEqual(engine.tag_name(version), "v1.2.3-beta.7")
        self.assertEqual(engine.parse_version_tag(engine.tag_name(version)), version)
        self.assertEqual(engine.tag_name(engine.Version(0, 0, 0)), "v0.0.0")

    def test_prerelease_and_core_properties(self):
        version = engine.Version(1, 2, 3, "beta", 4)
        self.assertTrue(version.is_prerelease)
        self.assertEqual(version.core, engine.Version(1, 2, 3))
        self.assertFalse(engine.Version(1, 2, 3).is_prerelease)

    def test_precedence_ordering(self):
        versions = [
            engine.Version(1, 0, 0, "beta", 2),
            engine.Version(1, 0, 0, "alpha", 9),
            engine.Version(1, 0, 0),
            engine.Version(1, 0, 1),
        ]
        self.assertEqual(
            sorted(versions, key=lambda v: v.precedence),
            [
                engine.Version(1, 0, 0, "alpha", 9),
                engine.Version(1, 0, 0, "beta", 2),
                engine.Version(1, 0, 0),
                engine.Version(1, 0, 1),
            ],
        )


class TestCommitClassification(unittest.TestCase):
    def test_standard_types(self):
        expected = {"feat": "minor", "fix": "patch", "chore": "patch", "refactor": "patch", "build": "patch"}
        for commit_type, bump in expected.items():
            with self.subTest(commit_type=commit_type):
                self.assertEqual(engine.commit_bump(f"{commit_type}: change", ""), bump)

    def test_ignored_types(self):
        for commit_type in ("docs", "test", "style", "ci", "perf", "revert", "deps", "feat2"):
            with self.subTest(commit_type=commit_type):
                self.assertIsNone(engine.commit_bump(f"{commit_type}: change", ""))

    def test_non_conforming_subjects(self):
        for subject in ("", "feat", "feat:", "feat: ", "Feat: x", "feat:x", "Merge pull request #42 from org/branch", "v1.0.0", "random text"):
            with self.subTest(subject=subject):
                self.assertIsNone(engine.commit_bump(subject, ""))

    def test_scoped_commits(self):
        self.assertEqual(engine.commit_bump("feat(api): add endpoint", ""), "minor")
        self.assertEqual(engine.commit_bump("build(deps): bump image", ""), "patch")
        self.assertEqual(engine.commit_bump("feat(): empty scope", ""), "minor")

    def test_scoped_bang_is_breaking(self):
        self.assertEqual(engine.commit_bump("feat!: break everything", ""), "major")
        self.assertEqual(engine.commit_bump("fix!: break everything", ""), "major")
        self.assertEqual(engine.commit_bump("feat(api)!: break endpoint", ""), "major")

    def test_bang_on_non_breaking_type_stays_bump(self):
        self.assertEqual(engine.commit_bump("chore!: tidy only", ""), "patch")
        self.assertEqual(engine.commit_bump("refactor!: internal only", ""), "patch")

    def test_breaking_change_footer(self):
        for body in ("BREAKING CHANGE: drop endpoint", "BREAKING-CHANGE: drop endpoint", "  BREAKING CHANGE: drop endpoint"):
            with self.subTest(body=body):
                self.assertEqual(engine.commit_bump("feat(api): add endpoint", body), "major")
        self.assertEqual(engine.commit_bump("feat: add endpoint", "\n\nBREAKING CHANGE: drop endpoint"), "major")

    def test_breaking_footer_ignored_for_unlisted_types(self):
        self.assertIsNone(engine.commit_bump("docs: note", "\n\nBREAKING CHANGE: drop endpoint"))
        self.assertEqual(engine.commit_bump("chore: note", "\n\nBREAKING CHANGE: drop endpoint"), "patch")

    def test_footer_not_matched_mid_line(self):
        self.assertEqual(engine.commit_bump("feat: add endpoint", "see note BREAKING CHANGE: drop endpoint"), "minor")

    def test_has_breaking_footer(self):
        self.assertTrue(engine.has_breaking_footer("BREAKING CHANGE: x"))
        self.assertTrue(engine.has_breaking_footer("line one\nBREAKING-CHANGE: x"))
        self.assertTrue(engine.has_breaking_footer("  BREAKING CHANGE: x"))
        self.assertFalse(engine.has_breaking_footer(""))
        self.assertFalse(engine.has_breaking_footer("inline BREAKING CHANGE: x"))
        self.assertFalse(engine.has_breaking_footer("BREAKING_CHANGE: x"))

    def test_max_bump_ranking(self):
        self.assertIsNone(engine.max_bump([]))
        self.assertIsNone(engine.max_bump([None, None]))
        self.assertEqual(engine.max_bump(["patch", "minor", "major"]), "major")
        self.assertEqual(engine.max_bump([None, "patch", None]), "patch")


class TestSkipMarkers(unittest.TestCase):
    def test_markers_detected_in_subject_and_body(self):
        markers = ("[skip ci]", "[ci skip]", "[no ci]", "[skip actions]", "[actions skip]")
        for marker in markers:
            with self.subTest(marker=marker):
                self.assertTrue(engine.is_skip_commit(commit("a", f"feat: {marker}", "")))
                self.assertTrue(engine.is_skip_commit(commit("a", "feat: x", marker)))

    def test_markers_case_insensitive(self):
        self.assertTrue(engine.is_skip_commit(commit("a", "feat: [Skip CI]", "")))
        self.assertTrue(engine.is_skip_commit(commit("a", "feat: x", "[CI SKIP]")))

    def test_plain_text_is_not_a_marker(self):
        self.assertFalse(engine.is_skip_commit(commit("a", "feat: skip ci mentioned", "")))
        self.assertFalse(engine.is_skip_commit(commit("a", "feat: x", "no brackets around skip ci")))

    def test_eligibility_respects_skip_and_type(self):
        self.assertFalse(engine.commit_is_eligible(commit("a", "feat: x [skip ci]", "")))
        self.assertFalse(engine.commit_is_eligible(commit("a", "docs: x", "")))
        self.assertTrue(engine.commit_is_eligible(commit("a", "fix: x", "")))

    def test_publish_aborts_on_skip_head(self):
        runner = FakeGitRunner([commit("h", "feat: x [skip ci]", "")], [])
        github = make_github(FakeGitHubApi().transport)
        outputs = engine.publish(OWNER_REPO, "main", "h", git=engine.GitClient(runner), github=github)
        self.assertEqual(outputs.reason, "skip_ci_head_commit")
        self.assertFalse(outputs.released)
        self.assertFalse(outputs.idempotent)


class TestBoundarySelection(unittest.TestCase):
    def test_first_when_no_tags(self):
        boundary = engine.select_boundary([])
        self.assertEqual(boundary, engine.Boundary("first", (), None))

    def test_first_when_only_non_canonical_tags(self):
        boundary = engine.select_boundary([tag_ref("release-1", "c1")])
        self.assertEqual(boundary, engine.Boundary("first", (), None))

    def test_stable_boundary(self):
        boundary = engine.select_boundary([tag_ref("v1.0.0", "c1")])
        self.assertEqual(boundary.mode, "stable")
        self.assertEqual(boundary.stop_shas, ("c1",))
        self.assertEqual(boundary.base, engine.Version(1, 0, 0))

    def test_beta_boundary_ignores_alpha_tags(self):
        tags = [tag_ref("v1.0.0", "c0"), tag_ref("v1.1.0-alpha.1", "c1")]
        boundary = engine.select_boundary(tags, "beta")
        self.assertEqual(boundary.mode, "stable")
        self.assertEqual(boundary.stop_shas, ("c0",))
        self.assertEqual(boundary.base, engine.Version(1, 0, 0))

    def test_inflight_boundary(self):
        boundary = engine.select_boundary([tag_ref("v1.0.0-alpha.2", "c1")])
        self.assertEqual(boundary.mode, "inflight")
        self.assertEqual(boundary.stop_shas, ("c1",))
        self.assertEqual(boundary.base, engine.Version(1, 0, 0))

    def test_stable_tag_wins_over_prerelease(self):
        tags = [tag_ref("v1.9.9-alpha.99", "c1"), tag_ref("v2.0.0", "c2")]
        boundary = engine.select_boundary(tags)
        self.assertEqual(boundary.mode, "stable")
        self.assertEqual(boundary.base, engine.Version(2, 0, 0))


class TestFirstRelease(unittest.TestCase):
    def test_first_ignores_bumps(self):
        plan = engine.finalize_release(engine.Boundary("first", (), None), [commit("a", "feat!: x", "")], None, [])
        self.assertEqual(plan.mode, "first")
        self.assertEqual(plan.version, engine.Version(1, 0, 0))
        self.assertEqual(plan.eligible, (commit("a", "feat!: x", ""),))

    def test_first_prerelease_channel(self):
        for channel, expected in (("alpha", engine.Version(1, 0, 0, "alpha", 1)), ("beta", engine.Version(1, 0, 0, "beta", 1))):
            with self.subTest(channel=channel):
                plan = engine.finalize_release(engine.Boundary("first", (), None), [commit("a", "feat: x", "")], channel, [])
                self.assertEqual(plan.version, expected)

    def test_first_without_eligible_commits(self):
        plan = engine.finalize_release(engine.Boundary("first", (), None), [commit("a", "docs: x", "")], None, [])
        self.assertEqual(plan.mode, "none")
        self.assertIsNone(plan.version)

    def test_publish_first_stable(self):
        runner = FakeGitRunner([commit("h", "feat: initial", "")], [])
        github = make_github(FakeGitHubApi().transport)
        outputs = engine.publish(OWNER_REPO, "main", "h", git=engine.GitClient(runner), github=github)
        self.assertTrue(outputs.released)
        self.assertFalse(outputs.idempotent)
        self.assertEqual(outputs.version, "1.0.0")
        self.assertEqual(outputs.tag, "v1.0.0")
        self.assertEqual(outputs.reason, "release_created")

    def test_publish_first_prerelease(self):
        runner = FakeGitRunner([commit("h", "feat: initial", "")], [])
        api = FakeGitHubApi()
        github = make_github(api.transport)
        outputs = engine.publish(OWNER_REPO, "alpha", "h", git=engine.GitClient(runner), github=github)
        self.assertTrue(outputs.released)
        self.assertEqual(outputs.version, "1.0.0-alpha.1")
        self.assertEqual(outputs.tag, "v1.0.0-alpha.1")
        self.assertEqual(outputs.reason, "release_created")
        self.assertTrue(api.release_posts()[0]["prerelease"])

    def test_publish_no_eligible_commits(self):
        runner = FakeGitRunner([commit("h", "docs: nothing to release", "")], [])
        api = FakeGitHubApi()
        github = make_github(api.transport)
        outputs = engine.publish(OWNER_REPO, "main", "h", git=engine.GitClient(runner), github=github)
        self.assertEqual(outputs.reason, "no_eligible_commits")
        self.assertFalse(outputs.released)
        self.assertEqual(api.calls, [])


class TestStableBoundaryPlanning(unittest.TestCase):
    def test_stable_minor_bump(self):
        tags = [tag_ref("v1.0.0", "c1")]
        boundary = engine.select_boundary(tags)
        plan = engine.finalize_release(boundary, [commit("h", "feat: x", "")], None, tags)
        self.assertEqual(plan.mode, "stable")
        self.assertEqual(plan.version, engine.Version(1, 1, 0))

    def test_stable_patch_bump(self):
        tags = [tag_ref("v1.0.0", "c1")]
        boundary = engine.select_boundary(tags)
        plan = engine.finalize_release(boundary, [commit("h", "fix: x", "")], None, tags)
        self.assertEqual(plan.version, engine.Version(1, 0, 1))

    def test_stable_major_bump(self):
        tags = [tag_ref("v1.0.0", "c1")]
        boundary = engine.select_boundary(tags)
        plan = engine.finalize_release(boundary, [commit("h", "feat!: x", "")], None, tags)
        self.assertEqual(plan.version, engine.Version(2, 0, 0))

    def test_stable_boundary_opens_prerelease_line(self):
        tags = [tag_ref("v1.0.0", "c1")]
        boundary = engine.select_boundary(tags)
        plan = engine.finalize_release(boundary, [commit("h", "feat: x", "")], "alpha", tags)
        self.assertEqual(plan.version, engine.Version(1, 1, 0, "alpha", 1))

    def test_stable_no_eligible(self):
        tags = [tag_ref("v1.0.0", "c1")]
        boundary = engine.select_boundary(tags)
        plan = engine.finalize_release(boundary, [commit("h", "docs: x", "")], None, tags)
        self.assertIsNone(plan.version)


class TestPrereleaseCounter(unittest.TestCase):
    def test_next_prerelease_advances_own_channel(self):
        tags = [tag_ref("v1.2.3-alpha.2", "c1")]
        self.assertEqual(engine.next_prerelease(engine.Version(1, 2, 3), "alpha", tags), engine.Version(1, 2, 3, "alpha", 3))

    def test_next_prerelease_starts_at_one(self):
        self.assertEqual(engine.next_prerelease(engine.Version(1, 2, 3), "alpha", []), engine.Version(1, 2, 3, "alpha", 1))

    def test_next_prerelease_ignores_other_channel_counters(self):
        tags = [tag_ref("v1.2.3-alpha.9", "c1"), tag_ref("v1.2.3-beta.4", "c2")]
        self.assertEqual(engine.next_prerelease(engine.Version(1, 2, 3), "beta", tags), engine.Version(1, 2, 3, "beta", 5))

    def test_inflight_advances_counter(self):
        tags = [tag_ref("v1.2.3-alpha.2", "c1")]
        boundary = engine.select_boundary(tags)
        plan = engine.finalize_release(boundary, [commit("h", "fix: x", "")], "alpha", tags)
        self.assertEqual(plan.mode, "inflight")
        self.assertEqual(plan.version, engine.Version(1, 2, 3, "alpha", 3))

    def test_inflight_major_opens_new_line(self):
        tags = [tag_ref("v1.2.3-alpha.2", "c1")]
        boundary = engine.select_boundary(tags)
        plan = engine.finalize_release(boundary, [commit("h", "feat!: x", "")], "alpha", tags)
        self.assertEqual(plan.version, engine.Version(2, 0, 0, "alpha", 1))

    def test_inflight_prerelease_without_eligible_is_none(self):
        tags = [tag_ref("v1.2.3-alpha.2", "c1")]
        boundary = engine.select_boundary(tags)
        plan = engine.finalize_release(boundary, [commit("h", "docs: x", "")], "alpha", tags)
        self.assertIsNone(plan.version)

    def test_publish_prerelease_counter(self):
        c1, h = commit("c1", "feat: initial", ""), commit("h2", "fix: bug", "")
        tags = [tag_ref("v1.2.3-alpha.2", "c1")]
        runner = FakeGitRunner([h, c1], tags)
        api = FakeGitHubApi()
        github = make_github(api.transport)
        outputs = engine.publish(OWNER_REPO, "alpha", "h2", git=engine.GitClient(runner), github=github)
        self.assertTrue(outputs.released)
        self.assertEqual(outputs.version, "1.2.3-alpha.3")
        self.assertEqual(outputs.tag, "v1.2.3-alpha.3")
        self.assertEqual(outputs.reason, "release_created")


class TestStablePromotion(unittest.TestCase):
    def test_inflight_promotes_to_stable(self):
        c1, h = commit("c1", "feat: shipped", ""), commit("h2", "fix: patch", "")
        tags = [tag_ref("v1.0.0-alpha.2", "c1")]
        runner = FakeGitRunner([h, c1], tags)
        api = FakeGitHubApi()
        github = make_github(api.transport)
        outputs = engine.publish(OWNER_REPO, "main", "h2", git=engine.GitClient(runner), github=github)
        self.assertTrue(outputs.released)
        self.assertEqual(outputs.version, "1.0.0")
        self.assertEqual(outputs.tag, "v1.0.0")
        self.assertEqual(outputs.reason, "promotion_release_created")
        self.assertFalse(api.release_posts()[0]["prerelease"])

    def test_inflight_promotion_with_major_bump(self):
        c1, h = commit("c1", "feat: shipped", ""), commit("h2", "feat!: breaking", "")
        tags = [tag_ref("v1.0.0-alpha.2", "c1")]
        runner = FakeGitRunner([h, c1], tags)
        github = make_github(FakeGitHubApi().transport)
        outputs = engine.publish(OWNER_REPO, "main", "h2", git=engine.GitClient(runner), github=github)
        self.assertEqual(outputs.tag, "v2.0.0")
        self.assertEqual(outputs.reason, "promotion_release_created")

    def test_inflight_on_main_promotes_without_eligible_commits(self):
        """Actual engine behavior: on main the stable line is claimed even when
        the commits since the prerelease tag are all ignored types."""
        c1, h = commit("c1", "feat: shipped", ""), commit("h2", "docs: only docs since prerelease", "")
        tags = [tag_ref("v1.0.0-alpha.2", "c1")]
        runner = FakeGitRunner([h, c1], tags)
        github = make_github(FakeGitHubApi().transport)
        outputs = engine.publish(OWNER_REPO, "main", "h2", git=engine.GitClient(runner), github=github)
        self.assertTrue(outputs.released)
        self.assertEqual(outputs.tag, "v1.0.0")
        self.assertEqual(outputs.reason, "promotion_release_created")

    def test_prerelease_head_tag_on_main_is_not_replayed(self):
        """A prerelease tag at the head does not match main's stable channel, so
        the engine falls through to the promotion path."""
        h = commit("h", "fix: x", "")
        tags = [tag_ref("v1.0.0-alpha.1", "h")]
        runner = FakeGitRunner([h], tags)
        api = FakeGitHubApi()
        github = make_github(api.transport)
        outputs = engine.publish(OWNER_REPO, "main", "h", git=engine.GitClient(runner), github=github)
        self.assertEqual(outputs.tag, "v1.0.0")
        self.assertEqual(outputs.reason, "promotion_release_created")
        self.assertTrue(api.calls)


class TestCollisionAdvancement(unittest.TestCase):
    def test_stable_collision_advances_patch(self):
        h = commit("h", "feat: first", "")
        api = FakeGitHubApi(refs={"v1.0.0": "other"})
        github = make_github(api.transport)
        outputs = engine.publish(OWNER_REPO, "main", "h", git=engine.GitClient(FakeGitRunner([h], [])), github=github)
        self.assertTrue(outputs.released)
        self.assertEqual(outputs.version, "1.0.1")
        self.assertEqual(outputs.tag, "v1.0.1")
        self.assertEqual(outputs.reason, "release_created")
        ref_calls = [payload for method, path, payload in api.calls if method == "POST" and path.endswith("/git/refs")]
        self.assertEqual([payload["ref"] for payload in ref_calls], ["refs/tags/v1.0.0", "refs/tags/v1.0.1"])

    def test_prerelease_collision_advances_counter(self):
        c1, h = commit("c1", "feat: initial", ""), commit("h2", "fix: bug", "")
        tags = [tag_ref("v1.0.0-alpha.1", "c1")]
        api = FakeGitHubApi(refs={"v1.0.0-alpha.2": "other"})
        github = make_github(api.transport)
        outputs = engine.publish(OWNER_REPO, "alpha", "h2", git=engine.GitClient(FakeGitRunner([h, c1], tags)), github=github)
        self.assertEqual(outputs.tag, "v1.0.0-alpha.3")
        self.assertEqual(outputs.version, "1.0.0-alpha.3")

    def test_stable_boundary_collision(self):
        c1, h = commit("c1", "feat: v1", ""), commit("h2", "feat: v2", "")
        tags = [tag_ref("v1.0.0", "c1")]
        api = FakeGitHubApi(refs={"v1.1.0": "other"})
        github = make_github(api.transport)
        outputs = engine.publish(OWNER_REPO, "main", "h2", git=engine.GitClient(FakeGitRunner([h, c1], tags)), github=github)
        self.assertEqual(outputs.tag, "v1.1.1")
        self.assertEqual(outputs.reason, "release_created")

    def test_collision_notes_reflect_final_claimed_version(self):
        h = commit("h", "feat: first", "")
        api = FakeGitHubApi(refs={"v1.0.0": "other"})
        github = make_github(api.transport)
        outputs = engine.publish(OWNER_REPO, "main", "h", git=engine.GitClient(FakeGitRunner([h], [])), github=github)
        self.assertEqual(outputs.tag, "v1.0.1")
        body = api.release_posts()[0]["body"]
        self.assertIn("Release 1.0.1", body)
        self.assertNotIn("Release 1.0.0", body)

    def test_collision_prerelease_notes_reflect_final_counter(self):
        c1, h = commit("c1", "feat: initial", ""), commit("h2", "fix: bug", "")
        tags = [tag_ref("v1.0.0-alpha.1", "c1")]
        api = FakeGitHubApi(refs={"v1.0.0-alpha.2": "other"})
        github = make_github(api.transport)
        outputs = engine.publish(OWNER_REPO, "alpha", "h2", git=engine.GitClient(FakeGitRunner([h, c1], tags)), github=github)
        self.assertEqual(outputs.tag, "v1.0.0-alpha.3")
        body = api.release_posts()[0]["body"]
        self.assertIn("Release 1.0.0-alpha.3", body)
        self.assertNotIn("Release 1.0.0-alpha.2", body)

    def test_exhaustion_raises_fatal(self):
        h = commit("h", "feat: first", "")
        refs = {f"v1.0.{i}": "other" for i in range(engine.MAX_CLAIM_ATTEMPTS)}
        github = make_github(FakeGitHubApi(refs=refs).transport)
        with self.assertRaisesRegex(engine.FatalError, "exhausted 50 tag claim attempts starting at v1\\.0\\.0"):
            engine.publish(OWNER_REPO, "main", "h", git=engine.GitClient(FakeGitRunner([h], [])), github=github)


class TestSameShaReplay(unittest.TestCase):
    def test_claim_into_existing_ref_at_head_is_idempotent(self):
        h = commit("h", "feat: first", "")
        api = FakeGitHubApi(refs={"v1.0.0": "h"}, releases={"v1.0.0": {"html_url": "https://api.github.com/releases/1"}})
        github = make_github(api.transport)
        outputs = engine.publish(OWNER_REPO, "main", "h", git=engine.GitClient(FakeGitRunner([h], [])), github=github)
        self.assertFalse(outputs.released)
        self.assertTrue(outputs.idempotent)
        self.assertEqual(outputs.tag, "v1.0.0")
        self.assertEqual(outputs.reason, "already_released")
        self.assertEqual(outputs.release_url, "https://api.github.com/releases/1")

    def test_claim_into_existing_ref_at_head_recovers_release(self):
        h = commit("h", "feat: first", "")
        api = FakeGitHubApi(refs={"v1.0.0": "h"})
        github = make_github(api.transport)
        outputs = engine.publish(OWNER_REPO, "main", "h", git=engine.GitClient(FakeGitRunner([h], [])), github=github)
        self.assertTrue(outputs.released)
        self.assertFalse(outputs.idempotent)
        self.assertEqual(outputs.tag, "v1.0.0")
        self.assertEqual(outputs.reason, "tag_only_recovery")

    def test_head_tag_replay_already_released(self):
        h = commit("h", "feat: shipped", "")
        tags = [tag_ref("v1.0.0", "h")]
        api = FakeGitHubApi(releases={"v1.0.0": {"html_url": "https://api.github.com/releases/7"}})
        github = make_github(api.transport)
        outputs = engine.publish(OWNER_REPO, "main", "h", git=engine.GitClient(FakeGitRunner([h], tags)), github=github)
        self.assertFalse(outputs.released)
        self.assertTrue(outputs.idempotent)
        self.assertEqual(outputs.version, "1.0.0")
        self.assertEqual(outputs.tag, "v1.0.0")
        self.assertEqual(outputs.reason, "already_released")
        self.assertEqual(outputs.release_url, "https://api.github.com/releases/7")

    def test_head_tag_replay_recovers_tag_only(self):
        h = commit("h", "feat: shipped", "")
        tags = [tag_ref("v1.0.0", "h")]
        api = FakeGitHubApi(refs={"v1.0.0": "h"})
        github = make_github(api.transport)
        outputs = engine.publish(OWNER_REPO, "main", "h", git=engine.GitClient(FakeGitRunner([h], tags)), github=github)
        self.assertTrue(outputs.released)
        self.assertEqual(outputs.reason, "tag_only_recovery")
        self.assertEqual(outputs.tag, "v1.0.0")
        self.assertIn("Release 1.0.0", api.release_posts()[0]["body"])

    def test_head_tag_replay_prerelease_channel(self):
        h = commit("h", "feat: shipped", "")
        tags = [tag_ref("v1.0.0-alpha.1", "h")]
        api = FakeGitHubApi(refs={"v1.0.0-alpha.1": "h"})
        github = make_github(api.transport)
        outputs = engine.publish(OWNER_REPO, "alpha", "h", git=engine.GitClient(FakeGitRunner([h], tags)), github=github)
        self.assertTrue(outputs.released)
        self.assertEqual(outputs.tag, "v1.0.0-alpha.1")
        self.assertEqual(outputs.reason, "tag_only_recovery")
        self.assertTrue(api.release_posts()[0]["prerelease"])

    def test_second_publish_is_idempotent(self):
        h = commit("h", "feat: shipped", "")
        tags = [tag_ref("v1.0.0", "h")]
        api = FakeGitHubApi(refs={"v1.0.0": "h"})
        runner = FakeGitRunner([h], tags)
        github = make_github(api.transport)
        first = engine.publish(OWNER_REPO, "main", "h", git=engine.GitClient(runner), github=github)
        second = engine.publish(OWNER_REPO, "main", "h", git=engine.GitClient(runner), github=github)
        self.assertEqual(first.reason, "tag_only_recovery")
        self.assertEqual(second.reason, "already_released")
        self.assertTrue(second.idempotent)

    def test_head_tag_recovery_remote_ref_mismatch_advances(self):
        h = commit("h", "feat: shipped", "")
        tags = [tag_ref("v1.0.0", "h")]
        api = FakeGitHubApi(refs={"v1.0.0": "other"})
        github = make_github(api.transport)
        outputs = engine.publish(OWNER_REPO, "main", "h", git=engine.GitClient(FakeGitRunner([h], tags)), github=github)
        self.assertTrue(outputs.released)
        self.assertEqual(outputs.tag, "v1.0.1")
        self.assertEqual(outputs.version, "1.0.1")
        self.assertEqual(outputs.reason, "release_created")
        self.assertIn("Release 1.0.1", api.release_posts()[0]["body"])

    def test_head_tag_recovery_prerelease_remote_ref_mismatch_advances_counter(self):
        h = commit("h", "feat: shipped", "")
        tags = [tag_ref("v1.0.0-alpha.2", "h")]
        api = FakeGitHubApi(refs={"v1.0.0-alpha.2": "other"})
        github = make_github(api.transport)
        outputs = engine.publish(OWNER_REPO, "alpha", "h", git=engine.GitClient(FakeGitRunner([h], tags)), github=github)
        self.assertEqual(outputs.tag, "v1.0.0-alpha.3")
        self.assertEqual(outputs.reason, "release_created")

    def test_head_tag_recovery_missing_remote_ref_claims_fresh(self):
        h = commit("h", "feat: shipped", "")
        tags = [tag_ref("v1.0.0", "h")]
        api = FakeGitHubApi()
        github = make_github(api.transport)
        outputs = engine.publish(OWNER_REPO, "main", "h", git=engine.GitClient(FakeGitRunner([h], tags)), github=github)
        self.assertTrue(outputs.released)
        self.assertEqual(outputs.tag, "v1.0.0")
        self.assertEqual(outputs.reason, "release_created")
        self.assertIn("Release 1.0.0", api.release_posts()[0]["body"])

    def test_head_tag_recovery_ref_moved_mid_flight_advances(self):
        h = commit("h", "feat: shipped", "")
        tags = [tag_ref("v1.0.0", "h")]
        api = FakeGitHubApi(refs={"v1.0.0": "h"})

        class MovingRefTransport:
            def __init__(self):
                self.raced = False

            def __call__(self, request):
                method = request.get_method()
                path = urllib.parse.urlparse(request.full_url).path
                if method == "POST" and path.endswith("/releases") and not self.raced:
                    self.raced = True
                    api.refs["v1.0.0"] = "other"
                    return 422, b'{"message": "Reference already exists"}'
                return api.transport(request)

        github = make_github(MovingRefTransport())
        outputs = engine.publish(OWNER_REPO, "main", "h", git=engine.GitClient(FakeGitRunner([h], tags)), github=github)
        self.assertTrue(outputs.released)
        self.assertEqual(outputs.tag, "v1.0.1")
        self.assertEqual(outputs.reason, "release_created")


class TestConcurrentReleaseCreation(unittest.TestCase):
    def test_create_release_race_is_idempotent(self):
        h = commit("h", "feat: first", "")
        api = FakeGitHubApi()
        github = make_github(RacingReleaseTransport(api))
        outputs = engine.publish(OWNER_REPO, "main", "h", git=engine.GitClient(FakeGitRunner([h], [])), github=github)
        self.assertFalse(outputs.released)
        self.assertTrue(outputs.idempotent)
        self.assertEqual(outputs.tag, "v1.0.0")
        self.assertEqual(outputs.reason, "already_released")
        self.assertEqual(outputs.release_url, f"{API_BASE}/releases/tag/v1.0.0")

    def test_create_release_race_in_recovery_is_idempotent(self):
        h = commit("h", "feat: shipped", "")
        tags = [tag_ref("v1.0.0", "h")]
        api = FakeGitHubApi(refs={"v1.0.0": "h"})
        github = make_github(RacingReleaseTransport(api))
        outputs = engine.publish(OWNER_REPO, "main", "h", git=engine.GitClient(FakeGitRunner([h], tags)), github=github)
        self.assertFalse(outputs.released)
        self.assertTrue(outputs.idempotent)
        self.assertEqual(outputs.tag, "v1.0.0")
        self.assertEqual(outputs.reason, "already_released")

    def test_create_release_race_without_readable_release_recovers_not_fatal(self):
        h = commit("h", "feat: first", "")
        api = FakeGitHubApi()
        github = make_github(RacingReleaseTransport(api, insert=False))
        outputs = engine.publish(OWNER_REPO, "main", "h", git=engine.GitClient(FakeGitRunner([h], [])), github=github)
        self.assertTrue(outputs.released)
        self.assertTrue(outputs.idempotent)
        self.assertEqual(outputs.tag, "v1.0.0")
        self.assertEqual(outputs.reason, "concurrent_release_recovered")


class TestCumulativeReleaseSequencing(unittest.TestCase):
    """Cumulative sequencing pins the target core to the highest eligible bump
    since the last stable tag; the open prerelease core only continues when it
    already matches that core."""

    def _stable_then_prerelease_history(self):
        c0 = commit("c0", "feat: first stable release", "")
        c1 = commit("c1", "fix: bug", "")
        h = commit("h", "feat: new capability", "")
        tags = [tag_ref("v1.0.0", "c0"), tag_ref("v1.0.1-alpha.1", "c1")]
        return [h, c1, c0], tags

    def test_alpha_plans_new_line_from_stable_bump(self):
        history, tags = self._stable_then_prerelease_history()
        runner = FakeGitRunner(history, tags)
        api = FakeGitHubApi()
        github = make_github(api.transport)
        outputs = engine.publish(OWNER_REPO, "alpha", "h", git=engine.GitClient(runner), github=github)
        self.assertTrue(outputs.released)
        self.assertEqual(outputs.version, "1.1.0-alpha.1")
        self.assertEqual(outputs.tag, "v1.1.0-alpha.1")
        self.assertEqual(outputs.reason, "release_created")

    def test_main_promotes_cumulative_core(self):
        history, tags = self._stable_then_prerelease_history()
        runner = FakeGitRunner(history, tags)
        api = FakeGitHubApi()
        github = make_github(api.transport)
        outputs = engine.publish(OWNER_REPO, "main", "h", git=engine.GitClient(runner), github=github)
        self.assertTrue(outputs.released)
        self.assertEqual(outputs.version, "1.1.0")
        self.assertEqual(outputs.tag, "v1.1.0")
        self.assertEqual(outputs.reason, "promotion_release_created")
        self.assertFalse(api.release_posts()[0]["prerelease"])

    def test_alpha_retains_counter_when_cumulative_core_unchanged(self):
        c0 = commit("c0", "feat: first stable release", "")
        c1 = commit("c1", "feat: new capability", "")
        h = commit("h", "fix: bug", "")
        tags = [tag_ref("v1.0.0", "c0"), tag_ref("v1.1.0-alpha.1", "c1")]
        runner = FakeGitRunner([h, c1, c0], tags)
        api = FakeGitHubApi()
        github = make_github(api.transport)
        outputs = engine.publish(OWNER_REPO, "alpha", "h", git=engine.GitClient(runner), github=github)
        self.assertTrue(outputs.released)
        self.assertEqual(outputs.version, "1.1.0-alpha.2")
        self.assertEqual(outputs.tag, "v1.1.0-alpha.2")

    def test_alpha_to_beta_sequence_starts_beta_train_from_stable_history(self):
        c0 = commit("c0", "feat: first stable release", "")
        h = commit("h", "feat: new capability", "")
        tags = [tag_ref("v1.0.0", "c0")]
        runner = FakeGitRunner([h, c0], tags)
        api = FakeGitHubApi()
        github = make_github(api.transport)

        alpha = engine.publish(OWNER_REPO, "alpha", "h", git=engine.GitClient(runner), github=github)
        self.assertTrue(alpha.released)
        self.assertEqual(alpha.tag, "v1.1.0-alpha.1")
        runner.tags.append(tag_ref(alpha.tag, "h"))

        beta = engine.publish(OWNER_REPO, "beta", "h", git=engine.GitClient(runner), github=github)
        self.assertTrue(beta.released)
        self.assertEqual(beta.version, "1.1.0-beta.1")
        self.assertEqual(beta.tag, "v1.1.0-beta.1")
        self.assertEqual(beta.reason, "release_created")


class TestAlreadyExistsClassification(unittest.TestCase):
    """Only recognized GitHub tag-conflict evidence counts as a safe collision;
    every unrelated 422 with already_exists wording stays a validation error."""

    RELEASE_CONFLICT = (
        b'{"message": "Validation Failed", "errors": [{"resource": "Release",'
        b' "field": "tag_name", "code": "already_exists"}]}'
    )
    REF_CONFLICT = b'{"message": "Reference already exists"}'

    def test_release_tag_name_conflict_is_collision(self):
        self.assertTrue(engine._is_already_exists_response(422, self.RELEASE_CONFLICT))
        self.assertIsInstance(
            engine._api_error("POST", "/repos/owner/repo/releases", 422, self.RELEASE_CONFLICT),
            engine.RefAlreadyExists,
        )

    def test_documented_ref_conflict_message_is_collision(self):
        self.assertTrue(engine._is_already_exists_response(422, self.REF_CONFLICT))
        self.assertIsInstance(
            engine._api_error("POST", "/repos/owner/repo/git/refs", 422, self.REF_CONFLICT),
            engine.RefAlreadyExists,
        )

    def test_other_resource_or_field_conflicts_are_not_collisions(self):
        payloads = [
            b'{"message": "Validation Failed", "errors": [{"resource": "Repository", "field": "name", "code": "already_exists"}]}',
            b'{"message": "Validation Failed", "errors": [{"resource": "Release", "field": "target_commitish", "code": "already_exists"}]}',
            b'{"message": "Validation Failed", "errors": [{"resource": "Issue", "field": "title", "code": "already_exists"}]}',
        ]
        for payload in payloads:
            with self.subTest(payload=payload):
                self.assertFalse(engine._is_already_exists_response(422, payload))
                self.assertIsInstance(
                    engine._api_error("POST", "/repos/owner/repo/releases", 422, payload),
                    engine.ValidationError,
                )

    def test_message_mentioning_already_exists_is_not_a_collision(self):
        payloads = [
            b'{"message": "already exists"}',
            b'{"message": "This resource already exists and cannot be replaced."}',
            b'{"message": "Validation Failed", "errors": [{"message": "tag already exists"}]}',
        ]
        for payload in payloads:
            with self.subTest(payload=payload):
                self.assertFalse(engine._is_already_exists_response(422, payload))
                self.assertIsInstance(
                    engine._api_error("POST", "/repos/owner/repo/releases", 422, payload),
                    engine.ValidationError,
                )

    def test_unrelated_422_on_release_creation_is_fatal(self):
        h = commit("h", "feat: first", "")
        api = FakeGitHubApi()

        class UnrelatedValidationTransport:
            def __init__(self):
                self.raced = False

            def __call__(self, request):
                method = request.get_method()
                path = urllib.parse.urlparse(request.full_url).path
                if method == "POST" and path.endswith("/releases") and not self.raced:
                    self.raced = True
                    return 422, (
                        b'{"message": "Validation Failed", "errors": [{"resource": "Milestone",'
                        b' "field": "title", "code": "already_exists"}]}'
                    )
                return api.transport(request)

        github = make_github(UnrelatedValidationTransport())
        with self.assertRaises(engine.ValidationError):
            engine.publish(OWNER_REPO, "main", "h", git=engine.GitClient(FakeGitRunner([h], [])), github=github)


class TestErrorClassification(unittest.TestCase):
    def _publish(self, transport):
        h = commit("h", "feat: x", "")
        return engine.publish(OWNER_REPO, "main", "h", git=engine.GitClient(FakeGitRunner([h], [])), github=make_github(transport))

    def test_auth_error_is_fatal_not_collision(self):
        with self.assertRaises(engine.AuthorizationError):
            self._publish(lambda request: (401, b""))

    def test_forbidden_error_is_fatal_not_collision(self):
        with self.assertRaises(engine.AuthorizationError):
            self._publish(lambda request: (403, b""))

    def test_validation_error_is_fatal_not_collision(self):
        with self.assertRaises(engine.ValidationError):
            self._publish(lambda request: (422, b'{"message": "Validation Failed"}'))

    def test_network_error_is_fatal_not_collision(self):
        def transport(request):
            raise engine.NetworkError("boom")

        with self.assertRaises(engine.NetworkError):
            self._publish(transport)

    def test_authorization_error_does_not_leak_token(self):
        token = "sekrit-release-token"
        h = commit("h", "feat: x", "")
        github = engine.GitHubClient(token, OWNER_REPO, transport=lambda request: (401, b""))
        with self.assertRaises(engine.AuthorizationError) as ctx:
            engine.publish(OWNER_REPO, "main", "h", git=engine.GitClient(FakeGitRunner([h], [])), github=github)
        self.assertNotIn(token, str(ctx.exception))


class TestReleaseNotesAndOutputs(unittest.TestCase):
    def test_notes_with_commits(self):
        notes = engine.build_release_notes(
            engine.Version(1, 2, 3), (commit("abcdef0123456789", "feat: add thing", ""),)
        )
        self.assertEqual(notes, "Release 1.2.3\n\n## Commits\n\n- `abcdef0` feat: add thing")

    def test_notes_without_commits(self):
        self.assertEqual(engine.build_release_notes(engine.Version(1, 2, 3), ()), "Release 1.2.3")

    def test_write_outputs_appends(self):
        with tempfile.TemporaryDirectory() as tmp:
            path = os.path.join(tmp, "outputs.txt")
            engine.write_outputs(path, engine.no_release_outputs("unsupported_branch"))
            engine.write_outputs(
                path,
                engine.PublishOutputs(True, False, "1.0.0", "v1.0.0", "https://api.github.com/releases/1", "release_created"),
            )
            self.assertEqual(
                Path(path).read_text(encoding="utf-8"),
                "released=false\nidempotent=false\nversion=\ntag=\nrelease_url=\nreason=unsupported_branch\n"
                "released=true\nidempotent=false\nversion=1.0.0\ntag=v1.0.0\n"
                "release_url=https://api.github.com/releases/1\nreason=release_created\n",
            )


class TestGitClient(unittest.TestCase):
    def test_reachable_tags_peels_annotated_and_lightweight(self):
        raw = "v1.0.0\tAAA111\tTAGOBJAAAA\nv1.0.1\t\tBBB222\nnot-a-version\t\tCCC333\nbroken-line\n"

        def runner(args):
            return raw if args[0] == "for-each-ref" else ""

        tags = engine.GitClient(runner).reachable_tags("HEAD")
        self.assertEqual(len(tags), 3)
        self.assertEqual(tags[0].name, "v1.0.0")
        self.assertEqual(tags[0].commit, "AAA111")
        self.assertEqual(tags[0].version, engine.Version(1, 0, 0))
        self.assertEqual(tags[1].commit, "BBB222")
        self.assertIsNone(tags[2].version)

    def test_head_commit_parses_log_format(self):
        runner = FakeGitRunner([commit("abc123", "feat: x", "BREAKING CHANGE: y")], [])
        head = engine.GitClient(runner).head_commit("abc123")
        self.assertEqual(head, engine.Commit("abc123", "feat: x", "BREAKING CHANGE: y"))

    def test_head_commit_unknown_sha_raises(self):
        git = engine.GitClient(FakeGitRunner([commit("h", "feat: x", "")], []))
        with self.assertRaises(engine.GitError):
            git.head_commit("deadbeef")

    def test_commits_since_passes_stops_to_git(self):
        runner = FakeGitRunner([commit("h2", "fix: x", ""), commit("c1", "feat: y", "")], [])
        git = engine.GitClient(runner)
        commits = git.commits_since("h2", ["c1"])
        self.assertEqual([c.sha for c in commits], ["h2"])
        self.assertEqual(runner.calls[0][:2], ["log", f"--format={engine.GIT_LOG_FORMAT}"])
        self.assertEqual(runner.calls[0][2:], ["h2", "--not", "c1"])

    def test_commits_since_without_stops_returns_all(self):
        runner = FakeGitRunner([commit("h2", "fix: x", ""), commit("c1", "feat: y", "")], [])
        commits = engine.GitClient(runner).commits_since("h2", [])
        self.assertEqual([c.sha for c in commits], ["h2", "c1"])

    def test_git_execution_error_is_git_error(self):
        with mock.patch("subprocess.run", side_effect=OSError("no git")):
            with self.assertRaises(engine.GitError):
                engine._run_git(["log"])

    def test_git_nonzero_exit_is_git_error(self):
        failed = mock.Mock(returncode=1, stdout="", stderr="fatal: not a git repository\n")
        with mock.patch("subprocess.run", return_value=failed):
            with self.assertRaisesRegex(engine.GitError, "fatal: not a git repository"):
                engine._run_git(["log"])


class TestGitHubClient(unittest.TestCase):
    def test_invalid_repository_rejected(self):
        for bad in ("not-a-repo", "owner", "", "owner/repo/extra", "own er/repo"):
            with self.subTest(repository=bad):
                with self.assertRaises(engine.InputError):
                    engine.GitHubClient("token", bad, transport=FakeGitHubApi().transport)

    def test_get_release_missing_returns_none(self):
        github = make_github(FakeGitHubApi().transport)
        self.assertIsNone(github.get_release("v9.9.9"))

    def test_get_release_present(self):
        api = FakeGitHubApi(releases={"v1.0.0": {"tag_name": "v1.0.0", "html_url": "https://api.github.com/releases/1"}})
        github = make_github(api.transport)
        release = github.get_release("v1.0.0")
        self.assertEqual(release["html_url"], "https://api.github.com/releases/1")

    def test_create_ref_and_read_back(self):
        api = FakeGitHubApi()
        github = make_github(api.transport)
        github.create_ref("v1.0.0", "abc")
        self.assertEqual(github.get_ref_commit("v1.0.0"), "abc")

    def test_create_ref_collision_raises(self):
        api = FakeGitHubApi(refs={"v1.0.0": "other"})
        github = make_github(api.transport)
        with self.assertRaises(engine.RefAlreadyExists):
            github.create_ref("v1.0.0", "abc")

    def test_get_ref_commit_dereferences_annotated_tag(self):
        paths = []

        def transport(request):
            path = urllib.parse.urlparse(request.full_url).path
            paths.append(path)
            if path.endswith("/git/ref/tags/v1.0.0"):
                return 200, b'{"object": {"type": "tag", "sha": "TAGOBJ"}}'
            if path.endswith("/git/tags/TAGOBJ"):
                return 200, b'{"object": {"type": "commit", "sha": "REALCOMMIT"}}'
            raise AssertionError(path)

        github = make_github(transport)
        self.assertEqual(github.get_ref_commit("v1.0.0"), "REALCOMMIT")
        self.assertEqual(paths, ["/repos/owner/repo/git/ref/tags/v1.0.0", "/repos/owner/repo/git/tags/TAGOBJ"])

    def test_network_error_propagates(self):
        def transport(request):
            raise engine.NetworkError("boom")

        github = make_github(transport)
        with self.assertRaises(engine.NetworkError):
            github.get_release("v1.0.0")

    def test_api_error_mapping(self):
        cases = [
            (401, b"", engine.AuthorizationError),
            (403, b"", engine.AuthorizationError),
            (404, b"", engine.NotFoundError),
            (422, b'{"message": "Reference already exists"}', engine.RefAlreadyExists),
            (
                422,
                b'{"message": "Validation Failed", "errors": [{"resource": "Release",'
                b' "field": "tag_name", "code": "already_exists"}]}',
                engine.RefAlreadyExists,
            ),
            (422, b'{"message": "Validation Failed"}', engine.ValidationError),
            (500, b"", engine.ApiError),
            (429, b"", engine.ApiError),
            (400, b"", engine.ValidationError),
            (418, b"not json {", engine.ValidationError),
        ]
        for status, raw, expected in cases:
            with self.subTest(status=status):
                self.assertIsInstance(engine._api_error("GET", "/x", status, raw), expected)


class TestPublishEntrypoint(unittest.TestCase):
    def test_unsupported_branch(self):
        git = engine.GitClient(FakeGitRunner([], []))
        github = make_github(FakeGitHubApi().transport)
        outputs = engine.publish(OWNER_REPO, "develop", "h", git=git, github=github)
        self.assertEqual(outputs.reason, "unsupported_branch")
        self.assertFalse(outputs.released)

    def test_invalid_repository_raises_input_error(self):
        git = engine.GitClient(FakeGitRunner([], []))
        github = make_github(FakeGitHubApi().transport)
        with self.assertRaises(engine.InputError):
            engine.publish("bad", "main", "h", git=git, github=github)

    def test_main_missing_token(self):
        with tempfile.TemporaryDirectory() as tmp:
            out = os.path.join(tmp, "outputs.txt")
            stdout, stderr = io.StringIO(), io.StringIO()
            with mock.patch.dict(os.environ, {"RELEASE_TOKEN": ""}):
                with contextlib.redirect_stdout(stdout), contextlib.redirect_stderr(stderr):
                    status = engine.main(
                        ["publish", "--repository", OWNER_REPO, "--branch", "main", "--sha", "abc", "--github-output", out]
                    )
            self.assertEqual(status, 1)
            self.assertIn("released=false", stdout.getvalue())
            content = Path(out).read_text(encoding="utf-8")
            self.assertIn("reason=missing_token", content)

    def test_main_write_failure_returns_1(self):
        stdout, stderr = io.StringIO(), io.StringIO()
        with mock.patch.dict(os.environ, {"RELEASE_TOKEN": ""}):
            with mock.patch("builtins.open", side_effect=OSError("disk full")):
                with contextlib.redirect_stdout(stdout), contextlib.redirect_stderr(stderr):
                    status = engine.main(
                        ["publish", "--repository", OWNER_REPO, "--branch", "main", "--sha", "abc", "--github-output", "/nonexistent/out.txt"]
                    )
        self.assertEqual(status, 1)
        self.assertIn("able to write outputs", stderr.getvalue())


if __name__ == "__main__":
    unittest.main()