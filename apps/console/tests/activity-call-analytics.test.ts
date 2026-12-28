import { describe, expect, it } from 'vitest';
import {
  aggregateCallActivity,
  listCallActivity,
  type CallActivityDay,
} from '@/lib/activity/call-analytics';
import { apiClient } from '@/lib/api/client';
import { createMockApi, headerValue } from './mock-api';
import { setTenancyMock, testProject } from './helpers';

const window = { from: '2026-10-21', to: '2026-10-22' };
const filters = {
  api_key_ids: ['key_01AAAAAAAAAAAAAAAAAAAAAAAA'],
  models: ['lab/model'],
  providers: ['deepseek'],
};
const daily: CallActivityDay[] = [
  {
    date: window.from,
    call_count: 2,
    input_tokens: 100,
    output_tokens: null,
    measured_input_calls: 2,
    measured_output_calls: 0,
    charged_calls: 1,
    customer_cost: { currency: 'EUR', amount: '0.000000000001' },
  },
  {
    date: window.to,
    call_count: 1,
    input_tokens: null,
    output_tokens: 0,
    measured_input_calls: 0,
    measured_output_calls: 1,
    charged_calls: 1,
    customer_cost: { currency: 'EUR', amount: '0.000000000000' },
  },
];

function mock(body: unknown) {
  setTenancyMock();
  const api = createMockApi([
    { method: 'get', url: `/projects/${testProject.id}/calls`, status: 200, data: body },
  ]);
  apiClient.defaults.adapter = api.adapter;
  return api;
}

describe('project call analytics', () => {
  it('requests a complete, filter-scoped analytics report rather than paginated call rows', async () => {
    const api = mock({ window: { ...window, timezone: 'UTC' }, daily });
    expect((await listCallActivity({ projectId: testProject.id, window, filters })).daily).toEqual(
      daily,
    );
    const request = api.requests[0]!;
    expect(headerValue(request.headers, 'x-envai-project-id')).toBe(testProject.id);
    expect(request.params).toEqual({
      ...window,
      view: 'analytics',
      'models[0]': 'lab/model',
      'providers[0]': 'deepseek',
      'api_key_ids[0]': filters.api_key_ids[0],
    });
  });

  it.each([
    { window: { ...window, timezone: 'UTC' }, daily: [] },
    { window: { ...window, timezone: 'UTC' }, daily: [...daily].reverse() },
    { window: { ...window, from: '2026-10-19', timezone: 'UTC' }, daily },
    {
      window: { ...window, timezone: 'UTC' },
      daily: [{ ...daily[0], charged_calls: 0 }, daily[1]],
    },
    {
      window: { ...window, timezone: 'UTC' },
      daily: [{ ...daily[0], customer_cost: { currency: 'USD', amount: '42' } }, daily[1]],
    },
  ])('rejects malformed, non-EUR or incomplete analytics (%j)', async (body) => {
    mock(body);
    await expect(
      listCallActivity({ projectId: testProject.id, window, filters }),
    ).rejects.toBeDefined();
  });

  it('shows observed EUR cost even when no wallet debit exists', () => {
    const totals = aggregateCallActivity([
      {
        ...daily[0]!,
        customer_cost: null,
        charged_calls: 0,
        provider_cost: { currency: 'EUR', amount: '0.012345678901' },
      },
    ]);
    expect(totals.cost).toBe('0.012345678901');
    expect(totals.spend).toBeNull();
  });

  it('aggregates currency exactly and keeps unknown and verified zero distinct', () => {
    expect(aggregateCallActivity(daily)).toEqual({
      calls: 3n,
      input: 100n,
      output: 0n,
      tokens: 100n,
      spend: '0.000000000001',
      cost: null,
    });
    expect(aggregateCallActivity([daily[1]!])).toEqual({
      calls: 1n,
      input: null,
      output: 0n,
      tokens: 0n,
      spend: '0.000000000000',
      cost: null,
    });
    expect(
      aggregateCallActivity([{ ...daily[0]!, input_tokens: null, customer_cost: null }]),
    ).toEqual({ calls: 2n, input: null, output: null, tokens: null, spend: null, cost: null });
    expect(aggregateCallActivity([])).toEqual({
      calls: 0n,
      input: 0n,
      output: 0n,
      tokens: 0n,
      spend: null,
      cost: null,
    });
  });
});
