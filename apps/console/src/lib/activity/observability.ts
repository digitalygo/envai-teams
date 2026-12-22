import { z } from 'zod';
import { ApiError } from '@/lib/api/errors';
import { readResource } from '@/lib/api/request';
import type { ActivityWindow } from '@/lib/activity/service';
import { activityMaxWindowDays, validateActivityWindow } from '@/lib/activity/summary';
import { managementQueryKey, type TenancyScope } from '@/lib/tenancy/query-keys';

const millisecondsPerDay = 24 * 60 * 60 * 1000;
const countSchema = z.number().int().nonnegative().max(Number.MAX_SAFE_INTEGER);
const millisecondsSchema = z.number().finite().nonnegative().max(Number.MAX_SAFE_INTEGER);
const calendarDateSchema = z.string().refine((value) => validateActivityWindow(value, value));
const timestampSchema = z.iso.datetime({ offset: true }).nullable();
const filterSchema = z.string().min(1).nullable();

export const activityDurationBoundaries = [0, 100, 500, 1000, 2000, 5000, 10000, 30000] as const;
export const activityFileReadTools = [
  'read',
  'wiki_read',
  'skill_read',
  'wiki_read_source',
  'wiki_read_artifact',
] as const;

function countsMatch(total: number, counts: readonly number[]): boolean {
  return counts.reduce((sum, count) => sum + BigInt(count), 0n) === BigInt(total);
}

const durationDistributionSchema = z
  .strictObject({
    candidate_count: countSchema,
    sample_count: countSchema,
    missing_count: countSchema,
    invalid_count: countSchema,
    zero_count: countSchema,
    min_ms: millisecondsSchema.nullable(),
    max_ms: millisecondsSchema.nullable(),
    avg_ms: millisecondsSchema.nullable(),
    p50_ms: millisecondsSchema.nullable(),
    p95_ms: millisecondsSchema.nullable(),
    buckets: z
      .array(
        z.strictObject({
          lower_ms: millisecondsSchema,
          upper_ms: millisecondsSchema.nullable(),
          count: countSchema,
        }),
      )
      .length(activityDurationBoundaries.length),
  })
  .superRefine((distribution, context) => {
    const invalid = () =>
      context.addIssue({ code: 'custom', message: 'Inconsistent duration distribution' });
    if (
      !countsMatch(distribution.candidate_count, [
        distribution.sample_count,
        distribution.missing_count,
        distribution.invalid_count,
      ])
    )
      invalid();
    if (
      !countsMatch(
        distribution.sample_count,
        distribution.buckets.map((bucket) => bucket.count),
      )
    )
      invalid();
    if (
      distribution.zero_count > distribution.sample_count ||
      distribution.zero_count > (distribution.buckets[0]?.count ?? 0)
    )
      invalid();
    if (
      distribution.buckets.some(
        (bucket, index) =>
          bucket.lower_ms !== activityDurationBoundaries[index] ||
          bucket.upper_ms !== (activityDurationBoundaries[index + 1] ?? null),
      )
    )
      invalid();
    const {
      min_ms: minimum,
      max_ms: maximum,
      avg_ms: average,
      p50_ms: median,
      p95_ms: percentile,
    } = distribution;
    const statistics = [minimum, maximum, average, median, percentile];
    if (distribution.sample_count === 0) {
      if (statistics.some((value) => value !== null)) invalid();
      return;
    }
    if (
      minimum === null ||
      maximum === null ||
      average === null ||
      median === null ||
      percentile === null
    ) {
      invalid();
      return;
    }
    if (
      minimum > average ||
      average > maximum ||
      minimum > median ||
      median > percentile ||
      percentile > maximum
    )
      invalid();
    if ((minimum === 0) !== distribution.zero_count > 0) invalid();
    if (
      distribution.buckets.some(
        (bucket) =>
          bucket.count > 0 &&
          (bucket.lower_ms > maximum || (bucket.upper_ms !== null && bucket.upper_ms <= minimum)),
      )
    )
      invalid();
  });

const observabilityDaySchema = z.strictObject({
  date: calendarDateSchema,
  event_count: countSchema,
  tool_start_count: countSchema,
  file_read_start_count: countSchema,
  turn_failure_count: countSchema,
  agent_failure_count: countSchema,
  tool_failure_count: countSchema,
});

const eventTypeSchema = z.strictObject({ type: z.string(), count: countSchema.positive() });
const toolSchema = z.strictObject({
  tool_name: z
    .string()
    .min(1)
    .refine((value) => Array.from(value).length <= 128),
  kind: z
    .string()
    .refine((value) => Array.from(value).length <= 80)
    .nullable(),
  count: countSchema.positive(),
});

const reportSchema = z.strictObject({
  window: z.strictObject({
    from: calendarDateSchema,
    to: calendarDateSchema,
    timezone: z.literal('UTC'),
    api_key_id: filterSchema,
    chat_id: filterSchema,
  }),
  coverage: z.strictObject({
    source: z.literal('retained_chat_events'),
    aggregation: z.literal('all_retained_matching_rows'),
    execution_history_complete: z.literal(false),
    configured_retention_days: countSchema.positive(),
    observed_event_count: countSchema,
    oldest_observed_at: timestampSchema,
    newest_observed_at: timestampSchema,
  }),
  daily: z.array(observabilityDaySchema).min(1).max(activityMaxWindowDays),
  event_types: z.strictObject({
    items: z.array(eventTypeSchema).max(50),
    other_count: countSchema,
    omitted_group_count: countSchema,
  }),
  tools: z.strictObject({
    items: z.array(toolSchema).max(50),
    other_count: countSchema,
    omitted_group_count: countSchema,
    missing_name_count: countSchema,
  }),
  failures: z.strictObject({
    turn_event_count: countSchema,
    agent_event_count: countSchema,
    tool_event_count: countSchema,
    tool_result_unknown_status_count: countSchema,
  }),
  durations: z.strictObject({
    tool_execution: durationDistributionSchema,
    turn_execution: durationDistributionSchema,
  }),
  file_reads: z
    .array(z.strictObject({ tool_name: z.enum(activityFileReadTools), count: countSchema }))
    .length(activityFileReadTools.length),
});

function completeGroups(group: {
  items: readonly { count: number }[];
  other_count: number;
  omitted_group_count: number;
}): boolean {
  return (
    (group.other_count === 0) === (group.omitted_group_count === 0) &&
    group.omitted_group_count <= group.other_count &&
    (group.omitted_group_count === 0 || group.items.length === 50)
  );
}

function eventCountBounds(
  group: { items: readonly { type: string; count: number }[]; other_count: number },
  types: readonly string[],
): { minimum: bigint; maximum: bigint } {
  const matching = group.items.filter((item) => types.includes(item.type));
  const minimum = matching.reduce((sum, item) => sum + BigInt(item.count), 0n);
  return {
    minimum,
    maximum: minimum + (matching.length === types.length ? 0n : BigInt(group.other_count)),
  };
}

function matchesEventCount(
  count: bigint,
  group: { items: readonly { type: string; count: number }[]; other_count: number },
  types: readonly string[],
  exact = true,
): boolean {
  const bounds = eventCountBounds(group, types);
  return count <= bounds.maximum && (!exact || count >= bounds.minimum);
}

export const activityObservabilitySchema = reportSchema.superRefine((report, context) => {
  const invalid = () =>
    context.addIssue({ code: 'custom', message: 'Incomplete or inconsistent activity aggregate' });
  const {
    window,
    coverage,
    daily,
    event_types: eventTypes,
    tools,
    failures,
    file_reads: fileReads,
  } = report;
  const start = Date.parse(`${window.from}T00:00:00.000Z`);
  const end = Date.parse(`${window.to}T00:00:00.000Z`) + millisecondsPerDay;
  if (
    !validateActivityWindow(window.from, window.to) ||
    daily.length !== (end - start) / millisecondsPerDay ||
    daily.some(
      (day, index) =>
        day.date !== new Date(start + index * millisecondsPerDay).toISOString().slice(0, 10),
    )
  )
    invalid();
  if (
    !countsMatch(
      coverage.observed_event_count,
      daily.map((day) => day.event_count),
    )
  )
    invalid();
  if (
    !countsMatch(coverage.observed_event_count, [
      ...eventTypes.items.map((item) => item.count),
      eventTypes.other_count,
    ])
  )
    invalid();
  if (!completeGroups(eventTypes) || !completeGroups(tools)) invalid();
  if (new Set(eventTypes.items.map((item) => item.type)).size !== eventTypes.items.length)
    invalid();
  if (
    new Set(tools.items.map((item) => JSON.stringify([item.tool_name, item.kind]))).size !==
    tools.items.length
  )
    invalid();
  const starts = daily.reduce((sum, day) => sum + BigInt(day.tool_start_count), 0n);
  const groupedStarts = [
    ...tools.items.map((item) => item.count),
    tools.other_count,
    tools.missing_name_count,
  ].reduce((sum, count) => sum + BigInt(count), 0n);
  if (starts !== groupedStarts || starts > BigInt(coverage.observed_event_count)) invalid();
  if (!matchesEventCount(starts, eventTypes, ['agent.tool.start', 'agent.tool.request'])) invalid();
  if (!matchesEventCount(BigInt(failures.turn_event_count), eventTypes, ['turn.failed'])) invalid();
  if (!matchesEventCount(BigInt(failures.agent_event_count), eventTypes, ['agent.done'], false))
    invalid();
  if (
    !matchesEventCount(
      BigInt(failures.tool_event_count) + BigInt(failures.tool_result_unknown_status_count),
      eventTypes,
      ['agent.tool.complete', 'agent.tool.result'],
      false,
    )
  )
    invalid();
  if (
    !matchesEventCount(BigInt(report.durations.tool_execution.candidate_count), eventTypes, [
      'agent.tool.complete',
    ])
  )
    invalid();
  if (
    !matchesEventCount(BigInt(report.durations.turn_execution.candidate_count), eventTypes, [
      'turn.completed',
      'turn.cancelled',
      'turn.failed',
    ])
  )
    invalid();
  const reads = daily.reduce((sum, day) => sum + BigInt(day.file_read_start_count), 0n);
  if (
    reads !== fileReads.reduce((sum, item) => sum + BigInt(item.count), 0n) ||
    new Set(fileReads.map((item) => item.tool_name)).size !== activityFileReadTools.length
  )
    invalid();
  if (
    fileReads.some((read) => {
      const group = tools.items.find(
        (tool) => tool.tool_name === read.tool_name && tool.kind === 'knowledge',
      );
      return group === undefined ? read.count > tools.other_count : read.count !== group.count;
    })
  )
    invalid();
  if (
    daily.some(
      (day) =>
        day.tool_start_count > day.event_count ||
        day.file_read_start_count > day.tool_start_count ||
        day.turn_failure_count > day.event_count ||
        day.agent_failure_count > day.event_count ||
        day.tool_failure_count > day.event_count,
    )
  )
    invalid();
  if (
    !countsMatch(
      failures.turn_event_count,
      daily.map((day) => day.turn_failure_count),
    ) ||
    !countsMatch(
      failures.agent_event_count,
      daily.map((day) => day.agent_failure_count),
    ) ||
    !countsMatch(
      failures.tool_event_count,
      daily.map((day) => day.tool_failure_count),
    ) ||
    failures.tool_result_unknown_status_count > coverage.observed_event_count
  )
    invalid();
  if (
    Object.values(report.durations).some(
      (distribution) => distribution.candidate_count > coverage.observed_event_count,
    )
  )
    invalid();
  if (coverage.observed_event_count === 0) {
    if (coverage.oldest_observed_at !== null || coverage.newest_observed_at !== null) invalid();
    return;
  }
  if (coverage.oldest_observed_at === null || coverage.newest_observed_at === null) {
    invalid();
    return;
  }
  const oldest = Date.parse(coverage.oldest_observed_at);
  const newest = Date.parse(coverage.newest_observed_at);
  if (!Number.isFinite(oldest) || !Number.isFinite(newest)) {
    invalid();
    return;
  }
  const nonemptyDays = daily.filter((day) => day.event_count > 0);
  if (
    oldest < start ||
    newest >= end ||
    oldest > newest ||
    new Date(oldest).toISOString().slice(0, 10) !== nonemptyDays[0]?.date ||
    new Date(newest).toISOString().slice(0, 10) !== nonemptyDays.at(-1)?.date
  )
    invalid();
});

export type ProjectActivityAnalytics = z.infer<typeof activityObservabilitySchema>;
export type ActivityObservability = ProjectActivityAnalytics;
export type ActivityObservabilityDay = z.infer<typeof observabilityDaySchema>;
export type ActivityDurationDistribution = z.infer<typeof durationDistributionSchema>;

export function activityObservabilityQueryKey(
  scope: TenancyScope,
  window: ActivityWindow,
  apiKeyId = '',
  chatId = '',
) {
  return managementQueryKey(
    scope,
    'activity',
    'observability',
    window.from,
    window.to,
    apiKeyId,
    chatId,
  );
}

export async function getActivityObservability(args: {
  projectId: string;
  window: ActivityWindow;
  apiKeyId?: string;
  chatId?: string;
  signal?: AbortSignal;
}): Promise<ProjectActivityAnalytics> {
  if (!validateActivityWindow(args.window.from, args.window.to)) throw new ApiError('validation');
  const apiKeyId = args.apiKeyId || null;
  const chatId = args.chatId || null;
  const params: Record<string, string> = {
    view: 'analytics',
    from: args.window.from,
    to: args.window.to,
  };
  if (apiKeyId !== null) params.api_key_id = apiKeyId;
  if (chatId !== null) params.chat_id = chatId;
  const response = await readResource({
    path: `/projects/${encodeURIComponent(args.projectId)}/logs`,
    projectId: args.projectId,
    params,
    signal: args.signal,
    envelope: 'raw',
    schema: z.strictObject({ data: activityObservabilitySchema }),
  });
  const report = response.data;
  if (
    report.window.from !== args.window.from ||
    report.window.to !== args.window.to ||
    report.window.api_key_id !== apiKeyId ||
    report.window.chat_id !== chatId
  )
    throw new ApiError('server');
  return report;
}
