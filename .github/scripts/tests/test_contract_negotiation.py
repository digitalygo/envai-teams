import hashlib
import json
import re
import unittest
from pathlib import Path


ROOT = Path(__file__).resolve().parents[3]
CONTRACTS = ROOT / "packages" / "contracts"


class TestContractNegotiation(unittest.TestCase):
    def test_original_numeric_v2_contract_is_immutable(self):
        raw = (CONTRACTS / "events-v2.json").read_bytes()
        self.assertEqual(hashlib.sha256(raw).hexdigest(), "88d41835f88c0cc4ad071b06ed4623882c6b64144baf312c4a095504c98cd7d6")
        schema = json.loads(raw)
        self.assertEqual(schema["$defs"]["Envelope"]["properties"]["v"]["const"], 2)
        self.assertEqual(schema["$defs"]["Usage"]["properties"]["cost_usd"]["type"], "number")

    def test_nullable_costs_require_current_version(self):
        schema = json.loads((CONTRACTS / "events.json").read_text())
        self.assertEqual(schema["$defs"]["Envelope"]["properties"]["v"]["const"], 3)
        self.assertEqual(schema["$defs"]["Usage"]["properties"]["cost_usd"]["type"], ["number", "null"])
        for name in ("turn.completed", "turn.cancelled", "turn.failed"):
            for field in ("cost", "chat_cost"):
                with self.subTest(event=name, field=field):
                    self.assertIn(field, schema["$defs"][name]["required"])
                    self.assertEqual(schema["$defs"][name]["properties"][field]["type"], ["number", "null"])
        fixture = json.loads((CONTRACTS / "fixtures/atp/wiki-usage-pending.json").read_text())
        self.assertEqual(fixture["v"], 3)
        self.assertIsNone(fixture["data"]["cost"])

    def test_canonical_operation_ids_remain_unique_on_versioned_routes(self):
        source = (CONTRACTS / "openapi.yaml").read_text()
        ids = re.findall(r"^ +operationId: (.+)$", source, re.MULTILINE)
        self.assertEqual(len(ids), len(set(ids)))
        for suffix in ("messages", "events", "cancel", "steer", "tool-output", "approval", "fork", "restore"):
            self.assertIn("  /atp/v3/chats/{chat_id}/" + suffix + ":", source)
        self.assertIn("  /atp/v3/capabilities:", source)
        self.assertIn("operationId: getCapabilitiesLegacy", source)
        self.assertIn("operationId: streamChatEventsLegacy", source)
        self.assertEqual(source, (ROOT / "docs/openapi.yaml").read_text())

    def test_aspect_ratios_stay_strings_after_yaml_generation(self):
        source = (CONTRACTS / "openapi.yaml").read_text()
        for value in ("1:1", "16:9", "9:16", "4:3", "3:4", "3:2", "2:3", "21:9", "9:21"):
            self.assertIn("- '" + value + "'", source)
        self.assertIn("example: '16:9'", source)

    def test_terminal_metadata_exposes_original_and_accepted_versions(self):
        schema = json.loads((CONTRACTS / "terminal-snapshot.json").read_text())
        snapshot = schema["$defs"]["CompletionTerminalSnapshot"]
        for key in ("v", "accepted_protocol_version"):
            self.assertEqual(snapshot["properties"][key]["enum"], [2, 3])
            self.assertNotIn(key, snapshot["required"])


if __name__ == "__main__":
    unittest.main()
