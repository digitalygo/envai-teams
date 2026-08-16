package orchestrator

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// Resolution errors surfaced by Store.
var (
	ErrChatNotFound         = errors.New("chat not found")
	ErrTeamNotFound         = errors.New("team not found")
	ErrTeamRequired         = errors.New("team required")
	ErrModelDefaultsMissing = errors.New("model defaults missing")
)

// DBTX is the pgx surface used by Store. It is satisfied by *pgxpool.Pool
// and by pgxmock in tests.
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

// NewStore returns a Store using db. Pass a pool connected through pgbouncer
// with the limited Go role.
func NewStore(db DBTX) *Store {
	return &Store{db: db}
}

// SQL statements as executed by Store. All read queries are scoped by
// user/workspace/chat so no data of another workspace is loaded.
const (
	chatQuery      = `SELECT team_id FROM chats WHERE id=$1 AND workspace_id=$2 AND user_id=$3`
	teamQuery      = `SELECT id, name, orchestrator_id FROM teams WHERE id=$1 AND user_id=$2`
	agentQuery     = `SELECT id, name, description, system_prompt, model, mode, tools_enabled, external_tools_enabled, permissions, can_write_knowledge, can_write_skills, config FROM agent_definitions WHERE id=$1 AND user_id=$2`
	membersQuery   = `SELECT ta.position, ta.role, ad.id, ad.name, ad.description, ad.system_prompt, ad.model, ad.mode, ad.tools_enabled, ad.external_tools_enabled, ad.permissions, ad.can_write_knowledge, ad.can_write_skills, ad.config FROM team_agents ta JOIN agent_definitions ad ON ad.id = ta.agent_definition_id AND ad.user_id = ta.user_id WHERE ta.team_id=$1 AND ta.user_id=$2 ORDER BY ta.position`
	defaultsQuery  = `SELECT role, model_id FROM models_defaults`
	availableQuery = `SELECT 1 FROM models WHERE id=$1 AND (sunset_at IS NULL OR sunset_at > now())`
)

// ResolveTeam returns the TeamDefinition bound to the chat. team_id is
// required: a chat with a NULL or empty team_id is an error wrapped as
// ErrTeamRequired, because without a team the runtime does not know which
// agents should execute the completion. A chat whose team_id references a
// team that cannot be loaded (missing team row, missing orchestrator, member
// load failure or a database error) is also an error surfaced to the caller.
// A missing chat row is wrapped as ErrChatNotFound.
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

// loadTeam loads the team row, its orchestrator definition and its members.
// Any failure is an error: a missing team row is wrapped as ErrTeamNotFound,
// and a failure to load the orchestrator or the members is wrapped with
// context so the caller can surface it to the user.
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

// loadAgent loads one agent definition scoped by owner.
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

// loadMembers loads the team agents in position order, keeping every member
// regardless of mode; the runtime filters invocable ones via Subagents.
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

// ModelDefaults returns the platform default model id per role, keyed by the
// models_defaults role values "orchestrator" and "subagent".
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

// ModelAvailable reports whether modelID exists and is not past its sunset
// date. Deprecated models (deprecated_at <= now() < sunset_at) remain
// available. A missing row is not available.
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

// agentRow mirrors the agent_definitions columns selected by the store. The
// jsonb columns stay raw so malformed content can be treated as empty.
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

// definition parses the raw jsonb columns into the runtime AgentDefinition.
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

// memberRow is a team_agents row joined with its agent definition.
type memberRow struct {
	Position int
	Role     sql.NullString
	agentRow
}

// member builds the runtime Member from the joined row.
func (r memberRow) member() Member {
	return Member{Agent: r.agentRow.definition(), Position: r.Position, Role: r.Role.String}
}
