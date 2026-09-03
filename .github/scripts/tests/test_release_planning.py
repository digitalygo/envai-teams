import unittest

from support import FakeGitRunner, FakeGitHubApi, OWNER_REPO, commit, engine, make_github, tag_ref


class TestBoundarySelection(unittest.TestCase):
    def test_first_when_no_tags(self):
        boundary = engine.select_boundary([])
        self.assertEqual(boundary, engine.Boundary("first", (), None))

    def test_first_when_only_non_canonical_tags(self):
        boundary = engine.select_boundary([tag_ref("release-1", "c1")])
        self.assertEqual(boundary, engine.Boundary("first", (), None))

    def test_stable_boundary(self):
        boundary = engine.select_boundary([tag_ref("v1.0.0", "c1")])
        self.assertEqual(boundary.mode, "stable")
        self.assertEqual(boundary.stop_shas, ("c1",))
        self.assertEqual(boundary.base, engine.Version(1, 0, 0))

    def test_beta_boundary_ignores_alpha_tags(self):
        tags = [tag_ref("v1.0.0", "c0"), tag_ref("v1.1.0-alpha.1", "c1")]
        boundary = engine.select_boundary(tags, "beta")
        self.assertEqual(boundary.mode, "stable")
        self.assertEqual(boundary.stop_shas, ("c0",))
        self.assertEqual(boundary.base, engine.Version(1, 0, 0))

    def test_inflight_boundary(self):
        boundary = engine.select_boundary([tag_ref("v1.0.0-alpha.2", "c1")])
        self.assertEqual(boundary.mode, "inflight")
        self.assertEqual(boundary.stop_shas, ("c1",))
        self.assertEqual(boundary.base, engine.Version(1, 0, 0))

    def test_stable_tag_wins_over_prerelease(self):
        tags = [tag_ref("v1.9.9-alpha.99", "c1"), tag_ref("v2.0.0", "c2")]
        boundary = engine.select_boundary(tags)
        self.assertEqual(boundary.mode, "stable")
        self.assertEqual(boundary.base, engine.Version(2, 0, 0))


class TestFirstRelease(unittest.TestCase):
    def test_first_ignores_bumps(self):
        plan = engine.finalize_release(engine.Boundary("first", (), None), [commit("a", "feat!: x", "")], None, [])
        self.assertEqual(plan.mode, "first")
        self.assertEqual(plan.version, engine.Version(1, 0, 0))
        self.assertEqual(plan.eligible, (commit("a", "feat!: x", ""),))

    def test_first_prerelease_channel(self):
        for channel, expected in (("alpha", engine.Version(1, 0, 0, "alpha", 1)), ("beta", engine.Version(1, 0, 0, "beta", 1))):
            with self.subTest(channel=channel):
                plan = engine.finalize_release(engine.Boundary("first", (), None), [commit("a", "feat: x", "")], channel, [])
                self.assertEqual(plan.version, expected)

    def test_first_without_eligible_commits(self):
        plan = engine.finalize_release(engine.Boundary("first", (), None), [commit("a", "docs: x", "")], None, [])
        self.assertEqual(plan.mode, "none")
        self.assertIsNone(plan.version)

    def test_publish_first_stable(self):
        runner = FakeGitRunner([commit("h", "feat: initial", "")], [])
        github = make_github(FakeGitHubApi().transport)
        outputs = engine.publish(OWNER_REPO, "main", "h", git=engine.GitClient(runner), github=github)
        self.assertTrue(outputs.released)
        self.assertFalse(outputs.idempotent)
        self.assertEqual(outputs.version, "1.0.0")
        self.assertEqual(outputs.tag, "v1.0.0")
        self.assertEqual(outputs.reason, "release_created")

    def test_publish_first_prerelease(self):
        runner = FakeGitRunner([commit("h", "feat: initial", "")], [])
        api = FakeGitHubApi()
        github = make_github(api.transport)
        outputs = engine.publish(OWNER_REPO, "alpha", "h", git=engine.GitClient(runner), github=github)
        self.assertTrue(outputs.released)
        self.assertEqual(outputs.version, "1.0.0-alpha.1")
        self.assertEqual(outputs.tag, "v1.0.0-alpha.1")
        self.assertEqual(outputs.reason, "release_created")
        self.assertTrue(api.release_posts()[0]["prerelease"])

    def test_publish_no_eligible_commits(self):
        runner = FakeGitRunner([commit("h", "docs: nothing to release", "")], [])
        api = FakeGitHubApi()
        github = make_github(api.transport)
        outputs = engine.publish(OWNER_REPO, "main", "h", git=engine.GitClient(runner), github=github)
        self.assertEqual(outputs.reason, "no_eligible_commits")
        self.assertFalse(outputs.released)
        self.assertEqual(api.calls, [])


class TestStableBoundaryPlanning(unittest.TestCase):
    def test_stable_minor_bump(self):
        tags = [tag_ref("v1.0.0", "c1")]
        boundary = engine.select_boundary(tags)
        plan = engine.finalize_release(boundary, [commit("h", "feat: x", "")], None, tags)
        self.assertEqual(plan.mode, "stable")
        self.assertEqual(plan.version, engine.Version(1, 1, 0))

    def test_stable_patch_bump(self):
        tags = [tag_ref("v1.0.0", "c1")]
        boundary = engine.select_boundary(tags)
        plan = engine.finalize_release(boundary, [commit("h", "fix: x", "")], None, tags)
        self.assertEqual(plan.version, engine.Version(1, 0, 1))

    def test_stable_major_bump(self):
        tags = [tag_ref("v1.0.0", "c1")]
        boundary = engine.select_boundary(tags)
        plan = engine.finalize_release(boundary, [commit("h", "feat!: x", "")], None, tags)
        self.assertEqual(plan.version, engine.Version(2, 0, 0))

    def test_stable_boundary_opens_prerelease_line(self):
        tags = [tag_ref("v1.0.0", "c1")]
        boundary = engine.select_boundary(tags)
        plan = engine.finalize_release(boundary, [commit("h", "feat: x", "")], "alpha", tags)
        self.assertEqual(plan.version, engine.Version(1, 1, 0, "alpha", 1))

    def test_stable_no_eligible(self):
        tags = [tag_ref("v1.0.0", "c1")]
        boundary = engine.select_boundary(tags)
        plan = engine.finalize_release(boundary, [commit("h", "docs: x", "")], None, tags)
        self.assertIsNone(plan.version)


class TestPrereleaseCounter(unittest.TestCase):
    def test_next_prerelease_advances_own_channel(self):
        tags = [tag_ref("v1.2.3-alpha.2", "c1")]
        self.assertEqual(engine.next_prerelease(engine.Version(1, 2, 3), "alpha", tags), engine.Version(1, 2, 3, "alpha", 3))

    def test_next_prerelease_starts_at_one(self):
        self.assertEqual(engine.next_prerelease(engine.Version(1, 2, 3), "alpha", []), engine.Version(1, 2, 3, "alpha", 1))

    def test_next_prerelease_ignores_other_channel_counters(self):
        tags = [tag_ref("v1.2.3-alpha.9", "c1"), tag_ref("v1.2.3-beta.4", "c2")]
        self.assertEqual(engine.next_prerelease(engine.Version(1, 2, 3), "beta", tags), engine.Version(1, 2, 3, "beta", 5))

    def test_inflight_advances_counter(self):
        tags = [tag_ref("v1.2.3-alpha.2", "c1")]
        boundary = engine.select_boundary(tags)
        plan = engine.finalize_release(boundary, [commit("h", "fix: x", "")], "alpha", tags)
        self.assertEqual(plan.mode, "inflight")
        self.assertEqual(plan.version, engine.Version(1, 2, 3, "alpha", 3))

    def test_inflight_major_opens_new_line(self):
        tags = [tag_ref("v1.2.3-alpha.2", "c1")]
        boundary = engine.select_boundary(tags)
        plan = engine.finalize_release(boundary, [commit("h", "feat!: x", "")], "alpha", tags)
        self.assertEqual(plan.version, engine.Version(2, 0, 0, "alpha", 1))

    def test_inflight_prerelease_without_eligible_is_none(self):
        tags = [tag_ref("v1.2.3-alpha.2", "c1")]
        boundary = engine.select_boundary(tags)
        plan = engine.finalize_release(boundary, [commit("h", "docs: x", "")], "alpha", tags)
        self.assertIsNone(plan.version)

    def test_publish_prerelease_counter(self):
        c1, h = commit("c1", "feat: initial", ""), commit("h2", "fix: bug", "")
        tags = [tag_ref("v1.2.3-alpha.2", "c1")]
        runner = FakeGitRunner([h, c1], tags)
        api = FakeGitHubApi()
        github = make_github(api.transport)
        outputs = engine.publish(OWNER_REPO, "alpha", "h2", git=engine.GitClient(runner), github=github)
        self.assertTrue(outputs.released)
        self.assertEqual(outputs.version, "1.2.3-alpha.3")
        self.assertEqual(outputs.tag, "v1.2.3-alpha.3")
        self.assertEqual(outputs.reason, "release_created")


class TestStablePromotion(unittest.TestCase):
    def test_inflight_promotes_to_stable(self):
        c1, h = commit("c1", "feat: shipped", ""), commit("h2", "fix: patch", "")
        tags = [tag_ref("v1.0.0-alpha.2", "c1")]
        runner = FakeGitRunner([h, c1], tags)
        api = FakeGitHubApi()
        github = make_github(api.transport)
        outputs = engine.publish(OWNER_REPO, "main", "h2", git=engine.GitClient(runner), github=github)
        self.assertTrue(outputs.released)
        self.assertEqual(outputs.version, "1.0.0")
        self.assertEqual(outputs.tag, "v1.0.0")
        self.assertEqual(outputs.reason, "promotion_release_created")
        self.assertFalse(api.release_posts()[0]["prerelease"])

    def test_inflight_promotion_with_major_bump(self):
        c1, h = commit("c1", "feat: shipped", ""), commit("h2", "feat!: breaking", "")
        tags = [tag_ref("v1.0.0-alpha.2", "c1")]
        runner = FakeGitRunner([h, c1], tags)
        github = make_github(FakeGitHubApi().transport)
        outputs = engine.publish(OWNER_REPO, "main", "h2", git=engine.GitClient(runner), github=github)
        self.assertEqual(outputs.tag, "v2.0.0")
        self.assertEqual(outputs.reason, "promotion_release_created")

    def test_inflight_on_main_promotes_without_eligible_commits(self):
        c1, h = commit("c1", "feat: shipped", ""), commit("h2", "docs: only docs since prerelease", "")
        tags = [tag_ref("v1.0.0-alpha.2", "c1")]
        runner = FakeGitRunner([h, c1], tags)
        github = make_github(FakeGitHubApi().transport)
        outputs = engine.publish(OWNER_REPO, "main", "h2", git=engine.GitClient(runner), github=github)
        self.assertTrue(outputs.released)
        self.assertEqual(outputs.tag, "v1.0.0")
        self.assertEqual(outputs.reason, "promotion_release_created")

    def test_prerelease_head_tag_on_main_is_not_replayed(self):
        h = commit("h", "fix: x", "")
        tags = [tag_ref("v1.0.0-alpha.1", "h")]
        runner = FakeGitRunner([h], tags)
        api = FakeGitHubApi()
        github = make_github(api.transport)
        outputs = engine.publish(OWNER_REPO, "main", "h", git=engine.GitClient(runner), github=github)
        self.assertEqual(outputs.tag, "v1.0.0")
        self.assertEqual(outputs.reason, "promotion_release_created")
        self.assertTrue(api.calls)


class TestCumulativeReleaseSequencing(unittest.TestCase):
    def _stable_then_prerelease_history(self):
        c0 = commit("c0", "feat: first stable release", "")
        c1 = commit("c1", "fix: bug", "")
        h = commit("h", "feat: new capability", "")
        tags = [tag_ref("v1.0.0", "c0"), tag_ref("v1.0.1-alpha.1", "c1")]
        return [h, c1, c0], tags

    def test_alpha_plans_new_line_from_stable_bump(self):
        history, tags = self._stable_then_prerelease_history()
        runner = FakeGitRunner(history, tags)
        api = FakeGitHubApi()
        github = make_github(api.transport)
        outputs = engine.publish(OWNER_REPO, "alpha", "h", git=engine.GitClient(runner), github=github)
        self.assertTrue(outputs.released)
        self.assertEqual(outputs.version, "1.1.0-alpha.1")
        self.assertEqual(outputs.tag, "v1.1.0-alpha.1")
        self.assertEqual(outputs.reason, "release_created")

    def test_main_promotes_cumulative_core(self):
        history, tags = self._stable_then_prerelease_history()
        runner = FakeGitRunner(history, tags)
        api = FakeGitHubApi()
        github = make_github(api.transport)
        outputs = engine.publish(OWNER_REPO, "main", "h", git=engine.GitClient(runner), github=github)
        self.assertTrue(outputs.released)
        self.assertEqual(outputs.version, "1.1.0")
        self.assertEqual(outputs.tag, "v1.1.0")
        self.assertEqual(outputs.reason, "promotion_release_created")
        self.assertFalse(api.release_posts()[0]["prerelease"])

    def test_alpha_retains_counter_when_cumulative_core_unchanged(self):
        c0 = commit("c0", "feat: first stable release", "")
        c1 = commit("c1", "feat: new capability", "")
        h = commit("h", "fix: bug", "")
        tags = [tag_ref("v1.0.0", "c0"), tag_ref("v1.1.0-alpha.1", "c1")]
        runner = FakeGitRunner([h, c1, c0], tags)
        api = FakeGitHubApi()
        github = make_github(api.transport)
        outputs = engine.publish(OWNER_REPO, "alpha", "h", git=engine.GitClient(runner), github=github)
        self.assertTrue(outputs.released)
        self.assertEqual(outputs.version, "1.1.0-alpha.2")
        self.assertEqual(outputs.tag, "v1.1.0-alpha.2")

    def test_alpha_to_beta_sequence_starts_beta_train_from_stable_history(self):
        c0 = commit("c0", "feat: first stable release", "")
        h = commit("h", "feat: new capability", "")
        tags = [tag_ref("v1.0.0", "c0")]
        runner = FakeGitRunner([h, c0], tags)
        api = FakeGitHubApi()
        github = make_github(api.transport)

        alpha = engine.publish(OWNER_REPO, "alpha", "h", git=engine.GitClient(runner), github=github)
        self.assertTrue(alpha.released)
        self.assertEqual(alpha.tag, "v1.1.0-alpha.1")
        runner.tags.append(tag_ref(alpha.tag, "h"))

        beta = engine.publish(OWNER_REPO, "beta", "h", git=engine.GitClient(runner), github=github)
        self.assertTrue(beta.released)
        self.assertEqual(beta.version, "1.1.0-beta.1")
        self.assertEqual(beta.tag, "v1.1.0-beta.1")
        self.assertEqual(beta.reason, "release_created")


if __name__ == "__main__":
    unittest.main()
