#!/usr/bin/env python3
from __future__ import annotations

import argparse
import hashlib
import json
import re
import subprocess
import sys
import time
from dataclasses import dataclass
from pathlib import Path


DIGEST_RE = re.compile(r"^sha256:[0-9a-f]{64}\Z")
IMAGE_RE = re.compile(r"^[a-z0-9]+(?:[._-][a-z0-9]+)*(?::[0-9]+)?/[a-z0-9]+(?:[._/-][a-z0-9]+)*$")
PLATFORM = "linux/amd64"
GHCR_BASE_RE = re.compile(r"^ghcr\.io/([a-z0-9][a-z0-9-]*)/([a-z0-9][a-z0-9._-]*)\Z")
IMAGE_MANIFEST_TYPES = (
    "application/vnd.docker.distribution.manifest.v2+json",
    "application/vnd.oci.image.manifest.v1+json",
)
IMMUTABLE_PIN_RE = re.compile(
    r"^(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)(?:-(?:alpha|beta|dev)\.[1-9][0-9]*)?-[0-9a-f]{12}\Z"
)
MANIFEST_BLOB_RETRY_DELAYS = (2, 4, 8, 16, 30)
EXPECTED_COMPONENTS = ("control-plane", "execution-plane", "edge", "console")
SHA_RE = re.compile(r"^[0-9a-f]{40}\Z")
SHORT_SHA_RE = re.compile(r"^[0-9a-f]{12}\Z")
RELEASE_TAG_RE = re.compile(
    r"^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-(alpha|beta|dev)\.([1-9][0-9]*))?\Z"
)
REGISTRY_FAILURE_PATTERNS = (
    re.compile(r"\b(?:401|403|429|5\d{2})\b", re.IGNORECASE),
    re.compile(r"\b(?:unauthorized|denied|forbidden|authentication required)\b", re.IGNORECASE),
    re.compile(
        r"\b(?:connection reset(?: by peer)?|connection refused|broken pipe|unexpected eof|network is unreachable|no route to host)\b",
        re.IGNORECASE,
    ),
    re.compile(r"\b(?:i/o timeout|context deadline exceeded|timed? ?out|timeout)\b", re.IGNORECASE),
    re.compile(r"\b(?:no such host|temporary failure in name resolution|dns)\b", re.IGNORECASE),
    re.compile(r"\b(?:tls handshake(?: timeout)?|tls:|x509:|certificate)\b", re.IGNORECASE),
    re.compile(r"\b(?:bad gateway|gateway timeout|service unavailable|internal server error)\b", re.IGNORECASE),
)
REGISTRY_ABSENCE_PATTERNS = (
    re.compile(r"\b(?:manifest_unknown|name_unknown|manifest unknown)\b", re.IGNORECASE),
    re.compile(r"\b404\b"),
    re.compile(r"\bnot found\b", re.IGNORECASE),
)


class DockerPublishError(Exception):
    pass


@dataclass(frozen=True)
class DigestCheck:
    image: str
    digest: str

    @property
    def reference(self) -> str:
        return f"{self.image}@{self.digest}"


@dataclass(frozen=True)
class PromotionTarget:
    name: str
    tag: str


@dataclass(frozen=True)
class BuildEvidence:
    component: str
    image: str
    digest: str
    release: str
    sha: str


def normalize_digest(value: str) -> str:
    text = value.strip() if isinstance(value, str) else ""
    match = DIGEST_RE.match(text)
    if match is None:
        raise DockerPublishError(f"digest {value!r} is not canonical sha256")
    return match.group(0)


def parse_digest(raw: str, image: str) -> DigestCheck:
    name = (image or "").strip().lower()
    if IMAGE_RE.match(name) is None:
        raise DockerPublishError(f"image {image!r} is not a registry repository")
    return DigestCheck(name, normalize_digest(raw))


def _run_crane(args: list[str], runner=None) -> str:
    cmd = runner or subprocess.run
    try:
        result = cmd(["crane", *args], capture_output=True, text=True, check=False)
    except OSError as exc:
        raise DockerPublishError(f"crane execution failed: {exc}") from exc
    if result.returncode != 0:
        detail = (result.stderr or "").strip() or f"exit code {result.returncode}"
        raise DockerPublishError(f"crane {' '.join(args)} failed: {detail}")
    return (result.stdout or "").strip()


def verify_digest(check: DigestCheck, runner=None) -> DigestCheck:
    manifest = _run_crane(["manifest", "--platform", PLATFORM, check.reference], runner)
    try:
        parsed = json.loads(manifest)
    except ValueError as exc:
        raise DockerPublishError("registry manifest is not valid json") from exc
    if not isinstance(parsed, dict):
        raise DockerPublishError("registry manifest is not a single image manifest")
    if parsed.get("mediaType") not in IMAGE_MANIFEST_TYPES:
        raise DockerPublishError("registry manifest is not a single-platform image")
    config = parsed.get("config")
    if not isinstance(config, dict) or not config.get("digest"):
        raise DockerPublishError("registry manifest has no image config")
    layers = parsed.get("layers")
    if not isinstance(layers, list) or not layers:
        raise DockerPublishError("registry manifest has no layers")
    remote = _run_crane(["digest", "--platform", PLATFORM, check.reference], runner)
    if normalize_digest(remote) != check.digest:
        raise DockerPublishError("registry digest does not match build digest")
    return check


def _read_json_object(path: Path) -> dict:
    try:
        if path.is_symlink() or not path.is_file():
            raise DockerPublishError(f"missing or non-regular OCI metadata: {path.name}")
        raw = json.loads(path.read_bytes())
    except (OSError, ValueError) as exc:
        raise DockerPublishError(f"cannot read OCI metadata: {path.name}") from exc
    if not isinstance(raw, dict):
        raise DockerPublishError(f"invalid OCI object: {path.name}")
    return raw


def _verify_blob(layout: Path, descriptor: dict) -> Path:
    if not isinstance(descriptor, dict):
        raise DockerPublishError("invalid OCI blob descriptor")
    digest = normalize_digest(descriptor.get("digest"))
    size = descriptor.get("size")
    path = layout / "blobs" / "sha256" / digest.split(":")[1]
    if type(size) is not int or size <= 0 or path.is_symlink() or not path.is_file():
        raise DockerPublishError("invalid or missing OCI blob")
    try:
        if path.stat().st_size != size:
            raise DockerPublishError("OCI blob size differs from the descriptor")
        with path.open("rb") as handle:
            actual = hashlib.file_digest(handle, "sha256").hexdigest()
    except OSError as exc:
        raise DockerPublishError("cannot read OCI blob") from exc
    if f"sha256:{actual}" != digest:
        raise DockerPublishError("OCI blob content differs from the descriptor")
    return path


def read_verified_oci(layout_path: str, digest: str) -> tuple[dict, dict]:
    expected = normalize_digest(digest)
    layout = Path(layout_path)
    if layout.is_symlink() or not layout.is_dir() or any(
        item.is_symlink() for item in (layout / "blobs", layout / "blobs" / "sha256")
    ):
        raise DockerPublishError("OCI layout is not a regular local directory")
    if _read_json_object(layout / "oci-layout").get("imageLayoutVersion") != "1.0.0":
        raise DockerPublishError("unsupported OCI layout version")
    index = _read_json_object(layout / "index.json")
    manifests = index.get("manifests")
    if index.get("schemaVersion") != 2 or not isinstance(manifests, list) or len(manifests) != 1:
        raise DockerPublishError("OCI layout must contain exactly one image manifest")
    descriptor = manifests[0]
    if not isinstance(descriptor, dict) or descriptor.get("mediaType") not in IMAGE_MANIFEST_TYPES:
        raise DockerPublishError("OCI layout does not contain a single image manifest")
    if normalize_digest(descriptor.get("digest")) != expected:
        raise DockerPublishError("OCI manifest digest does not match the build digest")
    manifest = _read_json_object(_verify_blob(layout, descriptor))
    if manifest.get("schemaVersion") != 2 or manifest.get("mediaType") != descriptor["mediaType"]:
        raise DockerPublishError("invalid OCI image manifest")
    config = _read_json_object(_verify_blob(layout, manifest.get("config")))
    if config.get("os") != "linux" or config.get("architecture") != "amd64":
        raise DockerPublishError("OCI image does not target linux/amd64")
    layers = manifest.get("layers")
    if not isinstance(layers, list) or not layers:
        raise DockerPublishError("OCI manifest has no layers")
    for layer in layers:
        _verify_blob(layout, layer)
    return manifest, config


def verify_oci_layout(layout_path: str, digest: str) -> str:
    read_verified_oci(layout_path, digest)
    return normalize_digest(digest)


def verify_local_set(
    by_component: dict[str, BuildEvidence],
    *, image_base: str, layout_root: str, release_tag: str, sha: str,
) -> list[tuple[Path, DigestCheck]]:
    if GHCR_BASE_RE.fullmatch(image_base or "") is None:
        raise DockerPublishError("expected image base must be an exact GHCR owner/repository")
    validated = validate_evidence_set(
        list(by_component.values()), expected_image_base=image_base,
        expected_release=release_tag, expected_sha=sha,
    )
    root = Path(layout_root)
    if root.is_symlink() or not root.is_dir():
        raise DockerPublishError("local OCI layout root is not a regular directory")
    verified = []
    for component in EXPECTED_COMPONENTS:
        item = validated[component]
        layout = root / component
        verify_oci_layout(str(layout), item.digest)
        verified.append((layout, DigestCheck(item.image, item.digest)))
    return verified


def prepare_local_promotion(
    by_component: dict[str, BuildEvidence],
    *, image_base: str, layout_root: str, release_tag: str, channel: str, short_sha: str,
    sha: str, alias_eligible: bool, runner=None,
) -> None:
    validate_coordinates(release_tag=release_tag, channel=channel, sha=sha, short_sha=short_sha)
    layouts = verify_local_set(by_component, image_base=image_base, layout_root=layout_root,
                               release_tag=release_tag, sha=sha)
    plan = plan_promotion(
        by_component, release_tag=release_tag, channel=channel, short_sha=short_sha,
        alias_eligible=alias_eligible,
    )
    preflight_immutable_pins([(check, target) for check, target in plan if _is_immutable_pin(target.tag)], runner=runner)
    for layout, destination in layouts:
        pushed = _run_crane(["push", str(layout), destination.reference], runner)
        if pushed != destination.reference:
            raise DockerPublishError("registry push did not return the exact scanned reference")
    for _, destination in layouts:
        verify_digest(destination, runner)


def _is_immutable_pin(tag: str) -> bool:
    return IMMUTABLE_PIN_RE.match(tag or "") is not None


def _existing_tag_digest(image: str, tag: str, runner=None) -> str | None:
    cmd = runner or subprocess.run
    try:
        result = cmd(["crane", "digest", f"{image}:{tag}"], capture_output=True, text=True, check=False)
    except OSError as exc:
        raise DockerPublishError(f"crane execution failed: {exc}") from exc
    if result.returncode == 0:
        raw = (result.stdout or "").strip()
        return normalize_digest(raw)
    err_text = ((result.stderr or "") + "\n" + (result.stdout or "")).strip()
    if not err_text:
        raise DockerPublishError(f"crane digest {image}:{tag} failed with empty error output")
    for pattern in REGISTRY_FAILURE_PATTERNS:
        if pattern.search(err_text):
            raise DockerPublishError(
                f"crane digest {image}:{tag} failed with registry or network error: {err_text}"
            )
    for pattern in REGISTRY_ABSENCE_PATTERNS:
        if pattern.search(err_text):
            return None
    raise DockerPublishError(
        f"crane digest {image}:{tag} failed with unclassified error: {err_text}"
    )


def validate_coordinates(*, release_tag: str, channel: str, sha: str, short_sha: str) -> None:
    if not SHA_RE.match(sha or ""):
        raise DockerPublishError(f"sha {sha!r} must be forty lowercase hex characters")
    if not SHORT_SHA_RE.match(short_sha or ""):
        raise DockerPublishError(f"short sha {short_sha!r} must be twelve lowercase hex characters")
    if short_sha != sha[:12]:
        raise DockerPublishError(
            f"short sha {short_sha!r} does not match first twelve characters of sha {sha[:12]!r}"
        )
    if channel not in ("stable", "alpha", "beta", "dev"):
        raise DockerPublishError(f"channel {channel!r} is not stable, alpha, beta or dev")
    match = RELEASE_TAG_RE.match(release_tag or "")
    if match is None:
        raise DockerPublishError(f"release tag {release_tag!r} is not a canonical release tag")
    prerelease_channel = match.group(4)
    if channel == "stable":
        if prerelease_channel is not None:
            raise DockerPublishError(
                f"stable channel requires plain semver release tag, got {release_tag!r}"
            )
    else:
        if prerelease_channel != channel:
            raise DockerPublishError(
                f"{channel} channel requires matching prerelease tag, got {release_tag!r}"
            )


def promotion_tags(
    *, image: str, release_tag: str, channel: str, short_sha: str, alias_eligible: bool
) -> list[PromotionTarget]:
    name = (image or "").strip().lower()
    if IMAGE_RE.match(name) is None:
        raise DockerPublishError(f"image {image!r} is not a registry repository")
    if not SHORT_SHA_RE.match(short_sha or ""):
        raise DockerPublishError("short sha must be twelve lowercase hex characters")
    if channel not in ("stable", "alpha", "beta", "dev"):
        raise DockerPublishError(f"channel {channel!r} is not stable, alpha, beta or dev")
    match = RELEASE_TAG_RE.match(release_tag or "")
    if match is None:
        raise DockerPublishError(f"release tag {release_tag!r} is not a canonical release")
    prerelease_channel = match.group(4)
    if channel == "stable":
        if prerelease_channel is not None:
            raise DockerPublishError(
                f"stable channel requires plain semver release tag, got {release_tag!r}"
            )
    else:
        if prerelease_channel != channel:
            raise DockerPublishError(
                f"{channel} channel requires matching prerelease tag, got {release_tag!r}"
            )
    raw = (release_tag or "").lstrip("v")
    major = int(match.group(1))
    minor = int(match.group(2))
    version = raw
    targets = [
        PromotionTarget(name, version),
        PromotionTarget(name, f"{version}-{short_sha}"),
    ]
    if alias_eligible:
        if channel == "stable":
            targets.extend(
                [
                    PromotionTarget(name, f"{major}.{minor}"),
                    PromotionTarget(name, str(major)),
                    PromotionTarget(name, "latest"),
                ]
            )
        else:
            targets.append(PromotionTarget(name, channel))
    return targets


def write_evidence(
    *,
    component: str,
    image: str,
    digest: str,
    release: str,
    sha: str,
    output_path: str,
) -> BuildEvidence:
    if component not in EXPECTED_COMPONENTS:
        raise DockerPublishError(f"component {component!r} is not in {EXPECTED_COMPONENTS}")
    check = parse_digest(digest, image)
    if not RELEASE_TAG_RE.match(release or ""):
        raise DockerPublishError(f"release {release!r} is not a canonical release tag")
    if not SHA_RE.match(sha or ""):
        raise DockerPublishError(f"sha {sha!r} is not a forty character lowercase hex string")
    evidence = BuildEvidence(
        component=component,
        image=check.image,
        digest=check.digest,
        release=release,
        sha=sha,
    )
    payload = {
        "component": evidence.component,
        "image": evidence.image,
        "digest": evidence.digest,
        "release": evidence.release,
        "sha": evidence.sha,
    }
    try:
        with open(output_path, "w", encoding="utf-8") as handle:
            json.dump(payload, handle, indent=2)
            handle.write("\n")
    except OSError as exc:
        raise DockerPublishError(f"failed to write evidence file {output_path!r}: {exc}") from exc
    return evidence


def load_evidence(path: str) -> BuildEvidence:
    try:
        with open(path, "r", encoding="utf-8") as handle:
            raw = json.load(handle)
    except OSError as exc:
        raise DockerPublishError(f"failed to read evidence file {path!r}: {exc}") from exc
    except json.JSONDecodeError as exc:
        raise DockerPublishError(f"evidence file {path!r} is not valid json") from exc
    if not isinstance(raw, dict):
        raise DockerPublishError(f"evidence file {path!r} must be a json object")
    component = raw.get("component")
    image = raw.get("image")
    digest = raw.get("digest")
    release = raw.get("release")
    sha = raw.get("sha")
    if not component or not image or not digest or not release or not sha:
        raise DockerPublishError(f"evidence file {path!r} is missing required fields")
    if component not in EXPECTED_COMPONENTS:
        raise DockerPublishError(f"component {component!r} in {path!r} is unexpected")
    check = parse_digest(str(digest), str(image))
    if not RELEASE_TAG_RE.match(str(release)):
        raise DockerPublishError(f"release {release!r} in {path!r} is not canonical")
    if not SHA_RE.match(str(sha)):
        raise DockerPublishError(f"sha {sha!r} in {path!r} is not forty lowercase hex characters")
    return BuildEvidence(
        component=str(component),
        image=check.image,
        digest=check.digest,
        release=str(release),
        sha=str(sha),
    )


def validate_evidence_set(
    evidence_items: list[BuildEvidence],
    *,
    expected_image_base: str,
    expected_release: str,
    expected_sha: str,
) -> dict[str, BuildEvidence]:
    if len(evidence_items) != len(EXPECTED_COMPONENTS):
        raise DockerPublishError(
            f"expected exactly {len(EXPECTED_COMPONENTS)} evidence items, got {len(evidence_items)}"
        )
    base = (expected_image_base or "").strip().lower()
    if IMAGE_RE.match(base) is None:
        raise DockerPublishError(f"expected image base {expected_image_base!r} is not a valid registry repository")
    if not RELEASE_TAG_RE.match(expected_release or ""):
        raise DockerPublishError(f"expected release {expected_release!r} is not canonical")
    if not SHA_RE.match(expected_sha or ""):
        raise DockerPublishError(f"expected sha {expected_sha!r} is not forty lowercase hex characters")

    by_component: dict[str, BuildEvidence] = {}
    for item in evidence_items:
        if item.component in by_component:
            raise DockerPublishError(f"duplicate evidence for component {item.component!r}")
        if item.component not in EXPECTED_COMPONENTS:
            raise DockerPublishError(f"unexpected component {item.component!r}")
        by_component[item.component] = item

    for component in EXPECTED_COMPONENTS:
        item = by_component[component]
        expected_image = f"{base}-{component}"
        if item.image != expected_image:
            raise DockerPublishError(
                f"component {component!r} image {item.image!r} does not match expected {expected_image!r}"
            )
        if item.release != expected_release:
            raise DockerPublishError(
                f"component {component!r} release {item.release!r} does not match expected {expected_release!r}"
            )
        if item.sha != expected_sha:
            raise DockerPublishError(
                f"component {component!r} sha {item.sha!r} does not match expected {expected_sha!r}"
            )
    return by_component


def preflight_immutable_pins(
    pins: list[tuple[DigestCheck, PromotionTarget]],
    runner=None,
) -> None:
    for check, target in pins:
        existing = _existing_tag_digest(check.image, target.tag, runner)
        if existing is not None:
            current = normalize_digest(existing)
            if current != check.digest:
                raise DockerPublishError(
                    f"immutable pin {target.tag!r} already exists on {check.image} with digest {current} != {check.digest}"
                )


def plan_promotion(
    by_component: dict[str, BuildEvidence],
    *,
    release_tag: str,
    channel: str,
    short_sha: str,
    alias_eligible: bool,
) -> list[tuple[DigestCheck, PromotionTarget]]:
    checks = {
        comp: DigestCheck(by_component[comp].image, by_component[comp].digest)
        for comp in EXPECTED_COMPONENTS
    }
    tag_targets = {
        comp: promotion_tags(
            image=checks[comp].image,
            release_tag=release_tag,
            channel=channel,
            short_sha=short_sha,
            alias_eligible=alias_eligible,
        )
        for comp in EXPECTED_COMPONENTS
    }
    plan: list[tuple[DigestCheck, PromotionTarget]] = []
    for comp in EXPECTED_COMPONENTS:
        plan.append((checks[comp], tag_targets[comp][0]))
        plan.append((checks[comp], tag_targets[comp][1]))
    if alias_eligible:
        alias_count = len(tag_targets[EXPECTED_COMPONENTS[0]]) - 2
        for idx in range(alias_count):
            for comp in EXPECTED_COMPONENTS:
                plan.append((checks[comp], tag_targets[comp][2 + idx]))
    return plan


def _transient_manifest_blob_unknown(error: DockerPublishError) -> bool:
    detail = str(error)
    # Retry only the specific delayed-blob visibility error from manifest PUT.
    # Authentication, authorization, other network and registry failures remain fatal.
    codes = set(re.findall(r"\b[A-Z][A-Z_]{2,}\b(?=:)", detail))
    return (
        re.search(r"\bMANIFEST_BLOB_UNKNOWN\b", detail) is not None
        and not (codes - {"MANIFEST_BLOB_UNKNOWN"})
        and not any(pattern.search(detail) for pattern in REGISTRY_FAILURE_PATTERNS)
    )


def promote_tag(check: DigestCheck, target: PromotionTarget, runner=None) -> str:
    if not target.tag or "/" in target.tag or " " in target.tag:
        raise DockerPublishError(f"tag {target.tag!r} is not a valid tag name")
    ref = f"{target.name}:{target.tag}"
    initial = _existing_tag_digest(check.image, target.tag, runner)
    if initial is not None:
        if initial != check.digest and _is_immutable_pin(target.tag):
            raise DockerPublishError(
                f"immutable pin {target.tag!r} already points elsewhere on {check.image}"
            )
        if initial == check.digest:
            return ref
    for attempt in range(len(MANIFEST_BLOB_RETRY_DELAYS) + 1):
        try:
            _run_crane(["tag", check.reference, target.tag], runner)
        except DockerPublishError as exc:
            if not _transient_manifest_blob_unknown(exc) or attempt == len(MANIFEST_BLOB_RETRY_DELAYS):
                raise
            time.sleep(MANIFEST_BLOB_RETRY_DELAYS[attempt])
            # Never blindly repeat a tag write. The failed PUT may actually have
            # succeeded, or a concurrent publisher may have changed the target.
            # The exact source remains the already scanned immutable digest.
            verify_digest(check, runner)
            current = _existing_tag_digest(check.image, target.tag, runner)
            if current == check.digest:
                return ref
            if current != initial or (current is not None and _is_immutable_pin(target.tag)):
                raise DockerPublishError(
                    f"tag {target.tag!r} on {check.image} changed during retry"
                ) from exc
            continue
        resolved = _run_crane(["digest", ref], runner)
        if normalize_digest(resolved) != check.digest:
            raise DockerPublishError(
                f"tag {target.tag!r} on {check.image} resolved elsewhere"
            )
        return ref
    raise DockerPublishError("manifest promotion retry exhausted")


def promote_images(
    by_component: dict[str, BuildEvidence],
    *,
    release_tag: str,
    channel: str,
    short_sha: str,
    sha: str | None = None,
    alias_eligible: bool,
    runner=None,
    output_path: str | None = None,
) -> list[str]:
    target_sha = sha or (by_component.get("control-plane").sha if "control-plane" in by_component else None)
    if not target_sha:
        raise DockerPublishError("sha is required for promotion")
    validate_coordinates(
        release_tag=release_tag,
        channel=channel,
        sha=target_sha,
        short_sha=short_sha,
    )
    if len(by_component) != len(EXPECTED_COMPONENTS):
        raise DockerPublishError(
            f"expected exactly {len(EXPECTED_COMPONENTS)} components, got {len(by_component)}"
        )
    for comp in EXPECTED_COMPONENTS:
        if comp not in by_component:
            raise DockerPublishError(f"missing evidence for component {comp!r}")
        if by_component[comp].sha != target_sha:
            raise DockerPublishError(
                f"component {comp!r} sha {by_component[comp].sha!r} does not match expected sha {target_sha!r}"
            )

    plan = plan_promotion(
        by_component,
        release_tag=release_tag,
        channel=channel,
        short_sha=short_sha,
        alias_eligible=alias_eligible,
    )

    seen_tags: set[tuple[str, str]] = set()
    for check, target in plan:
        key = (check.image, target.tag)
        if key in seen_tags:
            raise DockerPublishError(f"duplicate promotion tag {target.tag!r} seen twice for {check.image}")
        seen_tags.add(key)

    immutable_pins = [(check, target) for check, target in plan if _is_immutable_pin(target.tag)]
    preflight_immutable_pins(immutable_pins, runner=runner)

    pushed: list[str] = []
    for check, target in plan:
        ref = f"{target.name}:{target.tag}"
        try:
            promoted_ref = promote_tag(check, target, runner=runner)
            pushed.append(promoted_ref)
        except Exception as exc:
            raise DockerPublishError(
                f"promotion failed on {ref}: {exc}; verified tags before failure: {pushed}"
            ) from exc

    if output_path:
        outputs = {
            "control_plane_reference": by_component["control-plane"].image + "@" + by_component["control-plane"].digest,
            "control_plane_digest": by_component["control-plane"].digest,
            "execution_plane_reference": by_component["execution-plane"].image + "@" + by_component["execution-plane"].digest,
            "execution_plane_digest": by_component["execution-plane"].digest,
            "edge_reference": by_component["edge"].image + "@" + by_component["edge"].digest,
            "edge_digest": by_component["edge"].digest,
            "console_reference": by_component["console"].image + "@" + by_component["console"].digest,
            "console_digest": by_component["console"].digest,
            "release_tag": release_tag,
            "sha": by_component["control-plane"].sha,
            "promoted": ",".join(pushed),
        }
        try:
            with open(output_path, "a", encoding="utf-8") as handle:
                for key, value in outputs.items():
                    handle.write(f"{key}={value}\n")
        except OSError as exc:
            raise DockerPublishError(f"failed to write output file {output_path!r}: {exc}") from exc

    return pushed


def _oci_command(args: argparse.Namespace) -> int:
    print(verify_oci_layout(args.layout, args.digest))
    return 0


def _evidence_paths(values: list) -> list[str]:
    return [path for entry in values for path in (entry if isinstance(entry, list) else [entry])]


def _load_publish_evidence(args: argparse.Namespace) -> dict[str, BuildEvidence]:
    return validate_evidence_set(
        [load_evidence(path) for path in _evidence_paths(args.evidence)],
        expected_image_base=args.expected_image_base,
        expected_release=args.release_tag,
        expected_sha=args.sha,
    )


def _verify_local_set_command(args: argparse.Namespace) -> int:
    layouts = verify_local_set(
        _load_publish_evidence(args), image_base=args.expected_image_base,
        layout_root=args.layout_root, release_tag=args.release_tag, sha=args.sha,
    )
    for _, check in layouts:
        print(check.reference)
    return 0


def _digest_command(args: argparse.Namespace) -> int:
    check = parse_digest(args.digest, args.image)
    verify_digest(check)
    print(check.reference)
    return 0


def _write_evidence_command(args: argparse.Namespace) -> int:
    write_evidence(
        component=args.component,
        image=args.image,
        digest=args.digest,
        release=args.release,
        sha=args.sha,
        output_path=args.output,
    )
    return 0


def _promote_command(args: argparse.Namespace) -> int:
    by_component = _load_publish_evidence(args)
    prepare_local_promotion(
        by_component, image_base=args.expected_image_base, layout_root=args.layout_root,
        release_tag=args.release_tag, channel=args.channel, short_sha=args.short_sha,
        sha=args.sha, alias_eligible=args.alias_eligible,
    )
    pushed = promote_images(
        by_component,
        release_tag=args.release_tag,
        channel=args.channel,
        short_sha=args.short_sha,
        sha=args.sha,
        alias_eligible=args.alias_eligible,
        output_path=args.github_output or None,
    )
    for tag in pushed:
        print(tag)
    return 0


def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(prog="docker-publish.py", description="Docker publish scan gate helper")
    subparsers = parser.add_subparsers(dest="command", required=True)

    oci = subparsers.add_parser("verify-oci", help="Verify exact local single-platform OCI layout")
    oci.add_argument("--layout", required=True)
    oci.add_argument("--digest", required=True)
    oci.set_defaults(handler=_oci_command)

    local = subparsers.add_parser("verify-local-set", help="Verify all four local layouts and exact evidence without registry access")
    local.add_argument("--evidence", nargs="+", action="append", required=True)
    local.add_argument("--expected-image-base", required=True)
    local.add_argument("--layout-root", required=True)
    local.add_argument("--release-tag", required=True)
    local.add_argument("--sha", required=True)
    local.set_defaults(handler=_verify_local_set_command)

    digest = subparsers.add_parser("verify-digest", help="Validate and verify a pushed by digest build")
    digest.add_argument("--image", required=True)
    digest.add_argument("--digest", required=True)
    digest.set_defaults(handler=_digest_command)

    evidence = subparsers.add_parser("write-evidence", help="Write build evidence artifact")
    evidence.add_argument("--component", required=True, choices=list(EXPECTED_COMPONENTS))
    evidence.add_argument("--image", required=True)
    evidence.add_argument("--digest", required=True)
    evidence.add_argument("--release", required=True)
    evidence.add_argument("--sha", required=True)
    evidence.add_argument("--output", required=True)
    evidence.set_defaults(handler=_write_evidence_command)

    promote = subparsers.add_parser("promote", help="Tag approved images without rebuilding")
    promote.add_argument("--evidence", nargs="+", action="append", required=True)
    promote.add_argument("--expected-image-base", required=True)
    promote.add_argument("--layout-root", required=True)
    promote.add_argument("--release-tag", required=True)
    promote.add_argument("--channel", required=True, choices=["stable", "alpha", "beta", "dev"])
    promote.add_argument("--short-sha", required=True)
    promote.add_argument("--sha", required=True)
    promote.add_argument("--alias-eligible", action=argparse.BooleanOptionalAction, default=False)
    promote.add_argument("--github-output", default="")
    promote.set_defaults(handler=_promote_command)

    return parser


def main(argv: list[str] | None = None) -> int:
    args = build_parser().parse_args(argv)
    try:
        return args.handler(args)
    except DockerPublishError as exc:
        print(f"error: {exc}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    sys.exit(main())
