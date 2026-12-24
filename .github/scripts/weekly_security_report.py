#!/usr/bin/env python3
import json
import os
import re
import sys
from dataclasses import dataclass
from pathlib import Path
from urllib.parse import quote

from weekly_scan_common import (
    ATTEMPT_RE,
    BRANCH_NAME_RE,
    BRANCH_ORDER,
    CHANNEL_ORDER,
    CHANNELS,
    CLASSIFICATION_TEXT,
    COMMENT_PAGE_SIZE,
    COMPONENTS,
    GITHUB_ACTIONS_BOT_ID,
    GITHUB_ACTIONS_BOT_LOGIN,
    GITHUB_ACTIONS_BOT_TYPE,
    LABEL,
    LABEL_COLOR,
    LABEL_DESCRIPTION,
    MAX_COMMENT_PAGES,
    MAX_COMMENT_RESPONSE,
    MAX_ISSUE_BODY,
    MAX_ISSUE_PAGES,
    MAX_ISSUE_RESPONSE,
    MAX_JOBS,
    MAX_JOBS_RESPONSE,
    MAX_JOB_PAGES,
    MAX_LABELS,
    MAX_METADATA_BYTES,
    MAX_PAYLOAD_RESPONSE,
    MAX_READ_BODY,
    METADATA_FILE_RE,
    REF_RE,
    REPOSITORY,
    RUN_ID_RE,
    RUN_NUMBER_RE,
    SERVER_URL,
    SHA_RE,
    STALE_OUTCOME_MARKER,
    STATE_LINE_RE,
    GhClient,
    GhError,
    InputError,
    Issue,
    IssueState,
    JOB_NAME_RE,
    ReportError,
    ScanJob,
    image_for_component,
    parse_json_text,
    read_bounded_json,
    validate_channel_branch,
    validate_component,
    validate_metadata,
    validate_repository,
    write_json,
)


COMMENT_LIST_JQ = (
    '[.[] | if type != "object" then . else '
    '{id: .id, '
    'user: (if (.user | type) == "object" then '
    '{id: .user.id, login: .user.login, type: .user.type} else .user end), '
    'body: (if ((.user | type) == "object" '
    f'and .user.id == {GITHUB_ACTIONS_BOT_ID} '
    f'and .user.login == {json.dumps(GITHUB_ACTIONS_BOT_LOGIN)} '
    f'and .user.type == {json.dumps(GITHUB_ACTIONS_BOT_TYPE)}) '
    'then .body else null end)} end]'
)


def marker_token(branch):
    return f"weekly-vulnerability-scan:refs/heads/{branch}"


def start_marker(branch):
    return f"<!-- {marker_token(branch)} -->"


def end_marker(branch):
    return f"<!-- /{marker_token(branch)} -->"


def status_marker_token(branch):
    return f"weekly-vulnerability-scan-status:refs/heads/{branch}"


def status_start_marker(branch):
    return f"<!-- {status_marker_token(branch)} -->"


def status_end_marker(branch):
    return f"<!-- /{status_marker_token(branch)} -->"


def state_line(run_id, run_number, run_attempt):
    payload = json.dumps(
        {"run_id": run_id, "run_number": run_number, "run_attempt": run_attempt},
        separators=(",", ":"),
        sort_keys=True,
    )
    return f"<!-- weekly-vulnerability-scan-state: {payload} -->"


def parse_block_state(body, start, end, name):
    if not isinstance(body, str) or start not in body:
        raise ReportError(f"{name} marker is missing")
    if body.count(start) != 1 or body.count(end) != 1:
        raise ReportError(f"{name} managed block is malformed")
    start_index = body.index(start)
    end_index = body.index(end)
    if end_index < start_index + len(start):
        raise ReportError(f"{name} managed block is malformed")
    managed = body[start_index:end_index + len(end)]
    matches = STATE_LINE_RE.findall(managed)
    if len(matches) != 1 or len(matches[0]) > 300:
        raise ReportError(f"{name} state marker is missing or ambiguous")
    state = parse_json_text(matches[0], f"{name} state")
    if not isinstance(state, dict) or set(state) != {"run_id", "run_number", "run_attempt"}:
        raise ReportError(f"{name} state marker has invalid fields")
    run_id = state["run_id"]
    run_number = state["run_number"]
    run_attempt = state["run_attempt"]
    if type(run_id) is not int or run_id < 1 or run_id > 10**19 - 1:
        raise ReportError(f"{name} state run id is invalid")
    if type(run_number) is not int or run_number < 1 or run_number > 10**19 - 1:
        raise ReportError(f"{name} state run number is invalid")
    if type(run_attempt) is not int or run_attempt < 1 or run_attempt > 99999:
        raise ReportError(f"{name} state run attempt is invalid")
    return IssueState(run_id=run_id, run_number=run_number, run_attempt=run_attempt)


def parse_issue_state(body, branch):
    return parse_block_state(body, start_marker(branch), end_marker(branch), "issue")


def parse_status_state(body, branch):
    return parse_block_state(
        body,
        status_start_marker(branch),
        status_end_marker(branch),
        "issue status comment",
    )


FENCE_VERSION = "wvf1"
FENCE_COLOR = "b60205"
FENCE_MAX_DESCRIPTION = 100
FENCE_MAX_LABEL_NAME = 50
FENCE_NODE_ID_RE = re.compile(r"^[A-Za-z0-9+/=_-]{1,255}\Z")
FENCE_DESCRIPTION_RE = re.compile(
    r"^wvf1:(issue|status|update):([0-9a-f]{1,16}):([0-9a-f]{1,16}):([0-9a-f]{1,5})\Z"
)
DELETE_FENCE_LABEL_MUTATION = (
    "mutation DeleteFenceLabel($id: ID!) {"
    " deleteLabel(input: {id: $id}) { clientMutationId }"
    " }"
)


@dataclass(frozen=True)
class CreateFence:
    origin: str
    state: IssueState
    node_id: str = ""


def validate_fence_branch(branch):
    if not isinstance(branch, str) or BRANCH_NAME_RE.fullmatch(branch) is None:
        raise ReportError("create fence branch is invalid")
    return branch


def issue_fence_label(branch):
    name = f"weekly-fence-issue-{validate_fence_branch(branch)}"
    if len(name) > FENCE_MAX_LABEL_NAME:
        raise ReportError("create fence label name is invalid")
    return name


def status_fence_label(branch, issue_number):
    if type(issue_number) is not int or issue_number < 1 or issue_number > 10**19 - 1:
        raise ReportError("create fence issue number is invalid")
    name = f"weekly-fence-status-{validate_fence_branch(branch)}-{issue_number}"
    if len(name) > FENCE_MAX_LABEL_NAME:
        raise ReportError("create fence label name is invalid")
    return name


def update_fence_label(branch, issue_number):
    if type(issue_number) is not int or issue_number < 1 or issue_number > 10**19 - 1:
        raise ReportError("update fence issue number is invalid")
    name = f"weekly-fence-update-{validate_fence_branch(branch)}-{issue_number}"
    if len(name) > FENCE_MAX_LABEL_NAME:
        raise ReportError("update fence label name is invalid")
    return name


def validate_fence_node_id(node_id):
    if not isinstance(node_id, str) or FENCE_NODE_ID_RE.fullmatch(node_id) is None:
        raise ReportError("create fence label id is invalid")
    return node_id


def validate_fence_state(state):
    if not isinstance(state, IssueState):
        raise ReportError("create fence state is invalid")
    if type(state.run_id) is not int or state.run_id < 1 or state.run_id > 10**19 - 1:
        raise ReportError("create fence run id is invalid")
    if type(state.run_number) is not int or state.run_number < 1 or state.run_number > 10**19 - 1:
        raise ReportError("create fence run number is invalid")
    if type(state.run_attempt) is not int or state.run_attempt < 1 or state.run_attempt > 99999:
        raise ReportError("create fence run attempt is invalid")
    return state


def fence_description(origin, state):
    if origin not in {"issue", "status", "update"}:
        raise ReportError("create fence origin is invalid")
    validate_fence_state(state)
    text = (
        f"{FENCE_VERSION}:{origin}:{state.run_id:x}:"
        f"{state.run_number:x}:{state.run_attempt:x}"
    )
    if len(text) > FENCE_MAX_DESCRIPTION:
        raise ReportError("create fence description is invalid")
    return text


def parse_fence_description(description, expected_origin):
    if not isinstance(description, str) or len(description) > FENCE_MAX_DESCRIPTION:
        raise ReportError("create fence marker is invalid")
    match = FENCE_DESCRIPTION_RE.fullmatch(description)
    if match is None:
        raise ReportError("create fence marker is invalid")
    origin = match.group(1)
    if expected_origin is not None and origin != expected_origin:
        raise ReportError("create fence marker is invalid")
    state = IssueState(
        run_id=int(match.group(2), 16),
        run_number=int(match.group(3), 16),
        run_attempt=int(match.group(4), 16),
    )
    validate_fence_state(state)
    return CreateFence(origin, state)


def validate_fence_label(data, name, expected_origin):
    if not isinstance(data, dict) or data.get("name") != name:
        raise ReportError("create fence marker is invalid")
    fence = parse_fence_description(data.get("description"), expected_origin)
    node_id = validate_fence_node_id(data.get("node_id"))
    return CreateFence(fence.origin, fence.state, node_id)


def read_create_fence(client, repository, name, expected_origin):
    validate_repository(repository)
    try:
        data = client.request_json(
            "GET",
            f"repos/{repository}/labels/{quote(name, safe='')}",
            max_bytes=MAX_PAYLOAD_RESPONSE,
        )
    except GhError as exc:
        if exc.is_not_found():
            return None
        raise ReportError("cannot read create fence") from None
    return validate_fence_label(data, name, expected_origin)


def acquire_create_fence(client, repository, name, origin, state):
    validate_repository(repository)
    existing = read_create_fence(client, repository, name, origin)
    if existing is not None:
        return False, existing
    description = fence_description(origin, state)
    try:
        data = client.request_json(
            "POST",
            f"repos/{repository}/labels",
            {"name": name, "color": FENCE_COLOR, "description": description},
            max_bytes=MAX_PAYLOAD_RESPONSE,
        )
    except GhError as exc:
        if exc.is_conflict():
            existing = read_create_fence(client, repository, name, origin)
            if existing is None:
                raise ReportError("create fence conflict has no marker") from None
            return False, existing
        raise ReportError("cannot create create fence") from None
    if (
        not isinstance(data, dict)
        or data.get("name") != name
        or data.get("description") != description
    ):
        raise ReportError("create fence creation response is invalid")
    try:
        node_id = validate_fence_node_id(data.get("node_id"))
    except ReportError:
        raise ReportError("create fence creation response is invalid") from None
    return True, CreateFence(origin, state, node_id)


def validate_delete_label_response(response):
    if not isinstance(response, dict):
        raise ReportError("create fence release response is invalid")
    errors = response.get("errors")
    if errors is not None:
        if not isinstance(errors, list):
            raise ReportError("create fence release response is invalid")
        if errors:
            if (
                len(errors) == 1
                and isinstance(errors[0], dict)
                and errors[0].get("type") == "NOT_FOUND"
            ):
                return
            raise ReportError("cannot release create fence")
    data = response.get("data")
    if not isinstance(data, dict):
        raise ReportError("create fence release response is invalid")
    if not isinstance(data.get("deleteLabel"), dict):
        raise ReportError("create fence release response is invalid")


def release_create_fence(client, repository, name, fence):
    validate_repository(repository)
    if not isinstance(fence, CreateFence):
        raise ReportError("create fence marker is invalid")
    validate_fence_node_id(fence.node_id)
    current = read_create_fence(client, repository, name, fence.origin)
    if current is None:
        return
    if current != fence:
        raise ReportError("create fence identity changed")
    try:
        response = client.request_graphql(
            DELETE_FENCE_LABEL_MUTATION,
            {"id": current.node_id},
            max_bytes=MAX_PAYLOAD_RESPONSE,
        )
    except (GhError, InputError):
        raise ReportError("cannot release create fence") from None
    validate_delete_label_response(response)
    after = read_create_fence(client, repository, name, fence.origin)
    if after is None:
        return
    if after != fence:
        raise ReportError("create fence identity changed")
    raise ReportError("create fence release not confirmed")


def state_order(state):
    return state.run_number, state.run_attempt


def state_precedes(left, right):
    return state_order(left) < state_order(right)


def failure_block(
    block_start, block_end, branch, run_id, run_number, run_attempt, workflow_sha, workflow_ref,
    repository, server_url, failures
):
    run_url = f"{server_url}/{repository}/actions/runs/{run_id}/attempts/{run_attempt}"
    lines = [
        block_start,
        state_line(run_id, run_number, run_attempt),
        "## Weekly vulnerability monitoring report",
        "",
        f"Latest workflow run: [run {run_number} (id {run_id}), attempt {run_attempt}]({run_url})",
        f"Workflow revision: `{workflow_ref}` at `{workflow_sha}`",
        f"Affected branch: `refs/heads/{branch}`",
        "",
        "Automation-managed summary containing only allowlisted scan metadata and workflow links.",
        "",
    ]
    for failure in sorted(failures, key=lambda item: COMPONENTS.index(item["component"])):
        job_link = failure["job_url"] or run_url
        lines.append(
            f"- **{failure['channel']} / {failure['component']}**: "
            f"[scan job]({job_link})"
        )
        lines.append(
            f"  - Result: `{failure['outcome']}`: {failure['classification_label']} (`{failure['classification']}`)"
        )
        lines.append(f"  - Release: `{failure['release'] or 'not verified'}`")
        lines.append(f"  - Source commit: `{failure['source_sha'] or 'not verified'}`")
        lines.append(f"  - Digest: `{failure['digest'] or 'not verified'}`")
        if failure["finding_count"] is not None:
            lines.append(
                f"  - Findings: {failure['finding_count']} total, "
                f"{failure['actionable_count']} actionable HIGH/CRITICAL"
            )
    lines.extend(
        [
            "",
            "A completed clean weekly scan leaves this issue unchanged. "
            "Close it after remediation; the next newer run with findings or an operational failure opens a new issue.",
            block_end,
            "",
        ]
    )
    body = "\n".join(lines)
    if len(body) > MAX_ISSUE_BODY:
        raise ReportError("managed issue block exceeds the allowed size")
    return body


def managed_block(
    branch, run_id, run_number, run_attempt, workflow_sha, workflow_ref, repository, server_url, failures
):
    return failure_block(
        start_marker(branch),
        end_marker(branch),
        branch,
        run_id,
        run_number,
        run_attempt,
        workflow_sha,
        workflow_ref,
        repository,
        server_url,
        failures,
    )


def status_block(
    branch, run_id, run_number, run_attempt, workflow_sha, workflow_ref, repository, server_url, failures
):
    return failure_block(
        status_start_marker(branch),
        status_end_marker(branch),
        branch,
        run_id,
        run_number,
        run_attempt,
        workflow_sha,
        workflow_ref,
        repository,
        server_url,
        failures,
    )


def failure_from_metadata(metadata, job):
    classification = metadata["classification"]
    outcome = metadata["outcome"]
    if outcome == "clean":
        classification = "incomplete-scan-job"
        outcome = "operational-error"
    return {
        "branch": metadata["branch"],
        "channel": metadata["channel"],
        "component": metadata["component"],
        "artifact": metadata["artifact"],
        "image": metadata["image"],
        "version": metadata["version"],
        "release": metadata["release"],
        "source_sha": metadata["source_sha"],
        "digest": metadata["digest"],
        "reference": metadata["reference"],
        "outcome": outcome,
        "classification": classification,
        "classification_label": CLASSIFICATION_TEXT[classification],
        "finding_count": metadata["finding_count"],
        "actionable_count": metadata["actionable_count"],
        "job_id": job.job_id if job is not None else None,
        "job_url": job.html_url if job is not None else None,
    }


def synthetic_failure(channel, component, job, classification):
    branch = CHANNELS[channel]
    image = image_for_component(component)
    return {
        "branch": branch,
        "channel": channel,
        "component": component,
        "artifact": f"{component}/linux-amd64",
        "image": image,
        "version": None,
        "release": None,
        "source_sha": None,
        "digest": None,
        "reference": None,
        "outcome": "operational-error",
        "classification": classification,
        "classification_label": CLASSIFICATION_TEXT[classification],
        "finding_count": None,
        "actionable_count": None,
        "job_id": job.job_id if job is not None else None,
        "job_url": job.html_url if job is not None else None,
    }


def leg_failures(channel, component, job, entry):
    failures = []
    if job is None:
        return failures, True
    job_ok = job.conclusion == "success"
    if entry is None:
        failures.append(synthetic_failure(channel, component, job, "missing-scan-result"))
        return failures, True
    if entry[0] == "stale":
        return failures, True
    if entry[0] == "invalid":
        failures.append(synthetic_failure(channel, component, job, "invalid-scan-result"))
        return failures, True
    metadata = entry[1]
    if metadata["outcome"] == "clean":
        if job_ok:
            return [], False
        failures.append(failure_from_metadata(metadata, job))
        return failures, True
    if metadata["outcome"] == "vulnerability":
        failures.append(failure_from_metadata(metadata, job))
        if not job_ok:
            failures.append(synthetic_failure(channel, component, job, "incomplete-scan-job"))
            return failures, True
        return failures, False
    failures.append(failure_from_metadata(metadata, job))
    return failures, True


def load_outcomes(directory, repository, run_attempt):
    validate_repository(repository)
    directory = Path(directory)
    if not directory.exists():
        return {}
    if directory.is_symlink() or not directory.is_dir():
        raise ReportError("outcome directory is invalid")
    entries = sorted(directory.iterdir(), key=lambda path: path.name)
    if len(entries) > len(CHANNELS) * len(COMPONENTS):
        raise ReportError("outcome directory contains too many files")
    current_entries = {}
    stale_entries = {}
    for entry in entries:
        if entry.is_symlink() or not entry.is_file():
            raise ReportError("outcome directory contains an invalid entry")
        match = METADATA_FILE_RE.fullmatch(entry.name)
        if match is None:
            raise ReportError("outcome directory contains an unexpected file")
        key = (match.group(1), match.group(2))
        if int(match.group(3)) != run_attempt:
            stale_entries.setdefault(
                key, ("stale", "stale outcome metadata belongs to a different run attempt")
            )
            continue
        try:
            data = read_bounded_json(entry, "outcome metadata", MAX_METADATA_BYTES)
            if data == STALE_OUTCOME_MARKER:
                stale_entries[key] = (
                    "stale",
                    "stale scan outcome transport does not match this workflow run attempt",
                )
                continue
            metadata = validate_metadata(data)
            if (metadata["channel"], metadata["component"]) != key:
                raise InputError("outcome metadata does not match its filename")
        except InputError:
            current_entries[key] = ("invalid", None)
            continue
        current_entries[key] = ("valid", metadata)
    outcomes = {}
    for key in current_entries.keys() | stale_entries.keys():
        if key in current_entries:
            outcomes[key] = current_entries[key]
        else:
            outcomes[key] = stale_entries[key]
    return outcomes


def parse_job_url(url, repository, run_id):
    if url is None:
        return None
    if not isinstance(url, str) or len(url) > 500 or not url.startswith(SERVER_URL + "/"):
        raise ReportError("scan job html_url is invalid")
    if f"/{repository}/actions/runs/{run_id}/" not in url:
        raise ReportError("scan job html_url does not belong to this workflow run")
    if "?" in url or "#" in url:
        raise ReportError("scan job html_url is invalid")
    return url


def validate_raw_job(raw, repository, run_id, attempt, workflow_sha):
    if not isinstance(raw, dict):
        raise ReportError("workflow job metadata is invalid")
    job_id = raw.get("id")
    name = raw.get("name")
    if type(job_id) is not int or job_id < 1 or job_id > 10**19 - 1:
        raise ReportError("workflow job id is invalid")
    if not isinstance(name, str) or len(name) > 200:
        raise ReportError("workflow job name is invalid")
    if not name.startswith("scan"):
        return None
    job_run_id = raw.get("run_id")
    job_attempt = raw.get("run_attempt")
    job_sha = raw.get("head_sha")
    status = raw.get("status")
    conclusion = raw.get("conclusion")
    if job_run_id != run_id or job_attempt != attempt:
        raise ReportError("workflow job run metadata does not match this run attempt")
    if job_sha != workflow_sha:
        raise ReportError("workflow job commit does not match this run")
    if status != "completed":
        raise ReportError("workflow scan job is not completed")
    if (
        not isinstance(conclusion, str)
        or conclusion not in {"success", "failure", "cancelled", "skipped", "timed_out", "neutral", "action_required"}
    ):
        raise ReportError("workflow job conclusion is invalid")
    html_url = parse_job_url(raw.get("html_url"), repository, run_id)
    return {
        "id": job_id,
        "name": name,
        "conclusion": conclusion,
        "html_url": html_url,
    }


def list_scan_jobs(client, repository, run_id, attempt, workflow_sha):
    validate_repository(repository)
    jobs = []
    seen_ids = set()
    fetched = 0
    page = 1
    total = None
    while True:
        if page > MAX_JOB_PAGES:
            raise ReportError("workflow job pages exceed the allowed bound")
        path = (
            f"repos/{repository}/actions/runs/{run_id}/attempts/{attempt}/jobs"
            f"?per_page=100&page={page}"
        )
        data = client.request_json("GET", path, max_bytes=MAX_JOBS_RESPONSE)
        if not isinstance(data, dict):
            raise ReportError("workflow jobs response is invalid")
        total_count = data.get("total_count")
        page_jobs = data.get("jobs")
        if type(total_count) is not int or total_count < 0 or total_count > MAX_JOBS:
            raise ReportError("workflow jobs total is invalid")
        if total is None:
            total = total_count
        elif total != total_count:
            raise ReportError("workflow jobs total changed during pagination")
        if not isinstance(page_jobs, list) or len(page_jobs) > 100:
            raise ReportError("workflow jobs page is invalid")
        for raw in page_jobs:
            fetched += 1
            job = validate_raw_job(raw, repository, run_id, attempt, workflow_sha)
            raw_id = raw.get("id") if isinstance(raw, dict) else None
            if type(raw_id) is int and raw_id in seen_ids:
                raise ReportError("workflow jobs response contains a duplicate job")
            if type(raw_id) is int:
                seen_ids.add(raw_id)
            if job is not None:
                jobs.append(job)
        if fetched >= total:
            break
        if not page_jobs:
            raise ReportError("workflow jobs pagination ended early")
        page += 1
    if fetched != total:
        raise ReportError("workflow jobs count does not match total")
    scan_jobs = {}
    for job in jobs:
        match = JOB_NAME_RE.fullmatch(job["name"])
        if match is None:
            raise ReportError("unexpected scan job name in workflow metadata")
        key = (match.group(1), match.group(2))
        if key in scan_jobs:
            raise ReportError("duplicate scan job metadata")
        scan_jobs[key] = ScanJob(key[0], key[1], job["id"], job["html_url"], job["conclusion"])
    return scan_jobs


def validate_issue(raw, repository):
    if not isinstance(raw, dict):
        raise ReportError("issue metadata is invalid")
    if "pull_request" in raw:
        return None
    author = raw.get("user")
    if not isinstance(author, dict):
        raise ReportError("issue author is missing or invalid")
    author_id = author.get("id")
    author_login = author.get("login")
    author_type = author.get("type")
    if (
        type(author_id) is not int
        or not isinstance(author_login, str)
        or not isinstance(author_type, str)
    ):
        raise ReportError("issue author is missing or invalid")
    if (author_id, author_login, author_type) != (
        GITHUB_ACTIONS_BOT_ID,
        GITHUB_ACTIONS_BOT_LOGIN,
        GITHUB_ACTIONS_BOT_TYPE,
    ):
        return None
    number = raw.get("number")
    state = raw.get("state")
    body = raw.get("body")
    labels = raw.get("labels")
    title = raw.get("title", "")
    if type(number) is not int or number < 1 or number > 10**19 - 1:
        raise ReportError("issue number is invalid")
    if not isinstance(state, str) or state not in {"open", "closed"}:
        raise ReportError("issue state is invalid")
    if body is None:
        body = ""
    if not isinstance(body, str) or len(body) > MAX_READ_BODY:
        raise ReportError("issue body is invalid or too large")
    if not isinstance(title, str) or len(title) > 500:
        raise ReportError("issue title is invalid")
    if not isinstance(labels, list) or len(labels) > MAX_LABELS:
        raise ReportError("issue labels are invalid")
    names = set()
    for label in labels:
        if not isinstance(label, dict):
            raise ReportError("issue label is invalid")
        name = label.get("name")
        if not isinstance(name, str) or len(name) > 200:
            raise ReportError("issue label name is invalid")
        names.add(name)
    return Issue(number, state, body, frozenset(names), title)


def list_issues(client, repository):
    validate_repository(repository)
    issues = []
    seen = set()
    creator = quote(GITHUB_ACTIONS_BOT_LOGIN, safe="")
    page = 1
    while True:
        if page > MAX_ISSUE_PAGES:
            raise ReportError("issue pages exceed the allowed bound")
        path = (
            f"repos/{repository}/issues?state=all&creator={creator}"
            f"&per_page=100&page={page}"
        )
        data = client.request_json("GET", path, max_bytes=MAX_ISSUE_RESPONSE)
        if not isinstance(data, list):
            raise ReportError("issues response is invalid")
        if not data:
            break
        for raw in data:
            issue = validate_issue(raw, repository)
            if issue is None:
                continue
            if issue.number in seen:
                raise ReportError("issues response contains a duplicate issue")
            seen.add(issue.number)
            issues.append(issue)
        if len(data) < 100:
            break
        page += 1
    return issues


def validate_comment(raw, repository):
    if not isinstance(raw, dict):
        raise ReportError("issue comment metadata is invalid")
    author = raw.get("user")
    if not isinstance(author, dict):
        raise ReportError("issue comment author is missing or invalid")
    author_id = author.get("id")
    author_login = author.get("login")
    author_type = author.get("type")
    if (
        type(author_id) is not int
        or not isinstance(author_login, str)
        or not isinstance(author_type, str)
    ):
        raise ReportError("issue comment author is missing or invalid")
    if (author_id, author_login, author_type) != (
        GITHUB_ACTIONS_BOT_ID,
        GITHUB_ACTIONS_BOT_LOGIN,
        GITHUB_ACTIONS_BOT_TYPE,
    ):
        return None
    comment_id = raw.get("id")
    body = raw.get("body")
    if type(comment_id) is not int or comment_id < 1 or comment_id > 10**19 - 1:
        raise ReportError("issue comment id is invalid")
    if not isinstance(body, str) or len(body) > MAX_READ_BODY:
        raise ReportError("issue comment body is invalid or too large")
    return comment_id, body


def list_comments(client, repository, issue_number):
    validate_repository(repository)
    if type(issue_number) is not int or issue_number < 1 or issue_number > 10**19 - 1:
        raise ReportError("issue number is invalid")
    comments = []
    seen = set()
    page = 1
    while True:
        if page > MAX_COMMENT_PAGES:
            raise ReportError("comment pages exceed the allowed bound")
        path = (
            f"repos/{repository}/issues/{issue_number}/comments"
            f"?per_page={COMMENT_PAGE_SIZE}&page={page}"
        )
        data = client.request_json(
            "GET", path, max_bytes=MAX_COMMENT_RESPONSE, jq=COMMENT_LIST_JQ
        )
        if not isinstance(data, list) or len(data) > COMMENT_PAGE_SIZE:
            raise ReportError("issue comments response is invalid")
        if not data:
            break
        for raw in data:
            comment = validate_comment(raw, repository)
            if comment is None:
                continue
            comment_id, body = comment
            if comment_id in seen:
                raise ReportError("issue comments response contains a duplicate comment")
            seen.add(comment_id)
            comments.append((comment_id, body))
        if len(data) < COMMENT_PAGE_SIZE:
            break
        page += 1
    return comments


def status_comment_records(client, repository, branch, issue_number):
    comments = list_comments(client, repository, issue_number)
    start = status_start_marker(branch)
    end = status_end_marker(branch)
    matches = []
    for comment_id, body in comments:
        if start not in body and end not in body:
            continue
        state = parse_status_state(body, branch)
        matches.append((comment_id, state))
    return matches


def issue_status_comment(client, repository, branch, issue):
    matches = status_comment_records(client, repository, branch, issue.number)
    if len(matches) > 1:
        raise ReportError("multiple status comments match the branch marker")
    if not matches:
        return None, None
    return matches[0]


def matching_issue_creations(issues, branch, state):
    matches = []
    for issue in issues:
        if start_marker(branch) not in issue.body:
            continue
        creation_state = parse_issue_state(issue.body, branch)
        if creation_state == state:
            matches.append(issue)
    return matches


def reconcile_issue_fence(client, repository, branch, fence, issues):
    matches = matching_issue_creations(issues, branch, fence.state)
    if len(matches) > 1:
        raise ReportError("unresolved create fence matches multiple issues")
    if not matches:
        raise ReportError("unresolved create fence has no matching issue")
    release_create_fence(client, repository, issue_fence_label(branch), fence)
    return matches[0]


def reconcile_status_fence(client, repository, branch, issue_number, fence):
    matches = status_comment_records(client, repository, branch, issue_number)
    if len(matches) > 1:
        raise ReportError("multiple status comments match the branch marker")
    if not matches or matches[0][1] != fence.state:
        raise ReportError("unresolved create fence has no matching status comment")
    comment_id, state = matches[0]
    release_create_fence(client, repository, status_fence_label(branch, issue_number), fence)
    return comment_id, state


def reconcile_update_fence(client, repository, branch, issue_number, fence):
    if fence.origin != "update":
        raise ReportError("update fence marker is invalid")
    matches = status_comment_records(client, repository, branch, issue_number)
    if len(matches) > 1:
        raise ReportError("multiple status comments match the branch marker")
    if not matches or matches[0][1] != fence.state:
        raise ReportError("unresolved update fence has no matching status comment")
    comment_id, state = matches[0]
    release_create_fence(client, repository, update_fence_label(branch, issue_number), fence)
    return comment_id, state


def read_issue(client, repository, number):
    validate_repository(repository)
    if type(number) is not int or number < 1 or number > 10**19 - 1:
        raise ReportError("issue number is invalid")
    raw = client.request_json(
        "GET", f"repos/{repository}/issues/{number}", max_bytes=MAX_ISSUE_RESPONSE
    )
    issue = validate_issue(raw, repository)
    if issue is None:
        raise ReportError("issue is not owned by the workflow bot")
    if issue.number != number:
        raise ReportError("issue response number does not match")
    return issue


def ensure_label(client, repository):
    try:
        data = client.request_json(
            "GET", f"repos/{repository}/labels/{LABEL}", max_bytes=MAX_PAYLOAD_RESPONSE
        )
        if not isinstance(data, dict) or data.get("name") != LABEL:
            raise ReportError("stable issue label response is invalid")
        return
    except GhError as exc:
        if not exc.is_not_found():
            raise ReportError("cannot read stable issue label") from None
    try:
        data = client.request_json(
            "POST",
            f"repos/{repository}/labels",
            {"name": LABEL, "color": LABEL_COLOR, "description": LABEL_DESCRIPTION},
            max_bytes=MAX_PAYLOAD_RESPONSE,
        )
        if not isinstance(data, dict) or data.get("name") != LABEL:
            raise ReportError("stable issue label creation response is invalid")
    except GhError as exc:
        if not exc.is_conflict():
            raise ReportError("cannot create stable issue label") from None
        data = client.request_json(
            "GET", f"repos/{repository}/labels/{LABEL}", max_bytes=MAX_PAYLOAD_RESPONSE
        )
        if not isinstance(data, dict) or data.get("name") != LABEL:
            raise ReportError("stable issue label response is invalid")


def create_issue(
    client,
    repository,
    branch,
    failures,
    current,
    workflow_sha,
    workflow_ref,
    server_url,
):
    ensure_label(client, repository)
    fence_name = issue_fence_label(branch)
    body = managed_block(
        branch,
        current.run_id,
        current.run_number,
        current.run_attempt,
        workflow_sha,
        workflow_ref,
        repository,
        server_url,
        failures,
    )
    title = f"Weekly vulnerability scan report on {branch}"
    for _ in range(2):
        acquired, fence = acquire_create_fence(
            client, repository, fence_name, "issue", current
        )
        if acquired:
            break
        issues = list_issues(client, repository)
        issue = reconcile_issue_fence(client, repository, branch, fence, issues)
        if fence.state == current:
            return "unchanged", issue.number if issue.state == "open" else None
        if state_precedes(current, fence.state):
            return "stale", None
    else:
        raise ReportError("create fence changed during reporting")
    response = client.request_json(
        "POST",
        f"repos/{repository}/issues",
        {"title": title, "body": body, "labels": [LABEL]},
        max_bytes=MAX_ISSUE_RESPONSE,
    )
    if not isinstance(response, dict):
        raise ReportError("issue creation response is invalid")
    number = response.get("number")
    if type(number) is not int or number < 1 or number > 10**19 - 1:
        raise ReportError("issue creation response is invalid")
    fresh = read_issue(client, repository, number)
    if parse_issue_state(fresh.body, branch) != current:
        raise ReportError("issue creation state is not observed")
    release_create_fence(client, repository, fence_name, fence)
    return "created", number


def patch_status_comment(
    client,
    repository,
    branch,
    issue_number,
    comment_id,
    body,
    current,
):
    fence_name = update_fence_label(branch, issue_number)
    for _ in range(2):
        acquired, fence = acquire_create_fence(
            client, repository, fence_name, "update", current
        )
        if acquired:
            break
        comment_id, comment_state = reconcile_update_fence(
            client, repository, branch, issue_number, fence
        )
        if comment_state == current:
            return "unchanged"
        if state_precedes(current, comment_state):
            return "stale"
    else:
        raise ReportError("update fence changed during reporting")
    response = client.request_json(
        "PATCH",
        f"repos/{repository}/issues/comments/{comment_id}",
        {"body": body},
        max_bytes=MAX_ISSUE_RESPONSE,
    )
    if not isinstance(response, dict) or response.get("id") != comment_id:
        raise ReportError("status comment update response is invalid")
    records = status_comment_records(client, repository, branch, issue_number)
    if (
        len(records) != 1
        or records[0][0] != comment_id
        or records[0][1] != current
    ):
        raise ReportError("status comment update is not observed")
    release_create_fence(client, repository, fence_name, fence)
    return "updated"


def update_open_issue(
    client,
    repository,
    branch,
    issue,
    creation_state,
    status_comment_id,
    failures,
    current,
    workflow_sha,
    workflow_ref,
    server_url,
):
    fresh = read_issue(client, repository, issue.number)
    if parse_issue_state(fresh.body, branch) != creation_state:
        raise ReportError("issue creation state changed")
    if fresh.state == "closed":
        return create_issue(
            client,
            repository,
            branch,
            failures,
            current,
            workflow_sha,
            workflow_ref,
            server_url,
        )
    status_fence_name = None
    if status_comment_id is None:
        status_fence_name = status_fence_label(branch, fresh.number)
        existing = read_create_fence(client, repository, status_fence_name, "status")
        if existing is not None:
            comment_id, comment_state = reconcile_status_fence(
                client, repository, branch, fresh.number, existing
            )
            if comment_state == current:
                return "unchanged", fresh.number
            if state_precedes(current, comment_state):
                return "stale", None
            if state_precedes(comment_state, creation_state):
                raise ReportError("issue status comment state precedes issue creation")
            status_comment_id = comment_id
    if LABEL not in fresh.labels:
        ensure_label(client, repository)
        client.request_json(
            "POST",
            f"repos/{repository}/issues/{fresh.number}/labels",
            {"labels": [LABEL]},
            max_bytes=MAX_PAYLOAD_RESPONSE,
        )
    body = status_block(
        branch,
        current.run_id,
        current.run_number,
        current.run_attempt,
        workflow_sha,
        workflow_ref,
        repository,
        server_url,
        failures,
    )
    if status_comment_id is not None:
        action = patch_status_comment(
            client,
            repository,
            branch,
            fresh.number,
            status_comment_id,
            body,
            current,
        )
        if action == "unchanged":
            return "unchanged", fresh.number
        if action == "stale":
            return "stale", None
    else:
        acquired, fence = acquire_create_fence(
            client, repository, status_fence_name, "status", current
        )
        if acquired:
            response = client.request_json(
                "POST",
                f"repos/{repository}/issues/{fresh.number}/comments",
                {"body": body},
                max_bytes=MAX_ISSUE_RESPONSE,
            )
            if not isinstance(response, dict):
                raise ReportError("status comment creation response is invalid")
            comment_id = response.get("id")
            if type(comment_id) is not int or comment_id < 1 or comment_id > 10**19 - 1:
                raise ReportError("status comment creation response is invalid")
            records = status_comment_records(client, repository, branch, fresh.number)
            if (
                len(records) != 1
                or records[0][0] != comment_id
                or records[0][1] != current
            ):
                raise ReportError("status comment creation is not observed")
            release_create_fence(client, repository, status_fence_name, fence)
        else:
            comment_id, comment_state = reconcile_status_fence(
                client, repository, branch, fresh.number, fence
            )
            if comment_state == current:
                return "unchanged", fresh.number
            if state_precedes(current, comment_state):
                return "stale", None
            if state_precedes(comment_state, creation_state):
                raise ReportError("issue status comment state precedes issue creation")
            action = patch_status_comment(
                client,
                repository,
                branch,
                fresh.number,
                comment_id,
                body,
                current,
            )
            if action == "unchanged":
                return "unchanged", fresh.number
            if action == "stale":
                return "stale", None
    after = read_issue(client, repository, issue.number)
    if parse_issue_state(after.body, branch) != creation_state:
        raise ReportError("issue creation state changed")
    if after.state != "open":
        raise ReportError("issue closed during status update")
    return "updated", issue.number


def branch_records(matching):
    records = []
    for _, creation_state, _, status_state in matching:
        records.append(creation_state)
        if status_state is not None:
            records.append(status_state)
    return records


def validate_latest_records(records):
    latest = max(records, key=state_order) if records else None
    if latest is not None:
        if any(
            state_order(record) == state_order(latest) and record.run_id != latest.run_id
            for record in records
        ):
            raise ReportError("issue state run identity is ambiguous")
    return latest


def report_branch(
    client,
    repository,
    branch,
    failures,
    run_id,
    run_number,
    run_attempt,
    workflow_sha,
    workflow_ref,
    server_url,
):
    current = IssueState(
        run_id=run_id, run_number=run_number, run_attempt=run_attempt
    )
    issues = list_issues(client, repository)
    branch_issues = []
    for issue in issues:
        if start_marker(branch) not in issue.body:
            continue
        creation_state = parse_issue_state(issue.body, branch)
        branch_issues.append((issue, creation_state))
    resolved_updates = {}
    for issue, _ in branch_issues:
        update_fence = read_create_fence(
            client,
            repository,
            update_fence_label(branch, issue.number),
            "update",
        )
        if update_fence is not None:
            resolved_updates[issue.number] = reconcile_update_fence(
                client, repository, branch, issue.number, update_fence
            )
    issue_fence = read_create_fence(
        client, repository, issue_fence_label(branch), "issue"
    )
    if issue_fence is not None:
        reconcile_issue_fence(client, repository, branch, issue_fence, issues)
    matching = []
    for issue, creation_state in branch_issues:
        if issue.number in resolved_updates:
            status_comment_id, status_state = resolved_updates[issue.number]
        else:
            status_comment_id, status_state = issue_status_comment(
                client, repository, branch, issue
            )
        if status_state is not None and state_precedes(status_state, creation_state):
            raise ReportError("issue status comment state precedes issue creation")
        matching.append((issue, creation_state, status_comment_id, status_state))
    records = branch_records(matching)
    latest = validate_latest_records(records)
    open_matches = [entry for entry in matching if entry[0].state == "open"]
    if len(open_matches) > 1:
        raise ReportError("multiple open issues match the branch marker")
    target_index = None
    if open_matches:
        target_index = matching.index(open_matches[0])
    elif latest is not None:
        candidates = [
            index
            for index, entry in enumerate(matching)
            if entry[1] == latest or (entry[3] is not None and entry[3] == latest)
        ]
        if len(candidates) > 1:
            raise ReportError("issue state run identity is ambiguous")
        if candidates:
            target_index = candidates[0]
    if target_index is not None:
        target_issue = matching[target_index][0]
        fence_name = status_fence_label(branch, target_issue.number)
        status_fence = read_create_fence(client, repository, fence_name, "status")
        if status_fence is not None:
            comment_id, comment_state = reconcile_status_fence(
                client, repository, branch, target_issue.number, status_fence
            )
            creation_state = matching[target_index][1]
            if state_precedes(comment_state, creation_state):
                raise ReportError("issue status comment state precedes issue creation")
            matching[target_index] = (
                target_issue,
                creation_state,
                comment_id,
                comment_state,
            )
            records = branch_records(matching)
            latest = validate_latest_records(records)
            open_matches = [entry for entry in matching if entry[0].state == "open"]
            if len(open_matches) > 1:
                raise ReportError("multiple open issues match the branch marker")
    if latest is not None:
        if state_precedes(current, latest):
            return "stale", None
        if not state_precedes(latest, current):
            if current != latest:
                raise ReportError("issue state run identity is ambiguous")
            return "unchanged", open_matches[0][0].number if open_matches else None
    if open_matches:
        issue, creation_state, status_comment_id, status_state = open_matches[0]
        return update_open_issue(
            client,
            repository,
            branch,
            issue,
            creation_state,
            status_comment_id,
            failures,
            current,
            workflow_sha,
            workflow_ref,
            server_url,
        )
    return create_issue(
        client,
        repository,
        branch,
        failures,
        current,
        workflow_sha,
        workflow_ref,
        server_url,
    )

def controlled_report_error(exc):
    if isinstance(exc, GhError):
        return "GitHub API request failed"
    if isinstance(exc, (ReportError, InputError)):
        message = str(exc)
        if message and len(message) <= 300 and "\n" not in message and "\r" not in message:
            return message
    return "unexpected reporting failure"


def validate_report_context(
    repository, server_url, run_id, run_number, run_attempt, workflow_sha, workflow_ref, default_branch
):
    validate_repository(repository)
    if server_url != SERVER_URL:
        raise InputError("unexpected GitHub server URL")
    if not isinstance(run_id, str) or RUN_ID_RE.fullmatch(run_id) is None:
        raise InputError("run id is invalid")
    if not isinstance(run_number, str) or RUN_NUMBER_RE.fullmatch(run_number) is None:
        raise InputError("run number is invalid")
    if not isinstance(run_attempt, str) or ATTEMPT_RE.fullmatch(run_attempt) is None:
        raise InputError("run attempt is invalid")
    if not isinstance(workflow_sha, str) or SHA_RE.fullmatch(workflow_sha) is None:
        raise InputError("workflow commit is invalid")
    if not isinstance(default_branch, str) or BRANCH_NAME_RE.fullmatch(default_branch) is None:
        raise InputError("default branch is invalid")
    if workflow_ref != f"refs/heads/{default_branch}":
        raise InputError("workflow must run from the trusted default branch")
    if not REF_RE.fullmatch(workflow_ref):
        raise InputError("workflow ref is invalid")
    run_id_int = int(run_id)
    run_number_int = int(run_number)
    run_attempt_int = int(run_attempt)
    if run_id_int > 10**19 - 1 or run_number_int > 10**19 - 1:
        raise InputError("run id or run number is invalid")
    return run_id_int, run_number_int, run_attempt_int


def report_failures(
    client,
    *,
    outcomes_dir,
    repository,
    server_url,
    run_id,
    run_number,
    run_attempt,
    workflow_sha,
    workflow_ref,
    default_branch="main",
):
    run_id_int, run_number_int, attempt_int = validate_report_context(
        repository,
        server_url,
        run_id,
        run_number,
        run_attempt,
        workflow_sha,
        workflow_ref,
        default_branch,
    )
    metadata_entries = load_outcomes(outcomes_dir, repository, attempt_int)
    scan_jobs = list_scan_jobs(client, repository, run_id_int, attempt_int, workflow_sha)
    failures_by_branch = {}
    operational_by_branch = {}
    incomplete_by_branch = {}
    for channel in CHANNEL_ORDER:
        for component in COMPONENTS:
            key = (channel, component)
            job = scan_jobs.get(key)
            entry = metadata_entries.get(key)
            failures, operational = leg_failures(channel, component, job, entry)
            branch = CHANNELS[channel]
            if failures:
                failures_by_branch.setdefault(branch, []).extend(failures)
            elif operational:
                if job is None:
                    reason = f"{channel}/{component}: missing scan job in current attempt"
                elif entry is not None and entry[0] == "stale":
                    detail = entry[1] if isinstance(entry[1], str) else "stale scan result"
                    reason = f"{channel}/{component}: {detail}"
                else:
                    reason = f"{channel}/{component}: incomplete scan result"
                incomplete_by_branch.setdefault(branch, []).append(reason)
            if operational:
                operational_by_branch[branch] = True
    results = []
    for branch in BRANCH_ORDER:
        branch_failures = failures_by_branch.get(branch)
        branch_incomplete = incomplete_by_branch.get(branch, [])
        if not branch_failures:
            if branch_incomplete:
                results.append(
                    {
                        "branch": branch,
                        "action": "incomplete",
                        "issue": None,
                        "operational": True,
                        "reason": "; ".join(branch_incomplete),
                    }
                )
            continue
        try:
            action, number = report_branch(
                client,
                repository,
                branch,
                branch_failures,
                run_id_int,
                run_number_int,
                attempt_int,
                workflow_sha,
                workflow_ref,
                server_url,
            )
        except Exception as exc:
            results.append(
                {
                    "branch": branch,
                    "action": "error",
                    "issue": None,
                    "operational": True,
                    "error": controlled_report_error(exc),
                }
            )
            continue
        result = {
            "branch": branch,
            "action": action,
            "issue": number,
            "operational": bool(operational_by_branch.get(branch)) or bool(branch_incomplete),
        }
        if branch_incomplete:
            result["incomplete"] = True
            result["reason"] = "; ".join(branch_incomplete)
        results.append(result)
    return results



def report_command(args):
    client = GhClient()
    results = report_failures(
        client,
        outcomes_dir=args.outcomes,
        repository=args.repository,
        server_url=args.server_url,
        run_id=args.run_id,
        run_number=os.environ.get("GITHUB_RUN_NUMBER"),
        run_attempt=args.run_attempt,
        workflow_sha=args.workflow_sha,
        workflow_ref=args.workflow_ref,
        default_branch=args.default_branch,
    )
    failed = False
    for result in results:
        if "error" in result:
            failed = True
            print(
                f"{result['branch']}: reporter failure: {result['error']}",
                file=sys.stderr,
            )
            continue
        if result["action"] == "incomplete":
            failed = True
            print(
                f"{result['branch']}: incomplete: {result.get('reason', 'missing current scan results')}",
                file=sys.stderr,
            )
            continue
        if result.get("operational") or result.get("incomplete"):
            failed = True
        issue = result["issue"]
        issue_text = f" issue #{issue}" if issue is not None else ""
        print(f"{result['branch']}: {result['action']}{issue_text}")
        if result.get("incomplete"):
            print(
                f"{result['branch']}: incomplete: {result.get('reason', 'missing current scan results')}",
                file=sys.stderr,
            )
    return 1 if failed else 0
