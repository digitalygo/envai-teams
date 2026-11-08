import { afterEach, describe, expect, it } from 'vitest';
import { z } from 'zod';
import { apiClient } from '@/lib/api/client';
import {
  laravelPageSchema,
  mutateResource,
  projectScopeHeader,
  readResource,
} from '@/lib/api/request';
import { setTenancyMock } from './helpers';
import { createMockApi, headerValue, type MockRoute } from './mock-api';

const widgetSchema = z.object({ id: z.string(), name: z.string() });

function useRoutes(routes: MockRoute[]) {
  const { adapter, requests } = createMockApi(routes);
  apiClient.defaults.adapter = adapter;
  return { requests };
}

afterEach(() => {
  setTenancyMock();
});

describe('readResource', () => {
  it('reads models wrapped in a laravel data envelope', async () => {
    useRoutes([
      {
        method: 'get',
        url: '/widgets/w1',
        status: 200,
        data: { data: { id: 'w1', name: 'Widget' } },
      },
    ]);

    await expect(readResource({ path: '/widgets/w1', schema: widgetSchema })).resolves.toEqual({
      id: 'w1',
      name: 'Widget',
    });
  });

  it('reads unwrapped models when the response has no data envelope', async () => {
    useRoutes([
      { method: 'get', url: '/widgets/w1', status: 200, data: { id: 'w1', name: 'Widget' } },
    ]);

    await expect(readResource({ path: '/widgets/w1', schema: widgetSchema })).resolves.toEqual({
      id: 'w1',
      name: 'Widget',
    });
  });

  it('parses raw responses when the envelope is declared raw', async () => {
    const rawSchema = z.object({ data: widgetSchema });
    useRoutes([
      {
        method: 'get',
        url: '/widgets/w1',
        status: 200,
        data: { data: { id: 'w1', name: 'Widget' } },
      },
    ]);

    await expect(
      readResource({ path: '/widgets/w1', schema: rawSchema, envelope: 'raw' }),
    ).resolves.toEqual({ data: { id: 'w1', name: 'Widget' } });
  });

  it('sends the project scope header only for scoped reads', async () => {
    const { requests } = useRoutes([
      { method: 'get', url: '/widgets', status: 200, data: { data: { id: 'w1', name: 'A' } } },
      { method: 'get', url: '/widgets', status: 200, data: { data: { id: 'w2', name: 'B' } } },
    ]);

    await readResource({ path: '/widgets', schema: widgetSchema, projectId: 'prj_1' });
    await readResource({ path: '/widgets', schema: widgetSchema });

    expect(headerValue(requests[0]?.headers ?? {}, projectScopeHeader)).toBe('prj_1');
    expect(headerValue(requests[1]?.headers ?? {}, projectScopeHeader)).toBeUndefined();
  });

  it('forwards query params and abort signals', async () => {
    const { requests } = useRoutes([
      { method: 'get', url: '/widgets', status: 200, data: { data: { id: 'w1', name: 'A' } } },
      { method: 'get', url: '/widgets', status: 200, data: { data: { id: 'w2', name: 'B' } } },
    ]);

    await readResource({
      path: '/widgets',
      schema: widgetSchema,
      params: { page: 2, per_page: 100 },
    });
    expect(requests[0]?.params).toEqual({ page: 2, per_page: 100 });

    const controller = new AbortController();
    controller.abort();
    const pending = readResource({
      path: '/widgets',
      schema: widgetSchema,
      signal: controller.signal,
    });
    await expect(pending).rejects.toMatchObject({ kind: 'network' });
  });

  it('rejects payloads that do not match the schema as server errors', async () => {
    useRoutes([{ method: 'get', url: '/widgets/w1', status: 200, data: { data: { id: 1 } } }]);

    await expect(readResource({ path: '/widgets/w1', schema: widgetSchema })).rejects.toMatchObject(
      {
        kind: 'server',
      },
    );
  });

  it('maps api failures to typed errors', async () => {
    useRoutes([
      {
        method: 'get',
        url: '/widgets/w1',
        status: 404,
        data: { error: { type: 'not_found', message: 'missing' } },
      },
    ]);

    await expect(readResource({ path: '/widgets/w1', schema: widgetSchema })).rejects.toMatchObject(
      {
        kind: 'notFound',
        status: 404,
      },
    );
  });
});

describe('mutateResource', () => {
  it('fetches a fresh csrf token for every mutation', async () => {
    const { requests } = useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: { data: { csrf_token: 'csrf-1' } } },
      {
        method: 'post',
        url: '/widgets',
        status: 201,
        data: { data: { id: 'w1', name: 'Widget' } },
      },
      { method: 'get', url: '/auth/csrf', status: 200, data: { data: { csrf_token: 'csrf-2' } } },
      {
        method: 'put',
        url: '/widgets/w1',
        status: 200,
        data: { data: { id: 'w1', name: 'Renamed' } },
      },
    ]);

    await expect(
      mutateResource({
        method: 'post',
        path: '/widgets',
        schema: widgetSchema,
        body: { name: 'Widget' },
      }),
    ).resolves.toEqual({ id: 'w1', name: 'Widget' });
    await expect(
      mutateResource({
        method: 'put',
        path: '/widgets/w1',
        schema: widgetSchema,
        body: { name: 'Renamed' },
      }),
    ).resolves.toEqual({ id: 'w1', name: 'Renamed' });

    expect(requests.map((request) => request.url)).toEqual([
      '/auth/csrf',
      '/widgets',
      '/auth/csrf',
      '/widgets/w1',
    ]);
    expect(headerValue(requests[1]?.headers ?? {}, 'x-csrf-token')).toBe('csrf-1');
    expect(headerValue(requests[3]?.headers ?? {}, 'x-csrf-token')).toBe('csrf-2');
    expect(requests[1]?.data).toEqual({ name: 'Widget' });
    expect(requests[3]?.data).toEqual({ name: 'Renamed' });
  });

  it('sends the project scope header on scoped mutations', async () => {
    const { requests } = useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: { data: { csrf_token: 'csrf-1' } } },
      {
        method: 'post',
        url: '/widgets',
        status: 201,
        data: { data: { id: 'w1', name: 'Widget' } },
      },
    ]);

    await mutateResource({
      method: 'post',
      path: '/widgets',
      schema: widgetSchema,
      projectId: 'prj_9',
    });

    expect(headerValue(requests[1]?.headers ?? {}, projectScopeHeader)).toBe('prj_9');
  });

  it('resolves empty responses against a void schema', async () => {
    useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: { data: { csrf_token: 'csrf-1' } } },
      { method: 'delete', url: '/widgets/w1', status: 204 },
    ]);

    await expect(
      mutateResource({ method: 'delete', path: '/widgets/w1', schema: z.void() }),
    ).resolves.toBeUndefined();
  });

  it('rejects a mutation whose status differs from the expected one', async () => {
    useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: { data: { csrf_token: 'csrf-1' } } },
      { method: 'delete', url: '/widgets/w1', status: 200, data: null },
    ]);

    await expect(
      mutateResource({
        method: 'delete',
        path: '/widgets/w1',
        schema: z.void(),
        expectedStatus: 204,
      }),
    ).rejects.toMatchObject({ kind: 'server', status: 200 });
  });

  it('resolves a mutation that meets the expected status', async () => {
    useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: { data: { csrf_token: 'csrf-1' } } },
      { method: 'delete', url: '/widgets/w1', status: 204 },
    ]);

    await expect(
      mutateResource({
        method: 'delete',
        path: '/widgets/w1',
        schema: z.void(),
        expectedStatus: 204,
      }),
    ).resolves.toBeUndefined();
  });

  it('keeps accepting an empty 200 body when no expected status is requested', async () => {
    useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: { data: { csrf_token: 'csrf-1' } } },
      { method: 'delete', url: '/widgets/w1', status: 200, data: null },
    ]);

    await expect(
      mutateResource({ method: 'delete', path: '/widgets/w1', schema: z.undefined() }),
    ).resolves.toBeUndefined();
  });

  it('keeps the security logic out of the payload and maps failures', async () => {
    useRoutes([
      {
        method: 'get',
        url: '/auth/csrf',
        status: 200,
        data: { data: { csrf_token: 'csrf-secret' } },
      },
      {
        method: 'post',
        url: '/widgets',
        status: 419,
        data: { error: { type: 'csrf_token_mismatch' } },
      },
    ]);

    const failure = await mutateResource({
      method: 'post',
      path: '/widgets',
      schema: widgetSchema,
      body: { name: 'Widget' },
    }).catch((error: unknown) => error);

    expect(failure).toMatchObject({ kind: 'csrf', status: 419 });
    expect(JSON.stringify(failure)).not.toContain('csrf-secret');
  });
});

describe('laravelPageSchema', () => {
  it('parses paginated collections with their meta', () => {
    const pageSchema = laravelPageSchema(widgetSchema);

    expect(
      pageSchema.parse({
        data: [{ id: 'w1', name: 'Widget' }],
        links: { first: '/widgets?page=1' },
        meta: { current_page: 1, from: 1, last_page: 3, per_page: 100, to: 1, total: 250 },
      }),
    ).toEqual({
      data: [{ id: 'w1', name: 'Widget' }],
      meta: { current_page: 1, last_page: 3, per_page: 100, total: 250 },
    });
  });
});
