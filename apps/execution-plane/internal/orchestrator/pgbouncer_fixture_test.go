package orchestrator

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	pgbFixtureCompany        = "com_pgbouncer_fixture"
	pgbFixtureProject        = "prj_pgbouncer_fixture"
	pgbFixtureOtherProject   = "prj_pgbouncer_foreign"
	pgbFixtureWorkspace      = "wsp_pgbouncer_fixture"
	pgbFixtureChat           = "cht_pgbouncer_fixture"
	pgbFixtureTeam           = "team_pgbouncer_fixture"
	pgbFixtureOrchestrator   = "agt_pgb_orchestrator"
	pgbFixtureMember         = "agt_pgb_researcher"
	pgbFixtureOrchestratorNm = "orchestrator"
	pgbFixtureMemberNm       = "researcher"
	pgbFixtureKey            = "key_pgbouncer_fixture"
	pgbFixtureModel          = "anthropic/claude-sonnet-4-5"
	pgbFixtureModelOther     = "fixture/pgbouncer-default-model"
	pgbFixtureToken          = "pgbouncer-fixture-token"
)

type pgbFixtureEnvironmentVariable struct {
	name  string
	value string
}

func pgbFixtureEnvironmentVariables() []pgbFixtureEnvironmentVariable {
	return []pgbFixtureEnvironmentVariable{
		{"ENVAI_TEST_PROJECT_ID", pgbFixtureProject},
		{"ENVAI_TEST_OTHER_PROJECT_ID", pgbFixtureOtherProject},
		{"ENVAI_TEST_WORKSPACE_ID", pgbFixtureWorkspace},
		{"ENVAI_TEST_CHAT_ID", pgbFixtureChat},
		{"ENVAI_TEST_TEAM_ID", pgbFixtureTeam},
		{"ENVAI_TEST_ORCHESTRATOR_NAME", pgbFixtureOrchestratorNm},
		{"ENVAI_TEST_MEMBER_NAME", pgbFixtureMemberNm},
		{"ENVAI_TEST_KEY_ID", pgbFixtureKey},
		{"ENVAI_TEST_KEY_TOKEN_HASH", pgbFixtureTokenHash()},
	}
}

func setPgbFixtureEnvironment(setenv func(string, string) error) error {
	for _, variable := range pgbFixtureEnvironmentVariables() {
		if err := setenv(variable.name, variable.value); err != nil {
			return fmt.Errorf("set %s: %w", variable.name, err)
		}
	}
	return nil
}

func TestPgbFixtureEnvironment(t *testing.T) {
	variables := pgbFixtureEnvironmentVariables()
	for _, variable := range variables {
		t.Setenv(variable.name, "")
	}
	if err := setPgbFixtureEnvironment(os.Setenv); err != nil {
		t.Fatalf("setPgbFixtureEnvironment() error = %v", err)
	}
	for _, variable := range variables {
		if got := os.Getenv(variable.name); got != variable.value {
			t.Errorf("%s was not set to the fixture value", variable.name)
		}
	}
}

func TestPgbFixtureEnvironmentStopsAtFirstError(t *testing.T) {
	failure := errors.New("injected setenv failure")
	variables := pgbFixtureEnvironmentVariables()
	for _, variable := range variables {
		t.Setenv(variable.name, "")
	}
	calls := 0
	err := setPgbFixtureEnvironment(func(name, value string) error {
		calls++
		if calls == 3 {
			return failure
		}
		return os.Setenv(name, value)
	})
	if !errors.Is(err, failure) {
		t.Fatalf("setPgbFixtureEnvironment() error = %v, want wrapped %v", err, failure)
	}
	if calls != 3 {
		t.Fatalf("setenv calls = %d, want 3", calls)
	}
	if !strings.Contains(err.Error(), variables[2].name) {
		t.Fatalf("error %v does not name %s", err, variables[2].name)
	}
	for _, variable := range variables[2:] {
		if got := os.Getenv(variable.name); got != "" {
			t.Fatalf("%s changed after failure", variable.name)
		}
	}
}

func TestMain(m *testing.M) {
	if os.Getenv("ENVAI_PGBOUNCER_TEST") != "1" {
		os.Exit(m.Run())
	}
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		fmt.Fprintln(os.Stderr, "pgbouncer fixtures require TEST_DATABASE_URL")
		os.Exit(1)
	}
	if err := seedPgbouncerFixtures(dsn); err != nil {
		fmt.Fprintf(os.Stderr, "pgbouncer fixtures: %v\n", err)
		os.Exit(1)
	}
	os.Exit(m.Run())
}

func seedPgbouncerFixtures(dsn string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := pgxpool.NewWithConfig(ctx, pgbFixturePoolConfig(dsn))
	if err != nil {
		return err
	}
	defer pool.Close()
	if err = pool.Ping(ctx); err != nil {
		return err
	}

	statements := []struct {
		name string
		sql  string
		args []any
	}{
		{"company", `INSERT INTO companies(id,name,created_at,updated_at)VALUES($1,'pgbouncer fixture',clock_timestamp(),clock_timestamp()) ON CONFLICT (id) DO NOTHING`, []any{pgbFixtureCompany}},
		{"project", `INSERT INTO projects(id,company_id,name,created_at,updated_at)VALUES($1,$2,'pgbouncer fixture',clock_timestamp(),clock_timestamp()) ON CONFLICT (id, company_id) DO NOTHING`, []any{pgbFixtureProject, pgbFixtureCompany}},
		{"foreign project", `INSERT INTO projects(id,company_id,name,created_at,updated_at)VALUES($1,$2,'pgbouncer foreign',clock_timestamp(),clock_timestamp()) ON CONFLICT (id, company_id) DO NOTHING`, []any{pgbFixtureOtherProject, pgbFixtureCompany}},
		{"api key", `INSERT INTO api_keys(id,project_id,name,token_hash,kid,created_at,updated_at)VALUES($1,$2,'pgbouncer fixture',$3,$4,clock_timestamp(),clock_timestamp()) ON CONFLICT (id) DO NOTHING`, []any{pgbFixtureKey, pgbFixtureProject, pgbFixtureTokenHash(), "sig_pgbouncer_fixture"}},
		{"workspace", `INSERT INTO workspaces(id,project_id,name,created_at,updated_at)VALUES($1,$2,'pgbouncer fixture',clock_timestamp(),clock_timestamp()) ON CONFLICT (id, project_id) DO NOTHING`, []any{pgbFixtureWorkspace, pgbFixtureProject}},
		{"orchestrator", `INSERT INTO agent_definitions(id,project_id,name,system_prompt,mode,can_write_knowledge,created_at,updated_at)VALUES($1,$2,$3,'fixture orchestrator prompt','orchestrator',true,clock_timestamp(),clock_timestamp()) ON CONFLICT (id, project_id) DO NOTHING`, []any{pgbFixtureOrchestrator, pgbFixtureProject, pgbFixtureOrchestratorNm}},
		{"member", `INSERT INTO agent_definitions(id,project_id,name,system_prompt,mode,created_at,updated_at)VALUES($1,$2,$3,'fixture researcher prompt','subagent',clock_timestamp(),clock_timestamp()) ON CONFLICT (id, project_id) DO NOTHING`, []any{pgbFixtureMember, pgbFixtureProject, pgbFixtureMemberNm}},
		{"team", `INSERT INTO teams(id,project_id,name,orchestrator_id,created_at,updated_at)VALUES($1,$2,'pgbouncer fixture',$3,clock_timestamp(),clock_timestamp()) ON CONFLICT (id, project_id) DO NOTHING`, []any{pgbFixtureTeam, pgbFixtureProject, pgbFixtureOrchestrator}},
		{"team agent", `INSERT INTO team_agents(team_id,project_id,agent_definition_id,position,role,created_at,updated_at)VALUES($1,$2,$3,0,'leaf',clock_timestamp(),clock_timestamp()) ON CONFLICT (team_id, agent_definition_id) DO NOTHING`, []any{pgbFixtureTeam, pgbFixtureProject, pgbFixtureMember}},
		{"chat", `INSERT INTO chats(id,workspace_id,project_id,team_id,compaction_threshold,created_at,updated_at)VALUES($1,$2,$3,$4,0.95,clock_timestamp(),clock_timestamp()) ON CONFLICT (id, project_id) DO UPDATE SET compaction_threshold=EXCLUDED.compaction_threshold`, []any{pgbFixtureChat, pgbFixtureWorkspace, pgbFixtureProject, pgbFixtureTeam}},
		{"available model", `INSERT INTO models(id,provider,display_name,released_at,upstream_available,context_length,created_at,updated_at)VALUES($1,'fixture','PgBouncer fixture model',clock_timestamp(),true,128000,clock_timestamp(),clock_timestamp()) ON CONFLICT (id) DO UPDATE SET upstream_available=true,context_length=EXCLUDED.context_length,updated_at=clock_timestamp()`, []any{pgbFixtureModel}},
		{"default model", `INSERT INTO models(id,provider,display_name,released_at,upstream_available,context_length,created_at,updated_at)VALUES($1,'fixture','PgBouncer fixture default',clock_timestamp(),true,128000,clock_timestamp(),clock_timestamp()) ON CONFLICT (id) DO UPDATE SET upstream_available=true,context_length=EXCLUDED.context_length,updated_at=clock_timestamp()`, []any{pgbFixtureModelOther}},
		{"orchestrator default", `INSERT INTO models_defaults(role,model_id,created_at,updated_at)VALUES($1,$2,clock_timestamp(),clock_timestamp()) ON CONFLICT (role) DO UPDATE SET model_id=EXCLUDED.model_id,updated_at=clock_timestamp()`, []any{RoleOrchestrator, pgbFixtureModelOther}},
		{"subagent default", `INSERT INTO models_defaults(role,model_id,created_at,updated_at)VALUES($1,$2,clock_timestamp(),clock_timestamp()) ON CONFLICT (role) DO UPDATE SET model_id=EXCLUDED.model_id,updated_at=clock_timestamp()`, []any{RoleSubagent, pgbFixtureModelOther}},
	}
	for _, statement := range statements {
		if _, err := pool.Exec(ctx, statement.sql, statement.args...); err != nil {
			return fmt.Errorf("%s: %w", statement.name, err)
		}
	}

	return setPgbFixtureEnvironment(os.Setenv)
}

func pgbFixtureTokenHash() string {
	digest := sha256.Sum256([]byte(pgbFixtureToken))
	return hex.EncodeToString(digest[:])
}

func pgbFixturePoolConfig(dsn string) *pgxpool.Config {
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		panic(err)
	}
	config.ConnConfig.RuntimeParams["timezone"] = "UTC"
	return config
}
