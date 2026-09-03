import unittest
import urllib.parse

from support import FakeGitRunner, FakeGitHubApi, OWNER_REPO, commit, engine, make_github


class TestAlreadyExistsClassification(unittest.TestCase):
    RELEASE_CONFLICT = (
        b'{"message": "Validation Failed", "errors": [{"resource": "Release",'
        b' "field": "tag_name", "code": "already_exists"}]}'
    )
    REF_CONFLICT = b'{"message": "Reference already exists"}'

    def test_release_tag_name_conflict_is_collision(self):
        self.assertTrue(engine._is_already_exists_response(422, self.RELEASE_CONFLICT))
        self.assertIsInstance(
            engine._api_error("POST", "/repos/owner/repo/releases", 422, self.RELEASE_CONFLICT),
            engine.RefAlreadyExists,
        )

    def test_documented_ref_conflict_message_is_collision(self):
        self.assertTrue(engine._is_already_exists_response(422, self.REF_CONFLICT))
        self.assertIsInstance(
            engine._api_error("POST", "/repos/owner/repo/git/refs", 422, self.REF_CONFLICT),
            engine.RefAlreadyExists,
        )

    def test_other_resource_or_field_conflicts_are_not_collisions(self):
        payloads = [
            b'{"message": "Validation Failed", "errors": [{"resource": "Repository", "field": "name", "code": "already_exists"}]}',
            b'{"message": "Validation Failed", "errors": [{"resource": "Release", "field": "target_commitish", "code": "already_exists"}]}',
            b'{"message": "Validation Failed", "errors": [{"resource": "Issue", "field": "title", "code": "already_exists"}]}',
        ]
        for payload in payloads:
            with self.subTest(payload=payload):
                self.assertFalse(engine._is_already_exists_response(422, payload))
                self.assertIsInstance(
                    engine._api_error("POST", "/repos/owner/repo/releases", 422, payload),
                    engine.ValidationError,
                )

    def test_message_mentioning_already_exists_is_not_a_collision(self):
        payloads = [
            b'{"message": "already exists"}',
            b'{"message": "This resource already exists and cannot be replaced."}',
            b'{"message": "Validation Failed", "errors": [{"message": "tag already exists"}]}',
        ]
        for payload in payloads:
            with self.subTest(payload=payload):
                self.assertFalse(engine._is_already_exists_response(422, payload))
                self.assertIsInstance(
                    engine._api_error("POST", "/repos/owner/repo/releases", 422, payload),
                    engine.ValidationError,
                )

    def test_unrelated_422_on_release_creation_is_fatal(self):
        h = commit("h", "feat: first", "")
        api = FakeGitHubApi()

        class UnrelatedValidationTransport:
            def __init__(self):
                self.raced = False

            def __call__(self, request):
                method = request.get_method()
                path = urllib.parse.urlparse(request.full_url).path
                if method == "POST" and path.endswith("/releases") and not self.raced:
                    self.raced = True
                    return 422, (
                        b'{"message": "Validation Failed", "errors": [{"resource": "Milestone",'
                        b' "field": "title", "code": "already_exists"}]}'
                    )
                return api.transport(request)

        github = make_github(UnrelatedValidationTransport())
        with self.assertRaises(engine.ValidationError):
            engine.publish(OWNER_REPO, "main", "h", git=engine.GitClient(FakeGitRunner([h], [])), github=github)


class TestErrorClassification(unittest.TestCase):
    def _publish(self, transport):
        h = commit("h", "feat: x", "")
        return engine.publish(OWNER_REPO, "main", "h", git=engine.GitClient(FakeGitRunner([h], [])), github=make_github(transport))

    def test_auth_error_is_fatal_not_collision(self):
        with self.assertRaises(engine.AuthorizationError):
            self._publish(lambda request: (401, b""))

    def test_forbidden_error_is_fatal_not_collision(self):
        with self.assertRaises(engine.AuthorizationError):
            self._publish(lambda request: (403, b""))

    def test_validation_error_is_fatal_not_collision(self):
        with self.assertRaises(engine.ValidationError):
            self._publish(lambda request: (422, b'{"message": "Validation Failed"}'))

    def test_network_error_is_fatal_not_collision(self):
        def transport(request):
            raise engine.NetworkError("boom")

        with self.assertRaises(engine.NetworkError):
            self._publish(transport)

    def test_authorization_error_does_not_leak_token(self):
        token = "sekrit-release-token"
        h = commit("h", "feat: x", "")
        github = engine.GitHubClient(token, OWNER_REPO, transport=lambda request: (401, b""))
        with self.assertRaises(engine.AuthorizationError) as ctx:
            engine.publish(OWNER_REPO, "main", "h", git=engine.GitClient(FakeGitRunner([h], [])), github=github)
        self.assertNotIn(token, str(ctx.exception))


if __name__ == "__main__":
    unittest.main()
