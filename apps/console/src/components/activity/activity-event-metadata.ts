import type { ProjectLogEntry } from '@/lib/overview/schemas';
import { logAgentRole } from '@/lib/overview/summary';
import { recordedReasoningEffort } from '@/lib/models/reasoning-effort';

function metadataText(value: unknown): string | null {
  return typeof value === 'string' && value.trim().length > 0 ? value : null;
}

function metadataCount(value: unknown): number | null {
  return typeof value === 'number' && Number.isSafeInteger(value) && value >= 0 ? value : null;
}

function usageRecord(value: unknown): Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : {};
}

export function activityEventMetadata(entry: ProjectLogEntry) {
  const usage = usageRecord(entry.data.usage);
  return {
    role: logAgentRole(entry),
    model: metadataText(entry.data.model),
    reasoningEffort: recordedReasoningEffort(
      entry.type === 'agent.done'
        ? entry.data.requested_reasoning_effort
        : entry.data.reasoning_effort,
    ),
    status: metadataText(entry.data.status),
    finishReason: metadataText(entry.data.finish_reason),
    toolName: metadataText(entry.data.tool_name),
    durationMs: metadataCount(entry.data.duration_ms) ?? metadataCount(usage.duration_ms),
    inputTokens: metadataCount(usage.input_tokens),
    outputTokens: metadataCount(usage.output_tokens),
    toolCalls: metadataCount(usage.tool_calls),
  };
}
