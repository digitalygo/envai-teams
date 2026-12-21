import { ApiError } from '@/lib/api/errors';
import { readResource, type LaravelPage } from '@/lib/api/request';
import {
  projectLogPageSchema,
  usageReportPageSchema,
  type ProjectLogEntry,
  type UsageReportDay,
} from '@/lib/overview/schemas';
import { managementQueryKey, type TenancyScope } from '@/lib/tenancy/query-keys';
import { summarizeActivity, validateActivityWindow } from './summary';
import { isSafeReportKeyId } from './url-state';

export type ActivityWindow = {
  from: string;
  to: string;
};

export type ActivityLogFilters = {
  types: string[];
  workspaceIds: string[];
  apiKeyIds: string[];
  chatId: string;
};

export const activityLogPageSize = 20;
export const activityFiltersMaxPerDimension = 50;
export const activityTypeFilterMaxLength = 80;
export const activityIdFilterMaxLength = 30;

export function emptyActivityLogFilters(): ActivityLogFilters {
  return { types: [], workspaceIds: [], apiKeyIds: [], chatId: '' };
}

function sortedUnique(values: string[]): string[] {
  return [...new Set(values.map((value) => value.trim()))].sort();
}

export function canonicalActivityLogFilters(filters: ActivityLogFilters): ActivityLogFilters {
  return {
    types: sortedUnique(filters.types),
    workspaceIds: sortedUnique(filters.workspaceIds),
    apiKeyIds: sortedUnique(filters.apiKeyIds),
    chatId: filters.chatId.trim(),
  };
}

function validFilterValues(values: string[], maxLength: number): boolean {
  return (
    values.length <= activityFiltersMaxPerDimension &&
    values.every((value) => value !== '' && value.length <= maxLength)
  );
}

function assertActivityLogFilters(filters: ActivityLogFilters): ActivityLogFilters {
  const canonical = canonicalActivityLogFilters(filters);
  if (
    !validFilterValues(canonical.types, activityTypeFilterMaxLength) ||
    !validFilterValues(canonical.workspaceIds, activityIdFilterMaxLength) ||
    !validFilterValues(canonical.apiKeyIds, activityIdFilterMaxLength) ||
    canonical.apiKeyIds.some((value) => !isSafeReportKeyId(value)) ||
    canonical.chatId.length > activityIdFilterMaxLength
  ) {
    throw new ApiError('validation');
  }
  return canonical;
}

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
  const canonical = canonicalActivityLogFilters(filters);
  return managementQueryKey(
    scope,
    'activity',
    'logs',
    window.from,
    window.to,
    JSON.stringify(canonical.types),
    JSON.stringify(canonical.workspaceIds),
    JSON.stringify(canonical.apiKeyIds),
    canonical.chatId,
    String(page),
  );
}

function appendFilterParams(
  params: Record<string, string | number>,
  name: string,
  values: string[],
): void {
  values.forEach((value, index) => {
    params[`${name}[${index}]`] = value;
  });
}

function assertActivityWindow(window: ActivityWindow): void {
  if (!validateActivityWindow(window.from, window.to)) {
    throw new ApiError('validation');
  }
}

const activityUsagePageSize = 200;

export async function getActivityUsage(args: {
  projectId: string;
  window: ActivityWindow;
  apiKeyId?: string;
  signal?: AbortSignal;
}): Promise<UsageReportDay[]> {
  assertActivityWindow(args.window);
  const start = Date.parse(`${args.window.from}T00:00:00.000Z`);
  const end = Date.parse(`${args.window.to}T00:00:00.000Z`);
  const expectedDays = (end - start) / millisecondsPerDay + 1;
  const params: Record<string, string | number> = {
    from: args.window.from,
    to: args.window.to,
    per_page: activityUsagePageSize,
  };
  if (args.apiKeyId !== undefined && args.apiKeyId !== '') {
    params.api_key_id = args.apiKeyId;
  }
  const loadPage = (page: number) =>
    readResource({
      path: `/projects/${encodeURIComponent(args.projectId)}/usage`,
      projectId: args.projectId,
      params: page === 1 ? params : { ...params, page },
      signal: args.signal,
      schema: usageReportPageSchema,
      envelope: 'raw',
    });

  const first = await loadPage(1);
  const pageSize = first.meta.per_page;
  if (!Number.isInteger(pageSize) || pageSize < 1 || pageSize > activityUsagePageSize) {
    throw new ApiError('server');
  }

  const pageCount = Math.ceil(expectedDays / pageSize);
  const days: UsageReportDay[] = [];
  for (let index = 1; index <= pageCount; index += 1) {
    const { data, meta } = index === 1 ? first : await loadPage(index);
    const offset = (index - 1) * pageSize;
    if (
      meta.current_page !== index ||
      meta.last_page !== pageCount ||
      meta.total !== expectedDays ||
      meta.per_page !== pageSize ||
      data.length !== Math.min(pageSize, expectedDays - offset) ||
      data.some(
        (day, dayIndex) =>
          day.date !==
          new Date(start + (offset + dayIndex) * millisecondsPerDay).toISOString().slice(0, 10),
      )
    ) {
      throw new ApiError('server');
    }
    days.push(...data);
  }
  summarizeActivity(days);
  return days;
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
  const filters = assertActivityLogFilters(args.filters);
  const params: Record<string, string | number> = {
    from: args.window.from,
    to: args.window.to,
    page: args.page,
    per_page: activityLogPageSize,
  };
  appendFilterParams(params, 'types', filters.types);
  appendFilterParams(params, 'workspace_ids', filters.workspaceIds);
  appendFilterParams(params, 'api_key_ids', filters.apiKeyIds);
  if (filters.chatId !== '') {
    params.chat_id = filters.chatId;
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
