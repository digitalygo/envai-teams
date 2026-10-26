import { Suspense } from 'react';
import { ManagementShell } from '@/components/shell/management-shell';
import { TeamsView } from '@/components/teams/teams-view';

export default function TeamPage() {
  return (
    <ManagementShell>
      <Suspense fallback={null}>
        <TeamsView />
      </Suspense>
    </ManagementShell>
  );
}
