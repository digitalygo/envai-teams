'use client';

import { useQuery } from '@tanstack/react-query';
import { useTranslations } from 'next-intl';
import { useSearchParams } from 'next/navigation';
import { ResourceErrorState, ResourceState } from '@/components/resource-state';
import { ProjectSkillEditorPage } from '@/components/skills/project-skill-editor';
import { ProjectSkillsList } from '@/components/skills/project-skills-list';
import { ApiError } from '@/lib/api/errors';
import { listProjectSkills, projectSkillsQueryKey } from '@/lib/skills/service';
import type { ProjectSkill } from '@/lib/skills/schemas';
import { useProjectContext } from '@/lib/tenancy/project-context';

export function ProjectSkillsView() {
  const t = useTranslations('skills');
  const context = useProjectContext();
  const searchParams = useSearchParams();
  const skillParam = searchParams.get('skill');
  const scope = context.scope;

  const listQuery = useQuery<ProjectSkill[], ApiError>({
    queryKey: scope !== null ? projectSkillsQueryKey(scope) : ['management', 'skills-view-idle'],
    queryFn: ({ signal }) => listProjectSkills({ projectId: scope?.projectId ?? '', signal }),
    enabled: scope !== null,
  });

  if (scope === null) {
    return null;
  }

  if (skillParam !== null) {
    return (
      <ProjectSkillEditorPage
        mode={skillParam === 'new' ? 'create' : 'edit'}
        skillId={skillParam === 'new' ? undefined : skillParam}
      />
    );
  }

  if (listQuery.isPending) {
    return <ResourceState variant="loading" title={t('list.loading')} />;
  }

  if (listQuery.isError && listQuery.error !== null) {
    return <ResourceErrorState error={listQuery.error} onRetry={() => void listQuery.refetch()} />;
  }

  return <ProjectSkillsList skills={listQuery.data ?? []} />;
}
