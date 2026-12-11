package wiki

import (
	"context"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"testing"
)

func TestClassifierContextPreservesOnlyMatchingAgentAttribution(t *testing.T) {
	a := actor("retrieval")
	for _, change := range []string{"matching", "project", "api_key", "workspace", "origin_type", "origin_id", "absent"} {
		t.Run(change, func(t *testing.T) {
			current := a.Scope("subagent")
			current.AgentID = "agent-child"
			switch change {
			case "project":
				current.ProjectID = "another"
			case "api_key":
				current.APIKeyID = "another"
			case "workspace":
				current.WorkspaceID = "another"
			case "origin_type":
				current.OriginType = "another"
			case "origin_id":
				current.OriginID = "another"
			}
			ctx := context.Background()
			if change != "absent" {
				ctx = usage.WithScope(ctx, current)
			}
			scoped, ok := usage.FromContext(classifierContext(ctx, a, "category_query"))
			want := a.Scope("category_query")
			if change == "matching" {
				want.AgentID = "agent-child"
			}
			if !ok || scoped != want {
				t.Fatal(scoped, want)
			}
		})
	}
}
