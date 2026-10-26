package chat

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

type contractUsageReporter struct {
	summary usage.Summary
	missing bool
}

func (r contractUsageReporter) CloseScope(context.Context, usage.Scope) error { return nil }
func (r contractUsageReporter) Summary(context.Context, usage.Scope) (usage.Summary, error) {
	if r.missing {
		return usage.Summary{}, errors.New("scope unavailable")
	}
	return r.summary, nil
}

func TestWikiUsageActualRuntimeTerminalWire(t *testing.T) {
	_, file, _, _ := runtime.Caller(0)
	data, err := os.ReadFile(filepath.Join(filepath.Dir(file), "../../../../packages/contracts/events.json"))
	if err != nil {
		t.Fatal(err)
	}
	var document any
	if err = json.Unmarshal(data, &document); err != nil {
		t.Fatal(err)
	}
	compiler := jsonschema.NewCompiler()
	compiler.AssertFormat()
	if err = compiler.AddResource("atp://events.json", document); err != nil {
		t.Fatal(err)
	}
	schema, err := compiler.Compile("atp://events.json#/$defs/Event")
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"completed_pending", "cancelled_pending", "failed_pending", "scope_unavailable"} {
		t.Run(mode, func(t *testing.T) {
			provider := newOKProvider()
			if mode == "failed_pending" {
				provider.err = errors.New("unknown provider outcome")
			}
			if mode == "cancelled_pending" {
				provider.block = true
			}
			mgr, _ := newTestManager(t, provider, DefaultConfig())
			defer mgr.Close()
			mgr.rt.SetUsageReporter(contractUsageReporter{missing: mode == "scope_unavailable", summary: usage.Summary{Status: "pending", Basis: "reported", ScopeStatus: "closed", Revision: 3, AsOf: time.Now().UTC(), InvocationCount: 2, PendingInvocationCount: 1, Totals: nil, PricedSubtotals: []usage.Money{{Currency: "USD", Amount: "0.01234000"}}}})
			c, err := mgr.GetOrCreate(context.Background(), testProjectID, testWSPID, "cht_01J5ABCDEFGHJKMNPQRSTVWXYZ")
			if err != nil {
				t.Fatal(err)
			}
			if err = c.StartTurn(testAuthContext(), "test usage"); err != nil {
				t.Fatal(err)
			}
			terminalType := orchestrator.EventTurnCompleted
			if mode == "cancelled_pending" {
				waitForCall(t, provider, 1)
				if err = c.CancelTurn("key_actor"); err != nil {
					t.Fatal(err)
				}
				terminalType = orchestrator.EventTurnCancelled
			}
			if mode == "failed_pending" {
				terminalType = orchestrator.EventTurnFailed
			}
			event := waitForEventType(t, c, terminalType)
			encoded, err := json.Marshal(event)
			if err != nil {
				t.Fatal(err)
			}
			var wire any
			if err = json.Unmarshal(encoded, &wire); err != nil {
				t.Fatal(err)
			}
			if err = schema.Validate(wire); err != nil {
				t.Fatalf("actual terminal violates schema: %v\n%s", err, encoded)
			}
			payload := wire.(map[string]any)["data"].(map[string]any)
			nested := payload["usage"].(map[string]any)
			if payload["cost"] != nil || payload["chat_cost"] != nil || nested["cost_usd"] != nil {
				t.Fatalf("unknown amount fabricated as zero: %s", encoded)
			}
			if nested["billing"].(map[string]any)["status"] != "inactive" {
				t.Fatal("billing enabled")
			}
			if mode != "scope_unavailable" {
				cost := nested["usage_cost"].(map[string]any)
				if cost["totals"] != nil || cost["status"] != "pending" {
					t.Fatal(cost)
				}
			}
		})
	}
}
