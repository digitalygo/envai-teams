import contextlib
import io
import os
import sys
import tempfile
import unittest
from pathlib import Path
from unittest import mock

from support import ENGINE_SPEC, FakeGitRunner, FakeGitHubApi, OWNER_REPO, commit, engine, make_github


class TestModuleLoading(unittest.TestCase):
    def test_engine_loaded_from_script(self):
        self.assertEqual(ENGINE_SPEC.name, "publish_release")
        self.assertIn("publish_release", sys.modules)
        self.assertTrue(callable(engine.publish))
        self.assertEqual(engine.MAX_CLAIM_ATTEMPTS, 50)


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
