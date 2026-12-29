package orchestrator

import (
	"crypto/sha256"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
)

type clientToolCorrelation struct {
	scope         pii.Scope
	turnID        string
	apiKeyID      string
	fence         int64
	claimDigest   [32]byte
	correlationID string
	toolName      string
}

func newClientToolCorrelation(turn *pii.Turn, correlationID, toolName string) *clientToolCorrelation {
	claim := turn.Claim()
	return &clientToolCorrelation{scope: turn.Scope(), turnID: claim.TurnID, apiKeyID: claim.APIKeyID, fence: claim.Fence, claimDigest: sha256.Sum256([]byte(claim.Token)), correlationID: correlationID, toolName: toolName}
}

func (mark *clientToolCorrelation) valid(turn *pii.Turn, id string) bool {
	if turn == nil || mark == nil || mark.scope != turn.Scope() || mark.correlationID != id {
		return false
	}
	claim := turn.Claim()
	if mark.turnID == "" || mark.turnID != claim.TurnID || mark.apiKeyID != claim.APIKeyID || mark.fence != claim.Fence || mark.claimDigest != sha256.Sum256([]byte(claim.Token)) {
		return false
	}
	_, err := validateOpaqueCorrelationToken(id)
	return err == nil
}

func isOfferedClientTool(name string, tools []Tool) bool {
	if reservedTool(name) {
		return false
	}
	for _, tool := range tools {
		if tool.Kind == ToolKindClient && tool.Name == name {
			return true
		}
	}
	return false
}

func RekeyProtectedHistoryCorrelations(turn *pii.Turn, history []Message) ([]Message, error) {
	if turn == nil {
		return history, nil
	}
	result := cloneMessages(history)
	seen := map[string]bool{}
	for index := 0; index < len(result); index++ {
		message := &result[index]
		if message.Role == "tool" {
			if _, err := validateOpaqueCorrelationToken(message.ToolCallID); err == nil {
				return nil, pii.ErrUnsupportedJSON
			}
			continue
		}
		if message.Role != "assistant" || len(message.ToolCalls) == 0 {
			continue
		}
		hasOpaque := false
		for _, call := range message.ToolCalls {
			if _, err := validateOpaqueCorrelationToken(call.ID); err == nil {
				hasOpaque = true
				break
			}
		}
		if !hasOpaque {
			continue
		}
		if message.ToolCallID != "" {
			return nil, pii.ErrUnsupportedJSON
		}
		positions := make(map[string]int, len(message.ToolCalls))
		for offset, call := range message.ToolCalls {
			if _, duplicate := positions[call.ID]; duplicate || call.ID == "" {
				return nil, pii.ErrUnsupportedJSON
			}
			positions[call.ID] = offset
		}
		end := index + len(message.ToolCalls)
		if end >= len(result) {
			return nil, pii.ErrUnsupportedJSON
		}
		if end+1 < len(result) && result[end+1].Role == "tool" {
			return nil, pii.ErrUnsupportedJSON
		}
		for next := index + 1; next <= end; next++ {
			reply := &result[next]
			offset, found := positions[reply.ToolCallID]
			if reply.Role != "tool" || !found || len(reply.ToolCalls) != 0 {
				return nil, pii.ErrUnsupportedJSON
			}
			delete(positions, reply.ToolCallID)
			call := &message.ToolCalls[offset]
			if _, err := validateOpaqueCorrelationToken(call.ID); err != nil {
				continue
			}
			if seen[call.ID] {
				return nil, pii.ErrUnsupportedJSON
			}
			seen[call.ID] = true
			// These calls belong only to a complete, matched historical batch.
			// Do not carry a previous turn's live paging authorization into replay.
			call.protectedPaging = false
			call.historicalPaging = historicalPagingFields(call.Name) != nil
			if call.clientCorrelation.valid(turn, call.ID) && call.clientCorrelation.toolName == call.Name && reply.clientCorrelation == call.clientCorrelation {
				continue
			}
			correlation, err := mintApprovedCorrelationToken()
			if err != nil {
				return nil, err
			}
			mark := newClientToolCorrelation(turn, correlation, call.Name)
			call.ID = correlation
			call.approvedMark = nil
			call.wikiCorrelationID = ""
			call.clientCorrelation = mark
			reply.ToolCallID = correlation
			reply.approvedResultMark = nil
			reply.wikiCorrelationID = ""
			reply.clientCorrelation = mark
		}
		index = end
	}
	return result, nil
}
