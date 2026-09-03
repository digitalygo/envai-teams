import unittest
import urllib.parse
from unittest import mock

from support import FakeGitRunner, FakeGitHubApi, OWNER_REPO, commit, engine, make_github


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


if __name__ == "__main__":
    unittest.main()
