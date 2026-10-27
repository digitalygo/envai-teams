import { Suspense } from 'react';
import { ProjectSkillsView } from '@/components/skills/project-skills-view';
import { ManagementShell } from '@/components/shell/management-shell';

export default function SkillsPage() {
  return (
    <ManagementShell>
      <Suspense fallback={null}>
        <ProjectSkillsView />
      </Suspense>
    </ManagementShell>
  );
}
