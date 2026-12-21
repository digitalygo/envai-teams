import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { apiClient } from '@/lib/api/client';
import {
  activityDurationBoundaries,
  activityFileReadTools,
  activityObservabilityQueryKey,
  activityObservabilitySchema,
  getActivityObservability,
  type ActivityDurationDistribution,
  type ActivityObservabilityDay,
  type ProjectActivityAnalytics,
} from '@/lib/activity/observability';
import type { ActivityWindow } from '@/lib/activity/service';
import { createMockApi, headerValue } from './mock-api';
import { setTenancyMock, testCompany, testProject } from './helpers';

const window: ActivityWindow = { from: '2026-10-23', to: '2026-10-23' };
const scope = { companyId: testCompany.id, projectId: testProject.id };

function emptyDuration(): ActivityDurationDistribution {
  return {
    candidate_count: 0,
    sample_count: 0,
    missing_count: 0,
    invalid_count: 0,
    zero_count: 0,
    min_ms: null,
    max_ms: null,
    avg_ms: null,
    p50_ms: null,
    p95_ms: null,
    buckets: activityDurationBoundaries.map((lower_ms, index) => ({
      lower_ms,
      upper_ms: activityDurationBoundaries[index + 1] ?? null,
      count: 0,
    })),
  };
}

function emptyDay(date = window.from): ActivityObservabilityDay {
  return {
    date,
    event_count: 0,
    tool_start_count: 0,
    file_read_start_count: 0,
    turn_failure_count: 0,
    agent_failure_count: 0,
    tool_failure_count: 0,
  };
}

function emptyReport(reportWindow = window): ProjectActivityAnalytics {
  const start = Date.parse(`${reportWindow.from}T00:00:00Z`);
  const length = (Date.parse(`${reportWindow.to}T00:00:00Z`) - start) / 86_400_000 + 1;
  return {
    window: { ...reportWindow, timezone: 'UTC', api_key_id: null, chat_id: null },
    coverage: {
      source: 'retained_chat_events',
      aggregation: 'all_retained_matching_rows',
      execution_history_complete: false,
      configured_retention_days: 30,
      observed_event_count: 0,
      oldest_observed_at: null,
      newest_observed_at: null,
    },
    daily: Array.from({ length }, (_, index) =>
      emptyDay(new Date(start + index * 86_400_000).toISOString().slice(0, 10)),
    ),
    event_types: { items: [], other_count: 0, omitted_group_count: 0 },
    tools: { items: [], other_count: 0, omitted_group_count: 0, missing_name_count: 0 },
    failures: {
      turn_event_count: 0,
      agent_event_count: 0,
      tool_event_count: 0,
      tool_result_unknown_status_count: 0,
    },
    durations: { tool_execution: emptyDuration(), turn_execution: emptyDuration() },
    file_reads: activityFileReadTools.map((tool_name) => ({ tool_name, count: 0 })),
  };
}

function report(): ProjectActivityAnalytics {
  const result = emptyReport();
  result.coverage.observed_event_count = 12;
  result.coverage.oldest_observed_at = `${window.from}T00:00:00Z`;
  result.coverage.newest_observed_at = `${window.to}T23:59:59+00:00`;
  result.daily[0] = {
    date: window.from,
    event_count: 12,
    tool_start_count: 5,
    file_read_start_count: 2,
    turn_failure_count: 1,
    agent_failure_count: 1,
    tool_failure_count: 2,
  };
  result.event_types.items = [
    { type: 'agent.tool.start', count: 4 },
    { type: 'agent.tool.complete', count: 3 },
    { type: 'agent.tool.request', count: 1 },
    { type: 'agent.tool.result', count: 1 },
    { type: 'turn.failed', count: 1 },
    { type: 'agent.done', count: 1 },
    { type: 'turn.completed', count: 1 },
  ];
  result.tools.items = [
    { tool_name: 'read', kind: 'knowledge', count: 2 },
    { tool_name: 'execute', kind: 'server', count: 2 },
    { tool_name: 'lookup', kind: 'client', count: 1 },
  ];
  result.file_reads[0]!.count = 2;
  result.failures = {
    turn_event_count: 1,
    agent_event_count: 1,
    tool_event_count: 2,
    tool_result_unknown_status_count: 1,
  };
  result.durations.tool_execution = {
    ...emptyDuration(),
    candidate_count: 3,
    sample_count: 2,
    missing_count: 1,
    zero_count: 1,
    min_ms: 0,
    max_ms: 250.5,
    avg_ms: 125.25,
    p50_ms: 125.25,
    p95_ms: 237.975,
  };
  result.durations.tool_execution.buckets[0]!.count = 1;
  result.durations.tool_execution.buckets[1]!.count = 1;
  result.durations.turn_execution = {
    ...emptyDuration(),
    candidate_count: 2,
    sample_count: 1,
    invalid_count: 1,
    min_ms: 1000.25,
    max_ms: 1000.25,
    avg_ms: 1000.25,
    p50_ms: 1000.25,
    p95_ms: 1000.25,
  };
  result.durations.turn_execution.buckets[3]!.count = 1;
  return result;
}

function mockReport(data: unknown = { data: report() }, status = 200, projectId = testProject.id) {
  const mock = createMockApi([
    { method: 'get', url: `/projects/${encodeURIComponent(projectId)}/logs`, status, data },
  ]);
  apiClient.defaults.adapter = mock.adapter;
  return mock;
}

beforeEach(() => setTenancyMock());
afterEach(() => vi.restoreAllMocks());

describe('activity observability contract', () => {
  it('accepts complete retained aggregates, fractions, zero samples and separate failure levels', () => {
    const data = report();
    expect(activityObservabilitySchema.parse(data)).toEqual(data);
    expect(activityObservabilitySchema.parse(emptyReport())).toEqual(emptyReport());
    expect(data.failures).not.toHaveProperty('total');
    expect(data.durations.tool_execution.avg_ms).toBe(125.25);
    expect(data.durations.tool_execution.zero_count).toBe(1);
  });

  it('accepts all 365 inclusive calendar days without inventing execution completeness', () => {
    const data = emptyReport({ from: '2026-01-01', to: '2026-12-31' });
    expect(activityObservabilitySchema.parse(data).daily).toHaveLength(365);
    expect(data.coverage.execution_history_complete).toBe(false);
  });

  it('allows bounded top groups only when the exact remainder reconciles', () => {
    const data = emptyReport();
    data.coverage = { ...report().coverage, observed_event_count: 204 };
    data.daily[0] = { ...emptyDay(), event_count: 204, tool_start_count: 104 };
    data.event_types = {
      items: [
        { type: 'agent.tool.start', count: 104 },
        ...Array.from({ length: 49 }, (_, index) => ({ type: `event.${index}`, count: 2 })),
      ],
      other_count: 2,
      omitted_group_count: 2,
    };
    data.tools = {
      items: Array.from({ length: 50 }, (_, index) => ({
        tool_name: `tool_${index}`,
        kind: null,
        count: 2,
      })),
      other_count: 3,
      omitted_group_count: 2,
      missing_name_count: 1,
    };
    expect(activityObservabilitySchema.parse(data)).toEqual(data);
  });

  it('preserves exact unknown labels and nullable kinds without inferring tool semantics', () => {
    const data = report();
    data.event_types.items.push({ type: '', count: 1 });
    data.coverage.observed_event_count += 1;
    data.daily[0]!.event_count += 1;
    data.tools.items[2]!.tool_name = ' read ';
    data.tools.items[2]!.kind = null;
    expect(activityObservabilitySchema.parse(data)).toEqual(data);
  });

  it('uses Unicode codepoint length bounds matching PostgreSQL rather than UTF-16 units', () => {
    const data = report();
    data.tools.items[2]!.tool_name = '🛠'.repeat(128);
    data.tools.items[2]!.kind = '🛠'.repeat(80);
    expect(activityObservabilitySchema.safeParse(data).success).toBe(true);
    data.tools.items[2]!.tool_name += '🛠';
    expect(activityObservabilitySchema.safeParse(data).success).toBe(false);
    data.tools.items[2]!.tool_name = 'lookup';
    data.tools.items[2]!.kind += '🛠';
    expect(activityObservabilitySchema.safeParse(data).success).toBe(false);
  });

  it.each([-1, 0.1, Infinity, -Infinity, NaN, Number.MAX_SAFE_INTEGER + 1, '12', null, true])(
    'rejects nonfinite, unsafe or coerced counts %s',
    (count) => {
      const data = report();
      expect(
        activityObservabilitySchema.safeParse({
          ...data,
          coverage: { ...data.coverage, observed_event_count: count },
        }).success,
      ).toBe(false);
      expect(
        activityObservabilitySchema.safeParse({
          ...data,
          daily: [{ ...data.daily[0], event_count: count }],
        }).success,
      ).toBe(false);
    },
  );

  const invalidReports: [string, (data: ProjectActivityAnalytics) => void][] = [
    [
      'missing daily rows',
      (data) => {
        data.daily = [];
      },
    ],
    [
      'truncated calendar',
      (data) => {
        data.window.to = '2026-10-24';
      },
    ],
    [
      'wrong date',
      (data) => {
        data.daily[0]!.date = '2026-10-22';
      },
    ],
    [
      'reversed window',
      (data) => {
        data.window.from = '2026-10-24';
      },
    ],
    [
      'invalid calendar date',
      (data) => {
        data.window.from = '2026-02-29';
      },
    ],
    [
      'non-calendar window',
      (data) => {
        data.window.from = 'today';
      },
    ],
    [
      'more than 365 days',
      (data) => {
        data.window.from = '2025-01-01';
      },
    ],
    [
      'duplicate days',
      (data) => {
        data.window.to = '2026-10-24';
        data.daily.push({ ...data.daily[0]! });
      },
    ],
    [
      'observed total mismatch',
      (data) => {
        data.coverage.observed_event_count = 13;
      },
    ],
    [
      'event groups mismatch',
      (data) => {
        data.event_types.items[0]!.count = 5;
      },
    ],
    [
      'unexplained omitted events',
      (data) => {
        data.event_types.other_count = 1;
      },
    ],
    [
      'unexplained omitted groups',
      (data) => {
        data.tools.omitted_group_count = 1;
      },
    ],
    [
      'truncated top group',
      (data) => {
        data.event_types.other_count = 1;
        data.event_types.omitted_group_count = 1;
      },
    ],
    [
      'impossible omitted count',
      (data) => {
        data.tools.other_count = 1;
        data.tools.omitted_group_count = 2;
      },
    ],
    [
      'duplicate event types',
      (data) => {
        data.event_types.items[1]!.type = data.event_types.items[0]!.type;
      },
    ],
    [
      'duplicate tools',
      (data) => {
        data.tools.items[1] = { ...data.tools.items[0]! };
      },
    ],
    [
      'missing tool groups',
      (data) => {
        data.tools.items.pop();
      },
    ],
    [
      'missing name count mismatch',
      (data) => {
        data.tools.missing_name_count = 1;
      },
    ],
    [
      'too many tool starts',
      (data) => {
        data.daily[0]!.tool_start_count = 13;
      },
    ],
    [
      'file read total mismatch',
      (data) => {
        data.file_reads[0]!.count = 1;
      },
    ],
    [
      'duplicate file read categories',
      (data) => {
        data.file_reads[1]!.tool_name = 'read';
      },
    ],
    [
      'too many file reads',
      (data) => {
        data.daily[0]!.file_read_start_count = 6;
        data.file_reads[0]!.count = 6;
      },
    ],
    [
      'turn failure mismatch',
      (data) => {
        data.failures.turn_event_count = 2;
      },
    ],
    [
      'agent failure mismatch',
      (data) => {
        data.failures.agent_event_count = 2;
      },
    ],
    [
      'tool failure mismatch',
      (data) => {
        data.failures.tool_event_count = 3;
      },
    ],
    [
      'too many turn failure rows',
      (data) => {
        data.daily[0]!.turn_failure_count = 13;
        data.failures.turn_event_count = 13;
      },
    ],
    [
      'too many agent failure rows',
      (data) => {
        data.daily[0]!.agent_failure_count = 13;
        data.failures.agent_event_count = 13;
      },
    ],
    [
      'too many tool failure rows',
      (data) => {
        data.daily[0]!.tool_failure_count = 13;
        data.failures.tool_event_count = 13;
      },
    ],
    [
      'impossible unknown status total',
      (data) => {
        data.failures.tool_result_unknown_status_count = 13;
      },
    ],
    [
      'missing oldest timestamp',
      (data) => {
        data.coverage.oldest_observed_at = null;
      },
    ],
    [
      'missing newest timestamp',
      (data) => {
        data.coverage.newest_observed_at = null;
      },
    ],
    [
      'timestamp before window',
      (data) => {
        data.coverage.oldest_observed_at = '2026-10-22T23:59:59Z';
      },
    ],
    [
      'timestamp after window',
      (data) => {
        data.coverage.newest_observed_at = '2026-10-24T00:00:00Z';
      },
    ],
    [
      'reversed timestamps',
      (data) => {
        data.coverage.oldest_observed_at = '2026-10-23T23:59:59.999Z';
      },
    ],
    [
      'unparseable timestamp',
      (data) => {
        data.coverage.oldest_observed_at = 'not-a-date';
      },
    ],
    [
      'empty first occupied day',
      (data) => {
        data.window.from = '2026-10-22';
        data.daily.unshift(emptyDay('2026-10-22'));
        data.coverage.oldest_observed_at = '2026-10-22T01:00:00Z';
      },
    ],
    [
      'empty last occupied day',
      (data) => {
        data.window.to = '2026-10-24';
        data.daily.push(emptyDay('2026-10-24'));
        data.coverage.newest_observed_at = '2026-10-24T01:00:00Z';
      },
    ],
  ];

  it.each(invalidReports)('rejects %s instead of presenting a partial aggregate', (_, mutate) => {
    const data = report();
    mutate(data);
    expect(activityObservabilitySchema.safeParse(data).success).toBe(false);
  });

  it.each([
    ['agent.tool.start', 'custom.start'],
    ['agent.tool.complete', 'custom.complete'],
    ['turn.completed', 'custom.completed'],
    ['turn.failed', 'custom.failed'],
    ['agent.done', 'custom.done'],
    ['agent.tool.result', 'custom.result'],
  ])('rejects semantic counts inconsistent with %s event groups', (type, replacement) => {
    const data = report();
    data.event_types.items.find((item) => item.type === type)!.type = replacement;
    if (type === 'agent.tool.result') data.failures.tool_result_unknown_status_count = 2;
    expect(activityObservabilitySchema.safeParse(data).success).toBe(false);
  });

  it('does not attribute exact file reads to a wrong or absent knowledge tool group', () => {
    const data = report();
    data.tools.items[0]!.kind = 'client';
    expect(activityObservabilitySchema.safeParse(data).success).toBe(false);
    data.tools.items[0]!.kind = 'knowledge';
    data.tools.items[0]!.count = 1;
    data.tools.missing_name_count = 1;
    expect(activityObservabilitySchema.safeParse(data).success).toBe(false);
  });

  it('uses exact present event groups even when unrelated groups are omitted', () => {
    const data = report();
    data.event_types.items.push({ type: 'turn.cancelled', count: 1 });
    data.event_types.items.push(
      ...Array.from({ length: 42 }, (_, index) => ({ type: `custom.${index}`, count: 1 })),
    );
    data.event_types.other_count = 1;
    data.event_types.omitted_group_count = 1;
    data.coverage.observed_event_count += 44;
    data.daily[0]!.event_count += 44;
    expect(activityObservabilitySchema.safeParse(data).success).toBe(false);
    data.durations.turn_execution.candidate_count += 1;
    data.durations.turn_execution.missing_count += 1;
    expect(activityObservabilitySchema.safeParse(data).success).toBe(true);
  });

  it('rejects invented execution completeness, wrong sources and unknown payload metadata', () => {
    const data = report();
    for (const coverage of [
      { ...data.coverage, execution_history_complete: true },
      { ...data.coverage, aggregation: 'first_page' },
      { ...data.coverage, source: 'usage' },
      { ...data.coverage, configured_retention_days: 0 },
    ])
      expect(activityObservabilitySchema.safeParse({ ...data, coverage }).success).toBe(false);
    expect(
      activityObservabilitySchema.safeParse({ ...data, prompt: 'must not leak' }).success,
    ).toBe(false);
    expect(
      activityObservabilitySchema.safeParse({
        ...data,
        tools: { ...data.tools, output: 'must not leak' },
      }).success,
    ).toBe(false);
    expect(
      activityObservabilitySchema.safeParse({
        ...data,
        window: { ...data.window, timezone: 'Europe/Rome' },
      }).success,
    ).toBe(false);
  });

  it('rejects known timestamps when no events were observed', () => {
    const data = emptyReport();
    data.coverage.newest_observed_at = '2026-10-23T12:00:00Z';
    expect(activityObservabilitySchema.safeParse(data).success).toBe(false);
  });

  it('rejects an overflowed sum even when every individual count is safe', () => {
    const data = emptyReport({ from: '2026-10-22', to: '2026-10-23' });
    data.daily.forEach((day) => {
      day.event_count = Number.MAX_SAFE_INTEGER;
    });
    data.coverage = { ...report().coverage, observed_event_count: Number.MAX_SAFE_INTEGER };
    data.event_types.items = [{ type: 'custom', count: Number.MAX_SAFE_INTEGER }];
    expect(activityObservabilitySchema.safeParse(data).success).toBe(false);
  });
});

describe('activity duration consistency', () => {
  const invalidDurations: [string, (distribution: ActivityDurationDistribution) => void][] = [
    [
      'candidate mismatch',
      (distribution) => {
        distribution.candidate_count = 4;
      },
    ],
    [
      'sample mismatch',
      (distribution) => {
        distribution.sample_count = 3;
      },
    ],
    [
      'zero exceeds samples',
      (distribution) => {
        distribution.zero_count = 3;
      },
    ],
    [
      'zero exceeds first bin',
      (distribution) => {
        distribution.zero_count = 2;
      },
    ],
    [
      'wrong lower boundary',
      (distribution) => {
        distribution.buckets[1]!.lower_ms = 101;
      },
    ],
    [
      'wrong upper boundary',
      (distribution) => {
        distribution.buckets[1]!.upper_ms = 501;
      },
    ],
    [
      'truncated bins',
      (distribution) => {
        distribution.buckets = [];
      },
    ],
    [
      'null sampled minimum',
      (distribution) => {
        distribution.min_ms = null;
      },
    ],
    [
      'null sampled maximum',
      (distribution) => {
        distribution.max_ms = null;
      },
    ],
    [
      'null sampled average',
      (distribution) => {
        distribution.avg_ms = null;
      },
    ],
    [
      'null sampled median',
      (distribution) => {
        distribution.p50_ms = null;
      },
    ],
    [
      'null sampled percentile',
      (distribution) => {
        distribution.p95_ms = null;
      },
    ],
    [
      'average below minimum',
      (distribution) => {
        distribution.min_ms = 150;
      },
    ],
    [
      'average above maximum',
      (distribution) => {
        distribution.avg_ms = 300;
      },
    ],
    [
      'median below minimum',
      (distribution) => {
        distribution.min_ms = 130;
        distribution.avg_ms = 200;
      },
    ],
    [
      'median above percentile',
      (distribution) => {
        distribution.p50_ms = 240;
      },
    ],
    [
      'percentile above maximum',
      (distribution) => {
        distribution.p95_ms = 300;
      },
    ],
    [
      'zero minimum with no zeros',
      (distribution) => {
        distribution.zero_count = 0;
      },
    ],
    [
      'count in impossible low bin',
      (distribution) => {
        distribution.min_ms = 150;
        distribution.avg_ms = 175;
        distribution.p50_ms = 175;
        distribution.zero_count = 0;
      },
    ],
    [
      'count in impossible high bin',
      (distribution) => {
        distribution.buckets[1]!.count = 0;
        distribution.buckets[7]!.count = 1;
      },
    ],
    [
      'too many candidates',
      (distribution) => {
        distribution.candidate_count = 13;
        distribution.missing_count = 11;
      },
    ],
  ];

  it.each(invalidDurations)('rejects %s', (_, mutate) => {
    const data = report();
    mutate(data.durations.tool_execution);
    expect(activityObservabilitySchema.safeParse(data).success).toBe(false);
  });

  it.each([-1, Infinity, NaN, Number.MAX_SAFE_INTEGER + 1, '0', false, {}])(
    'rejects malformed duration values %s',
    (value) => {
      const data = report();
      expect(
        activityObservabilitySchema.safeParse({
          ...data,
          durations: {
            ...data.durations,
            tool_execution: { ...data.durations.tool_execution, avg_ms: value },
          },
        }).success,
      ).toBe(false);
    },
  );

  it('accepts missing and invalid measurements without converting them into zero', () => {
    const data = report();
    data.durations.tool_execution = {
      ...emptyDuration(),
      candidate_count: 3,
      missing_count: 2,
      invalid_count: 1,
    };
    expect(activityObservabilitySchema.parse(data).durations.tool_execution).toMatchObject({
      sample_count: 0,
      zero_count: 0,
      avg_ms: null,
    });
    data.durations.tool_execution.avg_ms = 0;
    expect(activityObservabilitySchema.safeParse(data).success).toBe(false);
  });

  it('accepts the safe duration bound in the open-ended final histogram bin', () => {
    const data = report();
    data.durations.turn_execution = {
      ...emptyDuration(),
      candidate_count: 2,
      sample_count: 1,
      missing_count: 1,
      min_ms: Number.MAX_SAFE_INTEGER,
      max_ms: Number.MAX_SAFE_INTEGER,
      avg_ms: Number.MAX_SAFE_INTEGER,
      p50_ms: Number.MAX_SAFE_INTEGER,
      p95_ms: Number.MAX_SAFE_INTEGER,
    };
    data.durations.turn_execution.buckets[7]!.count = 1;
    expect(activityObservabilitySchema.safeParse(data).success).toBe(true);
  });
});

describe('activity aggregate requests', () => {
  it('isolates cache entries by company, project, window, key and chat', () => {
    const key = activityObservabilityQueryKey(scope, window);
    expect(key).toEqual([
      'management',
      testCompany.id,
      testProject.id,
      'activity',
      'observability',
      window.from,
      window.to,
      '',
      '',
    ]);
    expect(activityObservabilityQueryKey(scope, window, '')).toEqual(key);
    expect(activityObservabilityQueryKey({ ...scope, companyId: 'other' }, window)).not.toEqual(
      key,
    );
    expect(activityObservabilityQueryKey({ ...scope, projectId: 'other' }, window)).not.toEqual(
      key,
    );
    expect(activityObservabilityQueryKey(scope, { ...window, from: '2026-10-22' })).not.toEqual(
      key,
    );
    expect(activityObservabilityQueryKey(scope, { ...window, to: '2026-10-24' })).not.toEqual(key);
    expect(activityObservabilityQueryKey(scope, window, 'key-a')).not.toEqual(key);
    expect(activityObservabilityQueryKey(scope, window, 'key-a')).not.toEqual(
      activityObservabilityQueryKey(scope, window, 'key-b'),
    );
    expect(activityObservabilityQueryKey(scope, window, 'key-a', 'chat-a')).not.toEqual(
      activityObservabilityQueryKey(scope, window, 'key-a', 'chat-b'),
    );
  });

  it('requests analytics explicitly with encoded project scope and cancellation, without pagination', async () => {
    const data = report();
    const projectId = 'project /?#&';
    const mock = mockReport({ data }, 200, projectId);
    const get = vi.spyOn(apiClient, 'get');
    const signal = new AbortController().signal;
    await expect(getActivityObservability({ projectId, window, signal })).resolves.toEqual(data);
    expect(mock.requests).toHaveLength(1);
    expect(mock.requests[0]?.params).toEqual({
      view: 'analytics',
      from: window.from,
      to: window.to,
    });
    expect(headerValue(mock.requests[0]?.headers ?? {}, 'x-envai-project-id')).toBe(projectId);
    expect(get).toHaveBeenCalledWith(
      '/projects/project%20%2F%3F%23%26/logs',
      expect.objectContaining({ signal }),
    );
  });

  it('sends the exact optional key filter and treats an empty filter as unfiltered', async () => {
    const data = report();
    data.window.api_key_id = 'key /?&';
    const filtered = mockReport({ data });
    await expect(
      getActivityObservability({
        projectId: testProject.id,
        window,
        apiKeyId: data.window.api_key_id,
      }),
    ).resolves.toEqual(data);
    expect(filtered.requests[0]?.params).toEqual({
      view: 'analytics',
      from: window.from,
      to: window.to,
      api_key_id: 'key /?&',
    });
    const unfiltered = mockReport({ data: report() });
    await getActivityObservability({ projectId: testProject.id, window, apiKeyId: '' });
    expect(unfiltered.requests[0]?.params).not.toHaveProperty('api_key_id');
  });

  it.each([
    { from: '2026-02-29', to: window.to },
    { from: '2026-10-24', to: window.to },
    { from: '2026-01-01', to: '2027-01-01' },
    { from: 'not-a-date', to: window.to },
  ])('rejects invalid request windows without making a request %j', async (invalidWindow) => {
    const mock = mockReport();
    await expect(
      getActivityObservability({ projectId: testProject.id, window: invalidWindow }),
    ).rejects.toMatchObject({ kind: 'validation' });
    expect(mock.requests).toHaveLength(0);
  });

  it('sends the selected chat and rejects an unfiltered response for that chat', async () => {
    const data = report();
    data.window.chat_id = 'chat-1';
    const filtered = mockReport({ data });
    const args = { projectId: testProject.id, window, chatId: 'chat-1' };
    await expect(getActivityObservability(args)).resolves.toEqual(data);
    expect(filtered.requests[0]?.params).toEqual({
      view: 'analytics',
      from: window.from,
      to: window.to,
      chat_id: 'chat-1',
    });
    mockReport({ data: report() });
    await expect(getActivityObservability(args)).rejects.toMatchObject({ kind: 'server' });
  });

  it('does not treat a default logs page, raw report or pagination envelope as an aggregate', async () => {
    for (const data of [
      { data: [], meta: { current_page: 1, last_page: 2, per_page: 100, total: 120 } },
      report(),
      { data: report(), meta: { last_page: 2 } },
      { data: report(), links: { next: '/page/2' } },
    ]) {
      const mock = mockReport(data);
      await expect(
        getActivityObservability({ projectId: testProject.id, window }),
      ).rejects.toMatchObject({ kind: 'server' });
      expect(mock.requests).toHaveLength(1);
    }
  });

  it.each(['from', 'to', 'api_key_id', 'chat_id'] as const)(
    'rejects a valid report for mismatched %s',
    async (field) => {
      const data = emptyReport();
      if (field === 'from') {
        data.window.from = '2026-10-22';
        data.daily.unshift(emptyDay('2026-10-22'));
      }
      if (field === 'to') {
        data.window.to = '2026-10-24';
        data.daily.push(emptyDay('2026-10-24'));
      }
      if (field === 'api_key_id') data.window.api_key_id = 'other-key';
      if (field === 'chat_id') data.window.chat_id = 'unexpected-chat';
      mockReport({ data });
      await expect(
        getActivityObservability({ projectId: testProject.id, window }),
      ).rejects.toMatchObject({ kind: 'server' });
    },
  );

  it('rejects a server response ignoring the selected key', async () => {
    mockReport();
    await expect(
      getActivityObservability({ projectId: testProject.id, window, apiKeyId: 'key-a' }),
    ).rejects.toMatchObject({ kind: 'server' });
  });

  it.each([
    [401, 'unauthenticated'],
    [403, 'forbidden'],
    [404, 'notFound'],
    [422, 'validation'],
    [429, 'rateLimit'],
    [503, 'unavailable'],
  ] as const)('preserves upstream %s errors without a page fallback', async (status, kind) => {
    const mock = mockReport({ error: { type: kind } }, status);
    await expect(
      getActivityObservability({ projectId: testProject.id, window }),
    ).rejects.toMatchObject({ kind, status });
    expect(mock.requests).toHaveLength(1);
  });
});
