package orchestrator

import (
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
	"testing"
)

func TestNativeMediaToolsRequireAssignmentAndRespectDeny(t *testing.T) {
	for _, name := range []string{"generate_image", "register_artifact"} {
		for _, test := range []struct {
			name  string
			agent AgentDefinition
			want  bool
		}{
			{"unassigned", AgentDefinition{Permissions: PermissionSet{name: true}}, false},
			{"assigned", AgentDefinition{ToolsEnabled: []ToolSpec{{Name: name}}}, true},
			{"denied", AgentDefinition{ToolsEnabled: []ToolSpec{{Name: name}}, Permissions: PermissionSet{name: false}}, false},
		} {
			t.Run(name+"/"+test.name, func(t *testing.T) {
				for _, got := range []PermissionSet{rootPermissions(test.agent), childPermissions(test.agent)} {
					if got[name] != test.want {
						t.Fatalf("permission = %v", got[name])
					}
				}
				tools := buildSubagentTools(nil, nil, subagent.PermissionSet{name: true}, test.agent, nil)
				found := false
				for _, tool := range tools {
					if tool.Name == name {
						found = true
					}
				}
				if found != test.want {
					t.Fatalf("tool exposure = %v", found)
				}
			})
		}
		rt := NewRuntime(nil, nil, subagent.Config{})
		st := &turnState{rt: rt, perms: PermissionSet{name: true}}
		member := Member{Agent: AgentDefinition{ToolsEnabled: []ToolSpec{{Name: name}}}}
		if !st.derivePermissions(member)[name] {
			t.Fatal("assigned child lost permission")
		}
		st.perms[name] = false
		if st.derivePermissions(member)[name] {
			t.Fatal("child bypassed parent permission")
		}
	}
}
