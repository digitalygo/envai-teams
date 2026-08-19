package orchestrator

import (
	"context"
	"fmt"

	"github.com/digitalygo/envai-api/apps/execution-plane/internal/subagent"
)

func (rt *Runtime) runChild(ctx context.Context, team TeamDefinition, member Member, derived subagent.PermissionSet, prompt, parentModel string, c *Completion) (string, error) {
	child, ok := rt.lookupChild(c.ID)
	if !ok {
		return "", fmt.Errorf("orchestrator: child %s not registered", c.ID)
	}
	if c.Model == "" {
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

		if ups := child.drainUpdates(); len(ups) > 0 {
			history = appendContextUpdateMessages(history, ups)
			continue
		}

		if len(res.Message.ToolCalls) > 0 {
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

func appendContextUpdateMessages(history []Message, ups []string) []Message {
	for _, u := range ups {
		history = append(history, Message{Role: "user", Content: ContextUpdateData(u)})
	}
	return history
}
