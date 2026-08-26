package orchestrator

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/digitalygo/envai-api/apps/execution-plane/internal/clienttools"
	"github.com/jackc/pgx/v5"
)

var (
	ErrChatNotFound         = errors.New("chat not found")
	ErrTeamNotFound         = errors.New("team not found")
	ErrTeamRequired         = errors.New("team required")
	ErrModelDefaultsMissing = errors.New("model defaults missing")
)

// DBTX is the pgx surface used by Store, satisfied by *pgxpool.Pool and by
// pgxmock in tests.
type DBTX interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// Store resolves teams, agents and models from the shared Postgres with a
// limited role through pgbouncer. It never migrates: only SELECTs, all
// scoped by user, workspace and chat.
type Store struct {
	db DBTX
}

// NewStore returns a Store using db; pass a pool connected through pgbouncer
// with the limited Go role.
func NewStore(db DBTX) *Store {
	return &Store{db: db}
}

const (
	chatQuery      = `SELECT team_id FROM chats WHERE id=$1 AND workspace_id=$2 AND user_id=$3`
	teamQuery      = `SELECT id, name, orchestrator_id FROM teams WHERE id=$1 AND user_id=$2`
	agentQuery     = `SELECT id, name, description, system_prompt, model, mode, tools_enabled, external_tools_enabled, permissions, can_write_knowledge, can_write_skills, config FROM agent_definitions WHERE id=$1 AND user_id=$2`
	membersQuery   = `SELECT ta.position, ta.role, ad.id, ad.name, ad.description, ad.system_prompt, ad.model, ad.mode, ad.tools_enabled, ad.external_tools_enabled, ad.permissions, ad.can_write_knowledge, ad.can_write_skills, ad.config FROM team_agents ta JOIN agent_definitions ad ON ad.id = ta.agent_definition_id AND ad.user_id = ta.user_id WHERE ta.team_id=$1 AND ta.user_id=$2 ORDER BY ta.position`
	defaultsQuery  = `SELECT role, model_id FROM models_defaults`
	availableQuery = `SELECT 1 FROM models WHERE id=$1 AND (sunset_at IS NULL OR sunset_at > now())`
	// workspaceToolsQuery selects the resolvable metadata of the client
	// tools registered on a workspace for a user, in deterministic name
	// order. Same literal as clienttools.workspaceToolsSQL.
	workspaceToolsQuery = `SELECT name, description, parameters, timeout_seconds FROM workspace_tools WHERE workspace_id=$1 AND user_id=$2 ORDER BY name`
)

// ResolveTeam returns the TeamDefinition bound to the chat. A missing chat is
// wrapped as ErrChatNotFound; a chat without an assigned, loadable team is an
// error (ErrTeamRequired, ErrTeamNotFound, or the load failure).
func (s *Store) ResolveTeam(ctx context.Context, userID, workspaceID, chatID string) (TeamDefinition, error) {
	var teamID sql.NullString
	err := s.db.QueryRow(ctx, chatQuery, chatID, workspaceID, userID).Scan(&teamID)
	if errors.Is(err, pgx.ErrNoRows) {
		return TeamDefinition{}, fmt.Errorf("%w: chat %s", ErrChatNotFound, chatID)
	}
	if err != nil {
		return TeamDefinition{}, err
	}
	if !teamID.Valid || teamID.String == "" {
		return TeamDefinition{}, fmt.Errorf("%w: chat %s has no team assigned", ErrTeamRequired, chatID)
	}
	return s.loadTeam(ctx, userID, teamID.String)
}

func (s *Store) loadTeam(ctx context.Context, userID, teamID string) (TeamDefinition, error) {
	var id, name, orchestratorID string
	err := s.db.QueryRow(ctx, teamQuery, teamID, userID).Scan(&id, &name, &orchestratorID)
	if errors.Is(err, pgx.ErrNoRows) {
		return TeamDefinition{}, fmt.Errorf("%w: team %s", ErrTeamNotFound, teamID)
	}
	if err != nil {
		return TeamDefinition{}, err
	}
	orchestrator, err := s.loadAgent(ctx, userID, orchestratorID)
	if err != nil {
		return TeamDefinition{}, fmt.Errorf("resolve orchestrator %s for team %s: %w", orchestratorID, teamID, err)
	}
	members, err := s.loadMembers(ctx, userID, teamID)
	if err != nil {
		return TeamDefinition{}, fmt.Errorf("resolve members for team %s: %w", teamID, err)
	}
	return TeamDefinition{ID: id, Name: name, Orchestrator: orchestrator, Members: members}, nil
}

func (s *Store) loadAgent(ctx context.Context, userID, agentID string) (AgentDefinition, error) {
	var row agentRow
	err := s.db.QueryRow(ctx, agentQuery, agentID, userID).Scan(
		&row.ID, &row.Name, &row.Description, &row.SystemPrompt, &row.Model, &row.Mode,
		&row.ToolsEnabled, &row.ExternalToolsEnabled, &row.Permissions,
		&row.CanWriteKnowledge, &row.CanWriteSkills, &row.Config,
	)
	if err != nil {
		return AgentDefinition{}, err
	}
	return row.definition(), nil
}

func (s *Store) loadMembers(ctx context.Context, userID, teamID string) ([]Member, error) {
	rows, err := s.db.Query(ctx, membersQuery, teamID, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	members := make([]Member, 0)
	for rows.Next() {
		var row memberRow
		err := rows.Scan(
			&row.Position, &row.Role,
			&row.ID, &row.Name, &row.Description, &row.SystemPrompt, &row.Model, &row.Mode,
			&row.ToolsEnabled, &row.ExternalToolsEnabled, &row.Permissions,
			&row.CanWriteKnowledge, &row.CanWriteSkills, &row.Config,
		)
		if err != nil {
			return nil, err
		}
		members = append(members, row.member())
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return members, nil
}

func (s *Store) ModelDefaults(ctx context.Context) (map[string]string, error) {
	rows, err := s.db.Query(ctx, defaultsQuery)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	defaults := make(map[string]string)
	for rows.Next() {
		var role, modelID string
		if err := rows.Scan(&role, &modelID); err != nil {
			return nil, err
		}
		defaults[role] = modelID
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return defaults, nil
}

// ListWorkspaceTools returns the client tools registered on workspaceID for
// userID (workspace_tools), in name order, ready to be intersected with an
// agent's authorized tools by clienttools.Resolve. Metadata only: parameters
// stays raw JSON and timeout_seconds becomes the caller-side deadline.
func (s *Store) ListWorkspaceTools(ctx context.Context, workspaceID, userID string) ([]clienttools.Definition, error) {
	rows, err := s.db.Query(ctx, workspaceToolsQuery, workspaceID, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	defs := make([]clienttools.Definition, 0)
	for rows.Next() {
		var (
			name        string
			description sql.NullString
			parameters  []byte
			timeoutSecs int
		)
		if err := rows.Scan(&name, &description, &parameters, &timeoutSecs); err != nil {
			return nil, err
		}
		defs = append(defs, clienttools.Definition{
			Name:        name,
			Description: description.String,
			Parameters:  json.RawMessage(parameters),
			Timeout:     clienttools.TimeoutFromSeconds(timeoutSecs),
		})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return defs, nil
}

// ModelAvailable reports whether modelID exists and is not past its sunset
// date; deprecated models remain available and a missing row is not available.
func (s *Store) ModelAvailable(ctx context.Context, modelID string) (bool, error) {
	var one int
	err := s.db.QueryRow(ctx, availableQuery, modelID).Scan(&one)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

type agentRow struct {
	ID                   string
	Name                 string
	Description          sql.NullString
	SystemPrompt         string
	Model                sql.NullString
	Mode                 string
	ToolsEnabled         []byte
	ExternalToolsEnabled []byte
	Permissions          []byte
	CanWriteKnowledge    bool
	CanWriteSkills       bool
	Config               []byte
}

func (r agentRow) definition() AgentDefinition {
	return AgentDefinition{
		ID:                   r.ID,
		Name:                 r.Name,
		Description:          r.Description.String,
		SystemPrompt:         r.SystemPrompt,
		Model:                r.Model.String,
		Mode:                 r.Mode,
		ToolsEnabled:         parseTools(r.ToolsEnabled),
		ExternalToolsEnabled: parseTools(r.ExternalToolsEnabled),
		Permissions:          parsePermissions(r.Permissions),
		CanWriteKnowledge:    r.CanWriteKnowledge,
		CanWriteSkills:       r.CanWriteSkills,
		Config:               parseConfig(r.Config),
	}
}

type memberRow struct {
	Position int
	Role     sql.NullString
	agentRow
}

func (r memberRow) member() Member {
	return Member{Agent: r.agentRow.definition(), Position: r.Position, Role: r.Role.String}
}
