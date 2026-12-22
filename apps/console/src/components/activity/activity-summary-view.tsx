'use client';

import { useTranslations } from 'next-intl';
import { Activity, Check, CircleHelp, Coins, Layers3 } from 'lucide-react';
import type { ReactNode, Ref } from 'react';
import { summarizeActivity, sumActivityMoney } from '@/lib/activity/summary';
import { Field } from '@/components/ui/field';
import { Select } from '@/components/ui/select';
import { Button } from '@/components/ui/button';
import { ActivityChart } from '@/components/activity/activity-chart';
import {
  formatActivityAmount,
  activityCurrencies,
  type ActivityMetric,
} from '@/lib/activity/analytics';
import type { ActivityGrouping } from '@/lib/activity/buckets';
import type { ActivityWindow } from '@/lib/activity/service';
import type { MoneyLine, UsageReportDay } from '@/lib/overview/schemas';

export function ActivityMoney({
  lines,
  emptyLabel,
}: {
  lines: readonly MoneyLine[];
  emptyLabel: string;
}) {
  return lines.length === 0 ? (
    <span className="text-sm text-ink-muted">{emptyLabel}</span>
  ) : (
    <ul className="space-y-1">
      {sumActivityMoney(lines).map((line) => (
        <li key={line.currency} className="flex flex-wrap items-baseline gap-2">
          <span className="font-semibold break-all tabular-nums">
            {formatActivityAmount(line.amount)}
          </span>
          <span className="text-xs text-ink-muted">{line.currency}</span>
        </li>
      ))}
    </ul>
  );
}

function Metric({
  label,
  hint,
  icon,
  children,
}: {
  label: string;
  hint: string;
  icon: ReactNode;
  children: ReactNode;
}) {
  return (
    <div className="flex min-w-0 flex-col gap-3 rounded-xl border border-border bg-surface p-5">
      <dt className="flex items-center justify-between gap-2 text-sm text-ink-muted">
        {label}
        {icon}
      </dt>
      <dd className="flex flex-col gap-3">
        <div className="text-2xl font-semibold tracking-tight tabular-nums">{children}</div>
        <p className="text-xs leading-relaxed font-normal text-ink-muted">{hint}</p>
      </dd>
    </div>
  );
}

export function ActivityKeyFilter({
  days,
  apiKeyId,
  selectedDay,
  keysUnavailable,
  onChange,
  selectRef,
}: {
  days: readonly UsageReportDay[];
  apiKeyId: string;
  selectedDay: string;
  keysUnavailable: boolean;
  onChange: (changes: Record<string, string>) => void;
  selectRef: Ref<HTMLSelectElement>;
}) {
  const t = useTranslations('activity');
  const catalog = summarizeActivity(days);
  const keyIds = [
    ...new Set([
      ...catalog.byApiKey.map((key) => key.apiKeyId),
      ...(apiKeyId === '' ? [] : [apiKeyId]),
    ]),
  ];
  return (
    <section
      aria-label={t('keySelection')}
      className="flex flex-wrap items-end gap-3 rounded-xl border border-border bg-surface p-4"
    >
      <div className="min-w-0 flex-1 sm:max-w-md">
        <Field id="analytics-key" label={t('keySelection')}>
          {(control) => (
            <Select
              {...control}
              ref={selectRef}
              value={apiKeyId}
              onChange={(event) => onChange({ api_key_id: event.target.value })}
            >
              <option value="">{t('allKeys')}</option>
              {keyIds.map((id) => (
                <option key={id} value={id}>
                  {id}
                </option>
              ))}
            </Select>
          )}
        </Field>
      </div>
      {(apiKeyId !== '' || selectedDay !== '') && (
        <Button variant="secondary" onClick={() => onChange({ api_key_id: '', day: '' })}>
          {t('resetFilters')}
        </Button>
      )}
      {keysUnavailable && <p className="text-xs text-ink-muted">{t('keyCatalogUnavailable')}</p>}
    </section>
  );
}

export function ActivitySummaryView({
  days,
  allDays,
  apiKeyId,
  selectedDay,
  metric,
  currency,
  grouping = 'day',
  onBucket,
  onChange,
}: {
  days: readonly UsageReportDay[];
  allDays: readonly UsageReportDay[];
  apiKeyId: string;
  selectedDay: string;
  metric: ActivityMetric;
  currency: string;
  grouping?: ActivityGrouping;
  onBucket?: (window: ActivityWindow) => void;
  onChange: (changes: Record<string, string>) => void;
}) {
  const t = useTranslations('activity');
  const selectedDays = selectedDay === '' ? days : days.filter((day) => day.date === selectedDay);
  const summary = summarizeActivity(selectedDays);
  const ranking = summarizeActivity(
    selectedDay === '' ? allDays : allDays.filter((day) => day.date === selectedDay),
  );
  const activeKeys = ranking.byApiKey.filter((key) => key.invocations > 0);
  const currencies = activityCurrencies(days);
  return (
    <div className="flex min-w-0 flex-col gap-5">
      {(apiKeyId !== '' || selectedDay !== '') && (
        <div role="status" className="flex flex-wrap gap-2 text-xs">
          {apiKeyId !== '' && (
            <span className="max-w-full rounded-lg border border-border bg-surface px-3 py-2 break-all">
              {t('selectedKey')}: {apiKeyId}
            </span>
          )}
          {selectedDay !== '' && (
            <span className="rounded-lg border border-border bg-surface px-3 py-2">
              {t('selectedDay')}: {selectedDay}
            </span>
          )}
        </div>
      )}
      <h2 className="text-sm font-medium text-ink-muted">
        {selectedDay === '' ? t('periodTotals') : t('dayTotals', { date: selectedDay })}
      </h2>
      <dl className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
        <Metric
          label={t('spend')}
          hint={t('spendHint')}
          icon={<Coins aria-hidden="true" className="size-4 text-accent" />}
        >
          <ActivityMoney lines={summary.spend} emptyLabel={t('noCost')} />
        </Metric>
        <Metric
          label={t('invocations')}
          hint={t('invocationsHint')}
          icon={<Activity aria-hidden="true" className="size-4 text-accent" />}
        >
          {summary.invocations}
        </Metric>
        <Metric
          label={t('turns')}
          hint={t('turnsHint')}
          icon={<Layers3 aria-hidden="true" className="size-4 text-accent" />}
        >
          {summary.turns}
        </Metric>
        <Metric
          label={t('unknown')}
          hint={t('unknownHint')}
          icon={<CircleHelp aria-hidden="true" className="size-4 text-accent" />}
        >
          {summary.unknownInvocations}
        </Metric>
      </dl>
      <p className="text-xs text-ink-muted">
        {t('notSubmitted', { count: summary.notSubmittedInvocations })}
      </p>
      <section
        className="min-w-0 rounded-xl border border-border bg-surface p-5"
        aria-labelledby="activity-chart-title"
      >
        <div className="flex flex-wrap items-end justify-between gap-4">
          <div>
            <h2 id="activity-chart-title" className="text-base font-semibold">
              {t(grouping === 'day' ? 'chartTitle' : 'groupedChartTitle')}
            </h2>
            <p className="mt-1 max-w-xl text-xs leading-relaxed text-ink-muted">
              {t(grouping === 'day' ? 'chartHint' : 'groupedChartHint')}
            </p>
          </div>
          <div className="flex flex-wrap gap-3">
            <Field id="analytics-metric" label={t('metric')}>
              {(control) => (
                <Select
                  {...control}
                  value={metric}
                  onChange={(event) => onChange({ metric: event.target.value })}
                >
                  {(['invocations', 'turns', 'spend'] as const).map((value) => (
                    <option key={value} value={value}>
                      {t(value)}
                    </option>
                  ))}
                </Select>
              )}
            </Field>
            {metric === 'spend' && (
              <Field id="analytics-currency" label={t('currency')}>
                {(control) => (
                  <Select
                    {...control}
                    value={currency}
                    onChange={(event) => onChange({ currency: event.target.value })}
                  >
                    {currencies.length === 0 && <option value="">{t('noCost')}</option>}
                    {currency !== '' && !currencies.includes(currency) && (
                      <option value={currency}>{currency}</option>
                    )}
                    {currencies.map((value) => (
                      <option key={value} value={value}>
                        {value}
                      </option>
                    ))}
                  </Select>
                )}
              </Field>
            )}
          </div>
        </div>
        <ActivityChart
          days={days}
          metric={metric}
          grouping={grouping}
          onBucket={onBucket}
          currency={currency}
          selectedDay={selectedDay}
          onSelectDay={(day) => onChange({ day })}
        />
        <div className="mt-4 flex flex-wrap items-end gap-3">
          <Field id="analytics-day" label={t('selectDay')}>
            {(control) => (
              <Select
                {...control}
                value={selectedDay}
                onChange={(event) => onChange({ day: event.target.value })}
              >
                <option value="">{t('allDays')}</option>
                {days.map((day) => (
                  <option key={day.date} value={day.date}>
                    {day.date}
                  </option>
                ))}
              </Select>
            )}
          </Field>
          {selectedDay !== '' && (
            <Button variant="ghost" onClick={() => onChange({ day: '' })}>
              {t('clearDay')}
            </Button>
          )}
        </div>
        <details className="mt-4">
          <summary className="min-h-11 cursor-pointer py-3 text-sm text-accent focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent">
            {t('dailyData')}
          </summary>
          <div className="overflow-x-auto">
            <table className="w-full text-left text-sm">
              <thead>
                <tr className="border-b border-border text-xs text-ink-muted">
                  <th scope="col" className="p-2">
                    {t('day')}
                  </th>
                  <th scope="col" className="p-2">
                    {t('invocations')}
                  </th>
                  <th scope="col" className="p-2">
                    {t('turns')}
                  </th>
                  <th scope="col" className="p-2">
                    {t('spend')}
                  </th>
                </tr>
              </thead>
              <tbody>
                {days.map((day) => (
                  <tr key={day.date} className="border-b border-border last:border-b-0">
                    <th scope="row" className="p-2 font-normal">
                      <button
                        type="button"
                        onClick={() => onChange({ day: selectedDay === day.date ? '' : day.date })}
                        aria-pressed={selectedDay === day.date}
                        className="min-h-11 rounded px-2 text-accent focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent"
                      >
                        {day.date}
                      </button>
                    </th>
                    <td className="p-2 tabular-nums">{day.invocation_count}</td>
                    <td className="p-2 tabular-nums">{day.completion_count}</td>
                    <td className="p-2">
                      <ActivityMoney lines={day.totals} emptyLabel={t('noCost')} />
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </details>
      </section>
      <div className="grid min-w-0 grid-cols-1 gap-5 xl:grid-cols-2">
        <section
          className="min-w-0 rounded-xl border border-border bg-surface p-5"
          aria-labelledby="activity-keys-title"
        >
          <h2 id="activity-keys-title" className="text-base font-semibold">
            {t('keys')}
          </h2>
          <p className="mt-1 text-xs leading-relaxed text-ink-muted">{t('keysHint')}</p>
          {activeKeys.length === 0 ? (
            <p className="mt-5 text-sm text-ink-muted">{t('noKeys')}</p>
          ) : (
            <ol className="mt-4 divide-y divide-border">
              {activeKeys.slice(0, 5).map((key, index) => (
                <li key={key.apiKeyId}>
                  <button
                    type="button"
                    onClick={() =>
                      onChange({ api_key_id: apiKeyId === key.apiKeyId ? '' : key.apiKeyId })
                    }
                    aria-pressed={apiKeyId === key.apiKeyId}
                    aria-label={t('exploreKey', { key: key.apiKeyId })}
                    className="flex min-h-14 w-full items-center gap-3 rounded-lg px-2 py-3 text-left hover:bg-surface-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent"
                  >
                    <span className="text-xs text-ink-muted">{index + 1}</span>
                    <span
                      className="min-w-0 flex-1 truncate font-mono text-xs"
                      title={key.apiKeyId}
                    >
                      {key.apiKeyId}
                    </span>
                    <span className="text-sm tabular-nums">{key.invocations}</span>
                    {apiKeyId === key.apiKeyId && (
                      <Check aria-hidden="true" className="size-4 shrink-0 text-accent" />
                    )}
                  </button>
                </li>
              ))}
            </ol>
          )}
        </section>
        <section
          className="min-w-0 rounded-xl border border-border bg-surface p-5"
          aria-labelledby="activity-media-title"
        >
          <h2 id="activity-media-title" className="text-base font-semibold">
            {t('media')}
          </h2>
          <p className="mt-1 text-xs leading-relaxed text-ink-muted">{t('mediaHint')}</p>
          <div className="my-4 text-2xl">
            <ActivityMoney lines={summary.mediaSpend} emptyLabel={t('noCost')} />
          </div>
          <ul className="space-y-2 text-xs text-ink-muted">
            <li>{t('mediaPriced', { count: summary.mediaPricedObservations })}</li>
            <li>{t('mediaUnknown', { count: summary.mediaUnknownObservations })}</li>
            <li>{t('mediaCurrency', { count: summary.mediaUnknownCurrencyObservations })}</li>
          </ul>
        </section>
      </div>
      <details className="rounded-xl border border-border bg-surface p-4">
        <summary className="min-h-11 cursor-pointer py-3 text-sm font-medium focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent">
          {t('availability')}
        </summary>
        <p className="pb-2 text-sm leading-relaxed text-ink-muted">{t('availabilityBody')}</p>
      </details>
    </div>
  );
}
