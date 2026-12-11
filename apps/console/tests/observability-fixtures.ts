import {
  activityDurationBoundaries,
  activityFileReadTools,
  type ActivityDurationDistribution,
  type ActivityObservability,
} from '@/lib/activity/observability';
import type { ActivityWindow } from '@/lib/activity/service';

export function observationReport(
  window: ActivityWindow = { from: '2026-10-22', to: '2026-10-23' },
  apiKeyId = '',
  empty = false,
): ActivityObservability {
  const start = Date.parse(`${window.from}T00:00:00Z`);
  const length = (Date.parse(`${window.to}T00:00:00Z`) - start) / 86_400_000 + 1;
  const count = empty ? 0 : length;
  function duration(value: number): ActivityDurationDistribution {
    return {
      candidate_count: count,
      sample_count: count,
      missing_count: 0,
      invalid_count: 0,
      zero_count: 0,
      min_ms: count === 0 ? null : value,
      max_ms: count === 0 ? null : value,
      avg_ms: count === 0 ? null : value,
      p50_ms: count === 0 ? null : value,
      p95_ms: count === 0 ? null : value,
      buckets: activityDurationBoundaries.map((lower_ms, index) => ({
        lower_ms,
        upper_ms: activityDurationBoundaries[index + 1] ?? null,
        count:
          value >= lower_ms && value < (activityDurationBoundaries[index + 1] ?? Infinity)
            ? count
            : 0,
      })),
    };
  }
  return {
    window: { ...window, timezone: 'UTC', api_key_id: apiKeyId || null, chat_id: null },
    coverage: {
      source: 'retained_chat_events',
      aggregation: 'all_retained_matching_rows',
      execution_history_complete: false,
      configured_retention_days: 30,
      observed_event_count: 6 * count,
      oldest_observed_at: count === 0 ? null : `${window.from}T12:00:00Z`,
      newest_observed_at: count === 0 ? null : `${window.to}T12:05:00Z`,
    },
    daily: Array.from({ length }, (_, index) => ({
      date: new Date(start + index * 86_400_000).toISOString().slice(0, 10),
      event_count: empty ? 0 : 6,
      tool_start_count: empty ? 0 : 2,
      file_read_start_count: empty ? 0 : 1,
      turn_failure_count: empty ? 0 : 1,
      agent_failure_count: empty ? 0 : 1,
      tool_failure_count: empty ? 0 : 1,
    })),
    event_types: {
      items: empty
        ? []
        : [
            'agent.tool.start',
            'agent.tool.complete',
            'agent.tool.request',
            'agent.tool.result',
            'agent.done',
            'turn.failed',
          ].map((type) => ({ type, count })),
      other_count: 0,
      omitted_group_count: 0,
    },
    tools: {
      items: empty
        ? []
        : [
            { tool_name: 'read', kind: 'knowledge', count },
            { tool_name: 'lookup', kind: 'client', count },
          ],
      other_count: 0,
      omitted_group_count: 0,
      missing_name_count: 0,
    },
    failures: {
      turn_event_count: count,
      agent_event_count: count,
      tool_event_count: count,
      tool_result_unknown_status_count: 0,
    },
    durations: { tool_execution: duration(120), turn_execution: duration(1600) },
    file_reads: activityFileReadTools.map((tool_name) => ({
      tool_name,
      count: tool_name === 'read' ? count : 0,
    })),
  };
}
