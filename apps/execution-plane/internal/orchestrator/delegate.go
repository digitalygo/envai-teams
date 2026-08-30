package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/digitalygo/envai-api/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-api/apps/execution-plane/internal/subagent"
	"golang.org/x/sync/errgroup"
)

type delegateArgs struct {
	Description  string `json:"description"`
	Prompt       string `json:"prompt"`
	SubagentType string `json:"subagent_type"`
	TaskID       string `json:"task_id"`
	Background   bool   `json:"background"`
}

func parseDelegateArgs(raw string) (delegateArgs, error) {
	m, err := ParseToolArguments(raw)
	if err != nil {
		return delegateArgs{}, err
	}
	b, err := json.Marshal(m)
	if err != nil {
		return delegateArgs{}, err
	}
	var a delegateArgs
	if err := json.Unmarshal(b, &a); err != nil {
		return delegateArgs{}, err
	}
	return a, nil
}

type toolResult struct {
	content string
	isError bool
	fatal   bool
}

func delegationDepthGuard(depth, limit int) error {
	return subagent.CheckDepth(depth, limit)
}

func depthFailureResult(err error, background bool) toolResult {
	if background {
		return toolResult{content: StructuredToolError("depth_limit", err.Error()), isError: true}
	}
	return toolResult{content: ForegroundErrorToolResult("", "failed", err.Error()), isError: true}
}

func ForegroundLimitError() string {
	return StructuredToolError("task_rejected",
		fmt.Sprintf("foreground delegation limit reached (%d) per turn", maxForegroundDelegationsPerTurn))
}

func (rt *Runtime) executeParentTools(st *turnState, calls []ToolCall) ([]toolResult, error) {
	results := make([]toolResult, len(calls))
	var fg []int
	fgArgs := make([]delegateArgs, len(calls))
	accepted := 0

	for i, tc := range calls {
		switch tc.Name {
		case "delegate_task":
			a, err := parseDelegateArgs(tc.Arguments)
			if err != nil {
				results[i] = toolResult{content: StructuredToolError("invalid_args", ErrInvalidArgsMessage), isError: true}
				continue
			}
			if a.TaskID != "" {
				if ok, text := st.updateActiveTask(a.TaskID, a.Prompt); ok {
					results[i] = toolResult{content: text, isError: false}
					continue
				}
				results[i] = toolResult{content: TaskNotActiveError(), isError: true}
				continue
			}
			if err := delegationDepthGuard(st.depth, rt.cfg.SubagentDepth); err != nil {
				results[i] = depthFailureResult(err, a.Background)
				continue
			}
			if a.Background {
				results[i] = rt.startBackgroundDelegate(st, a)
				continue
			}
			if accepted >= maxForegroundDelegationsPerTurn {
				results[i] = toolResult{content: ForegroundLimitError(), isError: true}
				continue
			}
			accepted++
			fg = append(fg, i)
			fgArgs[i] = a
		case "register_artifact":
			results[i] = rt.executeParentRegisterArtifactTool(st, tc)
		case "generate_image":
			results[i] = rt.executeParentImageTool(st, tc)
		default:
			// Client tools authorized for the orchestrator are delegated to
			// the per-turn broker, never to the built-in executor; the
			// broker signs the request, emits agent.tool.request and blocks
			// the branch until the client posts tool-output (or the timeout
			// fires, or the turn is cancelled). The provider call id of the
			// tool call stays the message binding: the loop pairs each
			// result with the matching ToolCall.ID.
			if def, ok := st.parentClientToolByName[tc.Name]; ok {
				results[i] = rt.executeParentClientTool(st, tc, def)
				continue
			}
			results[i] = toolResult{content: StructuredToolError("unknown_tool", "unknown tool: "+tc.Name), isError: true}
		}
	}

	if len(fg) > 0 {
		g, gctx := errgroup.WithContext(st.ctx)
		for _, i := range fg {
			i := i
			a := fgArgs[i]
			g.Go(func() error {
				results[i] = rt.executeForegroundDelegate(gctx, st, a)
				return nil
			})
		}
		_ = g.Wait()
	}
	for _, r := range results {
		if r.fatal {
			return results, errToolLoop
		}
	}
	return results, nil
}

// executeParentClientTool runs one client tool call of the orchestrator
// through the per-turn broker: the broker signs the request, emits
// agent.tool.request, waits for the client output (or the deadline) and
// returns the tool message content the loop appends as role=tool. A nil
// broker or a registry not configured answers a structured error; a broken
// request emission fails the turn (the stream is unusable anyway).
func (rt *Runtime) executeParentClientTool(st *turnState, tc ToolCall, def clienttools.Definition) toolResult {
	if st.clientTools == nil {
		return toolResult{content: StructuredToolError("client_tools_error", "client tools are not configured for this chat"), isError: true}
	}
	output, isError, err := st.clientTools.Request(st.ctx, def, json.RawMessage(tc.Arguments), parentClientToolEmit(st))
	if err != nil {
		return toolResult{content: StructuredToolError("client_tools_error", sanitizeError(err)), isError: true}
	}
	return toolResult{content: output, isError: isError}
}

func (rt *Runtime) executeForegroundDelegate(ctx context.Context, st *turnState, a delegateArgs) toolResult {
	if gate := rt.foregroundGate(st); gate != nil {
		select {
		case gate <- struct{}{}:
			defer func() { <-gate }()
		case <-ctx.Done():
			return toolResult{content: ForegroundLimitError(), isError: true}
		}
	}
	member, ok := st.subagentByType(a.SubagentType)
	if !ok {
		return toolResult{content: ForegroundErrorToolResult("", "failed", UnknownAgentError(a.SubagentType)), isError: true}
	}
	derived := st.derivePermissions(member)
	childModel, err := rt.resolver.ResolveMemberModel(ctx, member.Agent, st.model)
	if err != nil {
		return toolResult{content: ForegroundErrorToolResult("", "failed", sanitizeError(err)), isError: true}
	}
	child := rt.newChildTask(st, member, derived, a, childModel)
	childCtx, cancel := context.WithCancel(st.ctx)
	child.ctx, child.cancel = childCtx, cancel
	rt.registerChild(child)
	defer rt.unregisterChild(child.id)
	defer cancel()

	if err := st.emit(EventAgentDelegated, orchestratorRef(st.team, st.parentInstanceID), map[string]any{
		"child_instance_id": childInstanceID(child),
		"child_name":        member.Agent.Name,
		"mode":              "foreground",
		"title":             a.Description,
		"task":              a.Prompt,
	}); err != nil {
		return toolResult{content: ForegroundErrorToolResult("", "failed", sanitizeError(err)), isError: true}
	}
	if err := st.emit(EventAgentStarted, child.agent, map[string]any{
		"name":      child.agent.Name,
		"role":      child.agent.Role,
		"model":     child.completion.Model,
		"parent_id": st.parentInstanceID,
	}); err != nil {
		return toolResult{content: ForegroundErrorToolResult("", "failed", sanitizeError(err)), isError: true}
	}

	out, taskErr := rt.executeChild(childCtx, st.team, member, derived, a.Prompt, st.model, child.completion)
	st.completeChild(child, out, taskErr)
	st.aggregateChild(child.completion)
	switch {
	case taskErr == nil:
		_ = st.emit(EventAgentDone, child.agent, map[string]any{
			"status":      "completed",
			"summary":     out,
			"usage":       usageMapForChild(child),
			"duration_ms": durationMsForChild(child),
		})
		return toolResult{content: ForegroundToolResult(child.id, "completed", out), isError: false}
	case errors.Is(taskErr, errChildCancelled):
		_ = st.emit(EventAgentDone, child.agent, map[string]any{
			"status":      "cancelled",
			"summary":     "task cancelled",
			"usage":       usageMapForChild(child),
			"duration_ms": durationMsForChild(child),
		})
		return toolResult{content: ForegroundErrorToolResult(child.id, "failed", "task cancelled"), isError: true}
	case errors.Is(taskErr, errToolLoop):
		_ = st.emit(EventAgentDone, child.agent, map[string]any{
			"status":      "failed",
			"summary":     sanitizeError(taskErr),
			"usage":       usageMapForChild(child),
			"duration_ms": durationMsForChild(child),
		})
		return toolResult{content: ForegroundErrorToolResult(child.id, "failed", sanitizeError(taskErr)), isError: true, fatal: true}
	default:
		_ = st.emit(EventAgentDone, child.agent, map[string]any{
			"status":      "failed",
			"summary":     sanitizeError(taskErr),
			"usage":       usageMapForChild(child),
			"duration_ms": durationMsForChild(child),
		})
		return toolResult{content: ForegroundErrorToolResult(child.id, "failed", sanitizeError(taskErr)), isError: true}
	}
}

func (rt *Runtime) startBackgroundDelegate(st *turnState, a delegateArgs) toolResult {
	member, ok := st.subagentByType(a.SubagentType)
	if !ok {
		return toolResult{content: StructuredToolError("unknown_agent", "unknown agent type: "+a.SubagentType), isError: true}
	}
	derived := st.derivePermissions(member)
	childModel, err := rt.resolver.ResolveMemberModel(st.ctx, member.Agent, st.model)
	if err != nil {
		return toolResult{content: StructuredToolError("model_resolution_failed", sanitizeError(err)), isError: true}
	}
	child := rt.newChildTask(st, member, derived, a, childModel)
	childCtx, cancel := context.WithCancel(st.ctx)
	child.ctx, child.cancel = childCtx, cancel
	rt.registerChild(child)

	if err := st.emit(EventAgentDelegated, orchestratorRef(st.team, st.parentInstanceID), map[string]any{
		"child_instance_id": childInstanceID(child),
		"child_name":        member.Agent.Name,
		"mode":              "background",
		"title":             a.Description,
		"task":              a.Prompt,
	}); err != nil {
		cancel()
		rt.unregisterChild(child.id)
		return toolResult{content: StructuredToolError("task_rejected", sanitizeError(err)), isError: true}
	}
	if err := st.emit(EventAgentStarted, child.agent, map[string]any{
		"name":      child.agent.Name,
		"role":      child.agent.Role,
		"model":     child.completion.Model,
		"parent_id": st.parentInstanceID,
	}); err != nil {
		cancel()
		rt.unregisterChild(child.id)
		return toolResult{content: StructuredToolError("task_rejected", sanitizeError(err)), isError: true}
	}

	switch st.bg.submit(child) {
	case bgRunning, bgQueued:
		return toolResult{content: BackgroundRunningToolResult(child.id), isError: false}
	default:
		cancel()
		rt.unregisterChild(child.id)
		return toolResult{content: BackgroundCapacityError(), isError: true}
	}
}

type childTask struct {
	id          string
	description string
	role        string
	agent       *AgentRef
	completion  *Completion
	member      Member
	derived     subagent.PermissionSet
	prompt      string
	st          *turnState
	ctx         context.Context
	cancel      context.CancelFunc

	mu      sync.Mutex
	updates []string
}

func (c *childTask) deliverUpdate(text string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.updates) >= maxChildUpdateBuffer {
		return errUpdateBufferFull
	}
	c.updates = append(c.updates, text)
	return nil
}

func (c *childTask) drainUpdates() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.updates) == 0 {
		return nil
	}
	out := c.updates
	c.updates = nil
	return out
}

func (rt *Runtime) newChildTask(st *turnState, member Member, derived subagent.PermissionSet, a delegateArgs, model string) *childTask {
	role := member.Role
	if role == "" {
		role = "leaf"
	}
	c := &Completion{
		ID:                 NewCompletionID(),
		InstanceID:         NewInstanceID(),
		WorkspaceID:        st.req.WorkspaceID,
		ChatID:             st.req.ChatID,
		TeamID:             st.team.ID,
		ParentCompletionID: st.parent.ID,
		AgentID:            member.Agent.ID,
		AgentName:          member.Agent.Name,
		AgentRole:          role,
		Model:              model,
		Status:             StatusRunning,
		StartedAt:          time.Now().UTC(),
	}
	return &childTask{
		id:          c.ID,
		description: a.Description,
		role:        role,
		agent:       &AgentRef{InstanceID: c.InstanceID, Name: member.Agent.Name, Role: role, ParentID: st.parentInstanceID},
		completion:  c,
		member:      member,
		derived:     derived,
		prompt:      a.Prompt,
		st:          st,
	}
}

// childInstanceID returns the ATP instance id of a child agent.
func childInstanceID(child *childTask) string {
	return child.completion.InstanceID
}

// usageMapForChild builds the ATP usage object of a child completion.
func usageMapForChild(child *childTask) map[string]any {
	return usageMap(child.completion, child.completion.Usage)
}

// durationMsForChild returns the wall-clock duration of a child completion in
// milliseconds (0 when the child never finished).
func durationMsForChild(child *childTask) int64 {
	return durationMs(child.completion.StartedAt, child.completion.FinishedAt)
}

// statusFor maps a child task error to the ATP agent.done status.
func statusFor(err error) string {
	switch {
	case err == nil:
		return "completed"
	case errors.Is(err, errChildCancelled):
		return "cancelled"
	default:
		return "failed"
	}
}

func (rt *Runtime) registerChild(child *childTask) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.children[child.id] = child
}

func (rt *Runtime) unregisterChild(id string) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	delete(rt.children, id)
}

func (rt *Runtime) lookupChild(id string) (*childTask, bool) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	c, ok := rt.children[id]
	return c, ok
}

func (rt *Runtime) foregroundGate(st *turnState) chan struct{} {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if ar, ok := rt.active[st.req.ChatID]; ok {
		return ar.fg
	}
	return nil
}

func (st *turnState) subagentByType(name string) (Member, bool) {
	for _, m := range st.team.Subagents() {
		if m.Agent.Name == name {
			return m, true
		}
	}
	return Member{}, false
}

func (st *turnState) derivePermissions(member Member) subagent.PermissionSet {
	child := subagent.PermissionSet(member.Agent.Permissions)
	if len(child) == 0 {
		child = subagent.ExplorePermissionSet()
	}
	return subagent.DeriveSubagentPermission(subagent.PermissionSet(st.perms), child, st.rt.primaryTools...)
}

func (st *turnState) updateActiveTask(taskID, prompt string) (bool, string) {
	if !ValidCompletionID(taskID) {
		return false, ""
	}
	child, ok := st.rt.lookupChild(taskID)
	if !ok || child.st != st {
		return false, ""
	}
	if err := child.deliverUpdate(prompt); err != nil {
		if errors.Is(err, errUpdateBufferFull) {
			return true, StructuredToolError("context_update_buffer_full", "task context update buffer is full")
		}
		return true, StructuredToolError("task_persistence", "context update could not be persisted")
	}
	return true, BackgroundTaskUpdated()
}

func (st *turnState) completeChild(child *childTask, out string, err error) {
	c := child.completion
	c.FinishedAt = time.Now().UTC()
	switch {
	case err == nil:
		c.Status = StatusSucceeded
		c.FinishReason = FinishStop
	case errors.Is(err, errChildCancelled):
		c.Status = StatusCanceled
		c.FinishReason = FinishCanceled
	default:
		c.Status = StatusFailed
		c.FinishReason = FinishError
	}
}
