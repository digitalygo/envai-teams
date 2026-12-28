#!/usr/bin/env python3
from __future__ import annotations

import argparse
import hashlib
import importlib.util
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
from collections import Counter
from pathlib import Path

SPEC = importlib.util.spec_from_file_location("docker_publish", Path(__file__).with_name("docker-publish.py"))
publish = importlib.util.module_from_spec(SPEC)
sys.modules[SPEC.name] = publish
SPEC.loader.exec_module(publish)

FINDINGS_EXIT = 23
SCANNER_VERSION = "0.75.0"
SEVERITIES = ("UNKNOWN", "LOW", "MEDIUM", "HIGH", "CRITICAL")
LAYER_TYPES = frozenset({
    "application/vnd.oci.image.layer.v1.tar",
    "application/vnd.oci.image.layer.v1.tar+gzip",
    "application/vnd.oci.image.layer.v1.tar+zstd",
    "application/vnd.docker.image.rootfs.diff.tar",
    "application/vnd.docker.image.rootfs.diff.tar.gzip",
})
RULE_ID = re.compile(r"[a-z0-9][a-z0-9_-]{0,80}\Z")


class ScanError(Exception):
    pass


class SecretFindings(ScanError):
    pass


def store_json_blobs(blobs: Path, payload: dict, media_type: str) -> dict:
    data = json.dumps(payload, separators=(",", ":"), sort_keys=True).encode()
    digest = hashlib.sha256(data).hexdigest()
    (blobs / digest).write_bytes(data)
    return {"mediaType": media_type, "digest": "sha256:" + digest, "size": len(data)}


def layer_descriptors(manifest: dict, config: dict) -> list[tuple[dict, str]]:
    rootfs = config.get("rootfs")
    diff_ids = rootfs.get("diff_ids") if isinstance(rootfs, dict) and rootfs.get("type") == "layers" else None
    layers = manifest["layers"]
    if not isinstance(diff_ids, list) or len(diff_ids) != len(layers):
        raise ScanError("OCI config does not identify every image layer")
    for layer in layers:
        if layer.get("mediaType") not in LAYER_TYPES or layer.get("urls"):
            raise ScanError("OCI image contains an unsupported or external layer")
    try:
        return [(layer, publish.normalize_digest(diff_id)) for layer, diff_id in zip(layers, diff_ids)]
    except publish.DockerPublishError:
        raise ScanError("OCI config contains invalid layer identities") from None


def layer_view(source: Path, target: Path, layer: dict, diff_id: str) -> tuple[str, str]:
    blobs = target / "blobs" / "sha256"
    blobs.mkdir(parents=True)
    (target / "oci-layout").write_text('{"imageLayoutVersion":"1.0.0"}')
    digest = publish.normalize_digest(layer["digest"])
    name = digest.split(":")[1]
    os.link(source / "blobs" / "sha256" / name, blobs / name)
    cfg = store_json_blobs(blobs, {
        "os": "linux",
        "architecture": "amd64",
        "config": {},
        "rootfs": {"type": "layers", "diff_ids": [diff_id]},
        "history": [{"created_by": "scan exact layer"}],
    }, "application/vnd.oci.image.config.v1+json")
    descriptor = store_json_blobs(blobs, {
        "schemaVersion": 2,
        "mediaType": "application/vnd.oci.image.manifest.v1+json",
        "config": cfg,
        "layers": [layer],
    }, "application/vnd.oci.image.manifest.v1+json")
    (target / "index.json").write_text(json.dumps({"schemaVersion": 2, "manifests": [descriptor]}))
    publish.verify_oci_layout(str(target), descriptor["digest"])
    return digest, descriptor["digest"]


def read_findings(report: Path, layout: Path, manifest: dict, config: dict) -> Counter:
    try:
        raw = json.loads(report.read_bytes())
    except (OSError, ValueError):
        raise ScanError("missing or malformed scanner report") from None
    if not isinstance(raw, dict) or raw.get("SchemaVersion") != 2:
        raise ScanError("unsupported scanner report schema")
    if raw.get("ArtifactType") != "container_image" or raw.get("ArtifactName") != str(layout):
        raise ScanError("scanner report target does not match the OCI input")
    metadata = raw.get("Metadata")
    if not isinstance(metadata, dict) or metadata.get("ImageID") != manifest["config"]["digest"]:
        raise ScanError("scanner report config identity does not match the OCI input")
    expected = layer_descriptors(manifest, config)
    diff_ids = [diff_id for _, diff_id in expected]
    reported_layers = metadata.get("Layers")
    if metadata.get("DiffIDs") != diff_ids or not isinstance(reported_layers, list):
        raise ScanError("scanner report does not cover the expected layer identities")
    identities = [(item.get("Digest"), item.get("DiffID")) for item in reported_layers if isinstance(item, dict)]
    if len(reported_layers) != len(expected) or identities != [(layer["digest"], diff_id) for layer, diff_id in expected]:
        raise ScanError("scanner report does not identify every expected layer")
    results = raw.get("Results", [])
    if not isinstance(results, list):
        raise ScanError("malformed scanner results")
    counts = Counter()
    for result in results:
        if not isinstance(result, dict):
            raise ScanError("malformed scanner result")
        findings = result.get("Secrets", [])
        if not isinstance(findings, list):
            raise ScanError("malformed secret findings")
        for finding in findings:
            if not isinstance(finding, dict):
                raise ScanError("malformed secret finding")
            severity = finding.get("Severity")
            rule = finding.get("RuleID")
            if severity not in SEVERITIES or not isinstance(rule, str) or not RULE_ID.fullmatch(rule):
                raise ScanError("unrecognized secret finding metadata")
            counts[(severity, rule)] += 1
    return counts


def scanner_environment(scratch: Path) -> dict:
    return {"PATH": os.environ.get("PATH", os.defpath), "HOME": str(scratch),
            "TMPDIR": str(scratch), "LANG": "C.UTF-8"}


def scan_view(scanner: str, layout: Path, digest: str, scratch: Path, *, config_scan: bool, runner=subprocess.run) -> Counter:
    manifest, config = publish.read_verified_oci(str(layout), digest)
    scratch.mkdir(mode=0o700)
    report = scratch / "report.json"
    cmd = [
        scanner, "--config", "", "image", "--input", str(layout),
        "--cache-dir", str(scratch / "cache"), "--scanners", "secret",
        "--ignorefile", "", "--secret-config", "", "--offline-scan",
        "--skip-version-check", "--severity", ",".join(SEVERITIES),
        "--exit-code", str(FINDINGS_EXIT), "--format", "json", "--output", str(report),
    ]
    if config_scan:
        cmd.extend(["--image-config-scanners", "secret"])
    try:
        result = runner(cmd, cwd=scratch, env=scanner_environment(scratch),
                        stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
                        check=False, timeout=600)
        if result.returncode not in (0, FINDINGS_EXIT):
            raise ScanError(f"scanner could not complete (exit {result.returncode})")
        counts = read_findings(report, layout, manifest, config)
        if bool(counts) != (result.returncode == FINDINGS_EXIT):
            raise ScanError("scanner report and exit status disagree")
        return counts
    except (OSError, subprocess.TimeoutExpired):
        raise ScanError("scanner failed to start or timed out") from None
    finally:
        shutil.rmtree(scratch)


def scan_exact_image(layout: Path, digest: str, component: str, scanner: str, scratch_root: Path, *, runner=subprocess.run) -> None:
    if component not in publish.EXPECTED_COMPONENTS:
        raise ScanError("invalid release component")
    try:
        canonical = publish.normalize_digest(digest)
        manifest, config = publish.read_verified_oci(str(layout), canonical)
    except publish.DockerPublishError:
        raise ScanError("invalid original OCI image identity") from None
    layers = layer_descriptors(manifest, config)
    label = f"{component} linux/amd64 {canonical}"
    with tempfile.TemporaryDirectory(prefix="secret-scan-", dir=scratch_root) as tmp:
        root = Path(tmp)
        findings = Counter()
        try:
            findings.update(scan_view(scanner, layout, canonical, root / "original", config_scan=True, runner=runner))
            for index, (layer, diff_id) in enumerate(layers):
                view = root / "layer-view"
                try:
                    layer_digest, view_digest = layer_view(layout, view, layer, diff_id)
                    findings.update(scan_view(scanner, view, view_digest, root / "layer-scan", config_scan=False, runner=runner))
                    print(f"Verified scan coverage: {label} layer {index + 1}/{len(layers)} {layer_digest}")
                finally:
                    if view.exists():
                        shutil.rmtree(view)
        except (OSError, publish.DockerPublishError):
            raise ScanError(f"{label}: cannot verify or prepare exact layer scan") from None
        except ScanError as exc:
            raise ScanError(f"{label}: {exc}") from None
        try:
            publish.verify_oci_layout(str(layout), canonical)
        except publish.DockerPublishError:
            raise ScanError(f"{label}: original OCI changed during scan") from None
        if findings:
            summary = ", ".join(f"{severity}/{rule}={count}" for (severity, rule), count in sorted(findings.items()))
            raise SecretFindings(f"{label}: secret findings ({summary}); image withheld")
    print(f"Clean exact OCI config and {len(layers)} referenced layers: {label}")


def main(argv=None) -> int:
    parser = argparse.ArgumentParser(description="Scan exact OCI image content before registry publication")
    parser.add_argument("--layout", type=Path, required=True)
    parser.add_argument("--digest", required=True)
    parser.add_argument("--component", choices=publish.EXPECTED_COMPONENTS, required=True)
    parser.add_argument("--scratch", type=Path, required=True)
    args = parser.parse_args(argv)
    scanner = shutil.which("trivy")
    if not scanner:
        print("::error::Pinned Trivy scanner is unavailable", file=sys.stderr)
        return 2
    try:
        version = subprocess.run([scanner, "--version"], capture_output=True, text=True, check=True, timeout=30)
        if f"Version: {SCANNER_VERSION}" not in version.stdout.splitlines():
            raise ScanError("unexpected Trivy version")
        scan_exact_image(args.layout.absolute(), args.digest, args.component, scanner, args.scratch.absolute())
    except SecretFindings as exc:
        print(f"::error::{exc}", file=sys.stderr)
        return 1
    except (ScanError, OSError, subprocess.SubprocessError) as exc:
        detail = str(exc) if isinstance(exc, ScanError) else "scanner or local staging operation failed"
        print(f"::error::Secret scan operational failure: {detail}", file=sys.stderr)
        return 2
    return 0


if __name__ == "__main__":
    sys.exit(main())
