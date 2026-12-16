import argparse
import json
import os
import re
import subprocess
from pathlib import Path
from urllib.error import URLError
from urllib.request import Request, urlopen

COMPONENTS = ("control-plane", "execution-plane", "edge", "console")
IMAGE_BASE = "ghcr.io/digitalygo/envai-teams-dev"


def crane(*args: str) -> str:
    command = subprocess.run(["crane", *args], capture_output=True, text=True, timeout=90)
    if command.returncode:
        raise RuntimeError(command.stderr.strip())
    return command.stdout.strip()


def reference(component: str, sha: str, digest: str) -> str:
    if component not in COMPONENTS or not re.fullmatch(r"[a-f0-9]{40}", sha):
        raise ValueError("invalid Dev component or source SHA")
    if not isinstance(digest, str) or not re.fullmatch(r"sha256:[a-f0-9]{64}", digest):
        raise ValueError("invalid candidate digest")
    return f"{IMAGE_BASE}-{component}@{digest}"


def verify(component: str, sha: str, digest: str) -> str:
    subject = reference(component, sha, digest)
    if crane("digest", subject) != digest:
        raise ValueError(f"{component}: digest mismatch")
    config = json.loads(crane("config", "--platform=linux/amd64", subject))
    revision = config["config"]["Labels"]["org.opencontainers.image.revision"]
    if (config["os"], config["architecture"], revision) != ("linux", "amd64", sha):
        raise ValueError(f"{component}: platform or source revision mismatch")
    return subject


def current_tag(target: str) -> str | None:
    try:
        return crane("digest", target)
    except RuntimeError as err:
        if re.search(r"\b(?:MANIFEST_UNKNOWN|NAME_UNKNOWN)\b", str(err)):
            return None
        raise


def promote(sha: str, evidence: Path) -> dict:
    expected_files = {f"evidence-{component}.json" for component in COMPONENTS}
    if {p.name for p in evidence.iterdir()} != expected_files:
        raise ValueError("expected exactly one evidence file for each of the four Dev components")
    images = {}
    pending = []
    tag = f"dev-{sha}"
    for component in COMPONENTS:
        record = json.loads((evidence / f"evidence-{component}.json").read_text())
        digest = record["digest"]
        if record != {"component": component, "sha": sha, "digest": digest}:
            raise ValueError(f"{component}: evidence does not bind component and revision")
        subject = verify(component, sha, digest)
        target = f"{IMAGE_BASE}-{component}:{tag}"
        existing = current_tag(target)
        if existing is not None and existing != digest:
            raise ValueError(f"{component}: existing immutable Dev tag points to a different digest")
        if existing is None:
            pending.append((component, subject, target, digest))
        images[component] = {"reference": subject, "tagged_reference": target, "digest": digest}
    for component, subject, target, digest in pending:
        existing = current_tag(target)
        if existing is None:
            crane("tag", subject, tag)
        elif existing != digest:
            raise ValueError(f"{component}: Dev tag changed during promotion")
    for component, record in images.items():
        if current_tag(record["tagged_reference"]) != record["digest"]:
            raise ValueError(f"{component}: cannot verify published Dev tag")
    return {"sha": sha, "tag": tag, "images": images}



def check_head(sha: str) -> None:
    if not re.fullmatch(r"[a-f0-9]{40}", sha):
        raise ValueError("invalid expected Dev revision")
    if os.environ.get("GITHUB_REPOSITORY") != "digitalygo/envai-teams":
        raise ValueError("Dev candidates are only published by digitalygo/envai-teams")
    request = Request(
        "https://api.github.com/repos/digitalygo/envai-teams/git/ref/heads/dev",
        headers={"Accept": "application/vnd.github+json",
                 "Authorization": "Bearer " + os.environ["GH_TOKEN"]},
    )
    try:
        with urlopen(request, timeout=15) as response:
            current = json.load(response)["object"]["sha"]
    except (URLError, ValueError, KeyError) as err:
        raise RuntimeError("could not verify the current Dev revision through GitHub") from err
    if current != sha:
        raise ValueError("Dev revision changed before this candidate could be published")

def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("command", choices=("check-head", "verify", "record", "promote"))
    parser.add_argument("--component", choices=COMPONENTS)
    parser.add_argument("--sha", required=True)
    parser.add_argument("--digest")
    parser.add_argument("--evidence", type=Path)
    parser.add_argument("--output", type=Path)
    parser.add_argument("--github-output", type=Path)
    args = parser.parse_args()
    try:
        if args.command == "check-head":
            check_head(args.sha)
            return 0
        if args.command == "promote":
            if args.evidence is None or args.output is None:
                raise ValueError("promotion requires evidence and output")
            result = promote(args.sha, args.evidence)
        else:
            if args.component is None or args.digest is None:
                raise ValueError("verification and evidence require component and digest")
            subject = reference(args.component, args.sha, args.digest)
            if args.command == "verify":
                if args.github_output is None:
                    raise ValueError("verification requires GitHub output")
                subject = verify(args.component, args.sha, args.digest)
                with args.github_output.open("a", encoding="utf-8") as output:
                    output.write(f"reference={subject}\n")
                return 0
            result = {"component": args.component, "sha": args.sha, "digest": args.digest}
        if args.output is None:
            raise ValueError("expected output path")
        args.output.write_text(json.dumps(result, indent=2) + "\n", encoding="utf-8")
    except (ValueError, KeyError, TypeError, RuntimeError, OSError, subprocess.SubprocessError) as err:
        parser.exit(1, f"Dev candidate validation/publish failed: {err}\n")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
