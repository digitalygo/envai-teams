'use client';

import { useQuery } from '@tanstack/react-query';
import { useTranslations } from 'next-intl';
import { RefreshCw } from 'lucide-react';
import { useState } from 'react';
import { ActivityEventsTable } from '@/components/activity/activity-events-table';
import { MultiSelect, multiSelectOptions, type MultiSelectOption } from '@/components/multi-select';
import { ResourceErrorState, ResourceState } from '@/components/resource-state';
import { Button } from '@/components/ui/button';
import {
  activityEventTypesQueryKey,
  eventTypeFilterValues,
  eventTypeOptionLabel,
  getActivityEventTypes,
} from '@/lib/activity/events-catalog';
import {
  activityLogsQueryKey,
  canonicalActivityLogFilters,
  emptyActivityLogFilters,
  getActivityLogs,
  type ActivityLogFilters,
  type ActivityWindow,
} from '@/lib/activity/service';
import { apiKeysQueryKey, listApiKeys } from '@/lib/apikeys/service';
import type { ApiKeyMetadata } from '@/lib/apikeys/schemas';
import type { ApiError } from '@/lib/api/errors';
import type { LaravelPage } from '@/lib/api/request';
import { formatDate } from '@/lib/format-date';
import type { ProjectLogEntry } from '@/lib/overview/schemas';
import type { TenancyScope } from '@/lib/tenancy/query-keys';
import { listWorkspaces, workspacesQueryKey } from '@/lib/workspaces/service';
import type { Workspace } from '@/lib/workspaces/schemas';

type ActivityEventsProps = {
  scope: TenancyScope;
  window: ActivityWindow;
  filters: ActivityLogFilters;
  page: number;
  onChange: (filters: ActivityLogFilters, page: number) => void;
};

type EventsFilterDraft = {
  types: string[];
  workspaceIds: string[];
  apiKeyIds: string[];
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

function sameFilters(first: ActivityLogFilters, second: ActivityLogFilters): boolean {
  return (
    first.types.length === second.types.length &&
    first.types.every((value, index) => value === second.types[index]) &&
    first.workspaceIds.length === second.workspaceIds.length &&
    first.workspaceIds.every((value, index) => value === second.workspaceIds[index]) &&
    first.apiKeyIds.length === second.apiKeyIds.length &&
    first.apiKeyIds.every((value, index) => value === second.apiKeyIds[index]) &&
    first.chatId === second.chatId
  );
}

function workspaceEntry(workspace: Workspace): MultiSelectOption {
  return {
    value: workspace.id,
    label: workspace.name,
    secondary: workspace.created_at ? (formatDate(workspace.created_at) ?? undefined) : undefined,
  };
}

type KeyStatusLabels = { active: string; revoked: string; expired: string };

function apiKeyStatus(key: ApiKeyMetadata, labels: KeyStatusLabels): string {
  if (key.revoked_at !== null) {
    return labels.revoked;
  }
  if (key.expires_at !== null && Date.parse(key.expires_at) < Date.now()) {
    return labels.expired;
  }
  return labels.active;
}

function apiKeyEntry(key: ApiKeyMetadata, labels: KeyStatusLabels): MultiSelectOption {
  return { value: key.id, label: key.name, secondary: apiKeyStatus(key, labels) };
}

function ActivityEventsReport({ scope, window, filters, page, onChange }: ActivityEventsProps) {
  const t = useTranslations('activity');
  const tEvents = useTranslations('events');
  const [draft, setDraft] = useState<EventsFilterDraft>({
    types: filters.types,
    workspaceIds: filters.workspaceIds,
    apiKeyIds: filters.apiKeyIds,
  });
  const logs = useQuery<LaravelPage<ProjectLogEntry>, ApiError>({
    queryKey: activityLogsQueryKey(scope, window, filters, page),
    queryFn: ({ signal }) =>
      getActivityLogs({ projectId: scope.projectId, window, filters, page, signal }),
  });
  const typeCatalog = useQuery<string[], ApiError>({
    queryKey: activityEventTypesQueryKey(scope, window),
    queryFn: ({ signal }) => getActivityEventTypes({ projectId: scope.projectId, window, signal }),
  });
  const workspaces = useQuery<Workspace[], ApiError>({
    queryKey: workspacesQueryKey(scope),
    queryFn: ({ signal }) => listWorkspaces({ projectId: scope.projectId, signal }),
  });
  const apiKeys = useQuery<ApiKeyMetadata[], ApiError>({
    queryKey: apiKeysQueryKey(scope),
    queryFn: ({ signal }) => listApiKeys({ projectId: scope.projectId, signal }),
  });

  function applyFilters(next: ActivityLogFilters) {
    const normalized = canonicalActivityLogFilters(next);
    if (page === 1 && sameFilters(normalized, filters)) {
      setDraft({
        types: normalized.types,
        workspaceIds: normalized.workspaceIds,
        apiKeyIds: normalized.apiKeyIds,
      });
      void logs.refetch();
      return;
    }
    onChange(normalized, 1);
  }

  const typeOptions: MultiSelectOption[] = eventTypeFilterValues({
    observed: typeCatalog.data ?? [],
    selected: draft.types,
  }).map((type) => ({ value: type, label: eventTypeOptionLabel(type) }));
  const workspaceOptions = multiSelectOptions({
    entries: (workspaces.data ?? []).map(workspaceEntry),
    selected: draft.workspaceIds,
    missingLabel: () => t('multiUnavailableName'),
  });
  const keyOptions = multiSelectOptions({
    entries: (apiKeys.data ?? []).map((key) =>
      apiKeyEntry(key, {
        active: t('keyStatusActive'),
        revoked: t('keyStatusRevoked'),
        expired: t('keyStatusExpired'),
      }),
    ),
    selected: draft.apiKeyIds,
    missingLabel: () => t('multiUnavailableName'),
  });

  return (
    <div className="flex min-w-0 flex-col gap-4">
      <form
        aria-label={t('filterTitle')}
        onSubmit={(event) => {
          event.preventDefault();
          applyFilters({ ...draft, chatId: filters.chatId });
        }}
        className="grid items-end gap-3 rounded-xl border border-border bg-surface p-4 sm:grid-cols-2 xl:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_minmax(0,1fr)_auto]"
      >
        <MultiSelect
          id="activity-filter-types"
          label={t('eventType')}
          options={typeOptions}
          selected={draft.types}
          loading={typeCatalog.isPending}
          error={typeCatalog.error !== null}
          onRetry={() => void typeCatalog.refetch()}
          keepOptionsVisible
          loadingLabel={tEvents('typeCatalogLoading')}
          errorLabel={tEvents('typeCatalogError')}
          onChange={(types) => setDraft({ ...draft, types })}
        />
        <MultiSelect
          id="activity-filter-workspaces"
          label={t('workspaceFilter')}
          options={workspaceOptions}
          selected={draft.workspaceIds}
          loading={workspaces.isPending}
          error={workspaces.error !== null}
          onRetry={() => void workspaces.refetch()}
          onChange={(workspaceIds) => setDraft({ ...draft, workspaceIds })}
        />
        <MultiSelect
          id="activity-filter-keys"
          label={t('apiKeyFilter')}
          options={keyOptions}
          selected={draft.apiKeyIds}
          loading={apiKeys.isPending}
          error={apiKeys.error !== null}
          onRetry={() => void apiKeys.refetch()}
          onChange={(apiKeyIds) => setDraft({ ...draft, apiKeyIds })}
        />
        <div className="flex flex-wrap gap-2 sm:col-span-2 xl:col-span-1">
          <Button type="submit">{t('filter')}</Button>
          <Button variant="ghost" onClick={() => applyFilters(emptyActivityLogFilters())}>
            {t('clear')}
          </Button>
        </div>
      </form>
      {filters.chatId !== '' && (
        <div className="flex flex-wrap items-center gap-3 rounded-lg border border-border bg-surface px-4 py-3">
          <p role="status" className="text-sm text-ink">
            {t('chatFilterNotice')}
          </p>
          <Button variant="ghost" size="sm" onClick={() => applyFilters({ ...draft, chatId: '' })}>
            {t('removeChatFilter')}
          </Button>
        </div>
      )}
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
    </div>
  );
}
