import { Suspense } from 'react';
import { BillingBookmarkRedirect } from '@/components/settings/billing-bookmark-redirect';
import { FullStatus } from '@/components/full-status';
import { ManagementShell } from '@/components/shell/management-shell';
import { messages } from '@/i18n/messages';

export default function BillingPage() {
  return (
    <Suspense fallback={<FullStatus pending message={messages.common.status.loading} />}>
      <ManagementShell projectScoped={false}>
        <BillingBookmarkRedirect />
      </ManagementShell>
    </Suspense>
  );
}
