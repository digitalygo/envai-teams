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
	var projects []fakesystem.ProjectSkill
	if resolver, ok := rt.resolver.(ProjectSkillResolver); ok {
		var err error
		projects, err = resolver.ProjectSkills(st.ctx, st.req.ProjectID)
		if err != nil {
			return fmt.Errorf("load project skills: %w", err)
		}
	}
	if len(projects) > 0 {
		filesystem, err := fakesystem.NewProjectSkillsFilesystem(st.fs, projects)
		if err != nil {
			return fmt.Errorf("validate project skills: %w", err)
		}
		st.fs = filesystem
	}
	if st.hasSkillReaders() {
		st.skillCatalog = collectSkillCatalog(st.ctx, st.fs, projects)
	}
	return nil
}
