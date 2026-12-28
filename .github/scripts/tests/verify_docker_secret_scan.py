import gzip
import hashlib
import importlib.util
import io
import json
import os
import subprocess
import sys
import tarfile
import tempfile
from pathlib import Path

SCRIPT = Path(__file__).resolve().parents[1] / "docker-secret-scan.py"
SPEC = importlib.util.spec_from_file_location("secret_scan", SCRIPT)
scan = importlib.util.module_from_spec(SPEC)
sys.modules[SPEC.name] = scan
SPEC.loader.exec_module(scan)

SYNTHETIC = b"gh" + b"p_" + b"ABCDEF0123456789ABCDEF0123456789ABCDE"
CONTEXT = b"never-print-context-sentinel"
RELEASE = "v1.2.3"
SHA = "ab" * 20
BASE_IMAGE = "ghcr.io/example/envai-teams"


def layer_bytes(files):
    stream = io.BytesIO()
    with tarfile.open(fileobj=stream, mode="w") as archive:
        for name, payload in files:
            entry = tarfile.TarInfo(name)
            entry.size = len(payload)
            entry.mode = 0o644
            archive.addfile(entry, io.BytesIO(payload))
    return stream.getvalue()


def create_oci(layout, *, add_secret=False, deleted=False, config_secret=False):
    blobs = layout / "blobs" / "sha256"
    blobs.mkdir(parents=True)
    (layout / "oci-layout").write_text(json.dumps({"imageLayoutVersion": "1.0.0"}))
    payload = (b"GITHUB_TOKEN=" + SYNTHETIC + b"\n" + CONTEXT + b"\n") if add_secret else b"APP=clean\n"
    first = layer_bytes([("app/config.env", payload)])
    second = layer_bytes([("app/.wh.config.env", b"")] if deleted else [("app/another.txt", b"ordinary file\n")])
    layers = []
    for raw in [first, second]:
        data = gzip.compress(raw, mtime=0)
        digest = hashlib.sha256(data).hexdigest()
        (blobs / digest).write_bytes(data)
        layers.append({"mediaType": "application/vnd.oci.image.layer.v1.tar+gzip", "digest": "sha256:" + digest, "size": len(data)})
    env = ["PATH=/usr/bin"] + (["GITHUB_TOKEN=" + SYNTHETIC.decode()] if config_secret else [])
    config = scan.store_json_blobs(blobs, {"architecture": "amd64", "os": "linux",
        "config": {"Env": env}, "rootfs": {"type": "layers", "diff_ids": [
            "sha256:" + hashlib.sha256(raw).hexdigest() for raw in [first, second]]},
        "history": [{"created_by": "ADD file:base in /"},
                    {"created_by": "CMD [\"sh\"]", "empty_layer": True},
                    {"created_by": "RUN application layer"}]},
        "application/vnd.oci.image.config.v1+json")
    manifest = scan.store_json_blobs(blobs, {"schemaVersion": 2, "mediaType": "application/vnd.oci.image.manifest.v1+json",
        "config": config, "layers": layers}, "application/vnd.oci.image.manifest.v1+json")
    (layout / "index.json").write_text(json.dumps({"schemaVersion": 2, "manifests": [manifest]}))
    return manifest["digest"]


def run_scan(root, layout, digest, component):
    cmd = [sys.executable, str(SCRIPT), "--layout", str(layout), "--digest", digest,
           "--component", component, "--scratch", str(root)]
    return subprocess.run(cmd, capture_output=True, check=False)


def assert_failure(result):
    assert result.returncode == 1, (result.returncode, result.stdout, result.stderr)
    assert b"secret findings" in result.stderr and b"image withheld" in result.stderr
    assert SYNTHETIC not in result.stderr + result.stdout and CONTEXT not in result.stderr + result.stdout


def main():
    with tempfile.TemporaryDirectory(prefix="envai-layer-coverage-") as directory:
        root = Path(directory)
        clean = {}
        for component in scan.publish.EXPECTED_COMPONENTS:
            layout = root / component
            digest = create_oci(layout)
            r = run_scan(root, layout, digest, component)
            assert r.returncode == 0, (r.returncode, r.stdout, r.stderr)
            assert b"2 referenced layers" in r.stdout
            clean[component] = scan.publish.BuildEvidence(component, BASE_IMAGE + "-" + component, digest, RELEASE, SHA)
        print("PASS four clean exact OCI image/config and layer scans")
        for name, flags in [("base", {"add_secret": True}), ("deleted", {"add_secret": True, "deleted": True}),
                            ("config", {"config_secret": True})]:
            layout = root / name
            digest = create_oci(layout, **flags)
            if name in {"base", "deleted"}:
                original = scan.scan_view(os.environ["TRIVY"] if "TRIVY" in os.environ else "trivy", layout, digest,
                                          root / "original-only", config_scan=True)
                assert not original, "fixture should demonstrate Trivy base-layer skip"
            result = run_scan(root, layout, digest, "console")
            assert_failure(result)
            assert scan.publish.verify_oci_layout(str(layout), digest) == digest
            print(f"PASS {name} secret blocked without raw matched/context text; original digest unchanged")
        bad = root / "last-bad"
        digest = create_oci(bad, add_secret=True, deleted=True)
        assert_failure(run_scan(root, bad, digest, "console"))
        clean.pop("console")
        calls = []
        def registry(*args, **kwargs):
            calls.append(args)
            raise AssertionError("registry contacted after scan failure")
        try:
            scan.publish.prepare_local_promotion(clean, image_base=BASE_IMAGE, layout_root=str(root),
                release_tag=RELEASE, channel="stable", short_sha=SHA[:12], sha=SHA, alias_eligible=True, runner=registry)
        except scan.publish.DockerPublishError:
            pass
        else:
            raise AssertionError("missing fourth clean evidence accepted")
        assert not calls
        print("PASS last of four secret failure prevents every registry operation")


if __name__ == "__main__":
    main()
