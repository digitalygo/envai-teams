package wiki

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestPGRestrictedRuntimeRoleAppendsClassifications(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_RUNTIME_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_RUNTIME_URL required for restricted runtime role coverage")
	}
	owner, projectID, workspace := queueFixture(t)
	seedOperation(t, owner, projectID, workspace, "inbox", 1)
	seedSource(t, owner, projectID, workspace, "inbox")
	op := claimOperation(t, owner)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	files, err := owner.Snapshot(ctx, op, "inbox")
	if err != nil {
		t.Fatalf("owner snapshot: %v", err)
	}
	if len(files) != 1 {
		t.Fatalf("snapshot files = %d, want 1", len(files))
	}
	runtime, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("restricted runtime pool: %v", err)
	}
	t.Cleanup(runtime.Close)
	if err = runtime.Ping(ctx); err != nil {
		t.Fatalf("restricted runtime ping through pgbouncer: %v", err)
	}
	runtimeQueue := &Queue{DB: runtime, Lease: 90 * time.Second}
	results := []Classification{{FileID: files[0].ID, CategoryID: "cat", CatalogRevision: 2}}
	if err = runtimeQueue.SaveClassifications(ctx, op.Actor, results); err != nil {
		t.Fatalf("restricted runtime classification insert: %v", err)
	}
	if err = runtimeQueue.SaveClassifications(ctx, op.Actor, results); err != nil {
		t.Fatalf("restricted runtime classification retry insert: %v", err)
	}
	var attempts string
	if err = runtime.QueryRow(ctx, `SELECT string_agg(attempt::text,',' ORDER BY attempt) FROM wiki_classifications WHERE operation_id=$1`, op.Actor.OperationID).Scan(&attempts); err != nil {
		t.Fatalf("restricted runtime classification read: %v", err)
	}
	if attempts != "1,2" {
		t.Fatalf("classification attempts = %q, want 1,2", attempts)
	}
	for _, statement := range []struct {
		name string
		sql  string
	}{
		{"update", `UPDATE wiki_classifications SET status='withdrawn' WHERE operation_id=$1`},
		{"delete", `DELETE FROM wiki_classifications WHERE operation_id=$1`},
	} {
		t.Run(statement.name+" denied", func(t *testing.T) {
			_, execErr := runtime.Exec(ctx, statement.sql, op.Actor.OperationID)
			var pgErr *pgconn.PgError
			if !errors.As(execErr, &pgErr) || pgErr.Code != "42501" {
				t.Fatalf("%s error = %v, want SQLSTATE 42501", statement.name, execErr)
			}
		})
	}
}
