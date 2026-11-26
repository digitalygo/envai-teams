package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

// providerCall records one Chat invocation for assertions.
type providerCall struct {
	model    string
	messages []Message
	tools    []Tool
	ctxDone  bool
}

// providerHandler is one scripted Chat response. Handlers are consumed FIFO;
// a handler may block on channels and must honor ctx so cancellation tests
// can observe ctx.Done.
type providerHandler func(ctx context.Context, call providerCall) (ProviderResponse, error)

// fakeProvider is a scripted Provider for runtime tests: no network, no
// Postgres. Parent calls (offered the delegate tool) and child calls
// (knowledge/code tools or none) have SEPARATE FIFO handler queues, so a
// background child goroutine never races the parent's continued turn for a
// scripted response.
type fakeProvider struct {
	mu             sync.Mutex
	calls          []providerCall
	parentHandlers []providerHandler
	childHandlers  []providerHandler
	titleHandlers  []providerHandler
	scopes         []usage.Scope
}

// newFakeProvider returns a provider serving the given parent and child
// handlers in FIFO order; an unscripted call fails with an error.
func newFakeProvider(parentHandlers, childHandlers []providerHandler) *fakeProvider {
	return &fakeProvider{parentHandlers: parentHandlers, childHandlers: childHandlers}
}

// Chat implements Provider.
func (f *fakeProvider) Chat(ctx context.Context, model string, messages []Message, tools []Tool) (ProviderResponse, error) {
	f.mu.Lock()
	call := providerCall{
		model:    model,
		messages: cloneMessages(messages),
		tools:    append([]Tool(nil), tools...),
		ctxDone:  ctx.Err() != nil,
	}
	f.calls = append(f.calls, call)
	if scope, ok := usage.FromContext(ctx); ok {
		f.scopes = append(f.scopes, scope)
	}
	var queue *[]providerHandler
	switch {
	case isTitleCall(call):
		queue = &f.titleHandlers
	case isParentTools(tools):
		queue = &f.parentHandlers
	default:
		queue = &f.childHandlers
	}
	var h providerHandler
	if len(*queue) > 0 {
		h = (*queue)[0]
		*queue = (*queue)[1:]
	}
	f.mu.Unlock()
	if h == nil {
		return ProviderResponse{}, errors.New("fake provider: no scripted response")
	}
	return h(ctx, call)
}

func isTitleCall(call providerCall) bool {
	if len(call.tools) != 0 || len(call.messages) != 2 {
		return false
	}
	return call.messages[0].Role == "system" &&
		call.messages[0].Content == chatTitleSystemPrompt &&
		call.messages[1].Role == "user"
}

// isParentTools reports whether the offered tools belong to the
// orchestrator, which always receives the delegate_task tool; subagents
// receive knowledge/code tools or none.
func isParentTools(tools []Tool) bool {
	for _, t := range tools {
		if t.Name == "delegate_task" {
			return true
		}
	}
	return false
}

// Calls returns a copy of all recorded calls.
func (f *fakeProvider) Calls() []providerCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := append([]providerCall(nil), f.calls...)
	for i := range out {
		out[i].messages = cloneMessages(out[i].messages)
	}
	return out
}

// CallCount returns the number of recorded calls.
func (f *fakeProvider) ScopesByPurpose(purpose string) []usage.Scope {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]usage.Scope, 0)
	for _, scope := range f.scopes {
		if scope.Purpose == purpose {
			out = append(out, scope)
		}
	}
	return out
}

func (f *fakeProvider) CallCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

// ParentCalls returns the recorded orchestrator calls (offered the delegate
// tool), in order.
func (f *fakeProvider) ParentCalls() []providerCall {
	out := make([]providerCall, 0)
	for _, c := range f.Calls() {
		if isParentTools(c.tools) {
			out = append(out, c)
		}
	}
	return out
}

func (f *fakeProvider) TitleCalls() []providerCall {
	out := make([]providerCall, 0)
	for _, c := range f.Calls() {
		if isTitleCall(c) {
			out = append(out, c)
		}
	}
	return out
}

// ChildCalls returns the recorded child calls (no delegate tool offered), in
// order.
func (f *fakeProvider) ChildCalls() []providerCall {
	out := make([]providerCall, 0)
	for _, c := range f.Calls() {
		if !isParentTools(c.tools) && !isTitleCall(c) {
			out = append(out, c)
		}
	}
	return out
}

// waitForCalls polls until at least n provider calls are recorded.
func waitForCalls(t *testing.T, p *fakeProvider, n int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if p.CallCount() >= n {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("provider call count = %d, want >= %d", p.CallCount(), n)
}

func respond(content string, toolCalls ...ToolCall) providerHandler {
	return respondUsage(content, 10, 20, toolCalls...)
}

func respondUsage(content string, promptTokens, completionTokens int, toolCalls ...ToolCall) providerHandler {
	return respondUsageCost(content, promptTokens, completionTokens, 0, toolCalls...)
}

func respondUsageCost(content string, promptTokens, completionTokens int, costUSD float64, toolCalls ...ToolCall) providerHandler {
	return func(ctx context.Context, call providerCall) (ProviderResponse, error) {
		return ProviderResponse{
			Message:          AssistantMessage{Role: "assistant", Content: content, ToolCalls: toolCalls},
			PromptTokens:     promptTokens,
			CompletionTokens: completionTokens,
			CostUSD:          costUSD,
			CostPresent:      true,
			Model:            call.model,
		}, nil
	}
}

// respondErr returns a handler yielding a provider error.
func respondErr(err error) providerHandler {
	return func(context.Context, providerCall) (ProviderResponse, error) {
		return ProviderResponse{}, err
	}
}

// block returns a handler that waits for release or ctx cancellation.
func block(release <-chan struct{}) providerHandler {
	return func(ctx context.Context, call providerCall) (ProviderResponse, error) {
		select {
		case <-release:
			return ProviderResponse{
				Message:          AssistantMessage{Role: "assistant", Content: "released"},
				PromptTokens:     1,
				CompletionTokens: 1,
				Model:            call.model,
			}, nil
		case <-ctx.Done():
			return ProviderResponse{}, ctx.Err()
		}
	}
}

// delegateCall builds a delegate_task tool call with JSON arguments.
func delegateCall(id, description, prompt, agentType, taskID string, background bool) ToolCall {
	args := map[string]any{
		"description":   description,
		"prompt":        prompt,
		"subagent_type": agentType,
	}
	if taskID != "" {
		args["task_id"] = taskID
	}
	if background {
		args["background"] = true
	}
	b, _ := json.Marshal(args)
	return ToolCall{ID: id, Name: "delegate_task", Arguments: string(b)}
}

// runningTaskID extracts the child completion id from the first running-ack
// tool message of a parent history (used to script same-task_id calls whose
// ids are generated at runtime).
var runningTaskIDRe = regexp.MustCompile(`<task id="(cmpl_[A-Za-z0-9_\-]{1,64})" state="running">`)

// completedTaskID extracts the child completion id from the first completed
// foreground wrapper of a parent history.
var completedTaskIDRe = regexp.MustCompile(`<task id="(cmpl_[A-Za-z0-9_\-]{1,64})" state="completed">`)

// failedTaskID extracts the child completion id from the first failed
// foreground wrapper of a parent history.
var failedTaskIDRe = regexp.MustCompile(`<task id="(cmpl_[A-Za-z0-9_\-]{1,64})" state="failed">`)

// taskIDFromMessages finds the first child id in the tool messages of a
// parent history matching re.
func taskIDFromMessages(messages []Message, re *regexp.Regexp) string {
	for _, m := range messages {
		if m.Role != "tool" {
			continue
		}
		if match := re.FindStringSubmatch(m.Content); match != nil {
			return match[1]
		}
	}
	return ""
}

// fakeResolver is a scripted TeamResolver: it returns a fixed team and
// implements the request > config > default model cascade without
// availability checks (the real availability behavior lives in Store).
type fakeResolver struct {
	contextWindow int
	team          TeamDefinition
	defaults      map[string]string
	teamErr       error
}

// ResolveTeam implements TeamResolver.
func (r *fakeResolver) ResolveTeam(context.Context, string, string, string) (TeamDefinition, error) {
	return r.team, r.teamErr
}

// ResolveOrchestratorModel implements TeamResolver.
func (r *fakeResolver) ResolveOrchestratorModel(_ context.Context, requested string, def AgentDefinition) (string, error) {
	if requested != "" {
		return requested, nil
	}
	if def.Model != "" {
		return def.Model, nil
	}
	return r.defaults[RoleOrchestrator], nil
}

// ResolveMemberModel implements TeamResolver.
func (r *fakeResolver) ResolveMemberModel(_ context.Context, member AgentDefinition, parentEffective string) (string, error) {
	if member.Model != "" {
		return member.Model, nil
	}
	if parentEffective != "" {
		return parentEffective, nil
	}
	return r.defaults[RoleSubagent], nil
}

func (r *fakeResolver) ModelContextWindow(context.Context, string) (int, error) {
	if r.contextWindow > 0 {
		return r.contextWindow, nil
	}
	return 128000, nil
}

func (r *fakeResolver) ModelInputModalities(context.Context, string) ([]string, error) {
	return []string{"text", "file", "image", "audio", "video"}, nil
}

// testTeam builds a TeamDefinition with the given members and an orchestrator
// with the given permissions.
func testTeam(orchPerms PermissionSet, members ...Member) TeamDefinition {
	return TeamDefinition{
		ID:   "team_test",
		Name: "Test team",
		Orchestrator: AgentDefinition{
			ID:          "agt_orchestrator",
			Name:        "orchestrator",
			Mode:        ModePrimary,
			Permissions: orchPerms,
		},
		Members: members,
	}
}

// member builds a subagent member in position order.
func member(name string, perms PermissionSet) Member {
	return Member{
		Agent: AgentDefinition{
			ID:          "agt_" + name,
			Name:        name,
			Mode:        ModeSubagent,
			Permissions: perms,
		},
		Position: 0,
		Role:     "leaf",
	}
}

// testRequest builds a completion request for chatID with the given messages.
func testRequest(chatID string, messages ...Message) CompletionRequest {
	return CompletionRequest{
		ProjectID:   "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		APIKeyID:    "key_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		WorkspaceID: "wsp_1",
		ChatID:      chatID,
		Messages:    messages,
	}
}

// testUser returns a user message.
func testUser(content string) Message {
	return Message{Role: "user", Content: content}
}

// newTestRuntime builds a Runtime with depth limit 1 (the production default)
// driving the given resolver and provider.
func newTestRuntime(resolver TeamResolver, provider Provider) *Runtime {
	return NewRuntime(resolver, provider, subagent.Config{SubagentDepth: 1})
}

// eventsOfType filters buffered events by type.
func eventsOfType(evs []Event, typ string) []Event {
	out := make([]Event, 0)
	for _, e := range evs {
		if e.Type == typ {
			out = append(out, e)
		}
	}
	return out
}

func agentDoneFor(evs []Event, instanceID string) (Event, bool) {
	for _, e := range eventsOfType(evs, EventAgentDone) {
		if e.Agent != nil && e.Agent.InstanceID == instanceID {
			return e, true
		}
	}
	return Event{}, false
}

// firstPayload returns the payload of the first event of typ, or nil.
func firstPayload(evs []Event, typ string) map[string]any {
	for _, e := range evs {
		if e.Type == typ {
			return e.Payload
		}
	}
	return nil
}

// toolMessages returns the role "tool" messages of a recorded call.
func toolMessages(call providerCall) []Message {
	out := make([]Message, 0)
	for _, m := range call.messages {
		if m.Role == "tool" {
			out = append(out, m)
		}
	}
	return out
}

// userMessages returns the role "user" messages of a recorded call.
func userMessages(call providerCall) []Message {
	out := make([]Message, 0)
	for _, m := range call.messages {
		if m.Role == "user" {
			out = append(out, m)
		}
	}
	return out
}

// firstSystem returns the content of the first role "system" message of a
// recorded call (the runtime system prompt is always index 0).
func firstSystem(call providerCall) string {
	for _, m := range call.messages {
		if m.Role == "system" {
			return m.Content
		}
	}
	return ""
}
