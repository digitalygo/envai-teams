import { describe, expect, it } from 'vitest';
import {
  activityChartSeries,
  activityCurrencies,
  activityMetricValue,
  formatActivityAmount,
  readActivityMetric,
} from '@/lib/activity/analytics';
import { activityBuckets, readActivityGrouping } from '@/lib/activity/buckets';
import { usageDay } from './overview-fixtures';

describe('interactive activity measures', () => {
  it('reads only supported metrics and preserves exact decimal values', () => {
    expect(readActivityMetric('turns')).toBe('turns');
    expect(readActivityMetric('spend')).toBe('spend');
    expect(readActivityMetric('tokens')).toBe('invocations');
    expect(readActivityMetric(null)).toBe('invocations');
    expect(formatActivityAmount('0.000000000001')).toBe('0.000000000001');
    expect(formatActivityAmount('12.500000000000')).toBe('12.5');
    expect(formatActivityAmount('0.000')).toBe('0');
    expect(formatActivityAmount('12')).toBe('12');
  });

  it('never merges currencies or treats absent costs as observed zeros', () => {
    const day = usageDay({
      invocation_count: 12,
      completion_count: 4,
      totals: [
        { currency: 'USD', amount: '0.12' },
        { currency: 'EUR', amount: '0.09' },
      ],
    });
    expect(activityCurrencies([day, day])).toEqual(['EUR', 'USD']);
    expect(activityMetricValue(day, 'invocations', '')).toBe('12');
    expect(activityMetricValue(day, 'turns', '')).toBe('4');
    expect(activityMetricValue(day, 'spend', 'USD')).toBe('0.12');
    expect(activityMetricValue(day, 'spend', 'GBP')).toBeNull();
  });

  it('computes visual proportions in bounded integers without converting monetary magnitudes to floats', () => {
    const series = activityChartSeries(
      [
        usageDay({
          totals: [
            { currency: 'USD', amount: '10000000000000000000000000000000000000000.000000000001' },
          ],
        }),
        usageDay({
          totals: [
            { currency: 'USD', amount: '20000000000000000000000000000000000000000.000000000002' },
          ],
        }),
      ],
      'spend',
      'USD',
    );
    expect(series.map((point) => point.height)).toEqual([50, 100]);
    expect(series[0]?.value).toBe('10000000000000000000000000000000000000000.000000000001');
  });

  it('sums repeated currency buckets exactly like the summary and daily details', () => {
    const day = usageDay({
      totals: [
        { currency: 'USD', amount: '0.100000000001' },
        { currency: 'USD', amount: '0.2' },
        { currency: 'EUR', amount: '12' },
      ],
    });
    expect(activityMetricValue(day, 'spend', 'USD')).toBe('0.300000000001');
    expect(activityChartSeries([day], 'spend', 'USD')[0]?.value).toBe('0.300000000001');
  });

  it('handles mixed scales, signed values, zero values and empty windows', () => {
    const series = activityChartSeries(
      [
        usageDay({ totals: [{ currency: 'USD', amount: '-0.100' }] }),
        usageDay({ totals: [{ currency: 'USD', amount: '0.2' }] }),
        usageDay(),
      ],
      'spend',
      'USD',
    );
    expect(series.map((point) => point.height)).toEqual([25, 50, 0]);
    expect(series[0]).toMatchObject({ negative: true, signed: true });
    expect(series[2]?.value).toBeNull();
    expect(activityChartSeries([usageDay()], 'invocations', '')[0]?.height).toBe(0);
    expect(activityChartSeries([], 'spend', 'USD')).toEqual([]);
  });
});

describe('UTC activity buckets', () => {
  const days = [
    usageDay({ date: '2026-11-29', totals: [{ currency: 'EUR', amount: '2' }] }),
    usageDay({
      date: '2026-11-30',
      invocation_count: 7,
      completion_count: 1,
      totals: [{ currency: 'USD', amount: '0.100000000001' }],
    }),
    usageDay({
      date: '2026-12-01',
      invocation_count: 3,
      completion_count: 2,
      totals: [{ currency: 'USD', amount: '-0.2' }],
    }),
    usageDay({ date: '2026-12-02', invocation_count: 0 }),
  ];

  it('uses Monday-based UTC weeks and calendar months clipped to included days', () => {
    expect(readActivityGrouping(null)).toBe('day');
    expect(readActivityGrouping('nonsense')).toBe('day');
    expect(readActivityGrouping('week')).toBe('week');
    expect(readActivityGrouping('month')).toBe('month');
    expect(activityBuckets(days, 'week').map(({ label }) => label)).toEqual([
      '2026-11-29',
      '2026-11-30 – 2026-12-02',
    ]);
    expect(activityBuckets(days, 'month').map(({ from, to }) => [from, to])).toEqual([
      ['2026-11-29', '2026-11-30'],
      ['2026-12-01', '2026-12-02'],
    ]);
  });

  it('sums counts and exact amounts across shared buckets and keeps unobserved cost missing', () => {
    expect(activityChartSeries(days, 'spend', 'USD', 'week').map(({ value }) => value)).toEqual([
      null,
      '-0.099999999999',
    ]);
    expect(activityChartSeries(days, 'turns', '', 'week')[1]?.value).toBe('3');
    expect(activityChartSeries(days, 'invocations', '', 'week')[1]?.value).toBe('10');
  });
});
