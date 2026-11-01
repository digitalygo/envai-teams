import { Suspense } from 'react';
import { BillingView } from '@/components/billing/billing-view';
import { FullStatus } from '@/components/full-status';
import { ManagementShell } from '@/components/shell/management-shell';
import { messages } from '@/i18n/messages';

export default function CompanyBillingSettingsPage() {
  return (
    <Suspense fallback={<FullStatus pending message={messages.common.status.loading} />}>
      <ManagementShell projectScoped={false}>
        <BillingView />
      </ManagementShell>
    </Suspense>
  );
}
