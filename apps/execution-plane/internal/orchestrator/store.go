package orchestrator

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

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

type Store struct {
	db DBTX
}

// NewStore returns a Store using db; pass a pool connected through pgbouncer
// with the limited Go role.
func NewStore(db DBTX) *Store {
	return &Store{db: db}
}

const (
	chatQuery                = `SELECT c.team_id, c.compaction_threshold FROM chats c JOIN workspaces w ON w.id=c.workspace_id AND w.project_id=c.project_id JOIN projects p ON p.id=c.project_id JOIN companies co ON co.id=p.company_id JOIN teams t ON t.id=c.team_id AND t.project_id=c.project_id WHERE c.id=$1 AND c.workspace_id=$2 AND c.project_id=$3 AND c.deleted_at IS NULL AND w.deleted_at IS NULL AND p.deleted_at IS NULL AND co.deleted_at IS NULL AND t.deleted_at IS NULL`
	teamQuery                = `SELECT id, name, orchestrator_id FROM teams WHERE id=$1 AND project_id=$2 AND deleted_at IS NULL`
	agentQuery               = `SELECT id, name, description, system_prompt, model, mode, tools_enabled, external_tools_enabled, permissions, can_write_knowledge, can_write_skills, config FROM agent_definitions WHERE id=$1 AND project_id=$2 AND deleted_at IS NULL`
	membersQuery             = `SELECT ta.position, ta.role, ad.id, ad.name, ad.description, ad.system_prompt, ad.model, ad.mode, ad.tools_enabled, ad.external_tools_enabled, ad.permissions, ad.can_write_knowledge, ad.can_write_skills, ad.config FROM team_agents ta JOIN agent_definitions ad ON ad.id = ta.agent_definition_id AND ad.project_id=ta.project_id AND ad.deleted_at IS NULL WHERE ta.team_id=$1 AND ta.project_id=$2 ORDER BY ta.position`
	defaultsQuery            = `SELECT role, model_id FROM models_defaults`
	chatCapability           = `(architecture IS NULL OR NOT jsonb_exists(architecture, 'output_modalities') OR jsonb_exists(architecture->'output_modalities', 'text'))`
	chatModelAvailability    = `upstream_available = true AND (sunset_at IS NULL OR sunset_at > now()) AND ` + chatCapability
	chatMetadataAvailability = `upstream_available = true AND ` + chatCapability
	availableQuery           = `SELECT 1 FROM models WHERE id=$1 AND ` + chatModelAvailability
	chatCapabilityQuery      = `SELECT 1 FROM models WHERE id=$1 AND ` + chatCapability
)

// ResolveTeam returns the TeamDefinition bound to the chat. A missing chat is
// wrapped as ErrChatNotFound; a chat without an assigned, loadable team is an
// error (ErrTeamRequired, ErrTeamNotFound, or the load failure).
func (s *Store) ResolveTeam(ctx context.Context, projectID, workspaceID, chatID string) (TeamDefinition, error) {
	var teamID sql.NullString
	var threshold sql.NullFloat64
	err := s.db.QueryRow(ctx, chatQuery, chatID, workspaceID, projectID).Scan(&teamID, &threshold)
	if errors.Is(err, pgx.ErrNoRows) {
		return TeamDefinition{}, fmt.Errorf("%w: chat %s", ErrChatNotFound, chatID)
	}
	if err != nil {
		return TeamDefinition{}, err
	}
	if !teamID.Valid || teamID.String == "" {
		return TeamDefinition{}, fmt.Errorf("%w: chat %s has no team assigned", ErrTeamRequired, chatID)
	}
	team, err := s.loadTeam(ctx, projectID, teamID.String)
	if err != nil {
		return TeamDefinition{}, err
	}
	if threshold.Valid {
		team.ChatCompactionThreshold = &threshold.Float64
	}
	return team, nil
}

func (s *Store) loadTeam(ctx context.Context, projectID, teamID string) (TeamDefinition, error) {
	var id, name, orchestratorID string
	err := s.db.QueryRow(ctx, teamQuery, teamID, projectID).Scan(&id, &name, &orchestratorID)
	if errors.Is(err, pgx.ErrNoRows) {
		return TeamDefinition{}, fmt.Errorf("%w: team %s", ErrTeamNotFound, teamID)
	}
	if err != nil {
		return TeamDefinition{}, err
	}
	orchestrator, err := s.loadAgent(ctx, projectID, orchestratorID)
	if err != nil {
		return TeamDefinition{}, fmt.Errorf("resolve orchestrator %s for team %s: %w", orchestratorID, teamID, err)
	}
	members, err := s.loadMembers(ctx, projectID, teamID)
	if err != nil {
		return TeamDefinition{}, fmt.Errorf("resolve members for team %s: %w", teamID, err)
	}
	return TeamDefinition{ID: id, Name: name, Orchestrator: orchestrator, Members: members}, nil
}

func (s *Store) loadAgent(ctx context.Context, projectID, agentID string) (AgentDefinition, error) {
	var row agentRow
	err := s.db.QueryRow(ctx, agentQuery, agentID, projectID).Scan(
		&row.ID, &row.Name, &row.Description, &row.SystemPrompt, &row.Model, &row.Mode,
		&row.ToolsEnabled, &row.ExternalToolsEnabled, &row.Permissions,
		&row.CanWriteKnowledge, &row.CanWriteSkills, &row.Config,
	)
	if err != nil {
		return AgentDefinition{}, err
	}
	return row.definition(), nil
}

func (s *Store) loadMembers(ctx context.Context, projectID, teamID string) ([]Member, error) {
	rows, err := s.db.Query(ctx, membersQuery, teamID, projectID)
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

func (s *Store) ModelChatCapable(ctx context.Context, modelID string) (bool, error) {
	var one int
	err := s.db.QueryRow(ctx, chatCapabilityQuery, modelID).Scan(&one)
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
	return Member{Agent: r.definition(), Position: r.Position, Role: r.Role.String}
}
