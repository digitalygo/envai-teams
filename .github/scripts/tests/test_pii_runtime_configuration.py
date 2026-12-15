import json
import os
import re
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path
from unittest import mock


ROOT = Path(__file__).resolve().parents[3]
SECRET_NAME = re.compile(r"TOKEN|SECRET|PASSWORD|KEK|KEY")
NONSECRET_KEY_SETTINGS = frozenset({"PII_DICTIONARY_KEY_ID"})
COMPOSE_RENDERERS = ("podman", "docker")
COMPOSE_DISCOVERY_VARIABLES = ("COMPOSE_FILE", "COMPOSE_PROFILES", "COMPOSE_ENV_FILES")
SERVICE_ANCHOR = r"(?:[ \t]+&[A-Za-z0-9_.-]+)?[ \t]*"


def is_secret_environment(name):
    return name not in NONSECRET_KEY_SETTINGS and SECRET_NAME.search(name) is not None


def duration_seconds(value):
    if isinstance(value, (int, float)):
        return float(value)
    total = 0.0
    for amount, unit in re.findall(r"(\d+(?:\.\d+)?)([hms])", value):
        total += float(amount) * {"h": 3600, "m": 60, "s": 1}[unit]
    return total


def compose_commands(which=None):
    locate = which or shutil.which
    commands = []
    for executable in COMPOSE_RENDERERS:
        path = locate(executable)
        if path is not None:
            commands.append([path, "compose"])
    return commands


def render_environment(settings=None):
    environment = {
        name: value
        for name, value in os.environ.items()
        if not name.startswith("PII_") and not is_secret_environment(name)
    }
    for name in COMPOSE_DISCOVERY_VARIABLES:
        environment.pop(name, None)
    for name, value in (settings or {}).items():
        if is_secret_environment(name):
            raise AssertionError(f"Refusing to render secret setting {name}")
        environment[name] = value
    return environment


def render_compose(commands, environment, runner=None):
    execute = runner or subprocess.run
    failures = []
    for command in commands:
        completed = execute(
            [
                *command,
                "--project-directory",
                str(ROOT),
                "--env-file",
                os.devnull,
                "-f",
                str(ROOT / "compose.yaml"),
                "config",
                "--format",
                "json",
            ],
            cwd=ROOT,
            env=environment,
            capture_output=True,
            text=True,
            check=False,
        )
        if completed.returncode == 0:
            try:
                return json.loads(completed.stdout)
            except json.JSONDecodeError:
                failures.append(f"{Path(command[0]).name}: invalid JSON output")
                continue
        failures.append(f"{Path(command[0]).name}: exit code {completed.returncode}")
    if not failures:
        raise AssertionError(
            "compose.yaml cannot be rendered: install Podman with a Compose provider "
            "or Docker with the Compose plugin"
        )
    raise AssertionError(
        "compose.yaml cannot be rendered by any available Compose implementation: "
        + "; ".join(failures)
    )


def canonical_compose(settings=None):
    return render_compose(compose_commands(), render_environment(settings))


def service_block(compose, name):
    services = compose.split("services:\n", 1)[1].split("\nnetworks:\n", 1)[0]
    match = re.search(
        rf"(?ms)^    {re.escape(name)}:{SERVICE_ANCHOR}\n"
        rf"(.*?)(?=^    [A-Za-z0-9_-]+:{SERVICE_ANCHOR}\n|\Z)",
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

    def test_pii_defaults_to_the_local_analyzer_but_remains_opt_in(self):
        gateway = service_block(self.compose_text, "gateway")
        self.assertEqual(
            setting_expression(gateway, "PII_API_URL"),
            "${PII_API_URL:-http://pii:5005}",
        )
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

    def test_pii_service_uses_the_shared_token_placeholder_without_other_secrets(self):
        gateway = service_block(self.compose_text, "gateway")
        pii = service_block(self.compose_text, "pii")
        self.assertEqual(setting_expression(pii, "PII_API_TOKEN"), "${PII_API_TOKEN:-}")
        self.assertEqual(
            setting_expression(pii, "PII_API_TOKEN"),
            setting_expression(gateway, "PII_API_TOKEN"),
        )
        for name in (
            "PII_API_URL",
            "PII_DICTIONARY_KEK",
            "PII_DICTIONARY_PREVIOUS_KEYS",
            "DATABASE_URL",
            "DIRECT_DATABASE_URL",
            "OPENROUTER_API_KEY",
            "SPRITES_TOKEN",
            "AWS_SECRET_ACCESS_KEY",
        ):
            with self.subTest(setting=name):
                self.assertNotIn(name, pii)
        self.assertNotRegex(pii, r"(?m)^        (?:ports|env_file):")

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

    def test_service_block_resolves_anchored_services_up_to_the_next_anchor(self):
        compose = (
            "services:\n"
            "    queue-worker: &queue-worker\n"
            "        image: sail-8.5/app\n"
            "        environment:\n"
            '            PII_DICTIONARY_RETENTION_DAYS: "${PII_DICTIONARY_RETENTION_DAYS:-14}"\n'
            "    protected-ocr-worker: &protected-ocr-worker\n"
            "        <<: *queue-worker\n"
            "        command: php artisan queue:work protected-ocr\n"
            "networks:\n"
            "    sail:\n"
        )
        anchored = service_block(compose, "queue-worker")
        following = service_block(compose, "protected-ocr-worker")
        self.assertEqual(
            setting_expression(anchored, "PII_DICTIONARY_RETENTION_DAYS"),
            "${PII_DICTIONARY_RETENTION_DAYS:-14}",
        )
        self.assertIn("<<: *queue-worker", following)
        self.assertNotIn("<<: *queue-worker", anchored)
        self.assertNotIn("protected-ocr", anchored)
        with self.assertRaises(AssertionError):
            service_block(compose, "missing")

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


class TestPIIComposeService(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.compose = canonical_compose()

    def service(self, name):
        return self.compose["services"][name]

    def test_pii_service_is_default_hardened_and_built_from_the_sibling_checkout(self):
        pii = self.service("pii")
        self.assertEqual(
            Path(pii["build"]["context"]), (ROOT.parent / "envai-pii").resolve()
        )
        self.assertEqual(pii["build"]["dockerfile"], "Dockerfile")
        self.assertEqual(pii["image"], "envai-pii:local")
        self.assertNotIn("profiles", pii)
        self.assertEqual(pii["user"], "10001:10001")
        self.assertTrue(pii["read_only"])
        self.assertEqual(pii["cap_drop"], ["ALL"])
        self.assertIn("no-new-privileges:true", pii["security_opt"])
        self.assertEqual(pii["restart"], "unless-stopped")
        self.assertNotIn("ports", pii)
        self.assertNotIn("env_file", pii)
        self.assertNotIn("volumes", pii)
        self.assertNotIn("depends_on", pii)
        self.assertEqual(int(pii["mem_limit"]), 6 * 1024**3)
        self.assertEqual(float(pii["cpus"]), 2.0)
        self.assertEqual(int(pii["pids_limit"]), 512)
        self.assertEqual(pii["logging"]["driver"], "json-file")
        self.assertEqual(pii["logging"]["options"]["max-size"], "10m")
        self.assertEqual(pii["logging"]["options"]["max-file"], "3")
        self.assertEqual(
            set(pii["tmpfs"]),
            {
                "/home/app:rw,noexec,nosuid,size=64m,mode=1777",
                "/tmp:rw,noexec,nosuid,size=256m,mode=1777",
            },
        )
        healthcheck = pii["healthcheck"]
        command = " ".join(healthcheck["test"])
        self.assertIn("urllib.request", command)
        self.assertIn("/health", command)
        self.assertIn("PII_PORT", command)
        self.assertEqual(duration_seconds(healthcheck["start_period"]), 180)
        self.assertEqual(duration_seconds(healthcheck["interval"]), 30)
        self.assertEqual(duration_seconds(healthcheck["timeout"]), 10)
        self.assertEqual(healthcheck["retries"], 10)

    def test_pii_build_context_honors_explicit_nonsecret_override(self):
        with tempfile.TemporaryDirectory() as directory:
            custom = Path(directory).resolve()
            compose = canonical_compose(settings={"PII_BUILD_CONTEXT": str(custom)})
        self.assertEqual(Path(compose["services"]["pii"]["build"]["context"]), custom)

    def test_default_render_ignores_ambient_pii_and_secret_settings(self):
        ambient = {
            "PII_BUILD_CONTEXT": "/tmp/ambient-pii-build-context",
            "OPENROUTER_API_KEY": "ambient-secret-value",
            "COMPOSE_FILE": "/tmp/ambient-compose.yaml",
            "COMPOSE_PROFILES": "ambient",
            "COMPOSE_ENV_FILES": "/tmp/ambient.env",
        }
        with mock.patch.dict(os.environ, ambient, clear=False):
            environment = render_environment()
            compose = canonical_compose()
        for name in ambient:
            with self.subTest(setting=name):
                self.assertNotIn(name, environment)
        self.assertEqual(
            Path(compose["services"]["pii"]["build"]["context"]),
            (ROOT.parent / "envai-pii").resolve(),
        )
        self.assertEqual(
            compose["services"]["gateway"]["environment"]["OPENROUTER_API_KEY"], ""
        )

    def test_pii_internal_network_is_internal_and_shared_only_with_gateway(self):
        network = self.compose["networks"]["pii-internal"]
        self.assertEqual(network["driver"], "bridge")
        self.assertTrue(network["internal"])
        members = {
            name
            for name, service in self.compose["services"].items()
            if "pii-internal" in (service.get("networks") or {})
        }
        self.assertEqual(members, {"gateway", "pii"})
        self.assertEqual(
            set(self.service("gateway")["networks"]), {"sail", "pii-internal"}
        )
        self.assertEqual(set(self.service("pii")["networks"]), {"pii-internal"})

    def test_pii_receives_only_the_gateway_token_and_no_dictionary_or_provider_secrets(self):
        pii_environment = self.service("pii")["environment"]
        gateway_environment = self.service("gateway")["environment"]
        self.assertEqual(
            pii_environment,
            {
                "HF_HUB_OFFLINE": "1",
                "OMP_NUM_THREADS": "2",
                "PII_API_TOKEN": "",
                "PII_HOST": "0.0.0.0",
                "PII_PORT": "5005",
                "TRANSFORMERS_OFFLINE": "1",
            },
        )
        self.assertEqual(
            pii_environment["PII_API_TOKEN"], gateway_environment["PII_API_TOKEN"]
        )
        self.assertEqual(pii_environment["PII_API_TOKEN"], "")
        self.assertEqual(gateway_environment["PII_API_URL"], "http://pii:5005")
        self.assertEqual(gateway_environment["PII_DICTIONARY_KEK"], "")
        for name in (
            "PII_DICTIONARY_KEK",
            "PII_DICTIONARY_PREVIOUS_KEYS",
            "DATABASE_URL",
            "DIRECT_DATABASE_URL",
            "OPENROUTER_API_KEY",
            "SPRITES_TOKEN",
            "AWS_SECRET_ACCESS_KEY",
        ):
            with self.subTest(setting=name):
                self.assertNotIn(name, pii_environment)

    def test_gateway_keeps_unprotected_turns_available_without_a_hard_pii_dependency(self):
        gateway = self.service("gateway")
        self.assertEqual(
            set(gateway["depends_on"]), {"pgbouncer", "redis", "control-plane"}
        )
        self.assertNotIn("pii", gateway["depends_on"])
        self.assertEqual(gateway["environment"]["PII_API_URL"], "http://pii:5005")
        self.assertEqual(gateway["environment"]["PII_API_TOKEN"], "")
        self.assertEqual(gateway["environment"]["PII_DICTIONARY_KEK"], "")
        self.assertEqual(gateway["environment"]["PII_DICTIONARY_PREVIOUS_KEYS"], "")
        self.assertNotIn("depends_on", self.service("pii"))


class TestComposeRendererSelection(unittest.TestCase):
    def test_podman_is_preferred_over_docker(self):
        paths = {"podman": "/usr/bin/podman", "docker": "/usr/bin/docker"}
        self.assertEqual(
            compose_commands(which=paths.get),
            [["/usr/bin/podman", "compose"], ["/usr/bin/docker", "compose"]],
        )

    def test_docker_is_used_when_podman_is_unavailable(self):
        self.assertEqual(
            compose_commands(which={"docker": "/usr/bin/docker"}.get),
            [["/usr/bin/docker", "compose"]],
        )

    def test_render_raises_when_no_compose_renderer_is_available(self):
        self.assertEqual(compose_commands(which={}.get), [])
        with self.assertRaises(AssertionError):
            render_compose([], {})

    def test_render_uses_an_empty_environment_file(self):
        commands = []

        def runner(command, **kwargs):
            commands.append(command)
            return subprocess.CompletedProcess(
                command,
                0,
                stdout=json.dumps({"services": {}}),
                stderr="",
            )

        render_compose([["/usr/bin/podman", "compose"]], {}, runner=runner)
        self.assertEqual(
            commands[0][commands[0].index("--env-file") + 1], os.devnull
        )

    def test_podman_render_failure_falls_back_to_docker(self):
        attempts = []

        def runner(command, **kwargs):
            attempts.append(Path(command[0]).name)
            if Path(command[0]).name == "podman":
                return subprocess.CompletedProcess(
                    command, 1, stdout="", stderr=""
                )
            return subprocess.CompletedProcess(
                command,
                0,
                stdout=json.dumps({"services": {}}),
                stderr="",
            )

        result = render_compose(
            [["/usr/bin/podman", "compose"], ["/usr/bin/docker", "compose"]],
            {},
            runner=runner,
        )
        self.assertEqual(result, {"services": {}})
        self.assertEqual(attempts, ["podman", "docker"])

    def test_invalid_json_output_falls_back_to_the_next_renderer(self):
        attempts = []

        def runner(command, **kwargs):
            attempts.append(Path(command[0]).name)
            if Path(command[0]).name == "podman":
                return subprocess.CompletedProcess(
                    command, 0, stdout="not-json", stderr=""
                )
            return subprocess.CompletedProcess(
                command,
                0,
                stdout=json.dumps({"services": {}}),
                stderr="",
            )

        result = render_compose(
            [["/usr/bin/podman", "compose"], ["/usr/bin/docker", "compose"]],
            {},
            runner=runner,
        )
        self.assertEqual(result, {"services": {}})
        self.assertEqual(attempts, ["podman", "docker"])

    def test_render_raises_only_when_every_renderer_fails(self):
        attempts = []

        def runner(command, **kwargs):
            attempts.append(Path(command[0]).name)
            return subprocess.CompletedProcess(
                command,
                1,
                stdout="captured-output",
                stderr="captured-error",
            )

        with self.assertRaises(AssertionError) as raised:
            render_compose(
                [["/usr/bin/podman", "compose"], ["/usr/bin/docker", "compose"]],
                {},
                runner=runner,
            )
        self.assertEqual(attempts, ["podman", "docker"])
        self.assertNotIn("captured-output", str(raised.exception))
        self.assertNotIn("captured-error", str(raised.exception))

    def test_explicit_render_settings_must_be_nonsecret(self):
        self.assertEqual(
            render_environment({"PII_BUILD_CONTEXT": "/tmp/custom-pii"})[
                "PII_BUILD_CONTEXT"
            ],
            "/tmp/custom-pii",
        )
        with self.assertRaises(AssertionError):
            render_environment({"PII_API_TOKEN": "secret-value"})


if __name__ == "__main__":
    unittest.main()
