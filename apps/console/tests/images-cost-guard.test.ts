import { QueryClient } from '@tanstack/react-query';
import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  applySuppressedCostsToRows,
  beginCostRequestEpoch,
  isGenerationCostSuppressed,
  reconcileHistoryRowCost,
  reconcileListPageCosts,
  suppressGenerationCost,
} from '@/lib/images/cost-guard';
import { imageHistoryDetailQueryKey } from '@/lib/images/service';
import type { ImageHistoryRow } from '@/lib/images/schemas';

const scope = { companyId: 'cmp_1', projectId: 'prj_1' };

function makeRow(overrides: Partial<ImageHistoryRow> = {}): ImageHistoryRow {
  return {
    id: 'igr_1',
    project_id: 'prj_1',
    model: 'google/nano-banana-2',
    provider: 'replicate',
    status: 'succeeded',
    created_at: '2026-11-23T10:00:00+00:00',
    submitted_at: '2026-11-23T10:00:02+00:00',
    completed_at: '2026-11-23T10:00:10+00:00',
    expires_at: new Date(Date.now() + 60 * 60 * 1000).toISOString(),
    queue_ms: 2000,
    run_ms: 8000,
    total_ms: 10000,
    cost: { amount: '0.067000', currency: 'USD' },
    ...overrides,
  };
}

describe('cost-guard', () => {
  afterEach(() => {
    vi.useRealTimers();
  });

  it('keeps freshness watermark after recovery so earlier null or older priced replies cannot overwrite newer state', () => {
    const queryClient = new QueryClient();

    const epoch1 = beginCostRequestEpoch(queryClient);
    const epoch2 = beginCostRequestEpoch(queryClient);
    const epoch3 = beginCostRequestEpoch(queryClient);

    const redacted = reconcileHistoryRowCost(queryClient, scope, makeRow({ cost: null }), epoch2);
    expect(redacted.cost).toBeNull();
    expect(isGenerationCostSuppressed(queryClient, scope, 'igr_1')).toBe(true);

    const delayedPriced = reconcileListPageCosts(
      queryClient,
      scope,
      {
        data: [makeRow({ cost: { amount: '0.050000', currency: 'USD' } })],
        meta: { next_cursor: null },
      },
      epoch1,
    );
    expect(delayedPriced.data[0]?.cost).toBeNull();

    const recovered = reconcileListPageCosts(
      queryClient,
      scope,
      {
        data: [makeRow({ cost: { amount: '0.067000', currency: 'USD' } })],
        meta: { next_cursor: null },
      },
      epoch3,
    );
    expect(recovered.data[0]?.cost).toEqual({ amount: '0.067000', currency: 'USD' });
    expect(isGenerationCostSuppressed(queryClient, scope, 'igr_1')).toBe(false);

    const earlierNull = reconcileListPageCosts(
      queryClient,
      scope,
      { data: [makeRow({ cost: null })], meta: { next_cursor: null } },
      epoch2,
    );
    expect(earlierNull.data[0]?.cost).toEqual({ amount: '0.067000', currency: 'USD' });
    expect(isGenerationCostSuppressed(queryClient, scope, 'igr_1')).toBe(false);

    const earlierOldPrice = reconcileHistoryRowCost(
      queryClient,
      scope,
      makeRow({ cost: { amount: '0.050000', currency: 'USD' } }),
      epoch1,
    );
    expect(earlierOldPrice.cost).toEqual({ amount: '0.067000', currency: 'USD' });
  });

  it('prunes expired entries and bounds in-memory state size', () => {
    const queryClient = new QueryClient();
    const expiredEpoch = beginCostRequestEpoch(queryClient);
    reconcileHistoryRowCost(
      queryClient,
      scope,
      makeRow({
        id: 'igr_expired',
        cost: null,
        expires_at: new Date(Date.now() - 1000).toISOString(),
      }),
      expiredEpoch,
    );

    for (let index = 0; index < 520; index += 1) {
      const epoch = beginCostRequestEpoch(queryClient);
      reconcileHistoryRowCost(
        queryClient,
        scope,
        makeRow({ id: `igr_${index}`, cost: null }),
        epoch,
      );
    }

    expect(isGenerationCostSuppressed(queryClient, scope, 'igr_expired')).toBe(false);
    expect(isGenerationCostSuppressed(queryClient, scope, 'igr_0')).toBe(false);
    expect(isGenerationCostSuppressed(queryClient, scope, 'igr_519')).toBe(true);

    const suppressedRows = applySuppressedCostsToRows(queryClient, scope, [
      makeRow({ id: 'igr_519' }),
    ]);
    expect(suppressedRows[0]?.cost).toBeNull();

    suppressGenerationCost(queryClient, scope, 'igr_518');
    expect(isGenerationCostSuppressed(queryClient, scope, 'igr_518')).toBe(true);
  });

  it('redacts priced list and history rows that arrive after media expiry and scrubs warm caches', () => {
    vi.useFakeTimers({ shouldAdvanceTime: false });
    vi.setSystemTime(new Date('2026-11-23T10:00:00.000Z'));
    const queryClient = new QueryClient();
    const row = makeRow({ expires_at: '2026-11-23T10:00:00.500Z' });
    const detailKey = imageHistoryDetailQueryKey(scope, row.id);
    queryClient.setQueryData(detailKey, row);

    const epoch = beginCostRequestEpoch(queryClient);
    vi.setSystemTime(new Date('2026-11-23T10:00:01.000Z'));

    const page = reconcileListPageCosts(
      queryClient,
      scope,
      { data: [row], meta: { next_cursor: null } },
      epoch,
    );
    expect(page.data[0]?.cost).toBeNull();
    expect(queryClient.getQueryData<ImageHistoryRow>(detailKey)?.cost).toBeNull();

    const history = reconcileHistoryRowCost(queryClient, scope, row, epoch);
    expect(history.cost).toBeNull();
  });

  it('never resurrects cost from a stale priced reply after expiry', () => {
    vi.useFakeTimers({ shouldAdvanceTime: false });
    vi.setSystemTime(new Date('2026-11-23T10:00:00.000Z'));
    const queryClient = new QueryClient();
    const row = makeRow({ expires_at: '2026-11-23T10:00:00.500Z' });

    const staleEpoch = beginCostRequestEpoch(queryClient);
    const liveEpoch = beginCostRequestEpoch(queryClient);
    const live = reconcileHistoryRowCost(queryClient, scope, row, liveEpoch);
    expect(live.cost).toEqual({ amount: '0.067000', currency: 'USD' });

    vi.setSystemTime(new Date('2026-11-23T10:00:01.000Z'));
    const stale = reconcileListPageCosts(
      queryClient,
      scope,
      { data: [row], meta: { next_cursor: null } },
      staleEpoch,
    );
    expect(stale.data[0]?.cost).toBeNull();
  });
});
