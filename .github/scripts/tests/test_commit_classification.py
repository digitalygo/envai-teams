import unittest

from support import FakeGitRunner, FakeGitHubApi, OWNER_REPO, commit, engine, make_github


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


if __name__ == "__main__":
    unittest.main()
