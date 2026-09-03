import importlib.util
import json
import sys
import urllib.parse
from pathlib import Path

SCRIPT_PATH = Path(__file__).resolve().parent.parent / "publish-release.py"
ENGINE_SPEC = importlib.util.spec_from_file_location("publish_release", SCRIPT_PATH)
engine = importlib.util.module_from_spec(ENGINE_SPEC)
sys.modules[ENGINE_SPEC.name] = engine
assert ENGINE_SPEC.loader is not None
ENGINE_SPEC.loader.exec_module(engine)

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
