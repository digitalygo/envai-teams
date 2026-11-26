import { AxiosError, AxiosHeaders, type AxiosAdapter, type AxiosResponse } from 'axios';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { apiClient } from '@/lib/api/client';
import { ApiError } from '@/lib/api/errors';
import {
  apiKeyCredentialProvider,
  testChatCredentialExpiration,
  testChatCredentialName,
} from '@/lib/test-chat/credentials';

const projectId = 'prj_provider_test';
const createdKey = {
  id: 'key_provider_000000000000001',
  project_id: projectId,
  created_by_user_id: 'usr_provider_test',
  name: testChatCredentialName,
  scopes: ['completions:write'],
  expires_at: '2026-10-28T11:27:54+01:00',
  revoked_at: null,
  created_at: '2026-10-28T10:27:54+01:00',
};
const rawToken = 'envai_sk_synthetic-provider-token-not-real';

let previousAdapter = apiClient.defaults.adapter;
let responseData: unknown;
let responseStatus: number;
let requests: {
  path: string;
  method: string;
  headers: AxiosHeaders;
  body: unknown;
}[];

beforeEach(() => {
  previousAdapter = apiClient.defaults.adapter;
  requests = [];
  responseData = { data: { ...createdKey, token: rawToken } };
  responseStatus = 201;
  const adapter: AxiosAdapter = async (config) => {
    requests.push({
      path: config.url ?? '',
      method: config.method ?? '',
      headers: AxiosHeaders.from(config.headers),
      body: typeof config.data === 'string' ? (JSON.parse(config.data) as unknown) : config.data,
    });
    const status = config.url === '/auth/csrf' ? 200 : responseStatus;
    const data =
      config.url === '/auth/csrf' ? { data: { csrf_token: 'csrf-fresh' } } : responseData;
    const response: AxiosResponse = {
      data,
      status,
      statusText: 'OK',
      headers: new AxiosHeaders(),
      config,
    };
    if (status < 200 || status >= 300) {
      throw new AxiosError(
        `Request failed with status code ${status}`,
        'ERR_BAD_RESPONSE',
        config,
        {},
        response,
      );
    }
    return response;
  };
  apiClient.defaults.adapter = adapter;
});

afterEach(() => {
  apiClient.defaults.adapter = previousAdapter;
});

describe('default test chat credential provider', () => {
  it('issues one identifiable 1h project credential with session CSRF and no bearer', async () => {
    const tokens: string[] = [];
    const metadata = await apiKeyCredentialProvider.issue({
      projectId,
      onToken: (token) => tokens.push(token),
    });
    expect(requests.map((request) => request.path)).toEqual(['/auth/csrf', '/api-keys']);
    const request = requests[1];
    expect(request?.method).toBe('post');
    expect(request?.headers.get('X-Envai-Project-Id')).toBe(projectId);
    expect(request?.headers.get('X-CSRF-TOKEN')).toBe('csrf-fresh');
    expect(request?.headers.has('Authorization')).toBe(false);
    expect(request?.body).toEqual({
      name: testChatCredentialName,
      expires_at: testChatCredentialExpiration,
    });
    expect(testChatCredentialExpiration).toBe('1h');
    expect(testChatCredentialName).toMatch(/test/i);
    expect(tokens).toEqual([rawToken]);
    expect(metadata).toEqual({
      keyId: createdKey.id,
      projectId: createdKey.project_id,
      expiresAt: createdKey.expires_at,
    });
    expect(metadata).not.toHaveProperty('token');
    expect(JSON.stringify(metadata)).not.toContain(rawToken);
  });

  it('fails closed when the created credential belongs to another project', async () => {
    responseData = { data: { ...createdKey, project_id: 'prj_other', token: rawToken } };
    await expect(
      apiKeyCredentialProvider.issue({ projectId, onToken: () => undefined }),
    ).rejects.toMatchObject({ kind: 'server' });
  });

  it('revokes exactly the owned key id in its own project scope with fresh CSRF', async () => {
    responseStatus = 204;
    responseData = undefined;
    await apiKeyCredentialProvider.revoke({ projectId, keyId: createdKey.id });
    expect(requests.map((request) => request.path)).toEqual([
      '/auth/csrf',
      `/api-keys/${createdKey.id}`,
    ]);
    const request = requests[1];
    expect(request?.method).toBe('delete');
    expect(request?.headers.get('X-Envai-Project-Id')).toBe(projectId);
    expect(request?.headers.get('X-CSRF-TOKEN')).toBe('csrf-fresh');
    expect(request?.headers.has('Authorization')).toBe(false);
  });

  it('propagates a sanitized control-plane failure from issuance', async () => {
    responseStatus = 500;
    responseData = { error: { type: 'server_error', message: 'raw backend detail' } };
    const tokens: string[] = [];
    const failure = apiKeyCredentialProvider.issue({
      projectId,
      onToken: (token) => tokens.push(token),
    });
    await expect(failure).rejects.toMatchObject({ kind: 'server', status: 500 });
    const caught = await failure.catch((error: unknown) => error);
    expect(caught).toBeInstanceOf(ApiError);
    const serialized = JSON.stringify(caught);
    expect(serialized).not.toContain('raw backend detail');
    expect(serialized).not.toContain(rawToken);
    expect(caught).not.toHaveProperty('response');
    expect(caught).not.toHaveProperty('token');
    expect(tokens).toEqual([]);
  });
});
