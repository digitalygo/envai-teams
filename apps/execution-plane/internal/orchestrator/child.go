package orchestrator

import (
	"context"
	"fmt"
	"time"

	"github.com/digitalygo/envai-api/apps/execution-plane/internal/subagent"
)

func (rt *Runtime) executeChild(ctx context.Context, team TeamDefinition, member Member, derived subagent.PermissionSet, prompt, parentModel string, c *Completion) (string, error) {
	child, ok := rt.lookupChild(c.ID)
	if !ok {
		return "", fmt.Errorf("orchestrator: child %s not registered", c.ID)
	}
	if c.Model == "" {
		c.Model = parentModel
	}
	// The code executor is resolved once per child and used for both tool
	// building and tool execution, so every execute call of this session
	// shares the same Sprite sandbox.
	ce := rt.CodeExecutor()
	sessionActive := false
	if sc, ok := ce.(SessionCodeExecutor); ok {
		if sess, err := sc.StartSession(ctx); err == nil {
			ce = sess
			sessionActive = true
			// Close runs on a fresh background context with its own timeout:
			// the child context may already be cancelled, but the sandbox
			// must still be destroyed. Billing counts the session sandbox's
			// powered-on wall time (create -> Close), so the powered-on ms
			// are accumulated right after Close completes, exactly once.
			var billed bool
			defer func() {
				closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				_ = sess.Close(closeCtx)
				if !billed {
					billed = true
					powered := sess.PoweredMS()
					c.Usage.SpriteCPUMs += powered
					c.Usage.SpriteRAMGBMs += powered * 512 / 1024
				}
			}()
		}
		// A StartSession error falls back to the shared executor: the child
		// keeps working with one-shot ephemeral Sprites, so a session-open
		// failure never blocks the task.
	}
	history := []Message{
		{Role: "system", Content: SubagentPrompt(member.Agent, member.Role, derived)},
		{Role: "user", Content: prompt},
	}

	iter := 0
	var toolFPs []string
	var loopWarnings int
	tools := buildSubagentTools(child.st.fs, ce, derived, member.Agent)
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
				content, _, isError, usage := rt.executeSubagentTool(ctx, child.st.fs, ce, tc)
				c.Usage.ToolCalls++
				if usage != nil && !sessionActive {
					// The per-exec sprite_ms/sprite_ram_gb_ms are informational
					// per-call data and stay in the agent.tool.complete payload;
					// in session mode billing instead counts the sandbox's
					// powered-on wall time, accumulated once at Close above.
					// The ephemeral fallback path keeps this per-exec summing.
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
