#!/usr/bin/env python3
from __future__ import annotations

import argparse
import json
import re
import subprocess
import sys
from dataclasses import dataclass


DIGEST_RE = re.compile(r"^sha256:[0-9a-f]{64}\Z")
IMAGE_RE = re.compile(r"^[a-z0-9]+(?:[._-][a-z0-9]+)*(?::[0-9]+)?/[a-z0-9]+(?:[._/-][a-z0-9]+)*$")
PLATFORM = "linux/amd64"
IMMUTABLE_PIN_RE = re.compile(
    r"^(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)(?:-(?:alpha|beta)\.[1-9][0-9]*)?-[0-9a-f]{12}\Z"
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


def normalize_digest(value: str) -> str:
    text = (value or "").strip()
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
    if parsed.get("mediaType") not in (
        "application/vnd.docker.distribution.manifest.v2+json",
        "application/vnd.oci.image.manifest.v1+json",
    ):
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


def promotion_tags(
    *, image: str, release_tag: str, channel: str, short_sha: str, alias_eligible: bool
) -> list[PromotionTarget]:
    name = (image or "").strip().lower()
    if IMAGE_RE.match(name) is None:
        raise DockerPublishError(f"image {image!r} is not a registry repository")
    raw = (release_tag or "").lstrip("v")
    stable = re.fullmatch(r"(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)", raw)
    prerelease = re.fullmatch(r"(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)-(alpha|beta)\.([1-9][0-9]*)", raw)
    if stable is None and prerelease is None:
        raise DockerPublishError(f"release tag {release_tag!r} is not a canonical release")
    match = stable or prerelease
    assert match is not None
    major, minor = int(match.group(1)), int(match.group(2))
    version = raw
    sha = (short_sha or "").strip().lower()
    if not re.fullmatch(r"[0-9a-f]{12}", sha):
        raise DockerPublishError("short sha must be twelve lowercase hex characters")
    targets = [
        PromotionTarget(name, version),
        PromotionTarget(name, f"{version}-{sha}"),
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
        elif channel in ("alpha", "beta"):
            targets.append(PromotionTarget(name, channel))
        else:
            raise DockerPublishError(f"channel {channel!r} is not stable, alpha or beta")
    return targets


def _is_immutable_pin(tag: str) -> bool:
    return IMMUTABLE_PIN_RE.match(tag or "") is not None


def _existing_tag_digest(image: str, tag: str, runner=None) -> str | None:
    cmd = runner or subprocess.run
    try:
        result = cmd(["crane", "digest", f"{image}:{tag}"], capture_output=True, text=True, check=False)
    except OSError as exc:
        raise DockerPublishError(f"crane execution failed: {exc}") from exc
    if result.returncode != 0:
        return None
    return (result.stdout or "").strip()


def verify_promotion(
    *, check: DigestCheck, tags: list[PromotionTarget], runner=None, output_path: str | None = None
) -> list[str]:
    if not tags:
        raise DockerPublishError("no promotion tags provided")
    seen: set[str] = set()
    pushed: list[str] = []
    for target in tags:
        if not target.tag or "/" in target.tag or " " in target.tag:
            raise DockerPublishError(f"tag {target.tag!r} is not a valid tag name")
        if target.tag in seen:
            raise DockerPublishError(f"duplicate promotion tag {target.tag!r} seen twice")
        seen.add(target.tag)
        existing = _existing_tag_digest(check.image, target.tag, runner)
        if existing:
            current = normalize_digest(existing)
            if current != check.digest and _is_immutable_pin(target.tag):
                raise DockerPublishError(f"immutable pin {target.tag!r} already points elsewhere")
            if current == check.digest:
                pushed.append(f"{check.image}:{target.tag}")
                continue
        _run_crane(["tag", check.reference, target.tag], runner)
        resolved = _run_crane(["digest", f"{check.image}:{target.tag}"], runner)
        if normalize_digest(resolved) != check.digest:
            raise DockerPublishError(f"tag {target.tag!r} resolved elsewhere")
        pushed.append(f"{check.image}:{target.tag}")
    if output_path:
        with open(output_path, "a", encoding="utf-8") as handle:
            handle.write("promoted=" + ",".join(pushed) + "\n")
    return pushed


def _digest_command(args: argparse.Namespace) -> int:
    check = parse_digest(args.digest, args.image)
    verify_digest(check)
    print(check.reference)
    return 0


def _promote_command(args: argparse.Namespace) -> int:
    check = parse_digest(args.digest, args.image)
    targets = promotion_tags(
        image=check.image,
        release_tag=args.release_tag,
        channel=args.channel,
        short_sha=args.short_sha,
        alias_eligible=args.alias_eligible,
    )
    verify_promotion(check=check, tags=targets, output_path=args.github_output or None)
    for target in targets:
        print(f"{target.name}:{target.tag}")
    return 0


def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(prog="docker-publish.py", description="Docker publish scan-gate helper")
    subparsers = parser.add_subparsers(dest="command", required=True)
    digest = subparsers.add_parser("verify-digest", help="Validate and verify a pushed-by-digest build")
    digest.add_argument("--image", required=True)
    digest.add_argument("--digest", required=True)
    digest.set_defaults(handler=_digest_command)
    promote = subparsers.add_parser("promote", help="Tag an approved digest without rebuilding")
    promote.add_argument("--image", required=True)
    promote.add_argument("--digest", required=True)
    promote.add_argument("--release-tag", required=True)
    promote.add_argument("--channel", required=True, choices=["stable", "alpha", "beta"])
    promote.add_argument("--short-sha", required=True)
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
