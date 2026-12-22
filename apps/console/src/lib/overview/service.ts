import { readResource } from '@/lib/api/request';
import { managementQueryKey, type TenancyScope } from '@/lib/tenancy/query-keys';
import {
  recentCallsSchema,
  usageReportPageSchema,
  type RecentCall,
  type UsageReportDay,
} from './schemas';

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

export function recentCallsQueryKey(scope: TenancyScope) {
  return managementQueryKey(scope, 'overview', 'recent-calls');
}

export function getRecentCalls(args: {
  projectId: string;
  signal?: AbortSignal;
}): Promise<RecentCall[]> {
  return readResource({
    path: `/projects/${encodeURIComponent(args.projectId)}/recent-calls`,
    projectId: args.projectId,
    signal: args.signal,
    schema: recentCallsSchema,
    envelope: 'wrapped',
  });
}
