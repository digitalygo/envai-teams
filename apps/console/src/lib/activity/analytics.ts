import type { UsageReportDay } from '@/lib/overview/schemas';
import { activityBuckets, type ActivityGrouping } from '@/lib/activity/buckets';
import { sumActivityMoney } from '@/lib/activity/summary';

export type ActivityMetric = 'invocations' | 'turns' | 'spend';

export function readActivityMetric(value: string | null): ActivityMetric {
  return value === 'turns' || value === 'spend' ? value : 'invocations';
}

export function formatActivityAmount(value: string): string {
  return value.includes('.') ? value.replace(/0+$/, '').replace(/\.$/, '') : value;
}

export function activityCurrencies(days: readonly UsageReportDay[]): string[] {
  return [...new Set(days.flatMap((day) => day.totals.map((line) => line.currency)))].sort();
}

export function activityMetricValue(
  day: UsageReportDay,
  metric: ActivityMetric,
  currency: string,
): string | null {
  if (metric === 'invocations') return String(day.invocation_count);
  if (metric === 'turns') return String(day.completion_count);
  return sumActivityMoney(day.totals).find((line) => line.currency === currency)?.amount ?? null;
}

export function activityChartSeries(
  days: readonly UsageReportDay[],
  metric: ActivityMetric,
  currency: string,
  grouping: ActivityGrouping = 'day',
) {
  const buckets = activityBuckets(days, grouping);
  return scaledActivityPoints(
    buckets.map((bucket) => ({
      date: bucket.label,
      value:
        grouping === 'day'
          ? activityMetricValue(bucket.days[0]!, metric, currency)
          : activityBucketValue(bucket.days, metric, currency),
    })),
  );
}

export function scaledActivityPoints(points: readonly { date: string; value: string | null }[]) {
  const values = points.map(({ date, value }) => {
    const [whole = '', fraction = ''] = (value ?? '0').split('.');
    return { date, value, units: BigInt(`${whole}${fraction}`), scale: fraction.length };
  });
  const scale = Math.max(0, ...values.map((value) => value.scale));
  const normalized = values.map((value) => value.units * 10n ** BigInt(scale - value.scale));
  const magnitudes = normalized.map((value) => (value < 0n ? -value : value));
  const maximum = magnitudes.reduce((max, value) => (value > max ? value : max), 0n);
  const signed = normalized.some((value) => value < 0n);
  return values.map((value, index) => ({
    date: value.date,
    value: value.value,
    negative: value.units < 0n,
    signed,
    height:
      maximum === 0n ? 0 : Number((magnitudes[index]! * 10000n) / maximum) / (signed ? 200 : 100),
  }));
}

function activityBucketValue(
  days: readonly UsageReportDay[],
  metric: ActivityMetric,
  currency: string,
) {
  if (metric === 'spend')
    return (
      sumActivityMoney(days.flatMap((day) => day.totals)).find((line) => line.currency === currency)
        ?.amount ?? null
    );
  const count = days.reduce(
    (total, day) =>
      total + BigInt(metric === 'turns' ? day.completion_count : day.invocation_count),
    0n,
  );
  return String(count);
}
