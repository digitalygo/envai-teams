package chat

import (
	"context"
	"maps"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
)

func (c *Chat) prepareTerminal(event orchestrator.Event) orchestrator.Event {
	c.mu.Lock()
	defer c.mu.Unlock()
	u, _ := event.Payload["usage"].(map[string]any)
	cost, known := event.Payload["cost"].(float64)
	totals := orchestrator.UsageObject(orchestrator.Usage{PromptTokens: c.chatInputTokens + usageInt(u, "input_tokens"), CompletionTokens: c.chatOutputTokens + usageInt(u, "output_tokens"), ToolCalls: c.chatToolCalls + usageInt(u, "tool_calls"), SpriteCPUMs: c.chatSpriteMS + usageInt64(u, "sprite_ms"), SpriteRAMGBMs: c.chatSpriteRAMGBMs + usageInt64(u, "sprite_ram_gb_ms")}, c.chatCostUSD+cost, c.chatDurationMS+usageInt64(u, "duration_ms"))
	event.Payload["chat_usage"] = totals
	event.Payload["chat_cost"] = c.chatCostUSD + cost
	if c.chatCostUnknown || !known {
		totals["cost_usd"] = nil
		event.Payload["chat_cost"] = nil
	}
	if c.privacyEnabled {
		event.Payload["anonymize"] = true
		revision := c.privacyRevision
		if c.privacyTurn != nil {
			revision = c.privacyTurn.Revision()
		}
		event.Payload["dictionary_revision"] = revision
	}
	return event
}
func (c *Chat) recoverTerminal(req orchestrator.CompletionRequest, finalText string) string {
	c.mu.Lock()
	pending := c.turnInProgress && !c.terminalDone && c.currentTurnID == req.CompletionID
	inbox := c.deliveryInbox
	c.mu.Unlock()
	if !pending || c.manager.isDraining() {
		return ""
	}
	inbox.Close()
	for {
		c.mu.Lock()
		pending = c.turnInProgress && !c.terminalDone && c.currentTurnID == req.CompletionID
		c.mu.Unlock()
		if !pending || c.manager.isDraining() {
			return ""
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		event, err := c.manager.rt.RecoverTerminal(ctx, req)
		cancel()
		if err == nil {
			c.mu.Lock()
			if !c.terminalForLocked(event, req.CompletionID) {
				c.mu.Unlock()
				return ""
			}
			c.ensureTurnStartedLocked(req.CompletionID)
			c.terminalDone = true
			if event.Type == orchestrator.EventTurnCompleted && finalText != "" {
				c.history = append(c.history, orchestrator.Message{Role: "assistant", Content: finalText})
				if c.privacyEnabled {
					orchestrator.MarkProtectedHistory(c.history[len(c.history)-1:])
				}
			}
			if event.Type == orchestrator.EventTurnCompleted && !c.persistProtectedTerminalLocked(req.CompletionID) {
				c.mu.Unlock()
				return ""
			}
			projected := event
			projected.Payload = maps.Clone(event.Payload)
			c.accumulateLocked(projected)
			c.appendEventLocked(event, req.CompletionID)
			c.endTurnLocked()
			broker := c.resetBrokerLocked()
			c.lastActivity = time.Now()
			snapshot := c.snapshotContextLocked()
			c.mu.Unlock()
			cancelBroker(broker)
			c.persistContext(snapshot)
			return event.Type
		}
		time.Sleep(time.Second)
	}
}
