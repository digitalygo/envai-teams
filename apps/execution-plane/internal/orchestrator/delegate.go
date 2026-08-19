package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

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
}

func delegationDepthGuard(depth, limit int) error {
	return subagent.CheckDepth(depth, limit)
}

func depthFailureResult(err error, background bool) toolResult {
	if background {
		return toolResult{StructuredToolError("depth_limit", err.Error()), true}
	}
	return toolResult{ForegroundErrorToolResult("", "failed", err.Error()), true}
}

func ForegroundLimitError() string {
	return StructuredToolError("task_rejected",
		fmt.Sprintf("foreground delegation limit reached (%d) per turn", maxForegroundDelegationsPerTurn))
}

func (rt *Runtime) executeParentTools(st *runState, calls []ToolCall) ([]toolResult, error) {
	results := make([]toolResult, len(calls))
	var fg []int
	fgArgs := make([]delegateArgs, len(calls))
	accepted := 0

	for i, tc := range calls {
		switch tc.Name {
		case "delegate_task":
			a, err := parseDelegateArgs(tc.Arguments)
			if err != nil {
				results[i] = toolResult{StructuredToolError("invalid_args", ErrInvalidArgsMessage), true}
				continue
			}
			if a.TaskID != "" {
				if ok, text := st.updateActiveTask(a.TaskID, a.Prompt); ok {
					results[i] = toolResult{text, false}
					continue
				}
				results[i] = toolResult{TaskNotActiveError(), true}
				continue
			}
			if err := delegationDepthGuard(st.depth, rt.cfg.SubagentDepth); err != nil {
				results[i] = depthFailureResult(err, a.Background)
				continue
			}
			if a.Background {
				results[i] = rt.runBackgroundDelegate(st, a)
				continue
			}
			if accepted >= maxForegroundDelegationsPerTurn {
				results[i] = toolResult{ForegroundLimitError(), true}
				continue
			}
			accepted++
			fg = append(fg, i)
			fgArgs[i] = a
		default:
			results[i] = toolResult{StructuredToolError("unknown_tool", "unknown tool: "+tc.Name), true}
		}
	}

	if len(fg) > 0 {
		g, gctx := errgroup.WithContext(st.ctx)
		for _, i := range fg {
			i := i
			a := fgArgs[i]
			g.Go(func() error {
				results[i] = rt.runForegroundDelegate(gctx, st, a)
				return nil
			})
		}
		_ = g.Wait()
	}
	return results, nil
}

func (rt *Runtime) runForegroundDelegate(ctx context.Context, st *runState, a delegateArgs) toolResult {
	if gate := rt.foregroundGate(st); gate != nil {
		select {
		case gate <- struct{}{}:
			defer func() { <-gate }()
		case <-ctx.Done():
			return toolResult{ForegroundLimitError(), true}
		}
	}
	member, ok := st.subagentByType(a.SubagentType)
	if !ok {
		return toolResult{ForegroundErrorToolResult("", "failed", UnknownAgentError(a.SubagentType)), true}
	}
	derived := st.derivePermissions(member)
	childModel, err := rt.resolver.ResolveMemberModel(ctx, member.Agent, st.model)
	if err != nil {
		return toolResult{ForegroundErrorToolResult("", "failed", sanitizeError(err)), true}
	}
	child := rt.newChildRun(st, member, derived, a, childModel)
	childCtx, cancel := context.WithCancel(st.ctx)
	child.ctx, child.cancel = childCtx, cancel
	rt.registerChild(child)
	defer rt.unregisterChild(child.id)
	defer cancel()

	if err := st.emit(EventOrchestratorDelegate, st.parent.ID, "", orchestratorRef(st.team), map[string]any{
		"to_agent_id": member.Agent.ID,
		"task":        child.id,
		"inputs":      map[string]any{"description": a.Description, "background": false},
	}); err != nil {
		return toolResult{ForegroundErrorToolResult("", "failed", sanitizeError(err)), true}
	}
	if err := st.emit(EventAgentStarted, child.id, st.parent.ID, child.agent, map[string]any{"goal": a.Description}); err != nil {
		return toolResult{ForegroundErrorToolResult("", "failed", sanitizeError(err)), true}
	}

	out, err := rt.runChild(childCtx, st.team, member, derived, a.Prompt, st.model, child.completion)
	st.completeChild(child, out, err)
	st.aggregateChild(child.completion)
	switch {
	case err == nil:
		_ = st.emit(EventAgentDone, child.id, st.parent.ID, child.agent, map[string]any{"summary": out})
		return toolResult{ForegroundToolResult(child.id, "completed", out), false}
	case errors.Is(err, errChildCancelled):
		_ = st.emit(EventAgentDone, child.id, st.parent.ID, child.agent, map[string]any{"summary": "task cancelled"})
		return toolResult{ForegroundErrorToolResult(child.id, "failed", "task cancelled"), true}
	default:
		_ = st.emit(EventAgentDone, child.id, st.parent.ID, child.agent, map[string]any{"summary": sanitizeError(err)})
		return toolResult{ForegroundErrorToolResult(child.id, "failed", sanitizeError(err)), true}
	}
}

func (rt *Runtime) runBackgroundDelegate(st *runState, a delegateArgs) toolResult {
	member, ok := st.subagentByType(a.SubagentType)
	if !ok {
		return toolResult{StructuredToolError("unknown_agent", "unknown agent type: "+a.SubagentType), true}
	}
	derived := st.derivePermissions(member)
	childModel, err := rt.resolver.ResolveMemberModel(st.ctx, member.Agent, st.model)
	if err != nil {
		return toolResult{StructuredToolError("model_resolution_failed", sanitizeError(err)), true}
	}
	child := rt.newChildRun(st, member, derived, a, childModel)
	childCtx, cancel := context.WithCancel(st.ctx)
	child.ctx, child.cancel = childCtx, cancel
	rt.registerChild(child)

	if err := st.emit(EventOrchestratorDelegate, st.parent.ID, "", orchestratorRef(st.team), map[string]any{
		"to_agent_id": member.Agent.ID,
		"task":        child.id,
		"inputs":      map[string]any{"description": a.Description, "background": true},
	}); err != nil {
		cancel()
		rt.unregisterChild(child.id)
		return toolResult{StructuredToolError("task_rejected", sanitizeError(err)), true}
	}
	if err := st.emit(EventAgentStarted, child.id, st.parent.ID, child.agent, map[string]any{
		"goal":       a.Description,
		"background": true,
	}); err != nil {
		cancel()
		rt.unregisterChild(child.id)
		return toolResult{StructuredToolError("task_rejected", sanitizeError(err)), true}
	}

	switch st.bg.submit(child) {
	case bgRunning, bgQueued:
		return toolResult{BackgroundRunningToolResult(child.id), false}
	default:
		cancel()
		rt.unregisterChild(child.id)
		return toolResult{BackgroundCapacityError(), true}
	}
}

type childRun struct {
	id          string
	description string
	role        string
	agent       *AgentRef
	completion  *Completion
	member      Member
	derived     subagent.PermissionSet
	prompt      string
	st          *runState
	ctx         context.Context
	cancel      context.CancelFunc

	mu      sync.Mutex
	updates []string
}

func (c *childRun) deliverUpdate(text string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.updates) >= maxChildUpdateBuffer {
		return errUpdateBufferFull
	}
	c.updates = append(c.updates, text)
	return nil
}

func (c *childRun) drainUpdates() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.updates) == 0 {
		return nil
	}
	out := c.updates
	c.updates = nil
	return out
}

func (rt *Runtime) newChildRun(st *runState, member Member, derived subagent.PermissionSet, a delegateArgs, model string) *childRun {
	role := member.Role
	if role == "" {
		role = "leaf"
	}
	c := &Completion{
		ID:                 NewCompletionID(),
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
	return &childRun{
		id:          c.ID,
		description: a.Description,
		role:        role,
		agent:       &AgentRef{ID: member.Agent.ID, Name: member.Agent.Name, Role: role},
		completion:  c,
		member:      member,
		derived:     derived,
		prompt:      a.Prompt,
		st:          st,
	}
}

func (rt *Runtime) registerChild(child *childRun) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.children[child.id] = child
}

func (rt *Runtime) unregisterChild(id string) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	delete(rt.children, id)
}

func (rt *Runtime) lookupChild(id string) (*childRun, bool) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	c, ok := rt.children[id]
	return c, ok
}

func (rt *Runtime) foregroundGate(st *runState) chan struct{} {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if ar, ok := rt.active[st.req.ChatID]; ok {
		return ar.fg
	}
	return nil
}

func (st *runState) subagentByType(name string) (Member, bool) {
	for _, m := range st.team.Subagents() {
		if m.Agent.Name == name {
			return m, true
		}
	}
	return Member{}, false
}

func (st *runState) derivePermissions(member Member) subagent.PermissionSet {
	child := subagent.PermissionSet(member.Agent.Permissions)
	if len(child) == 0 {
		child = subagent.ExplorePermissionSet()
	}
	return subagent.DeriveSubagentPermission(subagent.PermissionSet(st.perms), child, st.rt.primaryTools...)
}

func (st *runState) updateActiveTask(taskID, prompt string) (bool, string) {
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

func (st *runState) completeChild(child *childRun, out string, err error) {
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
