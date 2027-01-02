'use client';

import { useInfiniteQuery, useQuery } from '@tanstack/react-query';
import { useTranslations } from 'next-intl';
import { useRouter, useSearchParams } from 'next/navigation';
import { useEffect, useRef, useState } from 'react';
import { ActivityPeriod } from '@/components/activity/activity-period';
import { DataRefreshButton } from '@/components/data-refresh-button';
import { MultiSelect, multiSelectOptions } from '@/components/multi-select';
import { ResourceErrorState, ResourceState } from '@/components/resource-state';
import { Button } from '@/components/ui/button';
import { Dialog } from '@/components/ui/dialog';
import { type ActivityWindow } from '@/lib/activity/service';
import { activityReportParams, readActivityWindow } from '@/lib/activity/url-state';
import { apiKeysQueryKey, listApiKeys } from '@/lib/apikeys/service';
import { toApiError } from '@/lib/api/errors';
import { formatCallMoney } from '@/lib/calls/cost';
import {
  callFilterParams,
  callHistoryQueryKey,
  callOptionsQueryKey,
  emptyCallFilters,
  listCallHistory,
  listCallOptions,
  readCallFilters,
  type CallFilters,
  type CallHistoryRow,
} from '@/lib/calls/service';
import { formatUtcDateTime } from '@/lib/format-date';
import { formatTokens, providerName } from '@/lib/models/directory';
import { utcDaysAgo, utcToday } from '@/lib/overview/service';
import { confirmNavigationLeave } from '@/lib/tenancy/navigation-guard';
import { useProjectContext } from '@/lib/tenancy/project-context';
import type { TenancyScope } from '@/lib/tenancy/query-keys';

const columns = ['when', 'model', 'provider', 'tokens', 'cost', 'charge'] as const;

function CallDetails({ call, onClose }: { call: CallHistoryRow; onClose: () => void }) {
  const t = useTranslations('overview.calls');
  const h = useTranslations('overview.callHistory');
  const rows = [
    [t('columns.when'), formatUtcDateTime(call.started_at)],
    [t('columns.provider'), providerName(call.provider)],
    [h('reasoningEffort'), call.reasoning_effort],
    [t('columns.input'), formatTokens(call.input_tokens)],
    [h('inputCache'), formatTokens(call.cached_input_tokens)],
    [t('columns.output'), formatTokens(call.output_tokens)],
    [t('columns.cost'), formatCallMoney(call.cost)],
    ...(call.cost_provenance === 'tariff_calculated'
      ? [[t('costSource'), t('tariffEstimate')]]
      : []),
    [t('columns.charge'), formatCallMoney(call.customer_cost)],
    [h('key'), call.api_key_label],
    [h('status'), h(`states.${call.status}`)],
    [
      h('duration'),
      call.duration_ms === null ? null : h('durationMs', { duration: call.duration_ms }),
    ],
    ...(call.error_code ? [[h('errorCode'), call.error_code]] : []),
  ];
  return (
    <Dialog
      open
      title={call.model ?? h('details')}
      onClose={onClose}
      className="fixed inset-y-0 right-0 left-auto m-0 h-dvh max-h-dvh w-[min(100%,32.5rem)] max-w-full rounded-none"
    >
      <dl className="grid grid-cols-2 gap-4 text-sm">
        {rows.map(([label, value]) => (
          <div key={label} className="min-w-0 wrap-break-word">
            <dt className="text-ink-muted">{label}</dt>
            <dd>{value ?? t('missing')}</dd>
          </div>
        ))}
      </dl>
      <Button className="self-end" variant="secondary" onClick={onClose}>
        {h('close')}
      </Button>
    </Dialog>
  );
}

function CallsTable({
  rows,
  onSelect,
}: {
  rows: CallHistoryRow[];
  onSelect: (id: string) => void;
}) {
  const t = useTranslations('overview.calls');
  const h = useTranslations('overview.callHistory');
  const labels = {
    when: t('columns.when'),
    model: t('columns.model'),
    provider: t('columns.provider'),
    tokens: h('tokens'),
    cost: t('columns.cost'),
    charge: t('columns.charge'),
  };
  return (
    <table
      role="table"
      className="block w-full table-fixed border-collapse overflow-hidden rounded-xl bg-surface ring-1 ring-border lg:table"
    >
      <caption className="sr-only">{h('table')}</caption>
      <thead className="hidden lg:table-header-group">
        <tr className="border-b border-border bg-surface-muted/60 text-left text-xs text-ink-muted">
          {columns.map((column) => (
            <th key={column} scope="col" className="px-3 py-2 font-medium">
              {labels[column]}
            </th>
          ))}
        </tr>
      </thead>
      <tbody role="rowgroup" className="block lg:table-row-group">
        {rows.map((row) => {
          const values = {
            when: formatUtcDateTime(row.started_at),
            model: (
              <>
                <button
                  type="button"
                  className="cursor-pointer text-left font-medium text-accent underline-offset-4 hover:underline focus-visible:outline-2 focus-visible:outline-accent"
                  onClick={() => onSelect(row.id)}
                  aria-label={h('openCall', {
                    model: row.model ?? h('details'),
                    when: formatUtcDateTime(row.started_at) ?? '',
                  })}
                >
                  {row.model ?? h('details')}
                </button>
                {row.reasoning_effort != null && (
                  <span className="block text-ink-muted">
                    {h('reasoningEffort')}: {row.reasoning_effort}
                  </span>
                )}
              </>
            ),
            provider: providerName(row.provider),
            tokens: (
              <>
                <span>
                  {formatTokens(row.input_tokens) ?? t('missing')} /{' '}
                  {formatTokens(row.output_tokens) ?? t('missing')}
                </span>
                <span className="block text-ink-muted">
                  {h('cacheValue', {
                    value: formatTokens(row.cached_input_tokens) ?? t('missing'),
                  })}
                </span>
              </>
            ),
            cost:
              row.cost_provenance === 'tariff_calculated' && formatCallMoney(row.cost) !== null
                ? t('costWithEstimate', { amount: formatCallMoney(row.cost) ?? '' })
                : formatCallMoney(row.cost),
            charge: formatCallMoney(row.customer_cost),
          };
          return (
            <tr
              key={row.id}
              role="row"
              className="grid grid-cols-2 gap-x-4 gap-y-3 border-b border-border p-4 align-top last:border-b-0 lg:table-row lg:p-0"
            >
              {columns.map((column) => (
                <td
                  key={column}
                  role="cell"
                  className="min-w-0 text-xs leading-relaxed wrap-break-word text-ink lg:px-3 lg:py-3"
                >
                  <span className="mb-1 block font-medium text-ink-muted lg:hidden">
                    {labels[column]}
                  </span>
                  <span className="tabular-nums">{values[column] ?? t('missing')}</span>
                </td>
              ))}
            </tr>
          );
        })}
      </tbody>
    </table>
  );
}

function CallReport({
  scope,
  window,
  filters,
  onApply,
  onPeriod,
}: {
  scope: TenancyScope;
  window: ActivityWindow;
  filters: CallFilters;
  onApply: (filters: CallFilters) => void;
  onPeriod: (period: ActivityWindow) => void;
}) {
  const h = useTranslations('overview.callHistory');
  const t = useTranslations('overview.calls');
  const [draft, setDraft] = useState(filters);
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const loadMore = useRef<HTMLDivElement>(null);
  const options = useQuery({
    queryKey: callOptionsQueryKey(scope, window),
    queryFn: ({ signal }) => listCallOptions({ projectId: scope.projectId, window, signal }),
  });
  const apiKeys = useQuery({
    queryKey: apiKeysQueryKey(scope),
    queryFn: ({ signal }) => listApiKeys({ projectId: scope.projectId, signal }),
  });
  const calls = useInfiniteQuery({
    queryKey: callHistoryQueryKey(scope, window, filters),
    queryFn: ({ signal, pageParam }) =>
      listCallHistory({ projectId: scope.projectId, window, filters, cursor: pageParam, signal }),
    initialPageParam: null as string | null,
    getNextPageParam: (last, _all, _param, params) =>
      last.next_cursor === null || params.includes(last.next_cursor) ? undefined : last.next_cursor,
  });
  const { fetchNextPage, hasNextPage, isFetching, isFetchNextPageError } = calls;
  useEffect(() => {
    const element = loadMore.current;
    if (
      !element ||
      !hasNextPage ||
      isFetching ||
      isFetchNextPageError ||
      typeof IntersectionObserver === 'undefined'
    )
      return;
    const observer = new IntersectionObserver(
      (entries) => {
        if (entries.some((entry) => entry.isIntersecting)) {
          observer.disconnect();
          void fetchNextPage({ cancelRefetch: false });
        }
      },
      { rootMargin: '140px' },
    );
    observer.observe(element);
    return () => observer.disconnect();
  }, [fetchNextPage, hasNextPage, isFetching, isFetchNextPageError]);
  const rows = [
    ...new Map(
      calls.data?.pages.flatMap((page) => page.data.map((item) => [item.id, item] as const)),
    ).values(),
  ];
  const selected = rows.find((row) => row.id === selectedId);
  const fields = [
    {
      key: 'models',
      label: h('models'),
      entries: (options.data?.models ?? []).map((value) => ({ value, label: value })),
      query: options,
    },
    {
      key: 'providers',
      label: h('providers'),
      entries: (options.data?.providers ?? []).map((value) => ({
        value,
        label: providerName(value),
      })),
      query: options,
    },
    {
      key: 'api_key_ids',
      label: h('key'),
      entries: (apiKeys.data ?? []).map((key) => ({ value: key.id, label: key.name })),
      query: apiKeys,
    },
  ] as const;
  return (
    <>
      <header className="flex flex-wrap items-start justify-between gap-4">
        <CallHeading />
        <div className="ml-auto flex max-w-full items-center gap-2">
          <DataRefreshButton
            label={h('refresh')}
            refreshing={calls.isFetching || options.isFetching || apiKeys.isFetching}
            onRefresh={() =>
              void Promise.all([calls.refetch(), options.refetch(), apiKeys.refetch()])
            }
          />
          <ActivityPeriod window={window} onApply={onPeriod} />
        </div>
      </header>
      <form
        aria-label={h('filterForm')}
        className="grid items-end gap-3 rounded-xl border border-border bg-surface p-4 sm:grid-cols-2 xl:grid-cols-4"
        onSubmit={(event) => {
          event.preventDefault();
          if (
            JSON.stringify(callFilterParams(draft)) === JSON.stringify(callFilterParams(filters))
          ) {
            void calls.refetch();
          } else onApply(draft);
        }}
      >
        {fields.map(({ key, label, entries, query }) => (
          <MultiSelect
            key={key}
            id={`call-filter-${key}`}
            label={label}
            options={multiSelectOptions({
              entries,
              selected: draft[key],
              missingLabel: () => h('missingFilter'),
            })}
            selected={draft[key]}
            onChange={(values) =>
              setDraft((current) => ({ ...current, [key]: values.slice(0, 50) }))
            }
            loading={query.isPending}
            error={query.isError}
            onRetry={() => void query.refetch()}
            keepOptionsVisible
          />
        ))}
        <div className="flex flex-wrap gap-2">
          <Button type="submit" size="sm">
            {h('apply')}
          </Button>
          <Button
            type="button"
            variant="secondary"
            size="sm"
            onClick={() => {
              const empty = emptyCallFilters();
              setDraft(empty);
              if (Object.values(filters).some((values) => values.length > 0)) onApply(empty);
            }}
          >
            {h('reset')}
          </Button>
        </div>
      </form>
      {calls.isPending ? (
        <ResourceState variant="loading" title={t('loading')} />
      ) : calls.isError && rows.length === 0 ? (
        <ResourceErrorState error={toApiError(calls.error)} onRetry={() => void calls.refetch()} />
      ) : rows.length === 0 ? (
        <ResourceState variant="empty" title={h('empty')} />
      ) : (
        <>
          <CallsTable rows={rows} onSelect={setSelectedId} />
          {hasNextPage && (
            <div ref={loadMore} className="flex justify-center">
              <Button
                variant="secondary"
                disabled={calls.isFetching}
                onClick={() => void fetchNextPage({ cancelRefetch: false })}
              >
                {calls.isFetchingNextPage
                  ? t('loading')
                  : isFetchNextPageError
                    ? h('retryMore')
                    : h('more')}
              </Button>
            </div>
          )}
          {selected && (
            <CallDetails key={selected.id} call={selected} onClose={() => setSelectedId(null)} />
          )}
        </>
      )}
    </>
  );
}

function CallHeading() {
  const h = useTranslations('overview.callHistory');
  return (
    <div>
      <h1 className="text-[1.75rem] font-semibold tracking-tight">{h('title')}</h1>
      <p className="text-sm text-ink-muted">{h('subtitle')}</p>
    </div>
  );
}

export function CallHistory() {
  const h = useTranslations('overview.callHistory');
  const params = useSearchParams();
  const router = useRouter();
  const { scope, hrefFor } = useProjectContext();
  if (scope === null) return null;
  const window = readActivityWindow(params);
  const filters = readCallFilters(params);
  function navigate(nextWindow: ActivityWindow, nextFilters: CallFilters) {
    if (confirmNavigationLeave())
      router.push(
        hrefFor('/calls', {
          ...activityReportParams(nextWindow),
          ...callFilterParams(nextFilters),
        }),
      );
  }
  return (
    <div className="flex min-w-0 flex-col gap-5">
      {window && filters ? (
        <CallReport
          key={JSON.stringify(callHistoryQueryKey(scope, window, filters))}
          scope={scope}
          window={window}
          filters={filters}
          onApply={(next) => navigate(window, next)}
          onPeriod={(next) => navigate(next, filters)}
        />
      ) : (
        <>
          <CallHeading />
          <ResourceState
            variant="error"
            title={h('invalid')}
            action={{
              label: h('reset'),
              onClick: () =>
                navigate(window ?? { from: utcDaysAgo(29), to: utcToday() }, emptyCallFilters()),
            }}
          />
        </>
      )}
    </div>
  );
}
