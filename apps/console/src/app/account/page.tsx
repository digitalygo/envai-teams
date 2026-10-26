import { Suspense } from 'react';
import { DashboardGate } from '@/components/dashboard/dashboard-gate';
import { FullStatus } from '@/components/full-status';
import { messages } from '@/i18n/messages';

export default function AccountPage() {
  return (
    <Suspense fallback={<FullStatus pending message={messages.common.status.loading} />}>
      <DashboardGate />
    </Suspense>
  );
}
