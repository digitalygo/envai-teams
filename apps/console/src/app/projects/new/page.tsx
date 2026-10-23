import { Suspense } from 'react';
import { FullStatus } from '@/components/full-status';
import { ProjectCreateView } from '@/components/projects/project-create-view';
import { ManagementShell } from '@/components/shell/management-shell';
import { messages } from '@/i18n/messages';

export default function ProjectCreatePage() {
  return (
    <Suspense fallback={<FullStatus pending message={messages.common.status.loading} />}>
      <ManagementShell projectScoped={false}>
        <ProjectCreateView />
      </ManagementShell>
    </Suspense>
  );
}
