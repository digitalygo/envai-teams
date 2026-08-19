package orchestrator

import (
	"context"
	"fmt"
	"sync"

	"github.com/digitalygo/envai-api/apps/execution-plane/internal/fakesystem"
)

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
	fs      fakesystem.Filesystem
	depth   int
	turns   int

	usageMu sync.Mutex
	bg      *bgScheduler
	inject  chan string
}

func (st *runState) emit(t, completionID, parentID string, agent *AgentRef, payload map[string]any) error {
	e := NewEvent(t, st.req.WorkspaceID, st.req.ChatID, completionID, parentID, agent, payload)
	if err := st.sink.Emit(st.ctx, e); err != nil {
		return fmt.Errorf("orchestrator: emit %s: %w", t, err)
	}
	return nil
}

func (st *runState) addUsage(promptTokens, completionTokens int, costUSD float64) {
	st.usageMu.Lock()
	defer st.usageMu.Unlock()
	st.parent.Usage.PromptTokens += promptTokens
	st.parent.Usage.CompletionTokens += completionTokens
	st.parent.Usage.CostUSD += costUSD
}

func (st *runState) aggregateChild(c *Completion) {
	st.usageMu.Lock()
	defer st.usageMu.Unlock()
	st.parent.Usage.PromptTokens += c.Usage.PromptTokens
	st.parent.Usage.CompletionTokens += c.Usage.CompletionTokens
	st.parent.Usage.CostUSD += c.Usage.CostUSD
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
		st.addUsage(res.PromptTokens, res.CompletionTokens, res.CostUSD)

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
			continue
		}
		if err := st.emit(EventAgentDelta, st.parent.ID, "", orchestratorRef(st.team), map[string]any{"text": content}); err != nil {
			return err
		}
		if st.bg.expected() == 0 {
			if err := st.emit(EventOrchestratorDone, st.parent.ID, "", orchestratorRef(st.team), map[string]any{"final_message": content}); err != nil {
				return err
			}
		}
		return nil
	}
}

func (rt *Runtime) buildParentMessages(st *runState) []Message {
	out := make([]Message, 0, len(st.history)+1)
	out = append(out, Message{
		Role:    "system",
		Content: OrchestratorPrompt(st.team.Orchestrator, invocableNames(st.team)),
	})
	out = append(out, boundHistory(st.history)...)
	return out
}

func invocableNames(team TeamDefinition) []string {
	subs := team.Subagents()
	names := make([]string, 0, len(subs))
	for _, m := range subs {
		names = append(names, m.Agent.Name)
	}
	return names
}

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
	for start = 0; start < len(h); start++ {
		if h[start].Role == "tool" {
			continue
		}
		return h[start:]
	}
	return h
}

func historyOverBytes(h []Message) bool {
	return estimateBytes(h) > maxContextBytes
}

func estimateBytes(h []Message) int {
	n := 0
	for _, m := range h {
		n += len(m.Role) + len(m.Content) + 32
	}
	return n
}
