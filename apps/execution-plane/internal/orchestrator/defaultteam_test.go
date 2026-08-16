package orchestrator

import (
	"strings"
	"testing"
)

func TestBuiltinDefaultTeam(t *testing.T) {
	t.Parallel()

	team := BuiltinDefaultTeam()

	if team.ID != DefaultTeamID {
		t.Errorf("ID = %q, want %q", team.ID, DefaultTeamID)
	}
	if team.Name != DefaultTeamName {
		t.Errorf("Name = %q, want %q", team.Name, DefaultTeamName)
	}

	orb := team.Orchestrator
	if orb.Name != "orchestrator" || orb.Mode != ModePrimary {
		t.Errorf("orchestrator = %+v, want name orchestrator mode primary", orb)
	}
	if orb.SystemPrompt == "" {
		t.Errorf("orchestrator prompt is empty")
	}
	if !strings.Contains(orb.SystemPrompt, "{{member_names}}") {
		t.Errorf("orchestrator prompt must contain {{member_names}} placeholder")
	}

	if len(team.Members) != 2 {
		t.Fatalf("members = %d, want 2", len(team.Members))
	}
	res := team.Members[0]
	if res.Agent.Name != "researcher" || res.Position != 0 || res.Role != "leaf" || res.Agent.Mode != ModeSubagent {
		t.Errorf("member[0] = %+v, want researcher/0/leaf/subagent", res)
	}
	cod := team.Members[1]
	if cod.Agent.Name != "coder" || cod.Position != 1 || cod.Role != "leaf" || cod.Agent.Mode != ModeSubagent {
		t.Errorf("member[1] = %+v, want coder/1/leaf/subagent", cod)
	}

	for _, m := range team.Members {
		if m.Agent.SystemPrompt == "" {
			t.Errorf("member %s prompt is empty", m.Agent.Name)
		}
		for _, placeholder := range []string{"{{name}}", "{{role}}", "{{permissions_summary}}"} {
			if !strings.Contains(m.Agent.SystemPrompt, placeholder) {
				t.Errorf("member %s prompt must contain %s", m.Agent.Name, placeholder)
			}
		}
	}

	if got := team.MemberNames(); len(got) != 2 || got[0] != "researcher" || got[1] != "coder" {
		t.Errorf("MemberNames() = %v, want [researcher coder]", got)
	}
	if subs := team.Subagents(); len(subs) != 2 {
		t.Errorf("Subagents() = %d, want 2", len(subs))
	}
	if _, ok := team.MemberByType("coder"); !ok {
		t.Errorf("MemberByType(coder) not found")
	}
}

func TestBuiltinDefaultTeamFresh(t *testing.T) {
	t.Parallel()

	first := BuiltinDefaultTeam()
	second := BuiltinDefaultTeam()
	if first.Orchestrator.SystemPrompt != second.Orchestrator.SystemPrompt {
		t.Errorf("fresh teams must be identical")
	}
	first.Members[0].Role = "mutated"
	if second.Members[0].Role == "mutated" {
		t.Errorf("mutating one result must not affect the next call")
	}
}
