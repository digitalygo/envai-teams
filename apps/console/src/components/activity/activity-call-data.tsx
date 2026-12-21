'use client';

import Link from 'next/link';
import { ArrowUpRight } from 'lucide-react';
import { useTranslations } from 'next-intl';
import { formatActivityAmount, scaledActivityPoints } from '@/lib/activity/analytics';
import { activityBuckets, type ActivityGrouping } from '@/lib/activity/buckets';
import {
  aggregateCallActivity,
  callActivityMetrics,
  type CallActivityDay,
  type CallActivityMetric,
} from '@/lib/activity/call-analytics';
import type { ActivityWindow } from '@/lib/activity/service';
import { cn } from '@/lib/cn';
import { guardNavigationClick } from '@/lib/tenancy/navigation-guard';

const formatCount = (value: bigint) => value.toLocaleString('it-IT');

function metricValue(values: ReturnType<typeof aggregateCallActivity>, metric: CallActivityMetric) {
  if (metric === 'spend') return values.spend;
  if (metric === 'tokens') return values.tokens?.toString() ?? null;
  return values.calls.toString();
}

function displayValue(value: string, metric: CallActivityMetric) {
  if (metric === 'spend') return `${formatActivityAmount(value).replace('.', ',')} €`;
  return formatCount(BigInt(value));
}

function ActivityCallChart({
  days,
  metric,
  grouping,
  day,
  onSelect,
}: {
  days: readonly CallActivityDay[];
  metric: CallActivityMetric;
  grouping: ActivityGrouping;
  day: string;
  onSelect: (window: ActivityWindow) => void;
}) {
  const t = useTranslations('activity');
  const title = t(metric);
  const buckets = activityBuckets(days, grouping).map((bucket) => ({
    ...bucket,
    totals: aggregateCallActivity(bucket.days),
  }));
  const points = scaledActivityPoints(
    buckets.map(({ label, totals }) => ({ date: label, value: metricValue(totals, metric) })),
  );
  const hasValues = points.some((point) => point.value !== null);
  const selectedTotals = aggregateCallActivity(
    days.filter((entry) => day === '' || entry.date === day),
  );

  return (
    <section className="min-w-0 space-y-3 rounded-xl border border-border bg-surface p-4">
      <h2 className="text-sm font-semibold">{title}</h2>
      {!hasValues && <p className="text-sm text-ink-muted">{t('noObservation')}</p>}
      <div className="overflow-x-auto pb-2">
        <div
          role="group"
          aria-label={`${t(grouping === 'day' ? 'chartTitle' : 'groupedChartTitle')} · ${title}`}
          className="relative flex h-40 items-stretch gap-1 border-b border-border bg-[linear-gradient(to_top,transparent_calc(50%-1px),var(--color-border)_50%,transparent_calc(50%+1px))]"
          style={{ minWidth: `${Math.max(180, points.length * 22)}px` }}
        >
          {points.map((point, index) => {
            const bucket = buckets[index]!;
            const selected = day !== '' && day >= bucket.from && day <= bucket.to;
            const label = t('selectChartDay', {
              date: point.date,
              metric: title,
              value: point.value === null ? t('noObservation') : displayValue(point.value, metric),
            });
            return (
              <button
                key={point.date}
                type="button"
                aria-label={label}
                title={label}
                aria-pressed={selected}
                onClick={() => onSelect({ from: bucket.from, to: bucket.to })}
                className={cn(
                  'relative min-w-5 flex-1 rounded-sm hover:bg-surface-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent focus-visible:ring-inset',
                  selected && 'bg-accent-soft ring-2 ring-accent ring-inset',
                )}
              >
                <span
                  aria-hidden="true"
                  className={cn(
                    'pointer-events-none absolute inset-x-1 rounded-t-sm',
                    metric === 'spend'
                      ? 'bg-accent'
                      : metric === 'invocations'
                        ? 'bg-ink'
                        : 'bg-ink-muted',
                    day !== '' && !selected && 'opacity-50',
                  )}
                  style={{
                    height: `${point.height}%`,
                    ...(point.negative ? { top: '50%' } : { bottom: point.signed ? '50%' : '0' }),
                  }}
                />
              </button>
            );
          })}
        </div>
      </div>
      <div className="flex justify-between gap-2 text-xs text-ink-muted">
        <span>{days[0]?.date}</span>
        <span>{days.at(-1)?.date}</span>
      </div>
      {metric === 'tokens' && (
        <dl className="grid gap-1 border-t border-border pt-3 text-xs sm:grid-cols-2">
          {(['input', 'output'] as const).map((key) => {
            const value = selectedTotals[key];
            return (
              <div key={key} className="flex gap-2">
                <dt className="text-ink-muted">
                  {t(key === 'input' ? 'inputTokens' : 'outputTokens')}
                </dt>
                <dd className="tabular-nums">
                  {value === null ? t('noObservation') : formatCount(value)}
                </dd>
              </div>
            );
          })}
        </dl>
      )}
    </section>
  );
}

export function ActivityCallData({
  days,
  grouping,
  day,
  exploreMetric,
  exploreHref,
  onSelect,
}: {
  days: readonly CallActivityDay[];
  grouping: ActivityGrouping;
  day: string;
  exploreMetric?: CallActivityMetric;
  exploreHref: (metric: CallActivityMetric) => string;
  onSelect: (window: ActivityWindow) => void;
}) {
  const t = useTranslations('activity');
  const totals = aggregateCallActivity(day === '' ? days : days.filter((row) => row.date === day));
  const charts = exploreMetric === undefined ? callActivityMetrics : [exploreMetric];
  return (
    <>
      <section aria-label={t('usageHighlights')} className="grid gap-3 md:grid-cols-3">
        {callActivityMetrics.map((metric) => {
          const value = metricValue(totals, metric);
          return (
            <Link
              key={metric}
              href={exploreHref(metric)}
              aria-label={t('exploreMetric', { metric: t(metric) })}
              aria-current={exploreMetric === metric ? 'page' : undefined}
              onClick={guardNavigationClick}
              className="flex min-w-0 flex-col gap-2 rounded-xl border border-border bg-surface px-5 py-4 hover:border-accent focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent"
            >
              <span className="flex items-center justify-between gap-2 text-sm text-ink-muted">
                {t(metric)}
                <ArrowUpRight aria-hidden="true" className="size-4 shrink-0 text-accent" />
              </span>
              <span className="text-2xl font-semibold break-all tabular-nums">
                {value === null ? (
                  <span aria-label={t('noObservation')}>–</span>
                ) : (
                  displayValue(value, metric)
                )}
              </span>
            </Link>
          );
        })}
      </section>
      <div className={cn('grid min-w-0 gap-4', exploreMetric === undefined && 'xl:grid-cols-3')}>
        {charts.map((metric) => (
          <ActivityCallChart
            key={metric}
            days={days}
            metric={metric}
            grouping={grouping}
            day={day}
            onSelect={onSelect}
          />
        ))}
      </div>
    </>
  );
}
