import hashlib
import importlib.util
import io
import os
import re
import shutil
import subprocess
import sys
import tempfile
import unittest
import urllib.error
import zipfile
from contextlib import ExitStack, redirect_stderr, redirect_stdout
from pathlib import Path
from unittest import mock


ROOT = Path(__file__).resolve().parents[3]
WORKFLOW = ROOT / ".github" / "workflows" / "control-plane-ci.yml"
HELPER = ROOT / ".github" / "scripts" / "provision-media-tools.py"
APP = ROOT / "apps" / "control-plane"
REQUIRED_PYTHON_MINOR = "3.12"
REQUIRED_MACHINE = "x86_64"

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
PDFTOTEXT_HELP = (
    "Usage: pdftotext [options] <PDF-file> [<text-file>]",
    "  -layout              : maintain original physical layout",
    "  -nopgbrk             : do not insert page breaks between pages",
)
PDFIMAGES_HELP = (
    "Usage: pdfimages [options] <PDF-file> <image-root>",
    "  -list               : print list of images instead of saving",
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


def pdftotext_script(options=None):
    options = PDFTOTEXT_HELP if options is None else options
    lines = [
        "case \"$1\" in",
        "  -v) printf '%s\\n' 'pdftotext version 24.02.0' ;;",
        "  -h) printf '%s\\n' " + " ".join(f"'{option}'" for option in options) + " ;;",
        "  *) printf '%s\\n' 'unexpected pdftotext probe' >&2; exit 64 ;;",
        "esac",
    ]
    return shell_script(lines)


def pdfimages_script(options=None):
    options = PDFIMAGES_HELP if options is None else options
    lines = [
        "case \"$1\" in",
        "  -v) printf '%s\\n' 'pdfimages version 24.02.0' ;;",
        "  -h) printf '%s\\n' " + " ".join(f"'{option}'" for option in options) + " ;;",
        "  *) printf '%s\\n' 'unexpected pdfimages probe' >&2; exit 64 ;;",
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


def python_script(reportlab=True, machine="x86_64", minor="3.12"):
    lines = [
        "case \"$*\" in",
        "  *'import platform, sys'*) printf '%s\\n%s\\n' " + f"'{machine}' '{minor}' ;;",
        "  *'reportlab.pdfbase.pdfmetrics'*) exit " + ("0" if reportlab else "1") + " ;;",
        "  *) printf '%s\\n' 'unexpected python probe' >&2; exit 64 ;;",
        "esac",
    ]
    return shell_script(lines)


class FakeResponse:
    def __init__(self, payload):
        self.payload = payload

    def __enter__(self):
        return self

    def __exit__(self, *arguments):
        return False

    def read(self):
        return self.payload


def wheel_payload(members):
    buffer = io.BytesIO()
    with zipfile.ZipFile(buffer, "w") as archive:
        for member, content in members.items():
            archive.writestr(member, content)
    return buffer.getvalue()


HOST_PACKAGE_STUB = shell_script((
    "{",
    "printf 'HOST-PACKAGE'",
    "for argument in \"$@\"; do printf ' %s' \"$argument\"; done",
    "printf '\\n'",
    "} >> \"$HOST_PACKAGE_LOG\"",
    "exit 97",
))

RUNTIME_STUB = shell_script((
    "{",
    "printf 'ARGV %s' \"$0\"",
    "for argument in \"$@\"; do printf ' %s' \"$argument\"; done",
    "printf '\\n'",
    "} >> \"$RUNTIME_LOG\"",
    "output=''",
    "previous=''",
    "for argument in \"$@\"; do",
    "  if [ \"$previous\" = '--volume' ]; then",
    "    case \"$argument\" in",
    "      *:/out:*) output=\"${argument%%:/out:*}\" ;;",
    "    esac",
    "  fi",
    "  previous=\"$argument\"",
    "done",
    "if [ -z \"$output\" ]; then",
    "  printf 'no output mount\\n' >&2",
    "  exit 65",
    "fi",
    "export output",
    "if [ \"${FAKE_RUNTIME_RC:-0}\" -ne 0 ]; then exit \"${FAKE_RUNTIME_RC}\"; fi",
    "/bin/mkdir -p \"$output/bundle/usr/bin\" \"$output/bundle/usr/lib/x86_64-linux-gnu/extra\"",
    "for binary in $FAKE_BINARIES; do",
    "  /bin/cp \"$FAKE_TEMPLATES/$binary\" \"$output/bundle/usr/bin/$binary\"",
    "  /bin/chmod 755 \"$output/bundle/usr/bin/$binary\"",
    "done",
    ": > \"$output/bundle/usr/lib/x86_64-linux-gnu/libfake.so.1\"",
    ": > \"$output/bundle/usr/lib/x86_64-linux-gnu/extra/libextra.so.2\"",
    "if [ -n \"${FAKE_BUNDLE_EXTRA:-}\" ]; then",
    "  PATH=\"/usr/bin:/bin\" /bin/sh -c \"$FAKE_BUNDLE_EXTRA\"",
    "fi",
    "exit 0",
))


class TestMediaToolProvisioning(unittest.TestCase):
    def setUp(self):
        self.root = Path(tempfile.mkdtemp(prefix="media-tools-test-", dir=os.environ.get("TMPDIR")))
        tempfile.tempdir = None
        self.addCleanup(shutil.rmtree, self.root, True)
        self.addCleanup(setattr, tempfile, "tempdir", None)
        self.bin = self.root / "bin"
        self.templates = self.root / "templates"
        self.bin.mkdir()
        self.templates.mkdir()
        self.runtime_log = self.root / "runtime.log"
        self.host_package_log = self.root / "host-package.log"
        os.symlink(sys.executable, self.bin / "python3")
        for name in ("sudo", "apt-get", "apt", "dpkg"):
            self.write_tool(name, HOST_PACKAGE_STUB)
        self.write_tool("podman", RUNTIME_STUB)
        self.write_tool("docker", RUNTIME_STUB)
        self.font = self.root / "DejaVuSansMono.ttf"
        self.font.write_bytes(b"dejavu-sans-mono-fixture")
        self.certificate_authority = self.root / "ca-certificates.crt"
        self.certificate_authority.write_text(
            "-----BEGIN CERTIFICATE-----\nfixture\n-----END CERTIFICATE-----\n",
            encoding="utf-8",
        )
        self.github_env = self.root / "github-env"
        self.github_env.write_text("", encoding="utf-8")
        self.github_path = self.root / "github-path"
        self.github_path.write_text("", encoding="utf-8")
        self.python_ready = self.write_tool("python-ready", python_script(reportlab=True))
        self.python_missing = self.write_tool("python-missing", python_script(reportlab=False))
        self.system_python = self.write_tool("python-system", python_script(reportlab=False))
        self.venv_python_text = python_script(reportlab=True)
        self.fetched = []
        self.venvs = []
        self.wheel_payloads = {
            "reportlab-4.3.1-py3-none-any.whl": wheel_payload(
                {
                    "reportlab/__init__.py": "Version = '4.3.1'\n",
                    "reportlab-4.3.1.dist-info/METADATA": "Name: reportlab\n",
                }
            ),
            "pillow-13.0.0-cp312-cp312-manylinux_2_27_x86_64.manylinux_2_28_x86_64.whl": wheel_payload(
                {
                    "PIL/__init__.py": "__version__ = '13.0.0'\n",
                    "pillow-13.0.0.dist-info/METADATA": "Name: pillow\n",
                }
            ),
            "chardet-7.7.0-py3-none-any.whl": wheel_payload(
                {
                    "chardet/__init__.py": "__version__ = '7.7.0'\n",
                    "chardet-7.7.0.dist-info/METADATA": "Name: chardet\n",
                }
            ),
        }

    def write_tool(self, name, text, executable=True):
        path = self.bin / name
        path.write_text(text, encoding="utf-8")
        path.chmod(0o755 if executable else 0o644)
        return path

    def fixture_wheels(self, sha256_overrides=None):
        helper = load_helper()
        overrides = sha256_overrides or {}
        return tuple(
            helper.Wheel(
                name=wheel.name,
                filename=wheel.filename,
                url=wheel.url,
                sha256=overrides.get(wheel.name, hashlib.sha256(
                    self.wheel_payloads[wheel.filename]
                ).hexdigest()),
            )
            for wheel in helper.WHEELS
        )

    def tampered_wheels(self, members):
        helper = load_helper()
        payload = wheel_payload(members)
        filename = "reportlab-4.3.1-py3-none-any.whl"
        self.wheel_payloads[filename] = payload
        return (
            helper.Wheel(
                name="reportlab",
                filename=filename,
                url=helper.WHEELS[0].url,
                sha256=hashlib.sha256(payload).hexdigest(),
            ),
        )

    def fake_fetch(self, wheel, destination):
        self.fetched.append(wheel.name)
        if wheel.filename not in self.wheel_payloads:
            raise AssertionError(f"unexpected wheel download {wheel.filename}")
        destination.write_bytes(self.wheel_payloads[wheel.filename])

    def fake_venv(self, python, directory, environment):
        self.venvs.append(Path(directory))
        binary = Path(directory) / "bin"
        binary.mkdir(parents=True)
        script = binary / "python3"
        script.write_text(self.venv_python_text, encoding="utf-8")
        script.chmod(0o755)
        (Path(directory) / "lib" / "python3.12" / "site-packages").mkdir(parents=True)

    def write_template(self, name, text):
        path = self.templates / name
        path.write_text(text, encoding="utf-8")
        return path

    def adequate_scripts(self):
        return {
            "ffmpeg": ffmpeg_script(),
            "ffprobe": ffprobe_script(),
            "pdfinfo": pdfinfo_script(),
            "pdftotext": pdftotext_script(),
            "pdfimages": pdfimages_script(),
            "qpdf": qpdf_script(),
        }

    def deficient_scripts(self):
        return {
            "ffmpeg": ffmpeg_script(encoders={
                key: value for key, value in FFMPEG_ENCODERS.items() if key != "libmp3lame"
            }),
            "ffprobe": ffprobe_script(options=[
                option for option in FFPROBE_OPTIONS if "-show_format" not in option
            ]),
            "pdfinfo": pdfinfo_script(options=[
                option for option in PDFINFO_HELP if "-upw" not in option
            ]),
            "pdftotext": pdftotext_script(options=[
                option for option in PDFTOTEXT_HELP if "-nopgbrk" not in option
            ]),
            "pdfimages": pdfimages_script(options=[
                option for option in PDFIMAGES_HELP if "-list" not in option
            ]),
            "qpdf": qpdf_script(help_text=[
                line for line in QPDF_HELP if "--deterministic-id" not in line
            ]),
        }

    def write_templates(self, deficient=()):
        scripts = self.adequate_scripts()
        deficient_scripts = self.deficient_scripts()
        for name, text in scripts.items():
            self.write_template(name, deficient_scripts[name] if name in deficient else text)

    def install_tools(self, missing=(), deficient=()):
        self.write_templates(deficient=deficient)
        scripts = self.adequate_scripts()
        deficient_scripts = self.deficient_scripts()
        for name, text in scripts.items():
            if name in missing:
                continue
            self.write_tool(name, deficient_scripts[name] if name in deficient else text)

    def environment(
        self,
        runtime_rc=0,
        binaries=("ffmpeg", "ffprobe", "pdfinfo", "pdftotext", "pdfimages", "qpdf"),
        bundle_extra="",
        python=None,
        github_env=None,
        github_path=None,
        library_path="",
        snapshot_override="",
    ):
        return {
            "PATH": str(self.bin),
            "RUNTIME_LOG": str(self.runtime_log),
            "HOST_PACKAGE_LOG": str(self.host_package_log),
            "FAKE_TEMPLATES": str(self.templates),
            "FAKE_BINARIES": " ".join(binaries),
            "FAKE_RUNTIME_RC": str(runtime_rc),
            "FAKE_BUNDLE_EXTRA": bundle_extra,
            "TMPDIR": str(self.root),
            "PYTHONPYCACHEPREFIX": str(self.root / "pycache"),
            "PYTHONDONTWRITEBYTECODE": "1",
            "LD_LIBRARY_PATH": library_path,
            "ENVAI_MEDIA_APT_SNAPSHOT": snapshot_override,
            "CHAT_ATTACHMENTS_SPREADSHEET_PDF_PYTHON": str(
                self.python_ready if python is None else python
            ),
            "GITHUB_ENV": str(self.github_env if github_env is None else github_env),
            "GITHUB_PATH": str(self.github_path if github_path is None else github_path),
        }

    def release_file(self, identifier="ubuntu", version="24.04"):
        path = self.root / "os-release"
        path.write_text(
            f'ID={identifier}\nVERSION_ID="{version}"\nPRETTY_NAME="fixture"\n',
            encoding="utf-8",
        )
        return path

    def run_helper(self, arguments=(), os_release=None, patches=None, **fixture):
        helper = load_helper()
        overrides = {
            "FONT_PATH": self.font,
            "SYSTEM_PYTHON": str(self.system_python),
            "WHEELS": self.fixture_wheels(),
            "fetch_wheel": self.fake_fetch,
            "create_virtual_environment": self.fake_venv,
            "CA_BUNDLE_CANDIDATES": (str(self.certificate_authority),),
        }
        overrides.update(patches or {})
        stdout = io.StringIO()
        stderr = io.StringIO()
        with ExitStack() as stack:
            stack.enter_context(mock.patch.dict(os.environ, self.environment(**fixture), clear=True))
            stack.enter_context(redirect_stdout(stdout))
            stack.enter_context(redirect_stderr(stderr))
            for name, value in overrides.items():
                stack.enter_context(mock.patch.object(helper, name, value))
            if os_release is not None:
                stack.enter_context(mock.patch.object(helper, "OS_RELEASE_PATH", Path(os_release)))
            code = helper.main(list(arguments))
        return code, stdout.getvalue(), stderr.getvalue()

    def exported_python(self):
        return self.github_env.read_text(encoding="utf-8")

    def exported_path(self):
        return self.github_path.read_text(encoding="utf-8")

    def runtime_calls(self):
        if not self.runtime_log.exists():
            return []
        return [
            line for line in self.runtime_log.read_text(encoding="utf-8").splitlines()
            if line.startswith("ARGV ")
        ]

    def host_package_calls(self):
        if not self.host_package_log.exists():
            return []
        return self.host_package_log.read_text(encoding="utf-8").splitlines()

    def assert_no_host_packages(self):
        self.assertEqual(
            self.host_package_calls(),
            [],
            "a host package manager or sudo was invoked",
        )

    def assert_no_runtime(self):
        self.assertEqual(self.runtime_calls(), [], "a container runtime was invoked")

    def build_directories(self):
        return sorted(self.root.glob("envai-media-bundle-*/build"))

    def build_file(self, name):
        directories = self.build_directories()
        self.assertEqual(len(directories), 1, directories)
        return (directories[0] / name).read_text(encoding="utf-8")

    def bundle_root(self):
        directories = sorted(self.root.glob("envai-media-bundle-*/out/bundle"))
        self.assertEqual(len(directories), 1, directories)
        return directories[0]

    def wrapper_directory(self):
        directories = sorted(self.root.glob("envai-media-bundle-*/wrappers"))
        self.assertEqual(len(directories), 1, directories)
        return directories[0]

    def test_workflow_provisioning_step_uses_no_network_when_tools_are_adequate(self):
        self.install_tools()
        docker_log = self.root / "docker.log"
        self.write_tool("docker", shell_script((f"printf '%s\\n' \"$@\" >> '{docker_log}'",)))
        environment = self.environment()
        environment["CI_CONTAINER_NAME"] = "envai-ci-phpunit-test"
        completed = subprocess.run(
            ["/bin/sh", "-c", provisioning_step_command()],
            cwd=APP,
            env=environment,
            capture_output=True,
            text=True,
        )
        self.assertEqual(completed.returncode, 0, msg=completed.stdout + completed.stderr)
        command = docker_log.read_text(encoding="utf-8").splitlines()
        self.assertEqual(command, [
            "exec", "envai-ci-phpunit-test", "python3", "../../.github/scripts/provision-media-tools.py", "--check",
        ])
        code, stdout, stderr = self.run_helper(arguments=command[4:])
        output = stdout + stderr
        self.assertEqual(code, 0, msg=output)
        self.assert_no_runtime()
        self.assert_no_host_packages()
        self.assertEqual(self.fetched, [])
        self.assertIn("all required media tool capabilities are available", output)
        self.assertNotIn("provisioning a job-local media tool bundle", output)
        self.assertNotIn("installed pinned reportlab wheels", output)

    def test_workflow_step_runs_the_helper_without_runner_or_privilege_changes(self):
        workflow = WORKFLOW.read_text(encoding="utf-8")
        self.assertIn("runs-on: ubuntu-24.04", workflow)
        self.assertNotIn("sudo", workflow)
        self.assertNotIn("apt-get install", workflow)
        self.assertNotIn("python3-reportlab", workflow)
        self.assertNotIn("fonts-dejavu", workflow)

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

    def test_adequate_tools_skip_bundle_provisioning(self):
        self.install_tools()
        code, stdout, stderr = self.run_helper()
        self.assertEqual(code, 0, msg=stdout + stderr)
        self.assert_no_runtime()
        self.assert_no_host_packages()
        self.assertIn("skipping bundle provisioning", stdout)

    def test_ready_capabilities_install_no_bundle_and_no_wheels(self):
        self.install_tools()
        code, stdout, stderr = self.run_helper()
        self.assertEqual(code, 0, msg=stdout + stderr)
        self.assert_no_runtime()
        self.assert_no_host_packages()
        self.assertEqual(self.fetched, [])
        self.assertEqual(self.venvs, [])
        self.assertEqual(self.exported_python(), "")
        self.assertEqual(self.exported_path(), "")
        self.assertIn("already provides reportlab", stdout)
        self.assertIn("media tool provisioning complete", stdout)

    def test_missing_reportlab_is_recovered_in_a_job_local_virtual_environment(self):
        self.install_tools()
        code, stdout, stderr = self.run_helper(python=self.python_missing)
        self.assertEqual(code, 0, msg=stdout + stderr)
        self.assert_no_runtime()
        self.assert_no_host_packages()
        self.assertEqual(self.fetched, ["reportlab", "pillow", "chardet"])
        self.assertEqual(len(self.venvs), 1)
        site_packages = self.venvs[0] / "lib" / "python3.12" / "site-packages"
        self.assertTrue((site_packages / "reportlab" / "__init__.py").is_file())
        self.assertTrue((site_packages / "PIL" / "__init__.py").is_file())
        self.assertTrue((site_packages / "chardet" / "__init__.py").is_file())
        self.assertEqual(
            self.exported_python(),
            "CHAT_ATTACHMENTS_SPREADSHEET_PDF_PYTHON="
            f"{self.venvs[0] / 'bin' / 'python3'}\n",
        )
        self.assertIn("installed pinned reportlab wheels", stdout)
        self.assertIn("media tool provisioning complete", stdout)

    def test_reportlab_recovery_rejects_a_wheel_checksum_mismatch(self):
        self.install_tools()
        code, stdout, stderr = self.run_helper(
            python=self.python_missing,
            patches={"WHEELS": self.fixture_wheels({"reportlab": "0" * 64})},
        )
        self.assertEqual(code, 1, msg=stdout + stderr)
        self.assertIn("checksum mismatch", stderr)
        self.assertEqual(self.exported_python(), "")

    def test_reportlab_recovery_rejects_unsafe_wheel_members(self):
        self.install_tools()
        code, stdout, stderr = self.run_helper(
            python=self.python_missing,
            patches={"WHEELS": self.tampered_wheels({"../escape.py": "x\n"})},
        )
        self.assertEqual(code, 1, msg=stdout + stderr)
        self.assertIn("unsafe member", stderr)
        self.assertEqual(self.exported_python(), "")

    def test_reportlab_recovery_rejects_wheel_data_directories(self):
        self.install_tools()
        code, stdout, stderr = self.run_helper(
            python=self.python_missing,
            patches={
                "WHEELS": self.tampered_wheels(
                    {"reportlab-4.3.1.data/scripts/reportlab": "x\n"}
                )
            },
        )
        self.assertEqual(code, 1, msg=stdout + stderr)
        self.assertIn("unsupported wheel data directory", stderr)
        self.assertEqual(self.exported_python(), "")

    def test_reportlab_recovery_requires_the_verified_system_python_platform(self):
        self.install_tools()
        for machine, minor in (("x86_64", "3.13"), ("aarch64", "3.12")):
            with self.subTest(machine=machine, minor=minor):
                self.fetched.clear()
                self.venvs.clear()
                system_python = self.write_tool(
                    f"python-system-{machine}-{minor}",
                    python_script(reportlab=False, machine=machine, minor=minor),
                )
                code, stdout, stderr = self.run_helper(
                    python=self.python_missing,
                    patches={"SYSTEM_PYTHON": str(system_python)},
                )
                self.assertEqual(code, 1, msg=stdout + stderr)
                self.assertIn(REQUIRED_PYTHON_MINOR, stderr)
                self.assertIn(REQUIRED_MACHINE, stderr)
                self.assertEqual(self.fetched, [])
                self.assertEqual(self.venvs, [])
                self.assertEqual(self.exported_python(), "")

    def test_reportlab_readiness_requires_an_executable_interpreter(self):
        self.install_tools()
        code, stdout, stderr = self.run_helper(
            ["--check"],
            python=self.root / "absent" / "python3",
        )
        self.assertEqual(code, 1, msg=stdout + stderr)
        self.assert_no_runtime()
        self.assertEqual(self.fetched, [])
        self.assertIn("cannot import the reportlab renderer modules", stdout + stderr)

    def test_wheels_are_downloaded_from_the_pinned_urls(self):
        self.install_tools()
        helper = load_helper()
        real_fetch = helper.fetch_wheel
        requested = []

        def fake_urlopen(request, timeout=None):
            requested.append(request.full_url)
            return FakeResponse(self.wheel_payloads[request.full_url.rsplit("/", 1)[1]])

        with mock.patch.object(helper.urllib.request, "urlopen", side_effect=fake_urlopen):
            code, stdout, stderr = self.run_helper(
                python=self.python_missing,
                patches={"fetch_wheel": real_fetch},
            )
        self.assertEqual(code, 0, msg=stdout + stderr)
        self.assertEqual(len(requested), 3)
        for url in requested:
            self.assertTrue(url.startswith("https://files.pythonhosted.org/packages/"), url)
        self.assertIn("installed pinned reportlab wheels", stdout)

    def test_system_python_probe_failure_fails_closed(self):
        self.install_tools()
        broken = self.write_tool("python-broken", shell_script(("exit 64",)))
        code, stdout, stderr = self.run_helper(
            python=self.python_missing,
            patches={"SYSTEM_PYTHON": str(broken)},
        )
        self.assertEqual(code, 1, msg=stdout + stderr)
        self.assertIn("cannot inspect", stderr)
        self.assertEqual(self.venvs, [])
        self.assertEqual(self.exported_python(), "")

    def test_system_python_probe_output_is_validated(self):
        self.install_tools()
        noisy = self.write_tool(
            "python-noisy",
            shell_script((
                "case \"$*\" in",
                "  *'import platform, sys'*) printf '%s\\n' 'x86_64' ;;",
                "  *) exit 64 ;;",
                "esac",
            )),
        )
        code, stdout, stderr = self.run_helper(
            python=self.python_missing,
            patches={"SYSTEM_PYTHON": str(noisy)},
        )
        self.assertEqual(code, 1, msg=stdout + stderr)
        self.assertIn("unexpected platform probe output", stderr)
        self.assertEqual(self.venvs, [])
        self.assertEqual(self.exported_python(), "")

    def test_virtual_environment_creation_failure_fails_closed(self):
        self.install_tools()
        helper = load_helper()
        real_create = helper.create_virtual_environment
        code, stdout, stderr = self.run_helper(
            python=self.python_missing,
            patches={
                "SYSTEM_PYTHON": str(self.python_missing),
                "create_virtual_environment": real_create,
            },
        )
        self.assertEqual(code, 1, msg=stdout + stderr)
        self.assertIn("cannot create a job-local virtual environment", stderr)
        self.assertEqual(self.fetched, [])
        self.assertEqual(self.exported_python(), "")

    def test_virtual_environment_without_site_packages_fails_closed(self):
        self.install_tools()

        def incomplete_venv(python, directory, environment):
            self.venvs.append(Path(directory))
            (Path(directory) / "bin").mkdir(parents=True)

        code, stdout, stderr = self.run_helper(
            python=self.python_missing,
            patches={"create_virtual_environment": incomplete_venv},
        )
        self.assertEqual(code, 1, msg=stdout + stderr)
        self.assertIn("site-packages", stderr)
        self.assertEqual(self.fetched, [])
        self.assertEqual(self.exported_python(), "")

    def test_final_readiness_gate_fails_closed(self):
        self.install_tools()
        helper = load_helper()
        readiness = mock.Mock(side_effect=[False, True, False])
        code, stdout, stderr = self.run_helper(
            python=self.python_missing,
            patches={"reportlab_ready": readiness},
        )
        self.assertEqual(code, 1, msg=stdout + stderr)
        self.assertIn("reportlab remains unavailable", stderr)
        self.assertEqual(readiness.call_count, 3)
        self.assertEqual(self.exported_python(), "")
        self.assertEqual(self.exported_path(), "")

    def test_reportlab_recovery_fails_closed_on_a_download_error(self):
        self.install_tools()
        helper = load_helper()
        real_fetch = helper.fetch_wheel
        with mock.patch.object(
            helper.urllib.request,
            "urlopen",
            side_effect=urllib.error.URLError("certificate verify failed"),
        ):
            code, stdout, stderr = self.run_helper(
                python=self.python_missing,
                patches={"fetch_wheel": real_fetch},
            )
        self.assertEqual(code, 1, msg=stdout + stderr)
        self.assertIn("cannot download", stderr)
        self.assertIn("reportlab-4.3.1-py3-none-any.whl", stderr)
        self.assertEqual(self.exported_python(), "")

    def test_reportlab_recovery_fails_closed_on_an_unreadable_wheel(self):
        self.install_tools()
        payload = b"not-a-zip-archive"
        self.wheel_payloads["reportlab-4.3.1-py3-none-any.whl"] = payload
        code, stdout, stderr = self.run_helper(
            python=self.python_missing,
            patches={
                "WHEELS": self.fixture_wheels(
                    {"reportlab": hashlib.sha256(payload).hexdigest()}
                )
            },
        )
        self.assertEqual(code, 1, msg=stdout + stderr)
        self.assertIn("is not a readable wheel", stderr)
        self.assertEqual(self.exported_python(), "")

    def test_reportlab_recovery_fails_closed_when_the_installed_wheels_do_not_import(self):
        self.install_tools()
        self.venv_python_text = python_script(reportlab=False)
        code, stdout, stderr = self.run_helper(python=self.python_missing)
        self.assertEqual(code, 1, msg=stdout + stderr)
        self.assertIn("reportlab is unavailable after job-local installation", stderr)
        self.assertEqual(self.exported_python(), "")

    def test_reportlab_recovery_requires_a_github_env_export_target(self):
        self.install_tools()
        code, stdout, stderr = self.run_helper(python=self.python_missing, github_env="")
        self.assertEqual(code, 1, msg=stdout + stderr)
        self.assertIn("CHAT_ATTACHMENTS_SPREADSHEET_PDF_PYTHON", stderr)
        self.assertIn("GITHUB_ENV", stderr)
        self.assertEqual(self.exported_python(), "")
        self.assertEqual(self.exported_path(), "")

    def test_missing_font_fails_closed_without_any_installation(self):
        self.install_tools()
        code, stdout, stderr = self.run_helper(
            patches={"FONT_PATH": self.root / "absent" / "DejaVuSansMono.ttf"},
        )
        self.assertEqual(code, 1, msg=stdout + stderr)
        self.assert_no_runtime()
        self.assert_no_host_packages()
        self.assertEqual(self.fetched, [])
        self.assertEqual(self.venvs, [])
        self.assertIn("DejaVuSansMono.ttf", stdout + stderr)
        self.assertIn("fonts-dejavu-core", stdout + stderr)

    def test_unreadable_font_fails_closed_without_any_installation(self):
        self.install_tools()
        unreadable = self.root / "unreadable-font.ttf"
        unreadable.write_bytes(b"font")
        unreadable.chmod(0o000)
        self.addCleanup(unreadable.chmod, 0o644)
        code, stdout, stderr = self.run_helper(patches={"FONT_PATH": unreadable})
        self.assertEqual(code, 1, msg=stdout + stderr)
        self.assert_no_runtime()
        self.assert_no_host_packages()
        self.assertEqual(self.fetched, [])
        self.assertIn("not readable", stdout + stderr)

    def test_check_mode_fails_for_a_missing_font_without_installation(self):
        self.install_tools()
        code, stdout, stderr = self.run_helper(
            ["--check"],
            patches={"FONT_PATH": self.root / "absent" / "DejaVuSansMono.ttf"},
        )
        self.assertEqual(code, 1, msg=stdout + stderr)
        self.assert_no_runtime()
        self.assertEqual(self.fetched, [])
        self.assertEqual(self.venvs, [])
        self.assertIn("DejaVuSansMono.ttf", stdout + stderr)

    def test_check_mode_fails_for_missing_reportlab_without_installation(self):
        self.install_tools()
        code, stdout, stderr = self.run_helper(["--check"], python=self.python_missing)
        self.assertEqual(code, 1, msg=stdout + stderr)
        self.assert_no_runtime()
        self.assertEqual(self.fetched, [])
        self.assertEqual(self.venvs, [])
        self.assertEqual(self.exported_python(), "")
        self.assertIn("reportlab", stdout + stderr)

    def test_pinned_reportlab_wheels_are_hash_checked_from_the_python_package_index(self):
        helper = load_helper()
        self.assertEqual(helper.SPREADSHEET_PYTHON_VARIABLE, "CHAT_ATTACHMENTS_SPREADSHEET_PDF_PYTHON")
        self.assertEqual(helper.REQUIRED_PYTHON_MINOR, "3.12")
        self.assertEqual(helper.REQUIRED_MACHINE, "x86_64")
        self.assertEqual(
            helper.FONT_PATH,
            Path("/usr/share/fonts/truetype/dejavu/DejaVuSansMono.ttf"),
        )
        self.assertIn("reportlab.pdfbase.ttfonts", helper.REPORTLAB_PROBE)
        self.assertIn("reportlab.pdfgen.canvas", helper.REPORTLAB_PROBE)
        names = [wheel.name for wheel in helper.WHEELS]
        self.assertEqual(names, ["reportlab", "pillow", "chardet"])
        for wheel in helper.WHEELS:
            with self.subTest(wheel=wheel.name):
                self.assertTrue(
                    wheel.url.startswith("https://files.pythonhosted.org/packages/"),
                    wheel.url,
                )
                self.assertRegex(wheel.sha256, r"^[0-9a-f]{64}$")
                self.assertTrue(wheel.filename.startswith(wheel.name.replace("pillow", "pillow")))
                self.assertTrue(wheel.filename.endswith(".whl"))
        self.assertTrue(
            any(wheel.filename.startswith("reportlab-4.3.1-") for wheel in helper.WHEELS)
        )

    def test_check_mode_verifies_adequate_tools_without_bundle_provisioning(self):
        self.install_tools()
        code, stdout, stderr = self.run_helper(["--check"])
        self.assertEqual(code, 0, msg=stdout + stderr)
        self.assert_no_runtime()
        self.assert_no_host_packages()
        self.assertIn("ffprobe", stdout)
        self.assertIn("qpdf", stdout)

    def test_check_mode_fails_for_missing_tools_without_bundle_provisioning(self):
        self.install_tools(missing=("qpdf",))
        code, stdout, stderr = self.run_helper(["--check"])
        self.assertEqual(code, 1, msg=stdout + stderr)
        self.assert_no_runtime()
        self.assert_no_host_packages()
        self.assertIn("qpdf", stdout + stderr)

    def test_check_mode_fails_for_a_missing_pdf_image_listing_tool(self):
        self.install_tools(missing=("pdfimages",))
        code, stdout, stderr = self.run_helper(["--check"])
        self.assertEqual(code, 1, msg=stdout + stderr)
        self.assert_no_runtime()
        self.assert_no_host_packages()
        self.assertIn("pdfimages not found on PATH", stdout + stderr)

    def test_check_mode_fails_for_an_inadequate_pdf_image_listing_tool(self):
        self.install_tools(deficient=("pdfimages",))
        code, stdout, stderr = self.run_helper(["--check"])
        self.assertEqual(code, 1, msg=stdout + stderr)
        self.assert_no_runtime()
        self.assertIn("options missing -list", stdout + stderr)

    def test_missing_tools_build_a_job_local_bundle_without_host_packages(self):
        self.write_templates()
        code, stdout, stderr = self.run_helper(os_release=self.release_file())
        self.assertEqual(code, 0, msg=stdout + stderr)
        self.assert_no_host_packages()
        self.assertEqual(len(self.runtime_calls()), 1)
        self.assertIn("provisioning a job-local media tool bundle for:", stdout)
        self.assertIn("media tool bundle validated at", stdout)
        self.assertIn("media tool wrappers validated at", stdout)
        self.assertIn("media tool provisioning complete", stdout)
        bundle = self.bundle_root()
        for binary in ("ffmpeg", "ffprobe", "pdfinfo", "pdftotext", "pdfimages", "qpdf"):
            self.assertTrue((bundle / "usr" / "bin" / binary).is_file(), binary)

    def test_bundle_provisioning_prefers_podman_over_docker(self):
        self.write_templates()
        code, stdout, stderr = self.run_helper(os_release=self.release_file())
        self.assertEqual(code, 0, msg=stdout + stderr)
        call = self.runtime_calls()[0]
        self.assertTrue(call.startswith(f"ARGV {self.bin / 'podman'}"), call)

    def test_bundle_provisioning_falls_back_to_docker(self):
        self.write_templates()
        (self.bin / "podman").unlink()
        code, stdout, stderr = self.run_helper(os_release=self.release_file())
        self.assertEqual(code, 0, msg=stdout + stderr)
        call = self.runtime_calls()[0]
        self.assertTrue(call.startswith(f"ARGV {self.bin / 'docker'}"), call)

    def test_bundle_provisioning_fails_closed_without_a_container_runtime(self):
        self.write_templates()
        (self.bin / "podman").unlink()
        (self.bin / "docker").unlink()
        code, stdout, stderr = self.run_helper(os_release=self.release_file())
        self.assertEqual(code, 1, msg=stdout + stderr)
        self.assertIn("podman or docker", stderr)
        self.assert_no_host_packages()
        self.assertEqual(self.exported_path(), "")

    def test_bundle_provisioning_fails_closed_when_the_build_fails(self):
        self.write_templates()
        code, stdout, stderr = self.run_helper(
            os_release=self.release_file(),
            runtime_rc=42,
        )
        self.assertEqual(code, 1, msg=stdout + stderr)
        self.assertIn("bundle build failed with exit code 42", stderr)
        self.assertEqual(self.exported_path(), "")
        self.assertEqual(self.exported_python(), "")

    def test_bundle_provisioning_fails_closed_without_a_bundle_directory(self):
        self.write_templates()
        code, stdout, stderr = self.run_helper(
            os_release=self.release_file(),
            bundle_extra='rm -rf "$output/bundle"',
        )
        self.assertEqual(code, 1, msg=stdout + stderr)
        self.assertIn("produced no bundle directory", stderr)
        self.assertEqual(self.exported_path(), "")

    def test_bundle_provisioning_fails_closed_when_a_binary_is_missing(self):
        self.write_templates()
        code, stdout, stderr = self.run_helper(
            os_release=self.release_file(),
            binaries=("ffmpeg", "ffprobe", "pdfinfo", "pdftotext", "pdfimages"),
        )
        self.assertEqual(code, 1, msg=stdout + stderr)
        self.assertIn("bundle is missing an executable qpdf", stdout + stderr)
        self.assertIn("failed validation", stderr)
        self.assertEqual(self.exported_path(), "")

    def test_bundle_provisioning_fails_closed_without_a_binary_directory(self):
        self.write_templates()
        code, stdout, stderr = self.run_helper(
            os_release=self.release_file(),
            bundle_extra='rm -rf "$output/bundle/usr/bin"',
        )
        self.assertEqual(code, 1, msg=stdout + stderr)
        self.assertIn("bundle is missing an executable ffmpeg", stdout + stderr)
        self.assertEqual(self.exported_path(), "")

    def test_bundle_provisioning_fails_closed_without_shared_libraries(self):
        self.write_templates()
        code, stdout, stderr = self.run_helper(
            os_release=self.release_file(),
            bundle_extra='rm -rf "$output/bundle/usr/lib"',
        )
        self.assertEqual(code, 1, msg=stdout + stderr)
        self.assertIn("bundle contains no shared library directory", stdout + stderr)
        self.assertEqual(self.exported_path(), "")

    def test_bundle_provisioning_rejects_absolute_symlinks_in_protected_directories(self):
        self.write_templates()
        code, stdout, stderr = self.run_helper(
            os_release=self.release_file(),
            bundle_extra='rm -f "$output/bundle/usr/bin/qpdf" && ln -s /usr/bin/qpdf "$output/bundle/usr/bin/qpdf"',
        )
        self.assertEqual(code, 1, msg=stdout + stderr)
        self.assertIn("absolute symlink", stdout + stderr)
        self.assertEqual(self.exported_path(), "")

    def test_bundle_provisioning_rejects_set_user_or_set_group_files(self):
        self.write_templates()
        code, stdout, stderr = self.run_helper(
            os_release=self.release_file(),
            bundle_extra='chmod 4755 "$output/bundle/usr/lib/x86_64-linux-gnu/libfake.so.1"',
        )
        self.assertEqual(code, 1, msg=stdout + stderr)
        self.assertIn("set-user or set-group file", stdout + stderr)
        self.assertEqual(self.exported_path(), "")

    def test_bundle_provisioning_requires_ubuntu_24_04(self):
        self.write_templates()
        code, stdout, stderr = self.run_helper(
            os_release=self.release_file(identifier="debian", version="12"),
        )
        self.assertEqual(code, 1, msg=stdout + stderr)
        self.assert_no_runtime()
        self.assert_no_host_packages()
        self.assertIn("Ubuntu 24.04", stderr)

    def test_bundle_provisioning_requires_x86_64(self):
        self.write_templates()
        code, stdout, stderr = self.run_helper(
            os_release=self.release_file(),
            patches={"host_machine": lambda: "aarch64"},
        )
        self.assertEqual(code, 1, msg=stdout + stderr)
        self.assert_no_runtime()
        self.assertIn(REQUIRED_MACHINE, stderr)

    def test_bundle_provisioning_requires_a_readable_os_release(self):
        self.write_templates()
        code, stdout, stderr = self.run_helper(
            os_release=self.root / "absent" / "os-release",
        )
        self.assertEqual(code, 1, msg=stdout + stderr)
        self.assert_no_runtime()
        self.assertIn("cannot read", stderr)

    def test_bundle_provisioning_requires_a_certificate_authority_bundle(self):
        self.write_templates()
        empty = self.root / "empty-ca.crt"
        empty.write_text("fixture\n", encoding="utf-8")
        helper = load_helper()
        without_default = mock.Mock(cafile=None)
        with mock.patch.object(helper.ssl, "get_default_verify_paths", return_value=without_default):
            code, stdout, stderr = self.run_helper(
                os_release=self.release_file(),
                patches={"CA_BUNDLE_CANDIDATES": (str(empty),)},
            )
        self.assertEqual(code, 1, msg=stdout + stderr)
        self.assert_no_runtime()
        self.assertIn("certificate authority bundle", stderr)

    def test_bundle_build_command_mounts_only_job_local_directories(self):
        self.write_templates()
        code, stdout, stderr = self.run_helper(os_release=self.release_file())
        self.assertEqual(code, 0, msg=stdout + stderr)
        call = self.runtime_calls()[0]
        helper = load_helper()
        self.assertIn("--rm", call)
        self.assertIn("--platform linux/amd64", call)
        self.assertIn("--security-opt no-new-privileges", call)
        self.assertIn(helper.BUNDLE_IMAGE, call)
        self.assertIn("sh /build/provision-media-tools.sh", call)
        mounts = re.findall(r"--volume (\S+)", call)
        self.assertEqual(len(mounts), 2, mounts)
        self.assertTrue(mounts[0].endswith(":/build:ro,z"), mounts[0])
        self.assertTrue(mounts[1].endswith(":/out:rw,z"), mounts[1])
        for mount in mounts:
            source = mount.split(":")[0]
            self.assertTrue(source.startswith(str(self.root)), source)
        for forbidden in (
            "--privileged",
            "--env",
            "--env-file",
            "--network=host",
            "--pid=host",
            "--volume /:",
            "GITHUB_TOKEN",
            "github.workspace",
            "actions-runner",
        ):
            with self.subTest(forbidden=forbidden):
                self.assertNotIn(forbidden, call)

    def test_bundle_sources_use_the_reviewed_immutable_snapshot_by_default(self):
        self.write_templates()
        code, stdout, stderr = self.run_helper(os_release=self.release_file())
        self.assertEqual(code, 0, msg=stdout + stderr)
        helper = load_helper()
        sources = self.build_file("media-tools.sources")
        self.assertIn(
            f"URIs: https://snapshot.ubuntu.com/ubuntu/{helper.PINNED_SNAPSHOT}/",
            sources,
        )
        self.assertIn("Suites: noble noble-updates noble-backports noble-security", sources)
        self.assertIn("Components: main restricted universe multiverse", sources)
        self.assertIn("Signed-By: /usr/share/keyrings/ubuntu-archive-keyring.gpg", sources)
        for forbidden in (
            "trusted=yes",
            "allow-unauthenticated",
            "http://",
            "archive.ubuntu.com",
            "security.ubuntu.com",
            "azure.archive",
            "mirrors.txt",
        ):
            with self.subTest(forbidden=forbidden):
                self.assertNotIn(forbidden, sources)

    def test_helper_declares_no_rolling_apt_source(self):
        helper = load_helper()
        self.assertRegex(helper.PINNED_SNAPSHOT, r"^\d{8}T\d{6}Z$")
        self.assertEqual(helper.SNAPSHOT_BASE, "https://snapshot.ubuntu.com/ubuntu")
        self.assertFalse(hasattr(helper, "ARCHIVE_BASE"))
        self.assertFalse(hasattr(helper, "SECURITY_BASE"))
        sources = helper.source_configuration()
        for forbidden in ("archive.ubuntu.com", "security.ubuntu.com", "http://"):
            with self.subTest(forbidden=forbidden):
                self.assertNotIn(forbidden, sources)

    def test_helper_declares_no_snapshot_override(self):
        helper = load_helper()
        self.assertFalse(hasattr(helper, "SNAPSHOT_VARIABLE"))
        self.assertFalse(hasattr(helper, "SNAPSHOT_PATTERN"))
        self.assertFalse(hasattr(helper, "snapshot_identifier"))
        source = HELPER.read_text(encoding="utf-8")
        self.assertNotIn("ENVAI_MEDIA_APT_SNAPSHOT", source)

    def test_bundle_sources_ignore_any_snapshot_override(self):
        self.write_templates()
        helper = load_helper()
        code, stdout, stderr = self.run_helper(
            os_release=self.release_file(),
            snapshot_override="20240101T000000Z",
        )
        self.assertEqual(code, 0, msg=stdout + stderr)
        sources = self.build_file("media-tools.sources")
        self.assertIn(
            f"URIs: https://snapshot.ubuntu.com/ubuntu/{helper.PINNED_SNAPSHOT}/",
            sources,
        )
        self.assertNotIn("20240101T000000Z", sources)
        self.assertEqual(sources.count("URIs: "), 1, sources)
        self.assertIn("Suites: noble noble-updates noble-backports noble-security", sources)
        self.assertIn("Signed-By: /usr/share/keyrings/ubuntu-archive-keyring.gpg", sources)
        self.assertNotIn("archive.ubuntu.com", sources)

    def test_bundle_provisioning_never_reads_an_invalid_snapshot_override(self):
        self.write_templates()
        helper = load_helper()
        code, stdout, stderr = self.run_helper(
            os_release=self.release_file(),
            snapshot_override="latest; rm -rf /",
        )
        self.assertEqual(code, 0, msg=stdout + stderr)
        self.assertEqual(len(self.runtime_calls()), 1)
        self.assertNotIn("ENVAI_MEDIA_APT_SNAPSHOT", stdout + stderr)
        sources = self.build_file("media-tools.sources")
        self.assertIn(
            f"URIs: https://snapshot.ubuntu.com/ubuntu/{helper.PINNED_SNAPSHOT}/",
            sources,
        )
        self.assertNotIn("latest", sources)

    def test_bundle_build_script_keeps_apt_verification_and_never_uses_host_privileges(self):
        self.write_templates()
        code, stdout, stderr = self.run_helper(os_release=self.release_file())
        self.assertEqual(code, 0, msg=stdout + stderr)
        script = self.build_file("provision-media-tools.sh")
        self.assertIn(
            "install -y --no-install-recommends "
            "ffmpeg=7:6.1.1-3ubuntu5 poppler-utils=24.02.0-1ubuntu9.11 "
            "qpdf=11.9.0-1.1ubuntu0.1",
            script,
        )
        self.assertIn("-o Dir::Etc::sourcelist=/dev/null", script)
        self.assertIn("-o Dir::Etc::sourceparts=/build", script)
        self.assertIn("-o APT::Get::List-Cleanup=0", script)
        self.assertIn("-o APT::Update::Error-Mode=any", script)
        self.assertIn("-o Acquire::https::CaInfo=/build/ca-certificates.crt", script)
        self.assertIn("builder image is not Ubuntu 24.04", script)
        self.assertIn("builder image is not amd64", script)
        for forbidden in (
            "trusted=yes",
            "allow-unauthenticated",
            "AllowUnauthenticated",
            "http://",
            "Verify-Peer=false",
            "Verify-Host=false",
            "Check-Valid-Until=false",
            "Check-Valid-Until",
            "AllowInsecureRepositories",
            "sudo",
        ):
            with self.subTest(forbidden=forbidden):
                self.assertNotIn(forbidden, script)

    def test_bundle_build_script_requires_every_pinned_binary(self):
        self.write_templates()
        code, stdout, stderr = self.run_helper(os_release=self.release_file())
        self.assertEqual(code, 0, msg=stdout + stderr)
        script = self.build_file("provision-media-tools.sh")
        self.assertIn(
            "for binary in ffmpeg ffprobe pdfinfo pdftotext pdfimages qpdf; do",
            script,
        )

    def test_bundle_build_skips_unreadable_certificate_authority_candidates(self):
        self.write_templates()
        code, stdout, stderr = self.run_helper(
            os_release=self.release_file(),
            patches={
                "CA_BUNDLE_CANDIDATES": (
                    str(self.root / "absent" / "ca-certificates.crt"),
                    str(self.certificate_authority),
                )
            },
        )
        self.assertEqual(code, 0, msg=stdout + stderr)
        self.assertIn("BEGIN CERTIFICATE", self.build_file("ca-certificates.crt"))

    def test_bundle_build_copies_the_system_certificate_authority_bundle(self):
        self.write_templates()
        code, stdout, stderr = self.run_helper(os_release=self.release_file())
        self.assertEqual(code, 0, msg=stdout + stderr)
        authority = self.build_file("ca-certificates.crt")
        self.assertIn("BEGIN CERTIFICATE", authority)

    def test_bundle_export_writes_only_wrappers_and_absolute_pdf_wrappers(self):
        self.write_templates()
        code, stdout, stderr = self.run_helper(os_release=self.release_file())
        self.assertEqual(code, 0, msg=stdout + stderr)
        wrappers = self.wrapper_directory()
        self.assertEqual(self.exported_path(), f"{wrappers}\n")
        exported = self.exported_python().splitlines()
        self.assertEqual(
            exported,
            [
                f"WIKI_PDFINFO_BINARY={wrappers / 'pdfinfo'}",
                f"WIKI_PDFTOTEXT_BINARY={wrappers / 'pdftotext'}",
                f"WIKI_PDFIMAGES_BINARY={wrappers / 'pdfimages'}",
            ],
        )
        self.assertIn("exported PATH entry", stdout)
        self.assertNotIn("LD_LIBRARY_PATH", self.exported_python())
        self.assertNotIn("usr/bin", self.exported_path())

    def test_exported_pdf_wrappers_run_directly_without_a_shell(self):
        self.write_templates()
        code, stdout, stderr = self.run_helper(os_release=self.release_file())
        self.assertEqual(code, 0, msg=stdout + stderr)
        exported = dict(
            line.split("=", 1) for line in self.exported_python().splitlines()
        )
        self.assertEqual(
            sorted(exported),
            ["WIKI_PDFIMAGES_BINARY", "WIKI_PDFINFO_BINARY", "WIKI_PDFTOTEXT_BINARY"],
        )
        for variable, expected in (
            ("WIKI_PDFINFO_BINARY", "pdfinfo version 24.02.0"),
            ("WIKI_PDFTOTEXT_BINARY", "pdftotext version 24.02.0"),
            ("WIKI_PDFIMAGES_BINARY", "pdfimages version 24.02.0"),
        ):
            with self.subTest(variable=variable):
                binary = exported[variable]
                self.assertTrue(os.path.isabs(binary), binary)
                self.assertTrue(os.access(binary, os.X_OK), binary)
                completed = subprocess.run(
                    [binary, "-v"],
                    capture_output=True,
                    text=True,
                    env=self.environment(library_path="/opt/existing/lib"),
                    check=False,
                )
                output = completed.stdout + completed.stderr
                self.assertEqual(completed.returncode, 0, output)
                self.assertIn(expected, output)
                self.assertNotIn("LD_LIBRARY_PATH", self.exported_python())
                self.assertNotIn("LD_LIBRARY_PATH", self.exported_path())

    def test_wrappers_expose_exactly_the_required_tools(self):
        self.write_templates()
        code, stdout, stderr = self.run_helper(os_release=self.release_file())
        self.assertEqual(code, 0, msg=stdout + stderr)
        wrappers = self.wrapper_directory()
        self.assertEqual(
            sorted(entry.name for entry in wrappers.iterdir()),
            ["ffmpeg", "ffprobe", "pdfimages", "pdfinfo", "pdftotext", "qpdf"],
        )
        bundle = self.bundle_root()
        libraries = bundle / "usr" / "lib" / "x86_64-linux-gnu"
        for name in ("ffmpeg", "ffprobe", "pdfimages", "pdfinfo", "pdftotext", "qpdf"):
            wrapper = wrappers / name
            with self.subTest(wrapper=name):
                self.assertTrue(wrapper.is_file())
                self.assertFalse(wrapper.is_symlink())
                self.assertTrue(os.access(wrapper, os.X_OK))
                self.assertEqual(wrapper.lstat().st_mode & 0o6000, 0)
                text = wrapper.read_text(encoding="utf-8")
                self.assertIn("#!/bin/sh", text)
                self.assertIn(f"exec {bundle / 'usr' / 'bin' / name} \"$@\"", text)
                self.assertIn(str(libraries), text)

    def test_wrappers_keep_the_library_path_per_process(self):
        self.write_templates()
        code, stdout, stderr = self.run_helper(
            os_release=self.release_file(),
            library_path="/opt/existing/lib",
        )
        self.assertEqual(code, 0, msg=stdout + stderr)
        self.assertNotIn("LD_LIBRARY_PATH", self.exported_python())
        self.assertNotIn("LD_LIBRARY_PATH", self.exported_path())
        wrapper = (self.wrapper_directory() / "pdfimages").read_text(encoding="utf-8")
        self.assertIn("export LD_LIBRARY_PATH", wrapper)
        self.assertIn("${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}", wrapper)

    def test_bundle_export_requires_github_path_and_github_env(self):
        self.write_templates()
        for missing in ("github_path", "github_env"):
            with self.subTest(missing=missing):
                self.github_path.write_text("", encoding="utf-8")
                self.github_env.write_text("", encoding="utf-8")
                code, stdout, stderr = self.run_helper(
                    os_release=self.release_file(),
                    **{missing: ""},
                )
                self.assertEqual(code, 1, msg=stdout + stderr)
                self.assertIn("GITHUB_PATH and GITHUB_ENV", stderr)
                self.assertEqual(self.exported_path(), "")
                self.assertEqual(self.exported_python(), "")

    def test_wrapper_directory_rejects_an_unexpected_entry(self):
        self.write_templates()
        code, stdout, stderr = self.run_helper(
            os_release=self.release_file(),
            patches={
                "write_wrappers": self.patched_wrappers(
                    lambda directory: (directory / "pdftocairo").write_text(
                        "#!/bin/sh\n", encoding="utf-8"
                    )
                )
            },
        )
        self.assertEqual(code, 1, msg=stdout + stderr)
        self.assertIn("unexpected entry pdftocairo", stdout + stderr)
        self.assertIn("wrappers failed validation", stderr)
        self.assertEqual(self.exported_path(), "")
        self.assertEqual(self.exported_python(), "")

    def test_wrapper_directory_rejects_a_missing_wrapper(self):
        self.write_templates()
        code, stdout, stderr = self.run_helper(
            os_release=self.release_file(),
            patches={
                "write_wrappers": self.patched_wrappers(
                    lambda directory: (directory / "pdfimages").unlink()
                )
            },
        )
        self.assertEqual(code, 1, msg=stdout + stderr)
        self.assertIn("missing the pdfimages wrapper", stdout + stderr)
        self.assertEqual(self.exported_path(), "")

    def test_wrapper_directory_rejects_a_set_user_wrapper(self):
        self.write_templates()
        code, stdout, stderr = self.run_helper(
            os_release=self.release_file(),
            patches={
                "write_wrappers": self.patched_wrappers(
                    lambda directory: (directory / "qpdf").chmod(0o4755)
                )
            },
        )
        self.assertEqual(code, 1, msg=stdout + stderr)
        self.assertIn("wrapper qpdf is set-user or set-group", stdout + stderr)
        self.assertEqual(self.exported_path(), "")

    def test_wrapper_directory_rejects_a_non_executable_wrapper(self):
        self.write_templates()
        code, stdout, stderr = self.run_helper(
            os_release=self.release_file(),
            patches={
                "write_wrappers": self.patched_wrappers(
                    lambda directory: (directory / "ffprobe").chmod(0o644)
                )
            },
        )
        self.assertEqual(code, 1, msg=stdout + stderr)
        self.assertIn("wrapper ffprobe is not executable", stdout + stderr)
        self.assertEqual(self.exported_path(), "")

    def patched_wrappers(self, mutate):
        helper = load_helper()
        real_write = helper.write_wrappers

        def write_wrappers(bundle, directory):
            wrappers = real_write(bundle, directory)
            mutate(wrappers)
            return wrappers

        return write_wrappers

    def test_no_github_export_happens_before_every_readiness_check(self):
        self.write_templates()
        helper = load_helper()
        readiness = mock.Mock(side_effect=[False, True, False])
        code, stdout, stderr = self.run_helper(
            os_release=self.release_file(),
            python=self.python_missing,
            patches={"reportlab_ready": readiness},
        )
        self.assertEqual(code, 1, msg=stdout + stderr)
        self.assertIn("reportlab remains unavailable", stderr)
        self.assertEqual(self.exported_path(), "")
        self.assertEqual(self.exported_python(), "")

    def test_post_provision_still_inadequate_fails_closed(self):
        self.write_templates()
        code, stdout, stderr = self.run_helper(
            os_release=self.release_file(),
            binaries=("ffmpeg", "ffprobe", "pdfinfo", "pdftotext", "pdfimages", "qpdf"),
            bundle_extra=': > "$output/bundle/usr/bin/qpdf"',
        )
        self.assertEqual(code, 1, msg=stdout + stderr)
        self.assertIn("post-provision capability check", stdout)
        self.assertIn("remain missing or inadequate after bundle provisioning", stderr)
        self.assertEqual(self.exported_path(), "")
        self.assertEqual(self.exported_python(), "")

    def test_post_provision_does_not_trust_an_unchanged_inadequate_shadow_binary(self):
        self.write_templates(deficient=("qpdf",))
        code, stdout, stderr = self.run_helper(os_release=self.release_file())
        self.assertEqual(code, 1, msg=stdout + stderr)
        self.assertIn("--deterministic-id", stdout + stderr)
        self.assertIn("remain missing or inadequate after bundle provisioning", stderr)
        self.assertEqual(self.exported_path(), "")

    def test_bundle_provisioning_never_invokes_a_host_package_manager(self):
        self.write_templates()
        code, stdout, stderr = self.run_helper(os_release=self.release_file())
        self.assertEqual(code, 0, msg=stdout + stderr)
        self.assert_no_host_packages()

    def test_helper_declares_a_digest_pinned_official_ubuntu_image(self):
        helper = load_helper()
        self.assertRegex(
            helper.BUNDLE_IMAGE,
            r"^docker\.io/library/ubuntu@sha256:[0-9a-f]{64}$",
        )
        self.assertEqual(helper.BUNDLE_PLATFORM, "linux/amd64")
        self.assertEqual(helper.BUNDLE_PACKAGES, ("ffmpeg", "poppler-utils", "qpdf"))
        self.assertEqual(
            helper.BUNDLE_BINARIES,
            ("ffmpeg", "ffprobe", "pdfinfo", "pdftotext", "pdfimages", "qpdf"),
        )
        self.assertEqual(helper.CONTAINER_RUNTIMES, ("podman", "docker"))

    def test_helper_pins_every_bundle_package_version(self):
        helper = load_helper()
        self.assertEqual(set(helper.BUNDLE_PACKAGE_VERSIONS), set(helper.BUNDLE_PACKAGES))
        for package, version in helper.BUNDLE_PACKAGE_VERSIONS.items():
            with self.subTest(package=package):
                self.assertRegex(version, r"^\d+[:.][0-9A-Za-z.+~-]+$")
                self.assertIn(f"{package}={version}", helper.package_specifications())

    def test_helper_requires_the_pdf_image_listing_tool(self):
        helper = load_helper()
        tools = {tool.binary: tool for tool in helper.TOOLS}
        self.assertIn("pdfimages", tools)
        self.assertEqual(tools["pdfimages"].package, "poppler-utils")
        self.assertEqual(tools["pdfimages"].version_arguments, ("-v",))
        listing = tools["pdfimages"].listings[0]
        self.assertEqual(listing.arguments, ("-h",))
        self.assertIn("-list", listing.tokens)
        self.assertEqual(helper.PDFIMAGES_VARIABLE, "WIKI_PDFIMAGES_BINARY")
        self.assertEqual(
            [name for _, name in helper.PDF_TOOL_VARIABLES],
            ["pdfinfo", "pdftotext", "pdfimages"],
        )

    def test_bundle_build_command_uses_a_unique_container_name(self):
        self.write_templates()
        code, stdout, stderr = self.run_helper(os_release=self.release_file())
        self.assertEqual(code, 0, msg=stdout + stderr)
        call = self.runtime_calls()[0]
        match = re.search(r"--name (\S+)", call)
        self.assertIsNotNone(match, call)
        name = match.group(1)
        self.assertTrue(name.startswith("envai-media-bundle-"), name)
        self.assertIn("--rm", call)


if __name__ == "__main__":
    unittest.main()
