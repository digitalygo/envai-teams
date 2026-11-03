package orchestrator

import (
	"context"
	"errors"
	"math"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/completions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/sprites"
)

// fakeWriter captures the last written record for assertions. It implements
// completions.Writer.
type fakeWriter struct {
	mu     sync.Mutex
	record *completions.Record
	writes int
}

// Write implements completions.Writer.
func (f *fakeWriter) Write(_ context.Context, r completions.Record) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record = &r
	f.writes++
	return nil
}

func (f *fakeWriter) WriteCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.writes
}

// Last returns the last written record (nil when none).
func (f *fakeWriter) Last() *completions.Record {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.record == nil {
		return nil
	}
	r := *f.record
	return &r
}

// TestRecordFromCompletion maps a terminal completion to the metadata-only
// record: ids, effective model, deduplicated subagent models, derived
// duration and the usage copy.
func TestRecordFromCompletion(t *testing.T) {
	t.Parallel()

	started := time.Date(2026, 8, 19, 8, 0, 0, 0, time.UTC)
	finished := started.Add(2500 * time.Millisecond)
	c := Completion{
		ID:             "cmpl_x",
		ProjectID:      "prj_1",
		APIKeyID:       "key_1",
		WorkspaceID:    "wsp_1",
		ChatID:         "cht_1",
		TeamID:         "team_1",
		AgentID:        "agt_1",
		Model:          "openai/gpt-5-mini",
		SubagentModels: []string{"openai/gpt-4o", "openai/gpt-4o"},
		Status:         StatusSucceeded,
		FinishReason:   FinishStop,
		CostUSD:        42,
		StartedAt:      started,
		FinishedAt:     finished,
		Usage:          Usage{PromptTokens: 100, CompletionTokens: 50, ToolCalls: 4, SpriteCPUMs: 7, SpriteRAMGBMs: 8},
	}

	rec := RecordFromCompletion(c)

	if rec.ID != "cmpl_x" || rec.ProjectID != "prj_1" || rec.APIKeyID != "key_1" || rec.WorkspaceID != "wsp_1" || rec.ChatID != "cht_1" || rec.TeamID != "team_1" {
		t.Errorf("record ids = %+v", rec)
	}
	if rec.ModelOrchestrator != "openai/gpt-5-mini" {
		t.Errorf("ModelOrchestrator = %q, want openai/gpt-5-mini", rec.ModelOrchestrator)
	}
	if len(rec.ModelsSubagents) != 2 || rec.ModelsSubagents[0] != "openai/gpt-4o" {
		t.Errorf("ModelsSubagents = %v, want [openai/gpt-4o openai/gpt-4o] copied", rec.ModelsSubagents)
	}
	if rec.StartedAt != started {
		t.Errorf("StartedAt = %v, want %v", rec.StartedAt, started)
	}
	if rec.FinishedAt == nil || !rec.FinishedAt.Equal(finished) {
		t.Errorf("FinishedAt = %v, want %v", rec.FinishedAt, finished)
	}
	if rec.DurationMs == nil || *rec.DurationMs != 2500 {
		t.Errorf("DurationMs = %v, want 2500", rec.DurationMs)
	}
	if rec.Usage.PromptTokens != 100 || rec.Usage.CompletionTokens != 50 || rec.Usage.ToolCalls != 4 || rec.Usage.SpriteCPUMs != 7 || rec.Usage.SpriteRAMGBMs != 8 {
		t.Errorf("Usage = %+v", rec.Usage)
	}
	if rec.CostUSD != 42 || rec.Status != StatusSucceeded || rec.FinishReason != FinishStop {
		t.Errorf("cost/status = %v %q %q", rec.CostUSD, rec.Status, rec.FinishReason)
	}
	if rec.ContentHash != nil {
		t.Errorf("ContentHash = %v, want nil in M8", *rec.ContentHash)
	}
}

// TestRecordFromCompletionRunning maps a running completion (zero
// FinishedAt): finished_at and duration_ms stay nil, the model list is not
// copied from the parent (subagents finish later than the parent record).
func TestRecordFromCompletionRunning(t *testing.T) {
	t.Parallel()

	started := time.Date(2026, 8, 19, 8, 0, 0, 0, time.UTC)
	c := Completion{
		ID:          "cmpl_y",
		ProjectID:   "prj_1",
		APIKeyID:    "key_1",
		WorkspaceID: "wsp_1",
		ChatID:      "cht_1",
		TeamID:      "team_1",
		Status:      StatusRunning,
		StartedAt:   started,
	}

	rec := RecordFromCompletion(c)

	if rec.FinishedAt != nil || rec.DurationMs != nil {
		t.Errorf("running record finished_at/duration_ms = %v/%v, want nil", rec.FinishedAt, rec.DurationMs)
	}
	if rec.Status != StatusRunning {
		t.Errorf("Status = %q, want running", rec.Status)
	}
}

// TestRunAggregatesSubagentModels verifies that aggregateChild folds the
// child model into Completion.SubagentModels, deduplicated across children
// of the same model.
func TestRunAggregatesSubagentModels(t *testing.T) {
	t.Parallel()

	team := testTeam(nil)
	researcher := member("researcher", nil)
	researcher.Agent.Model = "sub-model"
	team.Members = append(team.Members, researcher)
	resolver := &fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "orch-model"}}
	provider := newFakeProvider(
		[]providerHandler{
			respondUsage("", 10, 20,
				delegateCall("call_1", "Cerca", "Cerca X", "researcher", "", false),
				delegateCall("call_2", "Cerca", "Cerca Y", "researcher", "", false)),
			respondUsage("Sintesi", 50, 60),
		},
		[]providerHandler{
			respondUsage("R1", 30, 40),
			respondUsage("R2", 30, 40),
		},
	)
	rt := newTestRuntime(resolver, provider)
	buf := &EventBuffer{}

	completion, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Ciao")), buf)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if len(completion.SubagentModels) != 1 || completion.SubagentModels[0] != "sub-model" {
		t.Errorf("SubagentModels = %v, want [sub-model] deduplicated", completion.SubagentModels)
	}
}

// TestRunAggregatesLLMCosts verifies that the completion cost is the sum of
// the provider-reported usage.cost values of the whole run: the orchestrator
// parent (X) plus every delegated subagent (Y). No Sprite runtime is
// involved, so the totals stay exactly X+Y, unrounded.
func TestRunAggregatesLLMCosts(t *testing.T) {
	t.Parallel()

	const parentCost = 0.000023
	const childCost = 0.000011
	want := parentCost + childCost

	team := testTeam(nil)
	team.Orchestrator.Model = "anthropic/claude-sonnet-4-5"
	researcher := member("researcher", nil)
	researcher.Agent.Model = "openai/gpt-5-mini"
	team.Members = append(team.Members, researcher)
	resolver := &fakeResolver{team: team}
	provider := newFakeProvider(
		[]providerHandler{
			respondUsageCost("", 10, 20, parentCost,
				delegateCall("call_1", "Cerca", "Cerca X", "researcher", "", false)),
			respondUsageCost("Sintesi", 50, 60, 0),
		},
		[]providerHandler{
			respondUsageCost("R1", 30, 40, childCost),
		},
	)
	rt := newTestRuntime(resolver, provider)
	w := &fakeWriter{}
	rt.SetWriter(w)
	buf := &EventBuffer{}

	completion, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Ciao")), buf)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.CostUSD != want {
		t.Errorf("completion.CostUSD = %v, want %v (parent+child usage.cost)", completion.CostUSD, want)
	}

	rec := w.Last()
	if rec == nil {
		t.Fatal("no record written")
	}
	if rec.CostUSD != want {
		t.Errorf("record CostUSD = %v, want %v", rec.CostUSD, want)
	}

	done := firstPayload(buf.Events(), EventTurnCompleted)
	if done["cost"] != want {
		t.Errorf("turn.completed cost = %v, want %v", done["cost"], want)
	}
}

// TestRunAggregatesToolUsage verifies that a child execute tool call is
// counted and its Sprite metrics (CPU ms, RAM GB-ms) are aggregated into the
// parent usage, surfaced on the agent.tool.complete payload and the terminal
// usage map, and priced into the completion cost as the flat per-tool-call
// charge plus the Sprite runtime.
func TestRunAggregatesToolUsage(t *testing.T) {
	t.Parallel()

	const cpuMs = int64(1500)
	const ramGBMs = int64(768)

	team := testTeam(PermissionSet{"execute": true}, member("researcher", PermissionSet{"execute": true}))
	resolver := &fakeResolver{team: team, defaults: map[string]string{
		RoleOrchestrator: "orch-model",
		RoleSubagent:     "sub-model",
	}}
	provider := newFakeProvider(
		[]providerHandler{
			respondUsage("", 10, 20, delegateCall("call_1", "Esegui", "Esegui X", "researcher", "", false)),
			respondUsage("Sintesi", 50, 60),
		},
		[]providerHandler{
			respondUsage("", 30, 40, ToolCall{ID: "exec_1", Name: "execute", Arguments: `{"code":"print(1)","language":"python"}`}),
			respondUsage("Risultato codice", 5, 7),
		},
	)
	rt := newTestRuntime(resolver, provider)
	rt.SetCodeExecutor(&fakeCodeExecutor{res: sprites.ExecResult{CPUMs: cpuMs, RAMGBMs: ramGBMs}})
	buf := &EventBuffer{}

	completion, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Ciao")), buf)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.Usage.ToolCalls != 1 {
		t.Errorf("aggregated tool calls = %d, want 1", completion.Usage.ToolCalls)
	}
	if completion.Usage.SpriteCPUMs != cpuMs {
		t.Errorf("aggregated sprite cpu ms = %d, want %d", completion.Usage.SpriteCPUMs, cpuMs)
	}
	if completion.Usage.SpriteRAMGBMs != ramGBMs {
		t.Errorf("aggregated sprite ram gb-ms = %d, want %d", completion.Usage.SpriteRAMGBMs, ramGBMs)
	}

	// The agent.tool.complete event carries the raw Sprite usage payload.
	completes := eventsOfType(buf.Events(), EventAgentToolComplete)
	if len(completes) != 1 {
		t.Fatalf("agent.tool.complete count = %d, want 1", len(completes))
	}
	u, ok := completes[0].Payload["usage"].(map[string]any)
	if !ok {
		t.Fatalf("agent.tool.complete usage = %v, want object", completes[0].Payload["usage"])
	}
	if u["sprite_ms"] != cpuMs || u["sprite_ram_gb_ms"] != ramGBMs {
		t.Errorf("agent.tool.complete usage = %v, want sprite_ms %d sprite_ram_gb_ms %d", u, cpuMs, ramGBMs)
	}

	// The terminal usage map includes the aggregated Sprite metrics and the
	// tool call count.
	done := firstPayload(buf.Events(), EventTurnCompleted)
	usage, ok := done["usage"].(map[string]any)
	if !ok {
		t.Fatalf("turn.completed usage = %v, want object", done["usage"])
	}
	if usage["sprite_ms"] != cpuMs {
		t.Errorf("turn.completed sprite_ms = %v, want %d", usage["sprite_ms"], cpuMs)
	}
	if usage["sprite_ram_gb_ms"] != ramGBMs {
		t.Errorf("turn.completed sprite_ram_gb_ms = %v, want %d", usage["sprite_ram_gb_ms"], ramGBMs)
	}
	if usage["tool_calls"] != 1 {
		t.Errorf("turn.completed tool_calls = %v, want 1", usage["tool_calls"])
	}

	// The completion cost prices the flat per-tool-call charge plus the
	// Sprite CPU/RAM runtime at the default Fly.io rates.
	wantCost := 0.001 + float64(cpuMs)*(0.0385/3_600_000) + float64(ramGBMs)*(0.021875/3_600_000)
	if math.Abs(completion.CostUSD-wantCost) > 1e-9 {
		t.Errorf("completion.CostUSD = %v, want %v (tool call + sprite)", completion.CostUSD, wantCost)
	}
}

// TestRunWritesCompletionRecord verifies the runtime writer integration: with
// a writer installed, finish() persists a terminal record for the turn with
// the provider-reported cost (OpenRouter usage.cost).
func TestRunWritesCompletionRecord(t *testing.T) {
	t.Parallel()

	team := testTeam(nil)
	team.Orchestrator.Model = "openai/gpt-5-mini"
	resolver := &fakeResolver{team: team}
	provider := newFakeProvider([]providerHandler{respondUsageCost("Hello, world!", 1_000_000, 0, 0.000023)}, nil)
	rt := newTestRuntime(resolver, provider)
	w := &fakeWriter{}
	rt.SetWriter(w)
	buf := &EventBuffer{}
	req := testRequest("cht_1", testUser("Ciao"))

	completion, err := rt.ExecuteTurn(context.Background(), req, buf)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}

	rec := w.Last()
	if rec == nil {
		t.Fatal("no record written")
	}
	if rec.ID != completion.ID {
		t.Errorf("record id = %q, want %q", rec.ID, completion.ID)
	}
	if rec.ProjectID != req.ProjectID || rec.APIKeyID != req.APIKeyID || rec.WorkspaceID != "wsp_1" || rec.ChatID != "cht_1" || rec.TeamID != team.ID {
		t.Errorf("record scope = %+v, want project/key scope for team %s", rec, team.ID)
	}
	if rec.ModelOrchestrator != "openai/gpt-5-mini" {
		t.Errorf("ModelOrchestrator = %q, want openai/gpt-5-mini", rec.ModelOrchestrator)
	}
	if rec.Status != StatusSucceeded || rec.FinishReason != FinishStop {
		t.Errorf("status/finish = %q/%q, want succeeded/stop", rec.Status, rec.FinishReason)
	}
	// No sprites: the cost is the provider-reported usage.cost, unrounded.
	if rec.CostUSD != 0.000023 {
		t.Errorf("CostUSD = %v, want 0.000023", rec.CostUSD)
	}
	if rec.FinishedAt == nil || rec.DurationMs == nil || *rec.DurationMs < 0 {
		t.Errorf("terminal record finished_at/duration_ms = %v/%v", rec.FinishedAt, rec.DurationMs)
	}
	if rec.Usage.PromptTokens != 1_000_000 {
		t.Errorf("Usage = %+v, want 1M prompt", rec.Usage)
	}
	if rec.ContentHash != nil {
		t.Errorf("ContentHash = %v, want nil in M8", *rec.ContentHash)
	}

	// The terminal event carries the same cost.
	done := firstPayload(buf.Events(), EventTurnCompleted)
	if done["cost"] != float64(0.000023) {
		t.Errorf("turn.completed cost = %v, want 0.000023", done["cost"])
	}
}

// TestRunWritesFailedRecord verifies that a failed run persists a failed
// terminal record, and that a nil writer is a no-op (existing tests cover the
// no-writer path; here we install one and let the provider fail).
func TestRunWritesFailedRecord(t *testing.T) {
	t.Parallel()

	resolver := &fakeResolver{team: testTeam(nil)}
	provider := newFakeProvider([]providerHandler{respondErr(errors.New("provider boom"))}, nil)
	rt := newTestRuntime(resolver, provider)
	w := &fakeWriter{}
	rt.SetWriter(w)
	buf := &EventBuffer{}

	if _, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Ciao")), buf); err == nil {
		t.Fatal("ExecuteTurn() error = nil, want provider error")
	}

	rec := w.Last()
	if rec == nil {
		t.Fatal("no record written")
	}
	if rec.Status != StatusFailed || rec.FinishReason != FinishError {
		t.Errorf("status/finish = %q/%q, want failed/error", rec.Status, rec.FinishReason)
	}
	if rec.FinishedAt == nil {
		t.Error("failed record has no finished_at")
	}
}

// TestRunWriterFailureIgnored verifies the best-effort contract: a writer
// error never fails the turn.
func TestRunWriterFailureIgnored(t *testing.T) {
	t.Parallel()

	resolver := &fakeResolver{team: testTeam(nil)}
	provider := newFakeProvider([]providerHandler{respond("Hello")}, nil)
	rt := newTestRuntime(resolver, provider)
	rt.SetWriter(errWriter{err: errors.New("db down")})
	buf := &EventBuffer{}

	completion, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Ciao")), buf)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v, want success despite writer error", err)
	}
	if completion.Status != StatusSucceeded {
		t.Errorf("Status = %q, want succeeded", completion.Status)
	}
}

// errWriter fails every Write call.
type errWriter struct{ err error }

// Write implements completions.Writer.
func (w errWriter) Write(context.Context, completions.Record) error {
	return w.err
}
