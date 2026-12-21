import json
import os
import sys
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import yaml

GITHUB = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(GITHUB / "scripts"))
from dev_candidate import COMPONENTS, check_head, current_tag, promote, verify

SHA = "5" * 40
DIGEST = "sha256:" + "6" * 64
OTHER = "sha256:" + "7" * 64


class DevCandidateTest(unittest.TestCase):
    def evidence(self, directory):
        for component in COMPONENTS:
            (directory / f"evidence-{component}.json").write_text(json.dumps({
                "component": component, "sha": SHA, "digest": DIGEST,
            }))

    def test_check_head_rejects_stale_sha_and_foreign_repository(self):
        env = {"GITHUB_REPOSITORY": "digitalygo/envai-teams", "GH_TOKEN": "fixture"}
        with patch.dict(os.environ, env), patch("dev_candidate.urlopen") as api:
            response = api.return_value.__enter__.return_value
            response.read.return_value = json.dumps({"object": {"sha": SHA}}).encode()
            check_head(SHA)
            response.read.return_value = json.dumps({"object": {"sha": "2" * 40}}).encode()
            with self.assertRaisesRegex(ValueError, "Dev revision changed"):
                check_head(SHA)
        with patch.dict(os.environ, {"GITHUB_REPOSITORY": "someone/else"}), patch("dev_candidate.urlopen") as api:
            with self.assertRaisesRegex(ValueError, "only published"):
                check_head(SHA)
            api.assert_not_called()

    def test_candidate_config_binds_source_platform_and_digest(self):
        for bad in (False, True):
            config = json.dumps({"os": "linux", "architecture": "amd64", "config": {"Labels": {
                "org.opencontainers.image.revision": ("2" * 40 if bad else SHA),
            }}})
            with patch("dev_candidate.crane", side_effect=[DIGEST, config]):
                if bad:
                    with self.assertRaises(ValueError):
                        verify("edge", SHA, DIGEST)
                else:
                    self.assertEqual(verify("edge", SHA, DIGEST), f"ghcr.io/digitalygo/envai-teams-dev-edge@{DIGEST}")
        with patch("dev_candidate.crane", return_value=OTHER), self.assertRaises(ValueError):
            verify("edge", SHA, DIGEST)

    def test_promotion_never_starts_with_missing_or_mismatched_component(self):
        with tempfile.TemporaryDirectory() as temp:
            path = Path(temp)
            self.evidence(path)
            missing = path / "evidence-console.json"
            missing.unlink()
            with patch("dev_candidate.crane") as cli, self.assertRaises(ValueError):
                promote(SHA, path)
            cli.assert_not_called()
            self.evidence(path)
            missing.write_text(json.dumps({"component": "edge", "sha": SHA, "digest": DIGEST}))
            with patch("dev_candidate.verify", return_value="verified"), patch("dev_candidate.current_tag", return_value=None):
                with patch("dev_candidate.crane") as cli, self.assertRaises(ValueError):
                    promote(SHA, path)
                cli.assert_not_called()

    def test_promotion_preflights_every_tag_and_never_overwrites(self):
        with tempfile.TemporaryDirectory() as temp:
            path = Path(temp)
            self.evidence(path)
            with patch("dev_candidate.verify", return_value="verified"), patch("dev_candidate.current_tag", side_effect=[None, None, None, OTHER]):
                with patch("dev_candidate.crane") as cli, self.assertRaises(ValueError):
                    promote(SHA, path)
                cli.assert_not_called()
            with patch("dev_candidate.verify", return_value="verified"), patch("dev_candidate.current_tag", side_effect=[None] * 8 + [DIGEST] * 4):
                with patch("dev_candidate.crane") as cli:
                    manifest = promote(SHA, path)
            self.assertEqual(cli.call_count, 4)
            self.assertEqual(set(manifest["images"]), set(COMPONENTS))
            self.assertEqual(manifest["tag"], f"dev-{SHA}")
            for record in manifest["images"].values():
                self.assertEqual(record["digest"], DIGEST)
                self.assertIn("envai-teams-dev-", record["tagged_reference"])

    def test_registry_auth_failure_is_not_an_absent_tag(self):
        with patch("dev_candidate.crane", side_effect=RuntimeError("UNAUTHORIZED: auth failed")), self.assertRaises(RuntimeError):
            current_tag("example.test/image:dev")
        with patch("dev_candidate.crane", side_effect=RuntimeError("MANIFEST_UNKNOWN: manifest missing")):
            self.assertIsNone(current_tag("example.test/image:dev"))

    def test_dev_and_weekly_runner_trigger_scope(self):
        build = (GITHUB / "workflows/dev-candidate-publish.yml").read_text()
        weekly = (GITHUB / "workflows/weekly-vulnerability-monitoring.yml").read_text()
        b, w = yaml.safe_load(build), yaml.safe_load(weekly)
        self.assertEqual(set(b[True]), {"push", "workflow_dispatch"})
        self.assertEqual(b[True]["push"]["branches"], ["dev"])
        self.assertEqual(b["jobs"]["promote"]["needs"], "build")
        self.assertEqual(set(w[True]), {"schedule", "workflow_dispatch"})
        self.assertEqual(set(w["jobs"]["scan"]["strategy"]["matrix"]["component"]), set(COMPONENTS))
        for workflow in (b, w):
            for job in workflow["jobs"].values():
                self.assertIn("github.ref_protected", job["if"])
                self.assertEqual(job["runs-on"], "ubuntu-24.04")
        self.assertNotIn("SWARM_REPOSITORY_DISPATCH_TOKEN", build)
        self.assertNotIn("KCHAT_WEBHOOK_URL", build)
        self.assertIn("--scanners secret --image-config-scanners secret", build)
        self.assertIn("--ignore-unfixed=false", weekly)
        self.assertIn("--ignorefile /dev/null", weekly)
        self.assertIn("operational-error", weekly)
        self.assertIn("github.event.repository.private && steps.scan.outcome", weekly)
        self.assertEqual(w["jobs"]["scan"]["permissions"]["packages"], "read")


if __name__ == "__main__":
    unittest.main()
