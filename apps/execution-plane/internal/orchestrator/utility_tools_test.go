package orchestrator

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/billing"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/sprites"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
)

func TestRootUtilitiesWithoutDelegation(t *testing.T) {
	paths := make(chan string, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths <- r.URL.Path
		_, _ = w.Write([]byte(`{"requestId":"req_te","results":[{"title":"Test result","url":"https://example.com","text":"Test text"}],"costDollars":0.001}`))
	}))
	defer server.Close()
	previous := exaBaseURL
	exaBaseURL = server.URL
	t.Cleanup(func() { exaBaseURL = previous })
	t.Setenv("EXA_API_KEY", "synthetic-key")
	expected := []string{"set_chat_title", "execute", "exa_search", "exa_contents", "calculator", "convert_units"}
	calls := []ToolCall{
		{ID: "exec", Name: "execute", Arguments: `{"code":"print(42)","language":"python"}`},
		{ID: "search", Name: "exa_search", Arguments: `{"query":"synthetic example"}`},
		{ID: "contents", Name: "exa_contents", Arguments: `{"urls":["https://example.com"]}`},
		{ID: "calc", Name: "calculator", Arguments: `{"expression":"6*7"}`},
		{ID: "convert", Name: "convert_units", Arguments: `{"value":1000,"from":"m","to":"km"}`},
	}
	var offered []string
	var results map[string]string
	provider := rootSkillProvider(&offered, &results, calls)
	rt := NewRuntime(rootSkillResolver(testTeam(nil)), provider, subagent.Config{SubagentDepth: 1})
	executor := &fakeCodeExecutor{res: sprites.ExecResult{Stdout: "42\n", CPUMs: 18, RAMGBMs: 9}}
	rt.SetCodeExecutor(executor)
	recorder := &fakeMeterRecorder{}
	ledger := &fakeMeterLedger{uniqueIDs: true, reservation: billing.Reservation{
		ReservationID: "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		MaxAmount:     "1", Currency: "EUR", Status: "held", ToolLimits: spriteToolLimits(),
	}}
	rt.SetMetering(recorder, ledger, "test-account")
	sink := &EventBuffer{}
	completion, err := rt.ExecuteTurn(context.Background(), testRequest("cht_root_utilities", testUser("Use the utilities")), sink)
	if err != nil || completion.Status != StatusSucceeded {
		t.Fatalf("completion=%+v err=%v", completion, err)
	}
	if !reflect.DeepEqual(offered, expected) || len(provider.ChildCalls()) != 0 {
		t.Fatalf("root=%v child=%v", offered, provider.ChildCalls())
	}
	for id, want := range map[string]string{"exec": "42", "search": "Test result", "contents": "Test text", "calc": "42", "convert": "1"} {
		if !strings.Contains(results[id], want) || strings.Contains(results[id], `"error"`) {
			t.Errorf("%s=%q, missing %q", id, results[id], want)
		}
	}
	if len(paths) != 2 || len(executor.Reqs()) != 1 || len(ledger.settled) != 3 {
		t.Fatalf("exa calls=%d exec calls=%d settled=%v", len(paths), len(executor.Reqs()), ledger.settled)
	}
	if completion.Usage.ToolCalls != 5 || completion.Usage.SpriteCPUMs != 18 || completion.Usage.SpriteRAMGBMs != 9 {
		t.Fatalf("usage = %+v", completion.Usage)
	}
	starts := eventsOfType(sink.Events(), EventAgentToolStart)
	done := eventsOfType(sink.Events(), EventAgentToolComplete)
	if len(starts) != 5 || len(done) != 5 || starts[0].Payload["kind"] != ToolKindCode || starts[0].Agent.Role != "orchestrator" {
		t.Fatalf("invalid events: starts=%+v completed=%+v", starts, done)
	}
}

func TestRootUtilityExplicitDenial(t *testing.T) {
	permissions := PermissionSet{"execute": false, "websearch": false, "webfetch": false, "calculator": false, "unit_converter": false}
	var calls []ToolCall
	for _, name := range []string{"execute", "exa_search", "exa_contents", "calculator", "convert_units"} {
		calls = append(calls, ToolCall{ID: name, Name: name, Arguments: "{}"})
	}
	var offered []string
	var results map[string]string
	provider := rootSkillProvider(&offered, &results, calls)
	rt := NewRuntime(rootSkillResolver(testTeam(permissions)), provider, subagent.Config{SubagentDepth: 1})
	executor := &fakeCodeExecutor{}
	rt.SetCodeExecutor(executor)
	completion, err := rt.ExecuteTurn(context.Background(), testRequest("cht_root_utility_deny", testUser("Use the utilities")), &EventBuffer{})
	if err != nil || completion.Status != StatusSucceeded {
		t.Fatalf("completion=%+v err=%v", completion, err)
	}
	if !reflect.DeepEqual(offered, []string{"set_chat_title"}) || len(executor.Reqs()) != 0 {
		t.Fatalf("offered=%v executed=%v", offered, executor.Reqs())
	}
	for _, call := range calls {
		if !strings.Contains(results[call.ID], "permission_denied") {
			t.Errorf("%s: %q", call.ID, results[call.ID])
		}
	}
}

func TestRootUtilityDefaultsDoNotChangeSubagentPermissions(t *testing.T) {
	st := &turnState{rt: &Runtime{}, perms: PermissionSet{"read": true}}
	member := member("helper", PermissionSet{"execute": true, "websearch": true, "webfetch": true, "calculator": true, "unit_converter": true})
	for _, tool := range st.parentUtilityTools() {
		if !reservedTool(tool.Name) {
			t.Errorf("native utility %s may be shadowed by a client registration", tool.Name)
		}
	}
	if got := len(st.parentUtilityTools()); got != 5 {
		t.Fatalf("root tool count=%d", got)
	}
	derived := st.derivePermissions(member)
	for _, name := range []string{"execute", "websearch", "webfetch", "calculator", "unit_converter"} {
		if derived.Allowed(name) {
			t.Errorf("parent-only default granted %s to subagent", name)
		}
	}
}

type cancellingRootSprite struct{ started chan struct{} }

func (s cancellingRootSprite) Exec(ctx context.Context, _ sprites.ExecRequest) (sprites.ExecResult, error) {
	close(s.started)
	<-ctx.Done()
	return sprites.ExecResult{}, ctx.Err()
}

func TestRootExecuteCancellationStopsSandbox(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan struct{})
	var offered []string
	var results map[string]string
	provider := rootSkillProvider(&offered, &results, []ToolCall{{ID: "run", Name: "execute", Arguments: `{"code":"print(42)","language":"python"}`}})
	rt := NewRuntime(rootSkillResolver(testTeam(nil)), provider, subagent.Config{SubagentDepth: 1})
	rt.SetCodeExecutor(cancellingRootSprite{started: started})
	sink := &EventBuffer{}
	cancellations := make(chan Completion, 1)
	go func() {
		completion, _ := rt.ExecuteTurn(ctx, testRequest("cht_root_utility_cancel", testUser("Run the example")), sink)
		cancellations <- completion
	}()
	select {
	case <-started:
		cancel()
	case <-time.After(5 * time.Second):
		t.Fatal("Sprite execution never started")
	}
	select {
	case completion := <-cancellations:
		if completion.Status != StatusCanceled {
			t.Fatalf("completion=%+v", completion)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("turn did not finish after cancelling the sandbox")
	}
	if len(eventsOfType(sink.Events(), EventAgentToolComplete)) != 0 {
		t.Fatal("cancelled Sprite emitted a tool result")
	}
}
