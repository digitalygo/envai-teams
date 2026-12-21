import os
import re
import subprocess
import tempfile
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
    def test_transcription_upload_limit_is_three_decimal_gigabytes(self):
        for relative in ("docker/8.5/php.ini", "docker/production/php-production.ini"):
            with self.subTest(configuration=relative):
                path = APP / relative
                self.assertEqual(setting(path, "upload_max_filesize"), "3000000000")
                self.assertEqual(int(setting(path, "post_max_size")), 3_001_000_000)
                self.assertGreaterEqual(int(setting(path, "max_input_time")), 3600)

    def test_large_request_exception_is_scoped_to_wiki_source_uploads(self):
        apache = (APP / "docker/production/apache-global.conf").read_text(encoding="utf-8")
        edge = (ROOT / "infra/edge/Caddyfile").read_text(encoding="utf-8")
        path = "^/api/v1/workspaces/[^/]+/files/sources/?$"
        self.assertIn("\nLimitRequestBody 1001000000\n", apache)
        self.assertIn(f'<LocationMatch "{path}">\n    LimitRequestBody 0\n</LocationMatch>', apache)
        self.assertEqual(apache.count("LimitRequestBody 0"), 1)
        self.assertIn(f"method POST\n\t\tpath_regexp wiki_source_upload {path}", edge)
        self.assertIn("handle @wiki_source_upload {\n\t\trequest_body {\n\t\t\tmax_size 3001000000", edge)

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
        ci_dockerfile = (ROOT / ".github/ci/control-plane.Dockerfile").read_text(encoding="utf-8")
        for token in ("ffmpeg", "poppler-utils", "qpdf", "fonts-dejavu-core", "python3-reportlab", "docker-cli", "docker-compose"):
            self.assertRegex(ci_dockerfile, rf"\b{re.escape(token)}\b")
        workflow = (ROOT / ".github/workflows/control-plane-ci.yml").read_text(encoding="utf-8")
        self.assertIn("python3 ../../.github/scripts/provision-media-tools.py --check", workflow)
        helper = (ROOT / ".github/scripts/provision-media-tools.py").read_text(encoding="utf-8")
        for token in ("ffmpeg", "ffprobe", "poppler-utils", "pdfinfo", "qpdf", "--no-install-recommends"):
            self.assertIn(token, helper)

    def test_ci_control_plane_runtime_pins_and_isolation_contract(self):
        ci_dockerfile_path = ROOT / ".github/ci/control-plane.Dockerfile"
        self.assertTrue(ci_dockerfile_path.is_file(), f"Missing {ci_dockerfile_path}")
        ci_dockerfile = ci_dockerfile_path.read_text(encoding="utf-8")
        prod_dockerfile = (ROOT / "Dockerfile.control-plane").read_text(encoding="utf-8")
        php_pin = re.search(r"FROM (php:8\.5\.12-cli@sha256:[0-9a-f]{64})", prod_dockerfile)
        composer_pin = re.search(r"COPY --from=(composer:2\.10\.3@sha256:[0-9a-f]{64})", prod_dockerfile)
        redis_sha = re.search(r"([0-9a-f]{64})\s+/tmp/redis-6\.3\.0\.tgz", prod_dockerfile)
        self.assertIsNotNone(php_pin)
        self.assertIsNotNone(composer_pin)
        self.assertIsNotNone(redis_sha)
        self.assertIn(f"FROM docker.io/library/{composer_pin.group(1)} AS composer", ci_dockerfile)
        self.assertIn(
            "FROM docker.io/library/php:8.5.13-cli@sha256:feab1da432e89e2de60c795400be1f4b00d6bc76f50c79c0692c186fa3cce0b1",
            ci_dockerfile.splitlines(),
        )
        self.assertIn("COPY --from=composer /usr/bin/composer /usr/bin/composer", ci_dockerfile)
        self.assertNotIn("COPY --from=composer:", ci_dockerfile)
        self.assertIn("https://pecl.php.net/get/redis-6.3.0.tgz", ci_dockerfile)
        self.assertIn(redis_sha.group(1), ci_dockerfile)
        self.assertIn('docker-php-ext-install -j"$(nproc)" redis', ci_dockerfile)
        self.assertIn("memory_limit = 1G", ci_dockerfile)
        self.assertIn("/usr/local/etc/php/conf.d/99-ci.ini", ci_dockerfile)
        self.assertNotIn("memory_limit = -1", ci_dockerfile)
        self.assertIn('PHP_VERSION === "8.5.13"', ci_dockerfile)
        self.assertIn('ini_get("memory_limit") === "1G"', ci_dockerfile)
        self.assertIn("exit 1;", ci_dockerfile)

        ci_helper_path = ROOT / ".github/ci/control-plane-ci.sh"
        self.assertTrue(ci_helper_path.is_file(), f"Missing {ci_helper_path}")
        ci_helper = ci_helper_path.read_text(encoding="utf-8")
        self.assertIn("--cidfile", ci_helper)
        self.assertNotIn('docker rm -f "$CI_CONTAINER_NAME"', ci_helper)
        self.assertIn("--cap-drop=ALL", ci_helper)
        self.assertIn("--security-opt=no-new-privileges", ci_helper)
        self.assertIn('--user "$(id -u):$(id -g)"', ci_helper)
        self.assertIn("CI_SERVICE_NETWORK", ci_helper)
        self.assertIn('PHP_VERSION === "8.5.13"', ci_helper)
        self.assertIn('ini_get("memory_limit") === "1G"', ci_helper)
        self.assertNotIn("docker.sock", ci_helper)
        self.assertNotIn("GITHUB_TOKEN", ci_helper)
        self.assertNotIn("source=$GITHUB_WORKSPACE,target=/work", ci_helper)
        self.assertIn("ls-files -z", ci_helper)
        self.assertIn("--no-recursion", ci_helper)

        workflow = (ROOT / ".github/workflows/control-plane-ci.yml").read_text(encoding="utf-8")
        self.assertNotIn("shivammathur/setup-php", workflow)
        self.assertEqual(2, workflow.count("persist-credentials: false"))
        self.assertIn("CI_SERVICE_NETWORK: ${{ job.services.pgsql.network }}", workflow)
        self.assertIn("DB_HOST: pgsql", workflow)
        self.assertIn("REDIS_HOST: redis", workflow)
        self.assertNotIn("5432:5432", workflow)
        self.assertNotIn("6379:6379", workflow)
        self.assertNotIn("docker.sock", workflow)
        self.assertNotIn("GITHUB_TOKEN", workflow)
        self.assertEqual(2, workflow.count("composer install --no-interaction --no-progress --prefer-dist"))
        self.assertIn("php artisan test --compact", workflow)
        self.assertIn("./vendor/bin/pint --test", workflow)
        self.assertEqual(2, workflow.count("if: always()"))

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

    def test_ci_helper_enforces_network_isolation_and_fail_closed_guards(self):
        helper = ROOT / ".github/ci/control-plane-ci.sh"
        with tempfile.TemporaryDirectory() as tmp:
            tmp_path = Path(tmp)
            bin_dir = tmp_path / "bin"
            containers_dir = tmp_path / "containers"
            fixture_repo = tmp_path / "fixture-repo"
            bin_dir.mkdir()
            containers_dir.mkdir()
            fixture_repo.mkdir()

            (fixture_repo / ".gitattributes").write_text("/.github export-ignore\n", encoding="utf-8")
            (fixture_repo / ".gitignore").write_text(
                ".env\napps/control-plane/storage/logs/*\n!apps/control-plane/storage/logs/.gitignore\n",
                encoding="utf-8",
            )
            (fixture_repo / ".github/ci").mkdir(parents=True)
            (fixture_repo / ".github/scripts").mkdir(parents=True)
            (fixture_repo / "apps/control-plane/storage/logs").mkdir(parents=True)
            (fixture_repo / ".github/ci/control-plane.Dockerfile").write_text("FROM scratch\n", encoding="utf-8")
            original_helper_copy = fixture_repo / ".github/ci/control-plane-ci.sh"
            original_helper_copy.write_text("#!/usr/bin/env bash\necho original-helper\n", encoding="utf-8")
            original_helper_copy.chmod(0o755)
            (fixture_repo / ".github/scripts/provision-media-tools.py").write_text("print('ok')\n", encoding="utf-8")
            (fixture_repo / "apps/control-plane/composer.json").write_text("{}\n", encoding="utf-8")
            (fixture_repo / "apps/control-plane/storage/logs/.gitignore").write_text("*\n!.gitignore\n", encoding="utf-8")
            (fixture_repo / "apps/control-plane/composer-link.json").symlink_to("composer.json")

            for git_cmd in (
                ["git", "init", "-q"],
                ["git", "config", "user.email", "ci-test@example.invalid"],
                ["git", "config", "user.name", "CI Test"],
                ["git", "add", "."],
                ["git", "commit", "-q", "-m", "fixture"],
            ):
                subprocess.run(git_cmd, cwd=fixture_repo, check=True)

            (fixture_repo / ".env").write_text("APP_KEY=secret\n", encoding="utf-8")
            (fixture_repo / "apps/control-plane/storage/logs/ignored.log").write_text("ignored\n", encoding="utf-8")

            docker_log = tmp_path / "docker.log"
            docker_stub = bin_dir / "docker"
            docker_stub.write_text(
                "\n".join((
                    "#!/usr/bin/env bash",
                    f"printf '%s\\n' \"$*\" >> '{docker_log}'",
                    "case \"$1\" in",
                    "  build)",
                    "    [ \"${DOCKER_FAIL_BUILD:-0}\" = \"1\" ] && exit 1",
                    "    iid_file=''",
                    "    while [ \"$#\" -gt 0 ]; do",
                    "      if [ \"$1\" = \"--iidfile\" ]; then iid_file=\"$2\"; shift 2; else shift; fi",
                    "    done",
                    "    printf 'sha256:testimage' > \"$iid_file\"",
                    "    ;;",
                    "  run)",
                    "    [ \"${DOCKER_FAIL_RUN:-0}\" = \"1\" ] && exit 1",
                    "    cid_file=''",
                    "    while [ \"$#\" -gt 0 ]; do",
                    "      if [ \"$1\" = \"--cidfile\" ]; then cid_file=\"$2\"; shift 2; else shift; fi",
                    "    done",
                    "    cid=\"cid-$(date +%s%N)-$$\"",
                    "    printf '%s\\n' \"$cid\" > \"$cid_file\"",
                    f"    : > '{containers_dir}/'\"$cid\"",
                    "    ;;",
                    "  rm)",
                    "    cid=\"${@: -1}\"",
                    "    if [ \"${DOCKER_FAIL_RM:-0}\" = \"1\" ]; then",
                    "      printf 'cannot remove %s\\n' \"$cid\" >&2",
                    "      exit 1",
                    "    fi",
                    f"    [ -e '{containers_dir}/'\"$cid\" ] || exit 1",
                    f"    rm -f '{containers_dir}/'\"$cid\"",
                    "    ;;",
                    "  inspect)",
                    "    cid=\"${@: -1}\"",
                    f"    [ -e '{containers_dir}/'\"$cid\" ]",
                    "    ;;",
                    "  exec)",
                    "    shift",
                    "    while [[ \"$1\" == -* ]]; do shift; done",
                    "    shift",
                    "    exec \"$@\"",
                    "    ;;",
                    "  *)",
                    "    exit 64",
                    "    ;;",
                    "esac",
                )) + "\n",
                encoding="utf-8",
            )
            docker_stub.chmod(0o755)

            base_env = {
                "PATH": f"{bin_dir}:{os.environ['PATH']}",
                "RUNNER_TEMP": str(tmp_path / "runner_temp"),
                "GITHUB_WORKSPACE": str(fixture_repo),
                "CI_CONTAINER_NAME": "envai-ci-phpunit-123-1",
                "APP_KEY": "base64:testing",
                "APP_ENV": "testing",
                "CI": "true",
                "GITHUB_ACTIONS": "true",
                "GITHUB_TOKEN": "should-never-leak",
            }
            Path(base_env["RUNNER_TEMP"]).mkdir()

            pre_cleanup = subprocess.run(
                ["bash", str(helper), "cleanup"],
                env=base_env,
                capture_output=True,
                text=True,
            )
            self.assertEqual(pre_cleanup.returncode, 0, msg=pre_cleanup.stderr)
            self.assertFalse(docker_log.exists())

            missing_net = subprocess.run(
                ["bash", str(helper), "start", "--require-network"],
                env=base_env,
                capture_output=True,
                text=True,
            )
            self.assertNotEqual(missing_net.returncode, 0)
            self.assertIn("CI_SERVICE_NETWORK", missing_net.stderr)
            self.assertFalse(docker_log.exists())

            for fail_var in ("DOCKER_FAIL_BUILD", "DOCKER_FAIL_RUN"):
                fail_env = dict(base_env, **{fail_var: "1"})
                failed = subprocess.run(
                    ["bash", str(helper), "start"],
                    env=fail_env,
                    capture_output=True,
                    text=True,
                )
                self.assertNotEqual(failed.returncode, 0)
                noop_cleanup = subprocess.run(
                    ["bash", str(helper), "cleanup"],
                    env=base_env,
                    capture_output=True,
                    text=True,
                )
                self.assertEqual(noop_cleanup.returncode, 0, msg=noop_cleanup.stderr)
                self.assertNotIn("rm -f", docker_log.read_text(encoding="utf-8"))
                docker_log.unlink()

            net_env = dict(base_env)
            net_env.update({
                "CI_SERVICE_NETWORK": "github_network_abc",
                "DB_CONNECTION": "pgsql",
                "DB_HOST": "pgsql",
                "DB_PORT": "5432",
                "DB_DATABASE": "testing",
                "DB_USERNAME": "envai",
                "DB_PASSWORD": "envai",
                "REDIS_HOST": "redis",
                "REDIS_PORT": "6379",
            })
            started = subprocess.run(
                ["bash", str(helper), "start", "--require-network"],
                env=net_env,
                capture_output=True,
                text=True,
            )
            self.assertEqual(started.returncode, 0, msg=started.stdout + started.stderr)
            cid_file = Path(base_env["RUNNER_TEMP"]) / "envai-ci-phpunit-123-1.cid"
            owned_cid = cid_file.read_text(encoding="utf-8").strip()
            logged = docker_log.read_text(encoding="utf-8")
            self.assertIn("--network github_network_abc", logged)
            self.assertIn(f"--cidfile {cid_file}", logged)
            self.assertIn("--cap-drop=ALL", logged)
            self.assertIn("--security-opt=no-new-privileges", logged)
            self.assertIn("-e DB_HOST", logged)
            self.assertIn("-e REDIS_HOST", logged)
            self.assertNotIn("GITHUB_TOKEN", logged)
            self.assertNotIn("docker.sock", logged)
            self.assertNotIn("rm -f envai-ci-phpunit-123-1", logged)
            self.assertNotIn(f"source={fixture_repo},target=/work", logged)

            work_mount_match = re.search(r"type=bind,source=([^,\s]+),target=/work", logged)
            self.assertIsNotNone(work_mount_match, msg=logged)
            mounted_work = Path(work_mount_match.group(1))
            self.assertNotEqual(mounted_work.resolve(), fixture_repo.resolve())
            self.assertTrue(mounted_work.is_relative_to(Path(base_env["RUNNER_TEMP"])))
            self.assertEqual(mounted_work.stat().st_mode & 0o777, 0o700)
            self.assertTrue((mounted_work / ".github/scripts/provision-media-tools.py").is_file())
            self.assertTrue((mounted_work / "apps/control-plane/composer.json").is_file())
            self.assertTrue((mounted_work / "apps/control-plane/storage/logs").is_dir())
            self.assertTrue((mounted_work / "apps/control-plane/storage/logs/.gitignore").is_file())
            self.assertTrue((mounted_work / ".github/ci/control-plane-ci.sh").stat().st_mode & 0o111)
            self.assertTrue((mounted_work / "apps/control-plane/composer-link.json").is_symlink())
            self.assertFalse((mounted_work / ".git").exists())
            self.assertFalse((mounted_work / ".env").exists())
            self.assertFalse((mounted_work / "apps/control-plane/storage/logs/ignored.log").exists())

            (mounted_work / "apps/control-plane/storage/logs/nonroot-write.log").write_text("ok\n", encoding="utf-8")
            (mounted_work / ".github/ci/control-plane-ci.sh").write_text("modified-in-copy\n", encoding="utf-8")
            self.assertEqual(
                original_helper_copy.read_text(encoding="utf-8"),
                "#!/usr/bin/env bash\necho original-helper\n",
            )
            self.assertFalse((fixture_repo / "apps/control-plane/storage/logs/nonroot-write.log").exists())

            fake_php = bin_dir / "php"
            fake_php.write_text(
                "\n".join((
                    "#!/usr/bin/env bash",
                    "if [ \"$1\" = \"-m\" ]; then",
                    '  echo -m >> "$RUNNER_TEMP/php-calls"',
                    "  printf '%s\\n' $FAKE_PHP_MODULES",
                    "  printf '%262144s\\n' trailing-output",
                    '  exit "${FAKE_PHP_MODULE_STATUS:-0}"',
                    "fi",
                    "if [ \"${FAKE_PHP_VERSION:-8.5.13}\" = \"8.5.13\" ] && [ \"${FAKE_PHP_MEMORY_LIMIT:-1G}\" = \"1G\" ]; then exit 0; fi",
                    "exit 1",
                )) + "\n",
                encoding="utf-8",
            )
            fake_php.chmod(0o755)
            modules = "gd pdo_pgsql pgsql sqlite3 pdo_sqlite mbstring xml xmlreader dom zip bcmath sodium intl pcntl redis"
            base_env["FAKE_PHP_MODULES"] = modules
            good_php = subprocess.run(
                ["bash", str(helper), "verify"],
                env=base_env,
                capture_output=True,
                text=True,
            )
            self.assertEqual(good_php.returncode, 0, msg=good_php.stdout + good_php.stderr)

            calls = Path(base_env["RUNNER_TEMP"]) / "php-calls"
            self.assertEqual(calls.read_text(encoding="utf-8").splitlines(), ["-m"])

            missing_dom = subprocess.run(
                ["bash", str(helper), "verify"],
                env=dict(base_env, FAKE_PHP_MODULES=modules.replace("dom", "random")),
                capture_output=True,
                text=True,
            )
            self.assertNotEqual(missing_dom.returncode, 0)
            self.assertIn("Missing required PHP extension: dom", missing_dom.stderr)

            failed_listing = subprocess.run(
                ["bash", str(helper), "verify"],
                env=dict(base_env, FAKE_PHP_MODULE_STATUS="7"),
                capture_output=True,
                text=True,
            )
            self.assertNotEqual(failed_listing.returncode, 0)
            self.assertIn("Failed to list PHP extensions", failed_listing.stderr)

            missing_mod = subprocess.run(
                ["bash", str(helper), "verify"],
                env=dict(base_env, FAKE_PHP_MODULES="pdo_pgsql redis"),
                capture_output=True,
                text=True,
            )
            self.assertNotEqual(missing_mod.returncode, 0)
            self.assertIn("Missing required PHP extension: gd", missing_mod.stderr)

            bad_memory = subprocess.run(
                ["bash", str(helper), "verify"],
                env=dict(base_env, FAKE_PHP_MEMORY_LIMIT="128M"),
                capture_output=True,
                text=True,
            )
            self.assertNotEqual(bad_memory.returncode, 0)

            bad_php = subprocess.run(
                ["bash", str(helper), "verify"],
                env=dict(base_env, FAKE_PHP_VERSION="8.5.12"),
                capture_output=True,
                text=True,
            )
            self.assertNotEqual(bad_php.returncode, 0)

            cleaned = subprocess.run(
                ["bash", str(helper), "cleanup"],
                env=base_env,
                capture_output=True,
                text=True,
            )
            self.assertEqual(cleaned.returncode, 0, msg=cleaned.stdout + cleaned.stderr)
            self.assertFalse(cid_file.exists())
            self.assertFalse(mounted_work.exists())
            cleanup_logged = docker_log.read_text(encoding="utf-8")
            self.assertIn(f"rm -f {owned_cid}", cleanup_logged)
            self.assertNotIn("rm -f envai-ci-phpunit-123-1", cleanup_logged)

            docker_log.unlink()
            pint_started = subprocess.run(
                ["bash", str(helper), "start"],
                env=base_env,
                capture_output=True,
                text=True,
            )
            self.assertEqual(pint_started.returncode, 0, msg=pint_started.stdout + pint_started.stderr)
            pint_logged = docker_log.read_text(encoding="utf-8")
            self.assertNotIn("--network", pint_logged)
            self.assertNotIn("-e DB_HOST", pint_logged)

            failed_cleanup = subprocess.run(
                ["bash", str(helper), "cleanup"],
                env=dict(base_env, DOCKER_FAIL_RM="1"),
                capture_output=True,
                text=True,
            )
            self.assertNotEqual(failed_cleanup.returncode, 0)
            self.assertIn("Failed to remove owned container", failed_cleanup.stderr)

            final_cleanup = subprocess.run(
                ["bash", str(helper), "cleanup"],
                env=base_env,
                capture_output=True,
                text=True,
            )
            self.assertEqual(final_cleanup.returncode, 0, msg=final_cleanup.stderr)


if __name__ == "__main__":
    unittest.main()
