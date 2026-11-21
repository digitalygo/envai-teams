import importlib.util
import io
import os
import re
import shutil
import subprocess
import sys
import tempfile
import unittest
from contextlib import redirect_stderr, redirect_stdout
from pathlib import Path
from unittest import mock


ROOT = Path(__file__).resolve().parents[3]
WORKFLOW = ROOT / ".github" / "workflows" / "control-plane-ci.yml"
HELPER = ROOT / ".github" / "scripts" / "provision-media-tools.py"
APP = ROOT / "apps" / "control-plane"

FFMPEG_ENCODERS = {
    "aac": " A....D aac                  AAC (Advanced Audio Coding)",
    "flac": " A....D flac                 FLAC (Free Lossless Audio Codec)",
    "libmp3lame": " A....D libmp3lame           libmp3lame MP3 (MPEG audio layer 3)",
    "mpeg4": " V.S... mpeg4                MPEG-4 part 2",
}
FFMPEG_FILTERS = {
    "adelay": " T.C adelay            A->A       Delay one or more audio channels.",
    "amix": " ..C amix              N->A       Audio mixing.",
    "aresample": " ... aresample         A->A       Resample audio data.",
    "asetpts": " ..C asetpts           A->A       Set PTS for the output audio frame.",
    "color": " ..C color             |->V       Provide an uniformly colored input.",
    "sine": " ... sine              |->A       Generate sine wave audio signal.",
}
FFMPEG_FORMATS = {
    "flac": " DE flac            raw FLAC",
    "mov": "  E mov             QuickTime / MOV",
    "mp3": " DE mp3             MP3 (MPEG audio layer 3)",
    "mp4": "  E mp4             MP4 (MPEG-4 Part 14)",
}
FFPROBE_OPTIONS = (
    "-of format          alias for -output_format",
    "-protocol_whitelist <string>     List of protocols that are allowed to be used",
    "-show_format        show format/container info",
    "-show_streams       show streams info",
)
QPDF_HELP = (
    "qpdf version 11.9.0",
    "Run qpdf --copyright to see copyright and license information.",
    "256-bit encryption is the default for the --encrypt form.",
    "--decrypt: remove encryption from input file",
    "--deterministic-id: generate ID deterministically",
    "--encrypt user-password owner-password key-length [options] --",
    "--password=password",
)
PDFINFO_HELP = (
    "Usage: pdfinfo [options] <PDF-file>",
    "  -upw <string>        : user password (for encrypted files)",
)
STEP_NAMES = (
    "Install audio conversion tools",
    "Provision audio and PDF conversion tools",
)
HELPER_MODULE = None


def load_helper():
    global HELPER_MODULE
    if HELPER_MODULE is None:
        specification = importlib.util.spec_from_file_location("provision_media_tools", HELPER)
        module = importlib.util.module_from_spec(specification)
        sys.modules[specification.name] = module
        specification.loader.exec_module(module)
        HELPER_MODULE = module
    return HELPER_MODULE


def provisioning_step_command():
    lines = WORKFLOW.read_text(encoding="utf-8").splitlines()
    names = "|".join(re.escape(name) for name in STEP_NAMES)
    for index, line in enumerate(lines):
        if re.fullmatch(rf"\s*- name: (?:{names})\s*", line) is None:
            continue
        step_indent = len(line) - len(line.lstrip())
        for cursor in range(index + 1, len(lines)):
            candidate = lines[cursor]
            if not candidate.strip():
                continue
            indent = len(candidate) - len(candidate.lstrip())
            if indent <= step_indent:
                break
            match = re.match(r"\s*run:\s*(.*)$", candidate)
            if match is None:
                continue
            inline = match.group(1).strip()
            if inline not in ("|", ">", "|-", ">-"):
                return inline
            body = []
            for nested in lines[cursor + 1:]:
                if not nested.strip():
                    body.append("")
                    continue
                nested_indent = len(nested) - len(nested.lstrip())
                if nested_indent <= indent:
                    break
                body.append(nested.strip())
            return "\n".join(body)
    raise AssertionError("workflow has no media tool provisioning step")


def shell_script(lines):
    return "#!/bin/sh\n" + "\n".join(lines) + "\n"


def ffmpeg_script(encoders=None, filters=None, formats=None):
    encoders = FFMPEG_ENCODERS if encoders is None else encoders
    filters = FFMPEG_FILTERS if filters is None else filters
    formats = FFMPEG_FORMATS if formats is None else formats
    lines = ["case \"$2\" in"]
    lines.append("  -version) printf '%s\\n' 'ffmpeg version 6.1.1-3ubuntu5' ;;")
    lines.append("  -encoders) printf '%s\\n' 'Encoders:' " + " ".join(
        f"'{value}'" for value in encoders.values()
    ) + " ;;")
    lines.append("  -filters) printf '%s\\n' 'Filters:' " + " ".join(
        f"'{value}'" for value in filters.values()
    ) + " ;;")
    lines.append("  -formats) printf '%s\\n' 'File formats:' " + " ".join(
        f"'{value}'" for value in formats.values()
    ) + " ;;")
    lines.extend((
        "  *) printf '%s\\n' 'unexpected ffmpeg probe' >&2; exit 64 ;;",
        "esac",
    ))
    return shell_script(lines)


def ffprobe_script(options=None):
    options = FFPROBE_OPTIONS if options is None else options
    lines = [
        "case \"$2\" in",
        "  -version) printf '%s\\n' 'ffprobe version 6.1.1-3ubuntu5' ;;",
        "  -h) printf '%s\\n' 'Main options:' " + " ".join(
            f"'{option}'" for option in options
        ) + " ;;",
        "  *) printf '%s\\n' 'unexpected ffprobe probe' >&2; exit 64 ;;",
        "esac",
    ]
    return shell_script(lines)


def pdfinfo_script(options=None):
    options = PDFINFO_HELP if options is None else options
    lines = [
        "case \"$1\" in",
        "  -v) printf '%s\\n' 'pdfinfo version 24.02.0' ;;",
        "  -h) printf '%s\\n' " + " ".join(f"'{option}'" for option in options) + " ;;",
        "  *) printf '%s\\n' 'unexpected pdfinfo probe' >&2; exit 64 ;;",
        "esac",
    ]
    return shell_script(lines)


def qpdf_script(help_text=None):
    help_text = QPDF_HELP if help_text is None else help_text
    lines = [
        "case \"$1\" in",
        "  --version) printf '%s\\n' 'qpdf version 11.9.0' ;;",
        "  --help=all) printf '%s\\n' " + " ".join(f"'{line}'" for line in help_text) + " ;;",
        "  *) printf '%s\\n' 'unexpected qpdf probe' >&2; exit 64 ;;",
        "esac",
    ]
    return shell_script(lines)


APT_STUB = shell_script((
    "{",
    "printf 'ARGV'",
    "for argument in \"$@\"; do printf ' %s' \"$argument\"; done",
    "printf '\\n'",
    "sources=''",
    "for argument in \"$@\"; do",
    "  case \"$argument\" in",
    "    Dir::Etc::sourcelist=*) sources=\"${argument#Dir::Etc::sourcelist=}\" ;;",
    "  esac",
    "done",
    "if [ -n \"$sources\" ]; then",
    "  printf 'SOURCES-BEGIN\\n'",
    "  /bin/cat \"$sources\"",
    "  printf 'SOURCES-END\\n'",
    "fi",
    "} >> \"$APT_LOG\"",
    "case \" $* \" in",
    "  *\" update \"*) exit \"${FAKE_UPDATE_RC:-0}\" ;;",
    "  *\" install \"*)",
    "    install_rc=\"${FAKE_INSTALL_RC:-0}\"",
    "    if [ \"$install_rc\" -ne 0 ]; then exit \"$install_rc\"; fi",
    "    for tool in $FAKE_PROVIDE; do",
    "      /bin/cp \"$FAKE_TEMPLATES/$tool\" \"$FAKE_BIN/$tool\"",
    "      /bin/chmod 755 \"$FAKE_BIN/$tool\"",
    "    done",
    "    ;;",
    "esac",
))
SUDO_STUB = shell_script(("exec \"$@\"",))


class TestMediaToolProvisioning(unittest.TestCase):
    def setUp(self):
        self.root = Path(tempfile.mkdtemp(prefix="media-tools-test-", dir=os.environ.get("TMPDIR")))
        self.addCleanup(shutil.rmtree, self.root, True)
        self.addCleanup(setattr, tempfile, "tempdir", None)
        self.bin = self.root / "bin"
        self.templates = self.root / "templates"
        self.bin.mkdir()
        self.templates.mkdir()
        self.apt_log = self.root / "apt.log"
        os.symlink(sys.executable, self.bin / "python3")
        self.write_tool("sudo", SUDO_STUB)
        self.write_tool("apt-get", APT_STUB)

    def write_tool(self, name, text, executable=True):
        path = self.bin / name
        path.write_text(text, encoding="utf-8")
        path.chmod(0o755 if executable else 0o644)
        return path

    def write_template(self, name, text):
        path = self.templates / name
        path.write_text(text, encoding="utf-8")
        return path

    def adequate_scripts(self):
        return {
            "ffmpeg": ffmpeg_script(),
            "ffprobe": ffprobe_script(),
            "pdfinfo": pdfinfo_script(),
            "qpdf": qpdf_script(),
        }

    def install_tools(self, missing=(), deficient=()):
        scripts = self.adequate_scripts()
        for name, text in scripts.items():
            self.write_template(name, text)
        deficient_scripts = {
            "ffmpeg": ffmpeg_script(encoders={
                key: value for key, value in FFMPEG_ENCODERS.items() if key != "libmp3lame"
            }),
            "ffprobe": ffprobe_script(options=[
                option for option in FFPROBE_OPTIONS if "-show_format" not in option
            ]),
            "pdfinfo": pdfinfo_script(options=[
                option for option in PDFINFO_HELP if "-upw" not in option
            ]),
            "qpdf": qpdf_script(help_text=[
                line for line in QPDF_HELP if "--deterministic-id" not in line
            ]),
        }
        for name, text in scripts.items():
            if name in missing:
                continue
            self.write_tool(name, deficient_scripts[name] if name in deficient else text)

    def environment(self, update_rc=0, install_rc=0, provide=()):
        return {
            "PATH": str(self.bin),
            "APT_LOG": str(self.apt_log),
            "FAKE_TEMPLATES": str(self.templates),
            "FAKE_BIN": str(self.bin),
            "FAKE_UPDATE_RC": str(update_rc),
            "FAKE_INSTALL_RC": str(install_rc),
            "FAKE_PROVIDE": " ".join(provide),
            "TMPDIR": str(self.root),
            "PYTHONPYCACHEPREFIX": str(self.root / "pycache"),
            "PYTHONDONTWRITEBYTECODE": "1",
        }

    def release_file(self, identifier="ubuntu", version="24.04"):
        path = self.root / "os-release"
        path.write_text(
            f'ID={identifier}\nVERSION_ID="{version}"\nPRETTY_NAME="fixture"\n',
            encoding="utf-8",
        )
        return path

    def run_helper(self, arguments=(), os_release=None, **fixture):
        stdout = io.StringIO()
        stderr = io.StringIO()
        with mock.patch.dict(os.environ, self.environment(**fixture), clear=True):
            with redirect_stdout(stdout), redirect_stderr(stderr):
                if os_release is None:
                    code = load_helper().main(list(arguments))
                else:
                    with mock.patch.object(load_helper(), "OS_RELEASE_PATH", Path(os_release)):
                        code = load_helper().main(list(arguments))
        return code, stdout.getvalue(), stderr.getvalue()

    def apt_calls(self):
        if not self.apt_log.exists():
            return []
        return [
            line for line in self.apt_log.read_text(encoding="utf-8").splitlines()
            if line.startswith("ARGV ")
        ]

    def apt_sources(self):
        if not self.apt_log.exists():
            return ""
        text = self.apt_log.read_text(encoding="utf-8")
        match = re.search(r"SOURCES-BEGIN\n(.*?)\nSOURCES-END", text, re.DOTALL)
        return match.group(1) if match else ""

    def assert_no_apt(self):
        self.assertEqual(self.apt_calls(), [], "package installation was attempted")

    def test_workflow_provisioning_step_uses_no_network_when_tools_are_adequate(self):
        self.install_tools()
        docker_log = self.root / "docker.log"
        docker_stub = self.bin / "docker"
        docker_stub.write_text(
            shell_script((
                f"printf '%s\\n' \"$*\" >> '{docker_log}'",
                "if [ \"$1\" = \"exec\" ]; then",
                "  shift",
                "  shift",
                "  exec \"$@\"",
                "fi",
                "exit 64",
            )),
            encoding="utf-8",
        )
        docker_stub.chmod(0o755)
        environment = self.environment()
        environment["CI_CONTAINER_NAME"] = "envai-ci-phpunit-test"
        completed = subprocess.run(
            ["/bin/sh", "-c", provisioning_step_command()],
            cwd=APP,
            env=environment,
            capture_output=True,
            text=True,
        )
        self.assertEqual(
            completed.returncode,
            0,
            msg=completed.stdout + completed.stderr,
        )
        self.assert_no_apt()
        self.assertIn(
            "exec envai-ci-phpunit-test python3 ../../.github/scripts/provision-media-tools.py --check",
            docker_log.read_text(encoding="utf-8"),
        )

    def test_workflow_step_calls_checked_helper_and_preserves_phpunit_gate(self):
        self.assertEqual(
            provisioning_step_command(),
            'docker exec "$CI_CONTAINER_NAME" python3 ../../.github/scripts/provision-media-tools.py --check',
        )
        workflow = WORKFLOW.read_text(encoding="utf-8")
        self.assertIn("name: Provision audio and PDF conversion tools", workflow)
        self.assertNotIn("sudo apt-get", workflow)
        self.assertIn("timeout-minutes: 15", workflow)
        self.assertIn("name: Run tests", workflow)
        self.assertIn("php artisan test --compact", workflow)

    def test_adequate_tools_skip_package_installation(self):
        self.install_tools()
        code, stdout, stderr = self.run_helper()
        self.assertEqual(code, 0, msg=stdout + stderr)
        self.assert_no_apt()
        self.assertIn("skipping package installation", stdout)

    def test_check_mode_verifies_adequate_tools_without_package_installation(self):
        self.install_tools()
        code, stdout, stderr = self.run_helper(["--check"])
        self.assertEqual(code, 0, msg=stdout + stderr)
        self.assert_no_apt()
        self.assertIn("ffprobe", stdout)
        self.assertIn("qpdf", stdout)

    def test_check_mode_fails_for_missing_tools_without_package_installation(self):
        self.install_tools(missing=("qpdf",))
        code, stdout, stderr = self.run_helper(["--check"])
        self.assertEqual(code, 1, msg=stdout + stderr)
        self.assert_no_apt()
        self.assertIn("qpdf", stdout + stderr)

    def test_missing_group_installs_only_its_package_and_rechecks(self):
        self.install_tools(missing=("qpdf",))
        code, stdout, stderr = self.run_helper(
            os_release=self.release_file(),
            provide=("qpdf",),
        )
        self.assertEqual(code, 0, msg=stdout + stderr)
        calls = self.apt_calls()
        self.assertEqual(len(calls), 2, calls)
        self.assertIn(" update", calls[0])
        self.assertTrue(calls[1].endswith(" install -y --no-install-recommends qpdf"), calls[1])
        self.assertNotIn("ffmpeg", calls[1])
        self.assertNotIn("poppler-utils", calls[1])
        self.assertIn("qpdf", stdout)
        self.assertIn("provisioning complete", stdout)

    def test_inadequate_features_install_the_owning_package(self):
        self.install_tools(deficient=("ffmpeg",))
        code, stdout, stderr = self.run_helper(
            os_release=self.release_file(),
            provide=("ffmpeg",),
        )
        self.assertEqual(code, 0, msg=stdout + stderr)
        calls = self.apt_calls()
        self.assertEqual(len(calls), 2, calls)
        self.assertTrue(calls[1].endswith(" install -y --no-install-recommends ffmpeg"), calls[1])
        self.assertNotIn("qpdf", calls[1])
        self.assertNotIn("poppler-utils", calls[1])
        self.assertIn("libmp3lame", stdout)

    def test_multiple_inadequate_groups_install_only_needed_packages(self):
        self.install_tools(deficient=("pdfinfo",), missing=("qpdf",))
        code, stdout, stderr = self.run_helper(
            os_release=self.release_file(),
            provide=("pdfinfo", "qpdf"),
        )
        self.assertEqual(code, 0, msg=stdout + stderr)
        calls = self.apt_calls()
        self.assertEqual(len(calls), 2, calls)
        self.assertTrue(
            calls[1].endswith(" install -y --no-install-recommends poppler-utils qpdf"),
            calls[1],
        )
        self.assertNotIn("ffmpeg", calls[1])

    def test_update_failure_propagates_without_install(self):
        self.install_tools(missing=("qpdf",))
        code, stdout, stderr = self.run_helper(
            os_release=self.release_file(),
            update_rc=37,
        )
        self.assertEqual(code, 37, msg=stdout + stderr)
        calls = self.apt_calls()
        self.assertEqual(len(calls), 1, calls)
        self.assertIn(" update", calls[0])
        self.assertNotIn("post-install", stdout)

    def test_install_failure_propagates_without_post_install_check(self):
        self.install_tools(missing=("qpdf",))
        code, stdout, stderr = self.run_helper(
            os_release=self.release_file(),
            install_rc=42,
        )
        self.assertEqual(code, 42, msg=stdout + stderr)
        calls = self.apt_calls()
        self.assertEqual(len(calls), 2, calls)
        self.assertNotIn("post-install", stdout + stderr)

    def test_post_install_still_inadequate_fails_closed(self):
        self.install_tools(missing=("qpdf",))
        code, stdout, stderr = self.run_helper(os_release=self.release_file())
        self.assertEqual(code, 1, msg=stdout + stderr)
        self.assertIn("remain missing or inadequate", stderr)

    def test_post_install_does_not_trust_an_unchanged_inadequate_shadow_binary(self):
        self.install_tools(deficient=("qpdf",))
        code, stdout, stderr = self.run_helper(os_release=self.release_file())
        self.assertEqual(code, 1, msg=stdout + stderr)
        self.assertIn("--deterministic-id", stdout + stderr)
        self.assertIn("remain missing or inadequate", stderr)

    def test_non_ubuntu_platform_is_rejected_before_package_installation(self):
        self.install_tools(missing=("qpdf",))
        code, stdout, stderr = self.run_helper(
            os_release=self.release_file(identifier="debian", version="12"),
        )
        self.assertEqual(code, 1, msg=stdout + stderr)
        self.assert_no_apt()
        self.assertIn("Ubuntu 24.04", stderr)

    def test_scoped_package_sources_use_official_https_with_signature_verification(self):
        self.install_tools(missing=("qpdf",))
        code, stdout, stderr = self.run_helper(
            os_release=self.release_file(),
            provide=("qpdf",),
        )
        self.assertEqual(code, 0, msg=stdout + stderr)
        sources = self.apt_sources()
        calls = "\n".join(self.apt_calls())
        self.assertIn("URIs: https://archive.ubuntu.com/ubuntu", sources)
        self.assertIn("URIs: https://security.ubuntu.com/ubuntu", sources)
        self.assertIn("Suites: noble noble-updates noble-backports", sources)
        self.assertIn("Suites: noble-security", sources)
        self.assertIn("Components: main restricted universe multiverse", sources)
        self.assertIn("Signed-By: /usr/share/keyrings/ubuntu-archive-keyring.gpg", sources)
        self.assertIn("Dir::Etc::sourcelist=", calls)
        self.assertIn("Dir::Etc::sourceparts=-", calls)
        self.assertIn("APT::Get::List-Cleanup=0", calls)
        self.assertIn("APT::Update::Error-Mode=any", calls)
        for forbidden in (
            "trusted=yes",
            "allow-unauthenticated",
            "AllowUnauthenticated",
            "http://",
            "azure.archive",
            "mirrors.txt",
            "Verify-Peer=false",
            "Verify-Host=false",
            "Retries",
        ):
            with self.subTest(forbidden=forbidden):
                self.assertNotIn(forbidden, sources + calls)


if __name__ == "__main__":
    unittest.main()
