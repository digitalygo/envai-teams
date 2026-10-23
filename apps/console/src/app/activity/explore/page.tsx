import { Suspense } from 'react';
import { ActivityView } from '@/components/activity/activity-view';
import { FullStatus } from '@/components/full-status';
import { ManagementShell } from '@/components/shell/management-shell';
import { messages } from '@/i18n/messages';

export default function ActivityExplorePage() {
  return (
    <Suspense fallback={<FullStatus pending message={messages.common.status.loading} />}>
      <ManagementShell>
        <ActivityView mode="explore" />
      </ManagementShell>
    </Suspense>
  );
}
