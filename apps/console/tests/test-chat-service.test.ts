import { AxiosHeaders, type AxiosAdapter } from 'axios';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { apiClient } from '@/lib/api/client';
import { createTestChat, listTestChats } from '@/lib/test-chat/service';

const scope = { projectId: 'project-a', workspaceId: 'workspace/a', teamId: 'team-a' };
const chat = {
  id: 'chat-a',
  project_id: scope.projectId,
  workspace_id: scope.workspaceId,
  team_id: scope.teamId,
  title: null,
  created_at: '2026-10-24T10:00:00Z',
  updated_at: '2026-10-24T10:00:00Z',
  created_by_user_id: 'user-a',
};
let previousAdapter = apiClient.defaults.adapter;
let responseData: unknown;
let responseStatus: number;
let requests: {
  path: string;
  method: string;
  headers: AxiosHeaders;
  body: unknown;
  signal: unknown;
}[];

beforeEach(() => {
  previousAdapter = apiClient.defaults.adapter;
  requests = [];
  responseData = { data: chat };
  responseStatus = 201;
  const adapter: AxiosAdapter = async (config) => {
    requests.push({
      path: config.url ?? '',
      method: config.method ?? '',
      headers: AxiosHeaders.from(config.headers),
      body: typeof config.data === 'string' ? (JSON.parse(config.data) as unknown) : config.data,
      signal: config.signal,
    });
    return {
      data: config.url === '/auth/csrf' ? { data: { csrf_token: 'csrf-fresh' } } : responseData,
      status: config.url === '/auth/csrf' ? 200 : responseStatus,
      statusText: 'OK',
      headers: new AxiosHeaders(),
      config,
    };
  };
  apiClient.defaults.adapter = adapter;
});

afterEach(() => {
  apiClient.defaults.adapter = previousAdapter;
});

describe('test chat control-plane service', () => {
  it('creates only the explicitly selected team in its scoped workspace using fresh session CSRF', async () => {
    const signal = new AbortController().signal;
    const result = await createTestChat({ ...scope, signal });
    expect(requests.map((request) => request.path)).toEqual([
      '/auth/csrf',
      '/workspaces/workspace%2Fa/chats',
    ]);
    const request = requests[1];
    expect(request?.method).toBe('post');
    expect(request?.headers.get('X-Envai-Project-Id')).toBe(scope.projectId);
    expect(request?.headers.get('X-CSRF-TOKEN')).toBe('csrf-fresh');
    expect(request?.headers.has('Authorization')).toBe(false);
    expect(request?.body).toEqual({ team_id: scope.teamId });
    expect(request?.signal).toBe(signal);
    expect(result).not.toHaveProperty('created_by_user_id');
    expect(result).not.toHaveProperty('messages');
  });

  it('filters chat metadata by exact project, workspace and immutable team without manufacturing history', async () => {
    responseStatus = 200;
    responseData = {
      data: [
        chat,
        { ...chat, id: 'other-project', project_id: 'other' },
        { ...chat, id: 'other-workspace', workspace_id: 'other' },
        { ...chat, id: 'other-team', team_id: 'other' },
      ],
    };
    expect(await listTestChats(scope)).toEqual([expect.objectContaining({ id: chat.id })]);
    expect(requests).toHaveLength(1);
    expect(requests[0]?.headers.get('X-Envai-Project-Id')).toBe(scope.projectId);
  });

  it.each(['project_id', 'workspace_id', 'team_id'])(
    'fails closed on a created chat with a mismatched %s',
    async (field) => {
      responseData = { data: { ...chat, [field]: 'other' } };
      await expect(createTestChat(scope)).rejects.toMatchObject({ kind: 'server' });
    },
  );

  it('requires an actual creation acknowledgment and valid wrapped metadata', async () => {
    responseStatus = 200;
    await expect(createTestChat(scope)).rejects.toMatchObject({ kind: 'server', status: 200 });
    responseData = { data: [{ id: 'incomplete' }] };
    await expect(listTestChats(scope)).rejects.toMatchObject({ kind: 'server' });
  });
});
