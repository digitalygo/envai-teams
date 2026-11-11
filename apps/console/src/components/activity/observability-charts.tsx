'use client';

import type { MouseEventHandler } from 'react';
import Link from 'next/link';
import { useTranslations } from 'next-intl';
import { cn } from '@/lib/cn';

export type ObservationSeries = {
  key: string;
  label: string;
  className: string;
};

export type ObservationPoint = {
  label: string;
  values: Record<string, number>;
};

const number = new Intl.NumberFormat('it-IT', { maximumFractionDigits: 2 });

export function formatObservation(value: number): string {
  return number.format(value);
}

export function ObservationTrend({
  title,
  points,
  series,
  selectedDay = '',
  onSelectDay,
  axisLabel,
  showAllLabels = false,
}: {
  title: string;
  points: ObservationPoint[];
  series: ObservationSeries[];
  selectedDay?: string;
  onSelectDay?: (day: string) => void;
  axisLabel?: string;
  showAllLabels?: boolean;
}) {
  const t = useTranslations('activity');
  const maximum = Math.max(
    1,
    ...points.flatMap((point) => series.map((item) => point.values[item.key] ?? 0)),
  );
  return (
    <div className="mt-5">
      <div className="mb-3 flex flex-wrap gap-x-4 gap-y-2 text-xs text-ink-muted">
        {series.map((item) => (
          <span key={item.key} className="inline-flex items-center gap-2">
            <span aria-hidden="true" className={cn('size-2.5 rounded-sm', item.className)} />
            {item.label}
          </span>
        ))}
      </div>
      <div className="flex gap-3">
        <div
          aria-hidden="true"
          className="flex h-48 min-w-7 flex-col justify-between text-right text-[10px] tabular-nums text-ink-muted"
        >
          <span>{formatObservation(maximum)}</span>
          <span>{formatObservation(maximum / 2)}</span>
          <span>0</span>
        </div>
        <div className="min-w-0 flex-1 overflow-x-auto pb-1">
          <div
            role="group"
            aria-label={title}
            className="relative flex h-48 items-stretch gap-1 border-b border-border bg-[linear-gradient(to_top,transparent_calc(50%-1px),var(--color-border)_50%,transparent_calc(50%+1px))]"
            style={{ minWidth: `${Math.max(220, points.length * (showAllLabels ? 70 : 14))}px` }}
          >
            {points.map((point) => {
              const description = `${point.label} · ${series.map((item) => `${item.label}: ${formatObservation(point.values[item.key] ?? 0)}`).join(' · ')}`;
              const bars = series.map((item) => {
                const value = point.values[item.key] ?? 0;
                return (
                  <span
                    key={item.key}
                    aria-hidden="true"
                    className={cn('min-w-0 flex-1 rounded-t-sm', item.className)}
                    style={{ height: `${(value / maximum) * 100}%` }}
                  />
                );
              });
              return onSelectDay === undefined ? (
                <div
                  key={point.label}
                  role="img"
                  aria-label={description}
                  title={description}
                  className="flex min-w-2 flex-1 items-end gap-px"
                >
                  {bars}
                </div>
              ) : (
                <button
                  key={point.label}
                  type="button"
                  aria-label={description}
                  title={description}
                  aria-pressed={selectedDay === point.label}
                  onClick={() => onSelectDay(selectedDay === point.label ? '' : point.label)}
                  className={cn(
                    'relative flex min-w-3 flex-1 items-end gap-px rounded-sm px-px hover:bg-surface-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent focus-visible:ring-inset',
                    selectedDay === point.label && 'bg-accent-soft ring-2 ring-accent ring-inset',
                    selectedDay !== '' && selectedDay !== point.label && 'opacity-50',
                  )}
                >
                  {bars}
                </button>
              );
            })}
          </div>
          {showAllLabels && (
            <div
              aria-hidden="true"
              className="mt-2 flex gap-1"
              style={{ minWidth: `${Math.max(220, points.length * 70)}px` }}
            >
              {points.map((point) => (
                <span
                  key={point.label}
                  className="min-w-0 flex-1 text-center text-[10px] text-ink-muted"
                >
                  {point.label}
                </span>
              ))}
            </div>
          )}
        </div>
      </div>
      {!showAllLabels && (
        <div className="mt-2 ml-10 flex justify-between text-[11px] text-ink-muted">
          <span>{points[0]?.label}</span>
          <span>{points.at(-1)?.label}</span>
        </div>
      )}
      <details className="mt-4 text-xs">
        <summary className="w-fit cursor-pointer rounded-sm py-2 text-ink-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent">
          {t('observationData')}
        </summary>
        <div className="mt-2 max-h-64 overflow-auto">
          <table className="w-full text-left tabular-nums">
            <caption className="sr-only">{title}</caption>
            <thead>
              <tr>
                <th scope="col" className="p-2">
                  {axisLabel ?? t('day')}
                </th>
                {series.map((item) => (
                  <th scope="col" key={item.key} className="p-2">
                    {item.label}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {points.map((point) => (
                <tr key={point.label} className="border-t border-border">
                  <th scope="row" className="p-2 font-normal">
                    {point.label}
                  </th>
                  {series.map((item) => (
                    <td key={item.key} className="p-2">
                      {formatObservation(point.values[item.key] ?? 0)}
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </details>
    </div>
  );
}

export function ObservationBars({
  title,
  rows,
}: {
  title: string;
  rows: {
    key: string;
    label: string;
    count: number;
    href?: string;
    onNavigate?: MouseEventHandler<HTMLAnchorElement>;
  }[];
}) {
  const t = useTranslations('activity');
  const maximum = Math.max(1, ...rows.map((row) => row.count));
  return rows.length === 0 ? (
    <p className="py-12 text-center text-sm text-ink-muted">{t('noObservations')}</p>
  ) : (
    <ul aria-label={title} className="mt-5 flex max-h-80 flex-col gap-4 overflow-y-auto pr-1">
      {rows.map((row) => {
        const content = (
          <>
            <span className="flex justify-between gap-4 text-xs">
              <span className="min-w-0 break-all font-medium">{row.label}</span>
              <span className="shrink-0 tabular-nums text-ink-muted">
                {formatObservation(row.count)}
              </span>
            </span>
            <span aria-hidden="true" className="mt-2 block h-2 rounded-sm bg-surface-muted">
              <span
                className="block h-full rounded-sm bg-accent"
                style={{ width: `${(row.count / maximum) * 100}%` }}
              />
            </span>
          </>
        );
        return (
          <li key={row.key}>
            {row.href === undefined ? (
              <div>{content}</div>
            ) : (
              <Link
                href={row.href}
                onClick={row.onNavigate}
                aria-label={`${row.label}: ${formatObservation(row.count)} · ${t('openEvents')}`}
                className="block rounded-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent hover:text-accent"
              >
                {content}
              </Link>
            )}
          </li>
        );
      })}
    </ul>
  );
}
