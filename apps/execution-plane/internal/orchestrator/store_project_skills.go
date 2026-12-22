package orchestrator

import (
	"context"
	"fmt"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
)

const projectSkillsQuery = `SELECT ps.name, COALESCE(ps.description, ''), ps.content, ps.updated_at FROM project_skills ps JOIN projects p ON p.id=ps.project_id JOIN companies co ON co.id=p.company_id WHERE ps.project_id=$1 AND p.deleted_at IS NULL AND co.deleted_at IS NULL ORDER BY ps.name, ps.id`

func (s *Store) ProjectSkills(ctx context.Context, projectID string) ([]fakesystem.ProjectSkill, error) {
	rows, err := s.db.Query(ctx, projectSkillsQuery, projectID)
	if err != nil {
		return nil, fmt.Errorf("query project skills for project %s: %w", projectID, err)
	}
	defer rows.Close()

	skills := make([]fakesystem.ProjectSkill, 0)
	for rows.Next() {
		var skill fakesystem.ProjectSkill
		if err := rows.Scan(&skill.Name, &skill.Description, &skill.Content, &skill.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan project skill for project %s: %w", projectID, err)
		}
		skills = append(skills, skill)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read project skills for project %s: %w", projectID, err)
	}
	return skills, nil
}
