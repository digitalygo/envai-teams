import { Suspense } from 'react';
import { ProjectOverview } from '@/components/project-overview';
import { FullStatus } from '@/components/full-status';
import { ManagementShell } from '@/components/shell/management-shell';
import { messages } from '@/i18n/messages';

export default function DashboardPage() {
  return (
    <Suspense fallback={<FullStatus pending message={messages.common.status.loading} />}>
      <ManagementShell>
        <ProjectOverview />
      </ManagementShell>
    </Suspense>
  );
}
