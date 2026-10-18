import re
import unittest
from pathlib import Path


ROOT = Path(__file__).resolve().parents[3]


def service_block(compose, name):
    services = compose.split("services:\n", 1)[1].split("\nnetworks:\n", 1)[0]
    match = re.search(
        rf"(?ms)^    {re.escape(name)}:\n(.*?)(?=^    [A-Za-z0-9_-]+:\n|\Z)",
        services,
    )
    if match is None:
        raise AssertionError(f"Missing Compose service {name}")
    return match.group(1)


def setting_expression(service, name):
    match = re.search(
        rf'(?m)^[ \t]{{12}}{re.escape(name)}:[ \t]*"(\$\{{{re.escape(name)}:-[^}}]*\}})"$',
        service,
    )
    if match is None:
        raise AssertionError(f"Missing explicit Compose setting {name}")
    return match.group(1)


class TestPIIRuntimeConfiguration(unittest.TestCase):
    def setUp(self):
        self.compose_text = (ROOT / "compose.yaml").read_text(encoding="utf-8")
        self.example_text = (ROOT / ".env.example").read_text(encoding="utf-8")
        self.go_config = (
            ROOT / "apps/execution-plane/internal/gateway/pii.go"
        ).read_text(encoding="utf-8")
        self.go_handler = (
            ROOT / "apps/execution-plane/internal/gateway/handlers.go"
        ).read_text(encoding="utf-8")
        self.php_config = (
            ROOT / "apps/control-plane/config/pii.php"
        ).read_text(encoding="utf-8")
        self.openapi_text = (
            ROOT / "packages/contracts/openapi.yaml"
        ).read_text(encoding="utf-8")

    def test_pii_remains_opt_in_without_a_default_provider_dependency(self):
        gateway = service_block(self.compose_text, "gateway")
        self.assertEqual(setting_expression(gateway, "PII_API_URL"), "${PII_API_URL:-}")
        self.assertEqual(setting_expression(gateway, "PII_API_TOKEN"), "${PII_API_TOKEN:-}")
        self.assertEqual(setting_expression(gateway, "PII_DICTIONARY_KEK"), "${PII_DICTIONARY_KEK:-}")
        self.assertRegex(self.go_config, r"if baseURL == \"\" && token == \"\" && kek == \"\" \{\s+return nil, nil")
        self.assertRegex(self.go_config, r"days := 14")
        self.assertRegex(self.go_handler, r"anonymize := false")
        self.assertRegex(self.go_handler, r"if anonymize && a\.piiService == nil")
        message_request = self.openapi_text.split(
            "    ChatMessageRequest:\n", 1
        )[1].split("    ChatMessageAccepted:\n", 1)[0]
        self.assertRegex(
            message_request,
            r"(?ms)^        anonymize:\n          type: boolean\n          default: false$",
        )
        self.assertNotRegex(self.compose_text, r"(?m)^    pii(?:[-_][A-Za-z0-9_-]*)?:\s*$")

    def test_secret_placeholders_are_blank_and_nonsecret_settings_stay_in_compose(self):
        assignments = dict(
            re.findall(r"(?m)^([A-Z0-9_]+)=(.*)$", self.example_text)
        )
        for name in (
            "PII_API_TOKEN",
            "PII_DICTIONARY_KEK",
            "PII_DICTIONARY_PREVIOUS_KEYS",
        ):
            with self.subTest(secret=name):
                self.assertEqual(assignments.get(name), "")
        for name in (
            "PII_API_URL",
            "PII_DICTIONARY_KEY_ID",
            "PII_DICTIONARY_RETENTION_DAYS",
            "PII_ANALYSIS_TIMEOUT",
        ):
            with self.subTest(setting=name):
                self.assertNotIn(name, assignments)

    def test_compose_defaults_match_go_and_php_retention_defaults(self):
        gateway = service_block(self.compose_text, "gateway")
        expected_gateway = {
            "PII_ANALYSIS_TIMEOUT": "90s",
            "PII_DICTIONARY_KEY_ID": "v1",
            "PII_DICTIONARY_RETENTION_DAYS": "14",
        }
        for name, default in expected_gateway.items():
            with self.subTest(setting=name):
                self.assertEqual(
                    setting_expression(gateway, name), f"${{{name}:-{default}}}"
                )

        self.assertRegex(self.go_config, r"const defaultPIIAnalysisTimeout = 90 \* time\.Second")
        self.assertRegex(self.go_config, r"keyID = \"v1\"")
        self.assertRegex(self.go_config, r"days := 14")
        self.assertRegex(self.go_config, r"timeout > 5\*time\.Minute")
        self.assertRegex(
            self.php_config,
            r"'retention_days' => max\(1, \(int\) env\('PII_DICTIONARY_RETENTION_DAYS', 14\)\)",
        )

        for service_name in ("control-plane", "scheduler", "queue-worker"):
            with self.subTest(service=service_name):
                service = service_block(self.compose_text, service_name)
                self.assertEqual(
                    setting_expression(service, "PII_DICTIONARY_RETENTION_DAYS"),
                    "${PII_DICTIONARY_RETENTION_DAYS:-14}",
                )

    def test_previous_keyring_is_a_json_string_setting(self):
        gateway = service_block(self.compose_text, "gateway")
        self.assertEqual(
            setting_expression(gateway, "PII_DICTIONARY_PREVIOUS_KEYS"),
            "${PII_DICTIONARY_PREVIOUS_KEYS:-}",
        )
        self.assertIn("previous := map[string]string{}", self.go_config)
        self.assertIn("json.Unmarshal([]byte(raw), &previous)", self.go_config)
        self.assertNotRegex(
            gateway,
            r"(?m)^\s{12}PII_DICTIONARY_PREVIOUS_KEYS:\s*\{",
        )

    def test_restore_contract_documents_optional_assistant_tool_calls(self):
        canonical = (ROOT / "packages/contracts/openapi.yaml").read_bytes()
        generated = (ROOT / "docs/openapi.yaml").read_bytes()
        self.assertEqual(generated, canonical)
        contract = canonical.decode("utf-8")
        item = contract.split("    OrchestratorContextItem:\n", 1)[1].split(
            "    RestoreChatRequest:\n", 1
        )[0]
        self.assertIn("tool_calls:\n", item)
        self.assertIn("Optional provider tool calls retained for assistant entries", item)
        self.assertIn("omit from the compacted entry", item)


if __name__ == "__main__":
    unittest.main()
