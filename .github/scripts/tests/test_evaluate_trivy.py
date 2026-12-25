"""Defensive policy regressions using synthetic scanner reports; no network."""

import contextlib
import copy
import io
import json
import subprocess
import sys
import tempfile
import unittest
from datetime import date
from pathlib import Path

SCRIPT = Path(__file__).resolve().parents[1] / "evaluate_trivy.py"
sys.path.insert(0, str(SCRIPT.parent))

import evaluate_trivy
from evaluate_trivy import InputError, evaluate


ARTIFACT = "edge/linux-amd64"
SUBJECT = "ghcr.io/example/image@sha256:" + "1" * 64
OTHER_SUBJECT = "ghcr.io/example/image@sha256:" + "2" * 64
ID = "CVE-2099-12345"
TODAY = date(2099, 1, 1)


def report(severity="HIGH", fix="", subject=SUBJECT):
    return {"SchemaVersion": 2, "ArtifactName": subject, "ArtifactType": "container_image", "Results": [
        {"Target": "image-package-inventory", "Type": "alpine", "Vulnerabilities": [
            {"VulnerabilityID": ID, "PkgName": "example-pkg", "InstalledVersion": "1.0",
             "Severity": severity, "FixedVersion": fix}
        ]}
    ]}


def exception(status="risk_accepted"):
    result = {"id": ID, "artifact": ARTIFACT, "subject": SUBJECT, "target": "image-package-inventory",
              "package_type": "alpine", "package": "example-pkg", "installed_version": "1.0",
              "status": status, "reason": "Reviewed", "evidence": "synthetic evidence",
              "owner": "Maintainer", "expires": "2099-02-01", "severity": "HIGH", "fixed_version": ""}
    if status != "not_affected":
        result["approval"] = "Approved test fixture"
    return result


def registry(*entries):
    return {"version": 1, "exceptions": list(entries)}


class PolicyTests(unittest.TestCase):
    def finding(self, *, scan=None, entries=None, artifact=ARTIFACT, subject=SUBJECT):
        return evaluate(scan if scan is not None else report(), entries if entries is not None else registry(),
                        artifact, subject, subject, TODAY)[0]

    def test_unfixed_new_high_is_actionable(self):
        item = self.finding()
        self.assertTrue(item["attention"])
        self.assertEqual(item["disposition"], "unreviewed")

    def test_lower_severities_stay_visible(self):
        for level in ("LOW", "MEDIUM", "UNKNOWN"):
            with self.subTest(level=level):
                item = self.finding(scan=report(level))
                self.assertEqual(item["severity"], level)
                self.assertFalse(item["attention"])

    def test_precisely_matched_review_does_not_repeat_alert(self):
        for state in ("risk_accepted", "not_affected", "mitigated"):
            with self.subTest(state=state):
                item = self.finding(entries=registry(exception(state)))
                self.assertFalse(item["attention"])
                self.assertEqual(item["disposition"], state)

    def test_fix_publication_and_severity_upgrade_reopen(self):
        item = self.finding(scan=report(fix="1.1"), entries=registry(exception()))
        self.assertTrue(item["attention"])
        self.assertEqual(item["disposition"], "fixed_version_changed")
        item = self.finding(scan=report(severity="CRITICAL"), entries=registry(exception()))
        self.assertTrue(item["attention"])
        self.assertEqual(item["disposition"], "severity_changed")

    def test_reordered_fix_values_do_not_reopen(self):
        entry = exception()
        entry["fixed_version"] = "1.1, 2.1"
        item = self.finding(scan=report(fix="2.1, 1.1"), entries=registry(entry))
        self.assertFalse(item["attention"])

    def test_expiry_is_exclusive(self):
        entry = exception()
        entry["expires"] = TODAY.isoformat()
        item = self.finding(entries=registry(entry))
        self.assertTrue(item["attention"])
        self.assertEqual(item["disposition"], "exception_expired")

    def test_context_mismatch_never_reuses_exception(self):
        entry = exception()
        for field in ("artifact", "subject", "target", "package_type", "package", "installed_version"):
            with self.subTest(field=field):
                other_entry = copy.deepcopy(entry)
                other_entry[field] += "-other"
                item = self.finding(entries=registry(other_entry))
                self.assertTrue(item["attention"])
                self.assertEqual(item["disposition"], "unreviewed")
        item = self.finding(scan=report(subject=OTHER_SUBJECT), subject=OTHER_SUBJECT, entries=registry(entry))
        self.assertTrue(item["attention"])

    def test_bad_exception_fails_closed(self):
        missing_approval = exception()
        del missing_approval["approval"]
        for invalid in (registry(exception(), exception()), registry(missing_approval),
                        registry(dict(exception(), expires="9999-1-01")),
                        registry(dict(exception(), status="unknown")), {"version": True, "exceptions": []}):
            with self.subTest(invalid=invalid):
                with self.assertRaises(InputError):
                    self.finding(entries=invalid)

    def test_wrong_report_input_is_operational_failure(self):
        for invalid in ({}, report(subject=OTHER_SUBJECT),
                        dict(report(), Results=None), dict(report(), Results=[{"Vulnerabilities": [{}]}]),
                        dict(report(), Results=[{"ExperimentalModifiedFindings": [{}]}])):
            with self.subTest(invalid=invalid):
                with self.assertRaises(InputError):
                    self.finding(scan=invalid)

    def test_trivy_clean_report_can_omit_empty_results(self):
        clean = report()
        del clean["Results"]
        self.assertEqual(evaluate(clean, registry(), ARTIFACT, SUBJECT, SUBJECT, TODAY), [])

    def test_in_process_cli_result_output_and_protected_paths(self):
        with tempfile.TemporaryDirectory() as dirname:
            path = Path(dirname)
            scan, entries = path / "raw.json", path / "registry.json"
            output, result_output = path / "result.json", path / "evaluation.json"
            scan.write_text(json.dumps(report()), encoding="utf-8")
            entries.write_text(json.dumps(registry()), encoding="utf-8")
            base = [
                str(SCRIPT), "--artifact", ARTIFACT, "--subject", SUBJECT,
                "--report", str(scan), "--register", str(entries),
                "--output", str(output),
            ]
            old_argv = sys.argv
            try:
                sys.argv = base + ["--result-output", str(result_output)]
                with contextlib.redirect_stdout(io.StringIO()), contextlib.redirect_stderr(io.StringIO()) as err:
                    self.assertEqual(evaluate_trivy.main(), 1)
                self.assertEqual(json.loads(result_output.read_text())["result"], "actionable")
                sys.argv = base + ["--result-output", str(output)]
                with contextlib.redirect_stdout(io.StringIO()), contextlib.redirect_stderr(io.StringIO()) as err:
                    self.assertEqual(evaluate_trivy.main(), 2)
                self.assertIn("result output", err.getvalue())
            finally:
                sys.argv = old_argv

    def test_cli_result_output_marks_completed_evaluations_only(self):
        program = SCRIPT
        with tempfile.TemporaryDirectory() as dirname:
            path = Path(dirname)
            scan, entries = path / "raw.json", path / "registry.json"
            output, result_output = path / "result.json", path / "evaluation.json"
            command = [
                sys.executable, str(program), "--artifact", ARTIFACT, "--subject", SUBJECT,
                "--report", str(scan), "--register", str(entries), "--output", str(output),
                "--result-output", str(result_output),
            ]
            entries.write_text(json.dumps(registry()), encoding="utf-8")
            for blob, code, expected in (
                (report(), 1, ("actionable", 1, 1)),
                (report("MEDIUM"), 0, ("clean", 0, 1)),
                ({}, 2, None),
            ):
                with self.subTest(code=code):
                    output.unlink(missing_ok=True)
                    result_output.unlink(missing_ok=True)
                    scan.write_text(json.dumps(blob), encoding="utf-8")
                    run = subprocess.run(command, capture_output=True, text=True, check=False)
                    self.assertEqual(run.returncode, code, run.stderr)
                    if expected is None:
                        self.assertFalse(result_output.exists())
                    else:
                        data = json.loads(result_output.read_text(encoding="utf-8"))
                        self.assertEqual(data["schema_version"], 1)
                        self.assertEqual(
                            (data["result"], data["actionable_count"], data["finding_count"]),
                            expected,
                        )
            scan.write_text(json.dumps(report()), encoding="utf-8")
            same = subprocess.run(
                command[:-1] + [str(output)], capture_output=True, text=True, check=False
            )
            self.assertEqual(same.returncode, 2)
            self.assertIn("result output", same.stderr)

    def test_cli_exit_codes_and_report_outputs(self):
        program = SCRIPT
        with tempfile.TemporaryDirectory() as dirname:
            path = Path(dirname)
            scan, entries, output = (path / filename for filename in ("raw.json", "registry.json", "result.json"))
            command = [sys.executable, str(program), "--artifact", ARTIFACT, "--subject", SUBJECT,
                       "--report", str(scan), "--register", str(entries), "--output", str(output)]
            entries.write_text(json.dumps(registry()), encoding="utf-8")
            for blob, code in ((report(), 1), (report("MEDIUM"), 0), ({}, 2)):
                with self.subTest(code=code):
                    output.unlink(missing_ok=True)
                    scan.write_text(json.dumps(blob), encoding="utf-8")
                    run = subprocess.run(command, capture_output=True, text=True, check=False)
                    self.assertEqual(run.returncode, code, run.stderr)
                    if code == 2:
                        self.assertIn("operational failure", run.stderr)
                        self.assertFalse(output.exists())
                    else:
                        self.assertEqual(json.loads(output.read_text())[0]["id"], ID)
            scan.write_text('{"SchemaVersion": 2, "SchemaVersion": 2}', encoding="utf-8")
            run = subprocess.run(command, capture_output=True, text=True, check=False)
            self.assertEqual(run.returncode, 2)
            self.assertIn("duplicate JSON key", run.stderr)
            scan.write_text(json.dumps(report(subject="release-sbom.json")), encoding="utf-8")
            run = subprocess.run(command + ["--scan-name", "release-sbom.json"],
                                 capture_output=True, text=True, check=False)
            self.assertEqual(run.returncode, 1)


INVENTORY_DIGEST = "sha256:" + "a1" * 32
OTHER_INVENTORY_DIGEST = "sha256:" + "b2" * 32
COMPONENTS = ("control-plane", "execution-plane", "edge", "console")
DISTRO = {
    "control-plane": ("debian", "13.2"),
    "execution-plane": ("alpine", "3.24.1"),
    "edge": ("alpine", "3.24.1"),
    "console": ("alpine", "3.24.1"),
}
GO_MAIN_MODULES = {
    "execution-plane": "github.com/digitalygo/envai-teams/apps/execution-plane",
    "edge": "github.com/digitalygo/envai-teams/infra/edge",
    "console": "github.com/digitalygo/envai-teams/apps/console/caddy",
}
TRIVY_INVENTORY = {
    "control-plane": [
        {
            "Target": "control-plane (debian 13.2)",
            "Class": "os-pkgs",
            "Type": "debian",
            "Packages": [
                {"Name": "curl", "Version": "8.14.1", "Release": "2", "Epoch": 1},
                {"Name": "python3", "Version": "3.13.5", "Release": "1"},
                {"Name": "tini", "Version": "0.19.0", "Release": "3"},
                {"Name": "libc6", "Version": "2.41", "Release": "12"},
            ],
        },
        {
            "Target": "var/www/html/vendor/composer/installed.json",
            "Class": "lang-pkgs",
            "Type": "composer-vendor",
            "Packages": [
                {"Name": "laravel/framework", "Version": "v13.44.1"},
                {"Name": "psr/container", "Version": "2.0.2"},
            ],
        },
    ],
    "execution-plane": [
        {
            "Target": "execution-plane (alpine 3.24)",
            "Class": "os-pkgs",
            "Type": "alpine",
            "Packages": [
                {"Name": "ca-certificates", "Version": "20250619-r0"},
                {"Name": "musl", "Version": "1.2.5-r10"},
                {"Name": "libssl3", "Version": "3.5.4-r0"},
            ],
        },
        {
            "Target": "usr/local/bin/gateway",
            "Class": "lang-pkgs",
            "Type": "gobinary",
            "Packages": [
                {"Name": GO_MAIN_MODULES["execution-plane"], "Relationship": "root"},
                {"Name": "github.com/go-chi/chi/v5", "Version": "v5.3.2"},
                {"Name": "github.com/jackc/pgx/v5", "Version": "v5.9.2"},
                {"Name": "stdlib", "Version": "v1.26.12"},
                {"Name": "github.com/example/transitive", "Version": "v1.4.0"},
            ],
        },
    ],
    "edge": [
        {
            "Target": "edge (alpine 3.24)",
            "Class": "os-pkgs",
            "Type": "alpine",
            "Packages": [
                {"Name": "ca-certificates", "Version": "20250619-r0"},
                {"Name": "musl", "Version": "1.2.5-r10"},
            ],
        },
        {
            "Target": "usr/bin/caddy",
            "Class": "lang-pkgs",
            "Type": "gobinary",
            "Packages": [
                {"Name": GO_MAIN_MODULES["edge"], "Relationship": "root"},
                {"Name": "github.com/caddyserver/caddy/v2", "Version": "v2.11.7"},
                {"Name": "stdlib", "Version": "v1.26.12"},
                {"Name": "github.com/example/caddy-dep", "Version": "v1.4.0"},
            ],
        },
    ],
    "console": [
        {
            "Target": "console (alpine 3.24)",
            "Class": "os-pkgs",
            "Type": "alpine",
            "Packages": [
                {"Name": "ca-certificates", "Version": "20250619-r0"},
                {"Name": "musl", "Version": "1.2.5-r10"},
            ],
        },
        {
            "Target": "usr/bin/caddy",
            "Class": "lang-pkgs",
            "Type": "gobinary",
            "Packages": [
                {"Name": GO_MAIN_MODULES["console"], "Relationship": "root"},
                {"Name": "github.com/caddyserver/caddy/v2", "Version": "v2.11.9"},
                {"Name": "stdlib", "Version": "v1.26.12"},
                {"Name": "github.com/example/caddy-dep", "Version": "v1.4.0"},
            ],
        },
    ],
}


def syft_locations(path):
    return [{"path": path, "accessPath": path, "annotations": {"evidence": "primary"}}]


SYFT_ARTIFACTS = {
    "control-plane": [
        {"name": "curl", "version": "1:8.14.1-2", "type": "deb", "foundBy": "dpkg-db-cataloger"},
        {"name": "python3", "version": "3.13.5-1", "type": "deb", "foundBy": "dpkg-db-cataloger"},
        {"name": "tini", "version": "0.19.0-3", "type": "deb", "foundBy": "dpkg-db-cataloger"},
        {"name": "libc6", "version": "2.41-12", "type": "deb", "foundBy": "dpkg-db-cataloger"},
        {"name": "laravel/framework", "version": "v13.44.1", "type": "php-composer",
         "foundBy": "php-composer-installed-cataloger",
         "locations": syft_locations("/var/www/html/vendor/composer/installed.json")},
        {"name": "psr/container", "version": "2.0.2", "type": "php-composer",
         "foundBy": "php-composer-installed-cataloger",
         "locations": syft_locations("/var/www/html/vendor/composer/installed.json")},
    ],
    "execution-plane": [
        {"name": "ca-certificates", "version": "20250619-r0", "type": "apk", "foundBy": "apk-db-cataloger"},
        {"name": "musl", "version": "1.2.5-r10", "type": "apk", "foundBy": "apk-db-cataloger"},
        {"name": "libssl3", "version": "3.5.4-r0", "type": "apk", "foundBy": "apk-db-cataloger"},
        {"name": GO_MAIN_MODULES["execution-plane"], "version": "UNKNOWN", "type": "go-module",
         "foundBy": "go-module-binary-cataloger",
         "locations": syft_locations("/usr/local/bin/gateway"),
         "metadata": {"mainModule": GO_MAIN_MODULES["execution-plane"], "goCompiledVersion": "go1.26.12"}},
        {"name": "github.com/go-chi/chi/v5", "version": "v5.3.2", "type": "go-module",
         "foundBy": "go-module-binary-cataloger",
         "locations": syft_locations("/usr/local/bin/gateway"),
         "metadata": {"mainModule": GO_MAIN_MODULES["execution-plane"], "goCompiledVersion": "go1.26.12"}},
        {"name": "github.com/jackc/pgx/v5", "version": "v5.9.2", "type": "go-module",
         "foundBy": "go-module-binary-cataloger",
         "locations": syft_locations("/usr/local/bin/gateway"),
         "metadata": {"mainModule": GO_MAIN_MODULES["execution-plane"], "goCompiledVersion": "go1.26.12"}},
        {"name": "stdlib", "version": "go1.26.12", "type": "go-module",
         "foundBy": "go-module-binary-cataloger",
         "locations": syft_locations("/usr/local/bin/gateway"),
         "metadata": {"goCompiledVersion": "go1.26.12"}},
        {"name": "github.com/example/transitive", "version": "v1.4.0", "type": "go-module",
         "foundBy": "go-module-binary-cataloger",
         "locations": syft_locations("/usr/local/bin/gateway"),
         "metadata": {"mainModule": GO_MAIN_MODULES["execution-plane"], "goCompiledVersion": "go1.26.12"}},
    ],
    "edge": [
        {"name": "ca-certificates", "version": "20250619-r0", "type": "apk", "foundBy": "apk-db-cataloger"},
        {"name": "musl", "version": "1.2.5-r10", "type": "apk", "foundBy": "apk-db-cataloger"},
        {"name": GO_MAIN_MODULES["edge"], "version": "UNKNOWN", "type": "go-module",
         "foundBy": "go-module-binary-cataloger",
         "locations": syft_locations("/usr/bin/caddy"),
         "metadata": {"mainModule": GO_MAIN_MODULES["edge"], "goCompiledVersion": "go1.26.12"}},
        {"name": "github.com/caddyserver/caddy/v2", "version": "v2.11.7", "type": "go-module",
         "foundBy": "go-module-binary-cataloger",
         "locations": syft_locations("/usr/bin/caddy"),
         "metadata": {"mainModule": GO_MAIN_MODULES["edge"], "goCompiledVersion": "go1.26.12"}},
        {"name": "stdlib", "version": "go1.26.12", "type": "go-module",
         "foundBy": "go-module-binary-cataloger",
         "locations": syft_locations("/usr/bin/caddy"),
         "metadata": {"goCompiledVersion": "go1.26.12"}},
        {"name": "github.com/example/caddy-dep", "version": "v1.4.0", "type": "go-module",
         "foundBy": "go-module-binary-cataloger",
         "locations": syft_locations("/usr/bin/caddy"),
         "metadata": {"mainModule": GO_MAIN_MODULES["edge"], "goCompiledVersion": "go1.26.12"}},
    ],
    "console": [
        {"name": "ca-certificates", "version": "20250619-r0", "type": "apk", "foundBy": "apk-db-cataloger"},
        {"name": "musl", "version": "1.2.5-r10", "type": "apk", "foundBy": "apk-db-cataloger"},
        {"name": GO_MAIN_MODULES["console"], "version": "UNKNOWN", "type": "go-module",
         "foundBy": "go-module-binary-cataloger",
         "locations": syft_locations("/usr/bin/caddy"),
         "metadata": {"mainModule": GO_MAIN_MODULES["console"], "goCompiledVersion": "go1.26.12"}},
        {"name": "github.com/caddyserver/caddy/v2", "version": "v2.11.9", "type": "go-module",
         "foundBy": "go-module-binary-cataloger",
         "locations": syft_locations("/usr/bin/caddy"),
         "metadata": {"mainModule": GO_MAIN_MODULES["console"], "goCompiledVersion": "go1.26.12"}},
        {"name": "stdlib", "version": "go1.26.12", "type": "go-module",
         "foundBy": "go-module-binary-cataloger",
         "locations": syft_locations("/usr/bin/caddy"),
         "metadata": {"goCompiledVersion": "go1.26.12"}},
        {"name": "github.com/example/caddy-dep", "version": "v1.4.0", "type": "go-module",
         "foundBy": "go-module-binary-cataloger",
         "locations": syft_locations("/usr/bin/caddy"),
         "metadata": {"mainModule": GO_MAIN_MODULES["console"], "goCompiledVersion": "go1.26.12"}},
    ],
}


def inventory_subject(component):
    return f"ghcr.io/digitalygo/envai-teams-{component}@{INVENTORY_DIGEST}"


def installed_version_for_fixture(result_type, package):
    if result_type == "debian":
        epoch = f"{package['Epoch']}:" if package.get("Epoch") else ""
        release = f"-{package['Release']}" if package.get("Release") else ""
        return epoch + package["Version"] + release
    return package.get("Version", "")


def inventory_syft(component, *, subject=None, digest=None):
    subject = inventory_subject(component) if subject is None else subject
    digest = INVENTORY_DIGEST if digest is None else digest
    family, version = DISTRO[component]
    catalogers = (
        ["dpkg-db-cataloger", "php-composer-installed-cataloger"]
        if component == "control-plane"
        else ["apk-db-cataloger", "go-module-binary-cataloger"]
    )
    return {
        "schema": {
            "version": "16.1.13",
            "url": "https://raw.githubusercontent.com/anchore/syft/main/schema/json/schema-16.1.13.json",
        },
        "descriptor": {
            "name": "syft",
            "version": "1.58.0",
            "configuration": {
                "catalogers": {
                    "requested": {"default": catalogers + ["file"]},
                    "used": catalogers + [
                        "file-content-cataloger",
                        "file-digest-cataloger",
                        "file-executable-cataloger",
                        "file-metadata-cataloger",
                    ],
                }
            },
        },
        "source": {
            "id": digest[7:],
            "name": f"envai-teams-{component}",
            "version": digest,
            "type": "image",
            "metadata": {
                "userInput": subject,
                "imageID": "sha256:" + "c3" * 32,
                "manifestDigest": digest,
                "mediaType": "application/vnd.oci.image.manifest.v1+json",
                "repoDigests": [subject],
                "architecture": "amd64",
                "os": "linux",
                "layers": [],
            },
        },
        "distro": {"id": family, "versionID": version},
        "artifacts": copy.deepcopy(SYFT_ARTIFACTS[component]),
    }


def inventory_scan(component, *, severity=None, fix="", subject=None):
    subject = inventory_subject(component) if subject is None else subject
    family, version = DISTRO[component]
    scan = {
        "SchemaVersion": 2,
        "Trivy": {"Version": "0.75.0"},
        "ArtifactName": subject,
        "ArtifactType": "container_image",
        "Metadata": {
            "OS": {"Family": family, "Name": version},
            "Reference": subject,
            "ImageConfig": {"architecture": "amd64", "os": "linux"},
        },
        "Results": copy.deepcopy(TRIVY_INVENTORY[component]),
    }
    if severity is not None:
        result = scan["Results"][0]
        package = result["Packages"][0]
        result["Vulnerabilities"] = [{
            "VulnerabilityID": ID,
            "PkgName": package["Name"],
            "InstalledVersion": installed_version_for_fixture(result["Type"], package),
            "Severity": severity,
            "FixedVersion": fix,
        }]
    return scan


def add_shared_go_binary_target(scan, syft, target_path):
    result = copy.deepcopy(next(item for item in scan["Results"] if item["Type"] == "gobinary"))
    result["Target"] = target_path
    scan["Results"].append(result)
    for artifact in [item for item in syft["artifacts"] if item["type"] == "go-module"]:
        clone = copy.deepcopy(artifact)
        clone["locations"] = syft_locations("/" + target_path)
        syft["artifacts"].append(clone)


class InventoryTests(unittest.TestCase):
    def evaluate_inventory(self, scan, component, artifact=None, syft=None, digest=None, subject=None):
        subject = inventory_subject(component) if subject is None else subject
        return evaluate(
            scan,
            registry(),
            artifact if artifact is not None else f"{component}/linux-amd64",
            subject,
            subject,
            TODAY,
            inventory_component=component,
            inventory_report=inventory_syft(component) if syft is None else syft,
            inventory_digest=INVENTORY_DIGEST if digest is None else digest,
        )

    def assert_invalid(self, scan, component, *, syft=None, **kwargs):
        with self.assertRaises(InputError):
            self.evaluate_inventory(scan, component, syft=syft, **kwargs)

    def test_standalone_evaluator_without_inventory_is_unchanged(self):
        findings = evaluate(report(), registry(), ARTIFACT, SUBJECT, SUBJECT, TODAY)
        self.assertEqual(len(findings), 1)
        self.assertTrue(findings[0]["attention"])

    def test_verified_component_inventories_accept_clean_and_actionable_reports(self):
        for component in COMPONENTS:
            with self.subTest(component=component):
                self.assertEqual(self.evaluate_inventory(inventory_scan(component), component), [])
                findings = self.evaluate_inventory(
                    inventory_scan(component, severity="HIGH"), component
                )
                self.assertEqual(len(findings), 1)
                self.assertEqual(findings[0]["id"], ID)
                self.assertEqual(findings[0]["fixed_version"], "")
                self.assertTrue(findings[0]["attention"])
                medium = self.evaluate_inventory(
                    inventory_scan(component, severity="MEDIUM"), component
                )
                self.assertFalse(medium[0]["attention"])

    def test_valid_coverage_keeps_transitive_and_out_of_scope_findings(self):
        scan = inventory_scan("control-plane")
        scan["Results"][1]["Vulnerabilities"] = [{
            "VulnerabilityID": "CVE-2099-9999",
            "PkgName": "psr/container",
            "InstalledVersion": "2.0.2",
            "Severity": "HIGH",
            "FixedVersion": "",
        }]
        scan["Results"].append({
            "Target": "Python",
            "Class": "lang-pkgs",
            "Type": "python-pkg",
            "Packages": [{"Name": "reportlab", "Version": "4.3.1"}],
            "Vulnerabilities": [{
                "VulnerabilityID": "CVE-2099-8888",
                "PkgName": "reportlab",
                "InstalledVersion": "4.3.1",
                "Severity": "HIGH",
                "FixedVersion": "",
            }],
        })
        findings = self.evaluate_inventory(scan, "control-plane")
        self.assertEqual({finding["id"] for finding in findings}, {"CVE-2099-9999", "CVE-2099-8888"})
        self.assertTrue(all(finding["attention"] for finding in findings))
        edge = inventory_scan("edge")
        edge["Results"][1]["Vulnerabilities"] = [{
            "VulnerabilityID": "CVE-2099-7777",
            "PkgName": "stdlib",
            "InstalledVersion": "v1.26.12",
            "Severity": "HIGH",
            "FixedVersion": "",
        }]
        edge_findings = self.evaluate_inventory(edge, "edge")
        self.assertEqual([finding["id"] for finding in edge_findings], ["CVE-2099-7777"])
        self.assertTrue(edge_findings[0]["attention"])

    def test_independent_inventory_is_required_beyond_sentinels(self):
        for component in COMPONENTS:
            with self.subTest(component=component):
                scan = inventory_scan(component)
                with self.assertRaises(InputError):
                    evaluate(
                        scan, registry(), f"{component}/linux-amd64",
                        inventory_subject(component), inventory_subject(component), TODAY,
                        inventory_component=component,
                    )

    def test_shrunk_or_omitted_direct_and_transitive_packages_fail_operationally(self):
        cases = []
        control = inventory_scan("control-plane")
        control["Results"][1]["Packages"] = [
            pkg for pkg in control["Results"][1]["Packages"] if pkg["Name"] != "psr/container"
        ]
        cases.append(("omitted composer transitive", control, "control-plane", None))
        control_deb = inventory_scan("control-plane")
        control_deb["Results"][0]["Packages"] = [
            pkg for pkg in control_deb["Results"][0]["Packages"] if pkg["Name"] != "libc6"
        ]
        cases.append(("omitted dpkg transitive", control_deb, "control-plane", None))
        edge = inventory_scan("edge")
        edge["Results"][0]["Packages"] = [
            pkg for pkg in edge["Results"][0]["Packages"] if pkg["Name"] != "musl"
        ]
        cases.append(("omitted apk transitive", edge, "edge", None))
        edge_go = inventory_scan("edge")
        edge_go["Results"][1]["Packages"] = [
            pkg for pkg in edge_go["Results"][1]["Packages"]
            if pkg["Name"] != "github.com/example/caddy-dep"
        ]
        cases.append(("omitted go transitive", edge_go, "edge", None))
        syft_shrunk = inventory_syft("edge")
        syft_shrunk["artifacts"] = [
            artifact for artifact in syft_shrunk["artifacts"] if artifact["name"] != "musl"
        ]
        cases.append(("shrunken independent inventory", inventory_scan("edge"), "edge", syft_shrunk))
        control_extra = inventory_scan("control-plane")
        control_extra["Results"][1]["Packages"].append({"Name": "extra/package", "Version": "1.0.0"})
        cases.append(("unexpected package in Trivy report", control_extra, "control-plane", None))
        syft_extra = inventory_syft("edge")
        syft_extra["artifacts"].append({
            "name": "extra-apk", "version": "1.0-r0", "type": "apk",
            "foundBy": "apk-db-cataloger",
        })
        cases.append(("extra package in independent inventory", inventory_scan("edge"), "edge", syft_extra))
        for label, scan, component, syft in cases:
            with self.subTest(label=label):
                self.assert_invalid(scan, component, syft=syft)

    def test_version_comparison_is_exact_beyond_documented_normalization(self):
        control = inventory_syft("control-plane")
        control["artifacts"][0]["version"] = "1:8.14.1-3"
        self.assert_invalid(inventory_scan("control-plane"), "control-plane", syft=control)
        control_missing_epoch = inventory_syft("control-plane")
        control_missing_epoch["artifacts"][0]["version"] = "8.14.1-2"
        self.assert_invalid(
            inventory_scan("control-plane"), "control-plane", syft=control_missing_epoch
        )
        edge = inventory_scan("edge")
        edge["Results"][0]["Packages"][0]["Version"] = "20250619-r1"
        self.assert_invalid(edge, "edge")
        go_version = inventory_syft("execution-plane")
        for artifact in go_version["artifacts"]:
            if artifact["name"] == "stdlib":
                artifact["version"] = "go1.26.13"
                artifact["metadata"]["goCompiledVersion"] = "go1.26.13"
        self.assert_invalid(inventory_scan("execution-plane"), "execution-plane", syft=go_version)

    def test_shared_go_binaries_reconcile_by_normalized_runtime_target(self):
        scan = inventory_scan("edge")
        syft = inventory_syft("edge")
        add_shared_go_binary_target(scan, syft, "usr/bin/worker")
        self.assertEqual(self.evaluate_inventory(scan, "edge", syft=syft), [])
        wrong_path = copy.deepcopy(syft)
        for artifact in wrong_path["artifacts"]:
            if artifact["type"] == "go-module" and artifact["locations"][0]["path"] == "/usr/bin/worker":
                artifact["locations"] = syft_locations("/usr/bin/worker-old")
        self.assert_invalid(scan, "edge", syft=wrong_path)
        wrong_target = copy.deepcopy(scan)
        wrong_target["Results"][-1]["Target"] = "usr/bin/worker-old"
        self.assert_invalid(wrong_target, "edge", syft=syft)

    def test_losing_one_of_two_shared_binary_targets_fails_operationally(self):
        for removed_side in ("trivy", "syft"):
            with self.subTest(removed_side=removed_side):
                scan = inventory_scan("edge")
                syft = inventory_syft("edge")
                add_shared_go_binary_target(scan, syft, "usr/bin/worker")
                if removed_side == "trivy":
                    scan["Results"] = [
                        result for result in scan["Results"] if result.get("Target") != "usr/bin/worker"
                    ]
                else:
                    syft["artifacts"] = [
                        artifact for artifact in syft["artifacts"]
                        if not (
                            artifact["type"] == "go-module"
                            and artifact["locations"][0]["path"] == "/usr/bin/worker"
                        )
                    ]
                self.assert_invalid(scan, "edge", syft=syft)

    def test_unmappable_runtime_locations_fail_operationally(self):
        def first_go_artifact(report):
            return next(item for item in report["artifacts"] if item["type"] == "go-module")

        cases = []
        missing_locations = inventory_syft("edge")
        first_go_artifact(missing_locations).pop("locations")
        cases.append(("missing locations", missing_locations))
        empty_locations = inventory_syft("edge")
        first_go_artifact(empty_locations)["locations"] = []
        cases.append(("empty locations", empty_locations))
        relative_path = inventory_syft("edge")
        first_go_artifact(relative_path)["locations"] = syft_locations("usr/bin/caddy")
        cases.append(("relative path", relative_path))
        nul_path = inventory_syft("edge")
        first_go_artifact(nul_path)["locations"][0]["path"] = "/usr/bin/caddy\x00"
        cases.append(("nul path", nul_path))
        traversal_path = inventory_syft("edge")
        first_go_artifact(traversal_path)["locations"] = syft_locations("/usr/bin/../caddy")
        cases.append(("traversal path", traversal_path))
        real_path_only = inventory_syft("edge")
        first_go_artifact(real_path_only)["locations"] = [{
            "realPath": "/usr/bin/caddy", "accessPath": "/usr/bin/caddy"
        }]
        cases.append(("realPath only", real_path_only))
        nested_archive = inventory_syft("edge")
        first_go_artifact(nested_archive)["locations"][0]["fullPath"] = "/usr/bin/caddy!/bin/caddy"
        cases.append(("nested archive path", nested_archive))
        extra_location = inventory_syft("edge")
        first_go_artifact(extra_location)["locations"].append(syft_locations("/usr/bin/other")[0])
        cases.append(("extra different location", extra_location))
        for label, syft in cases:
            with self.subTest(label=label):
                self.assert_invalid(inventory_scan("edge"), "edge", syft=syft)
        absolute_target = inventory_scan("edge")
        absolute_target["Results"][1]["Target"] = "/usr/bin/caddy"
        self.assert_invalid(absolute_target, "edge")

    def test_composer_manifest_target_path_is_reconciled(self):
        wrong_syft_path = inventory_syft("control-plane")
        for artifact in wrong_syft_path["artifacts"]:
            if artifact["type"] == "php-composer":
                artifact["locations"] = syft_locations("/srv/app/vendor/composer/installed.json")
        self.assert_invalid(inventory_scan("control-plane"), "control-plane", syft=wrong_syft_path)
        wrong_trivy_target = inventory_scan("control-plane")
        wrong_trivy_target["Results"][1]["Target"] = "srv/app/vendor/composer/installed.json"
        self.assert_invalid(wrong_trivy_target, "control-plane")
        missing_trivy_manifest = inventory_scan("control-plane")
        missing_trivy_manifest["Results"] = missing_trivy_manifest["Results"][:1]
        self.assert_invalid(missing_trivy_manifest, "control-plane")
        missing_location = inventory_syft("control-plane")
        for artifact in missing_location["artifacts"]:
            if artifact["type"] == "php-composer":
                artifact["locations"] = []
        self.assert_invalid(inventory_scan("control-plane"), "control-plane", syft=missing_location)

    def test_os_target_label_is_not_used_as_runtime_package_identity(self):
        scan = inventory_scan("edge")
        scan["Results"][0]["Target"] = f"{inventory_subject('edge')} (alpine 3.24.1)"
        syft = inventory_syft("edge")
        for artifact in syft["artifacts"]:
            if artifact["type"] == "apk":
                artifact["locations"] = syft_locations("/lib/apk/db/installed")
        self.assertEqual(self.evaluate_inventory(scan, "edge", syft=syft), [])

    def test_duplicate_and_combined_runtime_locations_are_deduplicated(self):
        scan = inventory_scan("edge")
        syft = inventory_syft("edge")
        artifact = next(item for item in syft["artifacts"] if item["type"] == "go-module")
        artifact["locations"][0]["fullPath"] = artifact["locations"][0]["path"]
        artifact["locations"].append(copy.deepcopy(artifact["locations"][0]))
        syft["artifacts"].append(copy.deepcopy(next(
            item for item in syft["artifacts"] if item["type"] == "go-module"
        )))
        self.assertEqual(self.evaluate_inventory(scan, "edge", syft=syft), [])
        scan_two = inventory_scan("edge")
        syft_two = inventory_syft("edge")
        add_shared_go_binary_target(scan_two, syft_two, "usr/bin/worker")
        combined = []
        grouped = {}
        for item in syft_two["artifacts"]:
            if item["type"] != "go-module":
                combined.append(item)
                continue
            key = (item["name"], item["version"])
            if key not in grouped:
                merged = copy.deepcopy(item)
                merged["locations"] = []
                grouped[key] = merged
                combined.append(merged)
            grouped[key]["locations"].extend(copy.deepcopy(item["locations"]))
        syft_two["artifacts"] = combined
        self.assertEqual(self.evaluate_inventory(scan_two, "edge", syft=syft_two), [])

    def test_standard_library_and_root_module_tracking_is_explicit(self):
        for component in ("execution-plane", "edge", "console"):
            with self.subTest(component=component):
                scan = inventory_scan(component)
                scan["Results"][1]["Packages"] = [
                    pkg for pkg in scan["Results"][1]["Packages"] if pkg["Name"] != "stdlib"
                ]
                self.assert_invalid(scan, component)
        bad_stdlib_prefix = inventory_syft("edge")
        for artifact in bad_stdlib_prefix["artifacts"]:
            if artifact["name"] == "stdlib":
                artifact["version"] = "1.26.12"
                artifact["metadata"]["goCompiledVersion"] = "1.26.12"
        self.assert_invalid(inventory_scan("edge"), "edge", syft=bad_stdlib_prefix)
        bad_stdlib_metadata = inventory_syft("edge")
        for artifact in bad_stdlib_metadata["artifacts"]:
            if artifact["name"] == "stdlib":
                artifact["metadata"]["goCompiledVersion"] = "go1.26.11"
        self.assert_invalid(inventory_scan("edge"), "edge", syft=bad_stdlib_metadata)
        bad_trivy_stdlib = inventory_scan("edge")
        for package in bad_trivy_stdlib["Results"][1]["Packages"]:
            if package["Name"] == "stdlib":
                package["Version"] = "1.26.12"
        self.assert_invalid(bad_trivy_stdlib, "edge")
        bad_nonroot = inventory_syft("edge")
        for artifact in bad_nonroot["artifacts"]:
            if artifact["name"] == "github.com/example/caddy-dep":
                artifact["version"] = "UNKNOWN"
        self.assert_invalid(inventory_scan("edge"), "edge", syft=bad_nonroot)
        bad_root_metadata = inventory_syft("edge")
        for artifact in bad_root_metadata["artifacts"]:
            if artifact["name"] == GO_MAIN_MODULES["edge"]:
                artifact["metadata"]["mainModule"] = "example.com/other"
        self.assert_invalid(inventory_scan("edge"), "edge", syft=bad_root_metadata)
        bad_missing_trivy_version = inventory_scan("edge")
        for package in bad_missing_trivy_version["Results"][1]["Packages"]:
            if package["Name"] == "github.com/example/caddy-dep":
                del package["Version"]
        self.assert_invalid(bad_missing_trivy_version, "edge")

    def test_inventory_rejects_wrong_digest_platform_subject_and_catalog_scope(self):
        for component in COMPONENTS:
            with self.subTest(component=component, case="digest argument"):
                self.assert_invalid(
                    inventory_scan(component), component, digest=OTHER_INVENTORY_DIGEST
                )
            for field, value in (
                ("architecture", "arm64"),
                ("os", "windows"),
                ("manifestDigest", OTHER_INVENTORY_DIGEST),
                ("userInput", f"ghcr.io/digitalygo/envai-teams-{component}@{OTHER_INVENTORY_DIGEST}"),
            ):
                with self.subTest(component=component, case=field):
                    syft = inventory_syft(component)
                    syft["source"]["metadata"][field] = value
                    self.assert_invalid(inventory_scan(component), component, syft=syft)
        for field, value in (
            ("architecture", "arm64"),
            ("os", "darwin"),
        ):
            with self.subTest(case=f"trivy platform {field}"):
                scan = inventory_scan("edge")
                scan["Metadata"]["ImageConfig"][field] = value
                self.assert_invalid(scan, "edge")
        wrong_reference = inventory_scan("edge")
        wrong_reference["Metadata"]["Reference"] = f"ghcr.io/digitalygo/envai-teams-edge@{OTHER_INVENTORY_DIGEST}"
        self.assert_invalid(wrong_reference, "edge")
        wrong_os = inventory_scan("edge")
        wrong_os["Metadata"]["OS"]["Family"] = "debian"
        self.assert_invalid(wrong_os, "edge")
        wrong_syft_source = inventory_syft("edge")
        wrong_syft_source["source"]["type"] = "directory"
        self.assert_invalid(inventory_scan("edge"), "edge", syft=wrong_syft_source)
        wrong_syft_id = inventory_syft("edge")
        wrong_syft_id["source"]["id"] = OTHER_INVENTORY_DIGEST[7:]
        self.assert_invalid(inventory_scan("edge"), "edge", syft=wrong_syft_id)
        wrong_syft_version = inventory_syft("edge")
        wrong_syft_version["source"]["version"] = OTHER_INVENTORY_DIGEST
        self.assert_invalid(inventory_scan("edge"), "edge", syft=wrong_syft_version)
        wrong_distro = inventory_syft("edge")
        wrong_distro["distro"]["id"] = "debian"
        self.assert_invalid(inventory_scan("edge"), "edge", syft=wrong_distro)
        missing_distro_version = inventory_syft("edge")
        del missing_distro_version["distro"]["versionID"]
        self.assert_invalid(inventory_scan("edge"), "edge", syft=missing_distro_version)
        wrong_composer_type = inventory_scan("control-plane")
        wrong_composer_type["Results"][1]["Type"] = "composer"
        self.assert_invalid(wrong_composer_type, "control-plane")
        wrong_composer_found_by = inventory_syft("control-plane")
        for artifact in wrong_composer_found_by["artifacts"]:
            if artifact["type"] == "php-composer":
                artifact["foundBy"] = "php-composer-lock-cataloger"
        self.assert_invalid(inventory_scan("control-plane"), "control-plane", syft=wrong_composer_found_by)
        wrong_catalogers = inventory_syft("edge")
        wrong_catalogers["descriptor"]["configuration"]["catalogers"]["used"] = ["apk-db-cataloger"]
        self.assert_invalid(inventory_scan("edge"), "edge", syft=wrong_catalogers)
        for field, value in (("version", "16.1.12"), ("version", "15.0.0")):
            with self.subTest(case=f"syft schema {value}"):
                syft = inventory_syft("edge")
                syft["schema"][field] = value
                self.assert_invalid(inventory_scan("edge"), "edge", syft=syft)
        for field, value in (("name", "other"), ("version", "1.57.0")):
            with self.subTest(case=f"syft descriptor {field}"):
                syft = inventory_syft("edge")
                syft["descriptor"][field] = value
                self.assert_invalid(inventory_scan("edge"), "edge", syft=syft)

    def test_inventory_rejects_missing_unexpected_malformed_and_inconsistent_coverage(self):
        missing_results = inventory_scan("control-plane")
        del missing_results["Results"]
        empty_results = inventory_scan("control-plane")
        empty_results["Results"] = []
        wrong_type = inventory_scan("control-plane")
        wrong_type["Results"][0]["Type"] = "alpine"
        wrong_class = inventory_scan("control-plane")
        del wrong_class["Results"][0]["Class"]
        empty_packages = inventory_scan("console")
        empty_packages["Results"][0]["Packages"] = []
        missing_packages_key = inventory_scan("console")
        del missing_packages_key["Results"][0]["Packages"]
        malformed_package = inventory_scan("control-plane")
        malformed_package["Results"][0]["Packages"][0]["Version"] = " "
        bad_epoch = inventory_scan("control-plane")
        bad_epoch["Results"][0]["Packages"][0]["Epoch"] = "1"
        negative_epoch = inventory_scan("control-plane")
        negative_epoch["Results"][0]["Packages"][0]["Epoch"] = -1
        unexpected_release = inventory_scan("edge")
        unexpected_release["Results"][0]["Packages"][0]["Release"] = "1"
        not_image = inventory_scan("control-plane")
        not_image["ArtifactType"] = "filesystem"
        partial_inventory = inventory_scan("edge", severity="HIGH")
        partial_inventory["Results"][0]["Vulnerabilities"][0]["InstalledVersion"] = "absent"
        missing_metadata = inventory_scan("edge")
        del missing_metadata["Metadata"]
        missing_image_config = inventory_scan("edge")
        del missing_image_config["Metadata"]["ImageConfig"]
        missing_language_result = inventory_scan("edge")
        missing_language_result["Results"] = missing_language_result["Results"][:1]
        missing_composer_result = inventory_scan("control-plane")
        missing_composer_result["Results"] = missing_composer_result["Results"][:1]
        for label, scan, component in (
            ("missing results", missing_results, "control-plane"),
            ("empty results", empty_results, "control-plane"),
            ("wrong type", wrong_type, "control-plane"),
            ("missing class", wrong_class, "control-plane"),
            ("empty packages", empty_packages, "console"),
            ("missing packages key", missing_packages_key, "console"),
            ("malformed package", malformed_package, "control-plane"),
            ("bad epoch", bad_epoch, "control-plane"),
            ("negative epoch", negative_epoch, "control-plane"),
            ("unexpected release", unexpected_release, "edge"),
            ("not image", not_image, "control-plane"),
            ("partial inventory", partial_inventory, "edge"),
            ("missing metadata", missing_metadata, "edge"),
            ("missing image config", missing_image_config, "edge"),
            ("missing language result", missing_language_result, "edge"),
            ("missing composer result", missing_composer_result, "control-plane"),
        ):
            with self.subTest(label=label):
                self.assert_invalid(scan, component)

        sentinel_omitted_scan = inventory_scan("edge")
        sentinel_omitted_scan["Results"][0]["Packages"] = [
            pkg for pkg in sentinel_omitted_scan["Results"][0]["Packages"]
            if pkg["Name"] != "ca-certificates"
        ]
        sentinel_omitted_syft = inventory_syft("edge")
        sentinel_omitted_syft["artifacts"] = [
            artifact for artifact in sentinel_omitted_syft["artifacts"]
            if artifact["name"] != "ca-certificates"
        ]
        self.assert_invalid(
            sentinel_omitted_scan, "edge", syft=sentinel_omitted_syft
        )

        malformed_syft_cases = []
        for label, mutate in (
            ("missing schema", lambda s: s.pop("schema")),
            ("empty artifacts", lambda s: s["artifacts"].clear()),
            ("artifact not object", lambda s: s["artifacts"].append("bad")),
            ("unknown artifact type", lambda s: s["artifacts"][0].update(type="npm")),
            ("missing artifact foundBy", lambda s: s["artifacts"][0].pop("foundBy")),
            ("wrong artifact version type", lambda s: s["artifacts"][0].update(version=1)),
            ("missing go module metadata",
             lambda s: next(a for a in s["artifacts"] if a["type"] == "go-module").pop("metadata")),
            ("source not object", lambda s: s.update(source=[])),
            ("missing source metadata", lambda s: s["source"].pop("metadata")),
        ):
            syft = inventory_syft("edge")
            mutate(syft)
            malformed_syft_cases.append((label, syft))
        for label, syft in malformed_syft_cases:
            with self.subTest(label=label):
                self.assert_invalid(inventory_scan("edge"), "edge", syft=syft)

        conflicting = inventory_syft("edge")
        conflicting["artifacts"].append({
            "name": "ca-certificates", "version": "20250620-r0", "type": "apk",
            "foundBy": "apk-db-cataloger",
        })
        self.assert_invalid(inventory_scan("edge"), "edge", syft=conflicting)
        duplicate = inventory_syft("edge")
        duplicate["artifacts"].append(copy.deepcopy(duplicate["artifacts"][0]))
        self.assertEqual(self.evaluate_inventory(inventory_scan("edge"), "edge", syft=duplicate), [])

    def test_control_plane_ignores_known_out_of_scope_python_results_only(self):
        scan = inventory_scan("control-plane")
        scan["Results"].append({
            "Target": "usr/lib/python3/dist-packages/reportlab-4.3.1.egg-info/PKG-INFO",
            "Class": "lang-pkgs",
            "Type": "python-pkg",
            "Packages": [{"Name": "reportlab", "Version": "4.3.1"}],
        })
        self.assertEqual(self.evaluate_inventory(scan, "control-plane"), [])
        unexpected = inventory_scan("control-plane")
        unexpected["Results"].append({
            "Target": "app/requirements.txt",
            "Class": "lang-pkgs",
            "Type": "pip",
            "Packages": [{"Name": "example", "Version": "1.0"}],
        })
        self.assert_invalid(unexpected, "control-plane")
        malformed_python = inventory_scan("control-plane")
        malformed_python["Results"].append({
            "Target": "Python",
            "Class": "lang-pkgs",
            "Type": "python-pkg",
            "Packages": "not-an-array",
        })
        self.assert_invalid(malformed_python, "control-plane")

    def test_inventory_rejects_unknown_or_mismatched_component(self):
        with self.assertRaises(InputError):
            evaluate(
                inventory_scan("edge"), registry(), "unknown/linux-amd64",
                inventory_subject("edge"), inventory_subject("edge"), TODAY,
                inventory_component="unknown", inventory_report=inventory_syft("edge"),
                inventory_digest=INVENTORY_DIGEST,
            )
        self.assert_invalid(inventory_scan("edge"), "edge", artifact="console/linux-amd64")
        self.assert_invalid(inventory_scan("edge"), "edge", subject=inventory_subject("console"))

    def test_inventory_cli_gates_clean_actionable_and_incomplete_inventory(self):
        program = SCRIPT
        component = "edge"
        subject = inventory_subject(component)
        with tempfile.TemporaryDirectory() as dirname:
            path = Path(dirname)
            scan_path = path / "raw.json"
            syft_path = path / "syft.json"
            entries = path / "registry.json"
            output = path / "result.json"
            entries.write_text(json.dumps(registry()), encoding="utf-8")
            base = [
                sys.executable, str(program),
                "--artifact", "edge/linux-amd64", "--subject", subject,
                "--report", str(scan_path), "--register", str(entries),
                "--output", str(output), "--inventory-component", "edge",
                "--inventory-report", str(syft_path),
                "--inventory-digest", INVENTORY_DIGEST,
            ]
            syft_path.write_text(json.dumps(inventory_syft(component)), encoding="utf-8")
            for blob, code in (
                (inventory_scan(component), 0),
                (inventory_scan(component, severity="HIGH"), 1),
            ):
                with self.subTest(code=code):
                    output.unlink(missing_ok=True)
                    scan_path.write_text(json.dumps(blob), encoding="utf-8")
                    run = subprocess.run(base, capture_output=True, text=True, check=False)
                    self.assertEqual(run.returncode, code, run.stderr)
                    self.assertTrue(output.is_file())

            missing = inventory_scan(component)
            del missing["Results"]
            scan_path.write_text(json.dumps(missing), encoding="utf-8")
            output.unlink(missing_ok=True)
            detailed = subprocess.run(base, capture_output=True, text=True, check=False)
            self.assertEqual(detailed.returncode, 2)
            self.assertFalse(output.exists())
            self.assertIn("missing Results", detailed.stderr)

            sentinel = "SYNTHETIC-INVENTORY-SENTINEL-91af"
            wrong = inventory_syft(component)
            wrong["artifacts"][0]["name"] = f"package-{sentinel}"
            syft_path.write_text(json.dumps(wrong), encoding="utf-8")
            scan_path.write_text(json.dumps(inventory_scan(component)), encoding="utf-8")
            for extra_args in ([], ["--summary-only"]):
                output.unlink(missing_ok=True)
                run = subprocess.run(
                    base + extra_args, capture_output=True, text=True, check=False
                )
                self.assertEqual(run.returncode, 2)
                self.assertEqual(run.stdout, "")
                self.assertFalse(output.exists())
                self.assertNotIn(sentinel, run.stdout + run.stderr)
                if extra_args:
                    self.assertEqual(
                        run.stderr,
                        "Trivy policy operational failure: invalid report or policy input\n",
                    )

            syft_path.write_text('{"schema": {"version": "16.1.13"}, "schema": {}}', encoding="utf-8")
            duplicate_key = subprocess.run(
                base + ["--summary-only"], capture_output=True, text=True, check=False
            )
            self.assertEqual(duplicate_key.returncode, 2)
            self.assertIn("invalid report or policy input", duplicate_key.stderr)

            syft_path.write_text(json.dumps(inventory_syft(component)), encoding="utf-8")
            missing_args = subprocess.run(
                [arg for arg in base if arg not in ("--inventory-report", str(syft_path))],
                capture_output=True, text=True, check=False,
            )
            self.assertEqual(missing_args.returncode, 2)
            missing_digest = subprocess.run(
                [arg for arg in base if arg not in ("--inventory-digest", INVENTORY_DIGEST)],
                capture_output=True, text=True, check=False,
            )
            self.assertEqual(missing_digest.returncode, 2)
            overwrite = subprocess.run(
                [
                    sys.executable, str(program),
                    "--artifact", "edge/linux-amd64", "--subject", subject,
                    "--report", str(scan_path), "--register", str(entries),
                    "--output", str(syft_path), "--inventory-component", "edge",
                    "--inventory-report", str(syft_path),
                    "--inventory-digest", INVENTORY_DIGEST,
                ],
                capture_output=True, text=True, check=False,
            )
            self.assertEqual(overwrite.returncode, 2)

if __name__ == "__main__":
    unittest.main()
