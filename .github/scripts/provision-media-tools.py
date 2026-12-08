#!/usr/bin/env python3

import argparse
import hashlib
import os
import platform
import re
import shlex
import shutil
import ssl
import stat
import subprocess
import sys
import tempfile
import urllib.error
import urllib.request
import zipfile
from dataclasses import dataclass
from pathlib import Path, PurePosixPath


KEYRING = "/usr/share/keyrings/ubuntu-archive-keyring.gpg"
OS_RELEASE_PATH = Path("/etc/os-release")
REQUIRED_OS_ID = "ubuntu"
REQUIRED_OS_VERSION = "24.04"
SOURCES_NAME = "media-tools.sources"
BUILD_SCRIPT_NAME = "provision-media-tools.sh"
CA_BUNDLE_NAME = "ca-certificates.crt"
CA_BUNDLE_CANDIDATES = (
    "/etc/ssl/certs/ca-certificates.crt",
    "/etc/pki/tls/certs/ca-bundle.crt",
)
SNAPSHOT_BASE = "https://snapshot.ubuntu.com/ubuntu"
PINNED_SNAPSHOT = "20261201T000000Z"
SPREADSHEET_PYTHON_VARIABLE = "CHAT_ATTACHMENTS_SPREADSHEET_PDF_PYTHON"
DEFAULT_SPREADSHEET_PYTHON = "/usr/bin/python3"
SYSTEM_PYTHON = "/usr/bin/python3"
REQUIRED_PYTHON_MINOR = "3.12"
REQUIRED_MACHINE = "x86_64"
FONT_PATH = Path("/usr/share/fonts/truetype/dejavu/DejaVuSansMono.ttf")
REPORTLAB_PROBE = (
    "import reportlab.pdfbase.pdfmetrics, reportlab.pdfbase.ttfonts, reportlab.pdfgen.canvas"
)
PLATFORM_PROBE = (
    "import platform, sys; print(platform.machine()); print('%d.%d' % sys.version_info[:2])"
)
PDFINFO_VARIABLE = "WIKI_PDFINFO_BINARY"
PDFTOTEXT_VARIABLE = "WIKI_PDFTOTEXT_BINARY"
PDFIMAGES_VARIABLE = "WIKI_PDFIMAGES_BINARY"
PDF_TOOL_VARIABLES = (
    (PDFINFO_VARIABLE, "pdfinfo"),
    (PDFTOTEXT_VARIABLE, "pdftotext"),
    (PDFIMAGES_VARIABLE, "pdfimages"),
)
BUNDLE_IMAGE = (
    "docker.io/library/ubuntu@sha256:"
    "168a88cc61bdd95c8f871e3903d4e0a525e340c2b28a70dadd6d1503ecc7c391"
)
BUNDLE_PLATFORM = "linux/amd64"
BUNDLE_PACKAGES = ("ffmpeg", "poppler-utils", "qpdf")
BUNDLE_PACKAGE_VERSIONS = {
    "ffmpeg": "7:6.1.1-3ubuntu5",
    "poppler-utils": "24.02.0-1ubuntu9.11",
    "qpdf": "11.9.0-1.1ubuntu0.1",
}
BUNDLE_BINARIES = ("ffmpeg", "ffprobe", "pdfinfo", "pdftotext", "pdfimages", "qpdf")
CONTAINER_RUNTIMES = ("podman", "docker")
BUILD_MOUNT = "/build"
OUTPUT_MOUNT = "/out"
WRAPPER_DIRECTORY_NAME = "wrappers"
WRAPPER_SCRIPT = """#!/bin/sh
LD_LIBRARY_PATH={libraries}${{LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}}
export LD_LIBRARY_PATH
exec {target} "$@"
"""
APT_OPTIONS = (
    "-o",
    "Dir::Etc::sourcelist=/dev/null",
    "-o",
    f"Dir::Etc::sourceparts={BUILD_MOUNT}",
    "-o",
    "APT::Get::List-Cleanup=0",
    "-o",
    "APT::Update::Error-Mode=any",
    "-o",
    f"Acquire::https::CaInfo={BUILD_MOUNT}/{CA_BUNDLE_NAME}",
)
APT_COMMAND = "apt-get " + " ".join(APT_OPTIONS)
BUILD_SCRIPT = """#!/bin/sh
set -eu

fail() {
    printf '%s\\n' "$1" >&2
    exit 1
}

export DEBIAN_FRONTEND=noninteractive

[ -r /etc/os-release ] || fail "builder image has no /etc/os-release"
. /etc/os-release
[ "${ID:-}" = "ubuntu" ] || fail "builder image is not Ubuntu"
[ "${VERSION_ID:-}" = "24.04" ] || fail "builder image is not Ubuntu 24.04"
[ "$(dpkg --print-architecture)" = "amd64" ] || fail "builder image is not amd64"
[ -r "@@KEYRING@@" ] || fail "builder image has no Ubuntu archive keyring"

@@APT_COMMAND@@ update
dpkg-query -W -f='${Package}\\n' | sort -u > /tmp/media-before
@@APT_COMMAND@@ install -y --no-install-recommends @@PACKAGE_SPECIFICATIONS@@
dpkg-query -W -f='${Package}\\n' | sort -u > /tmp/media-after
comm -13 /tmp/media-before /tmp/media-after > /tmp/media-new

: > /tmp/media-paths
while read -r package; do
    [ -n "$package" ] || continue
    dpkg -L "$package" >> /tmp/media-paths
done < /tmp/media-new

: > /tmp/media-files
sort -u /tmp/media-paths | while read -r path; do
    [ -n "$path" ] || continue
    case "$path" in
        /usr/share/doc/*|/usr/share/man/*|/usr/share/info/*|/usr/share/lintian/*) continue ;;
    esac
    if [ -L "$path" ] || [ -f "$path" ]; then
        printf '%s\\n' "${path#/}" >> /tmp/media-files
    fi
done

rm -rf @@OUTPUT@@/bundle
mkdir -p @@OUTPUT@@/bundle
tar -c -C / --no-recursion -T /tmp/media-files -f - | tar -x -C @@OUTPUT@@/bundle -f -

for binary in @@BINARIES@@; do
    [ -x "@@OUTPUT@@/bundle/usr/bin/$binary" ] || fail "bundle is missing $binary"
done

: > @@OUTPUT@@/packages.txt
while read -r package; do
    [ -n "$package" ] || continue
    dpkg-query -W -f='${Package}=${Version}\\n' "$package" >> @@OUTPUT@@/packages.txt
done < /tmp/media-new

printf 'media tool bundle built from %s packages\\n' "$(wc -l < /tmp/media-new)"
"""


class ProvisioningError(RuntimeError):
    pass


@dataclass(frozen=True)
class Listing:
    label: str
    arguments: tuple[str, ...]
    tokens: tuple[str, ...]
    name_column: bool = False


@dataclass(frozen=True)
class Wheel:
    name: str
    filename: str
    url: str
    sha256: str


@dataclass(frozen=True)
class Tool:
    binary: str
    package: str
    version_arguments: tuple[str, ...]
    version_pattern: str
    listings: tuple[Listing, ...] = ()


@dataclass
class ToolStatus:
    tool: Tool
    path: str | None
    version: str | None
    problems: list[str]

    @property
    def adequate(self):
        return not self.problems


WHEELS = (
    Wheel(
        name="reportlab",
        filename="reportlab-4.3.1-py3-none-any.whl",
        url=(
            "https://files.pythonhosted.org/packages/ce/6b/"
            "42805895ed08a314a01be6110584b5d059328386988ddbc4f8f10014d30e/"
            "reportlab-4.3.1-py3-none-any.whl"
        ),
        sha256="0f37dd16652db3ef84363cf744632a28c38bd480d5bf94683466852d7bb678dd",
    ),
    Wheel(
        name="pillow",
        filename="pillow-13.0.0-cp312-cp312-manylinux_2_27_x86_64.manylinux_2_28_x86_64.whl",
        url=(
            "https://files.pythonhosted.org/packages/e6/99/"
            "fdf65cc539e266ab93546c261bdf98411fe165c6e4e13f9dbf597097192b/"
            "pillow-13.0.0-cp312-cp312-manylinux_2_27_x86_64.manylinux_2_28_x86_64.whl"
        ),
        sha256="42d63be3af4f9b951b199b0a9d23365d37ab14687e6d77b74940432c8515c4ca",
    ),
    Wheel(
        name="chardet",
        filename="chardet-7.7.0-py3-none-any.whl",
        url=(
            "https://files.pythonhosted.org/packages/cc/75/"
            "88a3eb36264375ff951bd2f9397c409727ab6aa6a18e1bd933851571d421/"
            "chardet-7.7.0-py3-none-any.whl"
        ),
        sha256="11cf9b719ea3675a2a7d8a3071bbe4d7ea24b26bfe39a51588d515ddd05cacad",
    ),
)

TOOLS = (
    Tool(
        binary="ffmpeg",
        package="ffmpeg",
        version_arguments=("-hide_banner", "-version"),
        version_pattern=r"ffmpeg version (\S+)",
        listings=(
            Listing(
                label="encoders",
                arguments=("-hide_banner", "-encoders"),
                tokens=("aac", "flac", "libmp3lame", "mpeg4"),
                name_column=True,
            ),
            Listing(
                label="filters",
                arguments=("-hide_banner", "-filters"),
                tokens=("asetpts", "adelay", "amix", "aresample", "sine", "color"),
                name_column=True,
            ),
            Listing(
                label="formats",
                arguments=("-hide_banner", "-formats"),
                tokens=("mp3", "mov", "mp4", "flac"),
                name_column=True,
            ),
        ),
    ),
    Tool(
        binary="ffprobe",
        package="ffmpeg",
        version_arguments=("-hide_banner", "-version"),
        version_pattern=r"ffprobe version (\S+)",
        listings=(
            Listing(
                label="options",
                arguments=("-hide_banner", "-h"),
                tokens=("-show_streams", "-show_format", "-protocol_whitelist", "-of"),
            ),
        ),
    ),
    Tool(
        binary="pdfinfo",
        package="poppler-utils",
        version_arguments=("-v",),
        version_pattern=r"pdfinfo version (\S+)",
        listings=(
            Listing(
                label="options",
                arguments=("-h",),
                tokens=("-upw",),
            ),
        ),
    ),
    Tool(
        binary="pdftotext",
        package="poppler-utils",
        version_arguments=("-v",),
        version_pattern=r"pdftotext version (\S+)",
        listings=(
            Listing(
                label="options",
                arguments=("-h",),
                tokens=("-layout", "-nopgbrk"),
            ),
        ),
    ),
    Tool(
        binary="pdfimages",
        package="poppler-utils",
        version_arguments=("-v",),
        version_pattern=r"pdfimages version (\S+)",
        listings=(
            Listing(
                label="options",
                arguments=("-h",),
                tokens=("-list",),
            ),
        ),
    ),
    Tool(
        binary="qpdf",
        package="qpdf",
        version_arguments=("--version",),
        version_pattern=r"qpdf version (\S+)",
        listings=(
            Listing(
                label="help",
                arguments=("--help=all",),
                tokens=("--encrypt", "256", "--decrypt", "--deterministic-id", "--password"),
            ),
        ),
    ),
)


def run_command(arguments, environment):
    return subprocess.run(
        arguments,
        capture_output=True,
        text=True,
        env=environment,
        check=False,
    )


def probe(path, arguments, environment):
    try:
        return run_command([path, *arguments], environment)
    except OSError as error:
        return subprocess.CompletedProcess([path, *arguments], 127, "", str(error))


def listed_names(output):
    names = set()
    for line in output.splitlines():
        fields = line.split()
        if len(fields) < 2:
            continue
        names.update(part for part in fields[1].split(",") if part)
    return names


def inspect_tool(tool, environment):
    problems = []
    path = shutil.which(tool.binary, path=environment.get("PATH"))
    if path is None:
        return ToolStatus(tool, None, None, [f"{tool.binary} not found on PATH"])
    version_result = probe(path, tool.version_arguments, environment)
    version = None
    if version_result.returncode != 0:
        detail = (version_result.stderr or version_result.stdout).strip()
        problems.append(f"version check exited {version_result.returncode}: {detail}")
    else:
        match = re.search(tool.version_pattern, version_result.stdout + version_result.stderr)
        if match is None:
            problems.append("version output did not match the expected tool signature")
        else:
            version = match.group(1)
    for listing in tool.listings:
        result = probe(path, listing.arguments, environment)
        if result.returncode != 0:
            detail = (result.stderr or result.stdout).strip()
            problems.append(f"{listing.label} probe exited {result.returncode}: {detail}")
            continue
        output = result.stdout + result.stderr
        available = listed_names(output) if listing.name_column else output
        missing = [token for token in listing.tokens if token not in available]
        if missing:
            problems.append(f"{listing.label} missing {', '.join(missing)}")
    return ToolStatus(tool, path, version, problems)


def inspect_all(environment):
    return [inspect_tool(tool, environment) for tool in TOOLS]


def print_report(statuses):
    for status in statuses:
        location = status.path or "not found"
        version = status.version or "unknown"
        print(f"{status.tool.binary}: {location} version {version}")
        for problem in status.problems:
            print(f"  inadequate: {problem}")


def inadequate_binaries(statuses):
    return [status.tool.binary for status in statuses if not status.adequate]


def report_problems(problems):
    for problem in problems:
        print(f"  inadequate: {problem}")


def host_machine():
    return platform.machine()


def ubuntu_release():
    try:
        lines = OS_RELEASE_PATH.read_text(encoding="utf-8").splitlines()
    except OSError as error:
        raise ProvisioningError(f"cannot read {OS_RELEASE_PATH}: {error}") from error
    values = {}
    for line in lines:
        if "=" not in line:
            continue
        key, value = line.split("=", 1)
        values[key] = value.strip().strip('"')
    if values.get("ID") != REQUIRED_OS_ID or values.get("VERSION_ID") != REQUIRED_OS_VERSION:
        raise ProvisioningError(
            "the media tool bundle requires Ubuntu 24.04, found "
            f"{values.get('ID', 'unknown')} {values.get('VERSION_ID', 'unknown')}"
        )
    return values


def source_configuration():
    return (
        "Types: deb\n"
        f"URIs: {SNAPSHOT_BASE}/{PINNED_SNAPSHOT}/\n"
        "Suites: noble noble-updates noble-backports noble-security\n"
        "Components: main restricted universe multiverse\n"
        f"Signed-By: {KEYRING}\n"
    )


def package_specifications():
    return " ".join(
        f"{package}={BUNDLE_PACKAGE_VERSIONS[package]}" for package in BUNDLE_PACKAGES
    )


def build_script():
    return (
        BUILD_SCRIPT.replace("@@KEYRING@@", KEYRING)
        .replace("@@APT_COMMAND@@", APT_COMMAND)
        .replace("@@PACKAGE_SPECIFICATIONS@@", package_specifications())
        .replace("@@BINARIES@@", " ".join(BUNDLE_BINARIES))
        .replace("@@OUTPUT@@", OUTPUT_MOUNT)
    )


def certificate_authority_bundle():
    candidates = list(CA_BUNDLE_CANDIDATES)
    default = ssl.get_default_verify_paths().cafile
    if default:
        candidates.append(default)
    for candidate in candidates:
        path = Path(candidate)
        if not path.is_file() or not os.access(path, os.R_OK):
            continue
        content = path.read_bytes()
        if b"BEGIN CERTIFICATE" in content:
            return content
    raise ProvisioningError(
        "no readable system certificate authority bundle is available for the bundle build"
    )


def container_runtime(environment):
    for name in CONTAINER_RUNTIMES:
        path = shutil.which(name, path=environment.get("PATH"))
        if path is not None:
            return path
    raise ProvisioningError(
        "no container runtime is available; the media tool bundle needs podman or docker"
    )


def bundle_command(runtime, build_directory, output_directory):
    return [
        runtime,
        "run",
        "--rm",
        "--name",
        build_directory.parent.name,
        "--platform",
        BUNDLE_PLATFORM,
        "--security-opt",
        "no-new-privileges",
        "--volume",
        f"{build_directory}:{BUILD_MOUNT}:ro,z",
        "--volume",
        f"{output_directory}:{OUTPUT_MOUNT}:rw,z",
        BUNDLE_IMAGE,
        "sh",
        f"{BUILD_MOUNT}/{BUILD_SCRIPT_NAME}",
    ]


def build_bundle(root, environment):
    runtime = container_runtime(environment)
    build_directory = root / "build"
    output_directory = root / "out"
    build_directory.mkdir()
    output_directory.mkdir()
    (build_directory / SOURCES_NAME).write_text(
        source_configuration(),
        encoding="utf-8",
    )
    (build_directory / BUILD_SCRIPT_NAME).write_text(build_script(), encoding="utf-8")
    (build_directory / CA_BUNDLE_NAME).write_bytes(certificate_authority_bundle())
    command = bundle_command(runtime, build_directory, output_directory)
    print(f"building the media tool bundle from {BUNDLE_IMAGE} ({BUNDLE_PLATFORM})")
    print("running: " + " ".join(command), flush=True)
    completed = subprocess.run(command, env=environment, check=False)
    if completed.returncode != 0:
        raise ProvisioningError(
            f"the media tool bundle build failed with exit code {completed.returncode}"
        )
    bundle = output_directory / "bundle"
    if not bundle.is_dir():
        raise ProvisioningError("the media tool bundle build produced no bundle directory")
    return bundle


def library_directories(bundle):
    directories = set()
    for path in bundle.rglob("*.so*"):
        if path.is_symlink() or path.is_file():
            directories.add(path.parent)
    return sorted(directories)


def bundle_safety_problems(bundle):
    problems = []
    protected = [bundle / "usr" / "bin", *library_directories(bundle)]
    for directory in protected:
        if not directory.is_dir():
            continue
        for entry in directory.iterdir():
            if entry.is_symlink() and os.readlink(entry).startswith("/"):
                problems.append(f"bundle contains an absolute symlink at {entry}")
                continue
            mode = entry.lstat().st_mode
            if stat.S_ISREG(mode) and mode & 0o6000:
                problems.append(f"bundle contains a set-user or set-group file at {entry}")
    return problems


def verify_bundle(bundle):
    problems = []
    binaries = bundle / "usr" / "bin"
    for name in BUNDLE_BINARIES:
        candidate = binaries / name
        if not candidate.is_file() or not os.access(candidate, os.X_OK):
            problems.append(f"bundle is missing an executable {name}")
    if not library_directories(bundle):
        problems.append("bundle contains no shared library directory")
    problems.extend(bundle_safety_problems(bundle))
    return problems


def wrapper_text(target, libraries):
    return WRAPPER_SCRIPT.format(
        libraries=shlex.quote(os.pathsep.join(libraries)),
        target=shlex.quote(str(target)),
    )


def write_wrappers(bundle, directory):
    directory.mkdir()
    libraries = [str(path) for path in library_directories(bundle)]
    for name in BUNDLE_BINARIES:
        wrapper = directory / name
        wrapper.write_text(
            wrapper_text(bundle / "usr" / "bin" / name, libraries),
            encoding="utf-8",
        )
        wrapper.chmod(0o755)
    return directory


def wrapper_problems(wrappers, bundle):
    if wrappers.is_symlink() or not wrappers.is_dir():
        return [f"wrapper directory {wrappers} is not a real directory"]
    problems = []
    expected = set(BUNDLE_BINARIES)
    present = {entry.name for entry in wrappers.iterdir()}
    for extra in sorted(present - expected):
        problems.append(f"wrapper directory contains an unexpected entry {extra}")
    for name in BUNDLE_BINARIES:
        wrapper = wrappers / name
        if wrapper.is_symlink() or not wrapper.is_file():
            problems.append(f"wrapper directory is missing the {name} wrapper")
            continue
        mode = wrapper.lstat().st_mode
        if mode & 0o6000:
            problems.append(f"wrapper {name} is set-user or set-group")
        if not os.access(wrapper, os.X_OK):
            problems.append(f"wrapper {name} is not executable")
        target = bundle / "usr" / "bin" / name
        if not target.is_file() or not os.access(target, os.X_OK):
            problems.append(f"wrapper {name} has no executable bundle target")
    return problems


def wrapper_environment(environment, wrappers):
    updated = dict(environment)
    updated["PATH"] = os.pathsep.join((str(wrappers), environment.get("PATH", "")))
    return updated


def export_provisioning(environment, wrappers, reportlab_python):
    if wrappers is None and reportlab_python is None:
        return
    github_path = environment.get("GITHUB_PATH", "").strip()
    github_env = environment.get("GITHUB_ENV", "").strip()
    if wrappers is not None and (not github_path or not github_env):
        raise ProvisioningError(
            "the media tool bundle cannot be exported without GITHUB_PATH and GITHUB_ENV"
        )
    if reportlab_python is not None and not github_env:
        raise ProvisioningError(
            f"{SPREADSHEET_PYTHON_VARIABLE} cannot be exported without GITHUB_ENV"
        )
    if wrappers is not None:
        with open(github_path, "a", encoding="utf-8") as handle:
            handle.write(f"{wrappers}\n")
    with open(github_env, "a", encoding="utf-8") as handle:
        if wrappers is not None:
            for variable, name in PDF_TOOL_VARIABLES:
                handle.write(f"{variable}={wrappers / name}\n")
        if reportlab_python is not None:
            handle.write(f"{SPREADSHEET_PYTHON_VARIABLE}={reportlab_python}\n")
    if wrappers is not None:
        print(f"exported PATH entry {wrappers}")
        for variable, name in PDF_TOOL_VARIABLES:
            print(f"exported {variable}={wrappers / name}")
    if reportlab_python is not None:
        print(f"exported {SPREADSHEET_PYTHON_VARIABLE}={reportlab_python}")


def provision_bundle(environment):
    ubuntu_release()
    machine = host_machine()
    if machine != REQUIRED_MACHINE:
        raise ProvisioningError(
            f"the media tool bundle requires {REQUIRED_MACHINE}, found {machine}"
        )
    root = Path(tempfile.mkdtemp(prefix="envai-media-bundle-"))
    bundle = build_bundle(root, environment)
    problems = verify_bundle(bundle)
    if problems:
        report_problems(problems)
        raise ProvisioningError("the built media tool bundle failed validation")
    wrappers = write_wrappers(bundle, root / WRAPPER_DIRECTORY_NAME)
    problems = wrapper_problems(wrappers, bundle)
    if problems:
        report_problems(problems)
        raise ProvisioningError("the built media tool wrappers failed validation")
    print(f"media tool bundle validated at {bundle}")
    print(f"media tool wrappers validated at {wrappers}")
    return wrappers


def selected_python(environment):
    configured = environment.get(SPREADSHEET_PYTHON_VARIABLE, "").strip()
    return configured or DEFAULT_SPREADSHEET_PYTHON


def reportlab_ready(python, environment):
    if not os.path.isfile(python) or not os.access(python, os.X_OK):
        return False
    return run_command([python, "-I", "-c", REPORTLAB_PROBE], environment).returncode == 0


def font_problems():
    if not FONT_PATH.is_file():
        return [f"{FONT_PATH} is missing; the runner image must provide fonts-dejavu-core"]
    if not os.access(FONT_PATH, os.R_OK):
        return [f"{FONT_PATH} is not readable"]
    return []


def system_python_platform(environment):
    result = run_command([SYSTEM_PYTHON, "-I", "-c", PLATFORM_PROBE], environment)
    if result.returncode != 0:
        detail = (result.stderr or result.stdout).strip()
        raise ProvisioningError(f"cannot inspect {SYSTEM_PYTHON}: {detail}")
    values = result.stdout.split()
    if len(values) != 2:
        raise ProvisioningError(
            f"unexpected platform probe output from {SYSTEM_PYTHON}: {result.stdout.strip()!r}"
        )
    machine, minor = values
    return minor, machine


def fetch_wheel(wheel, destination):
    request = urllib.request.Request(wheel.url, headers={"User-Agent": "envai-media-tools"})
    try:
        with urllib.request.urlopen(request, timeout=120) as response:
            payload = response.read()
    except (urllib.error.URLError, OSError) as error:
        raise ProvisioningError(
            f"cannot download {wheel.filename} from {wheel.url}: {error}"
        ) from error
    destination.write_bytes(payload)


def verify_wheel(path, expected):
    digest = hashlib.sha256()
    with open(path, "rb") as handle:
        for chunk in iter(lambda: handle.read(1048576), b""):
            digest.update(chunk)
    if digest.hexdigest() != expected:
        raise ProvisioningError(f"checksum mismatch for {path.name}")


def install_wheel(path, site_packages):
    try:
        with zipfile.ZipFile(path) as archive:
            for member in archive.namelist():
                parts = PurePosixPath(member).parts
                if member.startswith("/") or ".." in parts:
                    raise ProvisioningError(f"unsafe member {member} in {path.name}")
                if parts and parts[0].endswith(".data"):
                    raise ProvisioningError(f"unsupported wheel data directory in {path.name}")
            archive.extractall(site_packages)
    except zipfile.BadZipFile as error:
        raise ProvisioningError(f"{path.name} is not a readable wheel") from error


def create_virtual_environment(python, directory, environment):
    result = run_command(
        [python, "-I", "-m", "venv", "--without-pip", str(directory)],
        environment,
    )
    if result.returncode != 0:
        detail = (result.stderr or result.stdout).strip()
        raise ProvisioningError(f"cannot create a job-local virtual environment: {detail}")


def provision_reportlab(environment):
    python = selected_python(environment)
    if reportlab_ready(python, environment):
        print(f"spreadsheet pdf python {python} already provides reportlab")
        return None
    minor, machine = system_python_platform(environment)
    if (minor, machine) != (REQUIRED_PYTHON_MINOR, REQUIRED_MACHINE):
        raise ProvisioningError(
            f"job-local reportlab provisioning requires {SYSTEM_PYTHON} "
            f"{REQUIRED_PYTHON_MINOR} on {REQUIRED_MACHINE}, found {minor} on {machine}"
        )
    directory = Path(tempfile.mkdtemp(prefix="envai-media-python-"))
    create_virtual_environment(SYSTEM_PYTHON, directory, environment)
    site_packages = directory / "lib" / f"python{minor}" / "site-packages"
    if not site_packages.is_dir():
        raise ProvisioningError(f"virtual environment {directory} has no {site_packages}")
    with tempfile.TemporaryDirectory(prefix="envai-media-wheels-") as downloads:
        for wheel in WHEELS:
            destination = Path(downloads) / wheel.filename
            fetch_wheel(wheel, destination)
            verify_wheel(destination, wheel.sha256)
            install_wheel(destination, site_packages)
    virtual_python = directory / "bin" / "python3"
    if not reportlab_ready(str(virtual_python), environment):
        raise ProvisioningError("reportlab is unavailable after job-local installation")
    print(f"installed pinned reportlab wheels into {site_packages}")
    return str(virtual_python)


def capability_problems(environment):
    problems = font_problems()
    python = selected_python(environment)
    if not reportlab_ready(python, environment):
        problems.append(f"{python} cannot import the reportlab renderer modules")
    return problems


def check(environment):
    statuses = inspect_all(environment)
    print_report(statuses)
    problems = capability_problems(environment)
    report_problems(problems)
    if all(status.adequate for status in statuses) and not problems:
        print("all required media tool capabilities are available")
        return 0
    print("required media tool capabilities are missing or inadequate", file=sys.stderr)
    return 1


def ensure(environment):
    statuses = inspect_all(environment)
    print_report(statuses)
    wrappers = None
    if inadequate_binaries(statuses):
        print(
            "provisioning a job-local media tool bundle for: "
            + " ".join(inadequate_binaries(statuses))
        )
        try:
            wrappers = provision_bundle(environment)
        except ProvisioningError as error:
            print(str(error), file=sys.stderr)
            return 1
        updated = wrapper_environment(environment, wrappers)
        print("post-provision capability check")
        statuses = inspect_all(updated)
        print_report(statuses)
        if inadequate_binaries(statuses):
            print(
                "media tool capabilities remain missing or inadequate after bundle provisioning",
                file=sys.stderr,
            )
            return 1
        environment = updated
    else:
        print(
            "all required media tool capabilities are already available; "
            "skipping bundle provisioning"
        )
    font_issues = font_problems()
    if font_issues:
        report_problems(font_issues)
        print("required media tool capabilities are missing or inadequate", file=sys.stderr)
        return 1
    try:
        reportlab_python = provision_reportlab(environment)
    except ProvisioningError as error:
        print(str(error), file=sys.stderr)
        return 1
    if reportlab_python is not None and not reportlab_ready(reportlab_python, environment):
        print(
            "reportlab remains unavailable for the spreadsheet pdf renderer",
            file=sys.stderr,
        )
        return 1
    try:
        export_provisioning(environment, wrappers, reportlab_python)
    except ProvisioningError as error:
        print(str(error), file=sys.stderr)
        return 1
    print("media tool provisioning complete")
    return 0


def main(arguments=None):
    parser = argparse.ArgumentParser(
        description="Verify or provision the audio and PDF tools required by control-plane conversion tests.",
    )
    parser.add_argument(
        "--check",
        action="store_true",
        help="verify capabilities without building the media tool bundle or job-local wheels",
    )
    options = parser.parse_args(arguments)
    environment = dict(os.environ)
    if options.check:
        return check(environment)
    return ensure(environment)


if __name__ == "__main__":
    sys.exit(main())
