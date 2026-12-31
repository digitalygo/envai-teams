package orchestrator

import (
	"errors"
	"fmt"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"log"
	"os"
	"strconv"
	"strings"
)

const DefaultCompactionThreshold = 0.65

type CompactionConfig struct {
	ContextWindowTokens int
	Threshold           float64
}

func (c CompactionConfig) Enabled() bool {
	return c.Threshold > 0 && c.Threshold <= 1
}

func (c CompactionConfig) forChat(threshold *float64) CompactionConfig {
	if c.Enabled() && threshold != nil && *threshold > 0 && *threshold <= 1 {
		c.Threshold = *threshold
	}
	return c
}

func CompactionConfigFromEnv() CompactionConfig {
	return CompactionConfig{
		Threshold: envTokenFloat("CHAT_COMPACTION_THRESHOLD", DefaultCompactionThreshold),
	}
}

// SetCompaction installs the compaction configuration used at turn
// boundaries; passing the zero value disables compaction.
func (rt *Runtime) SetCompaction(cfg CompactionConfig) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.compaction = cfg
}

// contextCompactionSystemPrompt asks the model for a dense state summary of
// the conversation: every durable fact, decision, id, constraint and open
// thread, without narrative.
const contextCompactionSystemPrompt = `You are the compaction engine of an agent team conversation. Produce a dense state summary of the conversation that preserves everything the orchestrator must keep working from: the user's goals and constraints, every decision taken, every durable fact established, every task delegated and its result (foreground and background), every id, name and reference mentioned, and every open thread or pending item. Keep proper nouns and identifiers verbatim. Do not invent, do not editorialize, do not use markdown headings or bullet formatting; write compact flowing prose that fits in as few tokens as possible while losing no information.`

// maybeCompact evaluates the compaction trigger at one turn boundary and, on
// trigger, emits agent.context.compacting, produces the compacted context
// with a non-streaming provider call and emits agent.context.compacted. The
// working history becomes [system(compact)] plus the messages from the last
// user message onward. A provider failure never kills the turn: it is logged
// and retried at the next boundary once new messages arrive. The returned
// error only reports an event emission failure (stream closed).
func (rt *Runtime) maybeCompact(st *turnState) error {
	if st.isPlanTurn() {
		return nil
	}
	cfg := st.compaction
	if !cfg.Enabled() {
		return nil
	}
	tokens := st.estimatedContextTokens()
	threshold := int(float64(cfg.ContextWindowTokens) * cfg.Threshold)
	if tokens < threshold || tokens <= st.lastCompactTokens {
		// Below the threshold, or nothing grew since the last failed attempt.
		return nil
	}
	idx := lastUserIndex(st.history)
	if idx <= 0 {
		// Nothing before the current exchange to summarize.
		return nil
	}
	st.lastCompactTokens = tokens
	if err := st.emit(EventAgentContextCompacting, orchestratorRef(st.team, st.parentInstanceID), map[string]any{
		"turn_id":          st.turnID,
		"reason":           "tokens",
		"context_tokens":   tokens,
		"threshold_tokens": threshold,
		"window_tokens":    cfg.ContextWindowTokens,
		"threshold":        cfg.Threshold,
	}); err != nil {
		return err
	}
	compact, err := rt.compactHistory(st, idx)
	if errors.Is(err, ErrPrivacyBoundary) {
		return err
	}
	if err != nil {
		// Compaction failure must not kill the turn: log, skip, retry at the
		// next boundary once the estimated tokens grow.
		log.Printf("orchestrator: compaction failed for chat %s: %v", st.req.ChatID, err)
		return nil
	}
	if strings.TrimSpace(compact) == "" {
		log.Printf("orchestrator: compaction produced an empty summary for chat %s; skipping", st.req.ChatID)
		return nil
	}
	compactMsg := Message{Role: "system", Content: compact, Compact: true}
	if st.req.PrivacyTurn != nil {
		protected, err := ProtectMessage(st.ctx, st.req.PrivacyTurn, compactMsg)
		if err != nil {
			return PrivacyBoundaryError(err)
		}
		compactMsg = protected
		compactMsg.protectedHistory = true
		compact = compactMsg.Content
	}
	st.history = append([]Message{compactMsg}, cloneMessages(st.history[idx:])...)
	st.syncHistory()
	if err := st.emitDisplayTextWithProducer(st.ctx, EventAgentContextCompacted, orchestratorRef(st.team, st.parentInstanceID), map[string]any{
		"turn_id":        st.turnID,
		"new_context":    compact,
		"context_tokens": tokens,
	}); err != nil {
		return err
	}
	return nil
}

// compactHistory summarizes the history before the compaction point with one
// non-streaming provider call: a system summarization prompt plus the
// conversation rendered as text. The call's usage is billed to the turn.
func (rt *Runtime) compactHistory(st *turnState, idx int) (string, error) {
	history := st.history[:idx]
	if st.req.PrivacyTurn != nil {
		protected := make([]Message, len(history))
		for i, message := range history {
			var err error
			protected[i], err = ProtectMessage(withoutForegroundPrivacyApproval(st.ctx), st.req.PrivacyTurn, message)
			if err != nil {
				return "", PrivacyBoundaryError(err)
			}
		}
		history = protected
	}
	msgs := []Message{
		{Role: "system", Content: contextCompactionSystemPrompt, piiPrepared: true},
		{Role: "user", Content: renderConversation(history), Files: nativeFiles(history), piiPrepared: st.req.PrivacyTurn != nil},
	}
	if hasAttachmentContext(msgs) {
		if err := validateNativeFiles(st.ctx, rt.resolver, st.model, msgs); err != nil {
			return "", err
		}
	}
	finishCost := usage.BeginCost(st.ctx)
	res, err := st.provider.Chat(usage.WithPurpose(withoutForegroundPrivacyApproval(st.ctx), "compaction", st.team.Orchestrator.ID), st.model, msgs, nil)
	finishCost(providerCostObservation(res, err))
	st.lifecycle.addUsage(res.PromptTokens, res.CompletionTokens, res.CostUSD)
	if err != nil {
		return "", fmt.Errorf("orchestrator: compaction provider call: %w", err)
	}
	return res.Message.Content, nil
}

// renderConversation renders the history as one text block for the
// summarization prompt, one "[role] content" line per message.
func renderConversation(h []Message) string {
	var b strings.Builder
	for _, m := range h {
		role := m.Role
		if role == "" {
			role = "unknown"
		}
		b.WriteString("[" + role + "] ")
		b.WriteString(m.Content)
		b.WriteString("\n")
		if m.ToolCallID != "" {
			fmt.Fprintf(&b, "[tool_result call_id=%q]\n", m.ToolCallID)
		}
		for _, call := range m.ToolCalls {
			fmt.Fprintf(&b, "[tool_call id=%q name=%q arguments=%s]\n", call.ID, call.Name, call.Arguments)
		}
	}
	return b.String()
}

// estimatedContextTokens approximates the orchestrator prompt size at the
// current boundary: the provider-reported prompt tokens of the last parent
// completion (this turn, or the hint carried from previous turns when this
// turn has not called the provider yet) plus a ~chars/4 estimate for the
// history messages not yet covered by a provider call.
func (st *turnState) estimatedContextTokens() int {
	covered := st.lastHistoryLen
	if covered < 0 {
		covered = 0
	}
	var unsent []Message
	switch {
	case covered == 0:
		unsent = st.history
	case covered < len(st.history):
		unsent = st.history[covered:]
	}
	return st.lastPromptTokens + estimateTokens(unsent)
}

// estimateTokens approximates the prompt tokens of messages at ~4 chars per
// token, plus a small per-message role overhead.
func estimateTokens(msgs []Message) int {
	n := 0
	for _, m := range msgs {
		n += len(m.Content)/4 + 2
	}
	return n
}

// lastUserIndex returns the index of the last role=user message, or -1.
func lastUserIndex(h []Message) int {
	for i := len(h) - 1; i >= 0; i-- {
		if h[i].Role == "user" {
			return i
		}
	}
	return -1
}

func (rt *Runtime) compactionConfig() CompactionConfig {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.compaction
}

func envTokenFloat(key string, fallback float64) float64 {
	if v := os.Getenv(key); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil && f > 0 {
			return f
		}
	}
	return fallback
}
