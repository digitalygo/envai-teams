import re
import unittest
from pathlib import Path


ROOT = Path(__file__).resolve().parents[3]
APP = ROOT / "apps" / "control-plane"


def setting(path, name):
    text = path.read_text(encoding="utf-8")
    matches = re.findall(rf"^{name}\s*=\s*(\S+)$", text, flags=re.MULTILINE)
    if len(matches) != 1:
        raise AssertionError(f"Expected one {name} in {path}")
    return matches[0]


class TestWikiRuntimeConfiguration(unittest.TestCase):
    def test_upload_limit_is_decimal_gigabyte_in_development_and_production(self):
        for relative in ("docker/8.5/php.ini", "docker/production/php-production.ini"):
            with self.subTest(configuration=relative):
                path = APP / relative
                self.assertEqual(setting(path, "upload_max_filesize"), "1000000000")
                self.assertGreater(int(setting(path, "post_max_size")), 1_000_000_000)
                self.assertGreaterEqual(int(setting(path, "max_input_time")), 3600)

    def test_apache_request_limit_includes_multipart_overhead(self):
        text = (APP / "docker/production/apache-global.conf").read_text(encoding="utf-8")
        limit = int(re.search(r"^LimitRequestBody (\d+)$", text, flags=re.MULTILINE).group(1))
        self.assertEqual(limit, int(setting(APP / "docker/production/php-production.ini", "post_max_size")))

    def test_production_memory_limit_is_not_raised_to_buffer_originals(self):
        self.assertEqual(setting(APP / "docker/production/php-production.ini", "memory_limit"), "512M")

    def test_production_audio_and_decimal_runtime_dependencies(self):
        text = (ROOT / "Dockerfile.control-plane").read_text(encoding="utf-8")
        runtime = re.split(r"^FROM\s+", text, flags=re.MULTILINE)[-1]
        self.assertRegex(runtime, r"\n\s+ffmpeg\s+\\")
        self.assertRegex(runtime, r"\n\s+poppler-utils\s+\\")
        extension_steps = re.findall(r"docker-php-ext-install ([^\n]+)", text)
        self.assertTrue(any("bcmath" in step and "zip" in step for step in extension_steps))
        self.assertRegex(runtime, r"docker-php-ext-install[^\n]*\bbcmath\b[^\n]*\bzip\b")

    def test_development_and_ci_can_execute_conversion_tests(self):
        dockerfile = (APP / "docker/8.5/Dockerfile").read_text(encoding="utf-8")
        self.assertRegex(dockerfile, r"apt-get install[^\n]*\bffmpeg\b")
        self.assertRegex(dockerfile, r"apt-get install[^\n]*\bpoppler-utils\b")
        workflow = (ROOT / ".github/workflows/control-plane-ci.yml").read_text(encoding="utf-8")
        self.assertRegex(workflow, r"extensions: [^\n]*xmlreader[^\n]*zip[^\n]*sodium")
        self.assertIn("python3 ../../.github/scripts/provision-media-tools.py", workflow)
        helper = (ROOT / ".github/scripts/provision-media-tools.py").read_text(encoding="utf-8")
        for token in ("ffmpeg", "ffprobe", "poppler-utils", "pdfinfo", "qpdf", "--no-install-recommends"):
            self.assertIn(token, helper)

    def test_wiki_execution_settings_reach_gateway(self):
        example = (ROOT / ".env.example").read_text(encoding="utf-8")
        compose = (ROOT / "compose.yaml").read_text(encoding="utf-8")
        expected = {
            "WIKI_ENABLED": "false",
            "WIKI_CONTROL_PLANE_URL": "http://control-plane",
            "WIKI_SERVICE_TOKEN": "",
            "FAKESYSTEM_MANAGED_TOKEN": "",
            "FAKESYSTEM_OUTBOX_TOKEN": "",
            "WIKI_MAINTENANCE_MODEL": "",
            "WIKI_OPERATION_LEASE": "90s",
            "WIKI_POLL_INTERVAL": "1s",
            "WIKI_DECISIONS_MAX_INPUT_BYTES": "8388608",
            "WIKI_QUERY_THRESHOLD": "0.5",
            "OPENROUTER_ACCOUNT_ID": "default",
            "OPENROUTER_DECISIONS_URL": "https://openrouter.ai/api/alpha/decisions",
        }
        for name, default in expected.items():
            with self.subTest(setting=name):
                self.assertIn(f"{name}={default}\n", example)
                self.assertIn(f'{name}: "${{{name}:-{default}}}"', compose)

    def test_wiki_role_models_are_forwarded_without_example_values(self):
        compose = (ROOT / "compose.yaml").read_text(encoding="utf-8")
        gateway = compose.split("\n    gateway:\n", 1)[1].split("\n    gateway-dev:\n", 1)[0]
        expected = {
            "WIKI_SUPERVISOR_MODEL": "",
            "WIKI_SUBAGENT_MODEL": "",
            "WIKI_DECISIONS_MODEL": "openai/gpt-6-luna-decisions",
        }
        for name, default in expected.items():
            with self.subTest(setting=name):
                self.assertIn(f'{name}: "${{{name}:-{default}}}"', gateway)

    def test_inbox_proposer_models_are_explicit_and_independent_in_compose(self):
        compose = (ROOT / "compose.yaml").read_text(encoding="utf-8")
        gateway = compose.split("\n    gateway:\n", 1)[1].split("\n    gateway-dev:\n", 1)[0]
        expected = {
            "WIKI_INBOX_PROPOSER_1_MODEL": "openai/gpt-6-luna",
            "WIKI_INBOX_PROPOSER_2_MODEL": "openai/gpt-6-luna",
            "WIKI_INBOX_PROPOSER_3_MODEL": "openai/gpt-6-luna",
        }
        for name, model in expected.items():
            with self.subTest(setting=name):
                self.assertEqual(
                    re.findall(rf"^[ \t]+{name}: ([^\n]+)$", gateway, flags=re.MULTILINE),
                    [model],
                )

        example = (ROOT / ".env.example").read_text(encoding="utf-8")
        for name in expected:
            with self.subTest(example_setting=name):
                self.assertIsNone(re.search(rf"^{name}\s*=", example, flags=re.MULTILINE))

    def test_wiki_role_models_are_documented_without_active_example_assignments(self):
        example = (ROOT / ".env.example").read_text(encoding="utf-8")
        for name in ("WIKI_SUPERVISOR_MODEL", "WIKI_SUBAGENT_MODEL", "WIKI_DECISIONS_MODEL"):
            with self.subTest(setting=name):
                self.assertIsNotNone(re.search(rf"^#.*\b{name}\b", example, flags=re.MULTILINE))
                self.assertIsNone(re.search(rf"^{name}\s*=", example, flags=re.MULTILINE))
        self.assertIn("compose.yaml", example)
        self.assertIn("apps/execution-plane/README.md", example)
        self.assertIn("apps/execution-plane/docs/scaledown-classifier-validation.md", example)

    def test_sensitive_provider_configuration_is_empty(self):
        example = (ROOT / ".env.example").read_text(encoding="utf-8")
        for name in ("MISTRAL_API_KEY", "ELEVENLABS_API_KEY", "WIKI_ELEVENLABS_WEBHOOK_SECRET", "WIKI_FFS_SERVICE_TOKEN"):
            self.assertIn(f"{name}=\n", example)
        self.assertIn("WIKI_FFS_DOCUMENT_MAX_BYTES=67108864\n", example)

    def test_manual_limit_attestations_are_absent_from_runtime(self):
        example = (ROOT / ".env.example").read_text(encoding="utf-8")
        config = (APP / "config" / "wiki_conversion.php").read_text(encoding="utf-8")
        self.assertNotRegex(example, r"(?i)limits_verified")
        self.assertNotRegex(config, r"(?i)limits_verified")
        for relative in (
            "app/Services/Wiki/Conversion/MistralOcrProvider.php",
            "app/Services/Wiki/Conversion/ElevenLabsProvider.php",
        ):
            with self.subTest(runtime=relative):
                runtime = (APP / relative).read_text(encoding="utf-8")
                self.assertNotRegex(runtime, r"(?i)limits_verified")

    def test_wiki_callback_keys_and_service_dispatch_route_to_control_plane(self):
        edge = (ROOT / "infra/edge/Caddyfile").read_text(encoding="utf-8")
        line = next(line for line in edge.splitlines() if "@control_plane path" in line)
        for path in ("/api/v1/wiki*", "/api/v1/internal/wiki*", "/.well-known/wiki-webhook-jwks.json"):
            self.assertIn(path, line)
        self.assertIn("replace signature REDACTED", edge)

    def test_usage_spool_reuses_ephemeral_redis_without_filesystem_storage(self):
        compose = (ROOT / "compose.yaml").read_text(encoding="utf-8")
        gateway = compose.split("\n    gateway:\n", 1)[1].split("\n    gateway-dev:\n", 1)[0]
        self.assertIn('EXECUTION_USAGE_REDIS_PREFIX: "envai:local:execution-usage"', gateway)
        self.assertIn('REDIS_URL: "redis://redis:6379/0"', gateway)
        self.assertNotIn("envai-usage-spool", compose)
        self.assertNotIn("volumes:", gateway)
        self.assertNotIn("EXECUTION_USAGE_SPOOL_DIR", compose)
        example = (ROOT / ".env.example").read_text(encoding="utf-8")
        self.assertIn("# EXECUTION_USAGE_REDIS_PREFIX is deployment-specific", example)
        self.assertNotRegex(example, r"(?m)^EXECUTION_USAGE_REDIS_PREFIX=")
        redis = compose.split("\n    redis:\n", 1)[1].split("\n    mailpit:\n", 1)[0]
        self.assertIn('["redis-server", "--save", "", "--appendonly", "no"]', redis)
        self.assertNotIn("volumes:", redis)
        dockerfile = (ROOT / "Dockerfile.execution-plane").read_text(encoding="utf-8")
        self.assertNotIn("/var/lib/envai/usage", dockerfile)


if __name__ == "__main__":
    unittest.main()
