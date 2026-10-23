import { Suspense } from 'react';
import { AgentsView } from '@/components/agents/agents-view';
import { ManagementShell } from '@/components/shell/management-shell';

export default function AgentsPage() {
  return (
    <ManagementShell>
      <Suspense fallback={null}>
        <AgentsView />
      </Suspense>
    </ManagementShell>
  );
}
