package orchestrator

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestProjectSkillsPostgresRuntimeRoleIsReadOnly(t *testing.T) {
	if os.Getenv("ENVAI_PGBOUNCER_TEST") != "1" {
		t.Skip("ENVAI_PGBOUNCER_TEST not set")
	}
	ownerDSN := os.Getenv("TEST_DATABASE_URL")
	if ownerDSN == "" {
		t.Fatal("TEST_DATABASE_URL required for project skills PostgreSQL integration")
	}
	runtimePool := pgbTestPool(t)
	fixture := pgbFixture(t)
	projectID := fixture.projectID

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	owner, err := pgxpool.New(ctx, ownerDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close()
	fixtureID := "psk_" + newULID()
	probeID := "psk_" + newULID()
	name := "pg-runtime-" + strings.ToLower(newULID())
	if _, err := owner.Exec(ctx, `INSERT INTO project_skills(id,project_id,created_by_user_id,name,description,content,created_at,updated_at) VALUES($1,$2,NULL,$3,NULL,$4,clock_timestamp(),clock_timestamp())`, fixtureID, projectID, name, "project skill integration fixture"); err != nil {
		t.Fatalf("owner fixture INSERT: %v", err)
	}
	defer func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		if _, cleanupErr := owner.Exec(cleanupCtx, `DELETE FROM project_skills WHERE id=ANY($1::text[])`, []string{fixtureID, probeID}); cleanupErr != nil {
			t.Errorf("owner fixture cleanup DELETE: %v", cleanupErr)
		}
	}()

	var canSelect, canInsert, canUpdate, canDelete bool
	if err := runtimePool.QueryRow(ctx, `SELECT has_table_privilege(current_user,'public.project_skills','SELECT'),has_table_privilege(current_user,'public.project_skills','INSERT'),has_table_privilege(current_user,'public.project_skills','UPDATE'),has_table_privilege(current_user,'public.project_skills','DELETE')`).Scan(&canSelect, &canInsert, &canUpdate, &canDelete); err != nil {
		t.Fatalf("runtime privilege probe: %v", err)
	}
	if !canSelect || canInsert || canUpdate || canDelete {
		t.Fatalf("project_skills privileges select/insert/update/delete = %t/%t/%t/%t, want true/false/false/false", canSelect, canInsert, canUpdate, canDelete)
	}

	skills, err := NewStore(runtimePool).ProjectSkills(ctx, projectID)
	if err != nil {
		t.Fatalf("runtime ProjectSkills() SELECT: %v", err)
	}
	found := false
	for _, skill := range skills {
		if skill.Name == name && string(skill.Content) == "project skill integration fixture" {
			found = true
		}
	}
	if !found {
		t.Fatalf("restricted runtime SELECT did not return fixture skill %q", name)
	}

	assertPrivilegeDenied := func(label, statement string, args ...any) {
		t.Helper()
		if _, err := runtimePool.Exec(ctx, statement, args...); err == nil {
			t.Errorf("runtime %s unexpectedly succeeded", label)
		} else {
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
				t.Errorf("runtime %s error = %v, want PostgreSQL insufficient_privilege", label, err)
			}
		}
	}
	assertPrivilegeDenied("INSERT", `INSERT INTO project_skills(id,project_id,created_by_user_id,name,description,content,created_at,updated_at) VALUES($1,$2,NULL,$3,NULL,'runtime insert',clock_timestamp(),clock_timestamp())`, probeID, projectID, "probe-"+newULID())
	assertPrivilegeDenied("UPDATE", `UPDATE project_skills SET content='runtime update' WHERE id=$1 AND project_id=$2`, fixtureID, projectID)
	assertPrivilegeDenied("DELETE", `DELETE FROM project_skills WHERE id=$1 AND project_id=$2`, fixtureID, projectID)

}
