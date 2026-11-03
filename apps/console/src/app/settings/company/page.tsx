'use client';

import { Suspense } from 'react';
import { CompanySettingsView } from '@/components/settings/company-settings/company-settings-view';
import { FullStatus } from '@/components/full-status';
import { ManagementShell } from '@/components/shell/management-shell';
import { messages } from '@/i18n/messages';

export default function CompanySettingsPage() {
  return (
    <Suspense fallback={<FullStatus pending message={messages.common.status.loading} />}>
      <ManagementShell projectScoped={false}>
        {(user) => <CompanySettingsView user={user} />}
      </ManagementShell>
    </Suspense>
  );
}
