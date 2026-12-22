package orchestrator

import (
	"context"
	"errors"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

func TestAgentReasoningUsesOwnConfigurationRatherThanParent(t *testing.T) {
	parent, err := usage.WithReasoningEffort(context.Background(), "high")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		cfg  map[string]any
		want string
	}{
		{name: "default does not inherit", want: "default"},
		{name: "explicit none", cfg: map[string]any{"reasoning_effort": "none"}, want: "none"},
		{name: "explicit xhigh", cfg: map[string]any{"reasoning_effort": "xhigh"}, want: "xhigh"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, err := agentReasoningContext(parent, AgentDefinition{Config: tc.cfg})
			if err != nil || usage.ReasoningEffortFromContext(ctx) != tc.want {
				t.Fatalf("effort = %q, err = %v; want %q", usage.ReasoningEffortFromContext(ctx), err, tc.want)
			}
		})
	}
	for _, value := range []any{true, "", "unsupported"} {
		if _, err := agentReasoningContext(parent, AgentDefinition{Config: map[string]any{"reasoning_effort": value}}); !errors.Is(err, usage.ErrInvalidReasoningEffort) {
			t.Fatalf("invalid effort %v: got %v", value, err)
		}
	}
}
