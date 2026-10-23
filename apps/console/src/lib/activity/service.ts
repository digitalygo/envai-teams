import { ApiError } from '@/lib/api/errors';
import { readResource, type LaravelPage } from '@/lib/api/request';
import {
  projectLogPageSchema,
  usageReportPageSchema,
  type ProjectLogEntry,
  type UsageReportDay,
} from '@/lib/overview/schemas';
import { managementQueryKey, type TenancyScope } from '@/lib/tenancy/query-keys';
import { activityMaxWindowDays, summarizeActivity, validateActivityWindow } from './summary';

export type ActivityWindow = {
  from: string;
  to: string;
};

export type ActivityLogFilters = {
  type: string;
  apiKeyId: string;
  chatId: string;
};

export const activityLogPageSize = 20;

const millisecondsPerDay = 24 * 60 * 60 * 1000;

export function activityUsageQueryKey(scope: TenancyScope, window: ActivityWindow, apiKeyId = '') {
  return managementQueryKey(
    scope,
    'activity',
    'usage',
    window.from,
    window.to,
    ...(apiKeyId === '' ? [] : [apiKeyId]),
  );
}

export function activityLogsQueryKey(
  scope: TenancyScope,
  window: ActivityWindow,
  filters: ActivityLogFilters,
  page: number,
) {
  return managementQueryKey(
    scope,
    'activity',
    'logs',
    window.from,
    window.to,
    filters.type,
    filters.apiKeyId,
    filters.chatId,
    String(page),
  );
}

function assertActivityWindow(window: ActivityWindow): void {
  if (!validateActivityWindow(window.from, window.to)) {
    throw new ApiError('validation');
  }
}

function assertCompleteUsage(page: LaravelPage<UsageReportDay>, window: ActivityWindow): void {
  const start = Date.parse(`${window.from}T00:00:00.000Z`);
  const end = Date.parse(`${window.to}T00:00:00.000Z`);
  const expectedDays = (end - start) / millisecondsPerDay + 1;
  if (
    page.meta.current_page !== 1 ||
    page.meta.last_page !== 1 ||
    page.meta.total !== expectedDays ||
    page.data.length !== expectedDays ||
    !Number.isInteger(page.meta.per_page) ||
    page.meta.per_page < expectedDays ||
    page.meta.per_page > activityMaxWindowDays ||
    page.data.some(
      (day, index) =>
        day.date !== new Date(start + index * millisecondsPerDay).toISOString().slice(0, 10),
    )
  ) {
    throw new ApiError('server');
  }
  summarizeActivity(page.data);
}

export async function getActivityUsage(args: {
  projectId: string;
  window: ActivityWindow;
  apiKeyId?: string;
  signal?: AbortSignal;
}): Promise<UsageReportDay[]> {
  assertActivityWindow(args.window);
  const params: Record<string, string | number> = {
    from: args.window.from,
    to: args.window.to,
    per_page: activityMaxWindowDays,
  };
  if (args.apiKeyId !== undefined && args.apiKeyId !== '') {
    params.api_key_id = args.apiKeyId;
  }
  const page = await readResource({
    path: `/projects/${encodeURIComponent(args.projectId)}/usage`,
    projectId: args.projectId,
    params,
    signal: args.signal,
    schema: usageReportPageSchema,
    envelope: 'raw',
  });
  assertCompleteUsage(page, args.window);
  return page.data;
}

export async function getActivityLogs(args: {
  projectId: string;
  window: ActivityWindow;
  filters: ActivityLogFilters;
  page: number;
  signal?: AbortSignal;
}): Promise<LaravelPage<ProjectLogEntry>> {
  assertActivityWindow(args.window);
  if (!Number.isSafeInteger(args.page) || args.page < 1) {
    throw new ApiError('validation');
  }
  const params: Record<string, string | number> = {
    from: args.window.from,
    to: args.window.to,
    page: args.page,
    per_page: activityLogPageSize,
  };
  if (args.filters.type !== '') {
    params.type = args.filters.type;
  }
  if (args.filters.apiKeyId !== '') {
    params.api_key_id = args.filters.apiKeyId;
  }
  if (args.filters.chatId !== '') {
    params.chat_id = args.filters.chatId;
  }
  return readResource({
    path: `/projects/${encodeURIComponent(args.projectId)}/logs`,
    projectId: args.projectId,
    params,
    signal: args.signal,
    schema: projectLogPageSchema,
    envelope: 'raw',
  });
}
