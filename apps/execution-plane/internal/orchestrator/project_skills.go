package orchestrator

import (
	"context"
	"fmt"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
)

type ProjectSkillResolver interface {
	ProjectSkills(ctx context.Context, projectID string) ([]fakesystem.ProjectSkill, error)
}

func (rt *Runtime) loadProjectSkills(st *turnState) error {
	resolver, ok := rt.resolver.(ProjectSkillResolver)
	if !ok {
		return nil
	}
	skills, err := resolver.ProjectSkills(st.ctx, st.req.ProjectID)
	if err != nil {
		return fmt.Errorf("load project skills: %w", err)
	}
	if len(skills) == 0 {
		return nil
	}
	filesystem, err := fakesystem.NewProjectSkillsFilesystem(st.fs, skills)
	if err != nil {
		return fmt.Errorf("validate project skills: %w", err)
	}
	st.fs = filesystem
	return nil
}
