'use client';

import { useIsFetching, useQueryClient } from '@tanstack/react-query';
import { ArrowLeft, RefreshCw } from 'lucide-react';
import { useTranslations } from 'next-intl';
import Link from 'next/link';
import { useRouter, useSearchParams } from 'next/navigation';
import { ActivityEvents } from '@/components/activity/activity-events';
import { ActivityPeriod } from '@/components/activity/activity-period';
import { EventsDiagnostics } from '@/components/activity/events-diagnostics';
import { ResourceState } from '@/components/resource-state';
import { Button } from '@/components/ui/button';
import {
  activityLogsQueryKey,
  emptyActivityLogFilters,
  type ActivityLogFilters,
  type ActivityWindow,
} from '@/lib/activity/service';
import { eventsFilterParams, parseEventsFilters } from '@/lib/activity/events-url';
import { activityObservabilityQueryKey } from '@/lib/activity/observability';
import { activityReportParams, readActivityWindow } from '@/lib/activity/url-state';
import { utcDaysAgo, utcToday } from '@/lib/overview/service';
import { useProjectContext } from '@/lib/tenancy/project-context';
import { confirmNavigationLeave, guardNavigationClick } from '@/lib/tenancy/navigation-guard';
import type { TenancyScope } from '@/lib/tenancy/query-keys';

function EventsReport({ scope, projectName }: { scope: TenancyScope; projectName: string }) {
  const t = useTranslations('events');
  const activity = useTranslations('activity');
  const params = useSearchParams();
  const router = useRouter();
  const queryClient = useQueryClient();
  const { hrefFor } = useProjectContext();
  const window = readActivityWindow(params);
  const parsedFilters = parseEventsFilters(params);
  const filters = parsedFilters.ok ? parsedFilters.filters : emptyActivityLogFilters();
  const pageParam = params.get('page');
  const page = pageParam === null ? 1 : Number(pageParam);
  const validPage =
    (pageParam === null || /^[1-9]\d*$/.test(pageParam)) && Number.isSafeInteger(page);
  const backlinkKey =
    parsedFilters.ok && filters.apiKeyIds.length === 1 ? (filters.apiKeyIds[0] ?? '') : '';
  const canRefresh = window !== null && parsedFilters.ok && validPage;
  const logsKey = canRefresh ? activityLogsQueryKey(scope, window, filters, page) : ['events-idle'];
  const diagnosticsKey = canRefresh
    ? activityObservabilityQueryKey(scope, window, backlinkKey, filters.chatId)
    : ['events-diagnostics-idle'];
  const logsFetching = useIsFetching({ queryKey: logsKey, exact: true });
  const diagnosticsFetching = useIsFetching({ queryKey: diagnosticsKey, exact: true });
  const refreshing = logsFetching > 0 || diagnosticsFetching > 0;

  function eventsHref(nextWindow: ActivityWindow, nextFilters: ActivityLogFilters, nextPage = 1) {
    return hrefFor('/events', {
      ...activityReportParams(nextWindow),
      ...eventsFilterParams(nextFilters),
      ...(nextPage === 1 ? {} : { page: String(nextPage) }),
    });
  }

  function navigate(
    nextWindow: ActivityWindow,
    nextFilters: ActivityLogFilters,
    nextPage = 1,
    scroll = true,
  ) {
    if (!confirmNavigationLeave()) {
      return;
    }
    const href = eventsHref(nextWindow, nextFilters, nextPage);
    if (scroll) router.push(href);
    else router.push(href, { scroll: false });
  }

  function refresh() {
    if (!canRefresh) return;
    void queryClient.invalidateQueries({ queryKey: logsKey, exact: true });
    void queryClient.invalidateQueries({ queryKey: diagnosticsKey, exact: true });
  }

  function applyWindow(nextWindow: ActivityWindow) {
    if (canRefresh && nextWindow.from === window.from && nextWindow.to === window.to) {
      refresh();
      return;
    }
    navigate(nextWindow, filters);
  }

  return (
    <div className="flex min-w-0 flex-col gap-6">
      <header className="flex flex-wrap items-start justify-between gap-4">
        <div className="flex flex-col gap-2">
          <p className="text-xs font-medium break-all text-ink-muted">{projectName}</p>
          <h1 className="text-[1.75rem] font-semibold tracking-tight">{t('title')}</h1>
          <p className="text-sm text-ink-muted">{t('subtitle')}</p>
        </div>
        <Link
          href={hrefFor(
            '/activity',
            window === null ? {} : activityReportParams(window, backlinkKey),
          )}
          onClick={guardNavigationClick}
          className="inline-flex min-h-11 items-center gap-2 self-start rounded-lg text-sm font-medium text-accent hover:text-accent-strong focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent"
        >
          <ArrowLeft aria-hidden="true" className="size-4" />
          {t('backToActivity')}
        </Link>
      </header>
      {window === null ? (
        <ResourceState
          variant="error"
          title={t('invalidPeriod')}
          description={activity('windowError')}
          action={{
            label: t('resetPeriod'),
            onClick: () => navigate({ from: utcDaysAgo(29), to: utcToday() }, filters),
          }}
        />
      ) : (
        <>
          <div className="ml-auto flex min-w-0 max-w-full items-center gap-2">
            {canRefresh && (
              <Button
                variant="ghost"
                size="sm"
                className="size-11 shrink-0 rounded-md p-0 sm:size-8"
                aria-label={activity('refresh')}
                title={activity('refresh')}
                disabled={refreshing}
                onClick={refresh}
              >
                <RefreshCw
                  aria-hidden="true"
                  className={refreshing ? 'size-4 motion-safe:animate-spin' : 'size-4'}
                />
              </Button>
            )}
            <div className="min-w-0">
              <ActivityPeriod window={window} onApply={applyWindow} />
            </div>
          </div>
          {!parsedFilters.ok ? (
            <ResourceState
              variant="error"
              title={parsedFilters.reason === 'secret' ? t('secretFilters') : t('invalidFilters')}
              action={{
                label: t('resetInvalidFilters'),
                onClick: () => navigate(window, emptyActivityLogFilters()),
              }}
            />
          ) : !validPage ? (
            <ResourceState
              variant="error"
              title={t('invalidPage')}
              action={{ label: t('resetPage'), onClick: () => navigate(window, filters) }}
            />
          ) : (
            <>
              <ActivityEvents
                key={`${window.from}:${window.to}:${JSON.stringify(filters)}:${page}`}
                scope={scope}
                window={window}
                filters={filters}
                page={page}
                onChange={(nextFilters, nextPage) => navigate(window, nextFilters, nextPage)}
              />
              <EventsDiagnostics
                scope={scope}
                window={window}
                apiKeyId={backlinkKey}
                chatId={filters.chatId}
                hasTableOnlyFilters={
                  filters.types.length > 0 ||
                  filters.workspaceIds.length > 0 ||
                  filters.apiKeyIds.length > 1
                }
                onWindowChange={(nextWindow) => navigate(nextWindow, filters, 1, false)}
                eventsHref={(type) =>
                  eventsHref(window, { ...filters, types: type === undefined ? [] : [type] })
                }
              />
            </>
          )}
        </>
      )}
    </div>
  );
}

export function EventsView() {
  const { scope, project, status } = useProjectContext();
  return scope === null || project === null || status !== 'ready' ? null : (
    <EventsReport
      key={`${scope.companyId}:${scope.projectId}`}
      scope={scope}
      projectName={project.name}
    />
  );
}
