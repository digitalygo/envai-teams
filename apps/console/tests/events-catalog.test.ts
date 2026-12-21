import { afterEach, describe, expect, it, vi } from 'vitest';
import { apiClient } from '@/lib/api/client';
import {
  activityEventTypesQueryKey,
  eventTypeCatalogLimit,
  eventTypeFilterValues,
  eventTypeLabel,
  eventTypeOptionLabel,
  getActivityEventTypes,
  knownEventTypes,
} from '@/lib/activity/events-catalog';
import { createMockApi, headerValue } from './mock-api';
import { testCompany, testProject } from './helpers';

const window = { from: '2026-10-01', to: '2026-10-07' };
const scope = { companyId: testCompany.id, projectId: testProject.id };

const knownTypes = [
  'ping',
  'chat.title.updated',
  'chat.cron.wakeup',
  'turn.started',
  'turn.completed',
  'turn.cancelled',
  'turn.failed',
  'turn.steered',
  'agent.started',
  'agent.plan',
  'agent.text.delta',
  'agent.text.done',
  'agent.reasoning.delta',
  'agent.reasoning.done',
  'agent.delegated',
  'agent.tool.start',
  'agent.tool.delta',
  'agent.tool.complete',
  'agent.tool.request',
  'agent.tool.result',
  'agent.escalate',
  'agent.escalation.result',
  'agent.artifact',
  'agent.context.compacting',
  'agent.context.compacted',
  'agent.done',
  'agent.failed',
  'approval.request',
  'approval.response',
  'approval.expire',
  'billing.limit_reached',
  'billing.credit_exhausted',
];

function mockCatalog(data: unknown, status = 200) {
  const mock = createMockApi([
    { method: 'get', url: `/projects/${testProject.id}/logs`, status, data },
  ]);
  apiClient.defaults.adapter = mock.adapter;
  return mock;
}

afterEach(() => {
  vi.restoreAllMocks();
});

describe('event type catalog query key', () => {
  it('is scoped by company, project and exact window', () => {
    const key = activityEventTypesQueryKey(scope, window);
    expect(key).toEqual([
      'management',
      testCompany.id,
      testProject.id,
      'activity',
      'log-filters',
      window.from,
      window.to,
    ]);
    expect(activityEventTypesQueryKey({ ...scope, projectId: 'other' }, window)).not.toEqual(key);
    expect(activityEventTypesQueryKey(scope, { ...window, to: '2026-10-08' })).not.toEqual(key);
    expect(activityEventTypesQueryKey(scope, window)).not.toEqual(
      activityEventTypesQueryKey(scope, { ...window, from: '2026-09-30' }),
    );
  });
});

describe('event type catalog service', () => {
  it('requests only the filters view for the window with project scope and cancellation', async () => {
    const mock = mockCatalog({ data: { types: ['turn.completed', 'alpha'] } });
    const get = vi.spyOn(apiClient, 'get');
    const signal = new AbortController().signal;

    await expect(
      getActivityEventTypes({ projectId: testProject.id, window, signal }),
    ).resolves.toEqual(['alpha', 'turn.completed']);

    expect(mock.requests).toHaveLength(1);
    expect(mock.requests[0]?.method).toBe('get');
    expect(mock.requests[0]?.params).toEqual({
      view: 'filters',
      from: window.from,
      to: window.to,
    });
    expect(headerValue(mock.requests[0]?.headers ?? {}, 'x-envai-project-id')).toBe(testProject.id);
    expect(get).toHaveBeenCalledWith(
      `/projects/${testProject.id}/logs`,
      expect.objectContaining({ signal }),
    );
  });

  it('accepts an empty catalog and canonicalizes duplicate types', async () => {
    mockCatalog({ data: { types: [] } });
    await expect(getActivityEventTypes({ projectId: testProject.id, window })).resolves.toEqual([]);

    mockCatalog({ data: { types: ['beta', 'alpha', 'beta'] } });
    await expect(getActivityEventTypes({ projectId: testProject.id, window })).resolves.toEqual([
      'alpha',
      'beta',
    ]);
  });

  it('fails closed on oversized, malformed or unwrapped catalog payloads', async () => {
    mockCatalog({
      data: {
        types: Array.from({ length: eventTypeCatalogLimit + 1 }, (_, index) => `type.${index}`),
      },
    });
    await expect(
      getActivityEventTypes({ projectId: testProject.id, window }),
    ).rejects.toMatchObject({
      kind: 'server',
    });

    mockCatalog({ data: { types: ['a'.repeat(81)] } });
    await expect(
      getActivityEventTypes({ projectId: testProject.id, window }),
    ).rejects.toMatchObject({
      kind: 'server',
    });

    mockCatalog({ data: { types: 'alpha' } });
    await expect(
      getActivityEventTypes({ projectId: testProject.id, window }),
    ).rejects.toMatchObject({
      kind: 'server',
    });
  });

  it('preserves upstream failures and rejects invalid windows without a request', async () => {
    mockCatalog({ error: { type: 'validation_error' } }, 422);
    await expect(
      getActivityEventTypes({ projectId: testProject.id, window }),
    ).rejects.toMatchObject({
      kind: 'validation',
    });

    const mock = mockCatalog({ data: { types: [] } });
    await expect(
      getActivityEventTypes({
        projectId: testProject.id,
        window: { from: '2026-01-01', to: '2027-01-01' },
      }),
    ).rejects.toMatchObject({ kind: 'validation' });
    await expect(
      getActivityEventTypes({
        projectId: testProject.id,
        window: { from: 'invalid', to: '2026-10-07' },
      }),
    ).rejects.toMatchObject({ kind: 'validation' });
    expect(mock.requests).toHaveLength(0);
  });
});

describe('known event type union', () => {
  it('matches the pinned canonical ATP fixture exactly and in order', () => {
    expect(knownTypes).toHaveLength(32);
    expect(knownEventTypes).toHaveLength(32);
    expect([...knownEventTypes]).toEqual(knownTypes);
  });

  it('labels every pinned canonical type through the shared map', () => {
    for (const type of knownTypes) {
      expect(eventTypeLabel(type)).not.toBe(type);
    }
  });
});

describe('event type filter values', () => {
  it('returns the full known catalog unchanged for empty observed and selected values', () => {
    const values = eventTypeFilterValues({ observed: [], selected: [] });
    expect(values).toEqual([...knownEventTypes]);
    expect(new Set(values).size).toBe(knownEventTypes.length);
  });

  it('orders known types first, observed extras sorted, then selected extras without duplicates', () => {
    const values = eventTypeFilterValues({
      observed: ['turn.control', 'agent.done', 'turn.control'],
      selected: ['zz.future', 'agent.done', 'aa.future'],
    });
    expect(values.slice(0, knownEventTypes.length)).toEqual([...knownEventTypes]);
    expect(values.slice(knownEventTypes.length)).toEqual([
      'turn.control',
      'zz.future',
      'aa.future',
    ]);
    expect(new Set(values).size).toBe(values.length);
  });

  it('never invents values outside known, observed and selected inputs', () => {
    const values = eventTypeFilterValues({ observed: ['a.custom'], selected: ['b.custom'] });
    const allowed = new Set([...knownEventTypes, 'a.custom', 'b.custom']);
    expect(values.every((value) => allowed.has(value))).toBe(true);
    expect(values).toContain('a.custom');
    expect(values).toContain('b.custom');
  });
});

describe('event type labels', () => {
  it('maps every known canonical ATP event type to a friendly italian label', () => {
    for (const type of knownTypes) {
      const label = eventTypeLabel(type);
      expect(label).not.toBe(type);
      expect(label).toMatch(/[A-Za-zÀ-ù]/);
    }
    expect(eventTypeLabel('turn.completed')).toBe('Turno completato');
    expect(eventTypeLabel('agent.tool.start')).toBe('Avvio strumento');
    expect(eventTypeLabel('agent.done')).toBe('Agente completato');
  });

  it('falls back to the readable canonical value for unknown future types', () => {
    expect(eventTypeLabel('future.event')).toBe('future.event');
    expect(eventTypeLabel('agent.tool.unknown')).toBe('agent.tool.unknown');
  });
});

describe('event type option labels', () => {
  it('appends the raw code to the friendly name for known types', () => {
    expect(eventTypeOptionLabel('turn.completed')).toBe('Turno completato · turn.completed');
    expect(eventTypeOptionLabel('agent.tool.start')).toBe('Avvio strumento · agent.tool.start');
    for (const type of knownTypes) {
      expect(eventTypeOptionLabel(type)).toBe(`${eventTypeLabel(type)} · ${type}`);
    }
  });

  it('keeps unknown future values as the unchanged raw fallback exactly once', () => {
    expect(eventTypeOptionLabel('future.event')).toBe('future.event');
    expect(eventTypeOptionLabel('future.event')).toBe(eventTypeLabel('future.event'));
    expect(eventTypeOptionLabel('agent.tool.unknown')).toBe('agent.tool.unknown');
  });
});
