import { beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiError } from '@/lib/api/errors';
import { createApiKey, listApiKeys, revokeApiKey } from '@/lib/apikeys/service';
import { createMockApi, headerValue, type MockRoute } from './mock-api';
import { apiClient } from '@/lib/api/client';

const csrfRoute: MockRoute = {
  method: 'get',
  url: '/auth/csrf',
  status: 200,
  data: { data: { csrf_token: 'csrf-synthetic' } },
};

const syntheticToken = 'envai_sk_synthetic-service-test-token-not-real';

const keyMetadata = {
  id: 'key_01j5synthetic0000000000aa',
  project_id: 'prj_01j5abcdefghjkmnpqrstvwxyz',
  created_by_user_id: 'usr_01j5abcdefghjkmnpqrstvwxyz',
  name: 'ci-deploy',
  scopes: ['completions:write'],
  expires_at: '2026-11-22T09:00:00.000000Z',
  revoked_at: null,
  created_at: '2026-10-23T09:00:00.000000Z',
};

function setRoutes(routes: MockRoute[]) {
  const mock = createMockApi([csrfRoute, ...routes]);
  apiClient.defaults.adapter = mock.adapter;
  return mock;
}

beforeEach(() => {
  setRoutes([]);
});

describe('listApiKeys', () => {
  it('reads the nonpaginated wrapped list with the project header', async () => {
    const mock = setRoutes([
      {
        method: 'get',
        url: '/api-keys',
        status: 200,
        data: { data: [keyMetadata] },
      },
    ]);

    const items = await listApiKeys({ projectId: keyMetadata.project_id });

    expect(items).toEqual([keyMetadata]);
    const request = mock.requests.find((candidate) => candidate.url === '/api-keys');
    expect(request?.method).toBe('get');
    expect(headerValue(request?.headers ?? {}, 'X-Envai-Project-Id')).toBe(keyMetadata.project_id);
    expect(headerValue(request?.headers ?? {}, 'authorization')).toBeUndefined();
    expect(headerValue(request?.headers ?? {}, 'X-CSRF-TOKEN')).toBeUndefined();
    expect(request?.params).toEqual({});
  });

  it('returns an empty list without page params', async () => {
    setRoutes([{ method: 'get', url: '/api-keys', status: 200, data: { data: [] } }]);

    await expect(listApiKeys({ projectId: keyMetadata.project_id })).resolves.toEqual([]);
  });

  it('rejects a list that reports another project', async () => {
    setRoutes([
      {
        method: 'get',
        url: '/api-keys',
        status: 200,
        data: {
          data: [
            keyMetadata,
            {
              ...keyMetadata,
              id: 'key_01j5synthetic0000000000ab',
              project_id: 'prj_foreign000000000000000000',
            },
          ],
        },
      },
    ]);

    await expect(listApiKeys({ projectId: keyMetadata.project_id })).rejects.toMatchObject({
      kind: 'server',
    });
  });

  it('maps transport failures to typed api errors', async () => {
    setRoutes([{ method: 'get', url: '/api-keys', status: 401, data: {} }]);
    await expect(listApiKeys({ projectId: keyMetadata.project_id })).rejects.toMatchObject({
      kind: 'unauthenticated',
    });

    setRoutes([{ method: 'get', url: '/api-keys', status: 403, data: {} }]);
    await expect(listApiKeys({ projectId: keyMetadata.project_id })).rejects.toMatchObject({
      kind: 'forbidden',
    });

    setRoutes([{ method: 'get', url: '/api-keys', status: 500, data: {} }]);
    await expect(listApiKeys({ projectId: keyMetadata.project_id })).rejects.toMatchObject({
      kind: 'server',
    });
  });
});

describe('createApiKey', () => {
  it('posts the contract body with csrf and project headers and delivers the token once', async () => {
    const onToken = vi.fn();
    const mock = setRoutes([
      {
        method: 'post',
        url: '/api-keys',
        status: 201,
        data: { data: { ...keyMetadata, token: syntheticToken } },
      },
    ]);

    const metadata = await createApiKey({
      projectId: keyMetadata.project_id,
      body: { name: 'ci-deploy', expires_at: '90d' },
      onToken,
    });

    expect(metadata).toEqual(keyMetadata);
    expect(metadata).not.toHaveProperty('token');
    expect(onToken).toHaveBeenCalledTimes(1);
    expect(onToken).toHaveBeenCalledWith(syntheticToken);

    const request = mock.requests.find((candidate) => candidate.method === 'post');
    expect(request?.url).toBe('/api-keys');
    expect(headerValue(request?.headers ?? {}, 'X-Envai-Project-Id')).toBe(keyMetadata.project_id);
    expect(headerValue(request?.headers ?? {}, 'X-CSRF-TOKEN')).toBe('csrf-synthetic');
    expect(headerValue(request?.headers ?? {}, 'authorization')).toBeUndefined();
    expect(request?.data).toEqual({ name: 'ci-deploy', expires_at: '90d' });
  });

  it('posts the optional spend_limit in the create body unchanged', async () => {
    const onToken = vi.fn();
    const mock = setRoutes([
      {
        method: 'post',
        url: '/api-keys',
        status: 201,
        data: { data: { ...keyMetadata, token: syntheticToken } },
      },
    ]);
    const spend_limit = {
      amount: '0.000000000000',
      reset: {
        unit: 'week' as const,
        every: 2,
        anchor_at: '2026-11-01T09:00:00Z',
        timezone: 'Europe/Rome',
      },
    };

    await createApiKey({
      projectId: keyMetadata.project_id,
      body: { name: 'ci-deploy', expires_at: '90d', spend_limit },
      onToken,
    });

    const request = mock.requests.find((candidate) => candidate.method === 'post');
    expect(request?.data).toEqual({
      name: 'ci-deploy',
      expires_at: '90d',
      spend_limit,
    });
  });

  it('never exposes the token when the created key reports another project', async () => {
    const onToken = vi.fn();
    setRoutes([
      {
        method: 'post',
        url: '/api-keys',
        status: 201,
        data: {
          data: {
            ...keyMetadata,
            project_id: 'prj_foreign000000000000000000',
            token: syntheticToken,
          },
        },
      },
    ]);

    await expect(
      createApiKey({
        projectId: keyMetadata.project_id,
        body: { name: 'ci-deploy', expires_at: '30d' },
        onToken,
      }),
    ).rejects.toMatchObject({ kind: 'server' });
    expect(onToken).not.toHaveBeenCalled();
  });

  it('maps validation failures to the typed validation error', async () => {
    setRoutes([
      {
        method: 'post',
        url: '/api-keys',
        status: 422,
        data: {
          error: {
            type: 'validation_error',
            message: 'invalid',
            details: { name: ['Il nome è obbligatorio.'] },
          },
        },
      },
    ]);

    const failure = await createApiKey({
      projectId: keyMetadata.project_id,
      body: { name: '', expires_at: '30d' },
      onToken: vi.fn(),
    }).catch((error: unknown) => error);

    expect(failure).toBeInstanceOf(ApiError);
    expect((failure as ApiError).kind).toBe('validation');
    expect((failure as ApiError).fields.name).toEqual(['Il nome è obbligatorio.']);
  });
});

describe('revokeApiKey', () => {
  it('deletes the encoded key path with csrf and project headers', async () => {
    const mock = setRoutes([
      { method: 'delete', url: '/api-keys/key_01j5synthetic0000000000aa', status: 204 },
    ]);

    await expect(
      revokeApiKey({
        projectId: keyMetadata.project_id,
        keyId: 'key_01j5synthetic0000000000aa',
      }),
    ).resolves.toBeUndefined();

    const request = mock.requests.find((candidate) => candidate.method === 'delete');
    expect(request?.url).toBe('/api-keys/key_01j5synthetic0000000000aa');
    expect(headerValue(request?.headers ?? {}, 'X-Envai-Project-Id')).toBe(keyMetadata.project_id);
    expect(headerValue(request?.headers ?? {}, 'X-CSRF-TOKEN')).toBe('csrf-synthetic');
  });

  it('encodes unsafe key ids in the path', async () => {
    const mock = setRoutes([{ method: 'delete', url: '/api-keys/key_1%2F2', status: 204 }]);

    await revokeApiKey({ projectId: keyMetadata.project_id, keyId: 'key_1/2' });

    const request = mock.requests.find((candidate) => candidate.method === 'delete');
    expect(request?.url).toBe('/api-keys/key_1%2F2');
  });

  it('maps a failing revoke to a typed error', async () => {
    setRoutes([
      { method: 'delete', url: '/api-keys/key_01j5synthetic0000000000aa', status: 503, data: {} },
    ]);

    await expect(
      revokeApiKey({
        projectId: keyMetadata.project_id,
        keyId: 'key_01j5synthetic0000000000aa',
      }),
    ).rejects.toMatchObject({ kind: 'unavailable' });
  });

  it('rejects a 200 empty body instead of marking the key revoked', async () => {
    setRoutes([{ method: 'delete', url: '/api-keys/key_01j5synthetic0000000000aa', status: 200 }]);

    await expect(
      revokeApiKey({
        projectId: keyMetadata.project_id,
        keyId: 'key_01j5synthetic0000000000aa',
      }),
    ).rejects.toMatchObject({ kind: 'server', status: 200 });
  });

  it('rejects a 200 payload that the void schema would otherwise accept', async () => {
    setRoutes([
      { method: 'delete', url: '/api-keys/key_01j5synthetic0000000000aa', status: 200, data: {} },
    ]);

    await expect(
      revokeApiKey({
        projectId: keyMetadata.project_id,
        keyId: 'key_01j5synthetic0000000000aa',
      }),
    ).rejects.toMatchObject({ kind: 'server', status: 200 });
  });
});
