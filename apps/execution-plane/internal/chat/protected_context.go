package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
)

const MaxProtectedContextSequence int64 = 9007199254740991
const MaxResumeAfterSequence int64 = 4503599627370495

var ErrProtectedContext = errors.New("invalid or conflicting protected context")
var ErrProtectedContextPersistence = errors.New("protected context persistence unavailable")

type ProtectedMessage struct {
	Role       string            `json:"role"`
	Content    string            `json:"content"`
	Compact    bool              `json:"compact,omitempty"`
	Attachment bool              `json:"attachment,omitempty"`
	ToolCalls  []contextToolCall `json:"tool_calls,omitempty"`
	ToolCallID string            `json:"tool_call_id,omitempty"`
}

type ProtectedContext struct {
	SourceSeq          int64              `json:"source_seq"`
	TurnID             string             `json:"turn_id"`
	Messages           []ProtectedMessage `json:"messages"`
	DictionaryRevision int64              `json:"dictionary_revision"`
	Receipt            string             `json:"receipt"`
	Dictionary         map[string]string  `json:"dictionary"`
}

type ProtectedContextSnapshot = ProtectedContext

func (c *Chat) privacyScope() pii.Scope {
	return pii.Scope{ProjectID: c.projectID, WorkspaceID: c.workspaceID, ChatID: c.chatID}
}

func (p ProtectedContext) receiptPayload(scope pii.Scope, dictionary map[string]string) (pii.ContextReceipt, error) {
	if p.TurnID == "" || len(p.TurnID) > 80 || p.DictionaryRevision < 1 || p.SourceSeq < 1 || p.SourceSeq > MaxProtectedContextSequence || len(p.Messages) == 0 || len(p.Messages) > 8192 {
		return pii.ContextReceipt{}, ErrProtectedContext
	}
	raw, err := json.Marshal(p.Messages)
	if err != nil || len(raw) > pii.MaxRequestBytes {
		return pii.ContextReceipt{}, ErrProtectedContext
	}
	return pii.ContextReceipt{Scope: scope, TurnID: p.TurnID, Revision: p.DictionaryRevision, SourceSeq: p.SourceSeq, Messages: raw, Dictionary: p.Dictionary}, nil
}

func (p ProtectedContext) history() ([]orchestrator.Message, error) {
	history := make([]orchestrator.Message, 0, len(p.Messages))
	pending := map[string]bool{}
	for index, m := range p.Messages {
		switch m.Role {
		case "system":
			if index != 0 || !m.Compact {
				return nil, ErrProtectedContext
			}
		case "user", "assistant", "tool":
			if m.Compact {
				return nil, ErrProtectedContext
			}
		default:
			return nil, ErrProtectedContext
		}
		if m.Role != "assistant" && len(m.ToolCalls) > 0 || m.Role != "tool" && m.ToolCallID != "" {
			return nil, ErrProtectedContext
		}
		if m.Role != "tool" && len(pending) > 0 {
			return nil, ErrProtectedContext
		}
		if m.Role == "tool" {
			if !pending[m.ToolCallID] {
				return nil, ErrProtectedContext
			}
			delete(pending, m.ToolCallID)
		}
		entry := orchestrator.Message{Role: m.Role, Content: m.Content, Compact: m.Compact, Attachment: m.Attachment, ToolCallID: m.ToolCallID}
		for _, call := range m.ToolCalls {
			if strings.TrimSpace(call.ID) == "" || strings.TrimSpace(call.Name) == "" || pending[call.ID] || !json.Valid([]byte(call.Arguments)) {
				return nil, ErrProtectedContext
			}
			pending[call.ID] = true
			entry.ToolCalls = append(entry.ToolCalls, orchestrator.ToolCall{ID: call.ID, Name: call.Name, Arguments: call.Arguments})
		}
		history = append(history, entry)
	}
	if len(pending) != 0 {
		return nil, ErrProtectedContext
	}
	orchestrator.MarkProtectedHistory(history)
	return history, nil
}

func (c *Chat) VerifyProtectedContext(ctx context.Context, p *ProtectedContext, dictionary map[string]string) (context.Context, []orchestrator.Message, error) {
	if p == nil || c.manager.cfg.PIIService == nil {
		return ctx, nil, ErrProtectedContext
	}
	history, err := p.history()
	if err != nil {
		return ctx, nil, err
	}
	payload, err := p.receiptPayload(c.privacyScope(), dictionary)
	if err != nil {
		return ctx, nil, err
	}
	verified, err := c.manager.cfg.PIIService.VerifyContextWithOverlay(ctx, payload, p.Receipt, dictionary)
	if err != nil {
		return ctx, nil, fmt.Errorf("%w: receipt", ErrProtectedContext)
	}
	return verified, history, nil
}

func protectedMessages(history []orchestrator.Message) ([]ProtectedMessage, error) {
	out := make([]ProtectedMessage, 0, len(history))
	for _, m := range history {
		if !orchestrator.IsProtectedHistory(m) || len(m.Files) != 0 || m.Role == "system" && !m.Compact {
			return nil, ErrProtectedContext
		}
		item := ProtectedMessage{Role: m.Role, Content: m.Content, Compact: m.Compact, Attachment: m.Attachment, ToolCallID: m.ToolCallID}
		for _, call := range m.ToolCalls {
			item.ToolCalls = append(item.ToolCalls, contextToolCall{ID: call.ID, Name: call.Name, Arguments: call.Arguments})
		}
		out = append(out, item)
	}
	return out, nil
}

func (c *Chat) certifyProtectedContextLocked(turnID string) {
	if !c.privacyEnabled || c.privacyTurn == nil || c.manager.cfg.PIIService == nil {
		return
	}
	snapshot := c.privacyTurn.Snapshot()
	messages, err := protectedMessages(c.history)
	if err != nil {
		return
	}
	candidate := ProtectedContext{SourceSeq: c.nextSeq, TurnID: turnID, Messages: messages, DictionaryRevision: snapshot.Revision, Dictionary: snapshot.Dictionary}
	if _, err = candidate.history(); err != nil {
		return
	}
	payload, err := candidate.receiptPayload(c.privacyScope(), snapshot.Dictionary)
	if err != nil {
		return
	}
	candidate.Receipt, err = c.manager.cfg.PIIService.SignContext(payload, snapshot)
	if err != nil {
		return
	}
	c.protectedSnapshot = &candidate
	c.protectedDurable = false
	c.lastCertifiedTurn = turnID
}

func (c *Chat) ProtectedContextSnapshot(ctx context.Context, turnID string) (ProtectedContextSnapshot, error) {
	c.ctxWriteMu.Lock()
	defer c.ctxWriteMu.Unlock()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.invalidated || c.turnInProgress || c.protectedSnapshot == nil || c.protectedSnapshot.TurnID != turnID {
		return ProtectedContextSnapshot{}, ErrProtectedContext
	}
	snapshot := *c.protectedSnapshot
	if c.manager.cfg.PIIService == nil {
		return ProtectedContextSnapshot{}, ErrProtectedContext
	}
	if err := c.manager.cfg.PIIService.CheckContextFreshness(ctx, c.privacyScope(), turnID); err != nil {
		return ProtectedContextSnapshot{}, err
	}
	recovered, err := c.manager.cfg.PIIService.Recover(ctx, c.privacyScope(), turnID)
	if err != nil {
		return ProtectedContextSnapshot{}, err
	}
	dictionary := cloneStringMap(recovered.Seed)
	if dictionary == nil {
		dictionary = map[string]string{}
	}
	for token, original := range recovered.Delta {
		if old, ok := dictionary[token]; ok && old != original {
			return ProtectedContextSnapshot{}, ErrProtectedContext
		}
		dictionary[token] = original
	}
	if snapshot.Dictionary != nil && !maps.Equal(snapshot.Dictionary, dictionary) {
		return ProtectedContextSnapshot{}, ErrProtectedContext
	}
	snapshot.Dictionary = dictionary
	if _, _, err = c.VerifyProtectedContext(ctx, &snapshot, nil); err != nil {
		return ProtectedContextSnapshot{}, err
	}

	if !c.protectedDurable {
		if err = c.writeProtectedContextLocked(ctx); err != nil {
			return ProtectedContextSnapshot{}, err
		}
	}
	return snapshot, nil
}

func (c *Chat) persistProtectedTerminalLocked(turnID string) bool {
	if !c.privacyEnabled || c.privacyTurn == nil {
		return true
	}
	c.mu.Unlock()
	c.ctxWriteMu.Lock()
	defer c.ctxWriteMu.Unlock()
	c.mu.Lock()
	if c.invalidated || c.currentTurnID != turnID {
		return false
	}
	c.certifyProtectedContextLocked(turnID)
	if c.protectedSnapshot == nil || c.protectedSnapshot.TurnID != turnID || c.manager.cfg.ContextStore == nil {
		return true
	}
	_ = c.writeProtectedContextLocked(c.lifecycleCtx)
	return true
}

func (c *Chat) writeProtectedContextLocked(parent context.Context) error {
	if c.manager.cfg.ContextStore == nil {
		return ErrProtectedContextPersistence
	}
	snap := c.snapshotContextLocked()
	if snap.context == nil {
		return ErrProtectedContextPersistence
	}
	ctx, cancel := context.WithTimeout(parent, contextWriteTimeout)
	defer cancel()
	if err := c.manager.cfg.ContextStore.Upsert(ctx, snap.projectID, snap.workspaceID, snap.chatID, snap.context, snap.compactAtSeq); err != nil {
		return ErrProtectedContextPersistence
	}
	c.lastContextWritten = snap.seq
	c.protectedDurable = true
	return nil
}
