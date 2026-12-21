import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { apiClient } from '@/lib/api/client';
import {
  activityLogPageSize,
  activityLogsQueryKey,
  activityUsageQueryKey,
  emptyActivityLogFilters,
  getActivityLogs,
  getActivityUsage,
  type ActivityLogFilters,
  type ActivityWindow,
} from '@/lib/activity/service';
import type { LaravelPage, LaravelPageMeta } from '@/lib/api/request';
import type { UsageReportDay } from '@/lib/overview/schemas';
import { createMockApi, headerValue } from './mock-api';
import { setTenancyMock, testCompany, testProject } from './helpers';
import { logEntry, usageDay } from './overview-fixtures';

const window: ActivityWindow = { from: '2026-10-23', to: '2026-10-23' };
const filters: ActivityLogFilters = emptyActivityLogFilters();
const scope = { companyId: testCompany.id, projectId: testProject.id };

function usagePage(
  data: UsageReportDay[] = [usageDay({ date: window.from })],
  meta: Partial<LaravelPageMeta> = {},
): LaravelPage<UsageReportDay> {
  return {
    data,
    meta: { current_page: 1, last_page: 1, per_page: 200, total: data.length, ...meta },
  };
}

function mockUsage(data: unknown, status = 200, projectId = testProject.id) {
  const mock = createMockApi([
    { method: 'get', url: `/projects/${encodeURIComponent(projectId)}/usage`, status, data },
  ]);
  apiClient.defaults.adapter = mock.adapter;
  return mock;
}

beforeEach(() => {
  setTenancyMock();
});

afterEach(() => {
  vi.restoreAllMocks();
});

describe('activity report query keys', () => {
  it('namespaces usage by company, project and exact calendar window', () => {
    const key = activityUsageQueryKey(scope, window);
    expect(key).toEqual([
      'management',
      testCompany.id,
      testProject.id,
      'activity',
      'usage',
      window.from,
      window.to,
    ]);
    expect(activityUsageQueryKey({ ...scope, companyId: 'other-company' }, window)).not.toEqual(
      key,
    );
    expect(activityUsageQueryKey({ ...scope, projectId: 'other-project' }, window)).not.toEqual(
      key,
    );
    expect(activityUsageQueryKey(scope, { ...window, from: '2026-10-22' })).not.toEqual(key);
    expect(activityUsageQueryKey(scope, { ...window, to: '2026-10-24' })).not.toEqual(key);
  });

  it('isolates log pages and every filter from usage and other projects', () => {
    const key = activityLogsQueryKey(scope, window, filters, 1);
    expect(key).toEqual([
      'management',
      testCompany.id,
      testProject.id,
      'activity',
      'logs',
      window.from,
      window.to,
      '[]',
      '[]',
      '[]',
      '',
      '1',
    ]);
    expect(key).not.toEqual(activityUsageQueryKey(scope, window));
    expect(activityLogsQueryKey(scope, window, filters, 2)).not.toEqual(key);
    expect(
      activityLogsQueryKey(scope, window, { ...filters, types: ['turn.completed'] }, 1),
    ).not.toEqual(key);
    expect(
      activityLogsQueryKey(scope, window, { ...filters, workspaceIds: ['wsp-b'] }, 1),
    ).not.toEqual(key);
    expect(
      activityLogsQueryKey(scope, window, { ...filters, apiKeyIds: ['key-b'] }, 1),
    ).not.toEqual(key);
    expect(activityLogsQueryKey(scope, window, { ...filters, chatId: 'chat-b' }, 1)).not.toEqual(
      key,
    );
    expect(activityLogsQueryKey({ ...scope, projectId: 'other' }, window, filters, 1)).not.toEqual(
      key,
    );
    expect(activityLogsQueryKey({ ...scope, companyId: 'other' }, window, filters, 1)).not.toEqual(
      key,
    );
    expect(activityLogsQueryKey(scope, { ...window, from: '2026-10-22' }, filters, 1)).not.toEqual(
      key,
    );
    expect(activityLogsQueryKey(scope, { ...window, to: '2026-10-24' }, filters, 1)).not.toEqual(
      key,
    );
  });

  it('canonicalizes selections so equivalent filters share one stable cache key', () => {
    const canonical = activityLogsQueryKey(
      scope,
      window,
      {
        types: ['beta', 'alpha', 'alpha'],
        workspaceIds: ['wsp-b', 'wsp-a'],
        apiKeyIds: ['key-a'],
        chatId: 'chat-a',
      },
      1,
    );
    const reordered = activityLogsQueryKey(
      scope,
      window,
      {
        types: ['alpha', 'beta'],
        workspaceIds: ['wsp-a', 'wsp-b'],
        apiKeyIds: [' key-a '],
        chatId: ' chat-a ',
      },
      1,
    );
    expect(canonical).toEqual(reordered);
  });

  it('isolates API-key reports while preserving the unfiltered usage cache key', () => {
    const unfiltered = activityUsageQueryKey(scope, window);
    const filtered = activityUsageQueryKey(scope, window, 'key-a');
    expect(activityUsageQueryKey(scope, window, '')).toEqual(unfiltered);
    expect(filtered).toEqual([...unfiltered, 'key-a']);
    expect(activityUsageQueryKey(scope, window, 'key-b')).not.toEqual(filtered);
    expect(
      activityUsageQueryKey({ ...scope, companyId: 'other-company' }, window, 'key-a'),
    ).not.toEqual(filtered);
    expect(
      activityUsageQueryKey({ ...scope, projectId: 'other-project' }, window, 'key-a'),
    ).not.toEqual(filtered);
    expect(activityUsageQueryKey(scope, { ...window, from: '2026-10-22' }, 'key-a')).not.toEqual(
      filtered,
    );
    expect(activityUsageQueryKey(scope, { ...window, to: '2026-10-24' }, 'key-a')).not.toEqual(
      filtered,
    );
  });
});

describe('activity usage service', () => {
  it('gets a complete period with 200 rows per page, project scope and cancellation', async () => {
    const projectId = 'project /?#&';
    const page = usagePage();
    const mock = mockUsage(page, 200, projectId);
    const get = vi.spyOn(apiClient, 'get');
    const signal = new AbortController().signal;

    await expect(getActivityUsage({ projectId, window, signal })).resolves.toEqual(page.data);

    expect(mock.requests).toHaveLength(1);
    expect(mock.requests[0]?.method).toBe('get');
    expect(mock.requests[0]?.url).toBe('/projects/project%20%2F%3F%23%26/usage');
    expect(mock.requests[0]?.params).toEqual({ from: window.from, to: window.to, per_page: 200 });
    expect(headerValue(mock.requests[0]?.headers ?? {}, 'x-envai-project-id')).toBe(projectId);
    expect(get).toHaveBeenCalledWith(
      '/projects/project%20%2F%3F%23%26/usage',
      expect.objectContaining({ signal }),
    );
  });

  it('accepts all 90 inclusive UTC days including zero-filled rows', async () => {
    const reportWindow = { from: '2026-01-01', to: '2026-03-31' };
    const days = Array.from({ length: 90 }, (_, index) =>
      usageDay({ date: new Date(Date.UTC(2026, 0, index + 1)).toISOString().slice(0, 10) }),
    );
    mockUsage(usagePage(days));

    await expect(
      getActivityUsage({ projectId: testProject.id, window: reportWindow }),
    ).resolves.toEqual(days);
  });

  it('loads all 365 days across two pages before returning data', async () => {
    const reportWindow = { from: '2026-01-01', to: '2026-12-31' };
    const days = Array.from({ length: 365 }, (_, index) =>
      usageDay({ date: new Date(Date.UTC(2026, 0, index + 1)).toISOString().slice(0, 10) }),
    );
    const mock = createMockApi(
      [days.slice(0, 200), days.slice(200)].map((rows, index) => ({
        method: 'get' as const,
        url: `/projects/${testProject.id}/usage`,
        status: 200,
        data: usagePage(rows, { current_page: index + 1, last_page: 2, total: 365 }),
      })),
    );
    apiClient.defaults.adapter = mock.adapter;

    await expect(
      getActivityUsage({ projectId: testProject.id, window: reportWindow, apiKeyId: 'key-a' }),
    ).resolves.toEqual(days);
    expect(mock.requests[1]?.params).toEqual({
      ...reportWindow,
      per_page: 200,
      page: 2,
      api_key_id: 'key-a',
    });
  });

  it('sends an optional API-key filter without mixing project scope or cancellation signals', async () => {
    const page = usagePage();
    const mock = createMockApi(
      Array.from({ length: 3 }, () => ({
        method: 'get' as const,
        url: `/projects/${testProject.id}/usage`,
        status: 200,
        data: page,
      })),
    );
    apiClient.defaults.adapter = mock.adapter;
    const get = vi.spyOn(apiClient, 'get');
    const firstSignal = new AbortController().signal;
    const secondSignal = new AbortController().signal;
    const firstKey = 'key /?#&';

    await expect(
      getActivityUsage({
        projectId: testProject.id,
        window,
        apiKeyId: firstKey,
        signal: firstSignal,
      }),
    ).resolves.toEqual(page.data);
    await expect(
      getActivityUsage({
        projectId: testProject.id,
        window,
        apiKeyId: 'key-b',
        signal: secondSignal,
      }),
    ).resolves.toEqual(page.data);
    await getActivityUsage({ projectId: testProject.id, window, apiKeyId: '' });

    expect(mock.requests).toHaveLength(3);
    expect(mock.requests.map((request) => request.params)).toEqual([
      { from: window.from, to: window.to, per_page: 200, api_key_id: firstKey },
      { from: window.from, to: window.to, per_page: 200, api_key_id: 'key-b' },
      { from: window.from, to: window.to, per_page: 200 },
    ]);
    for (const request of mock.requests) {
      expect(request.url).toBe(`/projects/${testProject.id}/usage`);
      expect(headerValue(request.headers, 'x-envai-project-id')).toBe(testProject.id);
    }
    expect(get).toHaveBeenNthCalledWith(
      1,
      `/projects/${testProject.id}/usage`,
      expect.objectContaining({ signal: firstSignal }),
    );
    expect(get).toHaveBeenNthCalledWith(
      2,
      `/projects/${testProject.id}/usage`,
      expect.objectContaining({ signal: secondSignal }),
    );
  });

  it('retains completeness and exact-money validation for filtered reports', async () => {
    const args = { projectId: testProject.id, window, apiKeyId: 'key-a' };
    mockUsage(usagePage(undefined, { last_page: 2 }));
    await expect(getActivityUsage(args)).rejects.toMatchObject({ kind: 'server' });

    const day = usageDay({ date: window.from });
    day.media.totals = [{ currency: 'USD', amount: '1e3' }];
    mockUsage(usagePage([day]));
    await expect(getActivityUsage(args)).rejects.toMatchObject({ kind: 'server' });

    const amounts = [
      { currency: 'USD', amount: '9007199254740993.00000001' },
      { currency: 'EUR', amount: '0.000000000000000001' },
    ];
    mockUsage(usagePage([usageDay({ date: window.from, totals: amounts })]));
    await expect(getActivityUsage(args)).resolves.toMatchObject([{ totals: amounts }]);
  });

  it.each([
    { current_page: 2 },
    { last_page: 2 },
    { last_page: 0 },
    { total: 2 },
    { total: 0 },
    { per_page: 0 },
    { per_page: 201 },
    { per_page: 1.5 },
  ])('rejects incomplete or inconsistent usage pagination %j', async (meta) => {
    mockUsage(usagePage(undefined, meta));
    await expect(getActivityUsage({ projectId: testProject.id, window })).rejects.toMatchObject({
      kind: 'server',
    });
  });

  it('rejects an empty response for a calendar day instead of inventing zero usage', async () => {
    mockUsage(usagePage([]));
    await expect(getActivityUsage({ projectId: testProject.id, window })).rejects.toMatchObject({
      kind: 'server',
    });
  });

  it.each([
    ['2026-10-22', '2026-10-23'],
    ['2026-10-23', '2026-10-23'],
    ['2026-10-24', '2026-10-23'],
    ['2026-10-23', '2026-10-25'],
  ])('rejects duplicate, unordered or out-of-window report dates %s/%s', async (first, second) => {
    mockUsage(usagePage([usageDay({ date: first }), usageDay({ date: second })]));
    await expect(
      getActivityUsage({
        projectId: testProject.id,
        window: { from: window.from, to: '2026-10-24' },
      }),
    ).rejects.toMatchObject({ kind: 'server' });
  });

  it('rejects a truncated rows array even if pagination claims all days', async () => {
    mockUsage(usagePage(undefined, { total: 2 }));
    await expect(
      getActivityUsage({
        projectId: testProject.id,
        window: { from: window.from, to: '2026-10-24' },
      }),
    ).rejects.toMatchObject({ kind: 'server' });
  });

  it('validates monetary values before allowing them into the successful query cache', async () => {
    mockUsage(
      usagePage([usageDay({ date: window.from, totals: [{ currency: 'USD', amount: '1e9' }] })]),
    );
    await expect(getActivityUsage({ projectId: testProject.id, window })).rejects.toMatchObject({
      kind: 'server',
    });
  });

  it('rejects malformed schemas and preserves upstream errors', async () => {
    mockUsage({ data: [], meta: null });
    await expect(getActivityUsage({ projectId: testProject.id, window })).rejects.toMatchObject({
      kind: 'server',
    });
    mockUsage({ error: { type: 'forbidden' } }, 403);
    await expect(getActivityUsage({ projectId: testProject.id, window })).rejects.toMatchObject({
      kind: 'forbidden',
      status: 403,
    });
  });

  it('rejects invalid dates before making a request', async () => {
    const mock = mockUsage(usagePage());
    await expect(
      getActivityUsage({
        projectId: testProject.id,
        window: { from: '2026-02-29', to: window.to },
      }),
    ).rejects.toMatchObject({ kind: 'validation' });
    expect(mock.requests).toHaveLength(0);
  });
});

describe('activity logs service', () => {
  it('keeps Laravel pagination and omits empty filters with a bounded page size', async () => {
    const page = {
      data: [logEntry()],
      meta: { current_page: 2, last_page: 3, per_page: 20, total: 41 },
    };
    const mock = createMockApi([
      { method: 'get', url: `/projects/${testProject.id}/logs`, status: 200, data: page },
    ]);
    apiClient.defaults.adapter = mock.adapter;

    await expect(
      getActivityLogs({ projectId: testProject.id, window, filters, page: 2 }),
    ).resolves.toEqual(page);

    expect(mock.requests[0]?.params).toEqual({
      from: window.from,
      to: window.to,
      page: 2,
      per_page: 20,
    });
    expect(headerValue(mock.requests[0]?.headers ?? {}, 'x-envai-project-id')).toBe(testProject.id);
    expect(activityLogPageSize).toBe(20);
  });

  it('sends plural indexed filters, the chat id and the abort signal without scalar params', async () => {
    const projectId = 'project/?#';
    const mock = createMockApi([
      {
        method: 'get',
        url: '/projects/project%2F%3F%23/logs',
        status: 200,
        data: { data: [], meta: { current_page: 1, last_page: 1, per_page: 20, total: 0 } },
      },
    ]);
    apiClient.defaults.adapter = mock.adapter;
    const get = vi.spyOn(apiClient, 'get');
    const signal = new AbortController().signal;
    const selected: ActivityLogFilters = {
      types: ['turn.completed', 'agent.done'],
      workspaceIds: ['wsp /?&'],
      apiKeyIds: ['key /?&'],
      chatId: 'chat /?&',
    };

    await getActivityLogs({ projectId, window, filters: selected, page: 1, signal });

    expect(mock.requests[0]?.params).toEqual({
      from: window.from,
      to: window.to,
      page: 1,
      per_page: 20,
      'types[0]': 'agent.done',
      'types[1]': 'turn.completed',
      'workspace_ids[0]': 'wsp /?&',
      'api_key_ids[0]': 'key /?&',
      chat_id: 'chat /?&',
    });
    expect(mock.requests[0]?.params).not.toHaveProperty('type');
    expect(mock.requests[0]?.params).not.toHaveProperty('api_key_id');
    expect(headerValue(mock.requests[0]?.headers ?? {}, 'x-envai-project-id')).toBe(projectId);
    expect(get).toHaveBeenCalledWith(
      '/projects/project%2F%3F%23/logs',
      expect.objectContaining({ signal }),
    );
  });

  it('canonicalizes selections before building stable request params', async () => {
    const mock = createMockApi([
      {
        method: 'get',
        url: `/projects/${testProject.id}/logs`,
        status: 200,
        data: { data: [], meta: { current_page: 1, last_page: 1, per_page: 20, total: 0 } },
      },
    ]);
    apiClient.defaults.adapter = mock.adapter;

    await getActivityLogs({
      projectId: testProject.id,
      window,
      filters: {
        types: ['beta', ' alpha ', 'beta'],
        workspaceIds: [],
        apiKeyIds: [' key-a '],
        chatId: ' chat-a ',
      },
      page: 1,
    });

    expect(mock.requests[0]?.params).toEqual({
      from: window.from,
      to: window.to,
      page: 1,
      per_page: 20,
      'types[0]': 'alpha',
      'types[1]': 'beta',
      'api_key_ids[0]': 'key-a',
      chat_id: 'chat-a',
    });
  });

  it.each([
    { types: Array.from({ length: 51 }, (_, index) => `type.${index}`) },
    { workspaceIds: Array.from({ length: 51 }, (_, index) => `wsp-${index}`) },
    { apiKeyIds: Array.from({ length: 51 }, (_, index) => `key-${index}`) },
  ])('rejects more than fifty values in one dimension %j without a request', async (overrides) => {
    const get = vi.spyOn(apiClient, 'get');
    await expect(
      getActivityLogs({
        projectId: testProject.id,
        window,
        filters: { ...filters, ...overrides },
        page: 1,
      }),
    ).rejects.toMatchObject({ kind: 'validation' });
    expect(get).not.toHaveBeenCalled();
  });

  it.each([
    { types: ['a'.repeat(81)] },
    { types: ['  '] },
    { workspaceIds: ['w'.repeat(31)] },
    { apiKeyIds: ['k'.repeat(31)] },
    { apiKeyIds: ['envai_sk_placeholder'] },
    { chatId: 'c'.repeat(31) },
  ])('rejects empty, oversized or secret-looking filter values %j', async (overrides) => {
    const get = vi.spyOn(apiClient, 'get');
    await expect(
      getActivityLogs({
        projectId: testProject.id,
        window,
        filters: { ...filters, ...overrides },
        page: 1,
      }),
    ).rejects.toMatchObject({ kind: 'validation' });
    expect(get).not.toHaveBeenCalled();
  });

  it.each([0, -1, 1.5, Infinity, Number.MAX_SAFE_INTEGER + 1])(
    'rejects an invalid page %s without making a request',
    async (page) => {
      const get = vi.spyOn(apiClient, 'get');
      await expect(
        getActivityLogs({ projectId: testProject.id, window, filters, page }),
      ).rejects.toMatchObject({
        kind: 'validation',
      });
      expect(get).not.toHaveBeenCalled();
    },
  );

  it('rejects an invalid log window without making a request', async () => {
    const get = vi.spyOn(apiClient, 'get');
    await expect(
      getActivityLogs({
        projectId: testProject.id,
        window: { from: '2026-01-01', to: '2027-01-01' },
        filters,
        page: 1,
      }),
    ).rejects.toMatchObject({ kind: 'validation' });
    expect(get).not.toHaveBeenCalled();
  });

  it('normalizes empty metadata and surfaces report failures', async () => {
    const mock = createMockApi([
      {
        method: 'get',
        url: `/projects/${testProject.id}/logs`,
        status: 200,
        data: {
          data: [{ ...logEntry(), agent: [], data: [] }],
          meta: { current_page: 1, last_page: 1, per_page: 20, total: 1 },
        },
      },
      {
        method: 'get',
        url: `/projects/${testProject.id}/logs`,
        status: 503,
        data: { error: { type: 'unavailable' } },
      },
    ]);
    apiClient.defaults.adapter = mock.adapter;

    const result = await getActivityLogs({ projectId: testProject.id, window, filters, page: 1 });
    expect(result.data[0]?.agent).toEqual({});
    expect(result.data[0]?.data).toEqual({});
    await expect(
      getActivityLogs({ projectId: testProject.id, window, filters, page: 1 }),
    ).rejects.toMatchObject({
      kind: 'unavailable',
    });
  });
});
