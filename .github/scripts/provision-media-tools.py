#!/usr/bin/env python3

import argparse
import os
import re
import shutil
import subprocess
import sys
import tempfile
from dataclasses import dataclass
from pathlib import Path


KEYRING = Path("/usr/share/keyrings/ubuntu-archive-keyring.gpg")
OS_RELEASE_PATH = Path("/etc/os-release")
SOURCES_NAME = "media-tools.sources"
APT_SCOPE_OPTIONS = (
    "-o",
    "Dir::Etc::sourceparts=-",
    "-o",
    "APT::Get::List-Cleanup=0",
    "-o",
    "APT::Update::Error-Mode=any",
)


class ProvisioningError(RuntimeError):
    pass


@dataclass(frozen=True)
class Listing:
    label: str
    arguments: tuple[str, ...]
    tokens: tuple[str, ...]
    name_column: bool = False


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
    version_result = run_command([path, *tool.version_arguments], environment)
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
        result = run_command([path, *listing.arguments], environment)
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


def unhealthy_packages(statuses):
    packages = []
    for status in statuses:
        if not status.adequate and status.tool.package not in packages:
            packages.append(status.tool.package)
    return packages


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
    if values.get("ID") != "ubuntu" or values.get("VERSION_ID") != "24.04":
        raise ProvisioningError(
            f"media tool fallback requires Ubuntu 24.04, found {values.get('ID', 'unknown')} {values.get('VERSION_ID', 'unknown')}"
        )
    return values


def source_configuration():
    stanza = (
        "Types: deb\n"
        "URIs: {uri}\n"
        "Suites: {suites}\n"
        "Components: main restricted universe multiverse\n"
        "Signed-By: {keyring}\n"
    )
    return "\n".join(
        (
            stanza.format(
                uri="https://archive.ubuntu.com/ubuntu",
                suites="noble noble-updates noble-backports",
                keyring=KEYRING,
            ),
            stanza.format(
                uri="https://security.ubuntu.com/ubuntu",
                suites="noble-security",
                keyring=KEYRING,
            ),
        )
    )


def privilege_prefix(environment):
    if os.geteuid() == 0:
        return []
    sudo = shutil.which("sudo", path=environment.get("PATH"))
    if sudo is None:
        raise ProvisioningError("sudo is required to install Ubuntu packages")
    return [sudo]


def apt_command(apt_get, prefix, sources, arguments):
    return [
        *prefix,
        apt_get,
        "-o",
        f"Dir::Etc::sourcelist={sources}",
        *APT_SCOPE_OPTIONS,
        *arguments,
    ]


def run_apt(command, environment, action):
    print("running: " + " ".join(command), flush=True)
    completed = subprocess.run(command, env=environment, check=False)
    if completed.returncode != 0:
        print(
            f"apt-get {action} failed with exit code {completed.returncode}",
            file=sys.stderr,
        )
        return completed.returncode if completed.returncode > 0 else 1
    return 0


def install_packages(packages, environment):
    ubuntu_release()
    apt_get = shutil.which("apt-get", path=environment.get("PATH"))
    if apt_get is None:
        raise ProvisioningError("apt-get is required to install Ubuntu packages")
    prefix = privilege_prefix(environment)
    with tempfile.TemporaryDirectory(prefix="media-tools-apt-") as directory:
        sources = Path(directory) / SOURCES_NAME
        sources.write_text(source_configuration(), encoding="utf-8")
        sources.chmod(0o644)
        update = apt_command(apt_get, prefix, sources, ("update",))
        code = run_apt(update, environment, "update")
        if code != 0:
            return code
        install = apt_command(
            apt_get,
            prefix,
            sources,
            ("install", "-y", "--no-install-recommends", *packages),
        )
        return run_apt(install, environment, "install")


def check(environment):
    statuses = inspect_all(environment)
    print_report(statuses)
    if all(status.adequate for status in statuses):
        print("all required media tool capabilities are available")
        return 0
    print("required media tool capabilities are missing or inadequate", file=sys.stderr)
    return 1


def ensure(environment):
    statuses = inspect_all(environment)
    print_report(statuses)
    packages = unhealthy_packages(statuses)
    if not packages:
        print("all required media tool capabilities are already available; skipping package installation")
        return 0
    print("installing Ubuntu packages: " + " ".join(packages))
    try:
        code = install_packages(packages, environment)
    except ProvisioningError as error:
        print(str(error), file=sys.stderr)
        return 1
    if code != 0:
        return code
    print("post-install capability check")
    statuses = inspect_all(environment)
    print_report(statuses)
    if not all(status.adequate for status in statuses):
        print(
            "media tool capabilities remain missing or inadequate after installation",
            file=sys.stderr,
        )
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
        help="verify capabilities without installing packages",
    )
    options = parser.parse_args(arguments)
    environment = dict(os.environ)
    if options.check:
        return check(environment)
    return ensure(environment)


if __name__ == "__main__":
    sys.exit(main())
