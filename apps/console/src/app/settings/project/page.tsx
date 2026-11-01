import { Suspense } from 'react';
import { FullStatus } from '@/components/full-status';
import { ManagementShell } from '@/components/shell/management-shell';
import { ProjectSettingsView } from '@/components/settings/project-settings-view';
import { messages } from '@/i18n/messages';

export default function ProjectSettingsPage() {
  return (
    <Suspense fallback={<FullStatus pending message={messages.common.status.loading} />}>
      <ManagementShell>
        <ProjectSettingsView />
      </ManagementShell>
    </Suspense>
  );
}
