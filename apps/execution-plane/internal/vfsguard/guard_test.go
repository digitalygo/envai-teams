package vfsguard

import (
	"context"
	"errors"

	"regexp"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v4"
)

const (
	testProjectID   = "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV"
	testWorkspaceID = "wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV"
)

func expectExec(mock pgxmock.PgxPoolIface, sql string) *pgxmock.ExpectedExec {
	return mock.ExpectExec(regexp.QuoteMeta(sql))
}

func expectQuery(mock pgxmock.PgxPoolIface, sql string) *pgxmock.ExpectedQuery {
	return mock.ExpectQuery(regexp.QuoteMeta(sql))
}

func recheckRows() *pgxmock.Rows {
	return pgxmock.NewRows([]string{"id"}).AddRow(testWorkspaceID)
}

func expectSharedLock(mock pgxmock.PgxPoolIface, lockWait time.Duration) {
	mock.ExpectBegin()
	expectExec(mock, `SELECT set_config('lock_timeout',$1,true)`).WithArgs(lockWait.String()).WillReturnResult(pgxmock.NewResult("SELECT", 1))
	expectExec(mock, `SELECT pg_advisory_xact_lock_shared(hashtext($1),hashtext($2))`).WithArgs(ContentNamespace, testWorkspaceID).WillReturnResult(pgxmock.NewResult("SELECT", 1))
	expectQuery(mock, recheckQuery).WithArgs(testWorkspaceID, testProjectID).WillReturnRows(recheckRows())
}

func newTestGuard(t *testing.T) (*Guard, pgxmock.PgxPoolIface) {
	t.Helper()
	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("pgxmock.NewPool() error = %v", err)
	}
	t.Cleanup(func() { mock.Close() })
	return NewGuard(mock, time.Second), mock
}

func TestGuardSharedRunsMutationInsideLockTransaction(t *testing.T) {
	t.Parallel()

	guard, mock := newTestGuard(t)
	expectSharedLock(mock, time.Second)
	mock.ExpectCommit()

	mutations := 0
	if err := guard.Shared(context.Background(), testProjectID, testWorkspaceID, func(ctx context.Context) error {
		mutations++
		return nil
	}); err != nil {
		t.Fatalf("Shared() error = %v", err)
	}
	if mutations != 1 {
		t.Errorf("mutation ran %d times, want exactly once", mutations)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("lock protocol: %v", err)
	}
}

func TestGuardSharedDefaultsToBoundedWait(t *testing.T) {
	t.Parallel()

	if got := NewGuard(nil, 0).LockWait; got != DefaultLockWait {
		t.Errorf("NewGuard(db, 0).LockWait = %v, want %v", got, DefaultLockWait)
	}
	if got := NewGuard(nil, -time.Second).LockWait; got != DefaultLockWait {
		t.Errorf("NewGuard(db, -1s).LockWait = %v, want %v", got, DefaultLockWait)
	}
	if want := 3 * time.Second; NewGuard(nil, want).LockWait != want {
		t.Errorf("NewGuard(db, 3s).LockWait = %v, want %v", NewGuard(nil, want).LockWait, want)
	}
}

func TestGuardSharedLockWaitIsPerTransaction(t *testing.T) {
	t.Parallel()

	guard, mock := newTestGuard(t)
	mock.ExpectBegin()
	expectExec(mock, `SELECT set_config('lock_timeout',$1,true)`).WithArgs(guard.LockWait.String()).WillReturnResult(pgxmock.NewResult("SELECT", 1))
	mock.ExpectRollback()
	if err := guard.Shared(context.Background(), testProjectID, testWorkspaceID, func(context.Context) error {
		return errors.New("unreachable: the wait bound must be transaction local")
	}); err == nil {
		t.Fatal("Shared() error = nil, want the set_config failure to stop the mutation")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("lock protocol: %v", err)
	}
}

func TestGuardSharedFailsWhenLockTimeoutConfigFails(t *testing.T) {
	t.Parallel()

	guard, mock := newTestGuard(t)
	mock.ExpectBegin()
	expectExec(mock, `SELECT set_config('lock_timeout',$1,true)`).WithArgs(guard.LockWait.String()).WillReturnError(errors.New("cannot set lock_timeout"))
	mock.ExpectRollback()

	ran := false
	err := guard.Shared(context.Background(), testProjectID, testWorkspaceID, func(context.Context) error {
		ran = true
		return nil
	})
	if err == nil {
		t.Fatal("Shared() error = nil, want the lock_timeout failure")
	}
	if got, want := err.Error(), "vfsguard: lock_timeout: cannot set lock_timeout"; got != want {
		t.Errorf("Shared() error = %q, want %q", got, want)
	}
	if ran {
		t.Error("mutation ran although the lock_timeout configuration failed")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("lock protocol: %v", err)
	}
}

func TestGuardSharedFailsWhenRecheckQueryFails(t *testing.T) {
	t.Parallel()

	guard, mock := newTestGuard(t)
	mock.ExpectBegin()
	expectExec(mock, `SELECT set_config('lock_timeout',$1,true)`).WithArgs(guard.LockWait.String()).WillReturnResult(pgxmock.NewResult("SELECT", 1))
	expectExec(mock, `SELECT pg_advisory_xact_lock_shared(hashtext($1),hashtext($2))`).WithArgs(ContentNamespace, testWorkspaceID).WillReturnResult(pgxmock.NewResult("SELECT", 1))
	expectQuery(mock, recheckQuery).WithArgs(testWorkspaceID, testProjectID).WillReturnError(errors.New("relation workspaces is unreadable"))
	mock.ExpectRollback()

	ran := false
	err := guard.Shared(context.Background(), testProjectID, testWorkspaceID, func(context.Context) error {
		ran = true
		return nil
	})
	if err == nil {
		t.Fatal("Shared() error = nil, want the recheck failure")
	}
	if got, want := err.Error(), "vfsguard: recheck "+testWorkspaceID+": relation workspaces is unreadable"; got != want {
		t.Errorf("Shared() error = %q, want %q", got, want)
	}
	if ran {
		t.Error("mutation ran although the recheck query failed")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("lock protocol: %v", err)
	}
}

func TestGuardSharedRefusesMutationWhenWorkspaceDeleted(t *testing.T) {
	t.Parallel()

	guard, mock := newTestGuard(t)
	mock.ExpectBegin()
	expectExec(mock, `SELECT set_config('lock_timeout',$1,true)`).WithArgs(guard.LockWait.String()).WillReturnResult(pgxmock.NewResult("SELECT", 1))
	expectExec(mock, `SELECT pg_advisory_xact_lock_shared(hashtext($1),hashtext($2))`).WithArgs(ContentNamespace, testWorkspaceID).WillReturnResult(pgxmock.NewResult("SELECT", 1))
	expectQuery(mock, recheckQuery).WithArgs(testWorkspaceID, testProjectID).WillReturnError(pgx.ErrNoRows)
	mock.ExpectRollback()

	ran := false
	err := guard.Shared(context.Background(), testProjectID, testWorkspaceID, func(context.Context) error {
		ran = true
		return nil
	})
	if !errors.Is(err, ErrWorkspaceUnavailable) {
		t.Errorf("Shared() error = %v, want ErrWorkspaceUnavailable", err)
	}
	if ran {
		t.Error("mutation ran although the workspace recheck failed")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("lock protocol: %v", err)
	}
}

func TestGuardSharedScopeRecheckRejectsForeignProject(t *testing.T) {
	t.Parallel()

	guard, mock := newTestGuard(t)
	mock.ExpectBegin()
	expectExec(mock, `SELECT set_config('lock_timeout',$1,true)`).WithArgs(guard.LockWait.String()).WillReturnResult(pgxmock.NewResult("SELECT", 1))
	expectExec(mock, `SELECT pg_advisory_xact_lock_shared(hashtext($1),hashtext($2))`).WithArgs(ContentNamespace, testWorkspaceID).WillReturnResult(pgxmock.NewResult("SELECT", 1))
	expectQuery(mock, recheckQuery).WithArgs(testWorkspaceID, "prj_foreign").WillReturnError(pgx.ErrNoRows)
	mock.ExpectRollback()

	err := guard.Shared(context.Background(), "prj_foreign", testWorkspaceID, func(context.Context) error {
		return errors.New("unreachable")
	})
	if !errors.Is(err, ErrWorkspaceUnavailable) {
		t.Errorf("Shared() error = %v, want ErrWorkspaceUnavailable", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("lock protocol: %v", err)
	}
}

func TestGuardSharedRollsBackWhenMutationFails(t *testing.T) {
	t.Parallel()

	guard, mock := newTestGuard(t)
	expectSharedLock(mock, time.Second)
	mock.ExpectRollback()

	mutationErr := errors.New("vfs: transient failure")
	err := guard.Shared(context.Background(), testProjectID, testWorkspaceID, func(context.Context) error {
		return mutationErr
	})
	if !errors.Is(err, mutationErr) {
		t.Errorf("Shared() error = %v, want the mutation error unwrapped", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("lock protocol: %v", err)
	}
}

func TestGuardSharedRollsBackWhenMutationCancelled(t *testing.T) {
	t.Parallel()

	guard, mock := newTestGuard(t)
	expectSharedLock(mock, time.Second)
	mock.ExpectRollback()

	ctx, cancel := context.WithCancel(context.Background())
	err := guard.Shared(ctx, testProjectID, testWorkspaceID, func(ctx context.Context) error {
		cancel()
		return ctx.Err()
	})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("Shared() error = %v, want context.Canceled", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("lock protocol: %v", err)
	}
}

func TestGuardSharedRollsBackOnPanic(t *testing.T) {
	t.Parallel()

	guard, mock := newTestGuard(t)
	expectSharedLock(mock, time.Second)
	mock.ExpectRollback()

	defer func() {
		if recover() == nil {
			t.Error("Shared() swallowed the mutation panic")
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Errorf("lock protocol: %v", err)
		}
	}()
	_ = guard.Shared(context.Background(), testProjectID, testWorkspaceID, func(context.Context) error {
		panic("vfs mutation exploded")
	})
}

func TestGuardSharedWrapsBeginFailure(t *testing.T) {
	t.Parallel()

	guard, mock := newTestGuard(t)
	mock.ExpectBegin().WillReturnError(errors.New("pool exhausted"))

	ran := false
	err := guard.Shared(context.Background(), testProjectID, testWorkspaceID, func(context.Context) error {
		ran = true
		return nil
	})
	if err == nil {
		t.Fatal("Shared() error = nil, want a wrapped begin failure")
	}
	if got, want := err.Error(), "vfsguard: begin: pool exhausted"; got != want {
		t.Errorf("Shared() error = %q, want %q", got, want)
	}
	if ran {
		t.Error("mutation ran although begin failed")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("lock protocol: %v", err)
	}
}

func TestGuardSharedDistinguishesLockWaitFailure(t *testing.T) {
	t.Parallel()

	guard, mock := newTestGuard(t)
	mock.ExpectBegin()
	expectExec(mock, `SELECT set_config('lock_timeout',$1,true)`).WithArgs(guard.LockWait.String()).WillReturnResult(pgxmock.NewResult("SELECT", 1))
	expectExec(mock, `SELECT pg_advisory_xact_lock_shared(hashtext($1),hashtext($2))`).WithArgs(ContentNamespace, testWorkspaceID).WillReturnError(errors.New("canceling statement due to lock timeout"))
	mock.ExpectRollback()

	ran := false
	err := guard.Shared(context.Background(), testProjectID, testWorkspaceID, func(context.Context) error {
		ran = true
		return nil
	})
	if err == nil {
		t.Fatal("Shared() error = nil, want the lock wait failure")
	}
	if got, want := err.Error(), "vfsguard: shared lock "+testWorkspaceID+": canceling statement due to lock timeout"; got != want {
		t.Errorf("Shared() error = %q, want %q", got, want)
	}
	if ran {
		t.Error("mutation ran although the lock wait failed")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("lock protocol: %v", err)
	}
}
