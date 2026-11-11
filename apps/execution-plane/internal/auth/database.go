package auth

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrKeyNotFound        = errors.New("api key not found")
	ErrKeyRevoked         = errors.New("api key revoked")
	ErrKeyExpired         = errors.New("api key expired")
	ErrKeyProjectMismatch = errors.New("api key project mismatch")
	ErrKeyHashMismatch    = errors.New("api key hash mismatch")
	ErrProjectUnavailable = errors.New("project unavailable")
	ErrChatNotFound       = errors.New("chat not found")
	ErrDatabase           = errors.New("database error")
)

type QueryRower interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

type Queryer interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

type ChatParentChecker interface {
	CheckChatParents(ctx context.Context, targets []ChatTarget) (map[string]bool, error)
}

type DB struct {
	pool    QueryRower
	queryer Queryer
}

func NewDB(ctx context.Context, dsn string) (*DB, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("database pool: %w", err)
	}
	return &DB{pool: pool, queryer: pool}, nil
}

func NewDBWithPool(pool *pgxpool.Pool) *DB {
	return NewDBWithQueryRower(pool)
}

func NewDBWithQueryRower(pool QueryRower) *DB {
	db := &DB{pool: pool}
	if queryer, ok := pool.(Queryer); ok {
		db.queryer = queryer
	}
	return db
}

type ChatTarget struct {
	ChatID      string
	ProjectID   string
	WorkspaceID string
	TeamID      string
}

const chatTargetQuery = `SELECT c.project_id, c.workspace_id, c.team_id FROM chats c JOIN workspaces w ON w.id = c.workspace_id AND w.project_id = c.project_id JOIN projects p ON p.id = c.project_id JOIN companies co ON co.id = p.company_id JOIN teams t ON t.id = c.team_id AND t.project_id = c.project_id WHERE c.id = $1 AND c.project_id = $2 AND c.deleted_at IS NULL AND w.deleted_at IS NULL AND p.deleted_at IS NULL AND co.deleted_at IS NULL AND t.deleted_at IS NULL`
const chatParentLivenessQuery = `SELECT requested.chat_id, EXISTS (SELECT 1 FROM chats c JOIN workspaces w ON w.id = c.workspace_id AND w.project_id = c.project_id JOIN projects p ON p.id = c.project_id JOIN companies co ON co.id = p.company_id WHERE c.id = requested.chat_id AND c.project_id = requested.project_id AND c.workspace_id = requested.workspace_id AND c.deleted_at IS NULL AND w.deleted_at IS NULL AND p.deleted_at IS NULL AND co.deleted_at IS NULL) FROM unnest($1::text[], $2::text[], $3::text[]) AS requested(chat_id, project_id, workspace_id)`

func (d *DB) CheckChatParents(ctx context.Context, targets []ChatTarget) (map[string]bool, error) {
	active := make(map[string]bool, len(targets))
	if len(targets) == 0 {
		return active, nil
	}
	if d.queryer == nil {
		return nil, fmt.Errorf("%w: query unavailable", ErrDatabase)
	}
	chatIDs := make([]string, len(targets))
	projectIDs := make([]string, len(targets))
	workspaceIDs := make([]string, len(targets))
	for i, target := range targets {
		chatIDs[i] = target.ChatID
		projectIDs[i] = target.ProjectID
		workspaceIDs[i] = target.WorkspaceID
	}
	rows, err := d.queryer.Query(ctx, chatParentLivenessQuery, chatIDs, projectIDs, workspaceIDs)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrDatabase, err)
	}
	defer rows.Close()
	for rows.Next() {
		var chatID string
		var isActive bool
		if err := rows.Scan(&chatID, &isActive); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrDatabase, err)
		}
		active[chatID] = isActive
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrDatabase, err)
	}
	if len(active) != len(targets) {
		return nil, fmt.Errorf("%w: incomplete parent liveness result", ErrDatabase)
	}
	return active, nil
}

func (d *DB) ResolveChatTarget(ctx context.Context, chatID, projectID string) (ChatTarget, error) {
	var target ChatTarget
	target.ChatID = chatID
	err := d.pool.QueryRow(ctx, chatTargetQuery, chatID, projectID).Scan(&target.ProjectID, &target.WorkspaceID, &target.TeamID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ChatTarget{}, fmt.Errorf("%w: chat %s", ErrChatNotFound, chatID)
	}
	if err != nil {
		return ChatTarget{}, fmt.Errorf("%w: %v", ErrDatabase, err)
	}
	return target, nil
}

const authorizeKeyQuery = `SELECT k.project_id, k.token_hash, k.expires_at IS NOT NULL AND k.expires_at <= clock_timestamp(), k.revoked_at IS NOT NULL, p.deleted_at IS NOT NULL, co.deleted_at IS NOT NULL FROM api_keys k JOIN projects p ON p.id = k.project_id JOIN companies co ON co.id = p.company_id WHERE k.id = $1`

func (d *DB) AuthorizeKey(ctx context.Context, jti, projectID, tokenHash string) error {
	return d.authorizeKey(ctx, jti, projectID, tokenHash)
}

func (d *DB) AuthorizeAttributedKey(ctx context.Context, jti, projectID string) error {
	return d.authorizeKey(ctx, jti, projectID, "")
}

func (d *DB) authorizeKey(ctx context.Context, jti, projectID, tokenHash string) error {
	var storedProjectID, storedHash string
	var expired, revoked, projectDeleted, companyDeleted bool
	err := d.pool.QueryRow(ctx, authorizeKeyQuery, jti).Scan(&storedProjectID, &storedHash, &expired, &revoked, &projectDeleted, &companyDeleted)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrKeyNotFound
	}
	if err != nil {
		return fmt.Errorf("%w: %v", ErrDatabase, err)
	}
	if revoked {
		return ErrKeyRevoked
	}
	if expired {
		return ErrKeyExpired
	}
	if projectDeleted || companyDeleted {
		return ErrProjectUnavailable
	}
	if storedProjectID != projectID {
		return ErrKeyProjectMismatch
	}
	if tokenHash != "" && (len(storedHash) != len(tokenHash) || subtle.ConstantTimeCompare([]byte(storedHash), []byte(tokenHash)) != 1) {
		return ErrKeyHashMismatch
	}
	return nil
}

const revokedQuery = `SELECT revoked_at IS NOT NULL FROM api_keys WHERE id = $1`

func (d *DB) revoked(ctx context.Context, jti string) (bool, error) {
	var revoked bool
	err := d.pool.QueryRow(ctx, revokedQuery, jti).Scan(&revoked)
	if errors.Is(err, pgx.ErrNoRows) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("%w: %v", ErrDatabase, err)
	}
	return revoked, nil
}
