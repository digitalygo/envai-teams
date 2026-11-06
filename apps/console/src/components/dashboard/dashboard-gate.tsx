'use client';

import { DashboardView } from '@/components/dashboard/dashboard-view';
import { useManagementUser } from '@/components/shell/management-user';

export function DashboardGate() {
  const user = useManagementUser();
  return <DashboardView user={user} />;
}
