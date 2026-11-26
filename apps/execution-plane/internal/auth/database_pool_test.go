package auth

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// TestNewDBWithPoolLazy verifies that NewDBWithPool wraps an existing pool
// without dialing: pgxpool.New with an unreachable DSN succeeds lazily (no
// connection is opened until the first query), the DB builds, and the first
// query surfaces a database error instead of panicking.
func TestNewDBConfiguresBatchQueryer(t *testing.T) {
	db, err := NewDB(context.Background(), "postgres://envai:envai@127.0.0.1:1/envai?connect_timeout=1")
	if err != nil {
		t.Fatal(err)
	}
	pool, ok := db.queryer.(*pgxpool.Pool)
	if !ok {
		t.Fatalf("NewDB() queryer = %T, want *pgxpool.Pool", db.queryer)
	}
	t.Cleanup(pool.Close)
}

func TestNewDBRejectsMalformedDSN(t *testing.T) {
	if _, err := NewDB(context.Background(), "not-a-database-url"); err == nil {
		t.Fatal("NewDB() accepted a malformed DSN")
	}
}

func TestNewDBWithPoolLazy(t *testing.T) {
	t.Parallel()

	// Unreachable but syntactically valid DSN: the pool is lazy, so it
	// builds even though the host refuses connections.
	pool, err := pgxpool.New(context.Background(), "postgres://envai:envai@127.0.0.1:1/envai?connect_timeout=1")
	if err != nil {
		t.Skipf("pgxpool.New() with unreachable DSN: %v", err)
	}
	t.Cleanup(pool.Close)

	db := NewDBWithPool(pool)
	if db == nil {
		t.Fatal("NewDBWithPool() = nil")
	}

	err = db.AuthorizeKey(context.Background(), "key_does_not_exist", "prj_any", "token-hash")
	if err == nil {
		t.Fatal("AuthorizeKey() error = nil, want a database error")
	}
	if !errors.Is(err, ErrDatabase) {
		t.Errorf("AuthorizeKey() error = %v, want ErrDatabase", err)
	}
}
