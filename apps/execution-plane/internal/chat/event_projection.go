package chat

import (
	"strings"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
)

func projectEvent(event orchestrator.Event, nativeTasks bool) orchestrator.Event {
	if nativeTasks {
		return event
	}
	if strings.HasPrefix(event.Type, "task.") || strings.HasPrefix(event.Type, "chat.delivery.") {
		event.Type = "chat.extension"
		event.Agent = nil
		event.TurnID = nil
		event.Payload = map[string]any{}
		return event
	}
	if event.Type == orchestrator.EventAgentDone {
		payload := make(map[string]any, len(event.Payload))
		for key, value := range event.Payload {
			if key != "requested_model" && key != "model" {
				payload[key] = value
			}
		}
		event.Payload = payload
	}
	return event
}
