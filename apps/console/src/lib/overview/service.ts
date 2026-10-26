import { readResource } from '@/lib/api/request';
import { managementQueryKey, type TenancyScope } from '@/lib/tenancy/query-keys';
import {
  projectLogPageSchema,
  usageReportPageSchema,
  type ProjectLogEntry,
  type UsageReportDay,
} from './schemas';

export const overviewLogsWindowDays = 7;

const millisecondsPerDay = 24 * 60 * 60 * 1000;

export function utcDateString(date: Date): string {
  return date.toISOString().slice(0, 10);
}

export function utcToday(): string {
  return utcDateString(new Date());
}

export function utcDaysAgo(days: number): string {
  return utcDateString(new Date(Date.now() - days * millisecondsPerDay));
}

export function overviewUsageQueryKey(scope: TenancyScope, from: string, to: string) {
  return managementQueryKey(scope, 'overview', 'usage', from, to);
}

export function overviewLogsQueryKey(scope: TenancyScope, from: string, to: string) {
  return managementQueryKey(scope, 'overview', 'logs', from, to);
}

export function getProjectUsage(args: {
  projectId: string;
  from: string;
  to: string;
  perPage: number;
  signal?: AbortSignal;
}): Promise<UsageReportDay[]> {
  return readResource({
    path: `/projects/${encodeURIComponent(args.projectId)}/usage`,
    projectId: args.projectId,
    params: { from: args.from, to: args.to, per_page: args.perPage },
    signal: args.signal,
    schema: usageReportPageSchema,
    envelope: 'raw',
  }).then((page) => page.data);
}

export function getProjectLogs(args: {
  projectId: string;
  from: string;
  to: string;
  perPage: number;
  signal?: AbortSignal;
}): Promise<ProjectLogEntry[]> {
  return readResource({
    path: `/projects/${encodeURIComponent(args.projectId)}/logs`,
    projectId: args.projectId,
    params: { from: args.from, to: args.to, per_page: args.perPage },
    signal: args.signal,
    schema: projectLogPageSchema,
    envelope: 'raw',
  }).then((page) => page.data);
}
