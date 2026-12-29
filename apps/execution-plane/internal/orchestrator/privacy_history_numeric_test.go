package orchestrator

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
)

const numericHistoryFirstInput = "List contracts, counterparties and documents, then fiscal year 2026"
const numericHistorySecondInput = "Fiscal year 2026 limit 1, chart Alfa 10 Beta 20"

func numericHistoryAnalyzer(_ context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
	switch text {
	case numericHistoryFirstInput:
		return strings.ReplaceAll(text, "2026", "[BUILDINGNUM_1]"), map[string]string{"[BUILDINGNUM_1]": "2026"}, nil
	case numericHistorySecondInput:
		return "Fiscal year [BUILDINGNUM_1] limit [AMOUNT_1], chart Alfa [AMOUNT_2] Beta [AMOUNT_3]", map[string]string{"[AMOUNT_1]": "1", "[AMOUNT_2]": "10", "[AMOUNT_3]": "20"}, nil
	}
	if isAllDigitsText(text) {
		for k, v := range dictionary {
			if v == text {
				return k, nil, nil
			}
		}
		return text, nil, nil
	}
	return displayBoundaryAnalyzer{}.Analyze(context.Background(), text, dictionary)
}

// Exact offline-compiled .67 BudgetMind projected manifest schemas, no user data.
func historyNumericFixtureTools(t *testing.T) []Tool {
	t.Helper()
	raw, err := os.ReadFile("testdata/budgetmind_history_numeric_schemas.json")
	if err != nil {
		t.Fatal(err)
	}
	var schemas map[string]map[string]any
	if err = json.Unmarshal(raw, &schemas); err != nil {
		t.Fatal(err)
	}
	keys := []string{"list_contracts", "list_company_counterparties", "list_company_documents", "check_company_financial_statements", "render_chart", "get_company_document", "get_counterparty_info", "list_movements", "find_contract_references", "get_document_contract_context"}
	tools := make([]Tool, 0, len(keys))
	for _, name := range keys {
		tools = append(tools, Tool{Name: name, Kind: ToolKindClient, Parameters: schemas[name]})
	}
	return tools
}

type numericHistorySigner struct {
	real     clienttools.RequestSigner
	mu       sync.Mutex
	payloads []string
}

func (s *numericHistorySigner) Sign(ctx context.Context, payload []byte) (string, string, error) {
	s.mu.Lock()
	s.payloads = append(s.payloads, string(payload))
	s.mu.Unlock()
	return s.real.Sign(ctx, payload)
}
func (s *numericHistorySigner) verify(t *testing.T, pk ed25519.PublicKey, proof map[string]any, tool string) {
	t.Helper()
	sig, err := base64.RawURLEncoding.DecodeString(proof["sig"].(string))
	if err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, raw := range s.payloads {
		if ed25519.Verify(pk, []byte(raw), sig) {
			if !strings.Contains(raw, tool) {
				t.Fatal("wrong signed tool")
			}
			return
		}
	}
	t.Fatal("signature did not match a signed payload")
}

func TestHistoricalNumericFullSignedMix(t *testing.T) {
	testNumericFullSignedMix(t, historyNumericFixtureTools(t), false)
}

func TestExpandedNumericFullSignedMix(t *testing.T) {
	testNumericFullSignedMix(t, expandedNumericFixtureTools(t), true)
}

func expandedNumericFixtureTools(t *testing.T) []Tool {
	t.Helper()
	raw, err := os.ReadFile("testdata/budgetmind_expanded_numeric_schemas.json")
	if err != nil {
		t.Fatal(err)
	}
	var schemas map[string]map[string]any
	if err = json.Unmarshal(raw, &schemas); err != nil {
		t.Fatal(err)
	}
	tools := historyNumericFixtureTools(t)
	for i := range tools {
		if schema, ok := schemas[tools[i].Name]; ok {
			tools[i].Parameters = schema
			delete(schemas, tools[i].Name)
		}
	}
	if len(schemas) != 0 {
		t.Fatal("unexpected expanded schema fixture")
	}
	return tools
}

func testNumericFullSignedMix(t *testing.T, tools []Tool, expanded bool) {
	service, err := pii.NewService(pagingAnalyzerFunc(numericHistoryAnalyzer), newPrivacyTestStore())
	if err != nil {
		t.Fatal(err)
	}
	team := testTeam(nil, member("researcher", nil))
	defs := []clienttools.Definition{}
	for _, tool := range tools {
		team.Orchestrator.ExternalToolsEnabled = append(team.Orchestrator.ExternalToolsEnabled, ToolSpec{Name: tool.Name})
		def := clientToolDef(tool.Name, time.Second)
		def.Parameters, err = json.Marshal(tool.Parameters)
		if err != nil {
			t.Fatal(err)
		}
		defs = append(defs, def)
	}
	pk, sk, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	run := func(turn *pii.Turn, history []Message, proposals []ToolCall, wants map[string]string) ([]Message, []providerCall, bool) {
		t.Helper()
		provider := newFakeProvider([]providerHandler{respondUsage("", 10, 20, proposals...), respond("verified result")}, nil)
		rt := newTestRuntime(&fakeResolver{team: team}, provider)
		rt.SetClientToolsRegistry(&fakeClientToolsRegistry{defs: defs})
		signer := &numericHistorySigner{real: clienttools.NewSigner(pagingFixtureKey{private: sk})}
		broker := clienttools.NewForegroundBroker(signer, "cht_1", turn.Claim().TurnID)
		req := testRequest("cht_1", history...)
		req.ProjectID = trustProjectA
		req.CompletionID, req.Anonymize, req.PrivacyTurn, req.ClientTools = turn.Claim().TurnID, true, turn, broker
		persisted := cloneMessages(history)
		req.HistoryAppend = func(msgs []Message) { persisted = append(persisted, cloneMessages(msgs)...) }
		var events EventBuffer
		type result struct {
			completion Completion
			err        error
		}
		done := make(chan result, 1)
		go func() { c, e := rt.ExecuteTurn(context.Background(), req, &events); done <- result{c, e} }()
		seen := map[string]bool{}
		deadline := time.After(5 * time.Second)
		tick := time.NewTicker(time.Millisecond)
		defer tick.Stop()
		for len(seen) < len(wants) {
			select {
			case completed := <-done:
				t.Errorf("turn ended before all signed requests: status=%s failure=%v", completed.completion.Status, completed.err)
				return persisted, provider.ParentCalls(), false
			case <-deadline:
				t.Fatal("signed request missing")
			case <-tick.C:
				for _, event := range events.Events() {
					if event.Type != EventAgentToolRequest {
						continue
					}
					id := event.Payload["call_id"].(string)
					if seen[id] {
						continue
					}
					name := event.Payload["tool_name"].(string)
					want, ok := wants[name]
					if !ok {
						t.Fatal("historical tool was re-executed or unexpected tool")
					}
					raw, _ := json.Marshal(event.Payload["args"])
					if string(raw) != want {
						t.Fatalf("signed request mismatch %s: %s vs %s", name, raw, want)
					}
					signature := event.Payload["signature"].(map[string]any)
					signer.verify(t, pk, signature, name)
					signer.verify(t, pk, signature["scoped"].(map[string]any), name)
					if err := broker.Resolve(id, `{"status":"ok"}`, false); err != nil {
						t.Fatal(err)
					}
					seen[id] = true
				}
			}
		}
		select {
		case completed := <-done:
			if completed.err != nil || completed.completion.Status != StatusSucceeded {
				t.Errorf("turn failed status=%s failure=%v", completed.completion.Status, completed.err)
				return persisted, provider.ParentCalls(), false
			}
		case <-deadline:
			t.Fatal("turn timeout")
		}
		if count := len(eventsOfType(events.Events(), EventAgentToolRequest)); count != len(wants) {
			t.Fatal("historical call replayed")
		}
		return persisted, provider.ParentCalls(), true
	}
	first := historyPagingTurn(t, service, "cmpl_1")
	messages, err := historyPagingPreflight(first, []Message{testUser(numericHistoryFirstInput)}, tools...)
	if err != nil {
		t.Fatal(err)
	}
	firstCalls := []ToolCall{clientToolCall("call_1", tools[0].Name, `{"limit":2,"offset":1}`), clientToolCall("call_2", tools[1].Name, `{"limit":2}`), clientToolCall("call_3", tools[2].Name, `{"limit":2,"offset":1}`), clientToolCall("call_4", tools[3].Name, `{"fiscal_year":"[BUILDINGNUM_1]","limit":1}`)}
	wants := map[string]string{}
	for _, call := range firstCalls {
		wants[call.Name] = call.Arguments
	}
	persisted, _, ok := run(first, messages, firstCalls, wants)
	if !ok {
		t.Fatal("first mix fixture must succeed")
	}
	history := historyPagingRoundTrip(t, persisted)
	second := historyPagingTurn(t, service, "cmpl_2")
	preflight, err := historyPagingPreflight(second, append(cloneMessages(history), testUser(numericHistorySecondInput)), tools...)
	if err != nil {
		t.Fatal("second preflight must succeed", err)
	}
	if second.Dictionary()["[AMOUNT_1]"] != "1" {
		t.Fatal("new user input did not extend dictionary")
	}
	chartArgs := `{"version":"1","type":"bar","title":"Comparison","labels":["Alfa","Beta"],"datasets":[{"label":"Comparison","values":["10","20"]}]}`
	secondCalls := []ToolCall{clientToolCall("call_5", tools[3].Name, `{"fiscal_year":"[BUILDINGNUM_1]","limit":"1"}`), clientToolCall("call_6", tools[4].Name, chartArgs)}
	secondPersisted, providerCalls, ok := run(second, preflight, secondCalls, map[string]string{tools[3].Name: `{"fiscal_year":"[BUILDINGNUM_1]","limit":"[AMOUNT_1]"}`, tools[4].Name: `{"datasets":[{"label":"Comparison","values":["[AMOUNT_2]","[AMOUNT_3]"]}],"labels":["Alfa","Beta"],"title":"Comparison","type":"bar","version":"[AMOUNT_1]"}`})
	if ok {
		if len(providerCalls) != 2 {
			t.Fatal("unexpected provider count")
		}
		found := false
		for _, m := range providerCalls[0].messages {
			for _, call := range m.ToolCalls {
				if call.Name == tools[3].Name {
					found = true
					if call.Arguments != `{"fiscal_year":"[BUILDINGNUM_1]","limit":"[AMOUNT_1]"}` {
						t.Fatal("historical fiscal limit leaked")
					}
				}
			}
		}
		if !found {
			t.Fatal("fiscal evidence dropped")
		}
	}
	// Recover from a failed second turn whose newly learned dictionary was persisted.
	third := historyPagingTurn(t, service, "cmpl_3")
	thirdHistory, err := historyPagingPreflight(third, append(cloneMessages(history), testUser("Fiscal year [BUILDINGNUM_1] limit [AMOUNT_1], chart Alfa [AMOUNT_2] Beta [AMOUNT_3]"), testUser("read PDF")), tools...)
	if err != nil {
		t.Errorf("third history preflight failed: %v", err)
	} else {
		document := `{"document_id":"doc_01abcdfghjkmnpqrstvwxyz12345"}`
		run(third, thirdHistory, []ToolCall{clientToolCall("call_7", tools[5].Name, document)}, map[string]string{tools[5].Name: document})
	}
	if ok {
		fourth := historyPagingTurn(t, service, "cmpl_4")
		fourthHistory, err := historyPagingPreflight(fourth, append(historyPagingRoundTrip(t, secondPersisted), testUser("repeat list")), tools...)
		if err != nil {
			t.Fatal("completed mixed turn history failed", err)
		}
		run(fourth, fourthHistory, []ToolCall{clientToolCall("call_8", tools[0].Name, `{"limit":"2","offset":"1"}`)}, map[string]string{tools[0].Name: `{"limit":"2","offset":"[AMOUNT_1]"}`})
	}
	// Current signed numeric batch, independently of any persisted history.
	fifth := historyPagingTurn(t, service, "cmpl_5")
	current, err := historyPagingPreflight(fifth, []Message{testUser("current numeric batch")}, tools...)
	if err != nil {
		t.Fatal(err)
	}
	currentCalls := []ToolCall{
		clientToolCall("call_9", tools[0].Name, `{"limit":2,"offset":1}`),
		clientToolCall("call_10", tools[1].Name, `{"limit":2}`),
		clientToolCall("call_11", tools[2].Name, `{"limit":2,"offset":1}`),
		clientToolCall("call_12", tools[3].Name, `{"fiscal_year":2026,"limit":1}`),
		clientToolCall("call_13", tools[4].Name, `{"version":1,"type":"bar","title":"Comparison","labels":["Alfa","Beta"],"datasets":[{"label":"Comparison","values":[10,20]}]}`),
	}
	currentWants := map[string]string{
		tools[0].Name: `{"limit":2,"offset":"[AMOUNT_1]"}`,
		tools[1].Name: `{"limit":2}`,
		tools[2].Name: `{"limit":2,"offset":"[AMOUNT_1]"}`,
		tools[3].Name: `{"fiscal_year":"[BUILDINGNUM_1]","limit":"[AMOUNT_1]"}`,
		tools[4].Name: `{"datasets":[{"label":"Comparison","values":["[AMOUNT_2]","[AMOUNT_3]"]}],"labels":["Alfa","Beta"],"title":"Comparison","type":"bar","version":"[AMOUNT_1]"}`,
	}
	if expanded {
		currentCalls[1].Arguments = `{"limit":1,"offset":1}`
		currentWants[tools[1].Name] = `{"limit":"[AMOUNT_1]","offset":"[AMOUNT_1]"}`
		currentCalls = append(currentCalls,
			clientToolCall("call_14", "get_counterparty_info", `{"name":"Din Din","limit":1,"history_limit":1,"history_offset":1}`),
			clientToolCall("call_15", "list_movements", `{"contract_id":"ctr_01abcdfghjkmnpqrstvwxyz12345","limit":1,"offset":1}`),
		)
		currentWants["get_counterparty_info"] = `{"history_limit":"[AMOUNT_1]","history_offset":"[AMOUNT_1]","limit":"[AMOUNT_1]","name":"[ORG_1]"}`
		currentWants["list_movements"] = `{"contract_id":"ctr_01abcdfghjkmnpqrstvwxyz12345","limit":"[AMOUNT_1]","offset":"[AMOUNT_1]"}`
	}
	run(fifth, current, currentCalls, currentWants)
	if expanded {
		ageAnalyzer := pagingAnalyzerFunc(func(ctx context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
			if text == "1" {
				if dictionary["[AGE_1]"] == "1" {
					return "[AGE_1]", nil, nil
				}
				return "[AGE_1]", map[string]string{"[AGE_1]": "1"}, nil
			}
			return text, nil, nil
		})
		ageService, err := pii.NewService(ageAnalyzer, newPrivacyTestStore())
		if err != nil {
			t.Fatal(err)
		}
		ageTurn := historyPagingTurn(t, ageService, "cmpl_age")
		ageInput, err := historyPagingPreflight(ageTurn, []Message{testUser("chart with age classified version")}, tools...)
		if err != nil {
			t.Fatal(err)
		}
		run(ageTurn, ageInput, []ToolCall{
			clientToolCall("call_age1", "render_chart", `{"version":1,"type":"bar","title":"A","labels":["A"],"datasets":[{"label":"A","values":[10]}]}`),
			clientToolCall("call_age2", "list_contracts", `{"limit":1,"offset":1}`),
			clientToolCall("call_age3", "list_company_documents", `{"limit":1,"offset":1}`),
			clientToolCall("call_age4", "list_company_counterparties", `{"limit":1,"offset":1}`),
			clientToolCall("call_age5", "get_counterparty_info", `{"name":"X","history_limit":1,"limit":1,"offset":1,"history_offset":1}`),
			clientToolCall("call_age6", "list_movements", `{"contract_id":"X","limit":1,"offset":1}`),
			clientToolCall("call_age7", "check_company_financial_statements", `{"fiscal_year":2026,"limit":1,"offset":1}`),
		}, map[string]string{
			"render_chart":                       `{"datasets":[{"label":"A","values":[10]}],"labels":["A"],"title":"A","type":"bar","version":"[AGE_1]"}`,
			"list_contracts":                     `{"limit":"[AGE_1]","offset":"[AGE_1]"}`,
			"list_company_documents":             `{"limit":"[AGE_1]","offset":"[AGE_1]"}`,
			"list_company_counterparties":        `{"limit":"[AGE_1]","offset":"[AGE_1]"}`,
			"get_counterparty_info":              `{"history_limit":"[AGE_1]","history_offset":"[AGE_1]","limit":"[AGE_1]","name":"X","offset":"[AGE_1]"}`,
			"list_movements":                     `{"contract_id":"X","limit":"[AGE_1]","offset":"[AGE_1]"}`,
			"check_company_financial_statements": `{"fiscal_year":2026,"limit":"[AGE_1]","offset":"[AGE_1]"}`,
		})
	}
}

func TestHistoricalNumericAuditedManifestAndClosedShapes(t *testing.T) {
	tools := historyNumericFixtureTools(t)
	for _, tool := range tools {
		if tool.Name == "get_company_document" {
			if offeredHistoricalNumeric(tool.Name, tools) {
				t.Fatal("ID-only tool marked")
			}
			continue
		}
		if !offeredHistoricalNumeric(tool.Name, tools) {
			t.Fatalf("actual projected .67 schema not matched: %s", tool.Name)
		}
	}
	for _, test := range []struct {
		name, args string
		ok         bool
	}{
		{"check_company_financial_statements", `{"fiscal_year":2026,"limit":100,"offset":200000}`, true},
		{"check_company_financial_statements", `{"limit":101,"offset":2}`, false},
		{"check_company_financial_statements", `{"limit":2,"fiscal_year":2101}`, false},
		{"check_company_financial_statements", `{"limit":2,"statement_id":2}`, false},
		{"get_counterparty_info", `{"name":"Din Din","history_limit":50,"history_offset":999999}`, true},
		{"get_counterparty_info", `{"name":"Din Din","limit":2,"counterparty_id":"conflict"}`, false},
		{"get_counterparty_info", `{"limit":2}`, false},
		{"get_counterparty_info", `{"name":"Din Din","history_limit":51,"limit":2}`, false},
		{"list_movements", `{"contract_id":"ctr_01abcdfghjkmnpqrstvwxyz12345","limit":50,"offset":100000,"date_from":"2026-01-01"}`, true},
		{"list_movements", `{"limit":2}`, false},
		{"list_movements", `{"contract_id":"safe","limit":2,"offset":100001}`, false},
		{"list_movements", `{"contract_id":"safe","date_from":2,"limit":2}`, false},
		{"find_contract_references", `{"query":"Din Din","limit":25,"offset":100000}`, true},
		{"find_contract_references", `{"query":2,"limit":2}`, false},
		{"get_document_contract_context", `{"query":"Din Din","limit":25,"offset":10000}`, true},
		{"get_document_contract_context", `{"limit":2,"offset":10001}`, false},
		{"get_company_document", `{"document_id":2}`, false},
		{"create_contract_from_document", `{"limit":2}`, false},
		{"unknown", `{"limit":2}`, false},
	} {
		t.Run(test.name+test.args, func(t *testing.T) {
			turn := newProtocolTurn(t, displayBoundaryAnalyzer{}, trustProjectA)
			result, err := historyPagingPreflight(turn, closedPagingHistory(test.name, test.args), tools...)
			if !test.ok {
				if result != nil || !errors.Is(err, pii.ErrUnsupportedJSON) {
					t.Fatalf("unproved history escaped: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			call := result[0].ToolCalls[0]
			if !call.historicalNumeric || call.protectedPaging || !call.clientCorrelation.valid(turn, call.ID) || strings.Contains(call.Arguments, "Din Din") {
				t.Fatal("historical proof or text protection missing")
			}
			if !strings.Contains(call.Arguments, "[AMOUNT_") {
				t.Fatal("verified numeric token missing")
			}
			if out, err := prepareToolDispatch(context.Background(), turn, []ToolCall{call}); out != nil || !errors.Is(err, ErrPrivacyBoundary) {
				t.Fatal("historical replay permitted", err)
			}
		})
	}
}

func TestHistoricalNumericFiscalAndChartExactCategoryAndPath(t *testing.T) {
	tools := historyNumericFixtureTools(t)
	// Values are PII data, not controls: each goes through the analyzer and an
	// exact original check. A current user request is not used
	// to reauthorize a completed historical invocation.
	analyzer := pagingAnalyzerFunc(func(ctx context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
		replacements := map[string]string{"1": "[AMOUNT_1]", "2026": "[BUILDINGNUM_1]", "10.50": "[AGE_1]", "20": "[AMOUNT_2]"}
		if token, ok := replacements[text]; ok {
			if dictionary[token] == text {
				return token, nil, nil
			}
			return token, map[string]string{token: text}, nil
		}
		return displayBoundaryAnalyzer{}.Analyze(ctx, text, dictionary)
	})
	turn := newProtocolTurn(t, analyzer, trustProjectA)
	fiscal, err := historyPagingPreflight(turn, closedPagingHistory("check_company_financial_statements", `{"fiscal_year":2026,"limit":1}`), tools...)
	if err != nil {
		t.Fatal(err)
	}
	if fiscal[0].ToolCalls[0].Arguments != `{"fiscal_year":"[BUILDINGNUM_1]","limit":"[AMOUNT_1]"}` {
		t.Fatal("fiscal scoped year and limit not retained")
	}
	chartRaw := `{"version":1,"type":"bar","title":"Din Din","labels":["Alfa","Beta"],"datasets":[{"label":"Din Din","values":[10.50,20]}]}`
	chart, err := historyPagingPreflight(turn, closedPagingHistory("render_chart", chartRaw), tools...)
	if err != nil {
		t.Fatal(err)
	}
	got := chart[0].ToolCalls[0].Arguments
	want := `{"datasets":[{"label":"[ORG_1]","values":["[AGE_1]","[AMOUNT_2]"]}],"labels":["Alfa","Beta"],"title":"[ORG_1]","type":"bar","version":"[AMOUNT_1]"}`
	if got != want {
		t.Fatalf("historical chart changed meaning or leaked raw values: %s", got)
	}
	if turn.Dictionary()["[AGE_1]"] != "10.50" || turn.Dictionary()["[BUILDINGNUM_1]"] != "2026" {
		t.Fatal("exact mapping lost")
	}
	for _, invalid := range []string{
		`{"version":1,"type":"bar","title":2,"labels":["A"],"datasets":[{"label":"A","values":[20]}]}`,
		`{"version":1,"type":"bar","title":"A","labels":["A"],"datasets":[{"label":"A","values":[20,2]}]}`,
		`{"version":1,"type":"bar","title":"A","labels":["A"],"datasets":[{"label":"A","values":[20],"other":2}]}`,
		`{"version":1,"type":"bar","title":"A","labels":["A"],"datasets":[{"label":"A","values":[1000000000001]}]}`,
		`{"version":1,"type":"bar","title":"A","labels":["A"],"datasets":[{"label":"A","values":["[BUILDINGNUM_999]"]}]}`,
		`{"version":2,"type":"bar","title":"A","labels":["A"],"datasets":[{"label":"A","values":[20]}]}`,
	} {
		if out, err := historyPagingPreflight(turn, closedPagingHistory("render_chart", invalid), tools...); out != nil || err == nil {
			t.Fatal("invalid chart gained numerical projection")
		}
	}
	for _, test := range []struct{ name, args, raw, token string }{
		{"check_company_financial_statements", `{"fiscal_year":2026}`, "2026", "[AGE_1]"},
		{"render_chart", `{"version":1,"type":"bar","title":"A","labels":["A"],"datasets":[{"label":"A","values":[20]}]}`, "20", "[BUILDINGNUM_1]"},
		{"render_chart", `{"version":1,"type":"bar","title":"A","labels":["A"],"datasets":[{"label":"A","values":[20]}]}`, "1", "[AGE_1]"},
	} {
		t.Run(test.name+test.token, func(t *testing.T) {
			analyzer := pagingAnalyzerFunc(func(ctx context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
				if text == test.raw {
					if dictionary[test.token] == test.raw {
						return test.token, nil, nil
					}
					return test.token, map[string]string{test.token: test.raw}, nil
				}
				return text, nil, nil
			})
			turn := newProtocolTurn(t, analyzer, trustProjectA)
			out, err := historyPagingPreflight(turn, closedPagingHistory(test.name, test.args), tools...)
			if err != nil || !strings.Contains(out[0].ToolCalls[0].Arguments, test.token) {
				t.Fatal("closed evidence did not retain exact authoritative category", err)
			}
			// This broader category is historical evidence only. A matching
			// current proposal still cannot dispatch it under the old schema.
			current, _, err := validateAssistantMessageForDisplayDetailed(context.Background(), turn, nil, tools, AssistantMessage{ToolCalls: []ToolCall{{ID: "call_fixture", Name: test.name, Arguments: test.args}}})
			if err != nil {
				t.Fatal(err)
			}
			if got, err := prepareToolDispatch(context.Background(), turn, current.ToolCalls); got != nil || !errors.Is(err, ErrPrivacyBoundary) {
				t.Fatal("current schema category widened", err)
			}
		})
	}
}

func TestHistoricalNumericRegistryProofIsScopedAndOptional(t *testing.T) {
	tools := historyNumericFixtureTools(t)
	name := "list_company_counterparties"
	current := newProtocolTurn(t, displayBoundaryAnalyzer{}, trustProjectA)
	ctx := pii.WithTurn(context.Background(), current)
	history := closedPagingHistory(name, `{"limit":2}`)
	for _, mutate := range []func([]Tool) []Tool{
		func([]Tool) []Tool { return nil },
		func(tools []Tool) []Tool { return append(tools, tools[1]) },
		func(tools []Tool) []Tool { tools[1].Kind = ToolKindServer; return tools },
		func(tools []Tool) []Tool { tools[1].Parameters["additionalProperties"] = true; return tools },
		func(tools []Tool) []Tool {
			tools[1].Parameters["properties"].(map[string]any)["limit"] = map[string]any{"type": "integer", "maximum": 100}
			return tools
		},
		func(tools []Tool) []Tool {
			tools[1].Parameters["properties"].(map[string]any)["query"] = map[string]any{"type": "integer"}
			return tools
		},
	} {
		registered := mutate(historyNumericFixtureTools(t))
		rekeyed, err := RekeyProtectedHistoryCorrelations(current, history, registered...)
		if err != nil {
			t.Fatal("registry mismatch became rekey failure", err)
		}
		if rekeyed[0].ToolCalls[0].historicalNumeric {
			t.Fatal("registry mismatch conferred typed proof")
		}
		if _, err = ProtectMessage(ctx, current, rekeyed[0]); !errors.Is(err, pii.ErrUnsupportedJSON) {
			t.Fatal("registry mismatch did not fail generic protection", err)
		}
	}
	for _, name := range []string{"check_company_financial_statements", "render_chart"} {
		mismatched := historyNumericFixtureTools(t)
		for i := range mismatched {
			if mismatched[i].Name == name {
				p := mismatched[i].Parameters["properties"].(map[string]any)
				field := "fiscal_year"
				if name == "render_chart" {
					field = "version"
				}
				p[field].(map[string]any)["anyOf"].([]any)[1].(map[string]any)["pattern"] = ".*"
			}
		}
		if offeredHistoricalNumeric(name, mismatched) {
			t.Fatal("altered lexical schema gained historical proof")
		}
	}
	rt := NewRuntime(nil, nil, subagent.Config{})
	rt.SetClientToolsRegistry(&fakeClientToolsRegistry{err: errors.New("fixture unavailable")})
	rekeyed, err := rt.RekeyProtectedHistory(ctx, current, history)
	if err != nil || rekeyed[0].ToolCalls[0].historicalNumeric {
		t.Fatal("registry outage changed base preflight", err)
	}
	def := clientToolDef(name, time.Second)
	def.Parameters, _ = json.Marshal(tools[1].Parameters)
	reg := &fakeProjectClientToolsRegistry{defsByProject: map[string][]clienttools.Definition{trustProjectB: {def}}}
	rt.SetClientToolsRegistry(reg)
	rekeyed, err = rt.RekeyProtectedHistory(ctx, current, history)
	if err != nil || rekeyed[0].ToolCalls[0].historicalNumeric {
		t.Fatal("other project registry proof accepted")
	}
	if got := reg.seenProjects(); len(got) != 1 || got[0] != trustProjectA {
		t.Fatal("registry not scoped to current turn")
	}
	unknownHistory := closedPagingHistory("unknown", `{"limit":2}`)
	if _, err = rt.RekeyProtectedHistory(ctx, current, unknownHistory); err != nil {
		t.Fatal(err)
	}
	if len(reg.seenProjects()) != 1 {
		t.Fatal("unrelated history caused registry load")
	}
}

func TestCurrentLexicalNumericScopeAndCategory(t *testing.T) {
	ctx := context.Background()
	fixtures := historyNumericFixtureTools(t)
	for _, tool := range fixtures {
		want := tool.Name == "check_company_financial_statements" || tool.Name == "render_chart"
		if offeredLiveLexicalNumeric(tool.Name, fixtures) != want {
			t.Fatalf("unexpected current lexical tool %s", tool.Name)
		}
	}
	const fiscal = "check_company_financial_statements"
	rewrite := pagingAnalyzerFunc(func(ctx context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
		for raw, token := range map[string]string{"2026": "[BUILDINGNUM_1]", "1": "[AMOUNT_1]", "10.50": "[AGE_1]"} {
			if text == raw {
				if dictionary[token] == raw {
					return token, nil, nil
				}
				return token, map[string]string{token: raw}, nil
			}
		}
		return displayBoundaryAnalyzer{}.Analyze(ctx, text, dictionary)
	})
	makeCall := func(t *testing.T, turn *pii.Turn, name, args string, tools []Tool) ToolCall {
		t.Helper()
		message, _, err := validateAssistantMessageForDisplayDetailed(ctx, turn, nil, tools, AssistantMessage{ToolCalls: []ToolCall{{ID: "call_fixture", Name: name, Arguments: args}}})
		if err != nil {
			t.Fatal(err)
		}
		return message.ToolCalls[0]
	}
	turn := newProtocolTurn(t, rewrite, trustProjectA)
	call := makeCall(t, turn, fiscal, `{"fiscal_year":2026,"limit":1}`, fixtures)
	if !call.protectedLexicalNumeric {
		t.Fatal("current schema mark absent")
	}
	out, err := prepareToolDispatch(ctx, turn, []ToolCall{call})
	if err != nil || out[0].Arguments != `{"fiscal_year":"[BUILDINGNUM_1]","limit":"[AMOUNT_1]"}` {
		t.Fatal("current verified lexical tokens not preserved", err)
	}
	chart := makeCall(t, turn, "render_chart", `{"version":1,"type":"bar","title":"Din Din","labels":["Alfa"],"datasets":[{"label":"Din Din","values":[10.50]}]}`, fixtures)
	out, err = prepareToolDispatch(ctx, turn, []ToolCall{chart})
	if err != nil || out[0].Arguments != `{"datasets":[{"label":"[ORG_1]","values":["[AGE_1]"]}],"labels":["Alfa"],"title":"[ORG_1]","type":"bar","version":"[AMOUNT_1]"}` {
		t.Fatal("chart privacy mapping wrong", err)
	}
	for _, invalid := range []struct{ name, args string }{
		{fiscal, `{"fiscal_year":"[AGE_1]","limit":1}`},
		{fiscal, `{"limit":"[AMOUNT_99]"}`},
		{fiscal, `{"limit":101}`},
		{fiscal, `{"statement_id":1,"limit":1}`},
		{fiscal, `{"extra":1,"limit":1}`},
		{"render_chart", `{"version":1,"type":"bar","title":"A","labels":["A"],"datasets":[{"label":"A","values":["[BUILDINGNUM_1]"]}]}`},
		{"render_chart", `{"version":2,"type":"bar","title":"A","labels":["A"],"datasets":[{"label":"A","values":[1]}]}`},
		{"render_chart", `{"version":1,"type":"bar","title":"A","labels":["A"],"datasets":[{"label":"A","values":[1],"extra":1}]}`},
		{"list_company_counterparties", `{"limit":1}`},
	} {
		proposal := makeCall(t, turn, invalid.name, invalid.args, fixtures)
		if got, err := prepareToolDispatch(ctx, turn, []ToolCall{proposal}); got != nil || !errors.Is(err, ErrPrivacyBoundary) {
			t.Fatalf("invalid current tool accepted: %s %v", invalid.name, err)
		}
	}
	foreign := newProtocolTurn(t, rewrite, trustProjectB)
	if got, err := prepareToolDispatch(ctx, foreign, []ToolCall{call}); got != nil || !errors.Is(err, ErrPrivacyBoundary) {
		t.Fatal("foreign current mark accepted", err)
	}
	for _, mutate := range []func([]Tool) []Tool{
		func([]Tool) []Tool { return nil },
		func(ts []Tool) []Tool { return append(ts, ts[3]) },
		func(ts []Tool) []Tool { ts[3].Kind = ToolKindServer; return ts },
		func(ts []Tool) []Tool { ts[3].Parameters["additionalProperties"] = true; return ts },
		func(ts []Tool) []Tool {
			ts[3].Parameters["properties"].(map[string]any)["fiscal_year"].(map[string]any)["anyOf"].([]any)[1].(map[string]any)["pattern"] = ".*"
			return ts
		},
	} {
		proposal := makeCall(t, turn, fiscal, `{"fiscal_year":2026,"limit":1}`, mutate(historyNumericFixtureTools(t)))
		if proposal.protectedLexicalNumeric {
			t.Fatal("mismatched registration marked")
		}
		if got, err := prepareToolDispatch(ctx, turn, []ToolCall{proposal}); got != nil || !errors.Is(err, ErrPrivacyBoundary) {
			t.Fatal("mismatched registry bypassed PII", err)
		}
	}
	badAnalyzer := pagingAnalyzerFunc(func(ctx context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
		if text == "2026" {
			return "[AGE_2]", map[string]string{"[AGE_2]": "2026"}, nil
		}
		return text, nil, nil
	})
	badTurn := newProtocolTurn(t, badAnalyzer, trustProjectA)
	badCall := makeCall(t, badTurn, fiscal, `{"fiscal_year":2026}`, fixtures)
	if out, err := prepareToolDispatch(ctx, badTurn, []ToolCall{badCall}); out != nil || !errors.Is(err, ErrPrivacyBoundary) {
		t.Fatal("rewritten wrong category accepted", err)
	}
}

func TestExpandedNumericProfileScopeAndLegacyHistory(t *testing.T) {
	ctx := context.Background()
	fixtures := expandedNumericFixtureTools(t)
	for _, tool := range fixtures {
		want := legacyNumericSchema
		switch tool.Name {
		case "list_contracts", "list_company_documents", "list_company_counterparties", "get_counterparty_info", "list_movements", "check_company_financial_statements", "render_chart":
			want = expandedNumericSchema
		case "get_company_document":
			want = noNumericSchema
		}
		if profile := offeredNumericProfile(tool.Name, fixtures); profile != want {
			t.Fatalf("incorrect exact manifest generation: %s %d", tool.Name, profile)
		}
	}
	analyzer := pagingAnalyzerFunc(func(ctx context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
		for raw, token := range map[string]string{"1": "[AGE_1]", "2": "[AMOUNT_1]", "10": "[AGE_2]"} {
			if text == raw {
				if dictionary[token] == raw {
					return token, nil, nil
				}
				return token, map[string]string{token: raw}, nil
			}
		}
		return text, nil, nil
	})
	turn := newProtocolTurn(t, analyzer, trustProjectA)
	if _, err := turn.Text(ctx, "1"); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ name, args, want string }{
		{"list_company_counterparties", `{"limit":2}`, `{"limit":"[AMOUNT_1]"}`},
		{"get_counterparty_info", `{"name":"X","history_limit":2}`, `{"history_limit":"[AMOUNT_1]","name":"X"}`},
		{"list_movements", `{"contract_id":"X","limit":2}`, `{"contract_id":"X","limit":"[AMOUNT_1]"}`},
		{"render_chart", `{"version":1,"type":"bar","title":"A","labels":["A"],"datasets":[{"label":"A","values":[10]}]}`, `{"datasets":[{"label":"A","values":["[AGE_2]"]}],"labels":["A"],"title":"A","type":"bar","version":"[AGE_1]"}`},
		{"list_contracts", `{"limit":1}`, `{"limit":"[AGE_1]"}`},
		{"list_company_documents", `{"offset":1}`, `{"offset":"[AGE_1]"}`},
		{"check_company_financial_statements", `{"limit":1}`, `{"limit":"[AGE_1]"}`},
	} {
		// These are closed legacy raw-number pairs. The new exact registration
		// protects old evidence without executing it or conferring live mark.
		out, err := historyPagingPreflight(turn, closedPagingHistory(test.name, test.args), fixtures...)
		if err != nil {
			t.Fatal(err)
		}
		c := out[0].ToolCalls[0]
		if c.numericSchema != expandedNumericSchema || !c.historicalNumeric || c.protectedLexicalNumeric || c.Arguments != test.want {
			t.Fatalf("legacy evidence not protected for %s", test.name)
		}
		if got, err := prepareToolDispatch(ctx, turn, []ToolCall{c}); got != nil || !errors.Is(err, ErrPrivacyBoundary) {
			t.Fatal("historical execution permitted", err)
		}
	}
	mark := func(name, args string, tools []Tool) ToolCall {
		m, _, err := validateAssistantMessageForDisplayDetailed(ctx, turn, nil, tools, AssistantMessage{ToolCalls: []ToolCall{{ID: "call_fixture", Name: name, Arguments: args}}})
		if err != nil {
			t.Fatal(err)
		}
		return m.ToolCalls[0]
	}
	chart := func(version string) string {
		return `{"version":` + version + `,"type":"bar","title":"A","labels":["A"],"datasets":[{"label":"A","values":[10]}]}`
	}
	for _, test := range []struct {
		name, args string
		registry   []Tool
	}{
		{"render_chart", chart(`"[AGE_1]"`), historyNumericFixtureTools(t)},                  // old lexical profile doesn't accept AGE version
		{"render_chart", chart(`"[AGE_2]"`), fixtures},                                       // AGE maps to 10, not protocol version 1
		{"render_chart", chart(`"[AMOUNT_1]"`), fixtures},                                    // AMOUNT maps to 2, not 1
		{"list_company_counterparties", `{"limit":"[AGE_99]"}`, fixtures},                    // unknown scoped token
		{"list_company_counterparties", `{"limit":1}`, historyNumericFixtureTools(t)},        // legacy integer-only
		{"check_company_financial_statements", `{"limit":1}`, historyNumericFixtureTools(t)}, // legacy AMOUNT-only
		{"check_company_financial_statements", `{"fiscal_year":"[AGE_1]"}`, fixtures},        // year never accepts AGE
		{"get_counterparty_info", `{"name":"X","history_limit":51}`, fixtures},
		{"list_movements", `{"contract_id":"X","limit":2,"offset":100001}`, fixtures},
	} {
		c := mark(test.name, test.args, test.registry)
		if got, err := prepareToolDispatch(ctx, turn, []ToolCall{c}); got != nil || !errors.Is(err, ErrPrivacyBoundary) {
			t.Fatalf("invalid expanded profile value accepted for %s: %v", test.name, err)
		}
	}
	partial := expandedNumericFixtureTools(t)
	for i := range partial {
		if partial[i].Name == "get_counterparty_info" {
			partial[i].Parameters["properties"].(map[string]any)["history_limit"] = map[string]any{"type": "integer"}
		}
	}
	c := mark("get_counterparty_info", `{"name":"X","history_limit":2}`, partial)
	if c.numericSchema != noNumericSchema || c.protectedLexicalNumeric {
		t.Fatal("partial unknown generation marked")
	}
	if got, err := prepareToolDispatch(ctx, turn, []ToolCall{c}); got != nil || !errors.Is(err, ErrPrivacyBoundary) {
		t.Fatal("partial generation permitted rewritten numeric", err)
	}
}
