package atp

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

const (
	schemaResource = "atp://events.json#/$defs/Event"
	validEvtID     = "evt_01J5ABCDEFGHJKMNPQRSTVWXYZ"
	validChatID    = "cht_01J5ABCDEFGHJKMNPQRSTVWXYZ"
	validTurnID    = "cmpl_01J5ABCDEFGHJKMNPQRSTVWXYZ"
	validAgentID   = "ag_01J5ABCDEFGHJKMNPQRSTVWXYZ"
	validTS        = "2026-09-30T10:00:00Z"
)

var (
	schemaOnce   sync.Once
	compiled     *jsonschema.Schema
	compileError error
)

func eventsSchemaPath() (string, error) {
	if path := os.Getenv("ATP_EVENTS_SCHEMA"); path != "" {
		return path, nil
	}
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return "", fmt.Errorf("cannot resolve the test file path")
	}
	return filepath.Join(filepath.Dir(file), "..", "..", "..", "..", "packages", "contracts", "events.json"), nil
}

func compileEventsSchema() (*jsonschema.Schema, error) {
	path, err := eventsSchemaPath()
	if err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open ATP schema %s: %w", path, err)
	}
	defer func() { _ = f.Close() }()
	doc, err := jsonschema.UnmarshalJSON(f)
	if err != nil {
		return nil, fmt.Errorf("decode ATP schema %s: %w", path, err)
	}
	compiler := jsonschema.NewCompiler()
	compiler.AssertFormat()
	if err := compiler.AddResource("atp://events.json", doc); err != nil {
		return nil, fmt.Errorf("add ATP schema resource: %w", err)
	}
	sch, err := compiler.Compile(schemaResource)
	if err != nil {
		return nil, fmt.Errorf("compile %s: %w", schemaResource, err)
	}
	return sch, nil
}

func atpSchema(t *testing.T) *jsonschema.Schema {
	t.Helper()
	schemaOnce.Do(func() {
		compiled, compileError = compileEventsSchema()
	})
	if compileError != nil {
		t.Fatalf("ATP schema unavailable: %v", compileError)
	}
	return compiled
}

func decodeJSON(t *testing.T, raw string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		t.Fatalf("decode specimen: %v\n%s", err, raw)
	}
	return v
}

func validateRaw(t *testing.T, sch *jsonschema.Schema, name, raw string) error {
	t.Helper()
	return sch.Validate(decodeJSON(t, raw))
}

func newEnvelope(eventType, data string) string {
	return `{"v":3,"id":"` + validEvtID + `","seq":1,"ts":"` + validTS + `","chat_id":"` + validChatID + `","turn_id":"` + validTurnID + `","agent":null,"type":"` + eventType + `","data":` + data + `}`
}

func newAgentEnvelope(eventType, data string) string {
	return `{"v":3,"id":"` + validEvtID + `","seq":1,"ts":"` + validTS + `","chat_id":"` + validChatID + `","turn_id":"` + validTurnID + `","agent":{"instance_id":"` + validAgentID + `","name":"researcher","role":"member","parent_id":null},"type":"` + eventType + `","data":` + data + `}`
}

func TestOpenAPICopyContainsPrivacyContract(t *testing.T) {
	path, err := eventsSchemaPath()
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(filepath.Dir(path), "..", "..")
	canonical, err := os.ReadFile(filepath.Join(filepath.Dir(path), "openapi.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	copy, err := os.ReadFile(filepath.Join(root, "docs", "openapi.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(canonical, copy) {
		t.Fatal("generated docs OpenAPI copy differs from the canonical schema")
	}
	for _, contract := range []string{"/atp/v3/chats/{chat_id}/dictionary:", "anonymize:", "dictionary_delta:", "dictionary_revision:", "no-store"} {
		if !strings.Contains(string(canonical), contract) {
			t.Fatalf("OpenAPI contract missing %q", contract)
		}
	}
}

func TestPrivacyContractFixturesValidate(t *testing.T) {
	path, err := eventsSchemaPath()
	if err != nil {
		t.Fatal(err)
	}
	eventFixture, err := os.ReadFile(filepath.Join(filepath.Dir(path), "fixtures", "atp", "pii-dictionary-delta.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err = atpSchema(t).Validate(decodeJSON(t, string(eventFixture))); err != nil {
		t.Fatalf("PII delta fixture rejected: %v", err)
	}
	terminalPath := filepath.Join(filepath.Dir(path), "terminal-snapshot.json")
	terminalFile, err := os.Open(terminalPath)
	if err != nil {
		t.Fatal(err)
	}
	terminalDocument, err := jsonschema.UnmarshalJSON(terminalFile)
	closeErr := terminalFile.Close()
	if err != nil {
		t.Fatal(err)
	}
	if closeErr != nil {
		t.Fatal(closeErr)
	}
	compiler := jsonschema.NewCompiler()
	compiler.AssertFormat()
	if err = compiler.AddResource("atp://terminal-snapshot.json", terminalDocument); err != nil {
		t.Fatal(err)
	}
	terminalSchema, err := compiler.Compile("atp://terminal-snapshot.json")
	if err != nil {
		t.Fatal(err)
	}
	terminalFixture, err := os.ReadFile(filepath.Join(filepath.Dir(path), "fixtures", "completion-terminal", "pii-completed.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err = terminalSchema.Validate(decodeJSON(t, string(terminalFixture))); err != nil {
		t.Fatalf("PII terminal fixture rejected: %v", err)
	}
}

func TestEventsSchemaCompiles(t *testing.T) {
	t.Parallel()
	if atpSchema(t) == nil {
		t.Fatal("compiled schema is nil")
	}
}

func TestSchemaKnownEventTypesValidate(t *testing.T) {
	t.Parallel()
	sch := atpSchema(t)

	usage := `{"input_tokens":1,"output_tokens":2,"cost_usd":0.5,"duration_ms":10,"sprite_ms":0,"sprite_ram_gb_ms":0,"tool_calls":1}`
	cases := map[string]string{
		"ping":                        `{"v":3,"id":"` + validEvtID + `","seq":0,"ts":"` + validTS + `","chat_id":"` + validChatID + `","turn_id":null,"agent":null,"type":"ping","data":{}}`,
		"turn.started":                newEnvelope("turn.started", `{"turn_id":"`+validTurnID+`","input":"x"}`),
		"turn.completed":              newEnvelope("turn.completed", `{"turn_id":"`+validTurnID+`","usage":`+usage+`,"cost":0.5,"chat_usage":`+usage+`,"chat_cost":0.5,"finish_reason":"stop","anonymize":true,"dictionary_revision":2,"dictionary_delta":{"[EMAIL_1]":"alice@example.test"}}`),
		"turn.cancelled":              newEnvelope("turn.cancelled", `{"turn_id":"`+validTurnID+`","reason":"user_cancelled","usage":`+usage+`,"cost":0.5,"chat_usage":`+usage+`,"chat_cost":0.5}`),
		"turn.failed":                 newEnvelope("turn.failed", `{"turn_id":"`+validTurnID+`","code":"provider_error","message":"boom","usage":`+usage+`,"cost":0.5,"chat_usage":`+usage+`,"chat_cost":0.5}`),
		"turn.steered":                newEnvelope("turn.steered", `{"turn_id":"`+validTurnID+`","text":"vai","target_agent_id":"`+validAgentID+`"}`),
		"turn.dictionary.delta":       newEnvelope("turn.dictionary.delta", `{"turn_id":"`+validTurnID+`","dictionary_delta":{"[EMAIL_1]":"alice@example.test"},"dictionary_revision":2}`),
		"turn.anonymization.started":  newEnvelope("turn.anonymization.started", `{"turn_id":"`+validTurnID+`"}`),
		"turn.anonymization.finished": newEnvelope("turn.anonymization.finished", `{"turn_id":"`+validTurnID+`","status":"succeeded"}`),
		"chat.title.updated":          newEnvelope("chat.title.updated", `{"title":"Titolo della chat"}`),
		"chat.cron.wakeup":            newEnvelope("chat.cron.wakeup", `{"cron_id":"cron_01J5ABCDEFGHJKMNPQRSTVWXYZ","occurrence_id":"occ_01J5ABCDEFGHJKMNPQRSTVWXYZ","scheduled_at":"`+validTS+`","delivered_at":"`+validTS+`","prompt":"wake up","target_mode":"same_chat","dispatch_mode":"turn_started"}`),
		"turn.started cron source":    newEnvelope("turn.started", `{"turn_id":"`+validTurnID+`","input":"x","source":"cron"}`),
		"turn.started user source":    newEnvelope("turn.started", `{"turn_id":"`+validTurnID+`","input":"x","source":"user"}`),
		"agent.started":               newAgentEnvelope("agent.started", `{"name":"researcher","role":"member","model":"m","parent_id":null}`),
		"agent.plan":                  newAgentEnvelope("agent.plan", `{"plan":"p"}`),
		"agent.text.delta":            newAgentEnvelope("agent.text.delta", `{"delta":"d"}`),
		"agent.text.done":             newAgentEnvelope("agent.text.done", `{"text":"t"}`),
		"agent.reasoning.delta":       newAgentEnvelope("agent.reasoning.delta", `{"delta":"d"}`),
		"agent.reasoning.done":        newAgentEnvelope("agent.reasoning.done", `{"text":"t"}`),
		"agent.delegated":             newAgentEnvelope("agent.delegated", `{"child_instance_id":"`+validAgentID+`","child_name":"researcher","mode":"foreground","title":"t","task":"p"}`),
		"agent.tool.start":            newAgentEnvelope("agent.tool.start", `{"call_id":"call_1","tool_name":"read","kind":"knowledge","args":{}}`),
		"agent.tool.delta":            newAgentEnvelope("agent.tool.delta", `{"call_id":"call_1","delta":"d"}`),
		"agent.tool.complete":         newAgentEnvelope("agent.tool.complete", `{"call_id":"call_1","result":"r","is_error":false,"usage":`+usage+`}`),
		"agent.tool.request":          newAgentEnvelope("agent.tool.request", `{"call_id":"tc_01J5ABCDEFGHJKMNPQRSTVWXYZ","tool_name":"send_email","kind":"client","args":{},"signature":{"alg":"EdDSA","kid":"k","sig":"s"}}`),
		"agent.tool.result":           newAgentEnvelope("agent.tool.result", `{"call_id":"tc_01J5ABCDEFGHJKMNPQRSTVWXYZ","output":"{}","is_error":false}`),
		"agent.escalate":              newAgentEnvelope("agent.escalate", `{"escalation_id":"e1","agent_id":"`+validAgentID+`","reason":"r","tool_name":"t","args":{}}`),
		"agent.escalation.result":     newAgentEnvelope("agent.escalation.result", `{"escalation_id":"e1","approve":true,"reason":"r"}`),
		"agent.artifact":              newAgentEnvelope("agent.artifact", `{"artifact_id":"a1","name":"n","media_type":"text/markdown","size":0}`),
		"agent.context.compacting":    newAgentEnvelope("agent.context.compacting", `{}`),
		"agent.context.compacted":     newAgentEnvelope("agent.context.compacted", `{"new_context":"c"}`),
		"agent.done":                  newAgentEnvelope("agent.done", `{"status":"completed","summary":"s","usage":`+usage+`,"duration_ms":10}`),
		"agent.failed":                newAgentEnvelope("agent.failed", `{"code":"c","message":"m"}`),
		"approval.request":            newAgentEnvelope("approval.request", `{"approval_id":"a1","origin_agent_id":"`+validAgentID+`","tool_name":"t","args":{},"reason":"r","deadline":"`+validTS+`"}`),
		"approval.response":           newEnvelope("approval.response", `{"approval_id":"a1","approve":true,"reason":"r"}`),
		"approval.expire":             newAgentEnvelope("approval.expire", `{"approval_id":"a1"}`),
	}
	for name, raw := range cases {
		if err := validateRaw(t, sch, name, raw); err != nil {
			t.Errorf("known type %s rejected by schema: %v", name, err)
		}
	}
}

func TestCronWakeupSchemaPromptBounds(t *testing.T) {
	t.Parallel()
	sch := atpSchema(t)
	data := func(prompt string) string {
		encoded, err := json.Marshal(map[string]string{
			"cron_id":       "cron_01J5ABCDEFGHJKMNPQRSTVWXYZ",
			"occurrence_id": "occ_01J5ABCDEFGHJKMNPQRSTVWXYZ",
			"scheduled_at":  validTS,
			"delivered_at":  validTS,
			"prompt":        prompt,
			"target_mode":   "same_chat",
			"dispatch_mode": "turn_started",
		})
		if err != nil {
			t.Fatalf("marshal wakeup data: %v", err)
		}
		return string(encoded)
	}
	if err := validateRaw(t, sch, "max prompt", newEnvelope("chat.cron.wakeup", data(strings.Repeat("x", 16000)))); err != nil {
		t.Errorf("maximum prompt rejected: %v", err)
	}
	if err := validateRaw(t, sch, "oversized prompt", newEnvelope("chat.cron.wakeup", data(strings.Repeat("x", 16001)))); err == nil {
		t.Error("oversized prompt accepted")
	}
}

func TestSchemaCompactionOptionalFields(t *testing.T) {
	t.Parallel()
	sch := atpSchema(t)

	full := newAgentEnvelope("agent.context.compacting", `{"turn_id":"`+validTurnID+`","reason":"tokens","context_tokens":96,"threshold_tokens":90,"window_tokens":180,"threshold":0.5}`)
	if err := validateRaw(t, sch, "full compacting", full); err != nil {
		t.Errorf("full compacting payload rejected: %v", err)
	}
	compacted := newAgentEnvelope("agent.context.compacted", `{"new_context":"c","turn_id":"`+validTurnID+`","context_tokens":96}`)
	if err := validateRaw(t, sch, "full compacted", compacted); err != nil {
		t.Errorf("full compacted payload rejected: %v", err)
	}

	invalid := map[string]string{
		"negative context_tokens": newAgentEnvelope("agent.context.compacting", `{"context_tokens":-1}`),
		"zero window":             newAgentEnvelope("agent.context.compacting", `{"window_tokens":0}`),
		"threshold zero":          newAgentEnvelope("agent.context.compacting", `{"threshold":0}`),
		"threshold above one":     newAgentEnvelope("agent.context.compacting", `{"threshold":1.5}`),
		"unknown field":           newAgentEnvelope("agent.context.compacting", `{"attempt":1}`),
		"compacted negative":      newAgentEnvelope("agent.context.compacted", `{"new_context":"c","context_tokens":-2}`),
	}
	for name, raw := range invalid {
		if err := validateRaw(t, sch, name, raw); err == nil {
			t.Errorf("%s accepted by schema, want rejection", name)
		}
	}
	if err := validateRaw(t, sch, "empty compacting", newAgentEnvelope("agent.context.compacting", `{}`)); err != nil {
		t.Errorf("empty compacting rejected: %v", err)
	}
	if err := validateRaw(t, sch, "minimal compacted", newAgentEnvelope("agent.context.compacted", `{"new_context":"c"}`)); err != nil {
		t.Errorf("minimal compacted rejected: %v", err)
	}
}

func TestSchemaUsageMandatoryAndOptionalFields(t *testing.T) {
	t.Parallel()
	sch := atpSchema(t)

	full := newAgentEnvelope("agent.done", `{"status":"completed","summary":"s","usage":{"input_tokens":1,"output_tokens":2,"cost_usd":0.1,"duration_ms":3,"sprite_ms":4,"sprite_ram_gb_ms":5,"tool_calls":6},"duration_ms":3}`)
	if err := validateRaw(t, sch, "full usage", full); err != nil {
		t.Errorf("full usage rejected: %v", err)
	}
	extended := newAgentEnvelope("agent.done", `{"status":"completed","summary":"s","usage":{"input_tokens":1,"output_tokens":2,"cost_usd":0.1,"duration_ms":3,"future_metric":9},"duration_ms":3}`)
	if err := validateRaw(t, sch, "extended usage", extended); err != nil {
		t.Errorf("extended usage rejected: %v", err)
	}
	invalid := map[string]string{
		"missing duration_ms":         newAgentEnvelope("agent.done", `{"status":"completed","summary":"s","usage":{"input_tokens":1,"output_tokens":2,"cost_usd":0.1},"duration_ms":3}`),
		"negative tokens":             newAgentEnvelope("agent.done", `{"status":"completed","summary":"s","usage":{"input_tokens":-1,"output_tokens":2,"cost_usd":0.1,"duration_ms":3},"duration_ms":3}`),
		"negative cost":               newAgentEnvelope("agent.done", `{"status":"completed","summary":"s","usage":{"input_tokens":1,"output_tokens":2,"cost_usd":-0.1,"duration_ms":3},"duration_ms":3}`),
		"negative tool_calls":         newAgentEnvelope("agent.done", `{"status":"completed","summary":"s","usage":{"input_tokens":1,"output_tokens":2,"cost_usd":0.1,"duration_ms":3,"tool_calls":-1},"duration_ms":3}`),
		"tool.complete missing usage": newAgentEnvelope("agent.tool.complete", `{"call_id":"call_1","result":"r","is_error":false}`),
	}
	for name, raw := range invalid {
		if err := validateRaw(t, sch, name, raw); err == nil {
			t.Errorf("%s accepted by schema, want rejection", name)
		}
	}
}

func TestSchemaEnforcesNonNullTurnIDOnKnownTypes(t *testing.T) {
	t.Parallel()
	sch := atpSchema(t)

	nullTurn := `{"v":3,"id":"` + validEvtID + `","seq":1,"ts":"` + validTS + `","chat_id":"` + validChatID + `","turn_id":null,"agent":null,"type":"turn.started","data":{"turn_id":"` + validTurnID + `","input":"x"}}`
	if err := validateRaw(t, sch, "null turn_id", nullTurn); err == nil {
		t.Error("known turn event with null turn_id accepted, want rejection")
	}
	badTurn := `{"v":3,"id":"` + validEvtID + `","seq":1,"ts":"` + validTS + `","chat_id":"` + validChatID + `","turn_id":"nope","agent":null,"type":"turn.started","data":{"turn_id":"` + validTurnID + `","input":"x"}}`
	if err := validateRaw(t, sch, "malformed turn_id", badTurn); err == nil {
		t.Error("known turn event with malformed turn_id accepted, want rejection")
	}
}

func TestSchemaTurnAnonymizationStarted(t *testing.T) {
	t.Parallel()
	sch := atpSchema(t)
	if err := validateRaw(t, sch, "valid anonymization started", newEnvelope("turn.anonymization.started", `{"turn_id":"`+validTurnID+`"}`)); err != nil {
		t.Errorf("valid anonymization started rejected: %v", err)
	}
	invalid := map[string]string{
		"extra field":             newEnvelope("turn.anonymization.started", `{"turn_id":"`+validTurnID+`","extra":1}`),
		"raw text field":          newEnvelope("turn.anonymization.started", `{"turn_id":"`+validTurnID+`","input":"alice@example.test"}`),
		"dictionary field":        newEnvelope("turn.anonymization.started", `{"turn_id":"`+validTurnID+`","dictionary_delta":{"[EMAIL_1]":"alice@example.test"},"dictionary_revision":2}`),
		"missing turn_id":         newEnvelope("turn.anonymization.started", `{}`),
		"null turn_id value":      newEnvelope("turn.anonymization.started", `{"turn_id":null}`),
		"wrong turn_id type":      newEnvelope("turn.anonymization.started", `{"turn_id":42}`),
		"malformed turn_id value": newEnvelope("turn.anonymization.started", `{"turn_id":"nope"}`),
		"seq zero":                `{"v":3,"id":"` + validEvtID + `","seq":0,"ts":"` + validTS + `","chat_id":"` + validChatID + `","turn_id":"` + validTurnID + `","agent":null,"type":"turn.anonymization.started","data":{"turn_id":"` + validTurnID + `"}}`,
		"null envelope turn":      `{"v":3,"id":"` + validEvtID + `","seq":1,"ts":"` + validTS + `","chat_id":"` + validChatID + `","turn_id":null,"agent":null,"type":"turn.anonymization.started","data":{"turn_id":"` + validTurnID + `"}}`,
		"agent present":           newAgentEnvelope("turn.anonymization.started", `{"turn_id":"`+validTurnID+`"}`),
	}
	for name, raw := range invalid {
		if err := validateRaw(t, sch, name, raw); err == nil {
			t.Errorf("anonymization started %s accepted, want rejection", name)
		}
	}
}

func TestSchemaTurnAnonymizationFinished(t *testing.T) {
	t.Parallel()
	sch := atpSchema(t)
	for _, status := range []string{"succeeded", "failed", "cancelled"} {
		if err := validateRaw(t, sch, "valid anonymization finished "+status, newEnvelope("turn.anonymization.finished", `{"turn_id":"`+validTurnID+`","status":"`+status+`"}`)); err != nil {
			t.Errorf("valid anonymization finished %s rejected: %v", status, err)
		}
	}
	invalid := map[string]string{
		"extra field":             newEnvelope("turn.anonymization.finished", `{"turn_id":"`+validTurnID+`","status":"succeeded","extra":1}`),
		"raw text field":          newEnvelope("turn.anonymization.finished", `{"turn_id":"`+validTurnID+`","status":"succeeded","input":"alice@example.test"}`),
		"dictionary field":        newEnvelope("turn.anonymization.finished", `{"turn_id":"`+validTurnID+`","status":"succeeded","dictionary_delta":{"[EMAIL_1]":"alice@example.test"},"dictionary_revision":2}`),
		"error field":             newEnvelope("turn.anonymization.finished", `{"turn_id":"`+validTurnID+`","status":"failed","error":"boom"}`),
		"missing turn_id":         newEnvelope("turn.anonymization.finished", `{"status":"succeeded"}`),
		"missing status":          newEnvelope("turn.anonymization.finished", `{"turn_id":"`+validTurnID+`"}`),
		"null turn_id value":      newEnvelope("turn.anonymization.finished", `{"turn_id":null,"status":"succeeded"}`),
		"wrong turn_id type":      newEnvelope("turn.anonymization.finished", `{"turn_id":42,"status":"succeeded"}`),
		"malformed turn_id value": newEnvelope("turn.anonymization.finished", `{"turn_id":"nope","status":"succeeded"}`),
		"unknown status":          newEnvelope("turn.anonymization.finished", `{"turn_id":"`+validTurnID+`","status":"unknown"}`),
		"null status":             newEnvelope("turn.anonymization.finished", `{"turn_id":"`+validTurnID+`","status":null}`),
		"wrong status type":       newEnvelope("turn.anonymization.finished", `{"turn_id":"`+validTurnID+`","status":42}`),
		"seq zero":                `{"v":3,"id":"` + validEvtID + `","seq":0,"ts":"` + validTS + `","chat_id":"` + validChatID + `","turn_id":"` + validTurnID + `","agent":null,"type":"turn.anonymization.finished","data":{"turn_id":"` + validTurnID + `","status":"succeeded"}}`,
		"null envelope turn":      `{"v":3,"id":"` + validEvtID + `","seq":1,"ts":"` + validTS + `","chat_id":"` + validChatID + `","turn_id":null,"agent":null,"type":"turn.anonymization.finished","data":{"turn_id":"` + validTurnID + `","status":"succeeded"}}`,
		"agent present":           newAgentEnvelope("turn.anonymization.finished", `{"turn_id":"`+validTurnID+`","status":"succeeded"}`),
	}
	for name, raw := range invalid {
		if err := validateRaw(t, sch, name, raw); err == nil {
			t.Errorf("anonymization finished %s accepted, want rejection", name)
		}
	}
}

func TestSchemaNegativeSpecimens(t *testing.T) {
	t.Parallel()
	sch := atpSchema(t)

	cases := map[string]string{
		"bad version":                       `{"v":4,"id":"` + validEvtID + `","seq":1,"ts":"` + validTS + `","chat_id":"` + validChatID + `","turn_id":"` + validTurnID + `","agent":null,"type":"turn.started","data":{"turn_id":"` + validTurnID + `","input":"x"}}`,
		"bad event id":                      `{"v":3,"id":"evt_nope","seq":1,"ts":"` + validTS + `","chat_id":"` + validChatID + `","turn_id":"` + validTurnID + `","agent":null,"type":"turn.started","data":{"turn_id":"` + validTurnID + `","input":"x"}}`,
		"bad chat id":                       `{"v":3,"id":"` + validEvtID + `","seq":1,"ts":"` + validTS + `","chat_id":"cht_nope","turn_id":"` + validTurnID + `","agent":null,"type":"turn.started","data":{"turn_id":"` + validTurnID + `","input":"x"}}`,
		"bad timestamp":                     `{"v":3,"id":"` + validEvtID + `","seq":1,"ts":"2026-13-45T99:99:99Z","chat_id":"` + validChatID + `","turn_id":"` + validTurnID + `","agent":null,"type":"turn.started","data":{"turn_id":"` + validTurnID + `","input":"x"}}`,
		"seq zero":                          `{"v":3,"id":"` + validEvtID + `","seq":0,"ts":"` + validTS + `","chat_id":"` + validChatID + `","turn_id":"` + validTurnID + `","agent":null,"type":"turn.started","data":{"turn_id":"` + validTurnID + `","input":"x"}}`,
		"negative seq":                      `{"v":3,"id":"` + validEvtID + `","seq":-1,"ts":"` + validTS + `","chat_id":"` + validChatID + `","turn_id":"` + validTurnID + `","agent":null,"type":"turn.started","data":{"turn_id":"` + validTurnID + `","input":"x"}}`,
		"agent on turn":                     `{"v":3,"id":"` + validEvtID + `","seq":1,"ts":"` + validTS + `","chat_id":"` + validChatID + `","turn_id":"` + validTurnID + `","agent":{"instance_id":"` + validAgentID + `","name":"n","role":"member","parent_id":null},"type":"turn.started","data":{"turn_id":"` + validTurnID + `","input":"x"}}`,
		"extra data field":                  `{"v":3,"id":"` + validEvtID + `","seq":1,"ts":"` + validTS + `","chat_id":"` + validChatID + `","turn_id":"` + validTurnID + `","agent":null,"type":"turn.started","data":{"turn_id":"` + validTurnID + `","input":"x","extra":1}}`,
		"turn started invalid source":       newEnvelope("turn.started", `{"turn_id":"`+validTurnID+`","input":"x","source":"system"}`),
		"cron wakeup extra field":           newEnvelope("chat.cron.wakeup", `{"cron_id":"cron_01J5ABCDEFGHJKMNPQRSTVWXYZ","occurrence_id":"occ_01J5ABCDEFGHJKMNPQRSTVWXYZ","scheduled_at":"`+validTS+`","delivered_at":"`+validTS+`","prompt":"wake up","target_mode":"same_chat","dispatch_mode":"turn_started","extra":true}`),
		"cron wakeup blank prompt":          newEnvelope("chat.cron.wakeup", `{"cron_id":"cron_01J5ABCDEFGHJKMNPQRSTVWXYZ","occurrence_id":"occ_01J5ABCDEFGHJKMNPQRSTVWXYZ","scheduled_at":"`+validTS+`","delivered_at":"`+validTS+`","prompt":"   ","target_mode":"same_chat","dispatch_mode":"turn_started"}`),
		"cron wakeup invalid dispatch":      newEnvelope("chat.cron.wakeup", `{"cron_id":"cron_01J5ABCDEFGHJKMNPQRSTVWXYZ","occurrence_id":"occ_01J5ABCDEFGHJKMNPQRSTVWXYZ","scheduled_at":"`+validTS+`","delivered_at":"`+validTS+`","prompt":"wake up","target_mode":"same_chat","dispatch_mode":"injected"}`),
		"cron wakeup bad occurrence id":     newEnvelope("chat.cron.wakeup", `{"cron_id":"cron_01J5ABCDEFGHJKMNPQRSTVWXYZ","occurrence_id":"occ_bad","scheduled_at":"`+validTS+`","delivered_at":"`+validTS+`","prompt":"wake up","target_mode":"same_chat","dispatch_mode":"turn_started"}`),
		"cron wakeup bad scheduled type":    newEnvelope("chat.cron.wakeup", `{"cron_id":"cron_01J5ABCDEFGHJKMNPQRSTVWXYZ","occurrence_id":"occ_01J5ABCDEFGHJKMNPQRSTVWXYZ","scheduled_at":1,"delivered_at":"`+validTS+`","prompt":"wake up","target_mode":"same_chat","dispatch_mode":"turn_started"}`),
		"cron wakeup bad prompt type":       newEnvelope("chat.cron.wakeup", `{"cron_id":"cron_01J5ABCDEFGHJKMNPQRSTVWXYZ","occurrence_id":"occ_01J5ABCDEFGHJKMNPQRSTVWXYZ","scheduled_at":"`+validTS+`","delivered_at":"`+validTS+`","prompt":1,"target_mode":"same_chat","dispatch_mode":"turn_started"}`),
		"cron wakeup bad target mode":       newEnvelope("chat.cron.wakeup", `{"cron_id":"cron_01J5ABCDEFGHJKMNPQRSTVWXYZ","occurrence_id":"occ_01J5ABCDEFGHJKMNPQRSTVWXYZ","scheduled_at":"`+validTS+`","delivered_at":"`+validTS+`","prompt":"wake up","target_mode":"fork","dispatch_mode":"turn_started"}`),
		"cron wakeup with agent":            newAgentEnvelope("chat.cron.wakeup", `{"cron_id":"cron_01J5ABCDEFGHJKMNPQRSTVWXYZ","occurrence_id":"occ_01J5ABCDEFGHJKMNPQRSTVWXYZ","scheduled_at":"`+validTS+`","delivered_at":"`+validTS+`","prompt":"wake up","target_mode":"same_chat","dispatch_mode":"turn_started"}`),
		"cron wakeup null turn":             `{"v":3,"id":"` + validEvtID + `","seq":1,"ts":"` + validTS + `","chat_id":"` + validChatID + `","turn_id":null,"agent":null,"type":"chat.cron.wakeup","data":{"cron_id":"cron_01J5ABCDEFGHJKMNPQRSTVWXYZ","occurrence_id":"occ_01J5ABCDEFGHJKMNPQRSTVWXYZ","scheduled_at":"` + validTS + `","delivered_at":"` + validTS + `","prompt":"wake up","target_mode":"same_chat","dispatch_mode":"turn_started"}}`,
		"cron wakeup missing prompt":        newEnvelope("chat.cron.wakeup", `{"cron_id":"cron_01J5ABCDEFGHJKMNPQRSTVWXYZ","occurrence_id":"occ_01J5ABCDEFGHJKMNPQRSTVWXYZ","scheduled_at":"`+validTS+`","delivered_at":"`+validTS+`","target_mode":"same_chat","dispatch_mode":"turn_started"}`),
		"bad agent instance":                `{"v":3,"id":"` + validEvtID + `","seq":1,"ts":"` + validTS + `","chat_id":"` + validChatID + `","turn_id":"` + validTurnID + `","agent":{"instance_id":"ag_nope","name":"n","role":"member","parent_id":null},"type":"agent.text.delta","data":{"delta":"d"}}`,
		"ping with seq":                     `{"v":3,"id":"` + validEvtID + `","seq":1,"ts":"` + validTS + `","chat_id":"` + validChatID + `","turn_id":null,"agent":null,"type":"ping","data":{}}`,
		"ping with turn":                    `{"v":3,"id":"` + validEvtID + `","seq":0,"ts":"` + validTS + `","chat_id":"` + validChatID + `","turn_id":"` + validTurnID + `","agent":null,"type":"ping","data":{}}`,
		"turn.completed missing chat_usage": newEnvelope("turn.completed", `{"turn_id":"`+validTurnID+`","usage":{"input_tokens":1,"output_tokens":2,"cost_usd":0.1,"duration_ms":3},"cost":0.1,"finish_reason":"stop"}`),
		"chat title empty":                  newEnvelope("chat.title.updated", `{"title":""}`),
		"chat title blank":                  newEnvelope("chat.title.updated", `{"title":"   "}`),
		"chat title newline":                newEnvelope("chat.title.updated", `{"title":"a\nb"}`),
		"chat title too long":               newEnvelope("chat.title.updated", `{"title":"`+strings.Repeat("a", 256)+`"}`),
		"chat title extra field":            newEnvelope("chat.title.updated", `{"title":"a","extra":1}`),
		"chat title with agent":             newAgentEnvelope("chat.title.updated", `{"title":"a"}`),
		"chat title null turn":              `{"v":3,"id":"` + validEvtID + `","seq":1,"ts":"` + validTS + `","chat_id":"` + validChatID + `","turn_id":null,"agent":null,"type":"chat.title.updated","data":{"title":"a"}}`,
	}
	for name, raw := range cases {
		if err := validateRaw(t, sch, name, raw); err == nil {
			t.Errorf("%s accepted by schema, want rejection", name)
		}
	}
}

func TestSchemaBillingNoticeEnvelopesValidate(t *testing.T) {
	t.Parallel()
	sch := atpSchema(t)

	limitReasons := []string{"limit_reached", "limit_insufficient", "limit_reserved"}
	creditReasons := []string{"financial_review_required", "credit_exhausted", "credit_reserved", "credit_insufficient", "credit_unavailable"}
	limitData := func(reason, scope string) string {
		return `{"reason":"` + reason + `","scope":"` + scope + `","currency":"EUR","reset_at":null,"amount":"10.00","remaining":"0.00"}`
	}
	creditData := func(reason string) string {
		return `{"reason":"` + reason + `","scope":"company","currency":"EUR"}`
	}

	positive := map[string]string{
		"limit pre-admission null turn":  `{"v":3,"id":"` + validEvtID + `","seq":1,"ts":"` + validTS + `","chat_id":"` + validChatID + `","turn_id":null,"agent":null,"type":"billing.limit_reached","data":` + limitData("limit_reached", "project") + `}`,
		"limit mid turn":                 newEnvelope("billing.limit_reached", limitData("limit_insufficient", "project")),
		"limit api key scope":            newEnvelope("billing.limit_reached", limitData("limit_reserved", "api_key")),
		"credit pre-admission null turn": `{"v":3,"id":"` + validEvtID + `","seq":1,"ts":"` + validTS + `","chat_id":"` + validChatID + `","turn_id":null,"agent":null,"type":"billing.credit_exhausted","data":` + creditData("credit_exhausted") + `}`,
		"credit mid turn":                newEnvelope("billing.credit_exhausted", creditData("credit_reserved")),
		"credit financial review":        newEnvelope("billing.credit_exhausted", creditData("financial_review_required")),
		"credit credit_insufficient":     newEnvelope("billing.credit_exhausted", creditData("credit_insufficient")),
		"credit credit_unavailable":      newEnvelope("billing.credit_exhausted", creditData("credit_unavailable")),
		"limit limit_reserved":           newEnvelope("billing.limit_reached", limitData("limit_reserved", "project")),
		"limit limit_reached api key":    newEnvelope("billing.limit_reached", limitData("limit_reached", "api_key")),
	}
	for name, raw := range positive {
		if err := validateRaw(t, sch, name, raw); err != nil {
			t.Errorf("billing notice envelope %s rejected by schema: %v", name, err)
		}
	}

	negative := map[string]string{
		"billing event with agent":        newAgentEnvelope("billing.limit_reached", limitData("limit_reached", "project")),
		"billing event without seq":       `{"v":3,"id":"` + validEvtID + `","ts":"` + validTS + `","chat_id":"` + validChatID + `","turn_id":null,"agent":null,"type":"billing.credit_exhausted","data":` + creditData("credit_exhausted") + `}`,
		"billing event bad scope":         newEnvelope("billing.credit_exhausted", `{"reason":"credit_exhausted","scope":"chat","currency":"EUR"}`),
		"billing event unknown reason":    newEnvelope("billing.limit_reached", `{"reason":"wallet_empty","scope":"project","currency":"EUR"}`),
		"billing limit on company scope":  newEnvelope("billing.limit_reached", limitData("limit_reached", "company")),
		"billing credit on project scope": newEnvelope("billing.credit_exhausted", `{"reason":"credit_exhausted","scope":"project","currency":"EUR"}`),
	}
	for name, raw := range negative {
		if err := validateRaw(t, sch, name, raw); err == nil {
			t.Errorf("billing notice envelope %s accepted by schema, want rejection", name)
		}
	}

	for _, reason := range limitReasons {
		if err := validateRaw(t, sch, "limit reason "+reason, newEnvelope("billing.limit_reached", limitData(reason, "project"))); err != nil {
			t.Errorf("limit reason %s rejected: %v", reason, err)
		}
	}
	for _, reason := range creditReasons {
		if err := validateRaw(t, sch, "credit reason "+reason, newEnvelope("billing.credit_exhausted", creditData(reason))); err != nil {
			t.Errorf("credit reason %s rejected: %v", reason, err)
		}
	}
}

func TestEventsSchemaKeepsModelIdentityDescriptionsAndFrozenLegacy(t *testing.T) {
	t.Parallel()
	path, err := eventsSchemaPath()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var schema map[string]any
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	defs, ok := schema["$defs"].(map[string]any)
	if !ok {
		t.Fatal("missing $defs")
	}
	agent, ok := defs["Agent"].(map[string]any)
	if !ok {
		t.Fatal("missing Agent definition")
	}
	agentProperties := agent["properties"].(map[string]any)
	agentModel := agentProperties["model"].(map[string]any)
	if !strings.Contains(agentModel["description"].(string), "Selected logical model id") || !strings.Contains(agentModel["description"].(string), "Internal adapter") {
		t.Fatalf("agent model description = %v", agentModel["description"])
	}
	done, ok := defs["agent.done"].(map[string]any)
	if !ok {
		t.Fatal("missing agent.done definition")
	}
	doneProperties := done["properties"].(map[string]any)
	requested := doneProperties["requested_model"].(map[string]any)
	reported := doneProperties["model"].(map[string]any)
	if !strings.Contains(requested["description"].(string), "Selected logical root model ID") || !strings.Contains(requested["description"].(string), "native-tasks-v1") {
		t.Fatalf("requested_model description = %v", requested["description"])
	}
	if !strings.Contains(reported["description"].(string), "without inventing an observed model") || !strings.Contains(reported["description"].(string), "native-tasks-v1") {
		t.Fatalf("reported model description = %v", reported["description"])
	}
	for _, required := range done["required"].([]any) {
		if required == "requested_model" || required == "model" {
			t.Fatalf("native diagnostics became required: %v", required)
		}
	}
	legacy, err := os.ReadFile(filepath.Join(filepath.Dir(path), "events-v2.json"))
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(legacy)
	if got := hex.EncodeToString(sum[:]); got != "88d41835f88c0cc4ad071b06ed4623882c6b64144baf312c4a095504c98cd7d6" {
		t.Fatalf("events-v2.json hash changed: %s", got)
	}
}

func TestSchemaAllowsUnknownDottedType(t *testing.T) {
	t.Parallel()
	sch := atpSchema(t)

	unknown := `{"v":3,"id":"` + validEvtID + `","seq":7,"ts":"` + validTS + `","chat_id":"` + validChatID + `","turn_id":null,"agent":null,"type":"future.event","data":{"anything":[1,2,3]}}`
	if err := validateRaw(t, sch, "unknown type", unknown); err != nil {
		t.Errorf("unknown dotted type rejected: %v", err)
	}
	unknownWithTurn := `{"v":3,"id":"` + validEvtID + `","seq":7,"ts":"` + validTS + `","chat_id":"` + validChatID + `","turn_id":"` + validTurnID + `","agent":null,"type":"future.event","data":{}}`
	if err := validateRaw(t, sch, "unknown type with turn", unknownWithTurn); err != nil {
		t.Errorf("unknown dotted type with turn rejected: %v", err)
	}
}
