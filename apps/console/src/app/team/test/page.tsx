'use client';

import { Suspense } from 'react';
import { ManagementShell } from '@/components/shell/management-shell';
import { TestChatView } from '@/components/test-chat/test-chat-view';

export default function TestChatPage() {
  return (
    <ManagementShell>
      {(user) => (
        <Suspense fallback={null}>
          <TestChatView sessionIdentity={user.id} />
        </Suspense>
      )}
    </ManagementShell>
  );
}
