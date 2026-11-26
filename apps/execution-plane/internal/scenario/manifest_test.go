package scenario

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

const minimalManifestJSON = `{"version":1,"turns":[{"message":"hello","lanes":[{"id":"main","purpose":"orchestrator","steps":[{}]}]}]}`

func minimalManifestFixture() Scenario {
	return Scenario{Version: 1, Turns: []Turn{{Message: "hello", Lanes: []Lane{{ID: "main", Purpose: PurposeOrchestrator, Steps: []Step{{}}}}}}}
}

func manifestWithStep(step string) string {
	return strings.Replace(minimalManifestJSON, `"steps":[{}]`, `"steps":[`+step+`]`, 1)
}

func TestParseManifestJSONAndYAML(t *testing.T) {
	t.Parallel()
	jsonDocument := `{"version":1,"name":"two lanes","turns":[{"message":"hello","lanes":[{"id":"main","purpose":"orchestrator","steps":[{"expect":{"model":"provider/model","tools":["delegate_task"],"messages":[{"role":"user","contains":"hello"},{"role":"tool","tool_call_id":"tool_1","equals":""}]},"chunks":["hello ","world"],"tool_calls":[{"id":"tool_1","name":"delegate_task","arguments":{"prompt":"work","number":9007199254740993,"nullable":null,"enabled":true,"ratio":1.25,"items":[1,"two"]}}],"delay_ms":20,"wait_for":"release"},{"error":{"status":503,"message":"retry"}}]},{"id":"child","purpose":"subagent","agent":"researcher","prompt":"work","steps":[{"chunks":["done"]}]}]}]}`
	yamlDocument := `version: 1
name: two lanes
turns:
  - message: hello
    lanes:
      - id: main
        purpose: orchestrator
        steps:
          - expect:
              model: provider/model
              tools: [delegate_task]
              messages:
                - role: user
                  contains: hello
                - role: tool
                  tool_call_id: tool_1
                  equals: ""
            chunks: ["hello ", world]
            tool_calls:
              - id: tool_1
                name: delegate_task
                arguments:
                  prompt: work
                  number: 9007199254740993
                  nullable: null
                  enabled: true
                  ratio: 1.25
                  items: [1, two]
            delay_ms: 20
            wait_for: release
          - error:
              status: 503
              message: retry
      - id: child
        purpose: subagent
        agent: researcher
        prompt: work
        steps:
          - chunks: [done]
`
	fromJSON, err := Parse([]byte(jsonDocument))
	if err != nil {
		t.Fatal(err)
	}
	fromYAML, err := Parse([]byte(yamlDocument))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(fromJSON, fromYAML) {
		t.Fatalf("JSON and YAML differ:\n%+v\n%+v", fromJSON, fromYAML)
	}
	if !bytes.Contains(fromJSON.Turns[0].Lanes[0].Steps[0].ToolCalls[0].Arguments, []byte(`9007199254740993`)) {
		t.Fatal("integer precision was lost")
	}
	if fromJSON.Turns[0].Lanes[0].Steps[0].Expect.Messages[1].Equals == nil {
		t.Fatal("explicit empty string matcher was lost")
	}
}

func TestParseManifestPreservesJSONNumbers(t *testing.T) {
	t.Parallel()
	raw := manifestWithStep(`{"tool_calls":[{"id":"a","name":"read","arguments":{"huge":1e1000,"negative_zero":-0,"decimal":1.0}}]}`)
	scenario, err := Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	arguments := string(scenario.Turns[0].Lanes[0].Steps[0].ToolCalls[0].Arguments)
	for _, number := range []string{`"huge":1e1000`, `"negative_zero":-0`, `"decimal":1.0`} {
		if !strings.Contains(arguments, number) {
			t.Fatalf("arguments lost numeric representation %s: %s", number, arguments)
		}
	}
}

func TestParseManifestRejectsInvalidDocuments(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"empty":                        "",
		"whitespace":                   "  \n",
		"comment only":                 "# empty\n",
		"invalid UTF-8":                string([]byte{0xff}),
		"oversized":                    strings.Repeat(" ", MaxManifestBytes+1),
		"malformed JSON":               `{"version":1,}`,
		"trailing JSON":                minimalManifestJSON + ` {}`,
		"malformed YAML":               "version: [\n",
		"trailing YAML":                "version: 1\n...\ntrailing",
		"multiple YAML documents":      minimalManifestJSON + "\n---\n{}",
		"trailing empty YAML document": "---\nversion: 1\n---\n",
		"root scalar":                  "hello",
		"root array":                   "[]",
		"root null":                    "null",
		"empty object":                 "{}",
		"duplicate JSON key":           strings.Replace(minimalManifestJSON, `"version":1`, `"version":1,"version":1`, 1),
		"escaped duplicate JSON key":   strings.Replace(minimalManifestJSON, `"version":1`, `"version":1,"\u0076ersion":1`, 1),
		"duplicate YAML key":           "version: 1\nversion: 1",
		"duplicate nested argument":    manifestWithStep(`{"tool_calls":[{"id":"a","name":"read","arguments":{"x":1,"x":2}}]}`),
		"numeric YAML key":             "1: value",
		"complex YAML key":             "? [a, b]\n: value",
		"anchor":                       "version: &version 1\nturns: []",
		"alias":                        "version: 1\nname: *missing",
		"merge key":                    "version: 1\n<<: {turns: []}",
		"explicit tag":                 "version: !!int 1\nturns: []",
		"tagged key":                   "!!str version: 1",
		"custom tag":                   "version: !custom 1\nturns: []",
		"timestamp":                    "version: 1\nname: 2026-10-17\nturns: []",
		"NaN":                          "version: .nan\nturns: []",
		"infinity":                     "version: .inf\nturns: []",
		"hexadecimal":                  "version: 0x1\nturns: []",
		"underscored number":           "version: 1_0\nturns: []",
		"unknown root field":           strings.Replace(minimalManifestJSON, `"version":1`, `"version":1,"unknown":true`, 1),
		"case-insensitive field":       strings.Replace(minimalManifestJSON, `"version"`, `"Version"`, 1),
		"wrong version string":         strings.Replace(minimalManifestJSON, `"version":1`, `"version":"1"`, 1),
		"wrong version boolean":        strings.Replace(minimalManifestJSON, `"version":1`, `"version":true`, 1),
		"float version":                strings.Replace(minimalManifestJSON, `"version":1`, `"version":1.0`, 1),
		"exponent version":             strings.Replace(minimalManifestJSON, `"version":1`, `"version":1e0`, 1),
		"huge integer version":         strings.Replace(minimalManifestJSON, `"version":1`, `"version":999999999999999999999999999999`, 1),
		"unsupported version":          strings.Replace(minimalManifestJSON, `"version":1`, `"version":2`, 1),
		"null name":                    strings.Replace(minimalManifestJSON, `"version":1`, `"version":1,"name":null`, 1),
		"turns not array":              `{"version":1,"turns":{}}`,
		"null turns":                   `{"version":1,"turns":null}`,
		"empty turns":                  `{"version":1,"turns":[]}`,
		"null turn":                    `{"version":1,"turns":[null]}`,
		"missing turn message":         strings.Replace(minimalManifestJSON, `"message":"hello",`, ``, 1),
		"wrong message type":           strings.Replace(minimalManifestJSON, `"message":"hello"`, `"message":42`, 1),
		"null message":                 strings.Replace(minimalManifestJSON, `"message":"hello"`, `"message":null`, 1),
		"unknown turn field":           strings.Replace(minimalManifestJSON, `"message":"hello"`, `"message":"hello","unexpected":0`, 1),
		"unknown lane field":           strings.Replace(minimalManifestJSON, `"id":"main"`, `"id":"main","unknown":0`, 1),
		"null lane":                    `{"version":1,"turns":[{"message":"hello","lanes":[null]}]}`,
		"missing steps":                strings.Replace(minimalManifestJSON, `,"steps":[{}]`, ``, 1),
		"unknown step field":           manifestWithStep(`{"unknown":true}`),
		"null step":                    manifestWithStep(`null`),
		"string step":                  manifestWithStep(`"hello"`),
		"null expect":                  manifestWithStep(`{"expect":null}`),
		"wrong expect type":            manifestWithStep(`{"expect":[]}`),
		"unknown expectation":          manifestWithStep(`{"expect":{"unknown":true}}`),
		"null tools":                   manifestWithStep(`{"expect":{"tools":null}}`),
		"wrong tool type":              manifestWithStep(`{"expect":{"tools":[42]}}`),
		"unknown message matcher":      manifestWithStep(`{"expect":{"messages":[{"role":"user","unknown":true}]}}`),
		"null contains":                manifestWithStep(`{"expect":{"messages":[{"contains":null}]}}`),
		"wrong contains":               manifestWithStep(`{"expect":{"messages":[{"contains":42}]}}`),
		"null equals":                  manifestWithStep(`{"expect":{"messages":[{"equals":null}]}}`),
		"null chunks":                  manifestWithStep(`{"chunks":null}`),
		"null chunk":                   manifestWithStep(`{"chunks":[null]}`),
		"wrong chunks type":            manifestWithStep(`{"chunks":"hello"}`),
		"overflowing numeric chunk":    manifestWithStep(`{"chunks":[1e1000]}`),
		"wrong chunk type":             manifestWithStep(`{"chunks":[false]}`),
		"null delay":                   manifestWithStep(`{"delay_ms":null}`),
		"float delay":                  manifestWithStep(`{"delay_ms":0.5}`),
		"null barrier":                 manifestWithStep(`{"wait_for":null}`),
		"null calls":                   manifestWithStep(`{"tool_calls":null}`),
		"missing arguments":            manifestWithStep(`{"tool_calls":[{"id":"a","name":"read"}]}`),
		"null arguments":               manifestWithStep(`{"tool_calls":[{"id":"a","name":"read","arguments":null}]}`),
		"array arguments":              manifestWithStep(`{"tool_calls":[{"id":"a","name":"read","arguments":[]}]}`),
		"string arguments":             manifestWithStep(`{"tool_calls":[{"id":"a","name":"read","arguments":"{}"}]}`),
		"unknown tool field":           manifestWithStep(`{"tool_calls":[{"id":"a","name":"read","arguments":{},"unknown":0}]}`),
		"null error":                   manifestWithStep(`{"error":null}`),
		"missing error status":         manifestWithStep(`{"error":{"message":"failure"}}`),
		"missing error message":        manifestWithStep(`{"error":{"status":503}}`),
		"unknown error field":          manifestWithStep(`{"error":{"status":503,"message":"failure","retry":true}}`),
		"deep arguments":               manifestWithStep(`{"tool_calls":[{"id":"a","name":"read","arguments":{"x":` + strings.Repeat(`[`, 65) + `0` + strings.Repeat(`]`, 65) + `}}]}`),
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			value, err := Parse([]byte(raw))
			if !errors.Is(err, ErrInvalid) {
				t.Fatalf("Parse error = %v, want ErrInvalid", err)
			}
			if !reflect.DeepEqual(value, Scenario{}) {
				t.Fatalf("invalid input returned partial scenario: %+v", value)
			}
		})
	}
}

func TestValidateManifestRejectsInvalidTypedScenarios(t *testing.T) {
	t.Parallel()
	cases := map[string]func(*Scenario){
		"version":         func(s *Scenario) { s.Version = 2 },
		"name bytes":      func(s *Scenario) { s.Name = strings.Repeat("n", 257) },
		"name NUL":        func(s *Scenario) { s.Name = "bad\x00name" },
		"name UTF-8":      func(s *Scenario) { s.Name = string([]byte{0xff}) },
		"missing turns":   func(s *Scenario) { s.Turns = nil },
		"too many turns":  func(s *Scenario) { s.Turns = make([]Turn, 33) },
		"blank message":   func(s *Scenario) { s.Turns[0].Message = " \t\n" },
		"message bytes":   func(s *Scenario) { s.Turns[0].Message = strings.Repeat("m", 65537) },
		"missing lanes":   func(s *Scenario) { s.Turns[0].Lanes = nil },
		"too many lanes":  func(s *Scenario) { s.Turns[0].Lanes = make([]Lane, 33) },
		"empty lane ID":   func(s *Scenario) { s.Turns[0].Lanes[0].ID = "" },
		"bad lane ID":     func(s *Scenario) { s.Turns[0].Lanes[0].ID = "space id" },
		"long lane ID":    func(s *Scenario) { s.Turns[0].Lanes[0].ID = strings.Repeat("i", 129) },
		"unknown purpose": func(s *Scenario) { s.Turns[0].Lanes[0].Purpose = "worker" },
		"long agent":      func(s *Scenario) { s.Turns[0].Lanes[0].Agent = strings.Repeat("a", 129) },
		"long prompt":     func(s *Scenario) { s.Turns[0].Lanes[0].Prompt = strings.Repeat("p", 65537) },
		"missing steps":   func(s *Scenario) { s.Turns[0].Lanes[0].Steps = nil },
		"too many steps":  func(s *Scenario) { s.Turns[0].Lanes[0].Steps = make([]Step, 129) },
		"missing parent":  func(s *Scenario) { s.Turns[0].Lanes[0].Purpose = PurposeTitle },
		"duplicate lane":  func(s *Scenario) { s.Turns[0].Lanes = append(s.Turns[0].Lanes, s.Turns[0].Lanes[0]) },
		"distinct parent selectors": func(s *Scenario) {
			s.Turns[0].Lanes[0].Agent = "one"
			lane := s.Turns[0].Lanes[0]
			lane.ID, lane.Agent = "other", "two"
			s.Turns[0].Lanes = append(s.Turns[0].Lanes, lane)
		},
		"duplicate parent": func(s *Scenario) {
			lane := s.Turns[0].Lanes[0]
			lane.ID = "other"
			s.Turns[0].Lanes = append(s.Turns[0].Lanes, lane)
		},
		"too many total steps": func(s *Scenario) {
			s.Turns[0].Lanes[0].Steps = make([]Step, 128)
			s.Turns = append(s.Turns, make([]Turn, 8)...)
			for i := 1; i < len(s.Turns); i++ {
				s.Turns[i] = s.Turns[0]
			}
		},
		"oversized content": func(s *Scenario) {
			s.Turns[0].Message = strings.Repeat("m", 65536)
			for i := 1; i < 17; i++ {
				s.Turns = append(s.Turns, s.Turns[0])
			}
		},
		"oversized encoded manifest": func(s *Scenario) {
			s.Turns[0].Message = strings.Repeat("\"", 65536)
			for i := 1; i < 9; i++ {
				s.Turns = append(s.Turns, s.Turns[0])
			}
		},
		"oversized expectations": func(s *Scenario) {
			content := strings.Repeat("m", 65536)
			messages := make([]MessageExpectation, 17)
			for i := range messages {
				messages[i].Contains = &content
			}
			s.Turns[0].Lanes[0].Steps[0].Expect = &Expectation{Messages: messages}
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			scenario := minimalManifestFixture()
			mutate(&scenario)
			if err := Validate(scenario); !errors.Is(err, ErrInvalid) {
				t.Fatalf("Validate error = %v", err)
			}
		})
	}
}

func TestValidateManifestRejectsInvalidSteps(t *testing.T) {
	t.Parallel()
	empty := ""
	longText := strings.Repeat("x", 65537)
	call := ToolCall{ID: "call", Name: "read", Arguments: json.RawMessage(`{}`)}
	cases := map[string]Step{
		"negative delay":             {DelayMS: -1},
		"long delay":                 {DelayMS: 60001},
		"bad barrier":                {WaitFor: "wait for"},
		"long barrier":               {WaitFor: strings.Repeat("w", 129)},
		"too many chunks":            {Chunks: make([]string, 129)},
		"too many calls":             {ToolCalls: make([]ToolCall, 129)},
		"long chunk":                 {Chunks: []string{longText}},
		"bad chunk":                  {Chunks: []string{"\x00"}},
		"output limit":               {Chunks: repeatManifestString(strings.Repeat("x", 65536), 17)},
		"invalid tool ID":            {ToolCalls: []ToolCall{{ID: "!", Name: "read", Arguments: json.RawMessage(`{}`)}}},
		"invalid tool name":          {ToolCalls: []ToolCall{{ID: "call", Name: "read file", Arguments: json.RawMessage(`{}`)}}},
		"duplicate tool IDs":         {ToolCalls: []ToolCall{call, call}},
		"empty arguments":            {ToolCalls: []ToolCall{{ID: "call", Name: "read"}}},
		"malformed arguments":        {ToolCalls: []ToolCall{{ID: "call", Name: "read", Arguments: json.RawMessage(`{"x":}`)}}},
		"null arguments":             {ToolCalls: []ToolCall{{ID: "call", Name: "read", Arguments: json.RawMessage(`null`)}}},
		"array arguments":            {ToolCalls: []ToolCall{{ID: "call", Name: "read", Arguments: json.RawMessage(`[]`)}}},
		"duplicate argument fields":  {ToolCalls: []ToolCall{{ID: "call", Name: "read", Arguments: json.RawMessage(`{"x":1,"x":2}`)}}},
		"invalid argument UTF-8":     {ToolCalls: []ToolCall{{ID: "call", Name: "read", Arguments: json.RawMessage{'{', '"', 'x', '"', ':', '"', 0xff, '"', '}'}}}},
		"large arguments":            {ToolCalls: []ToolCall{{ID: "call", Name: "read", Arguments: json.RawMessage(`{"x":"` + longText + `"}`)}}},
		"error low status":           {Error: &ScriptError{Status: 399, Message: "failure"}},
		"error high status":          {Error: &ScriptError{Status: 600, Message: "failure"}},
		"error blank message":        {Error: &ScriptError{Status: 500}},
		"error long message":         {Error: &ScriptError{Status: 500, Message: strings.Repeat("m", 4097)}},
		"long model":                 {Expect: &Expectation{Model: strings.Repeat("m", 257)}},
		"too many tools":             {Expect: &Expectation{Tools: make([]string, 129)}},
		"too many messages":          {Expect: &Expectation{Messages: make([]MessageExpectation, 129)}},
		"invalid tool expectation":   {Expect: &Expectation{Tools: []string{""}}},
		"duplicate tool expectation": {Expect: &Expectation{Tools: []string{"read", "read"}}},
		"invalid role":               {Expect: &Expectation{Messages: []MessageExpectation{{Role: "developer"}}}},
		"invalid tool call matcher":  {Expect: &Expectation{Messages: []MessageExpectation{{ToolCallID: "invalid id"}}}},
		"conflicting text matchers":  {Expect: &Expectation{Messages: []MessageExpectation{{Contains: &empty, Equals: &empty}}}},
		"empty message matcher":      {Expect: &Expectation{Messages: []MessageExpectation{{}}}},
		"long contains matcher":      {Expect: &Expectation{Messages: []MessageExpectation{{Contains: &longText}}}},
		"long equals matcher":        {Expect: &Expectation{Messages: []MessageExpectation{{Equals: &longText}}}},
	}
	for name, step := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			scenario := minimalManifestFixture()
			scenario.Turns[0].Lanes[0].Steps[0] = step
			if err := Validate(scenario); !errors.Is(err, ErrInvalid) {
				t.Fatalf("Validate error = %v", err)
			}
		})
	}
}

func TestManifestSelectorsAreUnambiguous(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, firstAgent, firstPrompt, secondAgent, secondPrompt string
		valid                                                    bool
	}{
		{"different agents", "one", "", "two", "", true},
		{"different prompts", "one", "task one", "one", "task two", true},
		{"different prompts wildcard agents", "", "task one", "", "task two", true},
		{"identical selectors", "one", "task", "one", "task", false},
		{"agent wildcard", "", "task", "one", "task", false},
		{"prompt wildcard", "one", "", "one", "task", false},
		{"crossed wildcards", "one", "", "", "task", false},
		{"both wildcard", "", "", "", "", false},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			scenario := minimalManifestFixture()
			scenario.Turns[0].Lanes = append(scenario.Turns[0].Lanes,
				Lane{ID: "child-one", Purpose: PurposeSubagent, Agent: test.firstAgent, Prompt: test.firstPrompt, Steps: []Step{{}}},
				Lane{ID: "child-two", Purpose: PurposeSubagent, Agent: test.secondAgent, Prompt: test.secondPrompt, Steps: []Step{{}}})
			err := Validate(scenario)
			if (err == nil) != test.valid {
				t.Fatalf("Validate error = %v, want valid %v", err, test.valid)
			}
		})
	}
}

func TestManifestToolCallIDsAreUniquePerTurn(t *testing.T) {
	t.Parallel()
	call := ToolCall{ID: "call", Name: "read", Arguments: json.RawMessage(`{}`)}
	scenario := minimalManifestFixture()
	scenario.Turns[0].Lanes[0].Steps = []Step{{ToolCalls: []ToolCall{call}}, {ToolCalls: []ToolCall{call}}}
	if err := Validate(scenario); !errors.Is(err, ErrInvalid) {
		t.Fatalf("duplicate across steps = %v", err)
	}
	scenario.Turns[0].Lanes[0].Steps = scenario.Turns[0].Lanes[0].Steps[:1]
	child := Lane{ID: "child", Purpose: PurposeSubagent, Steps: []Step{{ToolCalls: []ToolCall{call}}}}
	scenario.Turns[0].Lanes = append(scenario.Turns[0].Lanes, child)
	if err := Validate(scenario); !errors.Is(err, ErrInvalid) {
		t.Fatalf("duplicate across lanes = %v", err)
	}
	scenario.Turns[0].Lanes = scenario.Turns[0].Lanes[:1]
	scenario.Turns = append(scenario.Turns, scenario.Turns[0])
	if err := Validate(scenario); err != nil {
		t.Fatalf("duplicate across separate turns = %v", err)
	}
}

func TestManifestAcceptedBoundaries(t *testing.T) {
	t.Parallel()
	cases := map[string]func(*Scenario){
		"optional empty values": func(s *Scenario) { s.Turns[0].Lanes[0].Steps[0] = Step{Expect: &Expectation{}, Chunks: []string{""}} },
		"parent selectors": func(s *Scenario) {
			s.Turns[0].Lanes[0].Agent = "coordinator"
			s.Turns[0].Lanes[0].Prompt = "hello"
		},
		"max name":    func(s *Scenario) { s.Name = strings.Repeat("n", 256) },
		"max message": func(s *Scenario) { s.Turns[0].Message = strings.Repeat("m", 65536) },
		"max lane ID": func(s *Scenario) { s.Turns[0].Lanes[0].ID = strings.Repeat("i", 128) },
		"max turns": func(s *Scenario) {
			for len(s.Turns) < 32 {
				s.Turns = append(s.Turns, s.Turns[0])
			}
		},
		"max lanes": func(s *Scenario) {
			for i := 1; i < 32; i++ {
				s.Turns[0].Lanes = append(s.Turns[0].Lanes, Lane{ID: fmt.Sprintf("lane-%d", i), Purpose: PurposeSubagent, Agent: fmt.Sprintf("agent-%d", i), Steps: []Step{{}}})
			}
		},
		"max steps": func(s *Scenario) { s.Turns[0].Lanes[0].Steps = make([]Step, 128) },
		"max total steps": func(s *Scenario) {
			s.Turns[0].Lanes[0].Steps = make([]Step, 128)
			for len(s.Turns) < 8 {
				s.Turns = append(s.Turns, s.Turns[0])
			}
		},
		"max chunks":      func(s *Scenario) { s.Turns[0].Lanes[0].Steps[0].Chunks = make([]string, 128) },
		"max chunk bytes": func(s *Scenario) { s.Turns[0].Lanes[0].Steps[0].Chunks = []string{strings.Repeat("x", 65536)} },
		"max barrier":     func(s *Scenario) { s.Turns[0].Lanes[0].Steps[0].WaitFor = strings.Repeat("w", 128) },
		"max delay":       func(s *Scenario) { s.Turns[0].Lanes[0].Steps[0].DelayMS = 60000 },
		"error bounds": func(s *Scenario) {
			s.Turns[0].Lanes[0].Steps = []Step{{Error: &ScriptError{Status: 400, Message: "failure"}}, {Error: &ScriptError{Status: 599, Message: strings.Repeat("e", 4096)}}}
		},
		"all purposes": func(s *Scenario) {
			for _, purpose := range []string{PurposeSubagent, PurposeTitle, PurposeCompaction} {
				s.Turns[0].Lanes = append(s.Turns[0].Lanes, Lane{ID: purpose, Purpose: purpose, Steps: []Step{{}}})
			}
		},
		"role matchers": func(s *Scenario) {
			s.Turns[0].Lanes[0].Steps[0].Expect = &Expectation{Messages: []MessageExpectation{{Role: "system"}, {Role: "user"}, {Role: "assistant"}, {Role: "tool"}, {ToolCallID: "call"}}}
		},
		"empty exact match": func(s *Scenario) {
			empty := ""
			s.Turns[0].Lanes[0].Steps[0].Expect = &Expectation{Messages: []MessageExpectation{{Equals: &empty}}}
		},
		"multi-byte text": func(s *Scenario) { s.Turns[0].Message = "Ciao 世界" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			scenario := minimalManifestFixture()
			mutate(&scenario)
			if err := Validate(scenario); err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(scenario)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := Parse(raw); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func manifestContractSchema(t *testing.T) *jsonschema.Schema {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate schema")
	}
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(file), "..", "..", "..", "..", "packages", "contracts", "scenario.json"))
	if err != nil {
		t.Fatal(err)
	}
	document, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	compiler := jsonschema.NewCompiler()
	if err := compiler.AddResource("scenario.json", document); err != nil {
		t.Fatal(err)
	}
	schema, err := compiler.Compile("scenario.json")
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

func TestManifestSchema(t *testing.T) {
	t.Parallel()
	schema := manifestContractSchema(t)
	cases := []struct {
		name, raw string
		valid     bool
	}{
		{"minimal", minimalManifestJSON, true},
		{"combined", manifestWithStep(`{"chunks":["hello"],"wait_for":"hold","delay_ms":100,"tool_calls":[{"id":"a","name":"read","arguments":{"x":null}}],"error":{"status":500,"message":"failure"},"expect":{"model":"provider/model","tools":["read"],"messages":[{"role":"user","contains":"hello"},{"equals":""}]}}`), true},
		{"null", manifestWithStep(`{"expect":null}`), false},
		{"unknown", manifestWithStep(`{"extra":true}`), false},
		{"tool array", manifestWithStep(`{"tool_calls":[{"id":"a","name":"read","arguments":[]}]}`), false},
		{"bad delay", manifestWithStep(`{"delay_ms":60001}`), false},
		{"bad status", manifestWithStep(`{"error":{"status":200,"message":"bad"}}`), false},
		{"empty matcher", manifestWithStep(`{"expect":{"messages":[{}]}}`), false},
		{"empty role matcher", manifestWithStep(`{"expect":{"messages":[{"role":""}]}}`), false},
		{"conflicting matcher", manifestWithStep(`{"expect":{"messages":[{"equals":"a","contains":"b"}]}}`), false},
		{"no parent", strings.Replace(minimalManifestJSON, `"orchestrator"`, `"subagent"`, 1), false},
		{"parent selector", strings.Replace(minimalManifestJSON, `"purpose":"orchestrator"`, `"purpose":"orchestrator","agent":"coordinator","prompt":"hello"`, 1), true},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			value, err := jsonschema.UnmarshalJSON(strings.NewReader(test.raw))
			if err != nil {
				t.Fatal(err)
			}
			err = schema.Validate(value)
			if (err == nil) != test.valid {
				t.Fatalf("schema error = %v, want valid %v", err, test.valid)
			}
		})
	}
}

func TestScenarioExamplesMatchManifestContract(t *testing.T) {
	t.Parallel()
	schema := manifestContractSchema(t)
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate scenario examples")
	}
	pattern := filepath.Join(filepath.Dir(file), "..", "..", "..", "..", "examples", "scenarios", "*")
	paths, err := filepath.Glob(pattern)
	if err != nil || len(paths) == 0 {
		t.Fatalf("locate scenario examples: paths=%v error=%v", paths, err)
	}
	for _, path := range paths {
		t.Run(filepath.Base(path), func(t *testing.T) {
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := Parse(raw); err != nil {
				t.Fatalf("example parser validation: %v", err)
			}
			value, err := decodeManifestDocument(raw)
			if err != nil {
				t.Fatal(err)
			}
			encoded, err := json.Marshal(value)
			if err != nil {
				t.Fatal(err)
			}
			document, err := jsonschema.UnmarshalJSON(bytes.NewReader(encoded))
			if err != nil {
				t.Fatal(err)
			}
			if err := schema.Validate(document); err != nil {
				t.Fatalf("example schema validation: %v", err)
			}
		})
	}
}

func TestParseManifestDeterministicErrors(t *testing.T) {
	t.Parallel()
	raw := manifestWithStep(`{"expect":{"model":false,"tools":42},"chunks":null}`)
	_, first := Parse([]byte(raw))
	for range 20 {
		_, err := Parse([]byte(raw))
		if err.Error() != first.Error() {
			t.Fatalf("error changed: %v versus %v", first, err)
		}
	}
}

func FuzzParseManifest(f *testing.F) {
	for _, seed := range []string{minimalManifestJSON, "version: 1\nturns: []", manifestWithStep(`{"chunks":["hello"]}`), "null", ""} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		scenario, err := Parse(raw)
		if err != nil {
			if !errors.Is(err, ErrInvalid) {
				t.Fatalf("unexpected error: %v", err)
			}
			return
		}
		if err := Validate(scenario); err != nil {
			t.Fatalf("parsed scenario fails validation: %v", err)
		}
	})
}

func repeatManifestString(value string, count int) []string {
	values := make([]string, count)
	for i := range values {
		values[i] = value
	}
	return values
}
