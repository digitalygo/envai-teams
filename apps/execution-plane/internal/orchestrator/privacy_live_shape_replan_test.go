package orchestrator

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
)

func TestProtectedLiveLexicalShapeReplan(t *testing.T) {
	for _, child := range []bool{false, true} {
		for _, mode := range []string{"recovered", "shape_then_shape", "shape_then_numeric", "numeric_then_shape", "revoked_before_replan"} {
			repeat := mode != "recovered"
			name := "parent"
			if child {
				name = "child"
			}
			name += "_" + mode
			t.Run(name, func(t *testing.T) {
				const bad = `{"contract_id":"synthetic_contract","limit":10,"bad":"SYNTHETIC_REJECTED"}`
				const good = `{"contract_id":"synthetic_contract","limit":10,"offset":0}`
				const numericBad = `{"contract_id":"synthetic_contract","limit":20,"offset":0}`
				corrected, initial := good, bad
				if repeat {
					corrected = bad
				}
				if mode == "shape_then_numeric" {
					corrected = numericBad
				}
				if mode == "numeric_then_shape" {
					initial = numericBad
				}
				handlers := []providerHandler{
					respond("", clientToolCall("call_1", "list_contracts", `{"limit":10,"offset":0}`), clientToolCall("call_2", "list_company_counterparties", `{"query":"synthetic prior"}`)),
					respond("", clientToolCall("call_3", "list_company_counterparties", `{"query":"SYNTHETIC_DISCARDED_SIBLING"}`), clientToolCall("call_4", "list_movements", initial)),
					respond("", clientToolCall("call_5", "list_movements", corrected)),
					respond("verified result"),
				}
				var revoked atomic.Bool
				if mode == "revoked_before_replan" {
					original := handlers[1]
					handlers[1] = func(ctx context.Context, call providerCall) (ProviderResponse, error) {
						revoked.Store(true)
						return original(ctx, call)
					}
				}
				tools := expandedNumericFixtureTools(t)
				defs := []clienttools.Definition{}
				specs := []ToolSpec{}
				for _, tool := range tools {
					if tool.Name != "list_contracts" && tool.Name != "list_company_counterparties" && tool.Name != "list_movements" {
						continue
					}
					if !offeredLiveLexicalNumeric(tool.Name, []Tool{tool}) {
						t.Fatal("fixture did not match audited live profile")
					}
					def := clientToolDef(tool.Name, time.Second)
					var e error
					def.Parameters, e = json.Marshal(tool.Parameters)
					if e != nil {
						t.Fatal(e)
					}
					defs = append(defs, def)
					specs = append(specs, ToolSpec{Name: tool.Name})
				}
				researcher := member("researcher", nil)
				team := testTeam(nil, researcher)
				parentHandlers := handlers
				var childHandlers []providerHandler
				if child {
					researcher.Agent.ExternalToolsEnabled = specs
					team = testTeam(nil, researcher)
					parentHandlers = []providerHandler{respond("", delegateCall("delegate_qa", "Read synthetic data", "Keep all requested filters", "researcher", "", false)), respond("final parent result")}
					childHandlers = handlers
				} else {
					team.Orchestrator.ExternalToolsEnabled = specs
				}
				provider := newFakeProvider(parentHandlers, childHandlers)
				rt := newTestRuntime(&fakeResolver{team: team}, provider)
				if err := rt.SetApprovedBudgetMindProjectID(""); err != nil {
					t.Fatal(err)
				}
				rt.SetClientToolsRegistry(&fakeClientToolsRegistry{defs: defs})
				turn := newProtocolTurn(t, pagingAnalyzerFunc(func(_ context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
					if text == "20" {
						if dictionary["[BUILDINGNUM_1]"] == text {
							return "[BUILDINGNUM_1]", nil, nil
						}
						return "[BUILDINGNUM_1]", map[string]string{"[BUILDINGNUM_1]": text}, nil
					}
					return text, nil, nil
				}), trustProjectA)
				pk, sk, err := ed25519.GenerateKey(rand.Reader)
				if err != nil {
					t.Fatal(err)
				}
				signer := &numericHistorySigner{real: clienttools.NewSigner(pagingFixtureKey{private: sk})}
				broker := clienttools.NewForegroundBroker(signer, "cht_1", "cmpl_1")
				req := testRequest("cht_1", testUser("Read synthetic contract movements with limit 10 and offset 0"))
				req.ProjectID, req.CompletionID, req.Anonymize, req.PrivacyTurn, req.ClientTools = trustProjectA, "cmpl_1", true, turn, broker
				var persisted []Message
				req.HistoryAppend = func(msgs []Message) { persisted = append(persisted, cloneMessages(msgs)...) }
				authCtx, err := auth.WithInternalIdentity(context.Background(), auth.Identity{ProjectID: req.ProjectID, KeyID: req.APIKeyID}, func(context.Context, string, string) error {
					if revoked.Load() {
						return auth.ErrInvalidClaims
					}
					return nil
				})
				if err != nil {
					t.Fatal(err)
				}
				var events EventBuffer
				type outcome struct {
					result Completion
					err    error
				}
				done := make(chan outcome, 1)
				go func() {
					result, e := rt.ExecuteTurn(pii.WithTurn(authCtx, turn), req, &events)
					done <- outcome{result, e}
				}()
				seen := map[string]bool{}
				counts := map[string]int{}
				deadline := time.NewTimer(5 * time.Second)
				defer deadline.Stop()
				ticker := time.NewTicker(time.Millisecond)
				defer ticker.Stop()
				var final outcome
				wait := true
				for wait {
					select {
					case final = <-done:
						wait = false
					case <-deadline.C:
						t.Fatal("turn timeout")
					case <-ticker.C:
						for _, ev := range events.Events() {
							if ev.Type != EventAgentToolRequest {
								continue
							}
							id := ev.Payload["call_id"].(string)
							if seen[id] {
								continue
							}
							seen[id] = true
							toolName := ev.Payload["tool_name"].(string)
							counts[toolName]++
							encoded := mustJSONRootRefusal(t, ev.Payload["args"])
							if strings.Contains(encoded, "SYNTHETIC_") {
								t.Fatal("discarded proposal dispatched")
							}
							proof := ev.Payload["signature"].(map[string]any)
							signer.verify(t, pk, proof, toolName)
							signer.verify(t, pk, proof["scoped"].(map[string]any), toolName)
							if err := broker.Resolve(id, `{"status":"ok"}`, false); err != nil {
								t.Fatal(err)
							}
						}
					}
				}
				calls := provider.ParentCalls()
				if child {
					calls = provider.ChildCalls()
				}
				if mode == "revoked_before_replan" {
					if final.result.Status != StatusFailed || len(calls) != 2 || counts["list_movements"] != 0 {
						t.Fatalf("revoked actor retried: status=%s calls=%d counts=%v err=%v", final.result.Status, len(calls), counts, final.err)
					}
					if counts["list_contracts"] != 1 || counts["list_company_counterparties"] != 1 {
						t.Fatal("revoked actor executed discarded batch")
					}
					return
				} else if repeat {
					if final.result.Status != StatusFailed || len(calls) != 3 || counts["list_movements"] != 0 {
						t.Fatalf("second shape rejection did not fail closed: status=%s calls=%d counts=%v err=%v", final.result.Status, len(calls), counts, final.err)
					}
				} else {
					if final.err != nil || final.result.Status != StatusSucceeded || len(calls) != 4 || counts["list_movements"] != 1 {
						t.Fatalf("shape replan failed: status=%s calls=%d counts=%v err=%v", final.result.Status, len(calls), counts, final.err)
					}
				}
				if counts["list_contracts"] != 1 || counts["list_company_counterparties"] != 1 {
					t.Fatal("prior successful calls duplicated or discarded sibling executed")
				}
				expectedHint := "did not match the authorized tool schema"
				if mode == "numeric_then_shape" {
					expectedHint = numericToolReplanHint
				}
				hint := false
				for _, m := range calls[2].messages {
					hint = hint || strings.Contains(m.Content, expectedHint)
				}
				if !hint {
					t.Fatal("missing fixed schema replan hint")
				}
				for _, call := range calls {
					encoded := mustJSONRootRefusal(t, call.messages)
					if strings.Contains(encoded, "SYNTHETIC_REJECTED") || strings.Contains(encoded, "SYNTHETIC_DISCARDED_SIBLING") {
						t.Fatal("rejected batch entered provider history")
					}
				}
				for _, v := range []any{persisted, events.Events()} {
					encoded := mustJSONRootRefusal(t, v)
					if strings.Contains(encoded, "SYNTHETIC_REJECTED") || strings.Contains(encoded, "SYNTHETIC_DISCARDED_SIBLING") {
						t.Fatal("rejected batch persisted")
					}
				}
			})
		}
	}
}

func TestLiveLexicalShapeReplanClassificationFailsClosed(t *testing.T) {
	for _, tc := range []struct {
		name, args                   string
		forge, rename, history, want bool
	}{
		{name: "invalid_exact_shape", args: `{"contract_id":"synthetic","limit":10,"extra":"no"}`, want: true},
		{name: "unknown_placeholder", args: `{"contract_id":"[EMAIL_999]","limit":10,"extra":"no"}`},
		{name: "escaped_unknown_placeholder", args: `{"contract_id":"\u005bEMAIL_999\u005d","limit":10,"extra":"no"}`},
		{name: "data_uri", args: `{"contract_id":"synthetic","limit":10,"extra":"data:text/plain;base64,abc"}`},
		{name: "long_numeric", args: `{"contract_id":"synthetic","limit":123456789,"extra":"no"}`},
		{name: "forged_provenance", args: `{"contract_id":"synthetic","limit":10,"extra":"no"}`, forge: true},
		{name: "wrong_actual_tool", args: `{"contract_id":"synthetic","limit":10,"extra":"no"}`, rename: true},
		{name: "historical_validation", args: `{"contract_id":"synthetic","limit":10,"extra":"no"}`, history: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			turn := newProtocolTurn(t, pagingAnalyzerFunc(func(_ context.Context, text string, _ map[string]string) (string, map[string]string, error) {
				return text, nil, nil
			}), trustProjectA)
			ctx := pii.WithTurn(context.Background(), turn)
			tools := expandedNumericFixtureTools(t)
			msg, _, err := validateAssistantMessageForDisplayDetailed(ctx, turn, nil, tools, AssistantMessage{ToolCalls: []ToolCall{clientToolCall("call_qa", "list_movements", tc.args)}})
			if err != nil {
				t.Fatal(err)
			}
			call := msg.ToolCalls[0]
			if !call.protectedLexicalNumeric {
				t.Fatal("fixture did not mint lexical provenance")
			}
			if tc.forge {
				call.ID = "forged_id"
			}
			if tc.rename {
				call.Name = "list_contracts"
			}
			if tc.history {
				_, _, err = protectToolCallArgumentsAtBoundary(ctx, turn, call, nil, false)
			} else {
				_, err = protectExternalToolCall(ctx, turn, call)
			}
			var rejection *rejectedLiveNumericShape
			if !errors.Is(err, pii.ErrUnsupportedJSON) || errors.As(err, &rejection) != tc.want {
				t.Fatalf("unexpected classification: %v", err)
			}
		})
	}
}

func TestLiveLexicalShapeReplanDoesNotRecoverUnmarkedJSONOrAnalyzerFailure(t *testing.T) {
	turn := newProtocolTurn(t, pagingAnalyzerFunc(func(_ context.Context, text string, _ map[string]string) (string, map[string]string, error) {
		if text == "synthetic" {
			return "", nil, pii.ErrUnavailable
		}
		return text, nil, nil
	}), trustProjectA)
	ctx := pii.WithTurn(context.Background(), turn)
	_, err := protectExternalToolCall(ctx, turn, clientToolCall("call_unmarked", "list_movements", `{"contract_id":"synthetic","limit":10,"offset":0,"bad":`))
	var shape *rejectedLiveNumericShape
	if !errors.Is(err, pii.ErrUnsupportedJSON) || errors.As(err, &shape) {
		t.Fatalf("generic malformed JSON marked recoverable: %v", err)
	}
	tools := expandedNumericFixtureTools(t)
	msg, _, err := validateAssistantMessageForDisplayDetailed(ctx, turn, nil, tools, AssistantMessage{ToolCalls: []ToolCall{clientToolCall("call_qa", "list_movements", `{"contract_id":"synthetic","limit":10,"offset":0}`)}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = protectExternalToolCall(ctx, turn, msg.ToolCalls[0])
	if !errors.Is(err, pii.ErrUnavailable) || errors.As(err, &shape) {
		t.Fatalf("analyzer failure marked recoverable: %v", err)
	}
}
