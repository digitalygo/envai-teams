import { Suspense } from 'react';
import { ManagementShell } from '@/components/shell/management-shell';
import { WorkspaceManager } from '@/components/workspaces/workspace-manager';

export default function WorkspacePage() {
  return (
    <ManagementShell>
      <Suspense fallback={null}>
        <WorkspaceManager />
      </Suspense>
    </ManagementShell>
  );
}
