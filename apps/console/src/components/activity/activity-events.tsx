'use client';

import { useQuery } from '@tanstack/react-query';
import { useTranslations } from 'next-intl';
import { RefreshCw } from 'lucide-react';
import { useState } from 'react';
import { ActivityEventsTable } from '@/components/activity/activity-events-table';
import { ResourceErrorState, ResourceState } from '@/components/resource-state';
import { Button } from '@/components/ui/button';
import { Field } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import {
  activityLogsQueryKey,
  getActivityLogs,
  type ActivityLogFilters,
  type ActivityWindow,
} from '@/lib/activity/service';
import { isSafeReportKeyId } from '@/lib/activity/url-state';
import type { ApiError } from '@/lib/api/errors';
import type { LaravelPage } from '@/lib/api/request';
import type { ProjectLogEntry } from '@/lib/overview/schemas';
import type { TenancyScope } from '@/lib/tenancy/query-keys';

type ActivityEventsProps = {
  scope: TenancyScope;
  window: ActivityWindow;
  filters: ActivityLogFilters;
  page: number;
  onChange: (filters: ActivityLogFilters, page: number) => void;
};

export function ActivityEvents(props: ActivityEventsProps) {
  return (
    <ActivityEventsReport
      key={JSON.stringify(
        activityLogsQueryKey(props.scope, props.window, props.filters, props.page),
      )}
      {...props}
    />
  );
}

function ActivityEventsReport({ scope, window, filters, page, onChange }: ActivityEventsProps) {
  const t = useTranslations('activity');
  const events = useTranslations('events');
  const [draft, setDraft] = useState(filters);
  const [invalidKey, setInvalidKey] = useState(false);
  const logs = useQuery<LaravelPage<ProjectLogEntry>, ApiError>({
    queryKey: activityLogsQueryKey(scope, window, filters, page),
    queryFn: ({ signal }) =>
      getActivityLogs({ projectId: scope.projectId, window, filters, page, signal }),
  });

  function applyFilters(next: ActivityLogFilters) {
    if (!isSafeReportKeyId(next.apiKeyId)) {
      setInvalidKey(true);
      return;
    }
    setInvalidKey(false);
    const normalized = {
      type: next.type.trim(),
      apiKeyId: next.apiKeyId.trim(),
      chatId: next.chatId.trim(),
    };
    if (
      page === 1 &&
      normalized.type === filters.type &&
      normalized.apiKeyId === filters.apiKeyId &&
      normalized.chatId === filters.chatId
    ) {
      void logs.refetch();
      setDraft(normalized);
      return;
    }
    onChange(normalized, 1);
  }

  return (
    <div className="flex min-w-0 flex-col gap-4">
      <form
        aria-label={t('filterTitle')}
        onSubmit={(event) => {
          event.preventDefault();
          applyFilters(draft);
        }}
        className="grid items-end gap-3 rounded-xl border border-border bg-surface p-4 sm:grid-cols-2 xl:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_minmax(0,1fr)_auto]"
      >
        <Field id="activity-event-type" label={t('eventType')}>
          {(control) => (
            <Input
              {...control}
              value={draft.type}
              placeholder={t('eventTypePlaceholder')}
              onChange={(event) => setDraft({ ...draft, type: event.target.value })}
            />
          )}
        </Field>
        <Field
          id="activity-key"
          label={t('keyFilter')}
          error={invalidKey ? events('keyIdOnly') : undefined}
        >
          {(control) => (
            <Input
              {...control}
              value={draft.apiKeyId}
              onChange={(event) => setDraft({ ...draft, apiKeyId: event.target.value })}
            />
          )}
        </Field>
        <Field id="activity-chat" label={t('chatFilter')}>
          {(control) => (
            <Input
              {...control}
              value={draft.chatId}
              onChange={(event) => setDraft({ ...draft, chatId: event.target.value })}
            />
          )}
        </Field>
        <div className="flex flex-wrap gap-2 sm:col-span-2 xl:col-span-1">
          <Button type="submit">{t('filter')}</Button>
          <Button
            variant="ghost"
            onClick={() => applyFilters({ type: '', apiKeyId: '', chatId: '' })}
          >
            {t('clear')}
          </Button>
        </div>
      </form>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="text-xs text-ink-muted">
          {window.from} → {window.to} · {t('timezone')}
        </p>
        <Button
          variant="secondary"
          size="sm"
          disabled={logs.isFetching}
          onClick={() => void logs.refetch()}
        >
          <RefreshCw aria-hidden="true" className="size-3.5" />
          {t('refresh')}
        </Button>
      </div>
      {logs.isPending ? (
        <ResourceState variant="loading" title={t('eventLoading')} />
      ) : logs.error !== null ? (
        <ResourceErrorState error={logs.error} onRetry={() => void logs.refetch()} />
      ) : (
        <>
          {logs.data.data.length === 0 ? (
            <ResourceState variant="empty" title={t('noEvents')} />
          ) : (
            <ActivityEventsTable entries={logs.data.data} />
          )}
          <nav
            aria-label={t('pagination')}
            className="flex flex-wrap items-center justify-between gap-3"
          >
            <p role="status" className="text-xs text-ink-muted">
              {t('page', {
                current: logs.data.meta.current_page,
                total: logs.data.meta.last_page,
                count: logs.data.meta.total,
              })}
            </p>
            <div className="flex gap-2">
              <Button
                variant="secondary"
                disabled={page <= 1 || logs.isFetching}
                onClick={() => onChange(filters, Math.max(1, page - 1))}
              >
                {t('previous')}
              </Button>
              <Button
                variant="secondary"
                disabled={page >= logs.data.meta.last_page || logs.isFetching}
                onClick={() => onChange(filters, page + 1)}
              >
                {t('next')}
              </Button>
            </div>
          </nav>
        </>
      )}
      <p className="max-w-5xl text-xs leading-relaxed text-ink-muted">{t('eventsHint')}</p>
    </div>
  );
}
