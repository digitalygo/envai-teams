import hashlib
import json
import re
import unittest
from pathlib import Path

import yaml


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

    def test_protected_context_and_field_policy_contract(self):
        spec = yaml.safe_load((CONTRACTS / "openapi.yaml").read_text())
        paths = spec["paths"]
        schemas = spec["components"]["schemas"]
        get = paths["/atp/v3/chats/{chat_id}/protected-context"]["get"]
        self.assertEqual(get["operationId"], "recoverProtectedContext")
        self.assertEqual([p["required"] for p in get["parameters"] if p.get("name") == "turn_id"], [True])
        self.assertEqual(get["responses"]["200"]["headers"]["Cache-Control"]["schema"]["const"], "no-store")
        self.assertEqual(get["responses"]["200"]["content"]["application/json"]["schema"]["$ref"],
                         "#/components/schemas/ProtectedContextResponse")
        required = {"turn_id", "messages", "dictionary_revision", "receipt", "dictionary", "source_seq"}
        for name in ("ProtectedContextInput", "ProtectedContextResponse"):
            self.assertEqual(set(schemas[name]["required"]), required)
            self.assertFalse(schemas[name]["additionalProperties"])
        self.assertEqual(schemas["ProtectedContextInput"]["properties"]["messages"]["items"]["$ref"],
                         "#/components/schemas/ProtectedContextMessage")
        props = schemas["ProtectedContextMessage"]["properties"]
        self.assertNotIn("pii_prepared_tool_result", props)
        self.assertNotIn("pii_prepared_tail", props)
        self.assertNotIn("files", props)
        request = schemas["ChatMessageRequest"]
        self.assertEqual(request["properties"]["protected_context"]["$ref"],
                         "#/components/schemas/ProtectedContextInput")
        self.assertEqual(request["properties"]["tool_pii_fields"]["additionalProperties"]["$ref"],
                         "#/components/schemas/ToolPIISelection")
        condition = next(x for x in request["allOf"]
                         if x.get("if", {}).get("required") == ["protected_context"])
        self.assertEqual(condition["then"]["properties"]["anonymize"]["const"], True)
        self.assertEqual(schemas["ToolPIIFieldMode"]["enum"], ["none", "required", "optional"])
        for name in ("ProjectTool", "ProjectToolCreateRequest", "ProjectToolUpdateRequest"):
            self.assertEqual(schemas[name]["properties"]["pii"]["$ref"], "#/components/schemas/ToolPIIPolicy")
        self.assertIn("pii", schemas["ProjectTool"]["required"])
        self.assertIn({"required": ["pii"]}, schemas["ProjectToolUpdateRequest"]["anyOf"])
        self.assertEqual(schemas["ToolOutputRequest"]["properties"]["pii_fields"]["type"], "array")
        for path in ("/atp/v3/chats/{chat_id}/messages", "/atp/v3/chats/{chat_id}/messages-with-model"):
            self.assertIn("post", paths[path])

        fixture_dir = CONTRACTS / "fixtures" / "atp"
        snapshot = json.loads((fixture_dir / "protected-context-snapshot.json").read_text())
        message = json.loads((fixture_dir / "protected-context-next-message.json").read_text())
        self.assertEqual(set(snapshot), required)
        self.assertEqual(message["protected_context"], snapshot)
        self.assertTrue(message["anonymize"])
        self.assertEqual(message["resume_after_seq"], snapshot["source_seq"])
        self.assertNotIn("Alice Researcher", json.dumps(snapshot["messages"]))
        pending = snapshot["messages"][1]["tool_calls"][0]
        self.assertEqual(pending["id"], snapshot["messages"][2]["tool_call_id"])
        self.assertEqual(json.loads(pending["arguments"])["limit"], 20)
        self.assertEqual(snapshot["dictionary"]["[FULLNAME_1]"], "Alice Researcher")
        registration = json.loads((fixture_dir / "tool-pii-policy-registration.json").read_text())
        resolution = json.loads((fixture_dir / "tool-pii-policy-resolution.json").read_text())
        self.assertEqual(registration["pii"]["input"]["/query"], "required")
        self.assertEqual(registration["pii"]["input"]["/limit"], "none")
        self.assertEqual(registration["pii"]["output"]["/response"], "optional")
        self.assertEqual(resolution["pii_fields"], ["/response"])
        self.assertEqual(json.loads(resolution["output"])["count"], 20)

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

    def test_local_operations_route_and_schema(self):
        spec = yaml.safe_load((CONTRACTS / "openapi.yaml").read_text())
        paths = spec["paths"]
        self.assertIn("/atp/v3/chats/{chat_id}/local-operations", paths)
        op = paths["/atp/v3/chats/{chat_id}/local-operations"]["post"]
        self.assertEqual(op["operationId"], "executeLocalOperation")
        param_refs = [p.get("$ref") for p in op["parameters"]]
        for ref in (
            "#/components/parameters/ChatId",
            "#/components/parameters/ContractVersion",
            "#/components/parameters/NativeTasksExtension",
        ):
            self.assertIn(ref, param_refs)
        turn_proof_params = [p for p in op["parameters"] if p.get("name") == "X-Envai-Turn-Proof"]
        self.assertEqual(len(turn_proof_params), 1)
        tp = turn_proof_params[0]
        self.assertEqual(tp["in"], "header")
        self.assertTrue(tp["required"])
        self.assertEqual(tp["schema"]["minLength"], 32)
        self.assertEqual(tp["schema"]["maxLength"], 128)
        self.assertEqual(tp["schema"]["pattern"], "^[A-Za-z0-9_-]+$")
        for status in ("200", "202", "400", "401", "402", "404", "409", "422", "426", "503"):
            self.assertIn(status, op["responses"])
        self.assertIn("invalid_turn_proof", op["responses"]["401"]["description"])
        self.assertIn("X-Envai-Turn-Proof", op["description"])
        self.assertIn("local_delegation_unavailable", op["description"])
        req_ref = op["requestBody"]["content"]["application/json"]["schema"]["$ref"]
        self.assertEqual(req_ref, "#/components/schemas/LocalOperationRequest")

        schemas = spec["components"]["schemas"]
        req_schema = schemas["LocalOperationRequest"]
        self.assertFalse(req_schema["additionalProperties"])
        self.assertEqual(req_schema["required"], ["tool", "arguments"])
        props = req_schema["properties"]
        self.assertEqual(
            props["tool"]["enum"],
            [
                "wiki_list_categories",
                "wiki_get_category_index",
                "wiki_search_artifacts",
                "wiki_read_artifact",
                "calculator",
                "exa_search",
                "delegate_task",
            ],
        )
        self.assertEqual(props["expected_source"]["enum"], ["client", "project"])
        self.assertEqual(props["expected_model"]["maxLength"], 512)
        self.assertEqual(props["member"]["maxLength"], 128)
        self.assertEqual(schemas["LocalOperationAccepted"]["properties"]["status"]["const"], "accepted")
        self.assertEqual(schemas["LocalClientAssignment"]["properties"]["status"]["const"], "client_assignment")

        cap_desc = paths["/atp/v3/capabilities"]["get"]["description"]
        self.assertIn("local_first_operations", cap_desc)
        self.assertIn("local_first_delegations", cap_desc)

    def test_local_delegations_websocket_and_turn_proof_schema(self):
        spec = yaml.safe_load((CONTRACTS / "openapi.yaml").read_text())
        paths = spec["paths"]
        self.assertIn("/atp/v3/chats/{chat_id}/local-delegations", paths)
        route = paths["/atp/v3/chats/{chat_id}/local-delegations"]
        self.assertEqual(list(route.keys()), ["get"])
        op = route["get"]
        self.assertEqual(op["operationId"], "connectLocalDelegations")
        param_refs = [p.get("$ref") for p in op["parameters"]]
        for ref in (
            "#/components/parameters/ChatId",
            "#/components/parameters/ContractVersion",
            "#/components/parameters/NativeTasksExtension",
        ):
            self.assertIn(ref, param_refs)
        for status in ("101", "400", "401", "403", "404", "422", "426", "503"):
            self.assertIn(status, op["responses"])
        self.assertIn("background", op["description"])
        self.assertIn("detached", op["description"])
        self.assertIn("share_final_result: true", op["description"])
        self.assertIn("60,000 UTF-8 bytes", op["description"])

        schemas = spec["components"]["schemas"]
        self.assertNotIn("LocalDelegationListResponse", schemas)
        self.assertNotIn("LocalDelegationReceipt", schemas)

        tool_out = paths["/atp/v3/chats/{chat_id}/tool-output"]["post"]
        self.assertIn("local_delegation_unavailable", tool_out["responses"]["409"]["description"])
        turn_proof_params = [p for p in tool_out["parameters"] if p.get("name") == "X-Envai-Turn-Proof"]
        self.assertEqual(len(turn_proof_params), 1)
        tp = turn_proof_params[0]
        self.assertEqual(tp["in"], "header")
        self.assertFalse(tp["required"])
        self.assertIn("local-delegations", tp["description"])
        self.assertIn("local-operations", tp["description"])
        self.assertEqual(tp["schema"]["minLength"], 32)
        self.assertEqual(tp["schema"]["maxLength"], 128)
        self.assertEqual(tp["schema"]["pattern"], "^[A-Za-z0-9_-]+$")


if __name__ == "__main__":
    unittest.main()
