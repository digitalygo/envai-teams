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
		{Role: "system", Content: SubagentPrompt(member.Agent, member.Role, derived.Summary(), buildToolOverview(derived))},
		{Role: "user", Content: prompt},
	}

	iter := 0
	var toolFPs []string
	var loopWarnings int
	tools := buildSubagentTools(child.st.fs, rt.CodeExecutor(), derived, member.Agent)
	for {
		if err := ctx.Err(); err != nil {
			return "", errChildCancelled
		}
		history = dedupToolHistory(history, maxDedupToolResults)
		history = purgeOldToolErrors(history, minErrorPurgeFollow)
		if ups := child.drainUpdates(); len(ups) > 0 {
			history = appendContextUpdateMessages(history, ups)
		}

		if iter >= maxChildIterations {
			return "", fmt.Errorf("child exceeded %d iterations", maxChildIterations)
		}
		iter++

		var res ProviderResponse
		var err error
		var streamed string
		if sp, ok := rt.provider.(StreamingProvider); ok {
			res, err = sp.ChatStream(ctx, c.Model, history, tools, func(delta string) error {
				streamed += delta
				return child.st.emit(EventAgentTextDelta, child.agent, map[string]any{"delta": delta})
			})
		} else {
			res, err = rt.provider.Chat(ctx, c.Model, history, tools)
		}
		if err != nil {
			if ctx.Err() != nil {
				return "", errChildCancelled
			}
			return "", err
		}
		c.Usage.PromptTokens += res.PromptTokens
		c.Usage.CompletionTokens += res.CompletionTokens
		c.Usage.CostUSD += res.CostUSD
		content := res.Message.Content
		if streamed != "" {
			content = streamed
		}
		history = append(history, Message{Role: "assistant", Content: content})

		if ups := child.drainUpdates(); len(ups) > 0 {
			history = appendContextUpdateMessages(history, ups)
			continue
		}

		if len(res.Message.ToolCalls) > 0 {
			for _, tc := range res.Message.ToolCalls {
				fp := toolFingerprint(tc.Name, tc.Arguments)
				toolFPs = append(toolFPs, fp)
				if hasRepeatedPattern(toolFPs, 3) {
					loopWarnings++
					if loopWarnings >= loopEscalateAfter {
						return "", fmt.Errorf("%w: %s", errToolLoop, tc.Name)
					}
					history = append(history, Message{Role: "user", Content: loopWarningMessage})
					toolFPs = nil
					break
				}
				callID := NewCallID()
				if err := child.st.emit(EventAgentToolStart, child.agent, map[string]any{
					"call_id":   callID,
					"tool_name": tc.Name,
					"kind":      kindForTool(tc.Name),
					"args":      parsedArgsOrEmpty(tc.Arguments),
				}); err != nil {
					return "", err
				}
				content, _, isError, usage := rt.executeSubagentTool(ctx, child.st.fs, rt.CodeExecutor(), tc)
				c.Usage.ToolCalls++
				if usage != nil {
					if v, ok := usage["sprite_ms"].(int64); ok {
						c.Usage.SpriteCPUMs += v
					}
					if v, ok := usage["sprite_ram_gb_ms"].(int64); ok {
						c.Usage.SpriteRAMGBMs += v
					}
				}
				history = append(history, Message{Role: "tool", Content: content})
				payload := map[string]any{
					"call_id":  callID,
					"result":   content,
					"is_error": isError,
				}
				if usage != nil {
					payload["usage"] = usage
				}
				if err := child.st.emit(EventAgentToolComplete, child.agent, payload); err != nil {
					return "", err
				}
			}
			continue
		}

		if content != "" {
			if streamed == "" {
				if err := child.st.emit(EventAgentTextDelta, child.agent, map[string]any{"delta": content}); err != nil {
					return "", err
				}
			}
			return content, nil
		}
	}
}

func appendContextUpdateMessages(history []Message, ups []string) []Message {
	for _, u := range ups {
		history = append(history, Message{Role: "user", Content: ContextUpdateData(u)})
	}
	return history
}
