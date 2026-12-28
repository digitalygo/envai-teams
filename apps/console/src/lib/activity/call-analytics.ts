import { z } from 'zod';
import { ApiError } from '@/lib/api/errors';
import { readResource } from '@/lib/api/request';
import { callFilterParams, type CallFilters } from '@/lib/calls/service';
import { managementQueryKey, type TenancyScope } from '@/lib/tenancy/query-keys';
import { activityReportParams } from './url-state';
import { validateActivityWindow, activityMaxWindowDays, sumActivityMoney } from './summary';
import type { ActivityWindow } from './service';

const count = z.number().int().min(0).max(Number.MAX_SAFE_INTEGER);
const activityDaySchema = z
  .object({
    date: z.string(),
    call_count: count,
    input_tokens: count.nullable(),
    output_tokens: count.nullable(),
    measured_input_calls: count,
    measured_output_calls: count,
    charged_calls: count,
    provider_cost: z
      .object({ currency: z.literal('EUR'), amount: z.string().regex(/^\d{1,20}(?:\.\d{1,12})?$/) })
      .nullish(),
    customer_cost: z
      .object({
        currency: z.literal('EUR'),
        amount: z.string().regex(/^-?\d{1,20}(?:\.\d{1,12})?$/),
      })
      .nullish(),
  })
  .refine(
    (day) =>
      day.measured_input_calls <= day.call_count &&
      day.measured_output_calls <= day.call_count &&
      day.charged_calls <= day.call_count &&
      (day.customer_cost == null) === (day.charged_calls === 0),
  );

const activityAnalyticsSchema = z.object({
  window: z.object({ from: z.string(), to: z.string(), timezone: z.literal('UTC') }),
  daily: z.array(activityDaySchema).min(1).max(activityMaxWindowDays),
});

export type CallActivityDay = z.infer<typeof activityDaySchema>;
export type CallActivity = z.infer<typeof activityAnalyticsSchema>;
export type CallActivityMetric = 'cost' | 'spend' | 'invocations' | 'tokens';
export const callActivityMetrics = ['cost', 'spend', 'invocations', 'tokens'] as const;

export function readCallActivityMetric(value: string | null): CallActivityMetric {
  return value === 'cost' || value === 'spend' || value === 'tokens' ? value : 'invocations';
}

export function callActivityQueryKey(
  scope: TenancyScope,
  window: ActivityWindow,
  filters: CallFilters,
) {
  return managementQueryKey(
    scope,
    'activity',
    'calls',
    window.from,
    window.to,
    JSON.stringify(callFilterParams(filters)),
  );
}

export async function listCallActivity(args: {
  projectId: string;
  window: ActivityWindow;
  filters: CallFilters;
  signal?: AbortSignal;
}): Promise<CallActivity> {
  const { projectId, signal, window, filters } = args;
  if (!validateActivityWindow(window.from, window.to)) throw new ApiError('validation');
  const data = await readResource({
    path: `/projects/${encodeURIComponent(projectId)}/calls`,
    projectId,
    params: { view: 'analytics', ...activityReportParams(window), ...callFilterParams(filters) },
    signal,
    schema: activityAnalyticsSchema,
    envelope: 'raw',
  });
  const start = Date.parse(`${window.from}T00:00:00Z`);
  const end = Date.parse(`${window.to}T00:00:00Z`);
  const dayMs = 86400000;
  if (
    data.window.from !== window.from ||
    data.window.to !== window.to ||
    data.daily.length !== (end - start) / dayMs + 1 ||
    data.daily.some((row, i) => row.date !== new Date(start + i * dayMs).toISOString().slice(0, 10))
  )
    throw new ApiError('server');
  return data;
}

export function aggregateCallActivity(days: readonly CallActivityDay[]) {
  const calls = days.reduce((total, day) => total + BigInt(day.call_count), 0n);
  const knownTokens = (token: 'input_tokens' | 'output_tokens') =>
    days.some((day) => day.call_count > 0 && day[token] !== null)
      ? days.reduce((sum, day) => sum + BigInt(day[token] ?? 0), 0n)
      : calls === 0n
        ? 0n
        : null;
  const input = knownTokens('input_tokens');
  const output = knownTokens('output_tokens');
  const tokens = input === null && output === null ? null : (input ?? 0n) + (output ?? 0n);
  const spend =
    sumActivityMoney(
      days.flatMap((day) => (day.customer_cost == null ? [] : [day.customer_cost])),
    )[0]?.amount ?? null;
  const cost =
    sumActivityMoney(
      days.flatMap((day) => (day.provider_cost == null ? [] : [day.provider_cost])),
    )[0]?.amount ?? null;
  return { calls, tokens, input, output, spend, cost };
}
