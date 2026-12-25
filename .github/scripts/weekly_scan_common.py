#!/usr/bin/env python3
import json
import os
import re
import subprocess
import tempfile
from dataclasses import dataclass
from pathlib import Path

REPOSITORY = "digitalygo/envai-teams"
SERVER_URL = "https://github.com"
IMAGE_PREFIX = "ghcr.io/digitalygo/envai-teams"
COMPONENTS = ("control-plane", "execution-plane", "edge", "console")
CHANNELS = {"latest": "main", "beta": "beta", "alpha": "alpha"}
CHANNEL_ORDER = ("latest", "beta", "alpha")
BRANCH_ORDER = ("main", "beta", "alpha")
LABEL = "weekly-security-scan"
LABEL_COLOR = "b60205"
LABEL_DESCRIPTION = "Weekly vulnerability monitoring failures"
GITHUB_ACTIONS_BOT_ID = 41898282
GITHUB_ACTIONS_BOT_LOGIN = "github-actions[bot]"
GITHUB_ACTIONS_BOT_TYPE = "Bot"
VERSION_RE = re.compile(
    r"^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)"
    r"(?:-(alpha|beta)\.([1-9][0-9]*))?\Z"
)
RELEASE_RE = re.compile(
    r"^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)"
    r"(?:-(alpha|beta)\.([1-9][0-9]*))?\Z"
)
DIGEST_RE = re.compile(r"^sha256:[0-9a-f]{64}\Z")
SHA_RE = re.compile(r"^[0-9a-f]{40}\Z")
RUN_ID_RE = re.compile(r"^[1-9][0-9]{0,19}\Z")
RUN_NUMBER_RE = re.compile(r"^[1-9][0-9]{0,19}\Z")
ATTEMPT_RE = re.compile(r"^[1-9][0-9]{0,4}\Z")
REF_RE = re.compile(r"^refs/heads/[A-Za-z0-9._/-]{1,120}\Z")
BRANCH_NAME_RE = re.compile(r"^[A-Za-z0-9._-]{1,120}\Z")
JOB_NAME_RE = re.compile(
    r"^scan \((latest|beta|alpha), (control-plane|execution-plane|edge|console)\)"
    r"(?: / scan)?\Z"
)
METADATA_FILE_RE = re.compile(
    r"^weekly-outcome-(latest|beta|alpha)-(control-plane|execution-plane|edge|console)"
    r"-attempt-([1-9][0-9]{0,4})\.json\Z"
)
STATE_LINE_RE = re.compile(r"^<!-- weekly-vulnerability-scan-state: (\{[^\n]*\}) -->$", re.MULTILINE)
MAX_METADATA_BYTES = 16384
MAX_TRANSPORT_BYTES = 32768
MAX_IDENTITY_BYTES = 16384
MAX_ISSUE_BODY = 65000
MAX_READ_BODY = 100000
MAX_CONFIG_BYTES = 4000000
MAX_TRIAGE_BYTES = 33554432
MAX_ISSUE_PAGES = 50
COMMENT_PAGE_SIZE = 10
MAX_COMMENT_PAGES = 500
MAX_JOB_PAGES = 20
MAX_JOBS = 500
MAX_LABELS = 500
MAX_PAYLOAD_RESPONSE = 1000000
MAX_GRAPHQL_QUERY_BYTES = 4096
MAX_GRAPHQL_VARIABLES = 8
MAX_GRAPHQL_VARIABLE_BYTES = 1024
GRAPHQL_VARIABLE_RE = re.compile(r"^[A-Za-z_][A-Za-z0-9_]*\Z")
MAX_ISSUE_RESPONSE = 8388608
MAX_COMMENT_RESPONSE = 4194304
MAX_JOBS_RESPONSE = 4194304
CLEAN = "clean"
VULNERABILITY = "actionable-vulnerability"
OPERATIONAL_CLASSIFICATIONS = (
    "image-resolution-error",
    "invalid-image-identity",
    "release-resolution-error",
    "source-mismatch",
    "scan-failed",
    "missing-report",
    "invalid-report-or-policy-error",
    "invalid-triage-output",
    "unexpected-workflow-state",
    "missing-scan-result",
    "invalid-scan-result",
    "incomplete-scan-job",
)
CLASSIFICATIONS = {CLEAN, VULNERABILITY, *OPERATIONAL_CLASSIFICATIONS}
CLASSIFICATION_TEXT = {
    CLEAN: "Completed with no actionable findings",
    VULNERABILITY: "Actionable HIGH/CRITICAL vulnerability findings",
    "image-resolution-error": "Operational: published image resolution failed",
    "invalid-image-identity": "Operational: published image identity is invalid",
    "release-resolution-error": "Operational: release tag resolution failed",
    "source-mismatch": "Operational: image source revision does not match release tag",
    "scan-failed": "Operational: Trivy vulnerability scan failed",
    "missing-report": "Operational: scan report missing",
    "invalid-report-or-policy-error": "Operational: invalid scan report or policy evaluation failed",
    "invalid-triage-output": "Operational: triage output is invalid",
    "unexpected-workflow-state": "Operational: unexpected workflow state",
    "missing-scan-result": "Operational: scan job has no sanitized outcome metadata",
    "invalid-scan-result": "Operational: scan job outcome metadata is invalid",
    "incomplete-scan-job": "Operational: scan job did not complete successfully",
}
IDENTITY_STATUSES = {
    "verified",
    "release-resolution-error",
    "source-mismatch",
    "invalid-image-identity",
}
PROVENANCE_CLASSIFICATIONS = {
    CLEAN,
    VULNERABILITY,
    "scan-failed",
    "missing-report",
    "invalid-report-or-policy-error",
    "invalid-triage-output",
    "incomplete-scan-job",
}
IDENTITY_KEYS = {"status", "version", "source_sha", "digest", "release"}
METADATA_KEYS = {
    "schema_version",
    "branch",
    "channel",
    "component",
    "artifact",
    "image",
    "version",
    "release",
    "source_sha",
    "digest",
    "reference",
    "outcome",
    "classification",
    "finding_count",
    "actionable_count",
}
TRANSPORT_KEYS = {
    "schema_version",
    "run_id",
    "run_number",
    "run_attempt",
    "metadata",
}
STALE_OUTCOME_MARKER = {"stale": True}


class WeeklyError(Exception):
    pass


class InputError(WeeklyError):
    pass


class ResolutionError(WeeklyError):
    pass


class ReportError(WeeklyError):
    pass


class TransportMismatchError(InputError):
    pass


class GhError(WeeklyError):
    def __init__(self, returncode, stderr):
        self.returncode = returncode
        self.stderr = stderr
        super().__init__(f"gh api failed with exit code {returncode}")

    def is_not_found(self):
        text = self.stderr.lower()
        return "404" in text or "not found" in text

    def is_conflict(self):
        text = self.stderr.lower()
        return "422" in text or "already exists" in text


@dataclass(frozen=True)
class Issue:
    number: int
    state: str
    body: str
    labels: frozenset
    title: str


@dataclass(frozen=True)
class ScanJob:
    channel: str
    component: str
    job_id: int
    html_url: str | None
    conclusion: str


@dataclass(frozen=True)
class IssueState:
    run_id: int
    run_number: int
    run_attempt: int


def parse_json_text(text, name):
    def unique_keys(pairs):
        result = {}
        for key, value in pairs:
            if key in result:
                raise InputError(f"{name} contains a duplicate JSON key")
            result[key] = value
        return result

    try:
        return json.loads(text, object_pairs_hook=unique_keys)
    except (ValueError, TypeError, RecursionError):
        raise InputError(f"{name} is not valid JSON") from None


def read_bounded_json(path, name, max_bytes):
    path = Path(path)
    try:
        if path.is_symlink() or not path.is_file():
            raise InputError(f"{name} must be a regular file")
        if path.stat().st_size > max_bytes:
            raise InputError(f"{name} exceeds the allowed size")
        data = path.read_bytes()
    except OSError:
        raise InputError(f"cannot read {name}") from None
    if len(data) > max_bytes:
        raise InputError(f"{name} exceeds the allowed size")
    try:
        text = data.decode("utf-8")
    except UnicodeError:
        raise InputError(f"{name} must be UTF-8 JSON") from None
    return parse_json_text(text, name)


def write_json(path, value):
    path = Path(path)
    try:
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(json.dumps(value, indent=2, sort_keys=True) + "\n", encoding="utf-8")
    except OSError:
        raise InputError(f"cannot write {path.name}") from None


def write_github_output(path, values):
    if not path:
        return
    validated = []
    for key, value in values.items():
        if (
            not isinstance(key, str)
            or re.fullmatch(r"[A-Za-z_][A-Za-z0-9_]*", key) is None
            or not isinstance(value, str)
            or "\n" in value
            or "\r" in value
            or len(value.encode("utf-8")) > MAX_TRANSPORT_BYTES
        ):
            raise InputError("GitHub output value is invalid")
        validated.append((key, value))
    try:
        with Path(path).open("a", encoding="utf-8") as handle:
            for key, value in validated:
                handle.write(f"{key}={value}\n")
    except OSError:
        raise InputError("cannot write GitHub output") from None


def validate_repository(repository):
    if repository != REPOSITORY:
        raise InputError("unexpected repository")


def validate_channel_branch(channel, branch):
    if not isinstance(channel, str) or channel not in CHANNELS:
        raise InputError("unexpected channel and branch attribution")
    if branch != CHANNELS[channel]:
        raise InputError("unexpected channel and branch attribution")


def validate_channel_version(version, channel):
    if not isinstance(version, str):
        raise InputError("image version must be a string")
    match = VERSION_RE.fullmatch(version)
    if match is None:
        raise InputError("image version is not canonical semver")
    prerelease = match.group(4)
    if channel == "latest":
        if prerelease is not None:
            raise InputError("stable channel image version must not contain a prerelease")
    elif prerelease != channel:
        raise InputError("image version does not match the channel")


def validate_component(component):
    if component not in COMPONENTS:
        raise InputError("unexpected component")


def image_for_component(component):
    validate_component(component)
    return f"{IMAGE_PREFIX}-{component}"


def validate_identity_record(record, channel=None):
    if not isinstance(record, dict) or set(record) != IDENTITY_KEYS:
        raise InputError("identity status has invalid fields")
    status = record["status"]
    if not isinstance(status, str) or status not in IDENTITY_STATUSES:
        raise InputError("identity status is not recognized")
    version = record["version"]
    source_sha = record["source_sha"]
    digest = record["digest"]
    release = record["release"]
    if version is not None:
        if not isinstance(version, str) or VERSION_RE.fullmatch(version) is None:
            raise InputError("identity version is invalid")
        if channel is not None:
            validate_channel_version(version, channel)
    if source_sha is not None and (not isinstance(source_sha, str) or SHA_RE.fullmatch(source_sha) is None):
        raise InputError("identity source commit is invalid")
    if digest is not None and (not isinstance(digest, str) or DIGEST_RE.fullmatch(digest) is None):
        raise InputError("identity digest is invalid")
    if release is not None:
        if not isinstance(release, str) or RELEASE_RE.fullmatch(release) is None:
            raise InputError("identity release is invalid")
        if version is None or release != f"v{version}":
            raise InputError("identity release does not match version")
    if status == "verified":
        if version is None or source_sha is None or digest is None or release is None:
            raise InputError("verified identity is incomplete")
    elif release is not None:
        raise InputError("unverified identity must not carry a release")
    return record


def validate_image_config(config, channel):
    if not isinstance(config, dict):
        raise InputError("image config must be an object")
    if config.get("os") != "linux" or config.get("architecture") != "amd64":
        raise InputError("published image must be linux/amd64")
    inner = config.get("config")
    if not isinstance(inner, dict):
        raise InputError("image config lacks runtime configuration")
    labels = inner.get("Labels")
    if not isinstance(labels, dict):
        raise InputError("image config lacks labels")
    version = labels.get("org.opencontainers.image.version")
    revision = labels.get("org.opencontainers.image.revision")
    validate_channel_version(version, channel)
    if not isinstance(revision, str) or SHA_RE.fullmatch(revision) is None:
        raise InputError("image revision label must be forty lowercase hex characters")
    return version, revision



class GhClient:
    def __init__(self, runner=None):
        self._runner = runner or subprocess.run

    def _invoke(self, command, max_bytes, timeout=30):
        try:
            result = self._runner(
                command,
                capture_output=True,
                text=True,
                check=False,
                timeout=timeout,
            )
        except (OSError, subprocess.SubprocessError):
            raise GhError(0, "") from None
        if result.returncode != 0:
            stderr = (result.stderr or "")[:4096]
            raise GhError(result.returncode, stderr)
        stdout = result.stdout or ""
        if len(stdout.encode("utf-8")) > max_bytes:
            raise ReportError("GitHub API response exceeds the allowed size")
        return stdout

    def request_text(self, method, path, payload=None, *, max_bytes, timeout=30, jq=None):
        command = ["gh", "api", "--method", method, path]
        if jq is not None:
            if not isinstance(jq, str) or not jq or "\n" in jq or "\r" in jq:
                raise InputError("GitHub API query filter is invalid")
            command.extend(["--jq", jq])
        if payload is None:
            return self._invoke(command, max_bytes, timeout)
        temp_path = None
        try:
            with tempfile.NamedTemporaryFile(
                mode="w", encoding="utf-8", prefix="gh-api-", suffix=".json", delete=False
            ) as handle:
                json.dump(payload, handle, separators=(",", ":"), sort_keys=True)
                temp_path = handle.name
            command.extend(["--input", temp_path])
            return self._invoke(command, max_bytes, timeout)
        except OSError:
            raise GhError(0, "") from None
        finally:
            if temp_path is not None:
                try:
                    os.unlink(temp_path)
                except OSError:
                    pass

    def request_json(self, method, path, payload=None, *, max_bytes, timeout=30, jq=None):
        text = self.request_text(
            method, path, payload, max_bytes=max_bytes, timeout=timeout, jq=jq
        )
        return parse_json_text(text, "GitHub API response")

    def request_graphql(self, query, variables, *, max_bytes, timeout=30):
        if (
            not isinstance(query, str)
            or not query
            or len(query.encode("utf-8")) > MAX_GRAPHQL_QUERY_BYTES
            or any(ord(char) < 32 or ord(char) == 127 for char in query)
        ):
            raise InputError("GitHub GraphQL query is invalid")
        if not isinstance(variables, dict) or len(variables) > MAX_GRAPHQL_VARIABLES:
            raise InputError("GitHub GraphQL variables are invalid")
        command = ["gh", "api", "graphql", "-f", f"query={query}"]
        for key in sorted(variables):
            value = variables[key]
            if (
                not isinstance(key, str)
                or GRAPHQL_VARIABLE_RE.fullmatch(key) is None
                or not isinstance(value, str)
                or not value
                or len(value.encode("utf-8")) > MAX_GRAPHQL_VARIABLE_BYTES
                or any(ord(char) < 32 or ord(char) == 127 for char in value)
            ):
                raise InputError("GitHub GraphQL variables are invalid")
            command.extend(["-f", f"{key}={value}"])
        text = self._invoke(command, max_bytes, timeout)
        return parse_json_text(text, "GitHub GraphQL response")



def validate_channel(channel):
    if not isinstance(channel, str) or channel not in CHANNELS:
        raise InputError("unexpected channel")


def outcome_env_name(channel, component):
    validate_channel(channel)
    validate_component(component)
    return f"WEEKLY_OUTCOME_{channel.upper()}_{component.upper().replace('-', '_')}"


def outcome_filename(channel, component, attempt):
    validate_channel(channel)
    validate_component(component)
    if type(attempt) is not int or attempt < 1 or attempt > 99999:
        raise InputError("run attempt is invalid")
    return f"weekly-outcome-{channel}-{component}-attempt-{attempt}.json"


def outcome_for_classification(classification):
    if classification == CLEAN:
        return "clean"
    if classification == VULNERABILITY:
        return "vulnerability"
    return "operational-error"


def validate_metadata(metadata):
    if not isinstance(metadata, dict) or set(metadata) != METADATA_KEYS:
        raise InputError("outcome metadata has missing or unrecognized fields")
    if type(metadata["schema_version"]) is not int or metadata["schema_version"] != 1:
        raise InputError("outcome metadata schema version is unsupported")
    channel = metadata["channel"]
    branch = metadata["branch"]
    component = metadata["component"]
    try:
        validate_channel_branch(channel, branch)
        validate_component(component)
    except InputError:
        raise InputError("outcome metadata attribution is invalid") from None
    if metadata["artifact"] != f"{component}/linux-amd64":
        raise InputError("outcome metadata artifact is invalid")
    if metadata["image"] != image_for_component(component):
        raise InputError("outcome metadata image is invalid")
    digest = metadata["digest"]
    reference = metadata["reference"]
    if digest is None and reference is None:
        pass
    elif digest is None or reference is None:
        raise InputError("outcome metadata digest and reference must be paired")
    else:
        if not isinstance(digest, str) or DIGEST_RE.fullmatch(digest) is None:
            raise InputError("outcome metadata digest is invalid")
        if reference != f"{metadata['image']}@{digest}":
            raise InputError("outcome metadata reference is invalid")
    version = metadata["version"]
    release = metadata["release"]
    source_sha = metadata["source_sha"]
    if version is not None:
        if not isinstance(version, str):
            raise InputError("outcome metadata version is invalid")
        try:
            validate_channel_version(version, channel)
        except InputError:
            raise InputError("outcome metadata version does not match channel") from None
    if source_sha is not None:
        if not isinstance(source_sha, str) or SHA_RE.fullmatch(source_sha) is None:
            raise InputError("outcome metadata source commit is invalid")
    if release is not None:
        if not isinstance(release, str) or RELEASE_RE.fullmatch(release) is None:
            raise InputError("outcome metadata release is invalid")
        if version is None or release != f"v{version}" or source_sha is None:
            raise InputError("outcome metadata verified release is incomplete")
    classification = metadata["classification"]
    if not isinstance(classification, str) or classification not in CLASSIFICATIONS:
        raise InputError("outcome metadata classification is invalid")
    if metadata["outcome"] != outcome_for_classification(classification):
        raise InputError("outcome metadata outcome does not match classification")
    if classification not in PROVENANCE_CLASSIFICATIONS and (
        version is not None or release is not None or source_sha is not None
    ):
        raise InputError("outcome metadata unverified classification cannot carry provenance")
    finding_count = metadata["finding_count"]
    actionable_count = metadata["actionable_count"]
    if (finding_count is None) != (actionable_count is None):
        raise InputError("outcome metadata counts must be paired")
    if finding_count is not None:
        for value in (finding_count, actionable_count):
            if type(value) is not int or value < 0 or value > 1000000:
                raise InputError("outcome metadata count is invalid")
        if actionable_count > finding_count:
            raise InputError("outcome metadata actionable count exceeds total")
    if classification in {CLEAN, VULNERABILITY}:
        if version is None or release is None or source_sha is None or digest is None or reference is None:
            raise InputError("confirmed scan outcome metadata lacks verified identity")
    if classification == CLEAN:
        if finding_count is None or actionable_count != 0:
            raise InputError("clean outcome metadata counts are invalid")
    if classification == VULNERABILITY:
        if finding_count is None or actionable_count < 1:
            raise InputError("vulnerability outcome metadata counts are invalid")
    return metadata


def validate_outcome_transport(transport, *, run_id=None, run_number=None, run_attempt=None):
    if not isinstance(transport, dict) or set(transport) != TRANSPORT_KEYS:
        raise InputError("outcome transport has missing or unrecognized fields")
    if type(transport["schema_version"]) is not int or transport["schema_version"] != 1:
        raise InputError("outcome transport schema version is unsupported")
    for field, maximum in (("run_id", 10**19 - 1), ("run_number", 10**19 - 1), ("run_attempt", 99999)):
        value = transport[field]
        if type(value) is not int or value < 1 or value > maximum:
            raise InputError("outcome transport run metadata is invalid")
    expected = {"run_id": run_id, "run_number": run_number, "run_attempt": run_attempt}
    for field, value in expected.items():
        if value is not None and transport[field] != value:
            raise TransportMismatchError("outcome transport does not match this workflow run attempt")
    return validate_metadata(transport["metadata"])
