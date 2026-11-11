package vfsguard

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	pgFixtureCompany    = "com_vfsguard_fixture"
	pgFixtureProject    = "prj_vfsguard_fixture"
	pgFixtureWorkspace  = "wsp_vfsguard_fixture"
	pgFixtureAPIKey     = "key_vfsguard_fixture"
	pgFixtureSigningKey = "sig_vfsguard_fixture"
	exclusiveLockSQL    = `SELECT pg_advisory_xact_lock(hashtext($1),hashtext($2))`
	softDeleteSQL       = `UPDATE workspaces SET deleted_at=clock_timestamp() WHERE id=$1 AND project_id=$2`
)

func pgGuardEnv(t *testing.T) (*pgxpool.Pool, *Guard) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	pool, err := pgxpool.NewWithConfig(ctx, pgxpoolConfig(dsn))
	if err != nil {
		t.Fatalf("pgxpool.NewWithConfig() error = %v", err)
	}
	t.Cleanup(pool.Close)
	if err = pool.Ping(ctx); err != nil {
		t.Fatalf("database ping: %v", err)
	}
	if err = seedGuardFixtures(t, ctx, pool); err != nil {
		t.Fatalf("seed guard fixtures: %v", err)
	}
	return pool, NewGuard(pool, 2*time.Second)
}

func pgxpoolConfig(dsn string) *pgxpool.Config {
	config, _ := pgxpool.ParseConfig(dsn)
	config.ConnConfig.RuntimeParams["timezone"] = "UTC"
	config.MaxConns = 8
	return config
}

func seedGuardFixtures(t *testing.T, ctx context.Context, pool *pgxpool.Pool) error {
	t.Helper()
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		statements := []struct {
			name string
			sql  string
			args []any
		}{
			{"chat event", `DELETE FROM chat_events WHERE id=$1 AND chat_id=$2`, []any{runtimeFixtureEvent, runtimeFixtureChat}},
			{"chat context", `DELETE FROM chat_contexts WHERE chat_id=$1 AND project_id=$2`, []any{runtimeFixtureChat, pgFixtureProject}},
			{"chat", `DELETE FROM chats WHERE id=$1 AND project_id=$2`, []any{runtimeFixtureChat, pgFixtureProject}},
			{"team", `DELETE FROM teams WHERE id=$1 AND project_id=$2`, []any{runtimeFixtureTeam, pgFixtureProject}},
			{"agent", `DELETE FROM agent_definitions WHERE id=$1 AND project_id=$2`, []any{runtimeFixtureAgent, pgFixtureProject}},
			{"workspace", `DELETE FROM workspaces WHERE id=$1 AND project_id=$2`, []any{pgFixtureWorkspace, pgFixtureProject}},
			{"api key", `DELETE FROM api_keys WHERE id=$1 AND project_id=$2`, []any{pgFixtureAPIKey, pgFixtureProject}},
			{"signing key", `DELETE FROM signing_keys WHERE id=$1 AND NOT EXISTS (SELECT 1 FROM api_keys WHERE kid=$1)`, []any{pgFixtureSigningKey}},
			{"project", `DELETE FROM projects WHERE id=$1 AND company_id=$2 AND name='vfsguard fixture'`, []any{pgFixtureProject, pgFixtureCompany}},
			{"company", `DELETE FROM companies WHERE id=$1 AND name='vfsguard fixture' AND NOT EXISTS (SELECT 1 FROM projects WHERE company_id=$1)`, []any{pgFixtureCompany}},
		}
		for _, statement := range statements {
			if _, err := pool.Exec(cleanupCtx, statement.sql, statement.args...); err != nil {
				t.Errorf("cleanup %s fixture: %v", statement.name, err)
			}
		}
	})

	const seed = `INSERT INTO companies(id,name,created_at,updated_at)VALUES($1,'vfsguard fixture',clock_timestamp(),clock_timestamp()) ON CONFLICT (id) DO NOTHING`
	if _, err := pool.Exec(ctx, seed, pgFixtureCompany); err != nil {
		return fmt.Errorf("companies: %w", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE companies SET deleted_at=NULL WHERE id=$1`, pgFixtureCompany); err != nil {
		return fmt.Errorf("companies revive fixture: %w", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO projects(id,company_id,name,created_at,updated_at)VALUES($1,$2,'vfsguard fixture',clock_timestamp(),clock_timestamp()) ON CONFLICT (id, company_id) DO NOTHING`, pgFixtureProject, pgFixtureCompany); err != nil {
		return fmt.Errorf("projects: %w", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE projects SET deleted_at=NULL WHERE id=$1 AND company_id=$2`, pgFixtureProject, pgFixtureCompany); err != nil {
		return fmt.Errorf("projects revive fixture: %w", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO workspaces(id,project_id,name,created_at,updated_at)VALUES($1,$2,'vfsguard fixture',clock_timestamp(),clock_timestamp()) ON CONFLICT (id, project_id) DO NOTHING`, pgFixtureWorkspace, pgFixtureProject); err != nil {
		return fmt.Errorf("workspaces: %w", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE workspaces SET deleted_at=NULL WHERE id=$1 AND project_id=$2`, pgFixtureWorkspace, pgFixtureProject); err != nil {
		return fmt.Errorf("workspaces revive fixture: %w", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO signing_keys(id,algorithm,public_key,private_key,is_active,activated_at,created_at,updated_at)VALUES($1,'EdDSA','vfsguard fixture public key','vfsguard fixture private key',false,NULL,clock_timestamp(),clock_timestamp()) ON CONFLICT (id) DO NOTHING`, pgFixtureSigningKey); err != nil {
		return fmt.Errorf("signing keys: %w", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO api_keys(id,project_id,created_by_user_id,name,scopes,token_hash,kid,expires_at,revoked_at,created_at,updated_at)VALUES($1,$2,NULL,'vfsguard fixture','[]'::jsonb,repeat('0',64),$3,NULL,NULL,clock_timestamp(),clock_timestamp()) ON CONFLICT (id) DO UPDATE SET created_by_user_id=NULL,name=EXCLUDED.name,scopes=EXCLUDED.scopes,token_hash=EXCLUDED.token_hash,kid=EXCLUDED.kid,expires_at=NULL,revoked_at=NULL WHERE api_keys.project_id=EXCLUDED.project_id`, pgFixtureAPIKey, pgFixtureProject, pgFixtureSigningKey); err != nil {
		return fmt.Errorf("api keys: %w", err)
	}
	return nil
}

func exclusiveOwner(t *testing.T, pool *pgxpool.Pool) (pgx.Tx, context.CancelFunc) {
	t.Helper()
	conn, err := pool.Acquire(context.Background())
	if err != nil {
		t.Fatalf("acquire cut connection: %v", err)
	}
	t.Cleanup(conn.Release)
	tx, err := conn.Begin(context.Background())
	if err != nil {
		t.Fatalf("begin cut transaction: %v", err)
	}
	cleanup := func() { _ = tx.Rollback(context.Background()) }
	t.Cleanup(cleanup)
	return tx, cleanup
}

func tryExclusive(tx pgx.Tx, lockWait time.Duration) error {
	if _, err := tx.Exec(context.Background(), `SELECT set_config('lock_timeout',$1,true)`, lockWait.String()); err != nil {
		return err
	}
	_, err := tx.Exec(context.Background(), exclusiveLockSQL, ContentNamespace, pgFixtureWorkspace)
	return err
}

func TestGuardWriterBlocksCleanupUntilMutationCompletes(t *testing.T) {
	pool, guard := pgGuardEnv(t)
	ctx := context.Background()

	mutationStarted := make(chan struct{})
	mutationRelease := make(chan struct{})
	var releaseOnce sync.Once
	writerDone := make(chan error, 1)
	go func() {
		writerDone <- guard.Shared(ctx, pgFixtureProject, pgFixtureWorkspace, func(ctx context.Context) error {
			close(mutationStarted)
			<-mutationRelease
			return nil
		})
	}()
	defer releaseOnce.Do(func() { close(mutationRelease) })
	select {
	case <-mutationStarted:
	case <-time.After(10 * time.Second):
		t.Fatal("writer mutation never started")
	}

	cut, cleanupCut := exclusiveOwner(t, pool)
	defer cleanupCut()
	if err := tryExclusive(cut, 500*time.Millisecond); err == nil {
		t.Fatal("cleanup acquired the exclusive lock while the writer mutation was in flight")
	}
	select {
	case err := <-writerDone:
		t.Fatalf("writer finished before release: %v", err)
	default:
	}
	releaseOnce.Do(func() { close(mutationRelease) })
	select {
	case err := <-writerDone:
		if err != nil {
			t.Fatalf("writer mutation error: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("writer mutation never finished after release")
	}

	cut2, cleanupCut2 := exclusiveOwner(t, pool)
	defer cleanupCut2()
	if err := tryExclusive(cut2, 2*time.Second); err != nil {
		t.Fatalf("cleanup could not take the exclusive lock after the writer finished: %v", err)
	}
	if _, err := cut2.Exec(ctx, softDeleteSQL, pgFixtureWorkspace, pgFixtureProject); err != nil {
		t.Fatalf("cut soft delete: %v", err)
	}
	if err := cut2.Commit(ctx); err != nil {
		t.Fatalf("cut commit: %v", err)
	}
	cleanupCut2()

	lateRan := false
	err := guard.Shared(ctx, pgFixtureProject, pgFixtureWorkspace, func(context.Context) error {
		lateRan = true
		return nil
	})
	if !errors.Is(err, ErrWorkspaceUnavailable) {
		t.Fatalf("late write error = %v, want ErrWorkspaceUnavailable after cleanup", err)
	}
	if lateRan {
		t.Fatal("late write ran after cleanup")
	}
}

func TestGuardLateWriterBoundedWaitDuringCleanup(t *testing.T) {
	pool, guard := pgGuardEnv(t)
	ctx := context.Background()

	cut, cleanupCut := exclusiveOwner(t, pool)
	defer cleanupCut()
	if err := tryExclusive(cut, 2*time.Second); err != nil {
		t.Fatalf("cut could not take the exclusive lock: %v", err)
	}

	start := time.Now()
	ran := false
	err := guard.Shared(ctx, pgFixtureProject, pgFixtureWorkspace, func(context.Context) error {
		ran = true
		return nil
	})
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("late write succeeded while the cut held the exclusive lock")
	}
	if ran {
		t.Fatal("late write mutation ran during the cut")
	}
	if elapsed < 1500*time.Millisecond {
		t.Errorf("late writer waited %v, want at least the exclusive hold window", elapsed)
	}
	if elapsed > 8*time.Second {
		t.Errorf("late writer waited %v, want a bounded wait near the configured LockWait", elapsed)
	}

	if _, err = cut.Exec(ctx, softDeleteSQL, pgFixtureWorkspace, pgFixtureProject); err != nil {
		t.Fatalf("cut soft delete: %v", err)
	}
	if err = cut.Commit(ctx); err != nil {
		t.Fatalf("cut commit: %v", err)
	}
	cleanupCut()

	err = guard.Shared(ctx, pgFixtureProject, pgFixtureWorkspace, func(context.Context) error {
		ran = true
		return nil
	})
	if !errors.Is(err, ErrWorkspaceUnavailable) {
		t.Fatalf("post-cleanup write error = %v, want ErrWorkspaceUnavailable", err)
	}
	if ran {
		t.Fatal("post-cleanup write mutation ran")
	}
}

func TestGuardCancelDuringLockWaitReleasesAndProceeds(t *testing.T) {
	pool, guard := pgGuardEnv(t)
	ctx := context.Background()

	cut, cleanupCut := exclusiveOwner(t, pool)
	defer cleanupCut()
	if err := tryExclusive(cut, 2*time.Second); err != nil {
		t.Fatalf("cut could not take the exclusive lock: %v", err)
	}

	writerCtx, cancel := context.WithCancel(ctx)
	go func() {
		time.Sleep(300 * time.Millisecond)
		cancel()
	}()
	ran := false
	start := time.Now()
	err := guard.Shared(writerCtx, pgFixtureProject, pgFixtureWorkspace, func(context.Context) error {
		ran = true
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled writer error = %v, want context.Canceled", err)
	}
	if ran {
		t.Fatal("cancelled writer ran its mutation")
	}
	if time.Since(start) > 5*time.Second {
		t.Fatalf("cancelled writer waited %v, want an immediate release", time.Since(start))
	}
	cleanupCut()

	recovered, cleanupRecovered := exclusiveOwner(t, pool)
	defer cleanupRecovered()
	if err = tryExclusive(recovered, 2*time.Second); err != nil {
		t.Fatalf("the cancelled writer kept holding the shared lock: %v", err)
	}
}

func TestGuardSharedWritersDoNotBlockEachOther(t *testing.T) {
	_, guard := pgGuardEnv(t)
	ctx := context.Background()

	firstStarted := make(chan struct{})
	firstRelease := make(chan struct{})
	firstDone := make(chan error, 1)
	go func() {
		firstDone <- guard.Shared(ctx, pgFixtureProject, pgFixtureWorkspace, func(ctx context.Context) error {
			close(firstStarted)
			<-firstRelease
			return nil
		})
	}()
	select {
	case <-firstStarted:
	case <-time.After(10 * time.Second):
		t.Fatal("first writer never started")
	}

	secondStarted := make(chan struct{})
	secondDone := make(chan error, 1)
	go func() {
		err := guard.Shared(ctx, pgFixtureProject, pgFixtureWorkspace, func(ctx context.Context) error {
			close(secondStarted)
			return nil
		})
		secondDone <- err
	}()
	select {
	case <-secondStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("a second shared writer waited behind the first: shared holders must not serialize")
	}
	if err := <-secondDone; err != nil {
		t.Fatalf("second writer error = %v", err)
	}
	close(firstRelease)
	if err := <-firstDone; err != nil {
		t.Fatalf("first writer error = %v", err)
	}
}

func TestGuardRawAndManagedContentCannotResurrectAfterCleanup(t *testing.T) {
	pool, guard := pgGuardEnv(t)
	ctx := context.Background()

	raw := &recordingFS{}
	if err := guard.Shared(ctx, pgFixtureProject, pgFixtureWorkspace, func(ctx context.Context) error {
		return raw.mutate(ctx, "raw/mkdir+write")
	}); err != nil {
		t.Fatalf("pre-cleanup raw mutation error = %v", err)
	}

	cut, cleanupCut := exclusiveOwner(t, pool)
	defer cleanupCut()
	if err := tryExclusive(cut, 2*time.Second); err != nil {
		t.Fatalf("cut could not take the exclusive lock: %v", err)
	}
	if _, err := cut.Exec(ctx, softDeleteSQL, pgFixtureWorkspace, pgFixtureProject); err != nil {
		t.Fatalf("cut soft delete: %v", err)
	}
	if err := cut.Commit(ctx); err != nil {
		t.Fatalf("cut commit: %v", err)
	}
	cleanupCut()

	for name, mutate := range map[string]func(context.Context) error{
		"raw":     func(ctx context.Context) error { return raw.mutate(ctx, "raw/mkdir+write") },
		"managed": func(ctx context.Context) error { return raw.mutate(ctx, "managed/mutate") },
	} {
		err := guard.Shared(ctx, pgFixtureProject, pgFixtureWorkspace, mutate)
		if !errors.Is(err, ErrWorkspaceUnavailable) {
			t.Fatalf("%s late mutation error = %v, want ErrWorkspaceUnavailable", name, err)
		}
	}
	if len(raw.calls) != 1 {
		t.Fatalf("late mutations ran %v, want only the pre-cleanup call", raw.calls)
	}
}

type recordingFS struct {
	mu    sync.Mutex
	calls []string
}

func (r *recordingFS) mutate(ctx context.Context, kind string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, kind)
	return nil
}
