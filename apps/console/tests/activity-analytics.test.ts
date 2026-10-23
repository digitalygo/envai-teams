import { describe, expect, it } from 'vitest';
import {
  activityChartSeries,
  activityCurrencies,
  activityMetricValue,
  formatActivityAmount,
  readActivityMetric,
} from '@/lib/activity/analytics';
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
