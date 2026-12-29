package gateway

import "os"

import (
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
)

type CapabilitiesResponse struct {
	ProtocolVersion           int      `json:"protocol_version"`
	ContractVersion           int      `json:"contract_version,omitempty"`
	SupportedContractVersions []int    `json:"supported_contract_versions,omitempty"`
	LegacyV2Mode              string   `json:"legacy_v2_mode,omitempty"`
	Families                  []string `json:"families"`
	EventTypes                []string `json:"event_types"`
	ToolKinds                 []string `json:"tool_kinds"`
	Features                  []string `json:"features"`
}

var emittedEventTypes = []string{
	orchestrator.EventPing,
	orchestrator.EventTurnStarted,
	orchestrator.EventChatTitleUpdated,
	orchestrator.EventChatCronWakeup,
	orchestrator.EventBillingLimitReached,
	orchestrator.EventBillingCreditExhausted,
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

func wikiOriginalSourcesAdvertised() bool {
	return fakesystem.ManagedWikiEnabledFromEnv() || os.Getenv("WIKI_ORIGINAL_SOURCES_ENABLED") == "true"
}

func CapabilitiesFor(version int) CapabilitiesResponse {
	return CapabilitiesWithExtensions(version, false)
}

func CapabilitiesWithExtensions(version int, nativeTasks bool) CapabilitiesResponse {
	response := Capabilities()
	if version == 3 {
		response.EventTypes = append(response.EventTypes, orchestrator.EventAgentArtifact, orchestrator.EventAgentArtifactMutation)
		response.Features = append(response.Features, "agent_artifacts", "turn_model_override", "agent_set_chat_title_permission", "turn_reasoning_effort_override", "turn_max_output_tokens_override")
		if nativeTasks {
			response.EventTypes = append(response.EventTypes, "task.started", "task.event", "task.completed", "task.failed", "task.cancelled", "chat.delivery.queued", "chat.delivery.delivered")
			response.Families = append(response.Families, "task")
			response.Features = append(response.Features, "detached_background", "native_deliveries", "cross_team_delegation", "phase_classification", "finite_choice_classification", "independent_jobs", "originless_deliveries", "delegated_job_lifecycle", "delegation_notify_origin", "strict_model")
		}
		if attachments.Enabled() {
			response.Features = append(response.Features, "chat_attachments", "chat_attachment_originals")
		}
		if wikiOriginalSourcesAdvertised() {
			response.Features = append(response.Features, "wiki_original_sources")
		}
		response.ProtocolVersion = 3
		response.ContractVersion = 3
		response.SupportedContractVersions = []int{2, 3}
		response.LegacyV2Mode = "historical_reads_replay_only"
		return response
	}
	return response
}
