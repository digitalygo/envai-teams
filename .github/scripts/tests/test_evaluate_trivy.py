"""Defensive policy regressions using synthetic scanner reports; no network."""

import copy
import json
import subprocess
import sys
import tempfile
import unittest
from datetime import date
from pathlib import Path

SCRIPT = Path(__file__).resolve().parents[1] / "evaluate_trivy.py"
sys.path.insert(0, str(SCRIPT.parent))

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


if __name__ == "__main__":
    unittest.main()
