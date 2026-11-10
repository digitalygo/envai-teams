import eventsMessages from '../../../messages/it/events.json';
import { z } from 'zod';
import { ApiError } from '@/lib/api/errors';
import { readResource } from '@/lib/api/request';
import { managementQueryKey, type TenancyScope } from '@/lib/tenancy/query-keys';
import { type ActivityWindow } from '@/lib/activity/service';
import { validateActivityWindow } from '@/lib/activity/summary';

export const eventTypeCatalogLimit = 1000;

const eventTypeCatalogSchema = z.object({
  types: z.array(z.string().min(1).max(80)).max(eventTypeCatalogLimit),
});

const eventTypeLabelKeys: Record<string, keyof typeof eventsMessages> = {
  ping: 'type_ping',
  'chat.title.updated': 'type_chat_title_updated',
  'chat.cron.wakeup': 'type_chat_cron_wakeup',
  'turn.started': 'type_turn_started',
  'turn.completed': 'type_turn_completed',
  'turn.cancelled': 'type_turn_cancelled',
  'turn.failed': 'type_turn_failed',
  'turn.steered': 'type_turn_steered',
  'agent.started': 'type_agent_started',
  'agent.plan': 'type_agent_plan',
  'agent.text.delta': 'type_agent_text_delta',
  'agent.text.done': 'type_agent_text_done',
  'agent.reasoning.delta': 'type_agent_reasoning_delta',
  'agent.reasoning.done': 'type_agent_reasoning_done',
  'agent.delegated': 'type_agent_delegated',
  'agent.tool.start': 'type_agent_tool_start',
  'agent.tool.delta': 'type_agent_tool_delta',
  'agent.tool.complete': 'type_agent_tool_complete',
  'agent.tool.request': 'type_agent_tool_request',
  'agent.tool.result': 'type_agent_tool_result',
  'agent.escalate': 'type_agent_escalate',
  'agent.escalation.result': 'type_agent_escalation_result',
  'agent.artifact': 'type_agent_artifact',
  'agent.context.compacting': 'type_agent_context_compacting',
  'agent.context.compacted': 'type_agent_context_compacted',
  'agent.done': 'type_agent_done',
  'agent.failed': 'type_agent_failed',
  'approval.request': 'type_approval_request',
  'approval.response': 'type_approval_response',
  'approval.expire': 'type_approval_expire',
  'billing.limit_reached': 'type_billing_limit_reached',
  'billing.credit_exhausted': 'type_billing_credit_exhausted',
};

export function eventTypeLabel(type: string): string {
  const key = eventTypeLabelKeys[type];
  return key === undefined ? type : eventsMessages[key];
}

export function eventTypeOptionLabel(type: string): string {
  const name = eventTypeLabel(type);
  return name === type ? type : `${name} · ${type}`;
}

export const knownEventTypes: readonly string[] = Object.keys(eventTypeLabelKeys);

export function eventTypeFilterValues(args: {
  observed: readonly string[];
  selected: readonly string[];
}): string[] {
  const known = new Set(knownEventTypes);
  const observedExtras = [...new Set(args.observed)].sort().filter((type) => !known.has(type));
  const knownAndObserved = new Set([...knownEventTypes, ...observedExtras]);
  const selectedExtras = [...new Set(args.selected.filter((type) => !knownAndObserved.has(type)))];
  return [...knownEventTypes, ...observedExtras, ...selectedExtras];
}

export function activityEventTypesQueryKey(scope: TenancyScope, window: ActivityWindow) {
  return managementQueryKey(scope, 'activity', 'log-filters', window.from, window.to);
}

export async function getActivityEventTypes(args: {
  projectId: string;
  window: ActivityWindow;
  signal?: AbortSignal;
}): Promise<string[]> {
  if (!validateActivityWindow(args.window.from, args.window.to)) {
    throw new ApiError('validation');
  }
  const catalog = await readResource({
    path: `/projects/${encodeURIComponent(args.projectId)}/logs`,
    projectId: args.projectId,
    params: { view: 'filters', from: args.window.from, to: args.window.to },
    signal: args.signal,
    schema: eventTypeCatalogSchema,
    envelope: 'wrapped',
  });
  return [...new Set(catalog.types)].sort();
}
