package vfsguard

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

const ContentNamespace = "envai.workspace.content"

const DefaultLockWait = 10 * time.Second

var ErrWorkspaceUnavailable = errors.New("vfsguard: workspace content unavailable")

type DB interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

type Locker interface {
	Shared(ctx context.Context, projectID, workspaceID string, mutate func(context.Context) error) error
}

type Guard struct {
	DB       DB
	LockWait time.Duration
}

func NewGuard(db DB, lockWait time.Duration) *Guard {
	if lockWait <= 0 {
		lockWait = DefaultLockWait
	}
	return &Guard{DB: db, LockWait: lockWait}
}

const recheckQuery = `SELECT w.id FROM workspaces w JOIN projects p ON p.id = w.project_id JOIN companies co ON co.id = p.company_id WHERE w.id = $1 AND w.project_id = $2 AND w.deleted_at IS NULL AND p.deleted_at IS NULL AND co.deleted_at IS NULL`

func (g *Guard) Shared(ctx context.Context, projectID, workspaceID string, mutate func(context.Context) error) error {
	tx, err := g.DB.Begin(ctx)
	if err != nil {
		return fmt.Errorf("vfsguard: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if _, err = tx.Exec(ctx, `SELECT set_config('lock_timeout',$1,true)`, g.LockWait.String()); err != nil {
		return fmt.Errorf("vfsguard: lock_timeout: %w", err)
	}
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock_shared(hashtext($1),hashtext($2))`, ContentNamespace, workspaceID); err != nil {
		return fmt.Errorf("vfsguard: shared lock %s: %w", workspaceID, err)
	}
	var live string
	if err = tx.QueryRow(ctx, recheckQuery, workspaceID, projectID).Scan(&live); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrWorkspaceUnavailable
		}
		return fmt.Errorf("vfsguard: recheck %s: %w", workspaceID, err)
	}
	if err = mutate(ctx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
