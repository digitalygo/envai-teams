import json
import os
import subprocess
import tempfile
import unittest
from pathlib import Path
from types import SimpleNamespace
from unittest.mock import patch

from verify_docker_secret_scan import scan, create_oci, SYNTHETIC, CONTEXT


class TestExactSecretScan(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.layout = self.root / "oci"
        self.digest = create_oci(self.layout)
        self.manifest, self.config = scan.publish.read_verified_oci(str(self.layout), self.digest)

    def report(self, layout, manifest, config, findings=None):
        layers = scan.layer_descriptors(manifest, config)
        return {
            "SchemaVersion": 2, "ArtifactName": str(layout), "ArtifactType": "container_image",
            "Metadata": {"ImageID": manifest["config"]["digest"],
                         "DiffIDs": [d for _, d in layers],
                         "Layers": [{"Digest": layer["digest"], "DiffID": d} for layer, d in layers]},
            "Results": [] if findings is None else [{"Secrets": findings}],
        }

    def test_view_uses_unchanged_blob_and_neutral_history(self):
        for index, (layer, diffid) in enumerate(scan.layer_descriptors(self.manifest, self.config)):
            target = self.root / f"view-{index}"
            digest, view_digest = scan.layer_view(self.layout, target, layer, diffid)
            self.assertEqual(digest, layer["digest"])
            selected, config = scan.publish.read_verified_oci(str(target), view_digest)
            self.assertEqual(selected["layers"], [layer])
            self.assertEqual(config["rootfs"]["diff_ids"], [diffid])
            self.assertNotIn("CMD", str(config["history"]))
            a = self.layout / "blobs/sha256" / digest.split(":")[1]
            b = target / "blobs/sha256" / digest.split(":")[1]
            self.assertEqual(a.read_bytes(), b.read_bytes())
        self.assertEqual(scan.publish.verify_oci_layout(str(self.layout), self.digest), self.digest)

    def test_rejects_bad_layer_descriptors(self):
        for value in ({"type": "layers", "diff_ids": []}, {}, {"type":"layers","diff_ids":["bad","bad"]}):
            with self.subTest(value=value), self.assertRaises(scan.ScanError):
                scan.layer_descriptors(self.manifest, {**self.config, "rootfs": value})
        for item in ({**self.manifest["layers"][0], "mediaType":"unknown"},
                     {**self.manifest["layers"][0], "urls":["https://invalid.example"]}):
            with self.assertRaises(scan.ScanError):
                scan.layer_descriptors({**self.manifest,"layers":[item,self.manifest["layers"][1]]},self.config)

    def test_report_identity_and_only_allowlisted_summary(self):
        report = self.root / "report.json"
        finding = {"Severity":"HIGH","RuleID":"github-pat","Match":SYNTHETIC.decode(),"Code":CONTEXT.decode()}
        valid = self.report(self.layout,self.manifest,self.config,[finding])
        report.write_text(json.dumps(valid))
        self.assertEqual(scan.read_findings(report,self.layout,self.manifest,self.config),{("HIGH","github-pat"):1})
        mutations = [
            lambda r: r.update(SchemaVersion=1),
            lambda r: r.update(ArtifactName="different"),
            lambda r: r["Metadata"].update(ImageID="different"),
            lambda r: r["Metadata"].update(DiffIDs=[]),
            lambda r: r["Metadata"].update(Layers=[]),
            lambda r: r.update(Results=[{"Secrets": "bad"}]),
            lambda r: r["Results"][0]["Secrets"][0].update(RuleID="bad\nraw"),
        ]
        for change in mutations:
            r = json.loads(json.dumps(valid))
            change(r)
            report.write_text(json.dumps(r))
            with self.assertRaises(scan.ScanError) as err:
                scan.read_findings(report,self.layout,self.manifest,self.config)
            self.assertNotIn(SYNTHETIC.decode(), str(err.exception))
            self.assertNotIn(CONTEXT.decode(), str(err.exception))
        report.write_text("invalid json")
        with self.assertRaises(scan.ScanError):
            scan.read_findings(report,self.layout,self.manifest,self.config)

    def test_scanner_ignores_ambient_configuration_and_never_prints_raw_report(self):
        calls = []
        def runner(args, **kw):
            calls.append((args,kw))
            self.assertEqual(kw["stdout"], subprocess.DEVNULL)
            self.assertEqual(kw["stderr"], subprocess.DEVNULL)
            self.assertNotIn("TRIVY_CONFIG", kw["env"])
            self.assertNotIn("GITHUB_TOKEN", kw["env"])
            self.assertEqual(args[args.index("--config")+1], "")
            self.assertEqual(args[args.index("--ignorefile")+1],"")
            self.assertEqual(args[args.index("--secret-config")+1],"")
            out = Path(args[args.index("--output")+1])
            out.write_text(json.dumps(self.report(self.layout,self.manifest,self.config)))
            return SimpleNamespace(returncode=0)
        scratch = self.root / "scan"
        with patch.dict(os.environ, {"TRIVY_CONFIG":"untrusted.yml", "GITHUB_TOKEN":"fixture"}):
            self.assertEqual(scan.scan_view("trivy",self.layout,self.digest,scratch,config_scan=True,runner=runner),{})
        self.assertFalse(scratch.exists())
        self.assertIn("--image-config-scanners",calls[0][0])

    def test_scanner_failure_inconsistent_report_and_timeout_fail_closed(self):
        def runner_for(code, findings=None):
            def runner(args, **kw):
                if findings is not None:
                    Path(args[args.index("--output")+1]).write_text(json.dumps(self.report(self.layout,self.manifest,self.config,findings)))
                return SimpleNamespace(returncode=code)
            return runner
        for index, runner in enumerate([runner_for(1),runner_for(23,[]),runner_for(0,[{"Severity":"HIGH","RuleID":"github-pat"}]),runner_for(0)]):
            scratch=self.root / f"error-{index}"
            with self.assertRaises(scan.ScanError):
                scan.scan_view("trivy",self.layout,self.digest,scratch,config_scan=True,runner=runner)
            self.assertFalse(scratch.exists())

    def test_all_layers_scanned_and_failure_prevents_clean_evidence(self):
        entered=[]
        def runner(args, **kw):
            layout=Path(args[args.index("--input")+1])
            index=json.loads((layout/"index.json").read_text())
            digest=index["manifests"][0]["digest"]
            manifest,config=scan.publish.read_verified_oci(str(layout),digest)
            entered.append(len(manifest["layers"]))
            f=[{"Severity":"HIGH","RuleID":"github-pat","Match":SYNTHETIC.decode()}] if len(entered)==3 else None
            Path(args[args.index("--output")+1]).write_text(json.dumps(self.report(layout,manifest,config,f)))
            return SimpleNamespace(returncode=23 if f else 0)
        with self.assertRaises(scan.SecretFindings) as err:
            scan.scan_exact_image(self.layout,self.digest,"console","trivy",self.root,runner=runner)
        self.assertEqual(entered,[2,1,1])
        self.assertIn("HIGH/github-pat=1",str(err.exception))
        self.assertNotIn(SYNTHETIC.decode(),str(err.exception))
        self.assertFalse(list(self.root.glob("secret-scan-*")))

    def test_cli_classifies_invalid_runtime_findings_and_operational_failures(self):
        args = ["--layout", str(self.layout), "--digest", self.digest, "--component", "console", "--scratch", str(self.root)]
        with patch.object(scan.shutil, "which", return_value=None):
            self.assertEqual(scan.main(args),2)
        with patch.object(scan.shutil, "which", return_value="/scanner"), patch.object(
            scan.subprocess, "run", return_value=SimpleNamespace(stdout="Version: unexpected")
        ):
            self.assertEqual(scan.main(args),2)
        for error, code in [(None,0),(scan.SecretFindings("sanitized"),1),
                            (scan.ScanError("sanitized"),2),(OSError("sensitive"),2)]:
            with self.subTest(error=error), patch.object(scan.shutil,"which",return_value="/scanner"), patch.object(
                scan.subprocess,"run",return_value=SimpleNamespace(stdout="Version: 0.75.0\n")
            ), patch.object(scan,"scan_exact_image",side_effect=error):
                self.assertEqual(scan.main(args),code)

    def test_scanner_start_and_timeout_failures_clean_scratch(self):
        for error in (OSError("untrusted detail"), subprocess.TimeoutExpired("scanner",1)):
            scratch=self.root / "failed-scan"
            with patch.object(scan,"read_findings") as read:
                with self.assertRaises(scan.ScanError):
                    scan.scan_view("trivy",self.layout,self.digest,scratch,config_scan=True,
                                   runner=lambda *a, **k: (_ for _ in ()).throw(error))
                read.assert_not_called()
            self.assertFalse(scratch.exists())


if __name__ == "__main__":
    unittest.main()
