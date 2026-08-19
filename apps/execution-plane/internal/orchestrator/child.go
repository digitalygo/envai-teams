package orchestrator

import (
	"context"
	"fmt"

	"github.com/digitalygo/envai-api/apps/execution-plane/internal/subagent"
)

// runChild executes a subagent's full LLM loop in the current goroutine
// (never an OS subprocess). The child sees only the delegated prompt and the
// runtime context updates delivered via task_id; M5 gives it NO tools, so a
// misbehaving model that still emits tool calls receives the no_tools
// structured error for each call and the loop continues. It returns the
// child's single final output, or errChildCancelled when ctx is cancelled
// (never a spurious completion).
//
// The child loop deliberately lives in package orchestrator (not subagent):
// it needs the run bookkeeping (update FIFO, event sink, usage aggregation)
// and would create an orchestrator<->subagent import cycle. Package subagent
// keeps the pure policy helpers (permissions, depth, config).
//
// The team parameter keeps the signature stable with the delegation paths;
// the child bookkeeping (update FIFO, run state) is found through the
// Runtime's child registry keyed by the unique completion id.
func (rt *Runtime) runChild(ctx context.Context, team TeamDefinition, member Member, derived subagent.PermissionSet, prompt, parentModel string, c *Completion) (string, error) {
	child, ok := rt.lookupChild(c.ID)
	if !ok {
		return "", fmt.Errorf("orchestrator: child %s not registered", c.ID)
	}
	if c.Model == "" {
		// Defensive fallback: the model is normally resolved by the
		// delegation path and carried in c.Model.
		c.Model = parentModel
	}
	history := []Message{
		{Role: "system", Content: SubagentPrompt(member.Agent, member.Role, derived.Summary())},
		{Role: "user", Content: prompt},
	}

	iter := 0
	for {
		if err := ctx.Err(); err != nil {
			return "", errChildCancelled
		}
		// Drain any context updates delivered since the last turn (including
		// while the last provider call is in flight) BEFORE deciding what to
		// do next.
		if ups := child.drainUpdates(); len(ups) > 0 {
			history = appendContextUpdateMessages(history, ups)
		}

		if iter >= maxChildIterations {
			return "", fmt.Errorf("child exceeded %d iterations", maxChildIterations)
		}
		iter++

		res, err := rt.provider.Chat(ctx, c.Model, history, nil)
		if err != nil {
			if ctx.Err() != nil {
				return "", errChildCancelled
			}
			return "", err
		}
		c.Usage.PromptTokens += res.PromptTokens
		c.Usage.CompletionTokens += res.CompletionTokens
		c.Usage.CostUSD += res.CostUSD
		history = append(history, Message{Role: "assistant", Content: res.Message.Content})

		// An update that arrives during the provider call must be consumed
		// before the child can terminalize, so it never finalizes with stale
		// context.
		if ups := child.drainUpdates(); len(ups) > 0 {
			history = appendContextUpdateMessages(history, ups)
			continue
		}

		if len(res.Message.ToolCalls) > 0 {
			// The child has no tools in M5: a misbehaving model receives the
			// no_tools structured error for every call and the loop resumes.
			for range res.Message.ToolCalls {
				history = append(history, Message{Role: "tool", Content: StructuredToolError("no_tools", "no tools available")})
			}
			continue
		}

		if res.Message.Content != "" {
			if err := child.st.emit(EventAgentDelta, c.ID, child.st.parent.ID, child.agent, map[string]any{"text": res.Message.Content}); err != nil {
				return "", err
			}
			return res.Message.Content, nil
		}
	}
}

// appendContextUpdateMessages appends every drained runtime context update to
// the child history as role=user DATA wrapped in the fixed disclaimer and
// delimiter, so a context update can never gain system privilege.
func appendContextUpdateMessages(history []Message, ups []string) []Message {
	for _, u := range ups {
		history = append(history, Message{Role: "user", Content: ContextUpdateData(u)})
	}
	return history
}
