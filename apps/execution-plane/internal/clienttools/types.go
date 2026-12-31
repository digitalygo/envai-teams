package clienttools

import (
	"context"
	"encoding/json"
	"time"
)

// Parameters is the raw JSON Schema shown to the LLM as the function-call
// shape; Timeout is the caller-side deadline to post tool-output.
type Definition struct {
	Name        string
	Description string
	Parameters  json.RawMessage
	Timeout     time.Duration
	PII         PIIPolicy
	PIISelected PIISelection
	PIIProtect  func(context.Context, string) (string, error)
	PIIValidate func(string) error
}

// AuthorizedTool is the minimal input of Resolve: the tool name an agent is
// authorized for, taken from agent_definition.tools. The caller converts its
// own tool-spec type (orchestrator.ToolSpec) to this to avoid an import
// cycle with the orchestrator package, so ToolSpec Extras never reach the
// resolver and cannot override registry metadata.
type AuthorizedTool struct {
	Name string
}

// Warning reports a deterministic resolution decision without sensitive
// data: only the tool name and a machine-readable reason.
type Warning struct {
	Name   string
	Reason string
}

// Reasons reported by Resolve.
const (
	ReasonNotRegistered = "not_registered"
)

// DefaultTimeout is the caller-side deadline applied when a registration
// carries no valid timeout_seconds (directive default: 120s).
const DefaultTimeout = 120 * time.Second

// TimeoutFromSeconds converts a registration timeout_seconds to a Duration.
// Values outside the 1-600 API contract (validated by the control-plane
// registration requests) fall back to DefaultTimeout instead of producing a
// zero or negative deadline.
func TimeoutFromSeconds(secs int) time.Duration {
	if secs < 1 || secs > 600 {
		return DefaultTimeout
	}
	return time.Duration(secs) * time.Second
}
