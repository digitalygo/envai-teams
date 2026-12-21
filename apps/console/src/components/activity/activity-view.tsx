'use client';

import { useRef } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslations } from 'next-intl';
import { useRouter, useSearchParams } from 'next/navigation';
import Link from 'next/link';
import { ArrowLeft, ArrowUpRight, RefreshCw } from 'lucide-react';
import { ActivityGroupingSelect } from '@/components/activity/activity-grouping';
import { ActivityUsageHighlights } from '@/components/activity/activity-usage-highlights';
import { ActivityPeriod } from '@/components/activity/activity-period';
import {
  ObservabilityDashboard,
  ObservationKeyFilter,
  ObservationVolume,
} from '@/components/activity/observability-dashboard';
import {
  activityObservabilityQueryKey,
  getActivityObservability,
  type ActivityObservability,
} from '@/lib/activity/observability';
import {
  ActivityKeyFilter,
  ActivitySummaryView,
} from '@/components/activity/activity-summary-view';
import { ResourceErrorState, ResourceState } from '@/components/resource-state';
import { Button } from '@/components/ui/button';
import {
  activityUsageQueryKey,
  getActivityUsage,
  type ActivityWindow,
} from '@/lib/activity/service';
import { readActivityMetric, activityCurrencies } from '@/lib/activity/analytics';
import { readActivityGrouping } from '@/lib/activity/buckets';
import { validateActivityWindow } from '@/lib/activity/summary';
import {
  activityReportParams,
  isSafeReportKeyId,
  readActivityWindow,
} from '@/lib/activity/url-state';
import type { ApiError } from '@/lib/api/errors';
import type { UsageReportDay } from '@/lib/overview/schemas';
import { useProjectContext } from '@/lib/tenancy/project-context';
import { confirmNavigationLeave, guardNavigationClick } from '@/lib/tenancy/navigation-guard';
import type { TenancyScope } from '@/lib/tenancy/query-keys';

function ActivityReport({
  scope,
  projectName,
  window,
  mode,
}: {
  scope: TenancyScope;
  projectName: string;
  window: ActivityWindow;
  mode: 'overview' | 'explore';
}) {
  const t = useTranslations('activity');
  const router = useRouter();
  const params = useSearchParams();
  const { hrefFor } = useProjectContext();
  const keyFilterRef = useRef<HTMLSelectElement>(null);
  const apiKeyId = params.get('api_key_id') ?? '';
  const path = mode === 'explore' ? '/activity/explore' : '/activity';
  const metric = readActivityMetric(params.get('metric'));
  const grouping = readActivityGrouping(params.get('group'));
  const requestedDay = params.get('day') ?? '';
  const day =
    validateActivityWindow(requestedDay, requestedDay) &&
    requestedDay >= window.from &&
    requestedDay <= window.to
      ? requestedDay
      : '';
  const allUsage = useQuery<UsageReportDay[], ApiError>({
    enabled: mode === 'explore',
    queryKey: activityUsageQueryKey(scope, window),
    queryFn: ({ signal }) => getActivityUsage({ projectId: scope.projectId, window, signal }),
  });
  const usage = useQuery<UsageReportDay[], ApiError>({
    queryKey: activityUsageQueryKey(scope, window, apiKeyId),
    queryFn: ({ signal }) =>
      getActivityUsage({ projectId: scope.projectId, window, apiKeyId, signal }),
  });
  const observations = useQuery<ActivityObservability, ApiError>({
    enabled: mode === 'overview',
    queryKey: activityObservabilityQueryKey(scope, window, apiKeyId),
    queryFn: ({ signal }) =>
      getActivityObservability({ projectId: scope.projectId, window, apiKeyId, signal }),
  });
  const detailWindow = day === '' ? window : { from: day, to: day };
  const focusedObservations = useQuery<ActivityObservability, ApiError>({
    enabled: mode === 'overview' && day !== '',
    queryKey: activityObservabilityQueryKey(scope, detailWindow, apiKeyId),
    queryFn: ({ signal }) =>
      getActivityObservability({
        projectId: scope.projectId,
        window: detailWindow,
        apiKeyId,
        signal,
      }),
  });
  const focusedReport = day === '' ? observations : focusedObservations;
  const currencies = activityCurrencies(usage.data ?? []);
  const currency = params.get('currency') ?? currencies[0] ?? '';

  function navigate(changes: Record<string, string>, nextWindow = window) {
    if (!confirmNavigationLeave()) return;
    if ('api_key_id' in changes) keyFilterRef.current?.focus();
    const next = {
      ...activityReportParams(nextWindow, apiKeyId),
      metric,
      currency,
      day,
      group: grouping === 'day' ? '' : grouping,
      ...changes,
    };
    const query = Object.fromEntries(Object.entries(next).filter(([, value]) => value !== ''));
    const href = hrefFor(path, query);
    router.push(href, { scroll: false });
  }

  function refresh() {
    void usage.refetch();
    if (mode === 'overview') {
      void observations.refetch();
      if (day !== '') void focusedObservations.refetch();
    } else if (apiKeyId !== '') {
      void allUsage.refetch();
    }
  }

  const visibleWindow = detailWindow;
  const groupedParams: Record<string, string> = grouping === 'day' ? {} : { group: grouping };
  const refreshError = [
    usage,
    ...(mode === 'overview' ? [observations, focusedReport] : [allUsage]),
  ].find((report) => report.isRefetchError)?.error;
  const refreshing =
    usage.isFetching ||
    (mode === 'overview'
      ? observations.isFetching || focusedObservations.isFetching
      : allUsage.isFetching);

  function openBucket(next: ActivityWindow) {
    navigate({ group: '', day: '' }, next);
  }
  const reportParams = {
    ...activityReportParams(window, apiKeyId),
    metric,
    ...(currency === '' ? {} : { currency }),
    ...groupedParams,
    ...(day === '' ? {} : { day }),
  };
  return (
    <div className="flex min-w-0 flex-col gap-6">
      {mode === 'explore' && (
        <Link
          href={hrefFor('/activity', reportParams)}
          onClick={guardNavigationClick}
          className="inline-flex min-h-11 items-center gap-2 self-start rounded-lg text-sm text-ink-muted hover:text-ink focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent"
        >
          <ArrowLeft aria-hidden="true" className="size-4" />
          {t('backToOverview')}
        </Link>
      )}
      <header className="flex flex-wrap items-start justify-between gap-4">
        <div className="flex flex-col gap-2">
          <p className="text-xs font-medium break-all text-ink-muted">{projectName}</p>
          <h1 className="text-[1.75rem] font-semibold tracking-tight">
            {t(mode === 'explore' ? 'exploreTitle' : 'title')}
          </h1>
          <p className="text-sm text-ink-muted">
            {t(mode === 'explore' ? 'exploreSubtitle' : 'overviewSubtitle')}
          </p>
        </div>
        <ActivityPeriod
          window={window}
          onApply={(next) => {
            if (next.from === window.from && next.to === window.to) refresh();
            else navigate({ day: '' }, next);
          }}
        />
      </header>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="text-xs text-ink-muted">
          {window.from} → {window.to} · {t('timezone')}
        </p>
        <div className="flex flex-wrap items-center gap-3">
          <Button
            variant="ghost"
            size="sm"
            className="size-11 shrink-0 rounded-md p-0 sm:size-8"
            aria-label={t('refresh')}
            title={t('refresh')}
            disabled={refreshing}
            onClick={refresh}
          >
            <RefreshCw
              aria-hidden="true"
              className={refreshing ? 'size-4 motion-safe:animate-spin' : 'size-4'}
            />
          </Button>
          {mode === 'overview' && (
            <Link
              href={hrefFor('/activity/explore', reportParams)}
              onClick={guardNavigationClick}
              className="inline-flex min-h-11 items-center rounded-lg px-3 text-sm font-medium text-ink-muted hover:text-ink focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent"
            >
              {t('openUsageAnalysis')}
            </Link>
          )}
          <Link
            href={hrefFor('/events', activityReportParams(visibleWindow, apiKeyId))}
            onClick={guardNavigationClick}
            className="inline-flex min-h-11 items-center gap-2 rounded-lg px-3 text-sm font-medium text-accent focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent"
          >
            {t('openEvents')}
            <ArrowUpRight aria-hidden="true" className="size-4" />
          </Link>
        </div>
      </div>
      {refreshError && (
        <div
          role="status"
          className="flex flex-wrap items-center gap-3 rounded-lg border border-border px-4 py-2 text-sm"
        >
          {t('refreshFailed')}
          <Button variant="secondary" disabled={refreshing} onClick={refresh}>
            {t('multiRetry')}
          </Button>
        </div>
      )}
      <div className="w-full sm:w-56">
        <ActivityGroupingSelect
          value={grouping}
          onChange={(value) => navigate({ group: value === 'day' ? '' : value })}
        />
      </div>
      {mode === 'explore' && (
        <ActivityKeyFilter
          days={allUsage.data ?? usage.data ?? []}
          apiKeyId={apiKeyId}
          selectedDay={day}
          keysUnavailable={allUsage.error !== null}
          onChange={navigate}
          selectRef={keyFilterRef}
        />
      )}
      {mode === 'overview' ? (
        <>
          <ObservationKeyFilter
            apiKeyId={apiKeyId}
            onChange={(id) => navigate({ api_key_id: id, day: '' })}
          />
          {usage.isPending ? (
            <ResourceState variant="loading" title={t('loading')} />
          ) : usage.data === undefined ? (
            <ResourceErrorState error={usage.error} onRetry={refresh} />
          ) : (
            <ActivityUsageHighlights
              days={day === '' ? usage.data : usage.data.filter((entry) => entry.date === day)}
              exploreHref={(nextMetric) =>
                hrefFor('/activity/explore', { ...reportParams, metric: nextMetric })
              }
            />
          )}
          {observations.isPending ? (
            <ResourceState variant="loading" title={t('observationLoading')} />
          ) : observations.data === undefined ? (
            <ResourceErrorState error={observations.error} onRetry={refresh} />
          ) : (
            <>
              <ObservationVolume
                report={observations.data}
                selectedDay={day}
                grouping={grouping}
                onBucket={openBucket}
                onSelectDay={(next) => navigate({ day: next })}
              />
              <div className="flex flex-wrap items-center justify-between gap-3">
                <h2 className="text-sm font-semibold">
                  {day === '' ? t('observationFullPeriod') : t('observationSelectedDay', { day })}
                </h2>
                {day !== '' && (
                  <Button variant="secondary" onClick={() => navigate({ day: '' })}>
                    {t('clearDay')}
                  </Button>
                )}
              </div>
              {focusedReport.isPending ? (
                <ResourceState variant="loading" title={t('observationLoading')} />
              ) : focusedReport.data === undefined ? (
                <ResourceErrorState error={focusedReport.error} onRetry={refresh} />
              ) : (
                <ObservabilityDashboard
                  report={focusedReport.data}
                  grouping={grouping}
                  eventsHref={(type) =>
                    hrefFor('/events', {
                      ...activityReportParams(detailWindow, apiKeyId),
                      ...(type === undefined ? {} : { type }),
                    })
                  }
                />
              )}
              <aside className="rounded-lg border border-border bg-surface px-5 py-4">
                <h2 className="text-sm font-medium">{t('observationCoverage')}</h2>
                <p className="mt-2 text-xs leading-relaxed text-ink-muted">
                  {t('observationCoverageHint', {
                    days: observations.data.coverage.configured_retention_days,
                  })}
                </p>
                <p className="mt-2 text-xs text-ink-muted">
                  {t('observationWindow', {
                    count: observations.data.coverage.observed_event_count,
                    from: window.from,
                    to: window.to,
                  })}
                </p>
              </aside>
            </>
          )}
        </>
      ) : usage.isPending ? (
        <ResourceState variant="loading" title={t('loading')} />
      ) : usage.data === undefined ? (
        <ResourceErrorState error={usage.error} onRetry={refresh} />
      ) : (
        <ActivitySummaryView
          days={usage.data}
          allDays={allUsage.data ?? usage.data}
          apiKeyId={apiKeyId}
          selectedDay={day}
          metric={metric}
          currency={currency}
          grouping={grouping}
          onBucket={openBucket}
          onChange={navigate}
        />
      )}
    </div>
  );
}

export function ActivityView({ mode = 'overview' }: { mode?: 'overview' | 'explore' }) {
  const t = useTranslations('activity');
  const { scope, project, hrefFor } = useProjectContext();
  const params = useSearchParams();
  const router = useRouter();
  const window = readActivityWindow(params);
  if (scope === null || project === null) return null;
  if (window === null || !isSafeReportKeyId(params.get('api_key_id') ?? ''))
    return (
      <ResourceState
        variant="error"
        title={t(window === null ? 'windowError' : 'secretKeyError')}
        action={{
          label: t('resetPeriod'),
          onClick: () => {
            if (confirmNavigationLeave())
              router.push(hrefFor(mode === 'explore' ? '/activity/explore' : '/activity'));
          },
        }}
      />
    );
  return (
    <ActivityReport
      key={`${scope.companyId}:${scope.projectId}`}
      scope={scope}
      mode={mode}
      projectName={project.name}
      window={window}
    />
  );
}
