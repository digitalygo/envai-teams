#!/usr/bin/env python3
"""Standalone collision-safe release engine for the envai release trains.

The engine runs after a push to one of the release branches (alpha, beta,
main), plans the next semantic version from the reachable conventional
commits, claims the release tag atomically through the GitHub git refs API
and creates the matching GitHub release.

Usage:

    RELEASE_TOKEN=... python3 publish-release.py publish \
        --repository owner/name --branch main --sha <commit> \
        --github-output "$GITHUB_OUTPUT"

Outputs written to the github output file: released, idempotent, version,
tag, release_url, reason.

Versioning model:

- Only alpha, beta and main release. main produces stable vX.Y.Z tags while
  alpha and beta produce vX.Y.Z-alpha.N and vX.Y.Z-beta.N tags with N >= 1.
- The first release on a repository starts at 1.0.0, or 1.0.0-channel.1 for
  a prerelease channel, regardless of the commit bumps found.
- The next version is derived from the highest canonical tag reachable from
  the head commit. A stable top tag bumps forward from that tag. A
  prerelease top tag computes the target core from the highest eligible bump
  since the last stable tag; an unchanged core advances the prerelease
  counter, a changed core opens a new line with a fresh counter, and on main
  the line is promoted to a stable release. Without any stable tag on the
  branch history the prerelease line itself defines the target core.
- The tag is claimed by creating the git ref server side. When the ref
  already exists at the head commit the run is idempotent, when it exists
  elsewhere the stable patch or the matching prerelease counter advances
  until a free tag is claimed. Tag-only recovery only proceeds when the
  remote ref verifiably points at the requested commit; a mismatch or a
  missing ref falls back to the claim path and advances safely. Concurrent
  release creation is resolved by re-reading the existing release and
  reporting an idempotent result. Authorization, validation and network
  failures remain fatal.
"""

from __future__ import annotations

import argparse
import json
import os
import re
import subprocess
import sys
import urllib.error
import urllib.request
from dataclasses import dataclass
from typing import Any, Callable, Optional

DEFAULT_API_URL = "https://api.github.com"
REQUEST_TIMEOUT_SECONDS = 30
MAX_CLAIM_ATTEMPTS = 50

RELEASE_BRANCH_CHANNELS: dict[str, Optional[str]] = {"alpha": "alpha", "beta": "beta", "main": None}
BUMP_BY_TYPE: dict[str, str] = {
    "feat": "minor",
    "fix": "patch",
    "chore": "patch",
    "refactor": "patch",
    "build": "patch",
}
BREAKING_TYPES = frozenset({"feat", "fix"})
BUMP_RANK = {"patch": 1, "minor": 2, "major": 3}
CHANNEL_RANK = {"alpha": 0, "beta": 1}
SKIP_MARKERS = ("[skip ci]", "[ci skip]", "[no ci]", "[skip actions]", "[actions skip]")

VERSION_RE = re.compile(r"^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-(alpha|beta)\.([1-9][0-9]*))?\Z")
COMMIT_RE = re.compile(r"^(?P<type>[a-z][a-z0-9-]*)(?:\((?P<scope>[^()]*)\))?(?P<bang>!)?:\s(?P<desc>\S.*)$")
BREAKING_FOOTER_RE = re.compile(r"^\s*BREAKING[ -]CHANGE:")
REPOSITORY_RE = re.compile(r"^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$")
GIT_LOG_FORMAT = "%H%x1f%s%x1f%b%x1e"
FIELD_SEPARATOR = "\x1f"
RECORD_SEPARATOR = "\x1e"


class FatalError(Exception):
    """Base class for failures that must fail the workflow step."""


class InputError(FatalError):
    """Invalid invocation input."""


class GitError(FatalError):
    """Local git inspection failed."""


class ApiError(FatalError):
    """GitHub API failure that cannot be recovered by retrying the claim."""


class AuthorizationError(ApiError):
    """The token was rejected or lacks permission."""


class NetworkError(ApiError):
    """The request could not reach the API."""


class ValidationError(ApiError):
    """The API rejected the request payload."""


class NotFoundError(ApiError):
    """The requested resource does not exist."""


class RefAlreadyExists(Exception):
    """The tag ref is already taken; the caller decides how to advance."""


@dataclass(frozen=True)
class Version:
    major: int
    minor: int
    patch: int
    channel: Optional[str] = None
    counter: Optional[int] = None

    @property
    def is_prerelease(self) -> bool:
        return self.channel is not None

    @property
    def core(self) -> "Version":
        return Version(self.major, self.minor, self.patch)

    @property
    def precedence(self) -> tuple[int, int, int, int, int, int]:
        if self.channel is None:
            return (self.major, self.minor, self.patch, 1, 0, 0)
        return (self.major, self.minor, self.patch, 0, CHANNEL_RANK[self.channel], self.counter or 0)

    def with_channel(self, channel: str, counter: int) -> "Version":
        return Version(self.major, self.minor, self.patch, channel, counter)


def parse_version_tag(name: str) -> Optional[Version]:
    match = VERSION_RE.match(name)
    if match is None:
        return None
    counter = int(match.group(5)) if match.group(5) is not None else None
    return Version(int(match.group(1)), int(match.group(2)), int(match.group(3)), match.group(4), counter)


def format_version(version: Version) -> str:
    text = f"{version.major}.{version.minor}.{version.patch}"
    if version.channel is not None:
        text += f"-{version.channel}.{version.counter}"
    return text


def tag_name(version: Version) -> str:
    return f"v{format_version(version)}"


@dataclass(frozen=True)
class Commit:
    sha: str
    subject: str
    body: str


@dataclass(frozen=True)
class TagRef:
    name: str
    commit: str
    version: Optional[Version]


def has_breaking_footer(body: str) -> bool:
    return any(BREAKING_FOOTER_RE.match(line) for line in body.splitlines())


def commit_bump(subject: str, body: str) -> Optional[str]:
    match = COMMIT_RE.match(subject)
    if match is None:
        return None
    bump = BUMP_BY_TYPE.get(match.group("type"))
    if bump is None:
        return None
    is_breaking = match.group("type") in BREAKING_TYPES and (
        match.group("bang") is not None or has_breaking_footer(body)
    )
    return "major" if is_breaking else bump


def is_skip_commit(commit: Commit) -> bool:
    message = f"{commit.subject}\n{commit.body}".casefold()
    return any(marker in message for marker in SKIP_MARKERS)


def commit_is_eligible(commit: Commit) -> bool:
    return not is_skip_commit(commit) and commit_bump(commit.subject, commit.body) is not None


def max_bump(bumps: list[Optional[str]]) -> Optional[str]:
    present = [bump for bump in bumps if bump is not None]
    if not present:
        return None
    return max(present, key=BUMP_RANK.__getitem__)


def apply_bump(version: Version, bump: str) -> Version:
    if bump == "major":
        return Version(version.major + 1, 0, 0)
    if bump == "minor":
        return Version(version.major, version.minor + 1, 0)
    return Version(version.major, version.minor, version.patch + 1)


def next_prerelease(line: Version, channel: str, tags: list[TagRef]) -> Version:
    counters = [
        tag.version.counter
        for tag in tags
        if tag.version is not None and tag.version.channel == channel and tag.version.core == line
    ]
    return line.with_channel(channel, max(counters, default=0) + 1)


@dataclass(frozen=True)
class Boundary:
    mode: str
    stop_shas: tuple[str, ...]
    base: Optional[Version]


def select_boundary(tags: list[TagRef], channel: Optional[str] = None) -> Boundary:
    canonical = [tag for tag in tags if tag.version is not None]
    if channel is not None:
        canonical = [
            tag
            for tag in canonical
            if not tag.version.is_prerelease or tag.version.channel == channel
        ]
    if not canonical:
        return Boundary("first", (), None)
    top = max(canonical, key=lambda tag: tag.version.precedence)
    if top.version.is_prerelease:
        return Boundary("inflight", (top.commit,), top.version.core)
    return Boundary("stable", (top.commit,), top.version)


def _top_stable_tag(tags: list[TagRef]) -> Optional[TagRef]:
    stables = [tag for tag in tags if tag.version is not None and not tag.version.is_prerelease]
    if not stables:
        return None
    return max(stables, key=lambda tag: tag.version.precedence)


@dataclass(frozen=True)
class ReleasePlan:
    mode: str
    version: Optional[Version]
    eligible: tuple[Commit, ...]


def finalize_release(
    boundary: Boundary,
    commits: list[Commit],
    channel: Optional[str],
    tags: list[TagRef],
    *,
    bump_since_stable: Optional[str] = None,
) -> ReleasePlan:
    eligible = tuple(commit for commit in commits if commit_is_eligible(commit))
    bump = max_bump([commit_bump(commit.subject, commit.body) for commit in eligible])
    if boundary.mode == "first":
        if not eligible:
            return ReleasePlan("none", None, ())
        version = Version(1, 0, 0, channel, 1) if channel else Version(1, 0, 0)
        return ReleasePlan("first", version, eligible)
    if boundary.mode == "stable":
        if not eligible:
            return ReleasePlan("none", None, ())
        target = apply_bump(boundary.base, bump)
        version = next_prerelease(target, channel, tags) if channel else target
        return ReleasePlan("stable", version, eligible)
    if channel is not None and not eligible:
        return ReleasePlan("none", None, ())
    stable_tag = _top_stable_tag(tags)
    if stable_tag is None:
        line = apply_bump(boundary.base, "major") if bump == "major" else boundary.base
    else:
        cumulative = bump_since_stable if bump_since_stable is not None else bump
        if cumulative is None:
            line = boundary.base
        else:
            line = max(
                apply_bump(stable_tag.version, cumulative),
                boundary.base,
                key=lambda version: version.precedence,
            )
    version = line if channel is None else next_prerelease(line, channel, tags)
    return ReleasePlan("inflight", version, eligible)


def build_release_notes(version: Version, commits: tuple[Commit, ...]) -> str:
    header = f"Release {format_version(version)}"
    if not commits:
        return header
    bullets = "\n".join(f"- `{commit.sha[:7]}` {commit.subject}" for commit in commits)
    return f"{header}\n\n## Commits\n\n{bullets}"


def _run_git(args: list[str]) -> str:
    try:
        result = subprocess.run(["git", *args], capture_output=True, text=True, check=False)
    except OSError as exc:
        raise GitError(f"git execution failed: {exc}") from exc
    if result.returncode != 0:
        stderr_lines = (result.stderr or "").strip().splitlines()
        detail = stderr_lines[-1] if stderr_lines else f"exit code {result.returncode}"
        raise GitError(f"git {args[0]} failed: {detail}")
    return result.stdout


def _parse_log_output(output: str) -> list[Commit]:
    commits = []
    for block in output.split(RECORD_SEPARATOR):
        fields = block.strip("\n").split(FIELD_SEPARATOR)
        if len(fields) < 3 or not fields[0]:
            continue
        commits.append(Commit(fields[0], fields[1], fields[2].rstrip("\n")))
    return commits


class GitClient:
    def __init__(self, runner: Callable[[list[str]], str] = _run_git) -> None:
        self._runner = runner

    def reachable_tags(self, head_sha: str) -> list[TagRef]:
        output = self._runner(
            ["for-each-ref", f"--merged={head_sha}", "--format=%(refname:short)%09%(*objectname)%09%(objectname)", "refs/tags"]
        )
        tags = []
        for line in output.splitlines():
            parts = line.split("\t")
            if len(parts) != 3:
                continue
            name, peeled, object_name = parts
            commit = peeled or object_name
            if not commit:
                continue
            tags.append(TagRef(name, commit, parse_version_tag(name)))
        return tags

    def head_commit(self, head_sha: str) -> Commit:
        output = self._runner(["log", "-1", f"--format={GIT_LOG_FORMAT}", head_sha])
        commits = _parse_log_output(output)
        if not commits:
            raise GitError(f"commit {head_sha} not found in repository history")
        return commits[0]

    def commits_since(self, head_sha: str, stop_shas: list[str]) -> list[Commit]:
        args = ["log", f"--format={GIT_LOG_FORMAT}", head_sha]
        if stop_shas:
            args += ["--not", *stop_shas]
        return _parse_log_output(self._runner(args))


def _urllib_transport(request: urllib.request.Request) -> tuple[int, bytes]:
    try:
        with urllib.request.urlopen(request, timeout=REQUEST_TIMEOUT_SECONDS) as response:
            return response.status, response.read()
    except urllib.error.HTTPError as exc:
        try:
            body = exc.read()
        except OSError:
            body = b""
        return exc.code, body
    except (urllib.error.URLError, TimeoutError, OSError) as exc:
        reason = getattr(exc, "reason", exc)
        raise NetworkError(f"github request failed: {reason}") from exc


def _is_already_exists_response(status: int, raw: bytes) -> bool:
    if status != 422:
        return False
    try:
        parsed = json.loads(raw) if raw else None
    except ValueError:
        return False
    if not isinstance(parsed, dict):
        return False
    if str(parsed.get("message", "")).strip().lower() == "reference already exists":
        return True
    errors = parsed.get("errors")
    if not isinstance(errors, list):
        return False
    for error in errors:
        if not isinstance(error, dict):
            continue
        if error.get("resource") != "Release" or error.get("field") != "tag_name":
            continue
        if str(error.get("code", "")).lower() != "already_exists":
            continue
        return True
    return False


def _api_error(method: str, path: str, status: int, raw: bytes) -> Exception:
    message = ""
    if raw:
        try:
            message = str((json.loads(raw) or {}).get("message", ""))
        except ValueError:
            message = raw.decode("utf-8", "replace")[:200]
    if _is_already_exists_response(status, raw):
        return RefAlreadyExists(f"already exists on {path}")
    if status in (401, 403):
        return AuthorizationError(f"github {method} {path} rejected with http {status}")
    if status == 404:
        return NotFoundError(f"github {method} {path} not found (http 404)")
    if status >= 500 or status == 429:
        return ApiError(f"github {method} {path} failed with http {status}")
    return ValidationError(f"github {method} {path} rejected (http {status}): {message}")


class GitHubClient:
    def __init__(
        self,
        token: str,
        repository: str,
        api_url: str = DEFAULT_API_URL,
        transport: Callable[[urllib.request.Request], tuple[int, bytes]] = _urllib_transport,
    ) -> None:
        if REPOSITORY_RE.match(repository or "") is None:
            raise InputError(f"repository must be in owner/name form, got {repository!r}")
        self._token = token
        self._repository = repository
        self._base_url = api_url.rstrip("/")
        self._transport = transport

    def _request(self, method: str, path: str, payload: Optional[dict[str, Any]] = None) -> Any:
        body = json.dumps(payload).encode("utf-8") if payload is not None else None
        request = urllib.request.Request(f"{self._base_url}{path}", data=body, method=method)
        request.add_header("Accept", "application/vnd.github+json")
        request.add_header("Authorization", f"Bearer {self._token}")
        request.add_header("X-GitHub-Api-Version", "2022-11-28")
        if body is not None:
            request.add_header("Content-Type", "application/json")
        status, raw = self._transport(request)
        if status >= 400:
            raise _api_error(method, path, status, raw)
        if not raw:
            return None
        try:
            return json.loads(raw)
        except ValueError as exc:
            raise ApiError(f"github {method} {path} returned malformed json") from exc

    def get_release(self, tag: str) -> Optional[dict[str, Any]]:
        try:
            return self._request("GET", f"/repos/{self._repository}/releases/tags/{tag}")
        except NotFoundError:
            return None

    def get_ref_commit(self, tag: str) -> Optional[str]:
        data = self._request("GET", f"/repos/{self._repository}/git/ref/tags/{tag}")
        obj = (data or {}).get("object") or {}
        if obj.get("type") == "tag":
            tag_data = self._request("GET", f"/repos/{self._repository}/git/tags/{obj.get('sha')}")
            return ((tag_data or {}).get("object") or {}).get("sha")
        return obj.get("sha")

    def create_ref(self, tag: str, sha: str) -> Any:
        return self._request(
            "POST",
            f"/repos/{self._repository}/git/refs",
            {"ref": f"refs/tags/{tag}", "sha": sha},
        )

    def create_release(self, *, tag: str, name: str, body: str, prerelease: bool) -> dict[str, Any]:
        payload = {"tag_name": tag, "name": name, "body": body, "draft": False, "prerelease": prerelease}
        return self._request("POST", f"/repos/{self._repository}/releases", payload) or {}


@dataclass(frozen=True)
class PublishOutputs:
    released: bool
    idempotent: bool
    version: str
    tag: str
    release_url: str
    reason: str


def no_release_outputs(reason: str) -> PublishOutputs:
    return PublishOutputs(False, False, "", "", "", reason)


def _validate_repository(repository: str) -> None:
    if REPOSITORY_RE.match(repository or "") is None:
        raise InputError(f"repository must be in owner/name form, got {repository!r}")


def _channel_matches(version: Optional[Version], channel: Optional[str]) -> bool:
    if version is None:
        return False
    if channel is None:
        return not version.is_prerelease
    return version.channel == channel


def _advance_version(version: Version) -> Version:
    if version.is_prerelease:
        return Version(version.major, version.minor, version.patch, version.channel, (version.counter or 0) + 1)
    return Version(version.major, version.minor, version.patch + 1)


def _ensure_release(
    tag: str, version: Version, notes: str, sha: str, github: GitHubClient, *, recovery_reason: str
) -> PublishOutputs:
    release = github.get_release(tag)
    if release is not None:
        return PublishOutputs(False, True, format_version(version), tag, release.get("html_url", ""), "already_released")
    try:
        created = github.create_release(tag=tag, name=tag, body=notes, prerelease=version.is_prerelease)
    except RefAlreadyExists:
        release = github.get_release(tag)
        if release is not None:
            return PublishOutputs(False, True, format_version(version), tag, release.get("html_url", ""), "already_released")
        existing = github.get_ref_commit(tag)
        if existing != sha:
            raise
        return PublishOutputs(True, True, format_version(version), tag, "", "concurrent_release_recovered")
    return PublishOutputs(True, False, format_version(version), tag, created.get("html_url", ""), recovery_reason)


def _replay_or_recover(
    channel: Optional[str], sha: str, tags: list[TagRef], git: GitClient, github: GitHubClient
) -> Optional[PublishOutputs]:
    head_tags = [tag for tag in tags if tag.commit == sha and _channel_matches(tag.version, channel)]
    if not head_tags:
        return None
    top = max(head_tags, key=lambda tag: tag.version.precedence)
    release = github.get_release(top.name)
    if release is not None:
        return PublishOutputs(
            False, True, format_version(top.version), top.name, release.get("html_url", ""), "already_released"
        )
    remaining = [tag for tag in tags if tag not in head_tags]
    boundary = select_boundary(remaining, channel)
    commits = git.commits_since(sha, list(boundary.stop_shas))
    eligible = tuple(commit for commit in commits if commit_is_eligible(commit))
    try:
        claimed = github.get_ref_commit(top.name)
    except NotFoundError:
        claimed = None
    if claimed != sha:
        return _claim_and_release(sha, top.version, eligible, github, created_reason="release_created")
    try:
        return _ensure_release(top.name, top.version, build_release_notes(top.version, eligible), sha, github, recovery_reason="tag_only_recovery")
    except RefAlreadyExists:
        return _claim_and_release(sha, top.version, eligible, github, created_reason="release_created")


def _claim_and_release(
    sha: str, version: Version, eligible: tuple[Commit, ...], github: GitHubClient, *, created_reason: str
) -> PublishOutputs:
    start_tag = tag_name(version)
    tag = start_tag
    for _ in range(MAX_CLAIM_ATTEMPTS):
        try:
            github.create_ref(tag, sha)
        except RefAlreadyExists:
            existing = github.get_ref_commit(tag)
            if existing == sha:
                return _ensure_release(tag, version, build_release_notes(version, eligible), sha, github, recovery_reason="tag_only_recovery")
            version = _advance_version(version)
            tag = tag_name(version)
            continue
        try:
            return _ensure_release(tag, version, build_release_notes(version, eligible), sha, github, recovery_reason=created_reason)
        except RefAlreadyExists:
            version = _advance_version(version)
            tag = tag_name(version)
    raise FatalError(f"exhausted {MAX_CLAIM_ATTEMPTS} tag claim attempts starting at {start_tag}")


def publish(repository: str, branch: str, sha: str, *, git: GitClient, github: GitHubClient) -> PublishOutputs:
    _validate_repository(repository)
    if branch not in RELEASE_BRANCH_CHANNELS:
        return no_release_outputs("unsupported_branch")
    channel = RELEASE_BRANCH_CHANNELS[branch]
    sha = (sha or "").strip().lower()
    tags = git.reachable_tags(sha)
    head = git.head_commit(sha)
    if is_skip_commit(head):
        return no_release_outputs("skip_ci_head_commit")
    replay = _replay_or_recover(channel, sha, tags, git, github)
    if replay is not None:
        return replay
    boundary = select_boundary(tags, channel)
    commits = git.commits_since(sha, list(boundary.stop_shas))
    bump_since_stable: Optional[str] = None
    if boundary.mode == "inflight":
        stable_tag = _top_stable_tag(tags)
        if stable_tag is not None:
            since_stable = git.commits_since(sha, [stable_tag.commit])
            bumps = [commit_bump(commit.subject, commit.body) for commit in since_stable if commit_is_eligible(commit)]
            bump_since_stable = max_bump(bumps)
    plan = finalize_release(boundary, commits, channel, tags, bump_since_stable=bump_since_stable)
    if plan.version is None:
        return no_release_outputs("no_eligible_commits")
    created_reason = "promotion_release_created" if plan.mode == "inflight" and channel is None else "release_created"
    return _claim_and_release(sha, plan.version, plan.eligible, github, created_reason=created_reason)


def write_outputs(path: str, outputs: PublishOutputs) -> None:
    lines = [
        f"released={str(outputs.released).lower()}",
        f"idempotent={str(outputs.idempotent).lower()}",
        f"version={outputs.version}",
        f"tag={outputs.tag}",
        f"release_url={outputs.release_url}",
        f"reason={outputs.reason}",
    ]
    with open(path, "a", encoding="utf-8") as handle:
        handle.write("\n".join(lines) + "\n")


def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(prog="publish-release.py", description="Collision-safe GitHub release engine")
    subparsers = parser.add_subparsers(dest="command", required=True)
    run = subparsers.add_parser("publish", help="Plan, claim and create the release for one commit")
    run.add_argument("--repository", required=True, help="Owner/name of the GitHub repository")
    run.add_argument("--branch", required=True, help="Branch the commit was pushed to")
    run.add_argument("--sha", required=True, help="Head commit sha to release")
    run.add_argument("--github-output", required=True, help="Path of the GitHub Actions output file")
    return parser


def _execute(args: argparse.Namespace, token: Optional[str], api_url: str) -> tuple[PublishOutputs, bool]:
    if not token:
        return no_release_outputs("missing_token"), True
    try:
        git = GitClient()
        github = GitHubClient(token=token, repository=args.repository, api_url=api_url)
        return publish(args.repository, args.branch, args.sha, git=git, github=github), False
    except FatalError as exc:
        print(f"error: {exc}", file=sys.stderr)
        return no_release_outputs("fatal_error"), True


def main(argv: Optional[list[str]] = None) -> int:
    args = build_parser().parse_args(argv)
    token = os.environ.get("RELEASE_TOKEN")
    api_url = os.environ.get("GITHUB_API_URL") or DEFAULT_API_URL
    outputs, failed = _execute(args, token, api_url)
    if args.github_output:
        try:
            write_outputs(args.github_output, outputs)
        except OSError as exc:
            print(f"error: unable to write outputs: {exc}", file=sys.stderr)
            return 1
    summary = (
        f"released={str(outputs.released).lower()} idempotent={str(outputs.idempotent).lower()} "
        f"version={outputs.version} tag={outputs.tag} reason={outputs.reason}"
    )
    print(summary)
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
