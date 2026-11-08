'use client';

import { useQueryClient } from '@tanstack/react-query';
import { ArrowLeft, CalendarDays } from 'lucide-react';
import { useTranslations } from 'next-intl';
import Link from 'next/link';
import { useRouter, useSearchParams } from 'next/navigation';
import { ActivityEvents } from '@/components/activity/activity-events';
import { ActivityPeriod } from '@/components/activity/activity-period';
import { ResourceState } from '@/components/resource-state';
import {
  activityLogsQueryKey,
  type ActivityLogFilters,
  type ActivityWindow,
} from '@/lib/activity/service';
import {
  activityReportParams,
  isSafeReportKeyId,
  readActivityWindow,
} from '@/lib/activity/url-state';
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
  const filters: ActivityLogFilters = {
    type: params.get('type')?.trim() ?? '',
    apiKeyId: params.get('api_key_id')?.trim() ?? '',
    chatId: params.get('chat_id')?.trim() ?? '',
  };
  const pageParam = params.get('page');
  const page = pageParam === null ? 1 : Number(pageParam);
  const validPage =
    (pageParam === null || /^[1-9]\d*$/.test(pageParam)) && Number.isSafeInteger(page);
  const validKey = isSafeReportKeyId(filters.apiKeyId);
  const safeFilters = validKey ? filters : { ...filters, apiKeyId: '' };

  function navigate(nextWindow: ActivityWindow, nextFilters: ActivityLogFilters, nextPage = 1) {
    if (!confirmNavigationLeave()) {
      return;
    }
    router.push(
      hrefFor('/events', {
        ...activityReportParams(nextWindow, nextFilters.apiKeyId),
        ...(nextFilters.type === '' ? {} : { type: nextFilters.type }),
        ...(nextFilters.chatId === '' ? {} : { chat_id: nextFilters.chatId }),
        ...(nextPage === 1 ? {} : { page: String(nextPage) }),
      }),
    );
  }

  function applyWindow(nextWindow: ActivityWindow) {
    if (
      validKey &&
      window !== null &&
      nextWindow.from === window.from &&
      nextWindow.to === window.to
    ) {
      void queryClient.invalidateQueries({
        queryKey: activityLogsQueryKey(scope, window, filters, page),
        exact: true,
      });
      return;
    }
    navigate(nextWindow, safeFilters);
  }

  return (
    <div className="flex min-w-0 flex-col gap-6">
      <header className="flex flex-wrap items-start justify-between gap-4">
        <div className="flex flex-col gap-2">
          <p className="text-xs font-medium break-all text-ink-muted">{projectName}</p>
          <h1 className="text-[1.75rem] font-semibold tracking-tight">{t('title')}</h1>
          <p className="text-sm text-ink-muted">{t('subtitle')}</p>
        </div>
        <span className="inline-flex items-center gap-2 rounded-lg border border-border px-3 py-2 text-sm text-ink-muted">
          <CalendarDays aria-hidden="true" className="size-4" />
          {activity('timezone')}
        </span>
      </header>
      <Link
        href={hrefFor(
          '/activity',
          window === null ? {} : activityReportParams(window, safeFilters.apiKeyId),
        )}
        onClick={guardNavigationClick}
        className="inline-flex min-h-11 items-center gap-2 self-start rounded-lg text-sm font-medium text-accent hover:text-accent-strong focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent"
      >
        <ArrowLeft aria-hidden="true" className="size-4" />
        {t('backToActivity')}
      </Link>
      {window === null ? (
        <ResourceState
          variant="error"
          title={t('invalidPeriod')}
          description={activity('windowError')}
          action={{
            label: t('resetPeriod'),
            onClick: () => navigate({ from: utcDaysAgo(29), to: utcToday() }, safeFilters),
          }}
        />
      ) : (
        <>
          <ActivityPeriod window={window} onApply={applyWindow} />
          {!validKey ? (
            <ResourceState
              variant="error"
              title={t('keyIdOnly')}
              action={{ label: t('resetKey'), onClick: () => navigate(window, safeFilters) }}
            />
          ) : !validPage ? (
            <ResourceState
              variant="error"
              title={t('invalidPage')}
              action={{ label: t('resetPage'), onClick: () => navigate(window, filters) }}
            />
          ) : (
            <ActivityEvents
              key={`${window.from}:${window.to}:${JSON.stringify(filters)}:${page}`}
              scope={scope}
              window={window}
              filters={filters}
              page={page}
              onChange={(nextFilters, nextPage) => navigate(window, nextFilters, nextPage)}
            />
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
