package atp

import (
	"github.com/santhosh-tekuri/jsonschema/v6"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestImmutableLegacyNumericAndCurrentNullableCosts(t *testing.T) {
	path, err := eventsSchemaPath()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(path), "events-v2.json"))
	if err != nil {
		t.Fatal(err)
	}
	var legacy any
	legacy, err = jsonschema.UnmarshalJSON(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	compiler := jsonschema.NewCompiler()
	compiler.AssertFormat()
	if err = compiler.AddResource("atp://legacy", legacy); err != nil {
		t.Fatal(err)
	}
	legacySchema, err := compiler.Compile("atp://legacy#/$defs/Event")
	if err != nil {
		t.Fatal(err)
	}
	usage := `{"input_tokens":1,"output_tokens":2,"cost_usd":0,"duration_ms":10,"sprite_ms":0,"sprite_ram_gb_ms":0,"tool_calls":0}`
	cases := map[string]string{
		"agent.done":          newAgentEnvelope("agent.done", `{"status":"completed","summary":"done","usage":`+usage+`,"duration_ms":10}`),
		"agent.tool.complete": newAgentEnvelope("agent.tool.complete", `{"call_id":"call_1","result":"done","is_error":false,"usage":`+usage+`}`),
		"turn.completed":      newEnvelope("turn.completed", `{"turn_id":"`+validTurnID+`","usage":`+usage+`,"cost":0,"chat_usage":`+usage+`,"chat_cost":0,"finish_reason":"stop"}`),
		"turn.cancelled":      newEnvelope("turn.cancelled", `{"turn_id":"`+validTurnID+`","usage":`+usage+`,"cost":0,"chat_usage":`+usage+`,"chat_cost":0,"reason":"user_cancelled"}`),
		"turn.failed":         newEnvelope("turn.failed", `{"turn_id":"`+validTurnID+`","usage":`+usage+`,"cost":0,"chat_usage":`+usage+`,"chat_cost":0,"code":"provider_error","message":"failed"}`),
	}
	for name, current := range cases {
		t.Run(name, func(t *testing.T) {
			legacy := strings.Replace(current, `"v":3`, `"v":2`, 1)
			if err := validateRaw(t, legacySchema, name, legacy); err != nil {
				t.Fatal("numeric legacy rejected", err)
			}
			if err := validateRaw(t, atpSchema(t), name, current); err != nil {
				t.Fatal("numeric current rejected", err)
			}
			for _, field := range []string{"cost_usd", "cost", "chat_cost"} {
				target := `"` + field + `":0`
				if !strings.Contains(current, target) {
					continue
				}
				missing := strings.ReplaceAll(current, target, `"`+field+`":null`)
				if err := validateRaw(t, atpSchema(t), name, missing); err != nil {
					t.Fatal("current unknown rejected", field, err)
				}
				if err := validateRaw(t, legacySchema, name, strings.Replace(missing, `"v":3`, `"v":2`, 1)); err == nil {
					t.Fatal("legacy null accepted", field)
				}
			}
			if err := validateRaw(t, legacySchema, name, current); err == nil {
				t.Fatal("v3 accepted under legacy schema")
			}
			if err := validateRaw(t, atpSchema(t), name, legacy); err == nil {
				t.Fatal("legacy implicitly upgraded by current schema")
			}
		})
	}
}
