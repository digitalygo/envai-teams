package vfsguard

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	runtimeFixtureAgent = "agt_vfsguard_fixture"
	runtimeFixtureTeam  = "team_vfsguard_fixture"
	runtimeFixtureChat  = "cht_vfsguard_fixture"
	runtimeFixtureEvent = "che_vfsguard_probe"
)

func runtimeRoleEnv(t *testing.T) (*pgxpool.Pool, *pgxpool.Pool) {
	t.Helper()
	runtimeDSN := os.Getenv("TEST_DATABASE_RUNTIME_URL")
	if runtimeDSN == "" {
		t.Skip("TEST_DATABASE_RUNTIME_URL required")
	}
	owner := ownerFixturePool(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	runtime, err := pgxpool.NewWithConfig(ctx, pgxpoolConfig(runtimeDSN))
	if err != nil {
		t.Fatalf("pgxpool.NewWithConfig(runtime) error = %v", err)
	}
	t.Cleanup(runtime.Close)
	if err = runtime.Ping(ctx); err != nil {
		t.Fatalf("restricted role ping through pgbouncer: %v", err)
	}
	if err = seedRuntimeChatFixture(ctx, owner); err != nil {
		t.Fatalf("seed runtime chat fixture: %v", err)
	}
	return owner, runtime
}

func ownerFixturePool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	pool, err := pgxpool.NewWithConfig(ctx, pgxpoolConfig(dsn))
	if err != nil {
		t.Fatalf("pgxpool.NewWithConfig(owner) error = %v", err)
	}
	t.Cleanup(pool.Close)
	if err = pool.Ping(ctx); err != nil {
		t.Fatalf("owner fixture ping: %v", err)
	}
	if err = seedGuardFixtures(t, ctx, pool); err != nil {
		t.Fatalf("seed guard fixtures: %v", err)
	}
	return pool
}

func seedRuntimeChatFixture(ctx context.Context, owner *pgxpool.Pool) error {
	statements := []struct {
		name string
		sql  string
		args []any
	}{
		{"agent", `INSERT INTO agent_definitions(id,project_id,name,system_prompt,mode,created_at,updated_at)VALUES($1,$2,'vfsguard fixture','vfsguard fixture','orchestrator',clock_timestamp(),clock_timestamp()) ON CONFLICT (id, project_id) DO NOTHING`, []any{runtimeFixtureAgent, pgFixtureProject}},
		{"team", `INSERT INTO teams(id,project_id,name,orchestrator_id,created_at,updated_at)VALUES($1,$2,'vfsguard fixture',$3,clock_timestamp(),clock_timestamp()) ON CONFLICT (id, project_id) DO NOTHING`, []any{runtimeFixtureTeam, pgFixtureProject, runtimeFixtureAgent}},
		{"chat", `INSERT INTO chats(id,workspace_id,project_id,team_id,created_at,updated_at)VALUES($1,$2,$3,$4,clock_timestamp(),clock_timestamp()) ON CONFLICT (id, project_id) DO NOTHING`, []any{runtimeFixtureChat, pgFixtureWorkspace, pgFixtureProject, runtimeFixtureTeam}},
		{"chat revive", `UPDATE chats SET deleted_at=NULL WHERE id=$1 AND project_id=$2`, []any{runtimeFixtureChat, pgFixtureProject}},
		{"chat context", `INSERT INTO chat_contexts(project_id,workspace_id,chat_id,context,compact_at_seq,updated_at)VALUES($1,$2,$3,'{}'::jsonb,NULL,clock_timestamp()) ON CONFLICT (chat_id) DO NOTHING`, []any{pgFixtureProject, pgFixtureWorkspace, runtimeFixtureChat}},
		{"chat event reset", `DELETE FROM chat_events WHERE id=$1 AND chat_id=$2`, []any{runtimeFixtureEvent, runtimeFixtureChat}},
	}
	for _, statement := range statements {
		if _, err := owner.Exec(ctx, statement.sql, statement.args...); err != nil {
			return fmt.Errorf("%s: %w", statement.name, err)
		}
	}
	return nil
}

func TestRuntimeRoleUsesPgbouncerTransactionPool(t *testing.T) {
	adminDSN := os.Getenv("TEST_DATABASE_RUNTIME_ADMIN_URL")
	if adminDSN == "" {
		t.Skip("TEST_DATABASE_RUNTIME_ADMIN_URL required")
	}
	_, runtime := runtimeRoleEnv(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	adminConfig := pgxpoolConfig(adminDSN)
	adminConfig.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol
	admin, err := pgxpool.NewWithConfig(ctx, adminConfig)
	if err != nil {
		t.Fatalf("pgxpool.NewWithConfig(admin) error = %v", err)
	}
	t.Cleanup(admin.Close)
	rows, err := admin.Query(ctx, `SHOW CONFIG`)
	if err != nil {
		t.Fatalf("SHOW CONFIG on the pgbouncer admin console: %v", err)
	}
	defer rows.Close()
	var poolMode string
	var foundPoolMode bool
	for rows.Next() {
		var key string
		var value, def, changeable *string
		if err = rows.Scan(&key, &value, &def, &changeable); err != nil {
			rows.Close()
			t.Fatalf("scan SHOW CONFIG row: %v", err)
		}
		if key == "pool_mode" && value != nil {
			poolMode, foundPoolMode = *value, true
		}
	}
	if err = rows.Err(); err != nil {
		t.Fatalf("SHOW CONFIG rows: %v", err)
	}
	if !foundPoolMode {
		t.Fatal("pgbouncer SHOW CONFIG did not report pool_mode")
	}
	if poolMode != "transaction" {
		t.Fatalf("pool_mode = %q, want transaction", poolMode)
	}
	if _, err := runtime.Exec(ctx, `SELECT set_config('lock_timeout','1s',true)`); err != nil {
		t.Fatalf("transaction-local set_config through pgbouncer: %v", err)
	}
	if _, err := runtime.Exec(ctx, `SELECT pg_advisory_xact_lock_shared(hashtext($1),hashtext($2))`, ContentNamespace, pgFixtureWorkspace); err != nil {
		t.Fatalf("transaction-scoped shared advisory through pgbouncer: %v", err)
	}
	if err := runtime.QueryRow(ctx, `SELECT hashtext($1)`, ContentNamespace).Scan(new(int32)); err != nil {
		t.Fatalf("hashtext through pgbouncer: %v", err)
	}
}

func TestRuntimeRoleForbiddenStatementsDenied(t *testing.T) {
	owner, runtime := runtimeRoleEnv(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	denied := []struct {
		name string
		sql  string
		args []any
	}{
		{"update workspaces", `UPDATE workspaces SET name=name WHERE id=$1`, []any{pgFixtureWorkspace}},
		{"insert workspaces", `INSERT INTO workspaces(id,project_id,name)VALUES('wsp_denied',$1,'denied')`, []any{pgFixtureProject}},
		{"delete chats", `DELETE FROM chats WHERE id=$1`, []any{runtimeFixtureChat}},
		{"insert chats", `INSERT INTO chats(id,workspace_id,project_id,team_id)VALUES('cht_denied',$1,$2,$3)`, []any{pgFixtureWorkspace, pgFixtureProject, runtimeFixtureTeam}},
		{"delete workspaces", `DELETE FROM workspaces WHERE id=$1`, []any{pgFixtureWorkspace}},
		{"truncate chats", `TRUNCATE chats`, nil},
		{"create table", `CREATE TABLE vfsguard_denied (id int)`, nil},
		{"alter table", `ALTER TABLE workspaces ADD COLUMN vfsguard_denied int`, nil},
		{"drop table", `DROP TABLE IF EXISTS chat_contexts`, nil},
		{"select users", `SELECT id FROM users LIMIT 1`, nil},
		{"select password tokens", `SELECT token FROM password_reset_tokens LIMIT 1`, nil},
		{"select sessions", `SELECT id FROM sessions LIMIT 1`, nil},
		{"select company invitations", `SELECT token_hash FROM company_invitations LIMIT 1`, nil},
		{"insert companies", `INSERT INTO companies(id,name)VALUES('com_denied','denied')`, nil},
		{"update projects", `UPDATE projects SET name=name WHERE id=$1`, []any{pgFixtureProject}},
		{"insert api keys", `INSERT INTO api_keys(id,project_id,name)VALUES('key_denied',$1,'denied')`, []any{pgFixtureProject}},
		{"elevate own role", `ALTER ROLE scenario_gateway SUPERUSER`, nil},
	}
	for _, test := range denied {
		t.Run(test.name, func(t *testing.T) {
			_, err := runtime.Exec(ctx, test.sql, test.args...)
			if err == nil {
				t.Fatalf("the restricted runtime role executed %s", test.name)
			}
			if !isPrivilegeDenied(err) {
				t.Fatalf("%s failed with %v, want a privilege denial", test.name, err)
			}
		})
	}

	var tables int
	if err := owner.QueryRow(ctx, `SELECT count(*) FROM information_schema.tables WHERE table_name='vfsguard_denied'`).Scan(&tables); err != nil {
		t.Fatalf("count denied tables: %v", err)
	}
	if tables != 0 {
		t.Fatal("a denied statement left schema residue")
	}
}

func TestRuntimeRoleAllowedSurface(t *testing.T) {
	_, runtime := runtimeRoleEnv(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	if _, err := runtime.Exec(ctx, `UPDATE chats SET title=$2, updated_at=clock_timestamp() WHERE id=$1 AND project_id=$3`, runtimeFixtureChat, "vfsguard title", pgFixtureProject); err != nil {
		t.Fatalf("restricted role cannot update the chat title: %v", err)
	}
	if _, err := runtime.Exec(ctx, `INSERT INTO chat_events(id,project_id,api_key_id,actor_api_key_id,chat_id,workspace_id,seq,turn_id,type,ts,agent,data)VALUES($1,$2,$3,NULL,$4,$5,1,NULL,'guard.probe',clock_timestamp(),'{}'::jsonb,'{}'::jsonb)`, runtimeFixtureEvent, pgFixtureProject, pgFixtureAPIKey, runtimeFixtureChat, pgFixtureWorkspace); err != nil {
		t.Fatalf("restricted role cannot append chat events: %v", err)
	}
	if _, err := runtime.Exec(ctx, `INSERT INTO chat_contexts(project_id,workspace_id,chat_id,context,compact_at_seq,updated_at)VALUES($1,$2,$3,'{"guard":true}'::jsonb,NULL,clock_timestamp()) ON CONFLICT (chat_id) DO UPDATE SET context=EXCLUDED.context,updated_at=clock_timestamp() WHERE chat_contexts.project_id=EXCLUDED.project_id AND chat_contexts.workspace_id=EXCLUDED.workspace_id`, pgFixtureProject, pgFixtureWorkspace, runtimeFixtureChat); err != nil {
		t.Fatalf("restricted role cannot upsert the chat context: %v", err)
	}
	if _, err := runtime.Exec(ctx, `UPDATE wiki_operations SET updated_at=clock_timestamp() WHERE id=$1`, "wop_missing_guard_probe"); err != nil {
		t.Fatalf("restricted role cannot touch wiki_operations rows: %v", err)
	}
	var live string
	if err := runtime.QueryRow(ctx, `SELECT w.id FROM workspaces w JOIN projects p ON p.id=w.project_id JOIN companies co ON co.id=p.company_id WHERE w.id=$1 AND w.project_id=$2 AND w.deleted_at IS NULL AND p.deleted_at IS NULL AND co.deleted_at IS NULL`, pgFixtureWorkspace, pgFixtureProject).Scan(&live); err != nil {
		t.Fatalf("restricted role cannot run the guard recheck: %v", err)
	}
	if live != pgFixtureWorkspace {
		t.Fatalf("recheck returned %q", live)
	}
}

func TestGuardRunsUnderRestrictedRoleThroughPgbouncer(t *testing.T) {
	owner, runtime := runtimeRoleEnv(t)
	ctx := context.Background()

	guard := NewGuard(runtime, 2*time.Second)
	ran := 0
	if err := guard.Shared(ctx, pgFixtureProject, pgFixtureWorkspace, func(context.Context) error {
		ran++
		return nil
	}); err != nil {
		t.Fatalf("guard.Shared() under the restricted role: %v", err)
	}
	if ran != 1 {
		t.Fatalf("mutation ran %d times", ran)
	}

	if _, err := owner.Exec(ctx, softDeleteSQL, pgFixtureWorkspace, pgFixtureProject); err != nil {
		t.Fatalf("owner soft delete: %v", err)
	}
	ran = 0
	if err := guard.Shared(ctx, pgFixtureProject, pgFixtureWorkspace, func(context.Context) error {
		ran++
		return nil
	}); !errors.Is(err, ErrWorkspaceUnavailable) {
		t.Fatalf("guard.Shared() after cleanup error = %v, want ErrWorkspaceUnavailable", err)
	}
	if ran != 0 {
		t.Fatal("the mutation ran after the workspace was deleted")
	}
}

func isPrivilegeDenied(err error) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code == "42501" || pgErr.Code == "42502" || strings.Contains(pgErr.Message, "permission denied") || strings.Contains(pgErr.Message, "must be owner")
	}
	return strings.Contains(err.Error(), "permission denied") || strings.Contains(err.Error(), "must be owner")
}
