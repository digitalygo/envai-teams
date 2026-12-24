import contextlib
import io
import json
import os
import stat
import sys
import tempfile
import unittest
from pathlib import Path
from types import SimpleNamespace
from unittest import mock

SCRIPTS = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(SCRIPTS))

import weekly_scan_common as common
import weekly_security_report as reporter
import weekly_vulnerability as vulnerability

REPO = "digitalygo/envai-teams"
SERVER_URL = "https://github.com"
WORKFLOW_SHA = "a" * 40
IMAGE_SHA = "b" * 40
DIGEST = "sha256:" + "d" * 64
VERSIONS = {"latest": "1.2.3", "beta": "1.2.3-beta.1", "alpha": "1.2.3-alpha.1"}
BRANCHES = {"latest": "main", "beta": "beta", "alpha": "alpha"}
SCAN_LEGS = [
    (channel, component)
    for channel in ("latest", "beta", "alpha")
    for component in ("control-plane", "execution-plane", "edge", "console")
]
BOT_AUTHOR = {"id": 41898282, "login": "github-actions[bot]", "type": "Bot"}
HUMAN_AUTHOR = {"id": 1001, "login": "public-user", "type": "User"}
EXPECTED_COMMENT_JQ = (
    '[.[] | if type != "object" then . else {id: .id, user: (if (.user | type) == "object" '
    'then {id: .user.id, login: .user.login, type: .user.type} else .user end), body: '
    '(if ((.user | type) == "object" and .user.id == 41898282 and .user.login == '
    '"github-actions[bot]" and .user.type == "Bot") then .body else null end)} end]'
)

FAKE_GH = '''#!/usr/bin/env python3
import json
import os
import re
import sys
from pathlib import Path
from urllib.parse import parse_qs, urlsplit

EXPECTED_DELETE_MUTATION = (
    "mutation DeleteFenceLabel($id: ID!) {"
    " deleteLabel(input: {id: $id}) { clientMutationId }"
    " }"
)
state_path = Path(os.environ["FAKE_GH_STATE"])
state = json.loads(state_path.read_text())
state.setdefault("requests", [])
state.setdefault("issues", [])
state.setdefault("comments", [])
state.setdefault("next_issue", 1)
state.setdefault("next_comment", 1)
state.setdefault("label_exists", False)
state.setdefault("labels", {})
state.setdefault("next_label_id", 1)
state.setdefault("next_label_node", 1)
state.setdefault("deferred_label_deletes", [])
state.setdefault("applied_deferred_label_deletes", [])
state.setdefault("graphql_delete_mode", None)
if state["label_exists"] and "weekly-security-scan" not in state["labels"]:
    state["labels"]["weekly-security-scan"] = {
        "id": 7000,
        "node_id": "LABEL_NODE_SECURITY",
        "name": "weekly-security-scan",
        "color": "b60205",
        "description": "Weekly vulnerability monitoring failures",
    }
state.setdefault("jobs", [])
state.setdefault("fail", [])
state.setdefault("lost_responses", [])
state.setdefault("hooks", [])
state.setdefault("deferred", [])
state.setdefault("release_deferred", False)

if state.pop("apply_deferred_label_deletes", False):
    for node_id in state.get("deferred_label_deletes", []):
        for label_name, label in list(state["labels"].items()):
            if label.get("node_id") == node_id:
                del state["labels"][label_name]
                if label_name == "weekly-security-scan":
                    state["label_exists"] = False
        state.setdefault("applied_deferred_label_deletes", []).append(node_id)
    state["deferred_label_deletes"] = []

args = sys.argv[1:]
if not args or args[0] != "api":
    print("expected gh api", file=sys.stderr)
    sys.exit(2)
method = "GET"
path = None
input_path = None
jq_expression = None
raw_fields = {}
index = 1
while index < len(args):
    if args[index] == "--method":
        method = args[index + 1]
        index += 2
    elif args[index] == "--input":
        input_path = args[index + 1]
        index += 2
    elif args[index] == "--jq":
        jq_expression = args[index + 1]
        index += 2
    elif args[index] in ("-f", "--raw-field", "-F", "--field"):
        key, separator, value = args[index + 1].partition("=")
        if not separator:
            print("invalid raw field", file=sys.stderr)
            sys.exit(2)
        raw_fields[key] = value
        index += 2
    elif args[index] in ("--header", "-H"):
        index += 2
    else:
        path = args[index]
        index += 1
if path == "graphql":
    method = "POST"
    payload = {
        "query": raw_fields.get("query"),
        "variables": {
            key: value for key, value in raw_fields.items() if key != "query"
        },
    }
else:
    payload = json.loads(Path(input_path).read_text()) if input_path else None
state["requests"].append({
    "method": method,
    "path": path,
    "payload": payload,
    "jq": jq_expression,
})

if state.get("release_deferred"):
    for item in state.get("deferred", []):
        if item["method"] == "PATCH" and "/issues/comments/" in item["path"]:
            comment_id = int(item["path"].rsplit("/", 1)[1])
            for comment in state["comments"]:
                if comment["id"] == comment_id:
                    comment["body"] = item["payload"].get("body", comment["body"])
    state["deferred"] = []
    state["release_deferred"] = False

def save():
    state_path.write_text(json.dumps(state))

def fail(status, text):
    save()
    print(text, file=sys.stderr)
    sys.exit(1)

def apply_lost_response():
    for failure in list(state["lost_responses"]):
        if failure["method"] == method and failure["path_contains"] in path:
            state["lost_responses"].remove(failure)
            save()
            print(failure.get("message", "HTTP 502: response lost"), file=sys.stderr)
            sys.exit(1)

def respond(value):
    apply_lost_response()
    save()
    print(json.dumps(value))
    sys.exit(0)

def respond_empty():
    apply_lost_response()
    save()
    sys.exit(0)

def find_issue(number):
    issue = next((item for item in state["issues"] if item["number"] == number), None)
    if issue is None:
        fail(1, "HTTP 404: Not Found")
    return issue

def run_hooks():
    for hook in list(state["hooks"]):
        if hook.get("method") and hook["method"] != method:
            continue
        if hook.get("path_contains") and hook["path_contains"] not in path:
            continue
        if hook.get("path_equals") and hook["path_equals"] != path:
            continue
        issue = find_issue(hook.get("issue", 1))
        if hook["action"] == "close":
            issue["state"] = "closed"
        state["hooks"].remove(hook)

for failure in state["fail"]:
    if failure["method"] == method and failure["path_contains"] in path:
        state["fail"].remove(failure)
        if failure.get("defer"):
            if path == "graphql":
                state["deferred_label_deletes"].append(payload["variables"]["id"])
            else:
                state["deferred"].append({
                    "method": method,
                    "path": path,
                    "payload": payload,
                })
        fail(failure.get("status", 1), failure.get("message", "HTTP 500: injected"))

run_hooks()

if path == "graphql":
    if method != "POST":
        fail(1, "unexpected graphql method")
    if payload.get("query") != EXPECTED_DELETE_MUTATION:
        fail(1, "unexpected graphql mutation")
    variables = payload.get("variables")
    if not isinstance(variables, dict) or set(variables) != {"id"}:
        fail(1, "unexpected graphql variables")
    node_id = variables["id"]
    if (
        not isinstance(node_id, str)
        or re.fullmatch(r"[A-Za-z0-9+/=_-]{1,255}", node_id) is None
    ):
        fail(1, "invalid graphql node id")
    mode = state.get("graphql_delete_mode")
    if mode == "forbidden_200":
        respond({
            "data": {"deleteLabel": None},
            "errors": [{"type": "FORBIDDEN", "message": "Resource not accessible"}],
        })
    if mode == "malformed_200":
        respond({"data": {}})
    if mode == "not_found_200":
        respond({
            "data": {"deleteLabel": None},
            "errors": [{"type": "NOT_FOUND", "message": "Could not resolve to a node"}],
        })
    if mode == "keep_label_200":
        respond({"data": {"deleteLabel": {"clientMutationId": None}}})
    if mode == "not_found_remove":
        for label_name, label in list(state["labels"].items()):
            if label.get("node_id") == node_id:
                del state["labels"][label_name]
                if label_name == "weekly-security-scan":
                    state["label_exists"] = False
                break
        respond({
            "data": {"deleteLabel": None},
            "errors": [{"type": "NOT_FOUND", "message": "Could not resolve to a node"}],
        })
    target_name = next((
        label_name for label_name, label in state["labels"].items()
        if label.get("node_id") == node_id
    ), None)
    if target_name is None:
        respond({
            "data": {"deleteLabel": None},
            "errors": [{
                "type": "NOT_FOUND",
                "message": "Could not resolve to a node with the global id of " + node_id,
            }],
        })
    del state["labels"][target_name]
    if target_name == "weekly-security-scan":
        state["label_exists"] = False
    state.setdefault("deleted_label_node_ids", []).append(node_id)
    respond({"data": {"deleteLabel": {"clientMutationId": None}}})

parts = urlsplit(path)
route = "/" + parts.path.lstrip("/")
query = parse_qs(parts.query)
prefix = "/repos/digitalygo/envai-teams"
if not route.startswith(prefix + "/"):
    fail(1, "unexpected repository")
rest = route[len(prefix):]

if rest.startswith("/labels/"):
    from urllib.parse import unquote
    label_name = unquote(rest[len("/labels/"):])
    if method == "GET":
        label = state["labels"].get(label_name)
        if label is None:
            fail(1, "HTTP 404: Not Found")
        respond(label)
    if method == "DELETE":
        fail(1, "REST label delete by name is forbidden")
if rest == "/labels" and method == "POST":
    label_name = payload.get("name")
    if not isinstance(label_name, str) or label_name in state["labels"]:
        fail(1, "HTTP 422: Validation Failed already exists")
    label = {
        "id": state["next_label_id"],
        "node_id": "LABEL_NODE_" + str(state["next_label_node"]),
        "name": label_name,
        "color": payload.get("color", "ededed"),
        "description": payload.get("description"),
    }
    state["next_label_id"] += 1
    state["next_label_node"] += 1
    state["labels"][label_name] = label
    if label_name == "weekly-security-scan":
        state["label_exists"] = True
    respond(label)

def issue_response(issue):
    return {
        "number": issue["number"],
        "state": issue["state"],
        "title": issue["title"],
        "body": issue["body"],
        "labels": [{"name": name} for name in issue["labels"]],
        "user": issue.get("user"),
    }

if rest == "/issues" and method == "GET":
    creator = query.get("creator", [""])[0]
    if creator != "github-actions[bot]":
        fail(1, "missing trusted creator filter")
    wanted = query.get("state", ["open"])[0]
    selected = [issue for issue in state["issues"] if wanted == "all" or issue["state"] == wanted]
    selected = [
        issue for issue in selected
        if issue.get("user", {}).get("login") == creator
    ]
    per_page = int(query.get("per_page", ["30"])[0])
    page = int(query.get("page", ["1"])[0])
    start = (page - 1) * per_page
    respond([issue_response(issue) for issue in selected[start:start + per_page]])
if rest == "/issues" and method == "POST":
    for label in payload.get("labels", []):
        if label == "weekly-security-scan" and "weekly-security-scan" not in state["labels"]:
            fail(1, "HTTP 422: Validation Failed Label does not exist")
    issue = {
        "number": state["next_issue"],
        "state": "open",
        "title": payload.get("title", ""),
        "body": payload.get("body", ""),
        "labels": list(payload.get("labels", [])),
        "user": {"id": 41898282, "login": "github-actions[bot]", "type": "Bot"},
    }
    state["next_issue"] += 1
    state["issues"].append(issue)
    respond(issue_response(issue))

def project_comment(comment):
    if not isinstance(comment, dict):
        return comment
    user = comment.get("user")
    if isinstance(user, dict):
        projected_user = {
            "id": user.get("id"),
            "login": user.get("login"),
            "type": user.get("type"),
        }
        is_bot = (
            user.get("id") == 41898282
            and user.get("login") == "github-actions[bot]"
            and user.get("type") == "Bot"
        )
    else:
        projected_user = user
        is_bot = False
    return {
        "id": comment.get("id"),
        "user": projected_user,
        "body": comment.get("body") if is_bot else None,
    }

def comment_response(comment):
    return {
        "id": comment["id"],
        "body": comment["body"],
        "user": comment["user"],
    }

if rest.startswith("/issues/comments/") and method == "PATCH":
    comment_id_text = rest[len("/issues/comments/"):]
    if not comment_id_text.isdigit():
        fail(1, "HTTP 404: Not Found")
    comment_id = int(comment_id_text)
    comment = next((item for item in state["comments"] if item["id"] == comment_id), None)
    if comment is None:
        fail(1, "HTTP 404: Not Found")
    comment["body"] = payload.get("body", comment["body"])
    respond(comment_response(comment))

if rest.startswith("/issues/"):
    tail = rest[len("/issues/"):]
    parts_for_issue = tail.split("/")
    if (
        len(parts_for_issue) == 2
        and parts_for_issue[0].isdigit()
        and parts_for_issue[1] == "comments"
    ):
        number = int(parts_for_issue[0])
        find_issue(number)
        if method == "GET":
            selected = [
                item for item in state["comments"]
                if item["issue_number"] == number
            ]
            per_page = int(query.get("per_page", ["30"])[0])
            page = int(query.get("page", ["1"])[0])
            start = (page - 1) * per_page
            page_items = selected[start:start + per_page]
            if jq_expression is not None:
                if jq_expression != os.environ.get("EXPECTED_COMMENT_JQ"):
                    fail(1, "unexpected comment projection")
                page_items = [project_comment(item) for item in page_items]
            respond(page_items)
        if method == "POST":
            comment = {
                "id": state["next_comment"],
                "issue_number": number,
                "body": payload.get("body", ""),
                "user": {"id": 41898282, "login": "github-actions[bot]", "type": "Bot"},
            }
            state["next_comment"] += 1
            state["comments"].append(comment)
            respond(comment_response(comment))
    if (
        len(parts_for_issue) == 2
        and parts_for_issue[0].isdigit()
        and parts_for_issue[1] == "labels"
        and method == "POST"
    ):
        number = int(parts_for_issue[0])
        issue = find_issue(number)
        for label in payload.get("labels", []):
            if label not in issue["labels"]:
                issue["labels"].append(label)
        respond([{"name": name} for name in issue["labels"]])
    if tail.isdigit() and method == "GET":
        respond(issue_response(find_issue(int(tail))))
    if tail.isdigit() and method == "PATCH":
        number = int(tail)
        issue = find_issue(number)
        for key in ("title", "body", "state"):
            if key in payload:
                issue[key] = payload[key]
        if "labels" in payload:
            issue["labels"] = list(payload["labels"])
        respond(issue_response(issue))

if rest.startswith("/actions/runs/") and rest.endswith("/jobs") and method == "GET":
    selected = state["jobs"]
    per_page = int(query.get("per_page", ["30"])[0])
    page = int(query.get("page", ["1"])[0])
    start = (page - 1) * per_page
    respond({
        "total_count": len(selected),
        "jobs": selected[start:start + per_page],
    })

fail(1, "unexpected fake gh request: " + method + " " + path)
'''


def resilience_metadata(channel, component, vulnerability=True):
    version = VERSIONS[channel]
    release = f"v{version}"
    image = f"ghcr.io/digitalygo/envai-teams-{component}"
    reference = f"{image}@{DIGEST}"
    return {
        "schema_version": 1,
        "branch": BRANCHES[channel],
        "channel": channel,
        "component": component,
        "artifact": f"{component}/linux-amd64",
        "image": image,
        "version": version,
        "release": release,
        "source_sha": IMAGE_SHA,
        "digest": DIGEST,
        "reference": reference,
        "outcome": "vulnerability" if vulnerability else "clean",
        "classification": "actionable-vulnerability" if vulnerability else "clean",
        "finding_count": 2 if vulnerability else 0,
        "actionable_count": 1 if vulnerability else 0,
    }


def write_resilience_outcomes(directory, attempt=1, affected=()):
    directory = Path(directory)
    directory.mkdir(parents=True, exist_ok=True)
    for path in list(directory.iterdir()):
        if path.name.startswith("weekly-outcome-"):
            path.unlink()
    for channel, component in SCAN_LEGS:
        value = resilience_metadata(
            channel, component, vulnerability=(channel, component) in affected
        )
        (directory / f"weekly-outcome-{channel}-{component}-attempt-{attempt}.json").write_text(
            json.dumps(value), encoding="utf-8"
        )


def scan_job(channel, component, job_id, *, run_id=100, attempt=1):
    return {
        "id": job_id,
        "run_id": run_id,
        "run_attempt": attempt,
        "head_sha": WORKFLOW_SHA,
        "name": f"scan ({channel}, {component})",
        "status": "completed",
        "conclusion": "failure",
        "html_url": f"https://github.com/{REPO}/actions/runs/{run_id}/job/{job_id}",
    }


def bot_issue(number, *, branch="main", run_id=100, run_number=None, attempt=1, state="open"):
    if run_number is None:
        run_number = run_id
    body = (
        f"<!-- weekly-vulnerability-scan:refs/heads/{branch} -->\n"
        f"<!-- weekly-vulnerability-scan-state: "
        f"{{\"run_attempt\":{attempt},\"run_id\":{run_id},\"run_number\":{run_number}}} -->\n"
        f"## Weekly failure\n\nAutomated summary.\n"
        f"<!-- /weekly-vulnerability-scan:refs/heads/{branch} -->\n"
    )
    return {
        "number": number,
        "state": state,
        "title": f"Weekly vulnerability scan failure on {branch}",
        "body": body,
        "labels": ["weekly-security-scan"],
        "user": dict(BOT_AUTHOR),
    }


def status_comment(
    comment_id,
    *,
    issue_number=1,
    branch="main",
    run_id=100,
    run_number=None,
    attempt=1,
    author=None,
):
    if run_number is None:
        run_number = run_id
    body = (
        f"<!-- weekly-vulnerability-scan-status:refs/heads/{branch} -->\n"
        f"<!-- weekly-vulnerability-scan-state: "
        f"{{\"run_attempt\":{attempt},\"run_id\":{run_id},\"run_number\":{run_number}}} -->\n"
        f"## Weekly failure status\n\nAutomated summary.\n"
        f"<!-- /weekly-vulnerability-scan-status:refs/heads/{branch} -->\n"
    )
    return {
        "id": comment_id,
        "issue_number": issue_number,
        "body": body,
        "user": dict(author or BOT_AUTHOR),
    }


def human_comment(comment_id, body, *, issue_number=1, author=None):
    return {
        "id": comment_id,
        "issue_number": issue_number,
        "body": body,
        "user": dict(author or HUMAN_AUTHOR),
    }


class WeeklyIssueResilienceTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        fake_bin = self.root / "bin"
        fake_bin.mkdir()
        self.fake_bin = fake_bin
        gh = fake_bin / "gh"
        gh.write_text(FAKE_GH, encoding="utf-8")
        gh.chmod(gh.stat().st_mode | stat.S_IEXEC)
        self.state_path = self.root / "state.json"
        self.outcomes = self.root / "outcomes"
        self.outcomes.mkdir()

    def base_state(self, jobs=None):
        return {
            "requests": [],
            "issues": [],
            "comments": [],
            "next_issue": 1,
            "next_comment": 1,
            "label_exists": False,
            "jobs": list(jobs or []),
            "fail": [],
            "hooks": [],
        }

    def report_args(self, *, run_id="100", attempt="1"):
        return [
            "report",
            "--outcomes", str(self.outcomes),
            "--repository", REPO,
            "--server-url", SERVER_URL,
            "--run-id", run_id,
            "--run-attempt", attempt,
            "--workflow-sha", WORKFLOW_SHA,
            "--workflow-ref", "refs/heads/main",
            "--default-branch", "main",
        ]

    def prepare_scan_outcomes(self, state, args):
        run_id = int(args[args.index("--run-id") + 1])
        attempt = int(args[args.index("--run-attempt") + 1])
        jobs = state.setdefault("jobs", [])
        affected = set()
        covered = set()
        used_ids = set()
        next_id = 9000
        for job in jobs:
            if not isinstance(job, dict):
                continue
            if type(job.get("id")) is int:
                used_ids.add(job["id"])
            name = job.get("name")
            match = common.JOB_NAME_RE.fullmatch(name) if isinstance(name, str) else None
            if match is None:
                continue
            key = (match.group(1), match.group(2))
            covered.add(key)
            if not job.get("_baseline_clean"):
                affected.add(key)
            job["run_id"] = run_id
            job["run_attempt"] = attempt
            job["head_sha"] = WORKFLOW_SHA
            job["status"] = "completed"
            job["conclusion"] = "success"
            job["html_url"] = f"https://github.com/{REPO}/actions/runs/{run_id}/job/{job['id']}"
        next_id = max(used_ids, default=next_id - 1) + 1
        for channel, component in SCAN_LEGS:
            if (channel, component) in covered:
                continue
            jobs.append(scan_job(
                channel, component, next_id, run_id=run_id, attempt=attempt
            ))
            jobs[-1]["conclusion"] = "success"
            jobs[-1]["_baseline_clean"] = True
            next_id += 1
        write_resilience_outcomes(self.outcomes, attempt=attempt, affected=affected)
        return state

    def run_main(self, state, args):
        state = self.prepare_scan_outcomes(state, args)
        self.state_path.write_text(json.dumps(state), encoding="utf-8")
        run_number = args[args.index("--run-id") + 1]
        env = {
            "PATH": str(self.fake_bin) + os.pathsep + os.environ["PATH"],
            "GH_TOKEN": "fixture",
            "FAKE_GH_STATE": str(self.state_path),
            "GITHUB_RUN_NUMBER": run_number,
            "EXPECTED_COMMENT_JQ": EXPECTED_COMMENT_JQ,
        }
        out = io.StringIO()
        err = io.StringIO()
        with mock.patch.dict(os.environ, env, clear=True):
            with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
                code = vulnerability.main(args)
        return code, json.loads(self.state_path.read_text()), out.getvalue(), err.getvalue()

    def writes(self, state):
        return [
            request for request in state["requests"]
            if request["method"] in {"POST", "PATCH", "PUT", "DELETE"}
        ]

    def with_client(self, state, callback):
        self.state_path.write_text(json.dumps(state), encoding="utf-8")
        env = {
            "PATH": str(self.fake_bin) + os.pathsep + os.environ["PATH"],
            "GH_TOKEN": "fixture",
            "FAKE_GH_STATE": str(self.state_path),
            "EXPECTED_COMMENT_JQ": EXPECTED_COMMENT_JQ,
        }
        with mock.patch.dict(os.environ, env, clear=True):
            return callback(common.GhClient())

    def test_public_max_size_comments_do_not_exhaust_response_cap(self):
        state = self.base_state([scan_job("latest", "control-plane", 101, run_id=101)])
        state["label_exists"] = True
        state["issues"] = [bot_issue(1, run_id=100)]
        state["next_comment"] = 5001
        for index in range(70):
            state["comments"].append(
                human_comment(1000 + index, f"Human comment {index}: " + "x" * 60000)
            )
        state["comments"][0]["body"] = (
            reporter.status_start_marker("main")
            + "\n"
            + state["comments"][0]["body"]
            + "\n"
            + reporter.status_end_marker("main")
        )
        state["comments"].append(status_comment(5000, run_id=100))
        raw_size = sum(
            len(json.dumps(comment).encode("utf-8"))
            for comment in state["comments"]
        )
        self.assertGreater(raw_size, common.MAX_COMMENT_RESPONSE)
        before_humans = [dict(comment) for comment in state["comments"][:-1]]
        code, after, _, err = self.run_main(state, self.report_args(run_id="101"))
        self.assertEqual(code, 0, err)
        comment_gets = [
            request for request in after["requests"]
            if request["method"] == "GET" and "/issues/1/comments?" in request["path"]
        ]
        self.assertEqual(len(comment_gets), 16)
        self.assertEqual(
            [int(request["path"].split("&page=")[1]) for request in comment_gets],
            [1, 2, 3, 4, 5, 6, 7, 8] * 2,
        )
        self.assertTrue(all("per_page=10" in request["path"] for request in comment_gets))
        self.assertTrue(all(request["jq"] == EXPECTED_COMMENT_JQ for request in comment_gets))
        self.assertEqual(len(after["comments"]), 71)
        self.assertEqual(after["comments"][:-1], before_humans)
        self.assertIn('"run_id":101', after["comments"][-1]["body"])
        self.assertEqual(
            [(item["method"], item["path"]) for item in self.writes(after)],
            [
                ("POST", f"repos/{REPO}/labels"),
                ("PATCH", f"repos/{REPO}/issues/comments/5000"),
                ("POST", "graphql"),
            ],
        )

    def test_branch_failure_isolation_continues_with_other_affected_branches(self):
        modes = ("closure", "malformed", "github")
        for mode in modes:
            with self.subTest(mode=mode):
                state = self.base_state([
                    scan_job("latest", "control-plane", 101, run_id=101),
                    scan_job("beta", "edge", 102, run_id=101),
                ])
                state["label_exists"] = True
                if mode == "closure":
                    state["issues"] = [bot_issue(1, run_id=100)]
                    state["next_issue"] = 2
                    state["hooks"] = [{
                        "method": "POST",
                        "path_contains": "/issues/1/comments",
                        "action": "close",
                        "issue": 1,
                    }]
                    expected_error = "closed during status update"
                elif mode == "malformed":
                    malformed = bot_issue(1, run_id=100)
                    malformed["body"] = malformed["body"].replace(
                        "<!-- /weekly-vulnerability-scan:refs/heads/main -->", ""
                    ) + "\nPUBLIC_UNTRUSTED_TEXT\n"
                    state["issues"] = [malformed]
                    state["next_issue"] = 2
                    expected_error = "managed block is malformed"
                else:
                    state["fail"] = [{
                        "method": "GET",
                        "path_contains": "/issues?",
                        "status": 1,
                        "message": "HTTP 500: fixture-secret-marker",
                    }]
                    expected_error = "GitHub API request failed"
                code, after, out, err = self.run_main(state, self.report_args(run_id="101"))
                self.assertEqual(code, 1)
                combined = out + err
                self.assertIn("main: reporter failure:", err)
                self.assertIn(expected_error, err)
                self.assertNotIn("beta: reporter failure:", err)
                self.assertNotIn("fixture-secret-marker", combined)
                self.assertNotIn("PUBLIC_UNTRUSTED_TEXT", combined)
                beta_issues = [
                    issue for issue in after["issues"]
                    if "refs/heads/beta" in issue["body"]
                ]
                self.assertEqual(len(beta_issues), 1)
                self.assertIn('"run_id":101', beta_issues[0]["body"])
                self.assertIn(f"beta: created issue #{beta_issues[0]['number']}", out)
                self.assertNotIn("alpha: reporter failure:", err)

    def test_comment_projection_preserves_author_and_marker_gates(self):
        state = self.base_state([scan_job("latest", "control-plane", 101, run_id=101)])
        state["label_exists"] = True
        state["issues"] = [bot_issue(1, run_id=100)]
        state["next_comment"] = 5003
        human_marker = status_comment(5001, run_id=999, author=HUMAN_AUTHOR)
        forged = status_comment(
            5002,
            run_id=999,
            author={"id": HUMAN_AUTHOR["id"], "login": BOT_AUTHOR["login"], "type": BOT_AUTHOR["type"]},
        )
        state["comments"] = [human_marker, forged]
        original_comments = json.loads(json.dumps(state["comments"]))
        code, trusted, out, err = self.run_main(state, self.report_args(run_id="101"))
        self.assertEqual(code, 0, err)
        self.assertEqual(trusted["comments"][:2], original_comments)
        self.assertEqual(len(trusted["comments"]), 3)
        self.assertEqual(trusted["comments"][2]["id"], 5003)
        self.assertEqual(trusted["comments"][2]["user"], BOT_AUTHOR)
        self.assertIn('"run_id":101', trusted["comments"][2]["body"])
        self.assertEqual(
            [(item["method"], item["path"]) for item in self.writes(trusted)],
            [
                ("POST", f"repos/{REPO}/labels"),
                ("POST", f"repos/{REPO}/issues/1/comments"),
                ("POST", "graphql"),
            ],
        )
        cases = (
            (
                "missing_author",
                [{"id": 5001, "issue_number": 1, "body": "Human comment.", "user": None}],
                "comment author",
            ),
            (
                "malformed_marker",
                [
                    {
                        **status_comment(5001, run_id=100),
                        "body": status_comment(5001, run_id=100)["body"].replace(
                            reporter.status_end_marker("main"), ""
                        ),
                    }
                ],
                "malformed",
            ),
            (
                "duplicate_status",
                [
                    status_comment(5001, run_id=100),
                    status_comment(5002, run_id=100),
                ],
                "multiple status comments",
            ),
        )
        for name, comments, expected in cases:
            with self.subTest(name=name):
                case_state = self.base_state([
                    scan_job("latest", "control-plane", 101, run_id=101)
                ])
                case_state["label_exists"] = True
                case_state["issues"] = [bot_issue(1, run_id=100)]
                case_state["comments"] = comments
                code, after, _, err = self.run_main(
                    case_state, self.report_args(run_id="101")
                )
                self.assertEqual(code, 1)
                self.assertIn(expected, err)
                self.assertEqual(self.writes(after), [])
                self.assertEqual(after["issues"][0], case_state["issues"][0])

    def test_lost_issue_creation_response_is_adopted_without_duplicate_create(self):
        state = self.base_state([scan_job("latest", "control-plane", 101, run_id=101)])
        state["lost_responses"] = [{
            "method": "POST",
            "path_contains": "/issues",
            "message": "HTTP 502: response lost",
        }]
        code, lost, _, err = self.run_main(state, self.report_args(run_id="101"))
        self.assertEqual(code, 1)
        self.assertEqual(len(lost["issues"]), 1)
        self.assertIn("weekly-fence-issue-main", lost["labels"])
        self.assertIn("weekly-fence-issue-main", [
            request["payload"]["name"]
            for request in lost["requests"]
            if request["method"] == "POST" and request["path"].endswith("/labels")
        ])
        lost["requests"] = []
        code, converged, out, err = self.run_main(lost, self.report_args(run_id="101"))
        self.assertEqual(code, 0, err)
        self.assertIn("main: unchanged issue #1", out)
        self.assertEqual(len(converged["issues"]), 1)
        self.assertNotIn("weekly-fence-issue-main", converged["labels"])
        self.assertEqual(
            [(item["method"], item["path"]) for item in self.writes(converged)],
            [("POST", "graphql")],
        )
        converged["requests"] = []
        code, repeated, out, err = self.run_main(converged, self.report_args(run_id="101"))
        self.assertEqual(code, 0, err)
        self.assertIn("main: unchanged issue #1", out)
        self.assertEqual(self.writes(repeated), [])
        self.assertEqual(len(repeated["issues"]), 1)

    def test_delayed_issue_creation_fails_closed_until_canonical_issue_is_observed(self):
        state = self.base_state([scan_job("latest", "control-plane", 101, run_id=101)])
        state["fail"] = [{
            "method": "POST",
            "path_contains": "/issues",
            "status": 1,
            "message": "HTTP 504: timeout",
        }]
        code, failed, _, err = self.run_main(state, self.report_args(run_id="101"))
        self.assertEqual(code, 1)
        self.assertEqual(failed["issues"], [])
        fence = failed["labels"]["weekly-fence-issue-main"]
        self.assertEqual(
            fence["description"],
            reporter.fence_description(
                "issue", common.IssueState(101, 101, 1)
            ),
        )
        failed["requests"] = []
        code, blocked, _, err = self.run_main(failed, self.report_args(run_id="101"))
        self.assertEqual(code, 1)
        self.assertIn("unresolved create fence has no matching issue", err)
        self.assertEqual(self.writes(blocked), [])
        self.assertEqual(blocked["issues"], [])
        self.assertIn("weekly-fence-issue-main", blocked["labels"])
        delayed = bot_issue(1, run_id=101)
        blocked["issues"] = [delayed]
        blocked["next_issue"] = 2
        code, recovered, out, err = self.run_main(blocked, self.report_args(run_id="101"))
        self.assertEqual(code, 0, err)
        self.assertIn("main: unchanged issue #1", out)
        self.assertEqual(len(recovered["issues"]), 1)
        self.assertEqual(recovered["issues"][0], delayed)
        self.assertNotIn("weekly-fence-issue-main", recovered["labels"])
        self.assertEqual(
            [(item["method"], item["path"]) for item in self.writes(recovered)],
            [("POST", "graphql")],
        )

    def test_lost_issue_creation_fence_response_never_sends_blind_issue_create(self):
        state = self.base_state([scan_job("latest", "control-plane", 101, run_id=101)])
        state["label_exists"] = True
        state["lost_responses"] = [{
            "method": "POST",
            "path_contains": "/labels",
            "message": "HTTP 502: response lost",
        }]
        code, lost, _, err = self.run_main(state, self.report_args(run_id="101"))
        self.assertEqual(code, 1)
        self.assertEqual(lost["issues"], [])
        self.assertIn("weekly-fence-issue-main", lost["labels"])
        self.assertFalse(any(
            item["method"] == "POST" and item["path"].endswith("/issues")
            for item in lost["requests"]
        ))
        lost["requests"] = []
        code, blocked, _, err = self.run_main(lost, self.report_args(run_id="101"))
        self.assertEqual(code, 1)
        self.assertIn("unresolved create fence has no matching issue", err)
        self.assertEqual(blocked["issues"], [])
        self.assertEqual(self.writes(blocked), [])
        self.assertIn("weekly-fence-issue-main", blocked["labels"])

    def test_lost_initial_status_comment_response_is_adopted_without_duplicate_comment(self):
        state = self.base_state([scan_job("latest", "control-plane", 101, run_id=101)])
        state["label_exists"] = True
        state["issues"] = [bot_issue(1, run_id=100)]
        state["lost_responses"] = [{
            "method": "POST",
            "path_contains": "/issues/1/comments",
            "message": "HTTP 502: response lost",
        }]
        code, lost, _, err = self.run_main(state, self.report_args(run_id="101"))
        self.assertEqual(code, 1)
        self.assertEqual(len(lost["comments"]), 1)
        fence_label = "weekly-fence-status-main-1"
        self.assertEqual(
            lost["labels"][fence_label]["description"],
            reporter.fence_description(
                "status", common.IssueState(101, 101, 1)
            ),
        )
        lost["requests"] = []
        code, converged, out, err = self.run_main(lost, self.report_args(run_id="101"))
        self.assertEqual(code, 0, err)
        self.assertIn("main: unchanged issue #1", out)
        self.assertEqual(len(converged["comments"]), 1)
        self.assertNotIn(fence_label, converged["labels"])
        self.assertEqual(
            [(item["method"], item["path"]) for item in self.writes(converged)],
            [("POST", "graphql")],
        )
        converged["requests"] = []
        code, repeated, _, err = self.run_main(converged, self.report_args(run_id="101"))
        self.assertEqual(code, 0, err)
        self.assertEqual(self.writes(repeated), [])
        self.assertEqual(len(repeated["comments"]), 1)

    def test_delayed_initial_status_comment_fails_closed_until_canonical_comment_is_observed(self):
        state = self.base_state([scan_job("latest", "control-plane", 101, run_id=101)])
        state["label_exists"] = True
        state["issues"] = [bot_issue(1, run_id=100)]
        state["fail"] = [{
            "method": "POST",
            "path_contains": "/issues/1/comments",
            "status": 1,
            "message": "HTTP 504: timeout",
        }]
        code, failed, _, err = self.run_main(state, self.report_args(run_id="101"))
        self.assertEqual(code, 1)
        self.assertEqual(failed["comments"], [])
        fence_label = "weekly-fence-status-main-1"
        self.assertIn(fence_label, failed["labels"])
        failed["requests"] = []
        code, blocked, _, err = self.run_main(failed, self.report_args(run_id="101"))
        self.assertEqual(code, 1)
        self.assertIn("unresolved create fence has no matching status comment", err)
        self.assertEqual(self.writes(blocked), [])
        self.assertEqual(blocked["comments"], [])
        self.assertIn(fence_label, blocked["labels"])
        delayed = status_comment(5000, issue_number=1, run_id=101)
        blocked["comments"] = [delayed]
        blocked["next_comment"] = 5001
        code, recovered, out, err = self.run_main(blocked, self.report_args(run_id="101"))
        self.assertEqual(code, 0, err)
        self.assertIn("main: unchanged issue #1", out)
        self.assertEqual(recovered["comments"], [delayed])
        self.assertNotIn(fence_label, recovered["labels"])
        self.assertEqual(
            [(item["method"], item["path"]) for item in self.writes(recovered)],
            [("POST", "graphql")],
        )

    def test_malformed_or_non_authoritative_create_fences_fail_closed(self):
        cases = []
        malformed = self.base_state([scan_job("latest", "control-plane", 101, run_id=101)])
        malformed["label_exists"] = True
        malformed["labels"] = {
            "weekly-fence-issue-main": {
                "node_id": "LABEL_NODE_OLD_1",
                "name": "weekly-fence-issue-main",
                "color": "b60205",
                "description": "wvf1:issue:not-hex:6:1",
            }
        }
        cases.append(("malformed", malformed, "create fence marker is invalid"))
        wrong_origin = self.base_state([scan_job("latest", "control-plane", 101, run_id=101)])
        wrong_origin["label_exists"] = True
        wrong_origin["labels"] = {
            "weekly-fence-issue-main": {
                "node_id": "LABEL_NODE_OLD_1",
                "name": "weekly-fence-issue-main",
                "color": "b60205",
                "description": reporter.fence_description(
                    "status", common.IssueState(101, 101, 1)
                ),
            }
        }
        cases.append(("wrong_origin", wrong_origin, "create fence marker is invalid"))
        foreign = self.base_state([scan_job("latest", "control-plane", 101, run_id=101)])
        foreign["label_exists"] = True
        foreign_issue = bot_issue(1, run_id=101)
        foreign_issue["user"] = dict(HUMAN_AUTHOR)
        foreign["issues"] = [foreign_issue]
        foreign["labels"] = {
            "weekly-fence-issue-main": {
                "node_id": "LABEL_NODE_OLD_1",
                "name": "weekly-fence-issue-main",
                "color": "b60205",
                "description": reporter.fence_description(
                    "issue", common.IssueState(101, 101, 1)
                ),
            }
        }
        cases.append(("foreign", foreign, "unresolved create fence has no matching issue"))
        for name, state, expected in cases:
            with self.subTest(name=name):
                before = json.loads(json.dumps(state))
                code, after, _, err = self.run_main(
                    state, self.report_args(run_id="101")
                )
                self.assertEqual(code, 1)
                self.assertIn(expected, err)
                self.assertEqual(self.writes(after), [])
                self.assertEqual(after["issues"], before["issues"])
                self.assertEqual(after["comments"], before["comments"])
                self.assertIn("weekly-fence-issue-main", after["labels"])


    def test_delayed_update_fails_closed_and_newest_records_after_reconciliation(self):
        state = self.base_state([
            scan_job("latest", "control-plane", 102, run_id=102)
        ])
        state["label_exists"] = True
        state["issues"] = [bot_issue(1, run_id=100)]
        state["comments"] = [status_comment(5000, issue_number=1, run_id=101)]
        state["next_comment"] = 5001
        state["fail"] = [{
            "method": "PATCH",
            "path_contains": "/issues/comments/",
            "status": 1,
            "message": "HTTP 504: timeout",
            "defer": True,
        }]
        code, failed, _, err = self.run_main(state, self.report_args(run_id="102"))
        self.assertEqual(code, 1)
        self.assertIn("GitHub API request failed", err)
        fence_label = "weekly-fence-update-main-1"
        self.assertEqual(
            failed["labels"][fence_label]["description"],
            reporter.fence_description(
                "update", common.IssueState(102, 102, 1)
            ),
        )
        self.assertEqual(len(failed["deferred"]), 1)
        self.assertEqual(failed["comments"][0], status_comment(5000, run_id=101))
        self.assertEqual(
            [(item["method"], item["path"]) for item in self.writes(failed)],
            [
                ("POST", f"repos/{REPO}/labels"),
                ("PATCH", f"repos/{REPO}/issues/comments/5000"),
            ],
        )
        failed["requests"] = []
        failed["jobs"] = [scan_job("latest", "control-plane", 103, run_id=103)]
        code, blocked, _, err = self.run_main(failed, self.report_args(run_id="103"))
        self.assertEqual(code, 1)
        self.assertIn("unresolved update fence has no matching status comment", err)
        self.assertEqual(self.writes(blocked), [])
        self.assertEqual(blocked["comments"], [status_comment(5000, run_id=101)])
        self.assertIn(fence_label, blocked["labels"])
        self.assertEqual(len(blocked["deferred"]), 1)
        blocked["requests"] = []
        blocked["release_deferred"] = True
        code, updated, out, err = self.run_main(blocked, self.report_args(run_id="103"))
        self.assertEqual(code, 0, err)
        self.assertIn("main: updated issue #1", out)
        self.assertIn('"run_id":103', updated["comments"][0]["body"])
        self.assertNotIn(fence_label, updated["labels"])
        self.assertEqual(
            [(item["method"], item["path"]) for item in self.writes(updated)],
            [
                ("POST", "graphql"),
                ("POST", f"repos/{REPO}/labels"),
                ("PATCH", f"repos/{REPO}/issues/comments/5000"),
                ("POST", "graphql"),
            ],
        )
        created = [
            request for request in updated["requests"]
            if request["method"] == "POST"
            and request["path"] == f"repos/{REPO}/labels"
            and request["payload"]["name"] == fence_label
        ]
        self.assertEqual(len(created), 1)
        self.assertEqual(
            created[0]["payload"]["description"],
            reporter.fence_description(
                "update", common.IssueState(103, 103, 1)
            ),
        )

    def test_lost_successful_patch_response_retains_update_fence_until_observed(self):
        state = self.base_state([
            scan_job("latest", "control-plane", 101, run_id=101)
        ])
        state["label_exists"] = True
        state["issues"] = [bot_issue(1, run_id=100)]
        state["comments"] = [status_comment(5000, issue_number=1, run_id=100)]
        state["lost_responses"] = [{
            "method": "PATCH",
            "path_contains": "/issues/comments/",
            "message": "HTTP 502: response lost",
        }]
        code, lost, _, err = self.run_main(state, self.report_args(run_id="101"))
        self.assertEqual(code, 1)
        self.assertIn('"run_id":101', lost["comments"][0]["body"])
        fence_label = "weekly-fence-update-main-1"
        self.assertEqual(
            lost["labels"][fence_label]["description"],
            reporter.fence_description(
                "update", common.IssueState(101, 101, 1)
            ),
        )
        self.assertEqual(
            [(item["method"], item["path"]) for item in self.writes(lost)],
            [
                ("POST", f"repos/{REPO}/labels"),
                ("PATCH", f"repos/{REPO}/issues/comments/5000"),
            ],
        )
        lost["requests"] = []
        code, converged, out, err = self.run_main(lost, self.report_args(run_id="101"))
        self.assertEqual(code, 0, err)
        self.assertIn("main: unchanged issue #1", out)
        self.assertEqual(len(converged["comments"]), 1)
        self.assertIn('"run_id":101', converged["comments"][0]["body"])
        self.assertNotIn(fence_label, converged["labels"])
        self.assertEqual(
            [(item["method"], item["path"]) for item in self.writes(converged)],
            [("POST", "graphql")],
        )
        self.assertFalse(any(
            request["method"] == "PATCH" and "/issues/comments/" in request["path"]
            for request in converged["requests"]
        ))
        converged["requests"] = []
        code, repeated, out, err = self.run_main(
            converged, self.report_args(run_id="101")
        )
        self.assertEqual(code, 0, err)
        self.assertEqual(self.writes(repeated), [])
        self.assertEqual(len(repeated["comments"]), 1)

    def test_failed_update_fence_requires_manual_confirmation_before_retry(self):
        state = self.base_state([
            scan_job("latest", "control-plane", 101, run_id=101)
        ])
        state["label_exists"] = True
        state["issues"] = [bot_issue(1, run_id=100)]
        state["comments"] = [status_comment(5000, issue_number=1, run_id=100)]
        state["fail"] = [{
            "method": "PATCH",
            "path_contains": "/issues/comments/",
            "status": 1,
            "message": "HTTP 504: timeout",
        }]
        code, failed, _, err = self.run_main(state, self.report_args(run_id="101"))
        self.assertEqual(code, 1)
        fence_label = "weekly-fence-update-main-1"
        self.assertIn(fence_label, failed["labels"])
        self.assertEqual(failed["comments"][0], status_comment(5000, run_id=100))
        failed["requests"] = []
        code, blocked, _, err = self.run_main(failed, self.report_args(run_id="101"))
        self.assertEqual(code, 1)
        self.assertIn("unresolved update fence has no matching status comment", err)
        self.assertEqual(self.writes(blocked), [])
        self.assertIn(fence_label, blocked["labels"])
        del blocked["labels"][fence_label]
        blocked["requests"] = []
        code, recovered, out, err = self.run_main(
            blocked, self.report_args(run_id="101")
        )
        self.assertEqual(code, 0, err)
        self.assertIn("main: updated issue #1", out)
        self.assertIn('"run_id":101', recovered["comments"][0]["body"])
        self.assertNotIn(fence_label, recovered["labels"])
        self.assertEqual(
            [(item["method"], item["path"]) for item in self.writes(recovered)],
            [
                ("POST", f"repos/{REPO}/labels"),
                ("PATCH", f"repos/{REPO}/issues/comments/5000"),
                ("POST", "graphql"),
            ],
        )

    def test_pending_update_to_closed_issue_blocks_rollover_until_reconciled(self):
        state = self.base_state([
            scan_job("latest", "control-plane", 104, run_id=104)
        ])
        state["label_exists"] = True
        closed_issue = bot_issue(1, run_id=100)
        closed_issue["body"] += "\nHuman remediation note.\n"
        state["issues"] = [closed_issue]
        state["next_issue"] = 2
        state["comments"] = [
            human_comment(4000, "Human note before closure.", issue_number=1),
            status_comment(5000, issue_number=1, run_id=101),
        ]
        state["next_comment"] = 5001
        state["fail"] = [{
            "method": "PATCH",
            "path_contains": "/issues/comments/",
            "status": 1,
            "message": "HTTP 504: timeout",
            "defer": True,
        }]
        code, failed, _, err = self.run_main(state, self.report_args(run_id="104"))
        self.assertEqual(code, 1)
        fence_label = "weekly-fence-update-main-1"
        self.assertEqual(
            failed["labels"][fence_label]["description"],
            reporter.fence_description(
                "update", common.IssueState(104, 104, 1)
            ),
        )
        failed["issues"][0]["state"] = "closed"
        failed["jobs"] = [scan_job("latest", "control-plane", 102, run_id=102)]
        failed["requests"] = []
        code, blocked, _, err = self.run_main(failed, self.report_args(run_id="102"))
        self.assertEqual(code, 1)
        self.assertIn("unresolved update fence has no matching status comment", err)
        self.assertEqual(self.writes(blocked), [])
        self.assertEqual(len(blocked["issues"]), 1)
        self.assertEqual(blocked["issues"][0]["state"], "closed")
        self.assertIn(fence_label, blocked["labels"])
        blocked["requests"] = []
        blocked["release_deferred"] = True
        code, stale, out, err = self.run_main(blocked, self.report_args(run_id="102"))
        self.assertEqual(code, 0, err)
        self.assertIn("main: stale", out)
        self.assertEqual(
            [(item["method"], item["path"]) for item in self.writes(stale)],
            [("POST", "graphql")],
        )
        self.assertEqual(len(stale["issues"]), 1)
        self.assertEqual(stale["issues"][0]["state"], "closed")
        self.assertIn("Human remediation note.", stale["issues"][0]["body"])
        self.assertEqual(stale["comments"][0], human_comment(
            4000, "Human note before closure.", issue_number=1
        ))
        self.assertIn('"run_id":104', stale["comments"][1]["body"])
        stale["requests"] = []
        stale["jobs"] = [scan_job("latest", "control-plane", 105, run_id=105)]
        code, fresh, out, err = self.run_main(stale, self.report_args(run_id="105"))
        self.assertEqual(code, 0, err)
        self.assertIn("main: created issue #2", out)
        self.assertEqual(len(fresh["issues"]), 2)
        self.assertEqual(fresh["issues"][0]["state"], "closed")
        self.assertIn("Human remediation note.", fresh["issues"][0]["body"])
        self.assertEqual(len(fresh["comments"]), 2)
        self.assertIn('"run_id":104', fresh["comments"][1]["body"])
        self.assertEqual(fresh["issues"][1]["state"], "open")
        self.assertIn('"run_id":105', fresh["issues"][1]["body"])
        self.assertNotIn(fence_label, fresh["labels"])


    def test_fence_release_requires_exact_current_node_id_and_rejects_replacement(self):
        description = reporter.fence_description(
            "update", common.IssueState(101, 101, 1)
        )
        base_label = {
            "id": 41,
            "node_id": "LABEL_NODE_OLD",
            "name": "weekly-fence-update-main-1",
            "color": "b60205",
            "description": description,
        }

        def capture_fence(label):
            state = self.base_state()
            state["labels"] = {"weekly-fence-update-main-1": dict(label)}
            return self.with_client(
                state,
                lambda client: reporter.read_create_fence(
                    client, REPO, "weekly-fence-update-main-1", "update"
                ),
            )

        def release_against(label, fence):
            state = self.base_state()
            state["labels"] = {"weekly-fence-update-main-1": dict(label)}

            def callback(client):
                reporter.release_create_fence(
                    client, REPO, "weekly-fence-update-main-1", fence
                )

            self.with_client(state, callback)
            return json.loads(self.state_path.read_text())

        old_fence = capture_fence(base_label)
        self.assertEqual(old_fence.node_id, "LABEL_NODE_OLD")
        self.assertNotEqual(old_fence.node_id, str(base_label["id"]))
        released = release_against(base_label, old_fence)
        self.assertEqual(released["deleted_label_node_ids"], ["LABEL_NODE_OLD"])
        graphql = [
            request for request in released["requests"]
            if request["path"] == "graphql"
        ]
        self.assertEqual(len(graphql), 1)
        self.assertEqual(graphql[0]["payload"]["variables"], {"id": "LABEL_NODE_OLD"})
        self.assertNotIn("LABEL_NODE_OLD", graphql[0]["payload"]["query"])

        replacement = dict(base_label, id=42, node_id="LABEL_NODE_SUCC")
        with self.assertRaises(common.ReportError) as caught:
            release_against(replacement, old_fence)
        self.assertIn("create fence identity changed", str(caught.exception))
        replaced_state = json.loads(self.state_path.read_text())
        self.assertEqual(
            replaced_state["labels"]["weekly-fence-update-main-1"]["node_id"],
            "LABEL_NODE_SUCC",
        )
        self.assertFalse(any(
            request["path"] == "graphql" for request in replaced_state["requests"]
        ))

        foreign = dict(
            base_label,
            node_id="LABEL_NODE_FOREIGN",
            description=reporter.fence_description(
                "issue", common.IssueState(101, 101, 1)
            ),
        )
        with self.assertRaises(common.ReportError) as caught:
            release_against(foreign, old_fence)
        self.assertIn("create fence marker is invalid", str(caught.exception))
        foreign_state = json.loads(self.state_path.read_text())
        self.assertIn("weekly-fence-update-main-1", foreign_state["labels"])
        self.assertFalse(any(
            request["path"] == "graphql" for request in foreign_state["requests"]
        ))

        missing_state = self.base_state()
        missing_state["labels"] = {}

        def release_absent(client):
            reporter.release_create_fence(
                client, REPO, "weekly-fence-update-main-1", old_fence
            )

        self.with_client(missing_state, release_absent)
        absent_state = json.loads(self.state_path.read_text())
        self.assertFalse(any(
            request["path"] == "graphql" for request in absent_state["requests"]
        ))

        for invalid_node_id in (None, 41, "", "x" * 256, "bad id", "line\nbreak"):
            label = dict(base_label)
            if invalid_node_id is None:
                label.pop("node_id")
            else:
                label["node_id"] = invalid_node_id
            with self.subTest(node_id=invalid_node_id):
                with self.assertRaises(common.ReportError) as caught:
                    capture_fence(label)
                self.assertIn("create fence label id is invalid", str(caught.exception))
                invalid_state = json.loads(self.state_path.read_text())
                self.assertIn("weekly-fence-update-main-1", invalid_state["labels"])
                self.assertFalse(any(
                    request["path"] == "graphql" for request in invalid_state["requests"]
                ))

    def test_fence_release_handles_graphql_errors_absence_and_unknown_mutation(self):
        description = reporter.fence_description(
            "update", common.IssueState(101, 101, 1)
        )
        label = {
            "id": 51,
            "node_id": "LABEL_NODE_OLD",
            "name": "weekly-fence-update-main-1",
            "color": "b60205",
            "description": description,
        }
        modes = (
            ("forbidden_200", "cannot release create fence", "LABEL_NODE_OLD"),
            ("malformed_200", "create fence release response is invalid", "LABEL_NODE_OLD"),
            ("not_found_200", "create fence release not confirmed", "LABEL_NODE_OLD"),
            ("keep_label_200", "create fence release not confirmed", "LABEL_NODE_OLD"),
            ("not_found_remove", None, None),
        )
        for mode, expected, remaining in modes:
            with self.subTest(mode=mode):
                state = self.base_state()
                state["labels"] = {"weekly-fence-update-main-1": dict(label)}
                state["graphql_delete_mode"] = mode
                error = None

                def callback(client):
                    nonlocal error
                    fence = reporter.read_create_fence(
                        client, REPO, "weekly-fence-update-main-1", "update"
                    )
                    try:
                        reporter.release_create_fence(
                            client, REPO, "weekly-fence-update-main-1", fence
                        )
                    except common.ReportError as exc:
                        error = str(exc)

                self.with_client(state, callback)
                after = json.loads(self.state_path.read_text())
                if expected is not None:
                    self.assertIsNotNone(error)
                    self.assertIn(expected, error)
                else:
                    self.assertIsNone(error)
                graphql = [
                    request for request in after["requests"]
                    if request["path"] == "graphql"
                ]
                self.assertEqual(len(graphql), 1)
                self.assertEqual(graphql[0]["payload"]["variables"], {"id": "LABEL_NODE_OLD"})
                if remaining is None:
                    self.assertNotIn("weekly-fence-update-main-1", after["labels"])
                else:
                    self.assertEqual(
                        after["labels"]["weekly-fence-update-main-1"]["node_id"],
                        remaining,
                    )

        state = self.base_state([
            scan_job("latest", "control-plane", 102, run_id=102)
        ])
        state["label_exists"] = True
        state["issues"] = [bot_issue(1, run_id=100)]
        state["comments"] = [status_comment(5000, issue_number=1, run_id=101)]
        state["next_comment"] = 5001
        state["labels"] = {"weekly-fence-update-main-1": dict(label)}
        state["fail"] = [{
            "method": "POST",
            "path_contains": "graphql",
            "status": 1,
            "message": "HTTP 504: timeout",
        }]
        code, failed, _, err = self.run_main(state, self.report_args(run_id="102"))
        self.assertEqual(code, 1)
        self.assertIn("cannot release create fence", err)
        self.assertIn("weekly-fence-update-main-1", failed["labels"])
        self.assertFalse(any(
            request["method"] == "PATCH" for request in failed["requests"]
        ))
        self.assertFalse(any(
            request["method"] == "DELETE" for request in failed["requests"]
        ))
        failed["requests"] = []
        failed["fail"] = []
        code, recovered, out, err = self.run_main(failed, self.report_args(run_id="102"))
        self.assertEqual(code, 0, err)
        self.assertIn("main: updated issue #1", out)
        self.assertNotIn("weekly-fence-update-main-1", recovered["labels"])
        self.assertIn('"run_id":102', recovered["comments"][0]["body"])

    def test_delayed_old_label_delete_after_successor_acquire_preserves_successor(self):
        state = self.base_state([
            scan_job("latest", "control-plane", 101, run_id=101)
        ])
        state["label_exists"] = True
        state["issues"] = [bot_issue(1, run_id=100)]
        state["comments"] = [status_comment(5000, issue_number=1, run_id=100)]
        state["next_comment"] = 5001
        state["lost_responses"] = [{
            "method": "PATCH",
            "path_contains": "/issues/comments/",
            "message": "HTTP 502: response lost",
        }]
        code, lost, _, err = self.run_main(state, self.report_args(run_id="101"))
        self.assertEqual(code, 1)
        fence_label = "weekly-fence-update-main-1"
        old_label = lost["labels"][fence_label]
        old_node_id = old_label["node_id"]
        self.assertNotEqual(old_node_id, str(old_label["id"]))
        lost["requests"] = []
        lost["fail"] = [{
            "method": "POST",
            "path_contains": "graphql",
            "status": 1,
            "message": "HTTP 504: timeout",
            "defer": True,
        }]
        code, deferred, _, err = self.run_main(lost, self.report_args(run_id="101"))
        self.assertEqual(code, 1)
        self.assertIn("cannot release create fence", err)
        self.assertEqual(deferred["deferred_label_deletes"], [old_node_id])
        self.assertEqual(deferred["labels"][fence_label]["node_id"], old_node_id)
        self.assertFalse(any(
            request["method"] == "PATCH" for request in deferred["requests"]
        ))
        delayed_requests = [
            request for request in deferred["requests"]
            if request["path"] == "graphql"
        ]
        self.assertEqual(len(delayed_requests), 1)
        self.assertEqual(
            delayed_requests[0]["payload"]["variables"],
            {"id": old_node_id},
        )
        self.assertNotEqual(
            delayed_requests[0]["payload"]["variables"]["id"],
            old_label["id"],
        )
        del deferred["labels"][fence_label]
        deferred["jobs"] = [scan_job("latest", "control-plane", 102, run_id=102)]
        deferred["fail"] = [{
            "method": "PATCH",
            "path_contains": "/issues/comments/",
            "status": 1,
            "message": "HTTP 504: timeout",
        }]
        deferred["requests"] = []
        code, successor, _, err = self.run_main(deferred, self.report_args(run_id="102"))
        self.assertEqual(code, 1)
        new_label = successor["labels"][fence_label]
        new_node_id = new_label["node_id"]
        self.assertNotEqual(new_node_id, old_node_id)
        self.assertEqual(
            new_label["description"],
            reporter.fence_description("update", common.IssueState(102, 102, 1)),
        )
        self.assertEqual(successor["deferred_label_deletes"], [old_node_id])
        self.assertFalse(any(
            request["method"] == "DELETE" for request in successor["requests"]
        ))
        successor["apply_deferred_label_deletes"] = True
        successor["requests"] = []
        code, after_delayed, _, err = self.run_main(
            successor, self.report_args(run_id="102")
        )
        self.assertEqual(code, 1)
        self.assertIn("unresolved update fence has no matching status comment", err)
        self.assertEqual(after_delayed["applied_deferred_label_deletes"], [old_node_id])
        self.assertEqual(after_delayed["deferred_label_deletes"], [])
        self.assertEqual(after_delayed["labels"][fence_label]["node_id"], new_node_id)
        self.assertEqual(
            after_delayed["labels"][fence_label]["description"],
            new_label["description"],
        )
        self.assertFalse(any(
            request["method"] == "DELETE" for request in after_delayed["requests"]
        ))

    def test_closed_rollover_reconciles_old_update_fence_and_creates_issue_in_same_run(self):
        state = self.base_state([
            scan_job("latest", "control-plane", 103, run_id=103)
        ])
        state["label_exists"] = True
        state["issues"] = [bot_issue(1, run_id=100, state="closed")]
        state["next_issue"] = 2
        state["comments"] = [status_comment(5000, issue_number=1, run_id=102)]
        state["labels"] = {
            "weekly-fence-update-main-1": {
                "id": 61,
                "node_id": "LABEL_NODE_OLD_UPDATE",
                "name": "weekly-fence-update-main-1",
                "color": "b60205",
                "description": reporter.fence_description(
                    "update", common.IssueState(102, 102, 1)
                ),
            }
        }
        code, fresh, out, err = self.run_main(state, self.report_args(run_id="103"))
        self.assertEqual(code, 0, err)
        self.assertIn("main: created issue #2", out)
        self.assertEqual(len(fresh["issues"]), 2)
        self.assertEqual(fresh["issues"][0]["state"], "closed")
        self.assertEqual(fresh["issues"][1]["state"], "open")
        self.assertIn('"run_id":103', fresh["issues"][1]["body"])
        self.assertNotIn("weekly-fence-update-main-1", fresh["labels"])
        self.assertNotIn("weekly-fence-issue-main", fresh["labels"])
        self.assertEqual(
            [(item["method"], item["path"]) for item in self.writes(fresh)],
            [
                ("POST", "graphql"),
                ("POST", f"repos/{REPO}/labels"),
                ("POST", f"repos/{REPO}/issues"),
                ("POST", "graphql"),
            ],
        )
        graphql = [
            request for request in fresh["requests"]
            if request["path"] == "graphql"
        ]
        self.assertEqual(len(graphql), 2)
        self.assertEqual(
            graphql[0]["payload"]["variables"],
            {"id": "LABEL_NODE_OLD_UPDATE"},
        )
        self.assertNotEqual(
            graphql[1]["payload"]["variables"]["id"],
            "LABEL_NODE_OLD_UPDATE",
        )
        self.assertFalse(any(
            request["method"] == "DELETE" for request in fresh["requests"]
        ))

    def test_graphql_client_uses_variables_and_bounds_inputs(self):
        calls = []

        def runner(command, **kwargs):
            calls.append(command)
            return SimpleNamespace(
                returncode=0,
                stdout=json.dumps({
                    "data": {"deleteLabel": {"clientMutationId": None}}
                }),
                stderr="",
            )

        client = common.GhClient(runner=runner)
        response = client.request_graphql(
            reporter.DELETE_FENCE_LABEL_MUTATION,
            {"id": "LABEL_NODE_1"},
            max_bytes=1000,
        )
        self.assertIsInstance(response, dict)
        self.assertEqual(calls[0][:3], ["gh", "api", "graphql"])
        self.assertIn(
            f"query={reporter.DELETE_FENCE_LABEL_MUTATION}", calls[0]
        )
        self.assertIn("id=LABEL_NODE_1", calls[0])
        self.assertFalse(any("DELETE" in argument for argument in calls[0]))
        self.assertNotIn("LABEL_NODE_1", reporter.DELETE_FENCE_LABEL_MUTATION)
        for query, variables in (
            ("line\nbreak", {"id": "LABEL_NODE_1"}),
            ("mutation", {"id": "x" * 1025}),
            ("mutation", {"bad-key": "value"}),
            ("mutation", {"id": "line\nbreak"}),
            ("mutation", {f"k{index}": "v" for index in range(9)}),
        ):
            with self.subTest(query=query, variables=variables):
                with self.assertRaises(common.InputError):
                    common.GhClient(runner=runner).request_graphql(
                        query, variables, max_bytes=1000
                    )

    def test_fence_response_parsing_and_acquisition_keep_node_id_checks(self):
        for response in (
            None,
            [],
            {"data": {}},
            {"data": {"deleteLabel": None}},
            {"errors": []},
            {"errors": "not-a-list"},
            {"errors": [{"type": "NOT_FOUND"}, {"type": "NOT_FOUND"}]},
            {"data": None, "errors": [{"type": "FORBIDDEN"}]},
        ):
            with self.subTest(response=response):
                with self.assertRaises(common.ReportError):
                    reporter.validate_delete_label_response(response)
        reporter.validate_delete_label_response({
            "data": {"deleteLabel": {}},
            "errors": [],
        })
        reporter.validate_delete_label_response({
            "data": {"deleteLabel": {"clientMutationId": None}}
        })
        reporter.validate_delete_label_response({
            "data": {"deleteLabel": None},
            "errors": [{"type": "NOT_FOUND", "message": "Could not resolve to a node"}],
        })

        description = reporter.fence_description(
            "issue", common.IssueState(101, 101, 1)
        )
        responses = [
            SimpleNamespace(returncode=1, stdout="", stderr="HTTP 404: Not Found"),
            SimpleNamespace(
                returncode=0,
                stdout=json.dumps({
                    "name": "weekly-fence-issue-main",
                    "description": description,
                    "id": 7,
                }),
                stderr="",
            ),
        ]

        def runner(command, **kwargs):
            return responses.pop(0)

        with self.assertRaises(common.ReportError) as caught:
            reporter.acquire_create_fence(
                common.GhClient(runner=runner),
                REPO,
                "weekly-fence-issue-main",
                "issue",
                common.IssueState(101, 101, 1),
            )
        self.assertIn("create fence creation response is invalid", str(caught.exception))


if __name__ == "__main__":
    unittest.main()
