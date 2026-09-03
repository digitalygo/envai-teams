import unittest

from support import (
    API_BASE,
    FakeGitRunner,
    FakeGitHubApi,
    OWNER_REPO,
    RacingReleaseTransport,
    commit,
    engine,
    make_github,
    tag_ref,
)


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


if __name__ == "__main__":
    unittest.main()
