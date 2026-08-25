package orchestrator

import (
	"context"
	"errors"
	"regexp"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v4"
)

// Mock columns as returned by the store queries.
var (
	chatCols     = []string{"team_id"}
	teamCols     = []string{"id", "name", "orchestrator_id"}
	agentCols    = []string{"id", "name", "description", "system_prompt", "model", "mode", "tools_enabled", "external_tools_enabled", "permissions", "can_write_knowledge", "can_write_skills", "config"}
	memberCols   = append([]string{"position", "role"}, agentCols...)
	defaultsCols = []string{"role", "model_id"}
	availCols    = []string{"1"}
	toolCols     = []string{"name", "description", "parameters", "timeout_seconds"}
)

func newStoreMock(t *testing.T) pgxmock.PgxPoolIface {
	t.Helper()
	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("pgxmock.NewPool() error = %v", err)
	}
	return mock
}

func expectQuery(mock pgxmock.PgxPoolIface, sql string) *pgxmock.ExpectedQuery {
	return mock.ExpectQuery(regexp.QuoteMeta(sql))
}

const (
	testChatID = "cht_01ARZ3NDEKTSV4RRFFQ69G5FAV"
	testWsID   = "wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV"
	testUserID = "usr_01ARZ3NDEKTSV4RRFFQ69G5FAV"
	testTeamID = "team_01ARZ3NDEKTSV4RRFFQ69G5FAV"
)

func TestResolveTeam(t *testing.T) {
	t.Parallel()

	mock := newStoreMock(t)
	store := NewStore(mock)

	expectQuery(mock, chatQuery).WithArgs(testChatID, testWsID, testUserID).
		WillReturnRows(pgxmock.NewRows(chatCols).AddRow(testTeamID))
	expectQuery(mock, teamQuery).WithArgs(testTeamID, testUserID).
		WillReturnRows(pgxmock.NewRows(teamCols).AddRow(testTeamID, "Team A", "agt_orb"))
	expectQuery(mock, agentQuery).WithArgs("agt_orb", testUserID).
		WillReturnRows(pgxmock.NewRows(agentCols).AddRow(
			"agt_orb", "orchestrator", "Runs the team", "You are the orchestrator", "orb-model",
			"primary", `[{"name":"delegate_task"}]`, `[]`, `{"write_knowledge":true}`,
			true, false, `{"max_rounds":5}`,
		))
	expectQuery(mock, membersQuery).WithArgs(testTeamID, testUserID).
		WillReturnRows(pgxmock.NewRows(memberCols).
			AddRow(0, nil, "agt_res", "researcher", nil, "Researcher prompt", nil, "subagent",
				`[{"name":"read","glob":"**"}]`, `[{"name":"webfetch"}]`, `{"read":true}`,
				false, false, `{}`).
			AddRow(1, "leaf", "agt_cod", "coder", "Writes code", "Coder prompt", "cod-model", "subagent",
				`[]`, `[]`, `{}`, false, true, `{}`).
			AddRow(2, "leaf", "agt_bld", "build", nil, "Build prompt", nil, "primary",
				`[]`, `[]`, `{}`, true, false, `{}`))

	team, err := store.ResolveTeam(context.Background(), testUserID, testWsID, testChatID)
	if err != nil {
		t.Fatalf("ResolveTeam() error = %v", err)
	}

	if team.ID != testTeamID || team.Name != "Team A" {
		t.Errorf("team = %s %q, want %s %q", team.ID, team.Name, testTeamID, "Team A")
	}

	orb := team.Orchestrator
	if orb.ID != "agt_orb" || orb.Name != "orchestrator" || orb.Mode != ModePrimary {
		t.Errorf("orchestrator = %+v, want agt_orb/orchestrator/primary", orb)
	}
	if orb.Model != "orb-model" || orb.SystemPrompt != "You are the orchestrator" {
		t.Errorf("orchestrator model/prompt = %q %q", orb.Model, orb.SystemPrompt)
	}
	if orb.Description != "Runs the team" || !orb.CanWriteKnowledge || orb.CanWriteSkills {
		t.Errorf("orchestrator description/flags = %+v", orb)
	}
	if len(orb.ToolsEnabled) != 1 || orb.ToolsEnabled[0].Name != "delegate_task" {
		t.Errorf("orchestrator tools = %+v", orb.ToolsEnabled)
	}
	if !orb.Permissions["write_knowledge"] {
		t.Errorf("orchestrator permissions = %+v", orb.Permissions)
	}
	if orb.Config["max_rounds"] != float64(5) {
		t.Errorf("orchestrator config = %+v", orb.Config)
	}

	if len(team.Members) != 3 {
		t.Fatalf("members = %d, want 3", len(team.Members))
	}
	res := team.Members[0]
	if res.Position != 0 || res.Role != "" || res.Agent.Name != "researcher" || res.Agent.Mode != ModeSubagent {
		t.Errorf("member[0] = %+v", res)
	}
	cod := team.Members[1]
	if cod.Position != 1 || cod.Role != "leaf" || cod.Agent.Name != "coder" {
		t.Errorf("member[1] = %+v", cod)
	}
	if cod.Agent.Model != "cod-model" || cod.Agent.Description != "Writes code" || !cod.Agent.CanWriteSkills {
		t.Errorf("member[1] agent = %+v", cod.Agent)
	}
	if team.Members[2].Agent.Mode != ModePrimary {
		t.Errorf("member[2] mode = %q, want primary kept in list", team.Members[2].Agent.Mode)
	}

	// Order and filtering helpers must follow position order.
	if got := team.MemberNames(); len(got) != 3 || got[0] != "researcher" || got[1] != "coder" || got[2] != "build" {
		t.Errorf("MemberNames() = %v", got)
	}
	if subs := team.Subagents(); len(subs) != 2 || subs[0].Agent.Name != "researcher" || subs[1].Agent.Name != "coder" {
		t.Errorf("Subagents() = %+v", subs)
	}
	if _, ok := team.MemberByType("coder"); !ok {
		t.Errorf("MemberByType(coder) not found")
	}
	if _, ok := team.MemberByType("nobody"); ok {
		t.Errorf("MemberByType(nobody) found, want not found")
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unexpected db queries: %v", err)
	}
}

func TestResolveTeamChatNotFound(t *testing.T) {
	t.Parallel()

	mock := newStoreMock(t)
	store := NewStore(mock)
	expectQuery(mock, chatQuery).WithArgs(testChatID, testWsID, testUserID).
		WillReturnError(pgx.ErrNoRows)

	_, err := store.ResolveTeam(context.Background(), testUserID, testWsID, testChatID)
	if !errors.Is(err, ErrChatNotFound) {
		t.Errorf("ResolveTeam() error = %v, want ErrChatNotFound", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unexpected db queries: %v", err)
	}
}

func TestResolveTeamNoTeamID(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		teamID any
	}{
		{"null team_id", nil},
		{"empty team_id", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			mock := newStoreMock(t)
			store := NewStore(mock)
			expectQuery(mock, chatQuery).WithArgs(testChatID, testWsID, testUserID).
				WillReturnRows(pgxmock.NewRows(chatCols).AddRow(tt.teamID))

			_, err := store.ResolveTeam(context.Background(), testUserID, testWsID, testChatID)
			if !errors.Is(err, ErrTeamRequired) {
				t.Errorf("ResolveTeam() error = %v, want ErrTeamRequired", err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Errorf("unexpected db queries: %v", err)
			}
		})
	}
}

func TestResolveTeamMissingTeamRow(t *testing.T) {
	t.Parallel()

	mock := newStoreMock(t)
	store := NewStore(mock)
	expectQuery(mock, chatQuery).WithArgs(testChatID, testWsID, testUserID).
		WillReturnRows(pgxmock.NewRows(chatCols).AddRow(testTeamID))
	expectQuery(mock, teamQuery).WithArgs(testTeamID, testUserID).
		WillReturnError(pgx.ErrNoRows)

	_, err := store.ResolveTeam(context.Background(), testUserID, testWsID, testChatID)
	if !errors.Is(err, ErrTeamNotFound) {
		t.Errorf("ResolveTeam() error = %v, want ErrTeamNotFound", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unexpected db queries: %v", err)
	}
}

func TestResolveTeamMissingOrchestrator(t *testing.T) {
	t.Parallel()

	mock := newStoreMock(t)
	store := NewStore(mock)
	expectQuery(mock, chatQuery).WithArgs(testChatID, testWsID, testUserID).
		WillReturnRows(pgxmock.NewRows(chatCols).AddRow(testTeamID))
	expectQuery(mock, teamQuery).WithArgs(testTeamID, testUserID).
		WillReturnRows(pgxmock.NewRows(teamCols).AddRow(testTeamID, "Team A", "agt_orb"))
	expectQuery(mock, agentQuery).WithArgs("agt_orb", testUserID).
		WillReturnError(pgx.ErrNoRows)

	_, err := store.ResolveTeam(context.Background(), testUserID, testWsID, testChatID)
	if err == nil {
		t.Fatal("ResolveTeam() error = nil, want an error when the orchestrator cannot be loaded")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unexpected db queries: %v", err)
	}
}

func TestResolveTeamJSONParsing(t *testing.T) {
	t.Parallel()

	mock := newStoreMock(t)
	store := NewStore(mock)

	expectQuery(mock, chatQuery).WithArgs(testChatID, testWsID, testUserID).
		WillReturnRows(pgxmock.NewRows(chatCols).AddRow(testTeamID))
	expectQuery(mock, teamQuery).WithArgs(testTeamID, testUserID).
		WillReturnRows(pgxmock.NewRows(teamCols).AddRow(testTeamID, "Team A", "agt_orb"))
	expectQuery(mock, agentQuery).WithArgs("agt_orb", testUserID).
		WillReturnRows(pgxmock.NewRows(agentCols).AddRow(
			"agt_orb", "orchestrator", nil, "Prompt", nil, "primary", `{broken`, `[]`, `[1,2]`, false, false, `"str"`,
		))
	expectQuery(mock, membersQuery).WithArgs(testTeamID, testUserID).
		WillReturnRows(pgxmock.NewRows(memberCols).
			AddRow(0, nil, "agt_res", "researcher", nil, "Prompt", nil, "subagent",
				`[{"name":"ok","extra":1},42]`, `not-json`, `{`, false, false, `{broken`).
			AddRow(1, nil, "agt_cod", "coder", nil, "Prompt", nil, "subagent",
				`[{"name":"write"}]`, `[]`, `{"read":true,"write":"yes","n":0,"none":null}`, false, false, `{"x":1}`))

	team, err := store.ResolveTeam(context.Background(), testUserID, testWsID, testChatID)
	if err != nil {
		t.Fatalf("ResolveTeam() error = %v", err)
	}

	orb := team.Orchestrator
	if len(orb.ToolsEnabled) != 0 || len(orb.ExternalToolsEnabled) != 0 || len(orb.Permissions) != 0 || len(orb.Config) != 0 {
		t.Errorf("malformed orchestrator jsonb must parse as empty, got %+v", orb)
	}

	res := team.Members[0].Agent
	if len(res.ToolsEnabled) != 1 || res.ToolsEnabled[0].Name != "ok" {
		t.Errorf("tools = %+v, want single ok spec, malformed element skipped", res.ToolsEnabled)
	}
	if extra, ok := res.ToolsEnabled[0].Extras["extra"]; !ok || extra != float64(1) {
		t.Errorf("tool extras = %+v, want raw extras kept", res.ToolsEnabled[0].Extras)
	}
	if len(res.ExternalToolsEnabled) != 0 || len(res.Permissions) != 0 || len(res.Config) != 0 {
		t.Errorf("malformed member jsonb must parse as empty, got %+v", res)
	}

	cod := team.Members[1].Agent
	if !cod.Permissions["read"] || !cod.Permissions["write"] || cod.Permissions["n"] || cod.Permissions["none"] {
		t.Errorf("permissions = %+v, want truthiness coercion", cod.Permissions)
	}
	if cod.Config["x"] != float64(1) {
		t.Errorf("config = %+v", cod.Config)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unexpected db queries: %v", err)
	}
}

func TestListWorkspaceTools(t *testing.T) {
	t.Parallel()

	mock := newStoreMock(t)
	store := NewStore(mock)

	expectQuery(mock, workspaceToolsQuery).WithArgs(testWsID, testUserID).
		WillReturnRows(pgxmock.NewRows(toolCols).
			AddRow("send_email", "Send an email", `{"type":"object","required":["to"]}`, 120).
			AddRow("lookup_order", nil, `{}`, 30))

	got, err := store.ListWorkspaceTools(context.Background(), testWsID, testUserID)
	if err != nil {
		t.Fatalf("ListWorkspaceTools() error = %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("ListWorkspaceTools() = %d tools, want 2", len(got))
	}
	if got[0].Name != "send_email" || got[0].Description != "Send an email" {
		t.Errorf("tool[0] = %+v", got[0])
	}
	if string(got[0].Parameters) != `{"type":"object","required":["to"]}` {
		t.Errorf("tool[0].Parameters = %s", got[0].Parameters)
	}
	if got[0].Timeout != 120*time.Second {
		t.Errorf("tool[0].Timeout = %v, want 120s", got[0].Timeout)
	}
	if got[1].Name != "lookup_order" || got[1].Description != "" || got[1].Timeout != 30*time.Second {
		t.Errorf("tool[1] = %+v", got[1])
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unexpected db queries: %v", err)
	}
}

func TestListWorkspaceToolsNoRows(t *testing.T) {
	t.Parallel()

	mock := newStoreMock(t)
	store := NewStore(mock)
	expectQuery(mock, workspaceToolsQuery).WithArgs(testWsID, testUserID).
		WillReturnRows(pgxmock.NewRows(toolCols))

	got, err := store.ListWorkspaceTools(context.Background(), testWsID, testUserID)
	if err != nil {
		t.Fatalf("ListWorkspaceTools() error = %v", err)
	}
	if len(got) != 0 {
		t.Errorf("ListWorkspaceTools() = %+v, want empty", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unexpected db queries: %v", err)
	}
}

func TestModelDefaults(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		rows [][2]string
		want map[string]string
	}{
		{"both roles", [][2]string{{RoleOrchestrator, "orb-default"}, {RoleSubagent, "sub-default"}},
			map[string]string{RoleOrchestrator: "orb-default", RoleSubagent: "sub-default"}},
		{"no rows", nil, map[string]string{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			mock := newStoreMock(t)
			store := NewStore(mock)
			rows := pgxmock.NewRows(defaultsCols)
			for _, r := range tt.rows {
				rows = rows.AddRow(r[0], r[1])
			}
			expectQuery(mock, defaultsQuery).WillReturnRows(rows)

			got, err := store.ModelDefaults(context.Background())
			if err != nil {
				t.Fatalf("ModelDefaults() error = %v", err)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("ModelDefaults() = %v, want %v", got, tt.want)
			}
			for role, model := range tt.want {
				if got[role] != model {
					t.Errorf("ModelDefaults()[%q] = %q, want %q", role, got[role], model)
				}
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Errorf("unexpected db queries: %v", err)
			}
		})
	}
}
