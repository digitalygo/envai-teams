package orchestrator

import (
	"context"
	"fmt"
	"sync"

	"github.com/digitalygo/envai-api/apps/execution-plane/internal/fakesystem"
)

// runState is the per-run mutable state of one completion. The parent loop
// goroutine owns history, parent usage and the turn counter; child goroutines
// own their own history and completion usage; shared child bookkeeping lives
// on the Runtime's child registry (childRun.st back-references this run).
type runState struct {
	rt   *Runtime
	ctx  context.Context
	req  CompletionRequest
	team TeamDefinition
	sink EventSink

	parent  *Completion
	history []Message
	model   string
	perms   PermissionSet
	// fs is the workspace-scoped fake filesystem adapter of this run,
	// captured at Run time from the Runtime (M5: one adapter per workspace,
	// set by the gateway at stream init). Its tools (read/list/stat of
	// wiki/skills/MEMORY.md) are attached in milestone M7.
	fs fakesystem.Filesystem
	// depth is the depth of the DELEGATING completion (0 for the
	// orchestrator root): the depth guard compares it against
	// subagent_depth before creating a child.
	depth int
	// turns counts the total parent provider turns of the whole completion,
	// across background re-runs (maxParentIterations bound).
	turns int

	usageMu sync.Mutex // guards parent.Usage accumulation from child goroutines
	bg      *bgScheduler
	inject  chan string
}

// emit streams one native event with the run's workspace/chat envelope.
func (st *runState) emit(t, completionID, parentID string, agent *AgentRef, payload map[string]any) error {
	e := NewEvent(t, st.req.WorkspaceID, st.req.ChatID, completionID, parentID, agent, payload)
	if err := st.sink.Emit(st.ctx, e); err != nil {
		return fmt.Errorf("orchestrator: emit %s: %w", t, err)
	}
	return nil
}

// addUsage accumulates provider token usage into the parent completion. It is
// called by the parent loop and by child goroutines (via aggregateChild), so
// it is mutex-guarded.
func (st *runState) addUsage(promptTokens, completionTokens int) {
	st.usageMu.Lock()
	defer st.usageMu.Unlock()
	st.parent.Usage.PromptTokens += promptTokens
	st.parent.Usage.CompletionTokens += completionTokens
}

// aggregateChild folds a finished child's completion into the parent: the
// child usage is added to the parent aggregate and the child's effective
// model is recorded (deduplicated) for the completions.models_subagents
// column. Both happen under the same usageMu lock because child goroutines
// call it concurrently.
func (st *runState) aggregateChild(c *Completion) {
	st.usageMu.Lock()
	defer st.usageMu.Unlock()
	st.parent.Usage.PromptTokens += c.Usage.PromptTokens
	st.parent.Usage.CompletionTokens += c.Usage.CompletionTokens
	if c.Model == "" {
		return
	}
	for _, m := range st.parent.SubagentModels {
		if m == c.Model {
			return
		}
	}
	st.parent.SubagentModels = append(st.parent.SubagentModels, c.Model)
}

// runParentTurn drives the orchestrator's serial LLM + tool loop for ONE turn
// (the request messages, or a synthetic background wake). It returns nil when
// the turn ends with a final message, errMaxIterations when the whole
// completion exceeded maxParentIterations turns, errRunCancelled on
// cancellation and the raw provider/emit error on failure.
func (rt *Runtime) runParentTurn(st *runState) error {
	for {
		if err := st.ctx.Err(); err != nil {
			return errRunCancelled
		}
		if st.turns >= maxParentIterations {
			return errMaxIterations
		}
		st.turns++

		delegateTool := DelegateTaskTool(invocableNames(st.team))
		res, err := rt.provider.Chat(st.ctx, st.model, rt.buildParentMessages(st), []Tool{delegateTool})
		if err != nil {
			if st.ctx.Err() != nil {
				return errRunCancelled
			}
			return err
		}
		st.addUsage(res.PromptTokens, res.CompletionTokens)

		if len(res.Message.ToolCalls) > 0 {
			st.history = append(st.history, Message{Role: "assistant", Content: ""})
			results, err := rt.executeParentTools(st, res.Message.ToolCalls)
			if err != nil {
				return err
			}
			for _, r := range results {
				st.history = append(st.history, Message{Role: "tool", Content: r.content})
			}
			continue
		}

		content := res.Message.Content
		st.history = append(st.history, Message{Role: "assistant", Content: content})
		if content == "" {
			// No final text and no tool calls: loop again; the iteration cap
			// bounds a provider that keeps returning empty messages.
			continue
		}
		if err := st.emit(EventAgentDelta, st.parent.ID, "", orchestratorRef(st.team), map[string]any{"text": content}); err != nil {
			return err
		}
		// orchestrator.done is emitted only when no background child is still
		// pending: otherwise the parent waits for the remaining outcomes and
		// re-runs the loop with the synthetic notifications.
		if st.bg.expected() == 0 {
			if err := st.emit(EventOrchestratorDone, st.parent.ID, "", orchestratorRef(st.team), map[string]any{"final_message": content}); err != nil {
				return err
			}
		}
		return nil
	}
}

// buildParentMessages assembles the provider request: the runtime
// orchestrator system prompt (always the first message) followed by the
// bounded parent history, which starts from the client request messages.
func (rt *Runtime) buildParentMessages(st *runState) []Message {
	out := make([]Message, 0, len(st.history)+1)
	out = append(out, Message{
		Role:    "system",
		Content: OrchestratorPrompt(st.team.Orchestrator, invocableNames(st.team)),
	})
	out = append(out, boundHistory(st.history)...)
	return out
}

// invocableNames returns the names of the members invocable via
// delegate_task, in position order.
func invocableNames(team TeamDefinition) []string {
	subs := team.Subagents()
	names := make([]string, 0, len(subs))
	for _, m := range subs {
		names = append(names, m.Agent.Name)
	}
	return names
}

// boundHistory caps the retained parent context by message count and by total
// serialized bytes, and never starts the retained window at a role "tool"
// message (which would orphan a tool result from its assistant tool-call
// turn). For small histories below the caps nothing is trimmed, so small
// tests lose no messages.
func boundHistory(h []Message) []Message {
	if len(h) <= maxContextMessages && !historyOverBytes(h) {
		return h
	}
	start := len(h) - maxContextMessages
	if start < 0 {
		start = 0
	}
	for ; start < len(h); start++ {
		if h[start].Role == "tool" {
			continue
		}
		if estimateBytes(h[start:]) <= maxContextBytes {
			return h[start:]
		}
	}
	// Fallback: trim to the last safe boundary even if it exceeds the byte
	// budget.
	for start = 0; start < len(h); start++ {
		if h[start].Role == "tool" {
			continue
		}
		return h[start:]
	}
	return h
}

// historyOverBytes reports whether a history exceeds the soft byte cap, used
// to trigger trimming even when the message count is within maxContextMessages.
func historyOverBytes(h []Message) bool {
	return estimateBytes(h) > maxContextBytes
}

// estimateBytes returns a rough upper bound of the serialized size of a
// message slice, used to keep the parent context bounded by bytes as well as
// by count.
func estimateBytes(h []Message) int {
	n := 0
	for _, m := range h {
		n += len(m.Role) + len(m.Content) + 32
	}
	return n
}
