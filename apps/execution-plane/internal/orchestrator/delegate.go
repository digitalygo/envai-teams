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

// delegateArgs is the parsed delegate_task call.
type delegateArgs struct {
	Description  string `json:"description"`
	Prompt       string `json:"prompt"`
	SubagentType string `json:"subagent_type"`
	TaskID       string `json:"task_id"`
	Background   bool   `json:"background"`
}

// parseDelegateArgs parses a delegate_task arguments object. Malformed input
// (non-object JSON, wrong field types) yields an error mapped by the caller to
// the invalid_args structured error.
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

// toolResult is one executed tool call's outcome, tagged with the assistant
// call it answers. Results are appended as role "tool" messages in the
// ORIGINAL call order.
type toolResult struct {
	content string
	isError bool
}

// delegationDepthGuard fails when the DELEGATING completion's depth has
// reached the subagent depth limit (DRC orchestration §7: "depth = number of
// parents up to the root; fail when depth >= subagent_depth"). The orchestrator
// root has depth 0, so with the default limit 1 the orchestrator may delegate
// (child depth 1) but a depth-1 child may not.
func delegationDepthGuard(depth, limit int) error {
	return subagent.CheckDepth(depth, limit)
}

// depthFailureResult renders the tool result for a delegation refused by the
// depth guard: a failed wrapper for foreground, a structured error for
// background. No child is created.
func depthFailureResult(err error, background bool) toolResult {
	if background {
		return toolResult{StructuredToolError("depth_limit", err.Error()), true}
	}
	return toolResult{ForegroundErrorToolResult("", "failed", err.Error()), true}
}

// ForegroundLimitError renders the structured tool error returned when a
// foreground delegation is refused by a foreground bound: the per-turn cap
// (maxForegroundDelegationsPerTurn) or the concurrency gate
// (maxForegroundConcurrency). Both bounds reject WITHOUT creating a child;
// the message names the per-turn cap, which is the bound a rejected call
// most commonly hits.
func ForegroundLimitError() string {
	return StructuredToolError("task_rejected",
		fmt.Sprintf("foreground delegation limit reached (%d) per turn", maxForegroundDelegationsPerTurn))
}

// executeParentTools executes every tool call of an assistant turn and
// collects the outcomes in the ORIGINAL call order. Foreground delegations
// run in parallel via errgroup all-settled (one failure never aborts
// siblings); background delegations are admitted and ack immediately. A
// per-turn cap bounds NEW foreground delegations
// (maxForegroundDelegationsPerTurn): calls beyond the cap are rejected with
// the structured task_rejected error and no child is created (amplification
// DoS defense).
func (rt *Runtime) executeParentTools(st *runState, calls []ToolCall) ([]toolResult, error) {
	results := make([]toolResult, len(calls))
	var fg []int
	fgArgs := make([]delegateArgs, len(calls))
	// accepted counts the NEW foreground delegations admitted this turn;
	// task_id updates and background delegations never consume it (they have
	// their own bounds).
	accepted := 0

	for i, tc := range calls {
		switch tc.Name {
		case "delegate_task":
			a, err := parseDelegateArgs(tc.Arguments)
			if err != nil {
				results[i] = toolResult{StructuredToolError("invalid_args", ErrInvalidArgsMessage), true}
				continue
			}
			// A task_id on a still-active child is a context update, not a
			// new child; on an unknown/terminal id it is a structured error.
			if a.TaskID != "" {
				if ok, text := st.updateActiveTask(a.TaskID, a.Prompt); ok {
					results[i] = toolResult{text, false}
					continue
				}
				results[i] = toolResult{TaskNotActiveError(), true}
				continue
			}
			// The depth guard applies to the delegating completion's depth;
			// on failure no child is ever created.
			if err := delegationDepthGuard(st.depth, rt.cfg.SubagentDepth); err != nil {
				results[i] = depthFailureResult(err, a.Background)
				continue
			}
			if a.Background {
				results[i] = rt.runBackgroundDelegate(st, a)
				continue
			}
			// Per-turn foreground cap: every call beyond
			// maxForegroundDelegationsPerTurn is rejected with the structured
			// task_rejected error and is NOT executed (no child, no provider
			// call).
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
		// all-settled: Wait never returns an error that aborts the turn.
		_ = g.Wait()
	}
	return results, nil
}

// runForegroundDelegate creates a child completion and runs its full child
// loop synchronously, returning the delimited tool result for the parent.
// Before creating the child it acquires a slot of the run's foreground
// concurrency gate (maxForegroundConcurrency): an exhausted gate rejects the
// call with the same structured task_rejected error as the per-turn cap, so a
// run never has more than maxForegroundConcurrency foreground children in
// flight (amplification DoS defense).
func (rt *Runtime) runForegroundDelegate(ctx context.Context, st *runState, a delegateArgs) toolResult {
	// Acquire the concurrency slot BEFORE creating the child: a full gate
	// rejects without spawning any child. The select on ctx.Done keeps a
	// cancelled run from blocking forever on the gate; the slot is released
	// when the child finishes.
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

// runBackgroundDelegate creates a child completion and submits it to the
// bounded background scheduler, returning the immediate running ack (or a
// structured rejection when capacity is full).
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

// childRun is one live child of the run: its completion, derived permissions
// and prompt, its cancellable context, its run state back-reference and the
// bounded context-update FIFO.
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
	updates []string // bounded FIFO of runtime context updates
}

// deliverUpdate appends a runtime context update to the child's bounded FIFO.
// A full buffer yields errUpdateBufferFull; the caller maps that to the
// context_update_buffer_full structured error. An update is never silently
// dropped.
func (c *childRun) deliverUpdate(text string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.updates) >= maxChildUpdateBuffer {
		return errUpdateBufferFull
	}
	c.updates = append(c.updates, text)
	return nil
}

// drainUpdates returns and clears every pending context update of the child.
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

// newChildRun builds the child completion and bookkeeping for a delegation.
// The child role defaults to "leaf" (lab parity); the child model is the
// resolved member model.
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

// registerChild makes a child visible for task_id updates, cancellation and
// the child-loop lookup. Child completion ids are globally unique, so the
// registry is equivalent to a per-run registry even though Runtime is shared
// across concurrent runs.
func (rt *Runtime) registerChild(child *childRun) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.children[child.id] = child
}

// unregisterChild removes a terminal child from the registry so a same
// task_id afterwards yields task_not_active.
func (rt *Runtime) unregisterChild(id string) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	delete(rt.children, id)
}

// lookupChild returns the registered child run for id, if any.
func (rt *Runtime) lookupChild(id string) (*childRun, bool) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	c, ok := rt.children[id]
	return c, ok
}

// foregroundGate returns the per-run foreground concurrency semaphore of st,
// or nil when the run has no gate installed. Run installs exactly one gate
// per live run; nil is a defensive fallback (no bound) that never occurs in
// practice.
func (rt *Runtime) foregroundGate(st *runState) chan struct{} {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if ar, ok := rt.active[st.req.ChatID]; ok {
		return ar.fg
	}
	return nil
}

// subagentByType returns the invocable member (mode subagent) whose agent
// name matches name.
func (st *runState) subagentByType(name string) (Member, bool) {
	for _, m := range st.team.Subagents() {
		if m.Agent.Name == name {
			return m, true
		}
	}
	return Member{}, false
}

// derivePermissions computes the child's restricted permission set. A member
// without a configured permission set defaults to the readonly explore
// allowlist before the intersection, so an unconfigured member can never
// escalate beyond read-only tools (DRC orchestration §6).
func (st *runState) derivePermissions(member Member) subagent.PermissionSet {
	child := subagent.PermissionSet(member.Agent.Permissions)
	if len(child) == 0 {
		child = subagent.ExplorePermissionSet()
	}
	return subagent.DeriveSubagentPermission(subagent.PermissionSet(st.perms), child, st.rt.primaryTools...)
}

// updateActiveTask delivers a context update to a still-active child of this
// run. It returns ok=true + the acknowledgment on a delivered update; ok=true
// with a structured error when delivery fails (buffer full); ok=false when
// the id is not an active runnable task (the caller maps that to
// task_not_active).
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

// completeChild transitions the child completion to its terminal state.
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
