'use client';

import { useManagementUser } from '@/components/shell/management-user';
import { TestChatView } from '@/components/test-chat/test-chat-view';

export default function TestChatPage() {
  const user = useManagementUser();
  return <TestChatView sessionIdentity={user.id} />;
}
