package gateway

import "github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"

type CapabilitiesResponse struct {
	ProtocolVersion int      `json:"protocol_version"`
	Families        []string `json:"families"`
	EventTypes      []string `json:"event_types"`
	ToolKinds       []string `json:"tool_kinds"`
	Features        []string `json:"features"`
}

var emittedEventTypes = []string{
	orchestrator.EventPing,
	orchestrator.EventTurnStarted,
	orchestrator.EventChatTitleUpdated,
	orchestrator.EventChatCronWakeup,
	orchestrator.EventTurnCompleted,
	orchestrator.EventTurnCancelled,
	orchestrator.EventTurnFailed,
	orchestrator.EventTurnSteered,
	orchestrator.EventAgentStarted,
	orchestrator.EventAgentTextDelta,
	orchestrator.EventAgentTextDone,
	orchestrator.EventAgentDelegated,
	orchestrator.EventAgentToolStart,
	orchestrator.EventAgentToolComplete,
	orchestrator.EventAgentToolRequest,
	orchestrator.EventAgentToolResult,
	orchestrator.EventAgentContextCompacting,
	orchestrator.EventAgentContextCompacted,
	orchestrator.EventAgentDone,
}

func Capabilities() CapabilitiesResponse {
	return CapabilitiesResponse{
		ProtocolVersion: 2,
		Families:        []string{"turn", "agent", "chat"},
		EventTypes:      append([]string(nil), emittedEventTypes...),
		ToolKinds:       []string{orchestrator.ToolKindServer, orchestrator.ToolKindClient, orchestrator.ToolKindKnowledge, orchestrator.ToolKindCode},
		Features:        []string{"replay", "fork", "restore", "ping", "background_delegation", "client_tools", "chat_title", "cron"},
	}
}
