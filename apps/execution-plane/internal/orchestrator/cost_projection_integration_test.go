package orchestrator

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestCostPresenceActualProviderLedger(t *testing.T) {
	t.Setenv("TOOL_CALL_USD", "0")
	for _, tc := range []struct {
		name, cost, trailer string
		want                any
		terminal            string
	}{{"missing", "", "data: [DONE]\n\n", nil, EventTurnCompleted}, {"zero", ",\"cost\":0", "data: [DONE]\n\n", float64(0), EventTurnCompleted}, {"partial", ",\"cost\":0.125", "data: {invalid\n\n", float64(.125), EventTurnFailed}} {
		t.Run(tc.name, func(t *testing.T) {
			pool, rt, req := journalRuntimeFixture(t)
			rec := usage.NewDurableRecorder(pool, rt.journal.Spool)
			rt.SetUsageReporter(rec)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = fmt.Fprintf(w, "data: {\"id\":\"request-%s\",\"model\":\"fixture/model\",\"choices\":[{\"delta\":{\"content\":\"synthetic output\"}}],\"usage\":{\"prompt_tokens\":3,\"completion_tokens\":2%s}}\n\n%s", tc.name, tc.cost, tc.trailer)
			}))
			defer server.Close()
			client := NewOpenRouterClient("synthetic-not-secret", server.URL)
			client.SetUsageRecorder(rec, "fixture")
			rt.provider = client
			buffer := &EventBuffer{}
			_, _ = rt.ExecuteTurn(context.Background(), req, buffer)
			events := eventsOfType(buffer.Events(), EventAgentDone)
			if len(events) != 1 {
				t.Fatal(events)
			}
			if got := events[0].Payload["usage"].(map[string]any)["cost_usd"]; got != tc.want {
				t.Fatalf("root own aggregate=%v want%v", got, tc.want)
			}
			terminal, ok := lastEventOfType(buffer.Events(), tc.terminal)
			if !ok || terminal.Payload["cost"] != tc.want {
				t.Fatal(terminal.Payload)
			}
			var amount *string
			var count int
			if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM ai_invocations WHERE origin_id=$1`, req.CompletionID).Scan(&count); err != nil || count != 1 {
				t.Fatal(count, err)
			}
			if err := pool.QueryRow(context.Background(), `SELECT o.amount::text FROM usage_cost_observations o JOIN ai_invocations i ON i.id=o.invocation_id WHERE i.origin_id=$1`, req.CompletionID).Scan(&amount); err != nil {
				t.Fatal(err)
			}
			if (amount == nil) != (tc.want == nil) {
				t.Fatalf("aggregate/ledger presence differs: %v %v", tc.want, amount)
			}
		})
	}
}
func TestLateOwnCostDoesNotMutateDurableTerminal(t *testing.T) {
	for _, purpose := range []string{"title", "compaction"} {
		t.Run(purpose, func(t *testing.T) {
			pool, rt, req := journalRuntimeFixture(t)
			rec := usage.NewDurableRecorder(pool, rt.journal.Spool)
			rt.SetUsageReporter(rec)
			rt.finalizationGrace = 10 * time.Millisecond
			begun, release := make(chan struct{}), make(chan struct{})
			handler := func(ctx context.Context, _ providerCall) (ProviderResponse, error) {
				intent, err := usage.Prepare(ctx, rec, "openrouter", "fixture", "fixture/model", "")
				if err != nil {
					return ProviderResponse{}, err
				}
				close(begun)
				<-release
				cost := "0.125000000000"
				err = usage.Complete(ctx, rec, intent, usage.Observation{Status: "completed", Currency: "USD", Cost: &cost})
				return ProviderResponse{Message: AssistantMessage{Content: "late response"}, CostUSD: .125, CostPresent: true, ProviderCost: &cost}, err
			}
			provider := newFakeProvider([]providerHandler{respond("must not run")}, nil)
			if purpose == "title" {
				rt.SetChatTitleStore(&fakeTitleStore{})
				provider.titleHandlers = []providerHandler{handler}
			} else {
				rt.resolver.(*fakeResolver).contextWindow = 180
				rt.SetCompaction(CompactionConfig{Threshold: .5})
				req.Messages = []Message{longMessage("user", "a", 120), longMessage("assistant", "b", 120), longMessage("user", "c", 120)}
				provider.childHandlers = []providerHandler{handler}
			}
			rt.provider = provider
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			buffer := &EventBuffer{}
			finished := make(chan struct{})
			go func() { defer close(finished); _, _ = rt.ExecuteTurn(ctx, req, buffer) }()
			select {
			case <-begun:
			case <-time.After(3 * time.Second):
				t.Fatal("provider not begun")
			}
			cancel()
			var terminal Event
			deadline := time.Now().Add(3 * time.Second)
			for time.Now().Before(deadline) {
				if e, ok := lastEventOfType(buffer.Events(), EventTurnCancelled); ok {
					terminal = e
					break
				}
				time.Sleep(time.Millisecond)
			}
			if terminal.Type == "" {
				close(release)
				t.Fatal("terminal delayed until response")
			}
			for _, e := range eventsOfType(buffer.Events(), EventAgentDone) {
				if e.Agent.ParentID == "" && e.Payload["usage"].(map[string]any)["cost_usd"] != nil {
					t.Fatal("inflight root price became zero")
				}
			}
			var before []byte
			if err := pool.QueryRow(context.Background(), `SELECT terminal_payload FROM execution_turn_journal WHERE turn_id=$1`, req.CompletionID).Scan(&before); err != nil {
				t.Fatal(err)
			}
			close(release)
			select {
			case <-finished:
			case <-time.After(3 * time.Second):
				t.Fatal("late completion stuck")
			}
			summary, err := rec.Summary(context.Background(), usage.Scope{ProjectID: req.ProjectID, APIKeyID: req.APIKeyID, WorkspaceID: req.WorkspaceID, ChatID: req.ChatID, OriginType: "turn", OriginID: req.CompletionID})
			if err != nil || summary.Status != "complete" || len(summary.Totals) != 1 || summary.Totals[0].Amount != "0.125000000000" {
				t.Fatal(summary, err)
			}
			var after []byte
			if err = pool.QueryRow(context.Background(), `SELECT terminal_payload FROM execution_turn_journal WHERE turn_id=$1`, req.CompletionID).Scan(&after); err != nil || string(after) != string(before) {
				t.Fatal("durable terminal changed", err)
			}
			var raw map[string]any
			if err = json.Unmarshal(after, &raw); err != nil || raw["event_id"] != terminal.ID {
				t.Fatal("identity changed", err)
			}
			if len(eventsOfType(buffer.Events(), EventTurnCancelled)) != 1 || len(eventsOfType(buffer.Events(), EventAgentDone)) != 1 || provider.CallCount() != 1 {
				t.Fatal("late result re-emitted or reran", buffer.Events())
			}
		})
	}
}
