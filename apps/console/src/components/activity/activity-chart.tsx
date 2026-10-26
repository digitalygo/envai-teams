'use client';

import { useTranslations } from 'next-intl';
import {
  activityChartSeries,
  formatActivityAmount,
  type ActivityMetric,
} from '@/lib/activity/analytics';
import type { UsageReportDay } from '@/lib/overview/schemas';
import { cn } from '@/lib/cn';

export function ActivityChart({
  days,
  metric,
  currency,
  selectedDay,
  onSelectDay,
}: {
  days: readonly UsageReportDay[];
  metric: ActivityMetric;
  currency: string;
  selectedDay: string;
  onSelectDay: (day: string) => void;
}) {
  const t = useTranslations('activity');
  const series = activityChartSeries(days, metric, currency);
  const label = `${t(metric)}${metric === 'spend' && currency !== '' ? ` · ${currency}` : ''}`;
  const noValues = series.every((point) => point.value === null);
  return (
    <div className="mt-5">
      <p className="mb-2 text-xs font-medium text-ink-muted">{label}</p>
      {noValues && <p className="mb-3 text-sm text-ink-muted">{t('noCurrency')}</p>}
      <div className="overflow-x-auto pb-1">
        <div
          role="group"
          aria-label={`${t('chartTitle')} · ${label}`}
          className="relative flex h-48 items-stretch gap-1 border-b border-border"
          style={{ minWidth: `${Math.max(280, days.length * 24)}px` }}
        >
          {series[0]?.signed && (
            <span
              aria-hidden="true"
              className="absolute inset-x-0 top-1/2 border-t border-field-border"
            />
          )}
          {series.map((point) => {
            const value =
              point.value === null
                ? t('noObservation')
                : `${formatActivityAmount(point.value)}${metric === 'spend' ? ` ${currency}` : ''}`;
            const description = t('selectChartDay', { date: point.date, metric: t(metric), value });
            return (
              <button
                type="button"
                key={point.date}
                aria-label={description}
                title={description}
                aria-pressed={selectedDay === point.date}
                onClick={() => onSelectDay(selectedDay === point.date ? '' : point.date)}
                className={cn(
                  'relative min-w-6 flex-1 rounded-sm transition-colors hover:bg-surface-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent focus-visible:ring-inset',
                  selectedDay === point.date && 'bg-accent-soft ring-2 ring-accent ring-inset',
                )}
              >
                <span
                  aria-hidden="true"
                  className={cn(
                    'pointer-events-none absolute inset-x-1 rounded-t-sm bg-accent',
                    selectedDay !== '' && selectedDay !== point.date && 'opacity-50',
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
      <div className="mt-2 flex justify-between text-xs text-ink-muted">
        <span>{days[0]?.date}</span>
        <span>{days.at(-1)?.date}</span>
      </div>
      {series[0]?.signed && <p className="mt-2 text-xs text-ink-muted">{t('signedChart')}</p>}
    </div>
  );
}
