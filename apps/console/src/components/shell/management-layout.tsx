'use client';

import { Suspense, type ReactNode } from 'react';
import { usePathname } from 'next/navigation';
import { FullStatus } from '@/components/full-status';
import { ManagementShell } from '@/components/shell/management-shell';
import { messages } from '@/i18n/messages';
import { isProjectScopedPath } from '@/lib/navigation/console-paths';

export function ManagementLayout({ children }: { children: ReactNode }) {
  const pathname = usePathname();
  return (
    <Suspense fallback={<FullStatus pending message={messages.common.status.loading} />}>
      <ManagementShell projectScoped={isProjectScopedPath(pathname)}>{children}</ManagementShell>
    </Suspense>
  );
}
