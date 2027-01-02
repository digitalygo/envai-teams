'use client';

import { useInfiniteQuery } from '@tanstack/react-query';
import { useTranslations } from 'next-intl';
import { useEffect, useRef, type ReactNode } from 'react';
import { ActivityEventFilters } from '@/components/activity/activity-event-filters';
import { ActivityEventsTable } from '@/components/activity/activity-events-table';
import { ResourceErrorState, ResourceState } from '@/components/resource-state';
import { Button } from '@/components/ui/button';
import {
  activityLogsQueryKey,
  getActivityLogs,
  type ActivityLogFilters,
  type ActivityWindow,
} from '@/lib/activity/service';
import { toApiError } from '@/lib/api/errors';
import type { TenancyScope } from '@/lib/tenancy/query-keys';

type ActivityEventsProps = {
  scope: TenancyScope;
  window: ActivityWindow;
  filters: ActivityLogFilters;
  page: number;
};

export function ActivityEvents({
  diagnostics,
  onChange,
  onRefresh,
  ...props
}: ActivityEventsProps & {
  diagnostics?: ReactNode;
  onChange: (filters: ActivityLogFilters) => void;
  onRefresh: () => void;
}) {
  return (
    <div className="flex min-w-0 flex-col gap-4">
      <ActivityEventFilters {...props} onChange={onChange} onRefresh={onRefresh} />
      {diagnostics}
      <ActivityEventsReport
        key={JSON.stringify(
          activityLogsQueryKey(props.scope, props.window, props.filters, props.page),
        )}
        {...props}
      />
    </div>
  );
}

function ActivityEventsReport({ scope, window, filters, page }: ActivityEventsProps) {
  const t = useTranslations('activity');
  const events = useTranslations('events');
  const loadMore = useRef<HTMLDivElement>(null);
  const logs = useInfiniteQuery({
    queryKey: activityLogsQueryKey(scope, window, filters, page),
    queryFn: ({ signal, pageParam }) =>
      getActivityLogs({ projectId: scope.projectId, window, filters, page: pageParam, signal }),
    initialPageParam: page,
    gcTime: 0,
    getNextPageParam: (last, _all, current, params) => {
      const next = last.meta.current_page + 1;
      return last.meta.current_page === current &&
        next <= last.meta.last_page &&
        Number.isSafeInteger(next) &&
        !params.includes(next)
        ? next
        : undefined;
    },
  });
  const { fetchNextPage, hasNextPage, isFetching, isFetchNextPageError } = logs;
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
      logs.data?.pages.flatMap((result) => result.data.map((entry) => [entry.id, entry] as const)),
    ).values(),
  ];

  if (logs.isPending) return <ResourceState variant="loading" title={t('eventLoading')} />;
  if (logs.isError && rows.length === 0)
    return (
      <ResourceErrorState error={toApiError(logs.error)} onRetry={() => void logs.refetch()} />
    );

  return (
    <>
      {rows.length === 0 ? (
        <ResourceState variant="empty" title={t('noEvents')} />
      ) : (
        <ActivityEventsTable entries={rows} />
      )}
      <div className="flex flex-col items-center gap-2">
        <p role="status" className="text-xs text-ink-muted">
          {events('loaded', {
            loaded: rows.length,
            total: logs.data?.pages.at(-1)?.meta.total ?? 0,
          })}
        </p>
        {hasNextPage && (
          <div ref={loadMore} className="flex justify-center">
            <Button
              variant="secondary"
              disabled={isFetching}
              onClick={() => void fetchNextPage({ cancelRefetch: false })}
            >
              {logs.isFetchingNextPage
                ? t('eventLoading')
                : isFetchNextPageError
                  ? events('retryMore')
                  : events('more')}
            </Button>
          </div>
        )}
      </div>
    </>
  );
}
