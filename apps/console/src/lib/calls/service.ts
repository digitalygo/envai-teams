import { z } from 'zod';
import { readResource } from '@/lib/api/request';
import { activityReportParams, isSafeReportKeyId } from '@/lib/activity/url-state';
import type { ActivityWindow } from '@/lib/activity/service';
import { recordedReasoningEffortSchema } from '@/lib/models/reasoning-effort';
import { recentCallSchema } from '@/lib/overview/schemas';
import { managementQueryKey, type TenancyScope } from '@/lib/tenancy/query-keys';

const callSchema = recentCallSchema.extend({
  cost: recentCallSchema.shape.cost.nullable(),
  cached_input_tokens: z.number().int().nonnegative().nullish().catch(null),
  reasoning_effort: recordedReasoningEffortSchema.nullish().catch(null),
  status: z.enum(['completed', 'failed', 'cancelled', 'other']),
  error_code: z.string().nullable(),
  duration_ms: z.number().int().nonnegative().nullable(),
  api_key_label: z.string().nullable(),
});
const callPageSchema = z.object({
  data: z.array(callSchema).max(30),
  next_cursor: z
    .string()
    .min(1)
    .max(250)
    .regex(/^[A-Za-z0-9_-]+$/)
    .nullable(),
});
const callOptionsSchema = z.object({
  models: z.array(z.string()),
  providers: z.array(z.string()),
});
export type CallHistoryRow = z.infer<typeof callSchema>;
export type CallHistoryPage = z.infer<typeof callPageSchema>;

const dimensions = ['models', 'providers', 'api_key_ids'] as const;
type Dimension = (typeof dimensions)[number];
export type CallFilters = Record<Dimension, string[]>;
const lengths: Record<Dimension, number> = { models: 255, providers: 80, api_key_ids: 30 };

export function emptyCallFilters(): CallFilters {
  return { models: [], providers: [], api_key_ids: [] };
}

export function readCallFilters(params: Pick<URLSearchParams, 'entries'>): CallFilters | null {
  const values = {
    models: new Map<number, string>(),
    providers: new Map<number, string>(),
    api_key_ids: new Map<number, string>(),
  };
  for (const [key, value] of params.entries()) {
    const name = dimensions.find(
      (dimension) => key === dimension || key.startsWith(`${dimension}[`),
    );
    if (name === undefined) continue;
    const match = /^\[(0|[1-9]\d?)\]$/.exec(key.slice(name.length));
    const index = Number(match?.[1] ?? -1);
    if (
      index < 0 ||
      index >= 50 ||
      values[name].has(index) ||
      value === '' ||
      value.length > lengths[name] ||
      !isSafeReportKeyId(value) ||
      (name === 'api_key_ids' && !/^key_[0-7][0-9A-HJKMNP-TV-Z]{25}$/i.test(value))
    ) {
      return null;
    }
    values[name].set(index, value);
  }
  const filters = emptyCallFilters();
  for (const name of dimensions) {
    const entries = [...values[name]].sort(([a], [b]) => a - b);
    if (entries.some(([index], position) => index !== position)) return null;
    filters[name] = [...new Set(entries.map(([, value]) => value))].sort();
  }
  return filters;
}

export function callFilterParams(filters: CallFilters): Record<string, string> {
  const params: Record<string, string> = {};
  for (const name of dimensions) {
    [...new Set(filters[name])].sort().forEach((value, i) => {
      params[`${name}[${i}]`] = value;
    });
  }
  return params;
}

export function callHistoryQueryKey(
  scope: TenancyScope,
  window: ActivityWindow,
  filters: CallFilters,
) {
  return managementQueryKey(
    scope,
    'calls',
    window.from,
    window.to,
    JSON.stringify(callFilterParams(filters)),
  );
}

export function callOptionsQueryKey(scope: TenancyScope, window: ActivityWindow) {
  return managementQueryKey(scope, 'calls', 'filters', window.from, window.to);
}

export function listCallHistory(args: {
  projectId: string;
  window: ActivityWindow;
  filters: CallFilters;
  cursor: string | null;
  signal?: AbortSignal;
}): Promise<CallHistoryPage> {
  return readResource({
    path: `/projects/${encodeURIComponent(args.projectId)}/calls`,
    projectId: args.projectId,
    params: {
      ...activityReportParams(args.window),
      ...callFilterParams(args.filters),
      ...(args.cursor === null ? {} : { cursor: args.cursor }),
    },
    signal: args.signal,
    schema: callPageSchema,
    envelope: 'raw',
  });
}

export function listCallOptions(args: {
  projectId: string;
  window: ActivityWindow;
  signal?: AbortSignal;
}) {
  return readResource({
    path: `/projects/${encodeURIComponent(args.projectId)}/calls`,
    projectId: args.projectId,
    params: { view: 'filters', ...activityReportParams(args.window) },
    signal: args.signal,
    schema: callOptionsSchema,
    envelope: 'wrapped',
  });
}
