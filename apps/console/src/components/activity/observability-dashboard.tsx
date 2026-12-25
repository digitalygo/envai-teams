'use client';

import { useState, type ReactNode } from 'react';
import { useTranslations } from 'next-intl';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import { Button } from '@/components/ui/button';
import {
  ObservationBars,
  ObservationTrend,
  formatObservation,
  type ObservationSeries,
} from '@/components/activity/observability-charts';
import type { ActivityObservability, ActivityObservabilityDay } from '@/lib/activity/observability';
import { activityBuckets, type ActivityGrouping } from '@/lib/activity/buckets';
import type { ActivityWindow } from '@/lib/activity/service';
import { isSafeReportKeyId } from '@/lib/activity/url-state';
import { guardNavigationClick } from '@/lib/tenancy/navigation-guard';

function ObservationCard({
  title,
  hint,
  children,
  action,
}: {
  title: string;
  hint: string;
  children: ReactNode;
  action?: ReactNode;
}) {
  return (
    <Card className="min-w-0">
      <CardHeader className="gap-3 px-5 py-4">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <CardTitle className="text-base">{title}</CardTitle>
          {action}
        </div>
        <p className="text-xs leading-relaxed text-ink-muted">{hint}</p>
      </CardHeader>
      <CardContent className="px-5 py-4">{children}</CardContent>
    </Card>
  );
}

const dailyMeasures = [
  'event_count',
  'tool_start_count',
  'file_read_start_count',
  'turn_failure_count',
  'agent_failure_count',
  'tool_failure_count',
] as const;

function dailyPoints(days: ActivityObservabilityDay[], grouping: ActivityGrouping) {
  return activityBuckets(days, grouping).map((bucket) => ({
    label: bucket.label,
    values: Object.fromEntries(
      dailyMeasures.map((key) => [key, bucket.days.reduce((total, day) => total + day[key], 0)]),
    ),
  }));
}

export function ObservationKeyFilter({
  apiKeyId,
  onChange,
}: {
  apiKeyId: string;
  onChange: (id: string) => void;
}) {
  const t = useTranslations('activity');
  const [draft, setDraft] = useState(apiKeyId);
  const [previousKey, setPreviousKey] = useState(apiKeyId);
  const [invalid, setInvalid] = useState(false);
  if (previousKey !== apiKeyId) {
    setPreviousKey(apiKeyId);
    setDraft(apiKeyId);
    setInvalid(false);
  }
  return (
    <form
      className="flex flex-wrap items-end gap-3"
      onSubmit={(event) => {
        event.preventDefault();
        if (!isSafeReportKeyId(draft)) {
          setInvalid(true);
          return;
        }
        setInvalid(false);
        onChange(draft.trim());
      }}
    >
      <label className="flex min-w-0 flex-1 flex-col gap-1.5 text-xs font-medium sm:max-w-80">
        {t('keyFilter')}
        <input
          name="api_key_id"
          aria-invalid={invalid}
          aria-describedby={invalid ? 'observation-key-error' : undefined}
          value={draft}
          onChange={(event) => setDraft(event.target.value)}
          autoComplete="off"
          spellCheck={false}
          className="min-h-11 rounded-lg border border-field-border bg-surface px-3 text-sm text-ink focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent"
        />
      </label>
      <Button type="submit" variant="secondary">
        {t('observationKeyApply')}
      </Button>
      {apiKeyId !== '' && (
        <Button type="button" variant="secondary" onClick={() => onChange('')}>
          {t('clearKey')}
        </Button>
      )}
      {invalid && (
        <p id="observation-key-error" role="alert" className="w-full text-sm text-danger">
          {t('secretKeyError')}
        </p>
      )}
      <p className="w-full text-xs text-ink-muted">{t('observationKeyHint')}</p>
    </form>
  );
}

export function ObservationVolume({
  report,
  selectedDay,
  grouping,
  onSelectDay,
  onBucket,
}: {
  report: ActivityObservability;
  selectedDay: string;
  grouping: ActivityGrouping;
  onSelectDay: (day: string) => void;
  onBucket: (window: ActivityWindow) => void;
}) {
  const t = useTranslations('activity');
  const [metric, setMetric] = useState('event_count');
  const buckets = activityBuckets(report.daily, grouping);
  const selectedLabel =
    buckets.find(({ from, to }) => selectedDay >= from && selectedDay <= to)?.label ?? '';

  function selectBucket(label: string) {
    if (label === '') {
      onSelectDay('');
      return;
    }
    const bucket = buckets.find((item) => item.label === label);
    if (bucket === undefined) return;
    if (bucket.from === bucket.to) onSelectDay(bucket.from);
    else onBucket({ from: bucket.from, to: bucket.to });
  }
  const labels: Record<string, string> = {
    event_count: t('observedEvents'),
    tool_start_count: t('observedTools'),
    file_read_start_count: t('observedReads'),
  };
  return (
    <ObservationCard
      title={t('eventVolume')}
      hint={t(grouping === 'day' ? 'eventVolumeHint' : 'eventVolumeGroupedHint')}
      action={
        <label className="flex items-center gap-2 text-xs text-ink-muted">
          {t('chartMeasure')}
          <select
            value={metric}
            onChange={(event) => setMetric(event.target.value)}
            className="min-h-10 max-w-56 rounded-lg border border-field-border bg-surface px-2 text-ink focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent"
          >
            {Object.entries(labels).map(([value, label]) => (
              <option key={value} value={value}>
                {label}
              </option>
            ))}
          </select>
        </label>
      }
    >
      <p className="text-3xl font-semibold tracking-tight tabular-nums">
        {formatObservation(
          report.daily.reduce(
            (sum, day) =>
              sum +
              (metric === 'tool_start_count'
                ? day.tool_start_count
                : metric === 'file_read_start_count'
                  ? day.file_read_start_count
                  : day.event_count),
            0,
          ),
        )}
        <span className="ml-3 text-xs font-normal text-ink-muted">{labels[metric]}</span>
      </p>
      <ObservationTrend
        title={t('eventVolume')}
        points={dailyPoints(report.daily, grouping)}
        axisLabel={t(grouping === 'day' ? 'day' : 'bucketWindow')}
        series={[{ key: metric, label: labels[metric]!, className: 'bg-accent' }]}
        selectedDay={selectedLabel}
        onSelectDay={selectBucket}
      />
    </ObservationCard>
  );
}

export function ObservabilityDashboard({
  report,
  grouping,
  eventsHref,
}: {
  report: ActivityObservability;
  grouping: ActivityGrouping;
  eventsHref: (type?: string) => string;
}) {
  const t = useTranslations('activity');
  const [durationScope, setDurationScope] = useState<'tool_execution' | 'turn_execution'>(
    'tool_execution',
  );
  const duration = report.durations[durationScope];
  const failureSeries: ObservationSeries[] = [
    { key: 'turn_failure_count', label: t('failureTurns'), className: 'bg-accent' },
    { key: 'agent_failure_count', label: t('failureAgents'), className: 'bg-ink-muted' },
    {
      key: 'tool_failure_count',
      label: t('failureTools'),
      className: 'bg-field-border ring-1 ring-inset ring-ink-muted',
    },
  ];
  const types = report.event_types.items.map((item) => ({
    key: item.type,
    label: item.type,
    count: item.count,
    href: eventsHref(item.type),
    onNavigate: guardNavigationClick,
  }));
  const tools = report.tools.items.map((item) => ({
    key: JSON.stringify([item.tool_name, item.kind]),
    label: `${item.tool_name} · ${item.kind ?? t('unknownToolKind')}`,
    count: item.count,
  }));
  const histogram = duration.buckets.map((bucket) => ({
    label:
      bucket.upper_ms === null
        ? t('durationBucketOpen', { lower: formatObservation(bucket.lower_ms) })
        : t('durationBucketClosed', {
            lower: formatObservation(bucket.lower_ms),
            upper: formatObservation(bucket.upper_ms),
          }),
    values: { count: bucket.count },
  }));
  return (
    <div className="grid min-w-0 grid-cols-1 gap-5 xl:grid-cols-2">
      <ObservationCard title={t('eventTypes')} hint={t('eventTypesHint')}>
        <ObservationBars
          title={t('eventTypes')}
          rows={[
            ...types,
            ...(report.event_types.other_count > 0
              ? [
                  {
                    key: 'other-types',
                    label: t('otherGroups'),
                    count: report.event_types.other_count,
                  },
                ]
              : []),
          ]}
        />
        {report.event_types.omitted_group_count > 0 && (
          <p className="mt-4 text-xs text-ink-muted">
            {t('omittedGroups', { count: report.event_types.omitted_group_count })}
          </p>
        )}
      </ObservationCard>
      <ObservationCard title={t('observedTools')} hint={t('observedToolsHint')}>
        <ObservationBars
          title={t('observedTools')}
          rows={[
            ...tools,
            ...(report.tools.other_count > 0
              ? [{ key: 'other-tools', label: t('otherGroups'), count: report.tools.other_count }]
              : []),
          ]}
        />
        {report.tools.omitted_group_count > 0 && (
          <p className="mt-4 text-xs text-ink-muted">
            {t('omittedGroups', { count: report.tools.omitted_group_count })}
          </p>
        )}
        {report.tools.missing_name_count > 0 && (
          <p className="mt-4 text-xs text-ink-muted">
            {t('missingToolName', { count: report.tools.missing_name_count })}
          </p>
        )}
      </ObservationCard>
      <ObservationCard title={t('observedFailures')} hint={t('observedFailuresHint')}>
        <dl className="grid grid-cols-3 gap-3">
          {[
            { label: t('failureTurns'), count: report.failures.turn_event_count },
            { label: t('failureAgents'), count: report.failures.agent_event_count },
            { label: t('failureTools'), count: report.failures.tool_event_count },
          ].map((item) => (
            <div key={item.label}>
              <dt className="text-xs text-ink-muted">{item.label}</dt>
              <dd className="mt-1 text-2xl font-semibold tabular-nums">
                {formatObservation(item.count)}
              </dd>
            </div>
          ))}
        </dl>
        <ObservationTrend
          title={t('observedFailures')}
          points={dailyPoints(report.daily, grouping)}
          axisLabel={t(grouping === 'day' ? 'day' : 'bucketWindow')}
          series={failureSeries}
        />
        {report.failures.tool_result_unknown_status_count > 0 && (
          <p className="mt-3 text-xs text-ink-muted">
            {t('unknownToolOutcome', { count: report.failures.tool_result_unknown_status_count })}
          </p>
        )}
      </ObservationCard>
      <ObservationCard
        title={t('measuredDurations')}
        hint={t('measuredDurationsHint')}
        action={
          <label className="sr-only" htmlFor="duration-scope">
            {t('durationScope')}
          </label>
        }
      >
        <select
          id="duration-scope"
          value={durationScope}
          onChange={(event) =>
            setDurationScope(
              event.target.value === 'turn_execution' ? 'turn_execution' : 'tool_execution',
            )
          }
          className="mb-4 min-h-11 w-full rounded-lg border border-field-border bg-surface px-3 text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent"
        >
          <option value="tool_execution">{t('durationTools')}</option>
          <option value="turn_execution">{t('durationTurns')}</option>
        </select>
        <dl className="grid grid-cols-3 gap-3">
          {[
            { label: t('durationAverage'), value: duration.avg_ms },
            { label: t('durationP50'), value: duration.p50_ms },
            { label: t('durationP95'), value: duration.p95_ms },
          ].map((item) => (
            <div key={item.label}>
              <dt className="text-xs text-ink-muted">{item.label}</dt>
              <dd className="mt-1 text-base font-semibold tabular-nums">
                {item.value === null ? t('noObservation') : `${formatObservation(item.value)} ms`}
              </dd>
            </div>
          ))}
        </dl>
        <ObservationTrend
          title={t('measuredDurations')}
          points={histogram}
          axisLabel={t('durationBucket')}
          showAllLabels
          series={[
            {
              key: 'count',
              label: t('durationSamples', { count: duration.sample_count }),
              className: 'bg-accent',
            },
          ]}
        />
        <p className="mt-2 text-xs text-ink-muted">
          {t('durationMissing', {
            missing: duration.missing_count,
            invalid: duration.invalid_count,
            zero: duration.zero_count,
          })}
        </p>
      </ObservationCard>
      <div className="min-w-0 xl:col-span-2">
        <ObservationCard title={t('fileReadActivity')} hint={t('fileReadActivityHint')}>
          <div className="grid min-w-0 gap-6 lg:grid-cols-[2fr_1fr]">
            <ObservationTrend
              title={t('fileReadActivity')}
              points={dailyPoints(report.daily, grouping)}
              axisLabel={t(grouping === 'day' ? 'day' : 'bucketWindow')}
              series={[
                { key: 'file_read_start_count', label: t('observedReads'), className: 'bg-accent' },
              ]}
            />
            <ObservationBars
              title={t('fileReadActivity')}
              rows={report.file_reads.map((item) => ({
                key: item.tool_name,
                label: item.tool_name,
                count: item.count,
              }))}
            />
          </div>
        </ObservationCard>
      </div>
    </div>
  );
}
