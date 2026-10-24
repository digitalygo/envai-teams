import { z } from 'zod';
import { ApiError } from '@/lib/api/errors';
import { mutateResource, readResource } from '@/lib/api/request';
import { chatSchema, type TestChat } from './schemas';

export type TestChatScope = {
  projectId: string;
  workspaceId: string;
  teamId: string;
  signal?: AbortSignal;
};

function belongsToScope(chat: TestChat, scope: TestChatScope): boolean {
  return (
    chat.project_id === scope.projectId &&
    chat.workspace_id === scope.workspaceId &&
    chat.team_id === scope.teamId
  );
}

export async function listTestChats(args: TestChatScope): Promise<TestChat[]> {
  const chats = await readResource({
    path: `/workspaces/${encodeURIComponent(args.workspaceId)}/chats`,
    projectId: args.projectId,
    signal: args.signal,
    schema: z.array(chatSchema),
    envelope: 'wrapped',
  });
  return chats.filter((chat) => belongsToScope(chat, args));
}

export async function createTestChat(args: TestChatScope): Promise<TestChat> {
  const chat = await mutateResource({
    method: 'post',
    path: `/workspaces/${encodeURIComponent(args.workspaceId)}/chats`,
    projectId: args.projectId,
    signal: args.signal,
    body: { team_id: args.teamId },
    schema: chatSchema,
    envelope: 'wrapped',
    expectedStatus: 201,
  });
  if (!belongsToScope(chat, args)) {
    throw new ApiError('server');
  }
  return chat;
}
