#!/usr/bin/env python3
"""Cross-check Trivy runtime packages against an independent Syft inventory."""

import re


SYFT_TOOL_NAME = "syft"
SYFT_VERSION = "1.58.0"
SYFT_SCHEMA_VERSION = "16.1.13"
DIGEST_RE = re.compile(r"^sha256:[0-9a-f]{64}\Z")
SUBJECT_RE = re.compile(r"^[^\s@]+@sha256:[0-9a-f]{64}\Z")

SYFT_FOUND_BY = {
    "deb": "dpkg-db-cataloger",
    "apk": "apk-db-cataloger",
    "php-composer": "php-composer-installed-cataloger",
    "go-module": "go-module-binary-cataloger",
}

TARGET_SCOPED_ECOSYSTEMS = frozenset({"php-composer", "go-module"})

COMPONENT_SPECS = {
    "control-plane": {
        "distro": "debian",
        "ecosystems": ("deb", "php-composer"),
        "trivy_types": {
            ("os-pkgs", "debian"): "deb",
            ("lang-pkgs", "composer-vendor"): "php-composer",
        },
        "syft_catalogers": ("dpkg-db-cataloger", "php-composer-installed-cataloger"),
        "ignored_trivy_types": {("lang-pkgs", "python-pkg")},
        "sentinel_packages": {
            "deb": ("curl", "python3", "tini"),
            "php-composer": ("laravel/framework",),
        },
    },
    "execution-plane": {
        "distro": "alpine",
        "ecosystems": ("apk", "go-module"),
        "trivy_types": {
            ("os-pkgs", "alpine"): "apk",
            ("lang-pkgs", "gobinary"): "go-module",
        },
        "syft_catalogers": ("apk-db-cataloger", "go-module-binary-cataloger"),
        "sentinel_packages": {
            "apk": ("ca-certificates",),
            "go-module": ("github.com/go-chi/chi/v5", "github.com/jackc/pgx/v5"),
        },
    },
    "edge": {
        "distro": "alpine",
        "ecosystems": ("apk", "go-module"),
        "trivy_types": {
            ("os-pkgs", "alpine"): "apk",
            ("lang-pkgs", "gobinary"): "go-module",
        },
        "syft_catalogers": ("apk-db-cataloger", "go-module-binary-cataloger"),
        "sentinel_packages": {
            "apk": ("ca-certificates",),
            "go-module": ("github.com/caddyserver/caddy/v2",),
        },
    },
    "console": {
        "distro": "alpine",
        "ecosystems": ("apk", "go-module"),
        "trivy_types": {
            ("os-pkgs", "alpine"): "apk",
            ("lang-pkgs", "gobinary"): "go-module",
        },
        "syft_catalogers": ("apk-db-cataloger", "go-module-binary-cataloger"),
        "sentinel_packages": {
            "apk": ("ca-certificates",),
            "go-module": ("github.com/caddyserver/caddy/v2",),
        },
    },
}


class InventoryError(ValueError):
    pass


def object_value(value, name):
    if not isinstance(value, dict):
        raise InventoryError(f"{name} must be an object")
    return value


def list_value(value, name):
    if not isinstance(value, list):
        raise InventoryError(f"{name} must be an array")
    return value


def string_value(value, name, *, allow_empty=False):
    if not isinstance(value, str) or value != value.strip() or (not value and not allow_empty):
        raise InventoryError(f"{name} must be {'an' if allow_empty else 'a nonempty'} trimmed string")
    return value


def add_package(store, tool, ecosystem, target, name, version):
    names = store.setdefault(ecosystem, {}).setdefault(target, {})
    versions = names.setdefault(name, set())
    if versions and version not in versions:
        raise InventoryError(f"{tool} inventory has conflicting versions for one package")
    versions.add(version)


def runtime_target_path(value, name, *, absolute):
    value = string_value(value, name)
    if "\x00" in value:
        raise InventoryError(f"{name} contains an invalid runtime path character")
    if absolute:
        if not value.startswith("/") or value.startswith("//"):
            raise InventoryError(f"{name} is not an absolute runtime path")
        relative = value[1:]
    else:
        if value.startswith("/"):
            raise InventoryError(f"{name} is not a relative Trivy target path")
        relative = value
    segments = relative.split("/")
    if not relative or any(segment in {"", ".", ".."} for segment in segments):
        raise InventoryError(f"{name} is not a normalized runtime path")
    return relative


def syft_runtime_targets(artifact, location):
    artifact = object_value(artifact, location)
    locations = list_value(artifact.get("locations"), f"{location}.locations")
    if not locations:
        raise InventoryError(f"{location} has no runtime location")
    targets = set()
    for index, value in enumerate(locations):
        where = f"{location}.locations[{index}]"
        entry = object_value(value, where)
        raw_path = string_value(entry.get("path"), f"{where}.path")
        target = runtime_target_path(raw_path, f"{where}.path", absolute=True)
        full_path = entry.get("fullPath")
        if full_path not in (None, ""):
            full_text = string_value(full_path, f"{where}.fullPath")
            if full_text != raw_path:
                raise InventoryError(f"{where} has an unmappable nested archive path")
        targets.add(target)
    return targets


def trivy_package_identity(result_type, package, location):
    package = object_value(package, location)
    name = string_value(package.get("Name"), f"{location}.Name")
    epoch_value = package.get("Epoch")
    if epoch_value is None:
        epoch = 0
    elif type(epoch_value) is int and 0 <= epoch_value <= 2147483647:
        epoch = epoch_value
    else:
        raise InventoryError(f"{location}.Epoch is not a nonnegative integer")
    release_value = package.get("Release")
    if release_value is None or release_value == "":
        release = ""
    else:
        release = string_value(release_value, f"{location}.Release")
    raw_version = package.get("Version")
    relationship = package.get("Relationship")
    if result_type == "debian":
        version = string_value(raw_version, f"{location}.Version")
        version = f"{epoch}:" + version if epoch else version
        version = f"{version}-{release}" if release else version
        installed_version = version
    elif result_type == "gobinary":
        if epoch or release:
            raise InventoryError(f"{location} has unmappable Go package version fields")
        if raw_version is None or raw_version == "":
            if relationship != "root":
                raise InventoryError(f"{location} Go package is missing a version")
            version = "UNKNOWN"
            installed_version = ""
        else:
            raw_text = string_value(raw_version, f"{location}.Version")
            installed_version = raw_text
            if name == "stdlib":
                if not raw_text.startswith("v") or len(raw_text) == 1:
                    raise InventoryError(f"{location} standard library version is not v-prefixed")
                version = raw_text[1:]
            else:
                version = raw_text
    else:
        if epoch or release:
            raise InventoryError(f"{location} has unmappable package version fields")
        version = string_value(raw_version, f"{location}.Version")
        installed_version = version
    return name, version, installed_version


def syft_artifact_identity(artifact, location, allowed_ecosystems):
    artifact = object_value(artifact, location)
    name = string_value(artifact.get("name"), f"{location}.name")
    raw_version = string_value(artifact.get("version"), f"{location}.version")
    artifact_type = string_value(artifact.get("type"), f"{location}.type")
    found_by = string_value(artifact.get("foundBy"), f"{location}.foundBy")
    if artifact_type not in allowed_ecosystems:
        raise InventoryError(f"{location} has unexpected or unmappable package type")
    if found_by != SYFT_FOUND_BY[artifact_type]:
        raise InventoryError(f"{location} was produced by an unexpected cataloger")
    if artifact_type == "go-module":
        metadata = object_value(artifact.get("metadata"), f"{location}.metadata")
        if name == "stdlib":
            if not raw_version.startswith("go") or len(raw_version) == 2:
                raise InventoryError(f"{location} standard library version is not go-prefixed")
            compiled = string_value(metadata.get("goCompiledVersion"), f"{location}.metadata.goCompiledVersion")
            if compiled != raw_version:
                raise InventoryError(f"{location} standard library metadata disagrees with its version")
            version = raw_version[2:]
        else:
            main_module = string_value(metadata.get("mainModule"), f"{location}.metadata.mainModule")
            if raw_version == "UNKNOWN":
                if name != main_module:
                    raise InventoryError(f"{location} non-root Go module has an unknown version")
                version = "UNKNOWN"
            else:
                version = raw_version
    else:
        version = raw_version
    return artifact_type, name, version


def validate_trivy_inventory(report, spec, subject, expected_scan_name):
    report = object_value(report, "Trivy report")
    if type(report.get("SchemaVersion")) is not int or report["SchemaVersion"] != 2:
        raise InventoryError("unsupported or missing Trivy report SchemaVersion (expected 2)")
    if report.get("ArtifactType") != "container_image":
        raise InventoryError("Trivy inventory report is not a container image report")
    if report.get("ArtifactName") != expected_scan_name:
        raise InventoryError("report ArtifactName does not match the scan input")
    if expected_scan_name != subject:
        raise InventoryError("inventory scan must use the immutable image subject as ArtifactName")
    metadata = object_value(report.get("Metadata"), "Trivy report Metadata")
    if metadata.get("Reference") != subject:
        raise InventoryError("Trivy report Reference does not match the immutable subject")
    image_config = object_value(metadata.get("ImageConfig"), "Trivy report ImageConfig")
    if image_config.get("architecture") != "amd64" or image_config.get("os") != "linux":
        raise InventoryError("Trivy report platform is not linux/amd64")
    os_info = object_value(metadata.get("OS"), "Trivy report Metadata.OS")
    if os_info.get("Family") != spec["distro"]:
        raise InventoryError("Trivy report operating system does not match the component catalog")
    string_value(os_info.get("Name"), "Trivy report Metadata.OS.Name")
    results_value = report.get("Results")
    if results_value is None:
        raise InventoryError("Trivy report inventory is missing Results")
    results = list_value(results_value, "report Results")
    if not results:
        raise InventoryError("Trivy report inventory Results is empty")
    packages = {}
    for index, value in enumerate(results):
        where = f"report Results[{index}]"
        result = object_value(value, where)
        target_value = string_value(result.get("Target"), f"{where}.Target")
        result_class = string_value(result.get("Class"), f"{where}.Class")
        result_type = string_value(result.get("Type"), f"{where}.Type")
        if (result_class, result_type) in spec.get("ignored_trivy_types", set()):
            if result.get("Packages") is not None:
                list_value(result.get("Packages"), f"{where}.Packages")
            continue
        ecosystem = spec["trivy_types"].get((result_class, result_type))
        if ecosystem is None:
            raise InventoryError(f"{where} has unexpected or unmappable inventory class and type")
        target = (
            runtime_target_path(target_value, f"{where}.Target", absolute=False)
            if ecosystem in TARGET_SCOPED_ECOSYSTEMS
            else ""
        )
        package_values = list_value(result.get("Packages"), f"{where}.Packages")
        if not package_values:
            raise InventoryError(f"{where}.Packages is empty")
        installed = set()
        for package_index, package_value in enumerate(package_values):
            location = f"{where}.Packages[{package_index}]"
            name, version, installed_version = trivy_package_identity(
                result_type, package_value, location
            )
            add_package(packages, "Trivy", ecosystem, target, name, version)
            installed.add((name, installed_version))
        vulnerabilities_value = result.get("Vulnerabilities")
        if vulnerabilities_value is not None:
            for vuln_index, vuln_value in enumerate(
                list_value(vulnerabilities_value, f"{where}.Vulnerabilities")
            ):
                location = f"{where}.Vulnerabilities[{vuln_index}]"
                vuln = object_value(vuln_value, location)
                key = (
                    string_value(vuln.get("PkgName"), f"{location}.PkgName"),
                    string_value(vuln.get("InstalledVersion"), f"{location}.InstalledVersion"),
                )
                if key not in installed:
                    raise InventoryError(f"{location} is not present in the installed package inventory")
    for ecosystem in spec["ecosystems"]:
        if not packages.get(ecosystem):
            raise InventoryError(f"Trivy report inventory is missing {ecosystem} packages")
    return packages


def validate_syft_inventory(report, spec, subject, digest):
    report = object_value(report, "Syft inventory report")
    schema = object_value(report.get("schema"), "Syft report schema")
    if schema.get("version") != SYFT_SCHEMA_VERSION:
        raise InventoryError("unsupported Syft report schema version")
    descriptor = object_value(report.get("descriptor"), "Syft report descriptor")
    if descriptor.get("name") != SYFT_TOOL_NAME or descriptor.get("version") != SYFT_VERSION:
        raise InventoryError("Syft report descriptor does not match the pinned tool")
    configuration = object_value(descriptor.get("configuration"), "Syft report configuration")
    catalogers = object_value(configuration.get("catalogers"), "Syft report catalogers")
    used = {
        string_value(value, "Syft report used cataloger")
        for value in list_value(catalogers.get("used"), "Syft report used catalogers")
    }
    for cataloger in spec["syft_catalogers"]:
        if cataloger not in used:
            raise InventoryError("Syft report is missing a required package cataloger")
    source = object_value(report.get("source"), "Syft report source")
    if source.get("type") != "image":
        raise InventoryError("Syft report source is not a container image")
    if source.get("id") != digest.removeprefix("sha256:"):
        raise InventoryError("Syft source identity does not match the immutable digest")
    if source.get("version") != digest:
        raise InventoryError("Syft source version does not match the immutable digest")
    source_metadata = object_value(source.get("metadata"), "Syft report source metadata")
    if source_metadata.get("userInput") != subject:
        raise InventoryError("Syft source input does not match the immutable subject")
    if source_metadata.get("manifestDigest") != digest:
        raise InventoryError("Syft manifest digest does not match the immutable digest")
    if source_metadata.get("architecture") != "amd64" or source_metadata.get("os") != "linux":
        raise InventoryError("Syft source platform is not linux/amd64")
    distro = object_value(report.get("distro"), "Syft report distro")
    if distro.get("id") != spec["distro"]:
        raise InventoryError("Syft report operating system does not match the component catalog")
    string_value(distro.get("versionID"), "Syft report distro versionID")
    artifacts = list_value(report.get("artifacts"), "Syft report artifacts")
    if not artifacts:
        raise InventoryError("Syft report artifacts is empty")
    packages = {}
    for index, value in enumerate(artifacts):
        location = f"Syft artifacts[{index}]"
        artifact_type, name, version = syft_artifact_identity(value, location, set(spec["ecosystems"]))
        targets = (
            syft_runtime_targets(value, location)
            if artifact_type in TARGET_SCOPED_ECOSYSTEMS
            else {""}
        )
        for target in targets:
            add_package(packages, "Syft", artifact_type, target, name, version)
    for ecosystem in spec["ecosystems"]:
        if not packages.get(ecosystem):
            raise InventoryError(f"Syft report inventory is missing {ecosystem} packages")
    return packages


def package_occurrences(inventory, ecosystem):
    return {
        (target, name, version)
        for target, names in inventory.get(ecosystem, {}).items()
        for name, versions in names.items()
        for version in versions
    }


def validate_independent_inventory(
    trivy_report,
    syft_report,
    *,
    component,
    artifact,
    subject,
    digest,
    expected_scan_name,
):
    spec = COMPONENT_SPECS.get(component)
    if spec is None:
        raise InventoryError("unsupported inventory component")
    if artifact != f"{component}/linux-amd64":
        raise InventoryError("inventory component does not match artifact")
    if not isinstance(digest, str) or DIGEST_RE.fullmatch(digest) is None:
        raise InventoryError("inventory digest must be a canonical sha256 digest")
    if not isinstance(subject, str) or SUBJECT_RE.fullmatch(subject) is None:
        raise InventoryError("inventory subject must be an immutable digest reference")
    if subject.split("@", 1)[1] != digest:
        raise InventoryError("inventory subject does not match the immutable digest")
    trivy_packages = validate_trivy_inventory(trivy_report, spec, subject, expected_scan_name)
    syft_packages = validate_syft_inventory(syft_report, spec, subject, digest)
    summary = {}
    for ecosystem in spec["ecosystems"]:
        trivy_set = package_occurrences(trivy_packages, ecosystem)
        syft_set = package_occurrences(syft_packages, ecosystem)
        trivy_names = {name for _, name, _ in trivy_set}
        syft_names = {name for _, name, _ in syft_set}
        for sentinel in spec["sentinel_packages"][ecosystem]:
            if sentinel not in trivy_names or sentinel not in syft_names:
                raise InventoryError(
                    f"inventory coverage is missing required {ecosystem} package {sentinel}"
                )
        missing = syft_set - trivy_set
        unexpected = trivy_set - syft_set
        if missing or unexpected:
            raise InventoryError(
                f"independent {component} {ecosystem} inventory mismatch: "
                f"{len(missing)} package(s) missing from Trivy, "
                f"{len(unexpected)} unexpected package(s) in Trivy"
            )
        summary[ecosystem] = {"trivy": len(trivy_set), "syft": len(syft_set)}
    return summary
