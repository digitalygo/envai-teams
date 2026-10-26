import { Suspense } from 'react';
import { ApiKeysView } from '@/components/apikeys/api-keys-view';
import { ManagementShell } from '@/components/shell/management-shell';

export default function ApiKeysPage() {
  return (
    <ManagementShell>
      <Suspense fallback={null}>
        <ApiKeysView />
      </Suspense>
    </ManagementShell>
  );
}
