package lab

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/msg"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/provider"
	"golang.org/x/sync/errgroup"
)

// parentLoop is the orchestrator's serial LLM + tool loop. Only the session
// actor goroutine runs it, so no two parent loops ever overlap for a session. It
// persists assistant messages and tool results, executes parent tools (file +
// delegate_task), runs foreground delegations in parallel and returns once the
// parent produces a final message or stops making progress.
// runParentTurn bounds a single parent LLM turn (user message or synthetic wake)
// by the configured ParentTimeout and runs the parent loop under it.
func (s *session) runParentTurn() {
	turnCtx, cancel := context.WithTimeout(s.ctx, s.lab.cfg.ParentTimeout)
	defer cancel()
	s.parentLoop(turnCtx)
}

// parentLoop is the orchestrator's serial LLM + tool loop under ctx. Only the
// session actor goroutine runs it, so no two parent loops ever overlap for a
// session. It persists assistant messages and tool results, executes parent tools
// (file + delegate_task), runs foreground delegations in parallel and returns once
// the parent produces a final message or stops making progress.
func (s *session) parentLoop(ctx context.Context) {
	iter := 0
	for {
		if ctx.Err() != nil {
			return
		}
		if iter >= maxParentIterations {
			return
		}
		iter++
		msgs := s.buildParentMessages()
		res, err := s.lab.providerCallWithRetry(ctx, s.id, "", msgs, parentTools(), "auto")
		if err != nil {
			// Provider error or budget cap: stop this turn gracefully; the parent can
			// still be driven again by a later user/synthetic input.
			return
		}
		choice := res.resp.Choices[0]
		m := choice.Message
		if len(m.ToolCalls) > 0 {
			if err := s.appendAssistantToolCalls(renderToolCalls(m.ToolCalls), m.ToolCalls); err != nil {
				s.abortOnPersistence(err)
				return
			}
			if err := s.executeParentTools(ctx, m.ToolCalls); err != nil {
				s.abortOnPersistence(err)
				return
			}
			continue
		}
		if err := s.appendMessage(provider.RoleAssistant, m.Content, false, nil, nil); err != nil {
			s.abortOnPersistence(err)
			return
		}
		return
	}
}

// buildParentMessages assembles the OpenAI request messages: the system prompt
// followed by the bounded parent history.
func (s *session) buildParentMessages() []provider.ChatMessage {
	out := make([]provider.ChatMessage, 0, len(s.history)+1)
	out = append(out, provider.ChatMessage{Role: provider.RoleSystem, Content: parentSystemPrompt})
	out = append(out, boundHistory(s.history)...)
	return out
}

// boundHistory caps the retained parent context both by message count and by total
// serialized bytes, and never splits an assistant tool-call turn from the
// tool-result messages that follow it (which would corrupt the OpenAI protocol).
// For small histories below the caps nothing is trimmed, so small tests lose no
// messages.
func boundHistory(h []provider.ChatMessage) []provider.ChatMessage {
	if len(h) <= maxContextMessages && !historyOverBytes(h) {
		return h
	}
	const maxBytes = 256 << 10 // 256 KiB total serialized context cap
	// A valid cut boundary is one where the retained window starts at a non-tool
	// message (an assistant/user/system message), so no tool result is ever orphaned
	// from the assistant tool-call turn it belongs to.
	start := len(h) - maxContextMessages
	if start < 0 {
		start = 0
	}
	for ; start < len(h); start++ {
		if h[start].Role == provider.RoleTool {
			continue
		}
		if estimateBytes(h[start:]) <= maxBytes {
			return h[start:]
		}
	}
	// Fallback: trim to the last safe boundary even if it exceeds the byte budget.
	for start = 0; start < len(h); start++ {
		if h[start].Role == provider.RoleTool {
			continue
		}
		return h[start:]
	}
	return h
}

// historyOverBytes reports whether a history exceeds the soft byte cap, used to
// trigger trimming even when the message count is within maxContextMessages.
func historyOverBytes(h []provider.ChatMessage) bool {
	const softByteCap = 256 << 10
	return estimateBytes(h) > softByteCap
}

// estimateBytes returns a rough upper bound of the serialized size of a message
// slice, used to keep the parent context bounded by bytes as well as by count.
func estimateBytes(h []provider.ChatMessage) int {
	n := 0
	for _, m := range h {
		n += len(m.Role) + len(m.Content) + len(m.ToolCallID) + 32
		for _, tc := range m.ToolCalls {
			n += len(tc.ID) + len(tc.Name) + len(tc.Type) + len(tc.Arguments) + 64
		}
	}
	return n
}

// renderToolCalls produces a short human-readable rendering of an assistant turn
// with tool calls, for the persisted transcript.
func renderToolCalls(calls []provider.ToolCall) string {
	var b strings.Builder
	b.WriteString("[tool_calls: ")
	for i, tc := range calls {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(tc.Name)
		if tc.Name == toolDelegate {
			var a delegateArgs
			if provider.ParseToolArguments(tc.Arguments, &a) == nil {
				fmt.Fprintf(&b, "(%s)", a.Description)
			}
		}
	}
	b.WriteString("]")
	return b.String()
}

// toolResult is one executed tool call's outcome, tagged with its original index.
type toolResult struct {
	content string
	index   int
}

// executeParentTools executes every tool call of an assistant turn, collects the
// outcomes and appends them as tool messages in the ORIGINAL call order. File
// tools are applied inline; foreground delegations run in parallel via errgroup
// (all-settled); background delegations are submitted and ack immediately. It
// returns the first transcript-persistence error so the parent loop can stop the
// turn/session instead of continuing with in-memory-only tool results.
func (s *session) executeParentTools(ctx context.Context, calls []provider.ToolCall) error {
	results := make([]toolResult, len(calls))
	var fg []int
	fgArgs := make([]delegateArgs, len(calls))
	fgTask := make([]string, len(calls))

	// Enforce the per-turn delegation cap: count NEW delegate_task calls (not
	// same-task_id updates, which create no child) and explicitly reject any beyond
	// MaxDelegationsPerTurn with an ordered tool result and a task.rejected event.
	delegationsThisTurn := 0

	for i, tc := range calls {
		switch tc.Name {
		case toolDelegate:
			a, err := parseDelegateArgs(tc.Arguments)
			if err != nil {
				results[i] = toolResult{structuredToolError("invalid_args", "invalid delegate_task arguments"), i}
				continue
			}
			// Same-task_id update path applies to both foreground and background.
			if a.TaskID != "" {
				ok, text := s.handleActiveTaskUpdate(a.TaskID, a.Prompt)
				if ok {
					results[i] = toolResult{text, i}
					continue
				}
				if text != "" {
					// An explicit delivery failure (persistence / buffer full) surfaces
					// its own structured tool error code.
					results[i] = toolResult{text, i}
					continue
				}
				// Not active: an invalid/terminal task_id is a structured error, never a
				// new child.
				results[i] = toolResult{structuredToolError("task_not_active", "task_id is not an active runnable task"), i}
				continue
			}
			if delegationsThisTurn >= s.lab.cfg.MaxDelegationsPerTurn {
				results[i] = toolResult{structuredToolError("delegation_limit", "max delegations per turn reached"), i}
				s.lab.appendEvent(s.id, "", "task.rejected", jsonStr(map[string]any{
					"call_index": i,
					"reason":     "max delegations per turn reached",
				}))
				continue
			}
			delegationsThisTurn++
			if a.Background {
				results[i] = toolResult{s.handleBackgroundDelegate(i, a), i}
				continue
			}
			fg = append(fg, i)
			fgArgs[i] = a
		case toolReadFile, toolCreateFile, toolUpdateFile, toolDeleteFile:
			results[i] = toolResult{s.executeFileTool(ctx, tc.Name, tc.Arguments), i}
		default:
			results[i] = toolResult{structuredToolError("unknown_tool", "unknown tool: "+tc.Name), i}
		}
	}

	// Run foreground delegations in true parallel goroutines, all-settled.
	if len(fg) > 0 {
		s.runForegroundParallel(ctx, fg, fgArgs, fgTask, results)
	}

	// Append tool messages in the ORIGINAL call order with their call_index, each
	// linked back to its assistant tool-call id.
	for i := range results {
		ci := i
		if err := s.appendTool(calls[i].ID, results[i].content, &ci); err != nil {
			return err
		}
	}
	return nil
}

// runForegroundParallel launches each foreground delegation as its own goroutine
// (errgroup.WithContext), waits for all of them (all-settled — one failure never
// aborts siblings) and writes each result tagged with its original index so the
// parent only resumes after every tool result is ready.
func (s *session) runForegroundParallel(parentCtx context.Context, indices []int, args []delegateArgs, taskIDs []string, results []toolResult) {
	g, gctx := errgroup.WithContext(parentCtx)
	for _, i := range indices {
		i := i
		a := args[i]
		g.Go(func() error {
			tid, output, err := s.runDelegateTask(gctx, a, i)
			taskIDs[i] = tid
			if err != nil {
				if err == errTaskCancelled {
					results[i] = toolResult{msg.ForegroundErrorToolResult(tid, fmt.Errorf("task cancelled")), i}
				} else {
					results[i] = toolResult{msg.ForegroundErrorToolResult(tid, err), i}
				}
				return nil
			}
			results[i] = toolResult{msg.ForegroundToolResult(tid, "completed", output), i}
			return nil
		})
	}
	// all-settled: Wait never returns an error that aborts the parent turn.
	_ = g.Wait()
}

// runDelegateTask creates a foreground child task and runs its full child loop
// synchronously in the current goroutine (an errgroup goroutine for parallel
// delegation), returning its task id and final output.
func (s *session) runDelegateTask(ctx context.Context, a delegateArgs, callIndex int) (string, string, error) {
	if !supportedSubagentTypes[a.SubagentType] {
		return "", "", fmt.Errorf("unknown agent type: %s is not a valid agent type", a.SubagentType)
	}
	tr := s.lab.newTaskRuntime(s, a, false)
	// Persist the queued row BEFORE running; on failure no queued metric/event is
	// applied and the (already-registered-active) task runtime is unregistered so
	// no ghost active task is left behind.
	if err := tr.admitQueued(s, callIndex); err != nil {
		s.lab.unregisterActive(tr.taskID())
		return tr.taskID(), "", err
	}
	childCtx, cancel := context.WithTimeout(ctx, s.lab.cfg.ChildTimeout)
	defer cancel()
	s.lab.setActiveCancel(tr.taskID(), cancel)

	out, err := s.lab.runChild(childCtx, tr, a)
	// Mirror the background executor: when runChild returns with a NONTERMINAL task
	// (a run/persistence error that never reached a durable terminal state), make
	// ONE durable reconcile-to-failed attempt. On durable success the task is
	// terminal failed and the outcome is reported honestly. If reconciliation ALSO
	// fails, retain the active nonterminal state and the restored update acceptance,
	// make no terminal claim, and return the persistence error to the parent.
	if err != nil && !tr.tk.State.Terminal() {
		cctx, ccancel := s.lab.cleanupCtx()
		rerr := tr.reconcileFailed(cctx, err)
		ccancel()
		if rerr != nil {
			// A nonterminal foreground task that could not be reconciled stays active
			// and nonterminal: report no completion and surface the persistence error.
			return tr.taskID(), "", rerr
		}
	}
	return tr.taskID(), out, err
}

// handleActiveTaskUpdate delivers a context update to a still-active task with
// the given task_id. It returns ok=true + the acknowledgment text on a durably
// delivered update; ok=false with non-empty text when delivery fails with a
// distinct structured error (persistence failure / buffer full); ok=false with
// empty text when the id is invalid or not an active runnable task (the caller
// maps that to task_not_active).
func (s *session) handleActiveTaskUpdate(taskID, prompt string) (bool, string) {
	if !validTaskID.MatchString(taskID) {
		return false, ""
	}
	tr, ok := s.lab.activeRuntime(taskID)
	if !ok {
		return false, ""
	}
	// An update is only deliverable while the task still accepts updates (not yet
	// terminal/closed and buffer not full). A failed delivery is surfaced with a
	// distinct structured code — a failed save is an explicit task_persistence
	// error, a full buffer an explicit buffer error; a terminal/closed/context-done
	// rejection is the caller's task_not_active. An update is never silently dropped.
	if err := tr.deliverUpdate(s.ctx, prompt); err != nil {
		switch {
		case errors.Is(err, errTaskPersistence):
			return false, structuredToolError("task_persistence", "context update could not be persisted")
		case errors.Is(err, errUpdateBufferFull):
			return false, structuredToolError("context_update_buffer_full", "task context update buffer is full")
		default:
			return false, ""
		}
	}
	return true, msg.BackgroundUpdated()
}

// runDelegateTask / executeParentTools helpers live above; taskStateString and
// ensureChildTask are not used by the parent tool implementation.
