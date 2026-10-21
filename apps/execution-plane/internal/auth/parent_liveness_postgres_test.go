package auth_test

import (
	"context"
	"os"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestPGCheckChatParentsCoversParentCuts(t *testing.T) {
	adminDSN := os.Getenv("TEST_DATABASE_URL")
	if adminDSN == "" {
		t.Skip("TEST_DATABASE_URL required for PostgreSQL parent liveness integration")
	}
	ctx := context.Background()
	adminPool, err := pgxpool.New(ctx, adminDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(adminPool.Close)

	observerDSN := os.Getenv("TEST_DATABASE_RUNTIME_URL")
	if observerDSN == "" {
		observerDSN = adminDSN
	}
	observerPool, err := pgxpool.New(ctx, observerDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(observerPool.Close)

	type fixture struct {
		name     string
		target   auth.ChatTarget
		parentID string
	}
	fixtures := make([]fixture, 0, 5)
	for _, parent := range []string{"chat", "workspace", "project", "company", "live"} {
		companyID := usage.ID("com_")
		projectID := usage.ID("prj_")
		workspaceID := usage.ID("wsp_")
		chatID := usage.ID("cht_")
		agentID := usage.ID("agt_")
		teamID := usage.ID("team_")
		if _, err = adminPool.Exec(ctx, `INSERT INTO companies(id,name,created_at,updated_at)VALUES($1,$2,clock_timestamp(),clock_timestamp())`, companyID, "parent-liveness-"+parent); err != nil {
			t.Fatal(err)
		}
		if _, err = adminPool.Exec(ctx, `INSERT INTO projects(id,company_id,name,created_at,updated_at)VALUES($1,$2,$3,clock_timestamp(),clock_timestamp())`, projectID, companyID, "parent-liveness-"+parent); err != nil {
			t.Fatal(err)
		}
		if _, err = adminPool.Exec(ctx, `INSERT INTO workspaces(id,project_id,name)VALUES($1,$2,$3)`, workspaceID, projectID, "parent-liveness-"+parent); err != nil {
			t.Fatal(err)
		}
		if _, err = adminPool.Exec(ctx, `INSERT INTO agent_definitions(id,project_id,name,system_prompt,mode,created_at,updated_at)VALUES($1,$2,$3,'fixture','orchestrator',clock_timestamp(),clock_timestamp())`, agentID, projectID, "parent-liveness-"+parent); err != nil {
			t.Fatal(err)
		}
		if _, err = adminPool.Exec(ctx, `INSERT INTO teams(id,project_id,name,orchestrator_id,created_at,updated_at)VALUES($1,$2,$3,$4,clock_timestamp(),clock_timestamp())`, teamID, projectID, "parent-liveness-"+parent, agentID); err != nil {
			t.Fatal(err)
		}
		if _, err = adminPool.Exec(ctx, `INSERT INTO chats(id,workspace_id,project_id,team_id,created_at,updated_at)VALUES($1,$2,$3,$4,clock_timestamp(),clock_timestamp())`, chatID, workspaceID, projectID, teamID); err != nil {
			t.Fatal(err)
		}
		fixture := fixture{name: parent, target: auth.ChatTarget{ChatID: chatID, ProjectID: projectID, WorkspaceID: workspaceID}}
		switch parent {
		case "chat":
			fixture.parentID = chatID
		case "workspace":
			fixture.parentID = workspaceID
		case "project":
			fixture.parentID = projectID
		case "company":
			fixture.parentID = companyID
		}
		fixtures = append(fixtures, fixture)
	}

	for _, fixture := range fixtures[:4] {
		table := map[string]string{"chat": "chats", "workspace": "workspaces", "project": "projects", "company": "companies"}[fixture.name]
		if _, err = adminPool.Exec(ctx, `UPDATE `+table+` SET deleted_at=clock_timestamp() WHERE id=$1`, fixture.parentID); err != nil {
			t.Fatal(err)
		}
	}

	targets := make([]auth.ChatTarget, len(fixtures))
	for index := range fixtures {
		targets[index] = fixtures[index].target
	}
	statuses, err := auth.NewDBWithPool(observerPool).CheckChatParents(ctx, targets)
	if err != nil {
		t.Fatal(err)
	}
	for _, fixture := range fixtures {
		want := fixture.name == "live"
		if statuses[fixture.target.ChatID] != want {
			t.Errorf("parent liveness for %s = %v, want %v", fixture.name, statuses[fixture.target.ChatID], want)
		}
	}
}
