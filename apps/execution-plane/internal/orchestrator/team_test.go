package orchestrator

import "testing"

func testDefinition() TeamDefinition {
	return TeamDefinition{
		ID:   "team_test",
		Name: "Test team",
		Orchestrator: AgentDefinition{
			ID:   "agt_orb",
			Name: "orchestrator",
			Mode: ModePrimary,
		},
		Members: []Member{
			{Agent: AgentDefinition{ID: "agt_a", Name: "alpha", Mode: ModeSubagent}, Position: 0, Role: "leaf"},
			{Agent: AgentDefinition{ID: "agt_b", Name: "beta", Mode: ModePrimary}, Position: 1, Role: "leaf"},
			{Agent: AgentDefinition{ID: "agt_c", Name: "gamma", Mode: ModeSubagent}, Position: 2, Role: "leaf"},
		},
	}
}

func TestMemberByType(t *testing.T) {
	t.Parallel()

	team := testDefinition()

	m, ok := team.MemberByType("beta")
	if !ok || m.Agent.Name != "beta" {
		t.Errorf("MemberByType(beta) = %+v, %v", m, ok)
	}
	if _, ok := team.MemberByType("nobody"); ok {
		t.Errorf("MemberByType(nobody) found, want not found")
	}
	if _, ok := team.MemberByType("orchestrator"); ok {
		t.Errorf("MemberByType(orchestrator) found, want orchestrator excluded from members")
	}
}

func TestMemberNames(t *testing.T) {
	t.Parallel()

	team := testDefinition()
	want := []string{"alpha", "beta", "gamma"}

	got := team.MemberNames()
	if len(got) != len(want) {
		t.Fatalf("MemberNames() = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("MemberNames()[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestSubagents(t *testing.T) {
	t.Parallel()

	team := testDefinition()

	subs := team.Subagents()
	if len(subs) != 2 {
		t.Fatalf("Subagents() = %d, want 2 (primary filtered out)", len(subs))
	}
	if subs[0].Agent.Name != "alpha" || subs[1].Agent.Name != "gamma" {
		t.Errorf("Subagents() order = %+v, want alpha then gamma", subs)
	}
	if subs[0].Position != 0 || subs[1].Position != 2 {
		t.Errorf("Subagents() positions = %d, %d", subs[0].Position, subs[1].Position)
	}
}

func TestSubagentsEmpty(t *testing.T) {
	t.Parallel()

	team := TeamDefinition{ID: "team_test", Name: "No subs", Members: nil}
	if subs := team.Subagents(); len(subs) != 0 {
		t.Errorf("Subagents() = %+v, want empty", subs)
	}
	if names := team.MemberNames(); len(names) != 0 {
		t.Errorf("MemberNames() = %v, want empty", names)
	}
}

func TestCapabilityHint(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		m    Member
		want string
	}{
		{"execute", Member{Agent: AgentDefinition{Permissions: PermissionSet{"execute": true}}}, "esecuzione codice"},
		{"knowledge", Member{Agent: AgentDefinition{CanWriteKnowledge: true}}, "modifica wiki"},
		{"skills", Member{Agent: AgentDefinition{CanWriteSkills: true}}, "crea skills"},
		{"websearch", Member{Agent: AgentDefinition{Permissions: PermissionSet{"websearch": true}}}, "ricerca web"},
		{"webfetch", Member{Agent: AgentDefinition{Permissions: PermissionSet{"webfetch": true}}}, "ricerca web"},
		{"calculator", Member{Agent: AgentDefinition{Permissions: PermissionSet{"calculator": true}}}, "calcolo"},
		{"unit converter", Member{Agent: AgentDefinition{Permissions: PermissionSet{"unit_converter": true}}}, "conversione unità"},
		{"web tools together", Member{Agent: AgentDefinition{Permissions: PermissionSet{"websearch": true, "webfetch": true}}}, "ricerca web"},
		{"combined", Member{Agent: AgentDefinition{Permissions: PermissionSet{"execute": true}, CanWriteKnowledge: true, CanWriteSkills: true}}, "esecuzione codice, modifica wiki, crea skills"},
		{"combined with new tools", Member{Agent: AgentDefinition{Permissions: PermissionSet{"execute": true, "websearch": true, "webfetch": true, "calculator": true, "unit_converter": true}, CanWriteKnowledge: true, CanWriteSkills: true}}, "esecuzione codice, modifica wiki, crea skills, ricerca web, calcolo, conversione unità"},
		{"role fallback", Member{Role: "leaf"}, "leaf"},
		{"generic fallback", Member{}, "generico"},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.m.CapabilityHint(); got != tt.want {
				t.Errorf("CapabilityHint() = %q, want %q", got, tt.want)
			}
		})
	}
}
