'use client';

import { DashboardView } from '@/components/dashboard/dashboard-view';
import { ManagementShell } from '@/components/shell/management-shell';

export function DashboardGate() {
  return (
    <ManagementShell projectScoped={false}>
      {(user) => <DashboardView user={user} />}
    </ManagementShell>
  );
}
