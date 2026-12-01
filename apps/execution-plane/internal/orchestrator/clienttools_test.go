package orchestrator

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/jackc/pgx/v5"
)

// fakeClientSigner is a scripted clienttools.RequestSigner.
type fakeClientSigner struct {
	sig string
	kid string
	err error
}

func (f *fakeClientSigner) Sign(context.Context, []byte) (string, string, error) {
	return f.sig, f.kid, f.err
}

// fakeClientToolsRegistry is a scripted clienttools.Registry.
type fakeClientToolsRegistry struct {
	defs []clienttools.Definition
	err  error
}

func (f *fakeClientToolsRegistry) ForProject(context.Context, string) ([]clienttools.Definition, error) {
	return f.defs, f.err
}

type fakeProjectClientToolsRegistry struct {
	defsByProject map[string][]clienttools.Definition
	mu            sync.Mutex
	calls         []string
}

func (f *fakeProjectClientToolsRegistry) ForProject(_ context.Context, projectID string) ([]clienttools.Definition, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, projectID)
	return f.defsByProject[projectID], nil
}

func (f *fakeProjectClientToolsRegistry) seenProjects() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func clientToolDef(name string, timeout time.Duration) clienttools.Definition {
	return clienttools.Definition{
		Name:        name,
		Description: "desc " + name,
		Parameters:  json.RawMessage(`{"type":"object","properties":{"to":{"type":"string"}}}`),
		Timeout:     timeout,
	}
}

// clientToolCall builds a provider tool call for a client tool.
func clientToolCall(id, name, args string) ToolCall {
	return ToolCall{ID: id, Name: name, Arguments: args}
}

// waitForEvent polls the buffer until an event of typ appears.
func waitForEvent(t *testing.T, buf *EventBuffer, typ string) Event {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		for _, e := range buf.Events() {
			if e.Type == typ {
				return e
			}
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("event %q never appeared in the buffer", typ)
	return Event{}
}

// eventIndex returns the position of the first event of typ in the buffer,
// or -1.
func eventIndex(evs []Event, typ string) int {
	for i, e := range evs {
		if e.Type == typ {
			return i
		}
	}
	return -1
}

// lastAssistantMessage returns the last role=assistant message of a call.
func lastAssistantMessage(call providerCall) *Message {
	for i := len(call.messages) - 1; i >= 0; i-- {
		if call.messages[i].Role == "assistant" {
			return &call.messages[i]
		}
	}
	return nil
}

// TestParentClientToolEndToEnd covers the orchestrator client tool flow: the
// authorized tool is offered to the provider with kind client, the broker
// emits agent.tool.request (tc_ call id, signature block, parsed args),
// Resolve delivers the output, the branch resumes and the history keeps the
// provider call id binding (assistant tool_calls + role=tool tool_call_id).
// No agent.tool.start/complete pair is emitted for the client tool.
func TestParentClientToolEndToEnd(t *testing.T) {
	t.Parallel()

	team := testTeam(nil, member("researcher", nil))
	team.Orchestrator.ExternalToolsEnabled = []ToolSpec{{Name: "send_email"}}
	resolver := &fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "orch-model", RoleSubagent: "sub-model"}}
	provider := newFakeProvider(
		[]providerHandler{
			respondUsage("", 10, 20, clientToolCall("call_1", "send_email", `{"to":"a@b.c"}`)),
			respondUsage("Inviata.", 30, 40),
		},
		nil,
	)
	rt := newTestRuntime(resolver, provider)
	rt.SetClientToolsRegistry(&fakeClientToolsRegistry{defs: []clienttools.Definition{clientToolDef("send_email", time.Hour)}})
	broker := clienttools.NewBroker(&fakeClientSigner{sig: "sig", kid: "kid"}, "cmpl_turn")
	buf := &EventBuffer{}
	req := testRequest("cht_1", testUser("Ciao"))
	req.ClientTools = broker

	done := make(chan struct{})
	var completion Completion
	var runErr error
	go func() {
		defer close(done)
		completion, runErr = rt.ExecuteTurn(context.Background(), req, buf)
	}()

	reqEvent := waitForEvent(t, buf, EventAgentToolRequest)
	payload := reqEvent.Payload
	callID, _ := payload["call_id"].(string)
	if !strings.HasPrefix(callID, "tc_") || len(callID) != 29 {
		t.Fatalf("request call_id = %q, want tc_<ulid> with 29 chars", callID)
	}
	if payload["tool_name"] != "send_email" || payload["kind"] != "client" {
		t.Errorf("request payload = %v, want tool_name send_email / kind client", payload)
	}
	args, ok := payload["args"].(map[string]any)
	if !ok || args["to"] != "a@b.c" {
		t.Errorf("request args = %v, want the parsed object", payload["args"])
	}
	sig, ok := payload["signature"].(map[string]any)
	if !ok || sig["alg"] != "EdDSA" || sig["kid"] != "kid" || sig["sig"] != "sig" {
		t.Errorf("request signature = %v, want alg EdDSA / kid / sig", payload["signature"])
	}
	if reqEvent.Agent == nil || reqEvent.Agent.Role != "orchestrator" {
		t.Errorf("request event agent = %+v, want role orchestrator", reqEvent.Agent)
	}

	if err := broker.Resolve(callID, `{"sent":true}`, false); err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("turn never completed after Resolve")
	}
	if runErr != nil {
		t.Fatalf("ExecuteTurn() error = %v", runErr)
	}
	if completion.Status != StatusSucceeded {
		t.Fatalf("completion.Status = %q, want succeeded", completion.Status)
	}

	events := buf.Events()
	if n := len(eventsOfType(events, EventAgentToolRequest)); n != 1 {
		t.Errorf("agent.tool.request count = %d, want exactly 1", n)
	}
	results := eventsOfType(events, EventAgentToolResult)
	if len(results) != 1 {
		t.Fatalf("agent.tool.result count = %d, want exactly 1", len(results))
	}
	if results[0].Payload["call_id"] != callID || results[0].Payload["output"] != `{"sent":true}` || results[0].Payload["is_error"] != false {
		t.Errorf("result payload = %v, want call_id/output/is_error", results[0].Payload)
	}
	// No start/complete pair for the client tool.
	for _, start := range eventsOfType(events, EventAgentToolStart) {
		if start.Payload["tool_name"] == "send_email" {
			t.Error("agent.tool.start emitted for the client tool, want request/result only")
		}
	}
	for _, complete := range eventsOfType(events, EventAgentToolComplete) {
		if complete.Payload["tool_name"] == "send_email" || complete.Payload["result"] == `{"sent":true}` {
			t.Error("agent.tool.complete emitted for the client tool, want request/result only")
		}
	}

	parentCalls := provider.ParentCalls()
	if len(parentCalls) != 2 {
		t.Fatalf("parent call count = %d, want 2", len(parentCalls))
	}
	// The first call offered send_email as a client tool with registry
	// metadata.
	var tool *Tool
	for i := range parentCalls[0].tools {
		if parentCalls[0].tools[i].Name == "send_email" {
			tool = &parentCalls[0].tools[i]
		}
	}
	if tool == nil {
		t.Fatalf("parent tools = %+v, want send_email offered", parentCalls[0].tools)
	}
	if tool.Kind != ToolKindClient || tool.Description != "desc send_email" || tool.Parameters == nil {
		t.Errorf("send_email tool = %+v, want kind client with registry description/parameters", tool)
	}
	// The second call keeps the provider call id: assistant tool_calls and
	// the role=tool binding.
	asst := lastAssistantMessage(parentCalls[1])
	if asst == nil || len(asst.ToolCalls) != 1 {
		t.Fatalf("second parent call assistant = %+v, want the tool_calls echoed", asst)
	}
	if asst.ToolCalls[0].ID != "call_1" || asst.ToolCalls[0].Name != "send_email" || asst.ToolCalls[0].Arguments != `{"to":"a@b.c"}` {
		t.Errorf("assistant tool_calls = %+v, want call_1/send_email", asst.ToolCalls)
	}
	tools := toolMessages(parentCalls[1])
	if len(tools) != 1 || tools[0].ToolCallID != "call_1" || tools[0].Content != `{"sent":true}` {
		t.Errorf("second parent tool messages = %+v, want ToolCallID call_1 with the resolved output", tools)
	}
}

// TestChildClientToolEndToEnd covers the subagent client tool flow: the child
// sees the tool (intersection of its external_tools_enabled with the
// registry), the broker attributes the request/result events to the child and
// the child history keeps the provider call id binding.
func TestChildClientToolEndToEnd(t *testing.T) {
	t.Parallel()

	researcher := member("researcher", nil)
	researcher.Agent.ExternalToolsEnabled = []ToolSpec{{Name: "send_email"}}
	team := testTeam(nil, researcher)
	resolver := &fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "orch-model", RoleSubagent: "sub-model"}}
	provider := newFakeProvider(
		[]providerHandler{
			respondUsage("", 10, 20, delegateCall("call_1", "Invia", "Invia email", "researcher", "", false)),
			respondUsage("Fatto.", 30, 40),
		},
		[]providerHandler{
			respondUsage("", 5, 6, clientToolCall("call_c1", "send_email", `{"to":"x@y.z"}`)),
			respondUsage("Inviata dal child.", 7, 8),
		},
	)
	rt := newTestRuntime(resolver, provider)
	rt.SetClientToolsRegistry(&fakeClientToolsRegistry{defs: []clienttools.Definition{clientToolDef("send_email", time.Hour)}})
	broker := clienttools.NewBroker(&fakeClientSigner{sig: "sig", kid: "kid"}, "cmpl_turn")
	buf := &EventBuffer{}
	req := testRequest("cht_1", testUser("Vai"))
	req.ClientTools = broker

	done := make(chan struct{})
	var completion Completion
	var runErr error
	go func() {
		defer close(done)
		completion, runErr = rt.ExecuteTurn(context.Background(), req, buf)
	}()

	reqEvent := waitForEvent(t, buf, EventAgentToolRequest)
	if reqEvent.Agent == nil || reqEvent.Agent.Name != "researcher" || reqEvent.Agent.Role != "leaf" {
		t.Fatalf("request event agent = %+v, want the child researcher/leaf", reqEvent.Agent)
	}
	callID, _ := reqEvent.Payload["call_id"].(string)
	if !strings.HasPrefix(callID, "tc_") {
		t.Fatalf("child request call_id = %q, want tc_ prefix", callID)
	}
	if err := broker.Resolve(callID, `{"sent":true}`, false); err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("turn never completed after Resolve")
	}
	if runErr != nil {
		t.Fatalf("ExecuteTurn() error = %v", runErr)
	}
	if completion.Status != StatusSucceeded {
		t.Fatalf("completion.Status = %q, want succeeded", completion.Status)
	}

	events := buf.Events()
	if n := len(eventsOfType(events, EventAgentToolRequest)); n != 1 {
		t.Errorf("agent.tool.request count = %d, want exactly 1", n)
	}
	results := eventsOfType(events, EventAgentToolResult)
	if len(results) != 1 {
		t.Fatalf("agent.tool.result count = %d, want exactly 1", len(results))
	}
	if results[0].Agent == nil || results[0].Agent.Name != "researcher" {
		t.Errorf("result event agent = %+v, want the child", results[0].Agent)
	}
	for _, start := range eventsOfType(events, EventAgentToolStart) {
		if start.Payload["tool_name"] == "send_email" {
			t.Error("agent.tool.start emitted for the child client tool")
		}
	}

	childCalls := provider.ChildCalls()
	if len(childCalls) != 2 {
		t.Fatalf("child call count = %d, want 2", len(childCalls))
	}
	var tool *Tool
	for i := range childCalls[0].tools {
		if childCalls[0].tools[i].Name == "send_email" {
			tool = &childCalls[0].tools[i]
		}
	}
	if tool == nil {
		t.Fatalf("child tools = %+v, want send_email offered", childCalls[0].tools)
	}
	if tool.Kind != ToolKindClient {
		t.Errorf("child send_email kind = %q, want client", tool.Kind)
	}
	asst := lastAssistantMessage(childCalls[1])
	if asst == nil || len(asst.ToolCalls) != 1 || asst.ToolCalls[0].ID != "call_c1" {
		t.Fatalf("child second call assistant = %+v, want tool_calls echoed with call_c1", asst)
	}
	tools := toolMessages(childCalls[1])
	if len(tools) != 1 || tools[0].ToolCallID != "call_c1" || tools[0].Content != `{"sent":true}` {
		t.Errorf("child second call tool messages = %+v, want ToolCallID call_c1", tools)
	}
	if completion.Usage.ToolCalls != 1 {
		t.Errorf("aggregated tool_calls = %d, want 1 (the client tool call)", completion.Usage.ToolCalls)
	}
}

// TestClientToolNotRegisteredInvisible covers the permission model: an
// authorized tool name without a matching workspace registration is dropped
// (log warning) and the agent never sees it.
func TestClientToolNotRegisteredInvisible(t *testing.T) {
	team := testTeam(nil, member("researcher", nil))
	team.Orchestrator.ExternalToolsEnabled = []ToolSpec{{Name: "send_email"}, {Name: "lookup_order"}}
	resolver := &fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "orch-model", RoleSubagent: "sub-model"}}
	provider := newFakeProvider([]providerHandler{respond("ok")}, nil)
	rt := newTestRuntime(resolver, provider)
	// The registry has lookup_order but NOT send_email: send_email is the
	// authorized-but-unregistered tool.
	rt.SetClientToolsRegistry(&fakeClientToolsRegistry{defs: []clienttools.Definition{clientToolDef("lookup_order", time.Hour)}})

	var logBuf bytes.Buffer
	log.SetOutput(&logBuf)
	defer log.SetOutput(os.Stderr)

	buf := &EventBuffer{}
	completion, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Ciao")), buf)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.Status != StatusSucceeded {
		t.Fatalf("completion.Status = %q, want succeeded", completion.Status)
	}

	calls := provider.ParentCalls()
	if len(calls) != 1 {
		t.Fatalf("parent call count = %d, want 1", len(calls))
	}
	for _, tool := range calls[0].tools {
		if tool.Name == "send_email" {
			t.Error("send_email visible to the orchestrator despite no registration")
		}
	}
	found := false
	for _, tool := range calls[0].tools {
		if tool.Name == "lookup_order" {
			found = true
		}
	}
	if !found {
		t.Errorf("lookup_order missing from the offered tools: %+v", calls[0].tools)
	}
	if !strings.Contains(logBuf.String(), "send_email") || !strings.Contains(logBuf.String(), "not registered") {
		t.Errorf("expected a tool_not_registered warning in the log, got:\n%s", logBuf.String())
	}
}

// TestBranchSuspendedDoesNotBlockBackground covers the branch independence: a
// background child launched together with a client tool call keeps running
// (and completes) while the parent branch is suspended on the client tool.
func TestBranchSuspendedDoesNotBlockBackground(t *testing.T) {
	t.Parallel()

	team := testTeam(nil, member("researcher", nil))
	team.Orchestrator.ExternalToolsEnabled = []ToolSpec{{Name: "send_email"}}
	resolver := &fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "orch-model", RoleSubagent: "sub-model"}}
	release := make(chan struct{})
	provider := newFakeProvider(
		[]providerHandler{
			respondUsage("", 10, 20,
				delegateCall("call_1", "BG task", "Prompt BG", "researcher", "", true),
				clientToolCall("call_2", "send_email", `{}`),
			),
			respondUsage("Interim.", 30, 40),
			respondUsage("Finale.", 50, 60),
		},
		[]providerHandler{block(release)},
	)
	rt := newTestRuntime(resolver, provider)
	rt.SetClientToolsRegistry(&fakeClientToolsRegistry{defs: []clienttools.Definition{clientToolDef("send_email", time.Hour)}})
	broker := clienttools.NewBroker(&fakeClientSigner{sig: "sig", kid: "kid"}, "cmpl_turn")
	buf := &EventBuffer{}
	req := testRequest("cht_1", testUser("Vai"))
	req.ClientTools = broker

	done := make(chan struct{})
	var completion Completion
	var runErr error
	go func() {
		defer close(done)
		completion, runErr = rt.ExecuteTurn(context.Background(), req, buf)
	}()

	// The parent is suspended on send_email.
	reqEvent := waitForEvent(t, buf, EventAgentToolRequest)
	callID, _ := reqEvent.Payload["call_id"].(string)

	// The background child started and runs independently: release it and
	// wait for its agent.done WHILE the parent is still suspended.
	started := eventsOfType(buf.Events(), EventAgentStarted)
	var childStarted bool
	for _, s := range started {
		if s.Payload["name"] == "researcher" {
			childStarted = true
		}
	}
	if !childStarted {
		t.Fatal("background child never started while the parent was suspended")
	}
	close(release)
	doneEv := waitForEvent(t, buf, EventAgentDone)
	if doneEv.Payload["status"] != "completed" {
		t.Errorf("background child agent.done status = %v, want completed", doneEv.Payload["status"])
	}

	// The child completed BEFORE the parent branch resumed: the result
	// event is emitted only when we resolve the client tool.
	eventsNow := buf.Events()
	if eventIndex(eventsNow, EventAgentToolResult) != -1 {
		t.Fatal("agent.tool.result appeared before the client tool was resolved")
	}
	if eventIndex(eventsNow, EventAgentDone) == -1 {
		t.Fatal("background child agent.done missing")
	}

	if err := broker.Resolve(callID, `{"sent":true}`, false); err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("turn never completed after Resolve")
	}
	if runErr != nil {
		t.Fatalf("ExecuteTurn() error = %v", runErr)
	}
	if completion.Status != StatusSucceeded {
		t.Fatalf("completion.Status = %q, want succeeded", completion.Status)
	}

	events := buf.Events()
	doneIdx := eventIndex(events, EventAgentDone)
	resultIdx := eventIndex(events, EventAgentToolResult)
	if doneIdx == -1 || resultIdx == -1 || doneIdx > resultIdx {
		t.Errorf("event order: agent.done at %d, agent.tool.result at %d; want done before result", doneIdx, resultIdx)
	}
	if n := len(eventsOfType(events, EventAgentToolRequest)); n != 1 {
		t.Errorf("agent.tool.request count = %d, want exactly 1", n)
	}
	if n := len(eventsOfType(events, EventAgentToolResult)); n != 1 {
		t.Errorf("agent.tool.result count = %d, want exactly 1", n)
	}
	if parentCalls := provider.ParentCalls(); len(parentCalls) != 3 {
		t.Errorf("parent call count = %d, want 3", len(parentCalls))
	}
}

// TestCancelClientToolPropagates covers cancellation: the turn context
// cancellation releases the suspended branch without any result event and
// the turn ends cancelled.
func TestCancelClientToolPropagates(t *testing.T) {
	t.Parallel()

	team := testTeam(nil, member("researcher", nil))
	team.Orchestrator.ExternalToolsEnabled = []ToolSpec{{Name: "send_email"}}
	resolver := &fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "orch-model", RoleSubagent: "sub-model"}}
	provider := newFakeProvider(
		[]providerHandler{respondUsage("", 10, 20, clientToolCall("call_1", "send_email", `{}`))},
		nil,
	)
	rt := newTestRuntime(resolver, provider)
	rt.SetClientToolsRegistry(&fakeClientToolsRegistry{defs: []clienttools.Definition{clientToolDef("send_email", time.Hour)}})
	broker := clienttools.NewBroker(&fakeClientSigner{sig: "sig", kid: "kid"}, "cmpl_turn")
	buf := &EventBuffer{}
	req := testRequest("cht_1", testUser("Vai"))
	req.ClientTools = broker

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	var completion Completion
	go func() {
		defer close(done)
		completion, _ = rt.ExecuteTurn(ctx, req, buf)
	}()

	waitForEvent(t, buf, EventAgentToolRequest)
	cancel()

	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("turn never ended after cancellation")
	}
	if completion.Status != StatusCanceled {
		t.Fatalf("completion.Status = %q, want canceled", completion.Status)
	}
	events := buf.Events()
	if n := len(eventsOfType(events, EventAgentToolRequest)); n != 1 {
		t.Errorf("agent.tool.request count = %d, want exactly 1", n)
	}
	if n := len(eventsOfType(events, EventAgentToolResult)); n != 0 {
		t.Errorf("agent.tool.result count = %d, want 0 on cancellation", n)
	}
	last := events[len(events)-1]
	if last.Type != EventTurnCancelled {
		t.Errorf("last event = %q, want turn.cancelled", last.Type)
	}
}

func TestClientToolsResolutionFailure(t *testing.T) {
	t.Parallel()

	team := testTeam(nil, member("researcher", nil))
	team.Orchestrator.ExternalToolsEnabled = []ToolSpec{{Name: "send_email"}}
	resolver := &fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "orch-model", RoleSubagent: "sub-model"}}
	rt := newTestRuntime(resolver, newFakeProvider(nil, nil))
	rt.SetClientToolsRegistry(&fakeClientToolsRegistry{err: errors.New("db down")})
	buf := &EventBuffer{}

	_, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Vai")), buf)
	if err == nil {
		t.Fatal("ExecuteTurn() error = nil, want the registry failure")
	}
	events := buf.Events()
	if len(events) != 2 || events[0].Type != EventTurnStarted || events[1].Type != EventTurnFailed {
		t.Fatalf("events = %+v, want [turn.started turn.failed]", events)
	}
	if events[1].Payload["code"] != "client_tools_resolution_failed" {
		t.Errorf("turn.failed code = %v, want client_tools_resolution_failed", events[1].Payload["code"])
	}
	if got := len(eventsOfType(events, EventAgentStarted)); got != 0 {
		t.Errorf("agent.started count = %d, want 0", got)
	}
}

func clientToolsOf(call providerCall) []Tool {
	var out []Tool
	for _, tool := range call.tools {
		if tool.Kind == ToolKindClient {
			out = append(out, tool)
		}
	}
	return out
}

func TestClientToolsSharedAcrossProjectWorkspaces(t *testing.T) {
	t.Parallel()

	team := testTeam(nil, member("researcher", nil))
	team.Orchestrator.ExternalToolsEnabled = []ToolSpec{{Name: "send_email"}}
	resolver := &fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "orch-model", RoleSubagent: "sub-model"}}
	provider := newFakeProvider(
		[]providerHandler{respond("ok"), respond("ok")},
		nil,
	)
	rt := newTestRuntime(resolver, provider)
	reg := &fakeProjectClientToolsRegistry{defsByProject: map[string][]clienttools.Definition{
		"prj_01ARZ3NDEKTSV4RRFFQ69G5FAV": {clientToolDef("send_email", time.Hour)},
	}}
	rt.SetClientToolsRegistry(reg)

	for i, ws := range []string{"wsp_1", "wsp_2"} {
		req := testRequest(fmt.Sprintf("cht_%d", i), testUser("Ciao"))
		req.WorkspaceID = ws
		completion, err := rt.ExecuteTurn(context.Background(), req, &EventBuffer{})
		if err != nil {
			t.Fatalf("turn %d (workspace %s) error = %v", i, ws, err)
		}
		if completion.Status != StatusSucceeded {
			t.Fatalf("turn %d (workspace %s) status = %q, want succeeded", i, ws, completion.Status)
		}
	}

	calls := provider.ParentCalls()
	if len(calls) != 2 {
		t.Fatalf("parent call count = %d, want 2", len(calls))
	}
	a, b := clientToolsOf(calls[0]), clientToolsOf(calls[1])
	if len(a) != 1 || len(b) != 1 {
		t.Fatalf("client tools per turn = %d/%d, want 1/1", len(a), len(b))
	}
	for _, tool := range []Tool{a[0], b[0]} {
		if tool.Name != "send_email" || tool.Kind != ToolKindClient || tool.Description != "desc send_email" {
			t.Errorf("offered client tool = %+v, want send_email (kind client) with registry metadata", tool)
		}
	}
	if a[0].Name != b[0].Name || a[0].Description != b[0].Description || a[0].Kind != b[0].Kind || !reflect.DeepEqual(a[0].Parameters, b[0].Parameters) {
		t.Errorf("client tools differ across workspaces: %+v vs %+v", a[0], b[0])
	}
	if got := reg.seenProjects(); len(got) != 2 || got[0] != "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV" || got[1] != "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV" {
		t.Errorf("ForProject calls = %v, want the same project twice", got)
	}
}

func TestClientToolsIsolatedPerProject(t *testing.T) {
	t.Parallel()

	team := testTeam(nil, member("researcher", nil))
	team.Orchestrator.ExternalToolsEnabled = []ToolSpec{{Name: "send_email"}, {Name: "lookup_order"}}
	resolver := &fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "orch-model", RoleSubagent: "sub-model"}}
	provider := newFakeProvider(
		[]providerHandler{respond("ok"), respond("ok")},
		nil,
	)
	rt := newTestRuntime(resolver, provider)
	reg := &fakeProjectClientToolsRegistry{defsByProject: map[string][]clienttools.Definition{
		"prj_01ARZ3NDEKTSV4RRFFQ69G5FAV": {clientToolDef("send_email", time.Hour)},
		"prj_other":                      {clientToolDef("lookup_order", time.Hour)},
	}}
	rt.SetClientToolsRegistry(reg)

	reqA := testRequest("cht_1", testUser("Ciao"))
	reqB := testRequest("cht_2", testUser("Ciao"))
	reqB.ProjectID = "prj_other"
	for i, req := range []CompletionRequest{reqA, reqB} {
		completion, err := rt.ExecuteTurn(context.Background(), req, &EventBuffer{})
		if err != nil {
			t.Fatalf("turn %d error = %v", i, err)
		}
		if completion.Status != StatusSucceeded {
			t.Fatalf("turn %d status = %q, want succeeded", i, completion.Status)
		}
	}

	calls := provider.ParentCalls()
	if len(calls) != 2 {
		t.Fatalf("parent call count = %d, want 2", len(calls))
	}
	names := func(tools []Tool) map[string]bool {
		out := make(map[string]bool)
		for _, tool := range tools {
			out[tool.Name] = true
		}
		return out
	}
	projectOne := names(calls[0].tools)
	if !projectOne["send_email"] || projectOne["lookup_order"] {
		t.Errorf("first project tools = %v, want send_email only (no lookup_order leak)", projectOne)
	}
	projectTwo := names(calls[1].tools)
	if projectTwo["send_email"] || !projectTwo["lookup_order"] {
		t.Errorf("second project tools = %v, want lookup_order only (no send_email leak)", projectTwo)
	}
	if got := reg.seenProjects(); len(got) != 2 || got[0] != "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV" || got[1] != "prj_other" {
		t.Errorf("ForProject calls = %v, want [prj_01ARZ3NDEKTSV4RRFFQ69G5FAV prj_other]", got)
	}
}

type failingRow struct{ err error }

func (r failingRow) Scan(...any) error { return r.err }

type failingRowQueryer struct{ err error }

func (q failingRowQueryer) QueryRow(context.Context, string, ...any) pgx.Row {
	return failingRow{err: q.err}
}

func TestClientToolsDBErrorRedactedInToolError(t *testing.T) {
	t.Parallel()

	rawDBErr := errors.New("failed to connect to `host=pg.internal port=6432 user=envai_ro password=supersecret database=prod`: FATAL: permission denied for table signing_keys")
	kek := base64.StdEncoding.EncodeToString(make([]byte, 32))
	ks, err := clienttools.NewDBKeySource(failingRowQueryer{err: rawDBErr}, kek, clienttools.WithKeyCacheTTL(0))
	if err != nil {
		t.Fatalf("NewDBKeySource() error = %v", err)
	}
	broker := clienttools.NewBroker(clienttools.NewSigner(ks), "cmpl_redaction_test")

	rt := &Runtime{}
	st := &turnState{
		ctx:         context.Background(),
		clientTools: broker,
	}
	res := rt.executeParentClientTool(st, clientToolCall("call_1", "send_email", `{}`), clientToolDef("send_email", time.Minute))
	if !res.isError {
		t.Fatalf("executeParentClientTool() isError = false, want true (content=%q)", res.content)
	}

	var parsed struct {
		Error   string `json:"error"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal([]byte(res.content), &parsed); err != nil {
		t.Fatalf("unmarshal tool error %q: %v", res.content, err)
	}
	if parsed.Error != "client_tools_error" {
		t.Fatalf("error code = %q, want client_tools_error", parsed.Error)
	}
	if !strings.Contains(parsed.Message, clienttools.ErrKeyLoadFailed.Error()) {
		t.Fatalf("message = %q, want %q", parsed.Message, clienttools.ErrKeyLoadFailed.Error())
	}
	for _, forbidden := range []string{"pg.internal", "6432", "envai_ro", "supersecret", "permission denied", "signing_keys"} {
		if strings.Contains(res.content, forbidden) {
			t.Fatalf("tool error %q leaked untrusted DB diagnostic %q", res.content, forbidden)
		}
	}
}
