'use client';

import { useQuery } from '@tanstack/react-query';
import { useTranslations } from 'next-intl';
import Link from 'next/link';
import { useMemo } from 'react';
import { ResourceState, useApiErrorCopy } from '@/components/resource-state';
import { Button } from '@/components/ui/button';
import type { Agent } from '@/lib/agents/schemas';
import { agentsQueryKey, listAgents } from '@/lib/agents/service';
import type { ApiError } from '@/lib/api/errors';
import { formatUtcDateTime } from '@/lib/format-date';
import type { MoneyLine, ProjectLogEntry, UsageReportDay } from '@/lib/overview/schemas';
import {
  getProjectLogs,
  getProjectUsage,
  overviewLogsQueryKey,
  overviewLogsWindowDays,
  overviewUsageQueryKey,
  utcDaysAgo,
  utcToday,
} from '@/lib/overview/service';
import { logAgentRole, summarizeUsageDay, type UsageDaySummary } from '@/lib/overview/summary';
import { useProjectContext } from '@/lib/tenancy/project-context';
import type { Team } from '@/lib/teams/schemas';
import { teamsQueryKey, listTeams } from '@/lib/teams/service';
import type { Workspace } from '@/lib/workspaces/schemas';
import { workspacesQueryKey, listWorkspaces } from '@/lib/workspaces/service';

function idleQueryKey(slot: string) {
  return ['overview', slot, 'idle'];
}

function SectionErrorState({ error, onRetry }: { error: ApiError; onRetry: () => void }) {
  const t = useTranslations('common');
  const copy = useApiErrorCopy(error);
  return (
    <ResourceState
      variant="error"
      compact
      title={copy.title}
      description={copy.description}
      action={{ label: t('actions.retry'), onClick: onRetry }}
    />
  );
}

function MoneyLines({ lines, emptyLabel }: { lines: readonly MoneyLine[]; emptyLabel: string }) {
  if (lines.length === 0) {
    return <p className="text-sm leading-relaxed text-ink-muted">{emptyLabel}</p>;
  }
  return (
    <ul className="flex flex-col gap-1">
      {lines.map((line) => (
        <li key={line.currency} className="flex flex-wrap items-baseline gap-2">
          <span className="text-2xl font-semibold tracking-tight text-ink">{line.amount}</span>
          <span className="text-sm font-medium text-ink-muted">{line.currency}</span>
        </li>
      ))}
    </ul>
  );
}

function ActivitySection({
  summary,
  pending,
  error,
  onRetry,
}: {
  summary: UsageDaySummary | null;
  pending: boolean;
  error: ApiError | null;
  onRetry: () => void;
}) {
  const t = useTranslations('overview');

  if (pending) {
    return <ResourceState variant="loading" compact title={t('activity.states.loading')} />;
  }
  if (error !== null) {
    return <SectionErrorState error={error} onRetry={onRetry} />;
  }
  if (summary === null) {
    return <ResourceState variant="empty" compact title={t('activity.states.empty')} />;
  }

  return (
    <div className="flex flex-col gap-3">
      <dl className="grid gap-3 sm:grid-cols-3">
        <div className="flex flex-col gap-1 rounded-lg border border-border px-4 py-3">
          <dt className="text-sm text-ink-muted">{t('activity.spendLabel')}</dt>
          <dd className="flex flex-col gap-1">
            <MoneyLines lines={summary.spend} emptyLabel={t('activity.spendNoData')} />
            {summary.unknownInvocations > 0 && (
              <p className="text-xs font-medium text-accent">
                {t('activity.spendUnknown', { count: summary.unknownInvocations })}
              </p>
            )}
            {summary.notSubmittedInvocations > 0 && (
              <p className="text-xs text-ink-muted">
                {t('activity.spendNotSubmitted', { count: summary.notSubmittedInvocations })}
              </p>
            )}
          </dd>
        </div>
        <div className="flex flex-col gap-1 rounded-lg border border-border px-4 py-3">
          <dt className="text-sm text-ink-muted">{t('activity.invocationsLabel')}</dt>
          <dd className="flex flex-col gap-1">
            <span className="text-2xl font-semibold tracking-tight text-ink">
              {summary.invocations}
            </span>
            <span className="text-xs leading-relaxed text-ink-muted">
              {t('activity.invocationsHint')}
            </span>
          </dd>
        </div>
        <div className="flex flex-col gap-1 rounded-lg border border-border px-4 py-3">
          <dt className="text-sm text-ink-muted">{t('activity.turnsLabel')}</dt>
          <dd className="flex flex-col gap-1">
            <span className="text-2xl font-semibold tracking-tight text-ink">{summary.turns}</span>
            <span className="text-xs leading-relaxed text-ink-muted">
              {t('activity.turnsHint')}
            </span>
          </dd>
        </div>
      </dl>
      <section className="flex flex-col gap-2 rounded-lg border border-border px-4 py-3">
        <h3 className="text-sm font-medium text-ink">{t('activity.mediaLabel')}</h3>
        <MoneyLines lines={summary.mediaSpend} emptyLabel={t('activity.mediaNoData')} />
        {summary.mediaUnknownObservations > 0 && (
          <p className="text-xs font-medium text-accent">
            {t('activity.mediaUnknownCost', { count: summary.mediaUnknownObservations })}
          </p>
        )}
        {summary.mediaUnknownCurrencyObservations > 0 && (
          <p className="text-xs font-medium text-accent">
            {t('activity.mediaUnknownCurrency', {
              count: summary.mediaUnknownCurrencyObservations,
            })}
          </p>
        )}
      </section>
    </div>
  );
}

function ResourceCountCard({
  href,
  label,
  count,
  pending,
  error,
  onRetry,
}: {
  href: string;
  label: string;
  count: number | null;
  pending: boolean;
  error: ApiError | null;
  onRetry: () => void;
}) {
  const t = useTranslations('overview');
  const tCommon = useTranslations('common');
  return (
    <li className="flex flex-col gap-1 rounded-lg border border-border px-4 py-3">
      <Link href={href} className="font-medium text-accent underline-offset-2 hover:underline">
        {label}
      </Link>
      <div className="flex flex-wrap items-baseline justify-between gap-2">
        {pending ? (
          <span className="text-sm text-ink-muted">{t('resources.loading')}</span>
        ) : error !== null ? (
          <span className="flex items-center gap-2">
            <span className="text-xs text-ink-muted">{t('resources.unavailable')}</span>
            <Button variant="ghost" size="sm" onClick={onRetry}>
              {tCommon('actions.retry')}
            </Button>
          </span>
        ) : (
          <span className="text-2xl font-semibold tracking-tight text-ink">{count ?? 0}</span>
        )}
        <span className="text-xs text-ink-muted">{t('resources.open')}</span>
      </div>
    </li>
  );
}

function LogsSection({
  entries,
  pending,
  error,
  onRetry,
}: {
  entries: readonly ProjectLogEntry[];
  pending: boolean;
  error: ApiError | null;
  onRetry: () => void;
}) {
  const t = useTranslations('overview');

  if (pending) {
    return <ResourceState variant="loading" compact title={t('logs.loading')} />;
  }
  if (error !== null) {
    return <SectionErrorState error={error} onRetry={onRetry} />;
  }
  if (entries.length === 0) {
    return <ResourceState variant="empty" compact title={t('logs.empty')} />;
  }

  return (
    <table className="w-full table-fixed border-collapse">
      <caption className="sr-only">{t('logs.listLabel')}</caption>
      <thead>
        <tr className="border-b border-border text-left text-xs text-ink-muted">
          <th scope="col" className="px-3 py-2 font-medium">
            {t('logs.columns.when')}
          </th>
          <th scope="col" className="px-3 py-2 font-medium">
            {t('logs.columns.event')}
          </th>
          <th scope="col" className="px-3 py-2 font-medium">
            {t('logs.columns.chat')}
          </th>
          <th scope="col" className="px-3 py-2 font-medium">
            {t('logs.columns.agent')}
          </th>
        </tr>
      </thead>
      <tbody>
        {entries.map((entry) => (
          <tr key={entry.id} className="border-b border-border align-top last:border-b-0">
            <td className="px-3 py-2 text-xs break-words text-ink-muted">
              {formatUtcDateTime(entry.ts)}
            </td>
            <td className="px-3 py-2 font-medium break-words text-ink">{entry.type}</td>
            <td className="px-3 py-2 font-mono text-xs break-all text-ink-muted">
              {entry.chat_id}
            </td>
            <td className="px-3 py-2 text-xs text-ink-muted">
              {logAgentRole(entry) ?? t('logs.noAgent')}
            </td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}

export function ProjectOverview() {
  const t = useTranslations('overview');
  const { company, project, scope, hrefFor } = useProjectContext();
  const today = useMemo(() => utcToday(), []);
  const logsFrom = useMemo(() => utcDaysAgo(overviewLogsWindowDays - 1), []);

  const usageQuery = useQuery<UsageReportDay[], ApiError>({
    queryKey: scope !== null ? overviewUsageQueryKey(scope, today, today) : idleQueryKey('usage'),
    queryFn: ({ signal }) =>
      getProjectUsage({
        projectId: scope?.projectId ?? '',
        from: today,
        to: today,
        perPage: 1,
        signal,
      }),
    enabled: scope !== null,
  });

  const logsQuery = useQuery<ProjectLogEntry[], ApiError>({
    queryKey: scope !== null ? overviewLogsQueryKey(scope, logsFrom, today) : idleQueryKey('logs'),
    queryFn: ({ signal }) =>
      getProjectLogs({
        projectId: scope?.projectId ?? '',
        from: logsFrom,
        to: today,
        perPage: 5,
        signal,
      }),
    enabled: scope !== null,
  });

  const agentsQuery = useQuery<Agent[], ApiError>({
    queryKey: scope !== null ? agentsQueryKey(scope) : idleQueryKey('agents'),
    queryFn: ({ signal }) => listAgents({ projectId: scope?.projectId ?? '', signal }),
    enabled: scope !== null,
  });

  const teamsQuery = useQuery<Team[], ApiError>({
    queryKey: scope !== null ? teamsQueryKey(scope) : idleQueryKey('teams'),
    queryFn: ({ signal }) => listTeams({ projectId: scope?.projectId ?? '', signal }),
    enabled: scope !== null,
  });

  const workspacesQuery = useQuery<Workspace[], ApiError>({
    queryKey: scope !== null ? workspacesQueryKey(scope) : idleQueryKey('workspaces'),
    queryFn: ({ signal }) => listWorkspaces({ projectId: scope?.projectId ?? '', signal }),
    enabled: scope !== null,
  });

  if (company === null || project === null) {
    return null;
  }

  const day = usageQuery.data?.find((row) => row.date === today) ?? null;
  const summary = day === null ? null : summarizeUsageDay(day);

  const resourceRows = [
    {
      href: hrefFor('/agents'),
      label: t('resources.agents'),
      count: agentsQuery.data?.length ?? null,
      pending: agentsQuery.isPending,
      error: agentsQuery.error,
      onRetry: () => void agentsQuery.refetch(),
    },
    {
      href: hrefFor('/team'),
      label: t('resources.teams'),
      count: teamsQuery.data?.length ?? null,
      pending: teamsQuery.isPending,
      error: teamsQuery.error,
      onRetry: () => void teamsQuery.refetch(),
    },
    {
      href: hrefFor('/workspace'),
      label: t('resources.workspaces'),
      count: workspacesQuery.data?.length ?? null,
      pending: workspacesQuery.isPending,
      error: workspacesQuery.error,
      onRetry: () => void workspacesQuery.refetch(),
    },
  ];

  return (
    <div className="flex flex-col gap-6">
      <header className="flex flex-col gap-1.5">
        <nav aria-label={t('breadcrumbLabel')}>
          <ol className="flex flex-wrap items-center gap-2 text-sm break-words text-ink-muted">
            <li>{company.name}</li>
            <li aria-hidden="true">/</li>
            <li className="font-medium text-ink">{project.name}</li>
          </ol>
        </nav>
        <div className="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1">
          <h1 className="text-[1.75rem] leading-tight font-semibold tracking-tight text-balance">
            {t('title')}
          </h1>
          <p className="text-sm text-ink-muted">{t('todayHint')}</p>
        </div>
        <p className="text-base font-medium break-words text-ink">{project.name}</p>
        <p className="text-sm leading-relaxed break-words text-ink-muted">
          {project.description ?? t('project.noDescription')}
        </p>
        <p className="text-xs text-ink-muted">
          <span className="sr-only">{t('project.idLabel')}: </span>
          <code className="font-mono break-all">{project.id}</code>
        </p>
      </header>

      <section aria-labelledby="overview-activity-title" className="flex flex-col gap-3">
        <h2 id="overview-activity-title" className="text-base font-semibold text-ink">
          {t('activity.title')}
        </h2>
        <ActivitySection
          summary={summary}
          pending={usageQuery.isPending}
          error={usageQuery.error}
          onRetry={() => void usageQuery.refetch()}
        />
      </section>

      <section aria-labelledby="overview-resources-title" className="flex flex-col gap-3">
        <h2 id="overview-resources-title" className="text-base font-semibold text-ink">
          {t('resources.title')}
        </h2>
        <ul className="grid gap-3 sm:grid-cols-3">
          {resourceRows.map((row) => (
            <ResourceCountCard key={row.href} {...row} />
          ))}
        </ul>
      </section>

      <section aria-labelledby="overview-logs-title" className="flex flex-col gap-3">
        <h2 id="overview-logs-title" className="text-base font-semibold text-ink">
          {t('logs.title')}
        </h2>
        <LogsSection
          entries={logsQuery.data ?? []}
          pending={logsQuery.isPending}
          error={logsQuery.error}
          onRetry={() => void logsQuery.refetch()}
        />
      </section>
    </div>
  );
}
