import { Suspense } from 'react';
import { EventsView } from '@/components/activity/events-view';
import { FullStatus } from '@/components/full-status';
import { ManagementShell } from '@/components/shell/management-shell';
import { messages } from '@/i18n/messages';

export default function EventsPage() {
  return (
    <Suspense fallback={<FullStatus pending message={messages.common.status.loading} />}>
      <ManagementShell>
        <EventsView />
      </ManagementShell>
    </Suspense>
  );
}
