'use client';

import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslations } from 'next-intl';
import { useRouter, useSearchParams } from 'next/navigation';
import Link from 'next/link';
import { ArrowLeft, ArrowUpRight, RefreshCw } from 'lucide-react';
import { ActivityCallData } from '@/components/activity/activity-call-data';
import { ActivityGroupingSelect } from '@/components/activity/activity-grouping';
import { ActivityPeriod } from '@/components/activity/activity-period';
import { MultiSelect, multiSelectOptions } from '@/components/multi-select';
import { ResourceErrorState, ResourceState } from '@/components/resource-state';
import { Button } from '@/components/ui/button';
import { Field } from '@/components/ui/field';
import { Select } from '@/components/ui/select';
import { toApiError } from '@/lib/api/errors';
import { apiKeysQueryKey, listApiKeys } from '@/lib/apikeys/service';
import {
  callActivityQueryKey,
  listCallActivity,
  readCallActivityMetric,
} from '@/lib/activity/call-analytics';
import { readActivityGrouping } from '@/lib/activity/buckets';
import { validateActivityWindow } from '@/lib/activity/summary';
import { activityReportParams, readActivityWindow } from '@/lib/activity/url-state';
import type { ActivityWindow } from '@/lib/activity/service';
import {
  callFilterParams,
  callOptionsQueryKey,
  emptyCallFilters,
  listCallOptions,
  readCallFilters,
  type CallFilters,
} from '@/lib/calls/service';
import { providerName } from '@/lib/models/directory';
import { useProjectContext } from '@/lib/tenancy/project-context';
import { confirmNavigationLeave, guardNavigationClick } from '@/lib/tenancy/navigation-guard';
import type { TenancyScope } from '@/lib/tenancy/query-keys';

function reportFilters(params: URLSearchParams) {
  const values = new URLSearchParams(params);
  const legacyKeys = values.getAll('api_key_id');
  if (legacyKeys.length > 1 || (legacyKeys[0] && values.has('api_key_ids[0]'))) return null;
  if (legacyKeys[0]) values.set('api_key_ids[0]', legacyKeys[0]);
  return readCallFilters(values);
}

function reportFilterParams(filters: CallFilters) {
  const { api_key_ids: keys, ...others } = filters;
  return keys.length <= 1
    ? {
        ...callFilterParams({ ...others, api_key_ids: [] }),
        ...(keys[0] ? { api_key_id: keys[0] } : {}),
      }
    : callFilterParams(filters);
}

function ActivityFilters({
  filters,
  scope,
  window,
  onApply,
  onReset,
}: {
  filters: CallFilters;
  scope: TenancyScope;
  window: ActivityWindow;
  onApply: (filters: CallFilters) => void;
  onReset: () => void;
}) {
  const t = useTranslations('activity');
  const [draft, setDraft] = useState(filters);
  const options = useQuery({
    queryKey: callOptionsQueryKey(scope, window),
    queryFn: ({ signal }) => listCallOptions({ projectId: scope.projectId, window, signal }),
  });
  const apiKeys = useQuery({
    queryKey: apiKeysQueryKey(scope),
    queryFn: ({ signal }) => listApiKeys({ projectId: scope.projectId, signal }),
  });
  const keyOptions = multiSelectOptions({
    entries: (apiKeys.data ?? []).map(({ id, name }) => ({
      value: id,
      label: name,
      secondary: id,
    })),
    selected: draft.api_key_ids,
    missingLabel: (value) => t('historicalKey', { value }),
  });
  const keyLabel = draft.api_key_ids.length > 1 ? '__multiple' : (draft.api_key_ids[0] ?? '');
  return (
    <form
      aria-label={t('usageFilters')}
      className="grid items-end gap-3 rounded-xl border border-border bg-surface p-4 sm:grid-cols-2 xl:grid-cols-4"
      onSubmit={(event) => {
        event.preventDefault();
        onApply(draft);
      }}
    >
      <Field id="activity-api-key" label={t('keySelection')}>
        {(control) => (
          <Select
            {...control}
            value={keyLabel}
            onChange={(event) => {
              const value = event.target.value;
              setDraft((current) => ({ ...current, api_key_ids: value === '' ? [] : [value] }));
            }}
          >
            <option value="">{t('allKeys')}</option>
            {keyLabel === '__multiple' && (
              <option value={keyLabel} disabled>
                {t('multiCount', { count: draft.api_key_ids.length })}
              </option>
            )}
            {keyOptions.map(({ value, label, secondary }) => (
              <option key={value} value={value}>
                {secondary ? `${label} · ${secondary}` : label}
              </option>
            ))}
          </Select>
        )}
      </Field>
      {(['models', 'providers'] as const).map((dimension) => (
        <MultiSelect
          key={dimension}
          id={`activity-filter-${dimension}`}
          label={t(dimension === 'models' ? 'modelSelection' : 'providerSelection')}
          options={multiSelectOptions({
            entries: (options.data?.[dimension] ?? []).map((value) => ({
              value,
              label: dimension === 'providers' ? providerName(value) : value,
            })),
            selected: draft[dimension],
            missingLabel: (value) => (dimension === 'providers' ? providerName(value) : value),
          })}
          selected={draft[dimension]}
          onChange={(values) =>
            setDraft((current) => ({ ...current, [dimension]: values.slice(0, 50) }))
          }
          loading={options.isPending}
          error={options.isError && options.data === undefined}
          onRetry={() => void options.refetch()}
          keepOptionsVisible
        />
      ))}
      <div className="flex flex-wrap gap-2">
        <Button type="submit" size="sm">
          {t('filter')}
        </Button>
        <Button
          type="button"
          size="sm"
          variant="secondary"
          onClick={() => {
            setDraft(emptyCallFilters());
            onReset();
          }}
        >
          {t('clear')}
        </Button>
      </div>
      {apiKeys.isError && apiKeys.data === undefined && (
        <p role="status" className="text-xs text-ink-muted sm:col-span-2">
          {t('keyCatalogUnavailable')}
        </p>
      )}
    </form>
  );
}

function ActivityReport({
  scope,
  projectName,
  window,
  filters,
  mode,
}: {
  scope: TenancyScope;
  projectName: string;
  window: ActivityWindow;
  filters: CallFilters;
  mode: 'overview' | 'explore';
}) {
  const t = useTranslations('activity');
  const router = useRouter();
  const params = useSearchParams();
  const { hrefFor } = useProjectContext();
  const path = mode === 'explore' ? '/activity/explore' : '/activity';
  const metric = readCallActivityMetric(params.get('metric'));
  const grouping = readActivityGrouping(params.get('group'));
  const requestedDay = params.get('day') ?? '';
  const day =
    validateActivityWindow(requestedDay, requestedDay) &&
    requestedDay >= window.from &&
    requestedDay <= window.to
      ? requestedDay
      : '';
  const report = useQuery({
    queryKey: callActivityQueryKey(scope, window, filters),
    queryFn: ({ signal }) =>
      listCallActivity({ projectId: scope.projectId, window, filters, signal }),
  });

  function urlParams(
    nextWindow: ActivityWindow,
    nextFilters: CallFilters,
    changes: Record<string, string> = {},
  ) {
    return Object.fromEntries(
      Object.entries({
        ...activityReportParams(nextWindow),
        ...reportFilterParams(nextFilters),
        metric,
        day,
        group: grouping === 'day' ? '' : grouping,
        ...changes,
      }).filter(([, value]) => value !== ''),
    );
  }

  function navigate(changes: Record<string, string>, nextWindow = window, nextFilters = filters) {
    if (confirmNavigationLeave())
      router.push(hrefFor(path, urlParams(nextWindow, nextFilters, changes)), { scroll: false });
  }

  function apply(next: CallFilters) {
    if (JSON.stringify(callFilterParams(next)) === JSON.stringify(callFilterParams(filters))) {
      void report.refetch();
    } else {
      navigate({ day: '' }, window, next);
    }
  }

  return (
    <div className="flex min-w-0 flex-col gap-5">
      {mode === 'explore' && (
        <Link
          href={hrefFor('/activity', urlParams(window, filters))}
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
        <div className="flex items-center gap-2">
          <Button
            variant="ghost"
            size="sm"
            className="size-11 shrink-0 rounded-md p-0 sm:size-8"
            aria-label={t('refresh')}
            title={t('refresh')}
            disabled={report.isFetching}
            onClick={() => void report.refetch()}
          >
            <RefreshCw
              aria-hidden="true"
              className={report.isFetching ? 'size-4 motion-safe:animate-spin' : 'size-4'}
            />
          </Button>
          <ActivityPeriod
            window={window}
            onApply={(next) => {
              if (next.from === window.from && next.to === window.to) void report.refetch();
              else navigate({ day: '' }, next);
            }}
          />
        </div>
      </header>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="text-xs text-ink-muted">
          {window.from} → {window.to} · {t('timezone')}
        </p>
        <div className="flex flex-wrap items-center gap-3">
          <Link
            href={hrefFor('/calls', {
              ...activityReportParams(day === '' ? window : { from: day, to: day }),
              ...callFilterParams(filters),
            })}
            onClick={guardNavigationClick}
            className="inline-flex min-h-11 items-center gap-2 rounded-lg px-3 text-sm font-medium text-accent focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent"
          >
            {t('openCalls')}
            <ArrowUpRight aria-hidden="true" className="size-4" />
          </Link>
        </div>
      </div>
      {report.isRefetchError && (
        <div
          role="status"
          className="flex flex-wrap items-center gap-3 rounded-lg border border-border px-4 py-2 text-sm"
        >
          {t('refreshFailed')}
          <Button
            variant="secondary"
            disabled={report.isFetching}
            onClick={() => void report.refetch()}
          >
            {t('multiRetry')}
          </Button>
        </div>
      )}
      <ActivityFilters
        key={JSON.stringify(callFilterParams(filters))}
        filters={filters}
        scope={scope}
        window={window}
        onApply={apply}
        onReset={() => navigate({ day: '' }, window, emptyCallFilters())}
      />
      <div className="flex flex-wrap items-end gap-3">
        <div className="w-full sm:w-56">
          <ActivityGroupingSelect
            value={grouping}
            onChange={(value) => navigate({ group: value === 'day' ? '' : value })}
          />
        </div>
        {day && (
          <Button variant="secondary" onClick={() => navigate({ day: '' })}>
            {t('clearSelectedDay', { day })}
          </Button>
        )}
      </div>
      {report.isPending ? (
        <ResourceState variant="loading" title={t('loading')} />
      ) : report.data === undefined ? (
        <ResourceErrorState
          error={toApiError(report.error)}
          onRetry={() => void report.refetch()}
        />
      ) : (
        <ActivityCallData
          days={report.data.daily}
          day={day}
          grouping={grouping}
          exploreMetric={mode === 'explore' ? metric : undefined}
          exploreHref={(nextMetric) =>
            hrefFor('/activity/explore', urlParams(window, filters, { metric: nextMetric }))
          }
          onSelect={(bucket) => {
            if (bucket.from === bucket.to)
              navigate({ day: day === bucket.from ? '' : bucket.from });
            else navigate({ day: '', group: '' }, bucket);
          }}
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
  const filters = reportFilters(params);
  if (scope === null || project === null) return null;
  if (window === null || filters === null)
    return (
      <ResourceState
        variant="error"
        title={t(window === null ? 'windowError' : 'invalidCallFilters')}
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
      filters={filters}
    />
  );
}
