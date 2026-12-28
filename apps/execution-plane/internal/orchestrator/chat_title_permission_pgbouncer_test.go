package orchestrator

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestPgbouncerChatTitlePermissionRuntime(t *testing.T) {
	pool := pgbTestPool(t)
	fx := pgbFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Fatal("TEST_DATABASE_URL required for disposable fixture")
	}
	owner, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(owner.Close)
	store := NewStore(pool)
	team, err := store.ResolveTeam(ctx, fx.projectID, fx.workspaceID, fx.chatID)
	if err != nil {
		t.Fatal(err)
	}
	var originalPermissions []byte
	var originalTitle *string
	if err := owner.QueryRow(ctx, `SELECT permissions FROM agent_definitions WHERE id=$1 AND project_id=$2`, team.Orchestrator.ID, fx.projectID).Scan(&originalPermissions); err != nil {
		t.Fatal(err)
	}
	if err := owner.QueryRow(ctx, `SELECT title FROM chats WHERE id=$1 AND workspace_id=$2 AND project_id=$3`, fx.chatID, fx.workspaceID, fx.projectID).Scan(&originalTitle); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		if _, err := owner.Exec(cleanupCtx, `UPDATE agent_definitions SET permissions=$1::jsonb WHERE id=$2 AND project_id=$3`, originalPermissions, team.Orchestrator.ID, fx.projectID); err != nil {
			t.Errorf("restore fixture permissions: %v", err)
		}
		if _, err := owner.Exec(cleanupCtx, `UPDATE chats SET title=$1 WHERE id=$2 AND workspace_id=$3 AND project_id=$4`, originalTitle, fx.chatID, fx.workspaceID, fx.projectID); err != nil {
			t.Errorf("restore fixture title: %v", err)
		}
	})
	for _, tc := range []struct {
		permissions string
		enabled     bool
	}{
		{`{}`, true},
		{`{"set_chat_title":true}`, true},
		{`{"set_chat_title":false}`, false},
	} {
		if _, err := owner.Exec(ctx, `UPDATE agent_definitions SET permissions=$1::jsonb WHERE id=$2 AND project_id=$3`, tc.permissions, team.Orchestrator.ID, fx.projectID); err != nil {
			t.Fatal(err)
		}
		resolved, err := store.ResolveTeam(ctx, fx.projectID, fx.workspaceID, fx.chatID)
		if err != nil || chatTitleEnabled(resolved.Orchestrator) != tc.enabled {
			t.Fatalf("stored %s resolves enabled=%v err=%v", tc.permissions, chatTitleEnabled(resolved.Orchestrator), err)
		}
	}
	if _, err := owner.Exec(ctx, `UPDATE chats SET title=$1 WHERE id=$2 AND workspace_id=$3 AND project_id=$4`, "pi-session-fixture", fx.chatID, fx.workspaceID, fx.projectID); err != nil {
		t.Fatal(err)
	}
	provider := newFakeProvider([]providerHandler{
		respondUsage("", 10, 5, setTitleCall("call_title", "Forbidden rename")),
		respondUsage("answer", 10, 5),
	}, nil)
	rt := NewRuntime(store, provider, subagent.Config{SubagentDepth: 1})
	rt.SetChatTitleStore(store)
	buf := &EventBuffer{}
	completion, err := rt.ExecuteTurn(ctx, CompletionRequest{
		ProjectID: fx.projectID, APIKeyID: fx.keyID, WorkspaceID: fx.workspaceID, ChatID: fx.chatID,
		Messages: []Message{{Role: "user", Content: "Rename"}},
	}, buf)
	if err != nil || completion.Status != StatusSucceeded {
		t.Fatalf("real-store runtime=%+v err=%v", completion, err)
	}
	stored, err := store.GetChatTitle(ctx, fx.projectID, fx.workspaceID, fx.chatID)
	if err != nil || stored != "pi-session-fixture" || len(provider.TitleCalls()) != 0 || len(eventsOfType(buf.Events(), EventChatTitleUpdated)) != 0 {
		t.Fatalf("disabled title changed in restricted DB path: %q err=%v", stored, err)
	}
	calls := provider.ParentCalls()
	if len(calls) != 2 || slices.Contains(toolNames(calls[0].tools), setChatTitleToolName) {
		t.Fatal("disabled title was exposed to provider")
	}
	results := toolMessages(calls[1])
	if len(results) != 1 || !strings.Contains(results[0].Content, "permission_denied") {
		t.Fatalf("wrong tool result %+v", results)
	}
}
