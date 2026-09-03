import unittest
import urllib.parse

from support import FakeGitRunner, FakeGitHubApi, OWNER_REPO, commit, engine, make_github, tag_ref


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

    def test_head_tag_replay_release_with_mismatched_remote_ref_advances(self):
        h = commit("h", "feat: shipped", "")
        tags = [tag_ref("v1.0.0", "h")]
        api = FakeGitHubApi(
            refs={"v1.0.0": "other"}, releases={"v1.0.0": {"html_url": "https://api.github.com/releases/666"}}
        )
        github = make_github(api.transport)
        outputs = engine.publish(OWNER_REPO, "main", "h", git=engine.GitClient(FakeGitRunner([h], tags)), github=github)
        self.assertTrue(outputs.released)
        self.assertFalse(outputs.idempotent)
        self.assertEqual(outputs.tag, "v1.0.1")
        self.assertEqual(outputs.version, "1.0.1")
        self.assertEqual(outputs.reason, "release_created")
        self.assertEqual([post["tag_name"] for post in api.release_posts()], ["v1.0.1"])
        self.assertIn("Release 1.0.1", api.release_posts()[0]["body"])

    def test_head_tag_replay_release_with_missing_remote_ref_reclaims_ref_first(self):
        h = commit("h", "feat: shipped", "")
        tags = [tag_ref("v1.0.0", "h")]
        api = FakeGitHubApi(releases={"v1.0.0": {"html_url": "https://api.github.com/releases/7"}})
        github = make_github(api.transport)
        outputs = engine.publish(OWNER_REPO, "main", "h", git=engine.GitClient(FakeGitRunner([h], tags)), github=github)
        self.assertFalse(outputs.released)
        self.assertTrue(outputs.idempotent)
        self.assertEqual(outputs.tag, "v1.0.0")
        self.assertEqual(outputs.reason, "already_released")
        self.assertEqual(api.refs, {"v1.0.0": "h"})
        claims = [payload["ref"] for method, path, payload in api.calls if method == "POST" and path.endswith("/git/refs")]
        self.assertEqual(claims, ["refs/tags/v1.0.0"])

    def test_head_tag_replay_verifies_remote_ref_before_release_shortcut(self):
        h = commit("h", "feat: shipped", "")
        tags = [tag_ref("v1.0.0", "h")]
        api = FakeGitHubApi(refs={"v1.0.0": "h"}, releases={"v1.0.0": {"html_url": "https://api.github.com/releases/7"}})
        github = make_github(api.transport)
        outputs = engine.publish(OWNER_REPO, "main", "h", git=engine.GitClient(FakeGitRunner([h], tags)), github=github)
        self.assertFalse(outputs.released)
        self.assertTrue(outputs.idempotent)
        self.assertEqual(outputs.reason, "already_released")
        self.assertEqual(
            [(method, path) for method, path, _ in api.calls],
            [
                ("GET", "/repos/owner/repo/git/ref/tags/v1.0.0"),
                ("GET", "/repos/owner/repo/releases/tags/v1.0.0"),
            ],
        )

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


if __name__ == "__main__":
    unittest.main()
