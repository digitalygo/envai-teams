'use client';

import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslations } from 'next-intl';
import { ActivityGroupingSelect } from '@/components/activity/activity-grouping';
import {
  ObservabilityDashboard,
  ObservationVolume,
} from '@/components/activity/observability-dashboard';
import { ResourceErrorState, ResourceState } from '@/components/resource-state';
import type { ActivityGrouping } from '@/lib/activity/buckets';
import {
  activityObservabilityQueryKey,
  getActivityObservability,
  type ActivityObservability,
} from '@/lib/activity/observability';
import type { ActivityWindow } from '@/lib/activity/service';
import type { ApiError } from '@/lib/api/errors';
import type { TenancyScope } from '@/lib/tenancy/query-keys';

type EventsDiagnosticsProps = {
  scope: TenancyScope;
  window: ActivityWindow;
  apiKeyId: string;
  chatId: string;
  hasTableOnlyFilters: boolean;
  onWindowChange: (window: ActivityWindow) => void;
  eventsHref: (type?: string) => string;
};

export function EventsDiagnostics({
  scope,
  window,
  apiKeyId,
  chatId,
  hasTableOnlyFilters,
  onWindowChange,
  eventsHref,
}: EventsDiagnosticsProps) {
  const t = useTranslations('events');
  const [open, setOpen] = useState(false);
  const [grouping, setGrouping] = useState<ActivityGrouping>('day');
  const report = useQuery<ActivityObservability, ApiError>({
    enabled: open,
    queryKey: activityObservabilityQueryKey(scope, window, apiKeyId, chatId),
    queryFn: ({ signal }) =>
      getActivityObservability({ projectId: scope.projectId, window, apiKeyId, chatId, signal }),
  });
  const selectedDay = window.from === window.to ? window.from : '';
  return (
    <details
      className="min-w-0 rounded-xl border border-border bg-surface"
      onToggle={(event) => setOpen(event.currentTarget.open)}
    >
      <summary className="cursor-pointer rounded-xl px-5 py-4 font-medium marker:text-ink-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent">
        {t('diagnostics')}
      </summary>
      {open && (
        <div className="flex min-w-0 flex-col gap-5 border-t border-border p-3 sm:p-5">
          <div className="space-y-1 text-xs text-ink-muted">
            <p>{t('diagnosticsScope')}</p>
            {hasTableOnlyFilters && <p>{t('diagnosticsTableOnlyFilters')}</p>}
          </div>
          <div className="w-full max-w-xs">
            <ActivityGroupingSelect value={grouping} onChange={setGrouping} />
          </div>
          {report.data !== undefined ? (
            <>
              <ObservationVolume
                report={report.data}
                grouping={grouping}
                selectedDay={selectedDay}
                onSelectDay={(day) => {
                  if (day !== '' && day !== selectedDay) onWindowChange({ from: day, to: day });
                }}
                onBucket={onWindowChange}
              />
              <ObservabilityDashboard
                report={report.data}
                grouping={grouping}
                eventsHref={eventsHref}
              />
            </>
          ) : report.error !== null ? (
            <ResourceErrorState error={report.error} onRetry={() => void report.refetch()} />
          ) : (
            <ResourceState variant="loading" title={t('diagnosticsLoading')} />
          )}
        </div>
      )}
    </details>
  );
}
