'use client';

import { useQuery } from '@tanstack/react-query';
import { useTranslations } from 'next-intl';
import Link from 'next/link';
import { useMemo } from 'react';
import {
  Activity,
  ArrowUpRight,
  Bot,
  CalendarDays,
  Coins,
  FolderOpen,
  Layers3,
  Network,
  type LucideIcon,
} from 'lucide-react';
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
import { guardNavigationClick } from '@/lib/tenancy/navigation-guard';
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
          <span className="text-2xl font-semibold tracking-tight break-all text-ink tabular-nums">
            {line.amount}
          </span>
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
        <div className="flex min-w-0 flex-col gap-3 rounded-xl border border-border bg-surface p-5 shadow-[0_1px_2px_rgba(35,37,29,0.03)]">
          <dt className="flex items-center justify-between gap-2 text-sm font-medium text-ink-muted">
            {t('activity.spendLabel')}
            <Coins aria-hidden="true" className="size-4 shrink-0 text-accent" />
          </dt>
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
        <div className="flex min-w-0 flex-col gap-3 rounded-xl border border-border bg-surface p-5 shadow-[0_1px_2px_rgba(35,37,29,0.03)]">
          <dt className="flex items-center justify-between gap-2 text-sm font-medium text-ink-muted">
            {t('activity.invocationsLabel')}
            <Activity aria-hidden="true" className="size-4 shrink-0 text-accent" />
          </dt>
          <dd className="flex flex-col gap-1">
            <span className="text-3xl font-semibold tracking-tight text-ink tabular-nums">
              {summary.invocations}
            </span>
            <span className="text-xs leading-relaxed text-ink-muted">
              {t('activity.invocationsHint')}
            </span>
          </dd>
        </div>
        <div className="flex min-w-0 flex-col gap-3 rounded-xl border border-border bg-surface p-5 shadow-[0_1px_2px_rgba(35,37,29,0.03)]">
          <dt className="flex items-center justify-between gap-2 text-sm font-medium text-ink-muted">
            {t('activity.turnsLabel')}
            <Layers3 aria-hidden="true" className="size-4 shrink-0 text-accent" />
          </dt>
          <dd className="flex flex-col gap-1">
            <span className="text-3xl font-semibold tracking-tight text-ink tabular-nums">
              {summary.turns}
            </span>
            <span className="text-xs leading-relaxed text-ink-muted">
              {t('activity.turnsHint')}
            </span>
          </dd>
        </div>
      </dl>
      <section className="flex flex-wrap items-center gap-x-5 gap-y-2 rounded-xl border border-border bg-surface px-5 py-3">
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
  icon: Icon,
  count,
  pending,
  error,
  onRetry,
}: {
  href: string;
  label: string;
  icon: LucideIcon;
  count: number | null;
  pending: boolean;
  error: ApiError | null;
  onRetry: () => void;
}) {
  const t = useTranslations('overview');
  const tCommon = useTranslations('common');
  return (
    <li className="group relative flex min-w-0 flex-col gap-4 rounded-xl border border-border bg-surface p-4 transition-[border-color,box-shadow] hover:border-accent hover:shadow-sm">
      <div className="flex items-center gap-3">
        <span className="flex size-9 shrink-0 items-center justify-center rounded-lg bg-page text-ink-muted">
          <Icon aria-hidden="true" className="size-[1.125rem]" />
        </span>
        <Link
          href={href}
          onClick={guardNavigationClick}
          className="font-medium text-ink after:absolute after:inset-0 after:rounded-xl focus-visible:outline-none focus-visible:after:ring-2 focus-visible:after:ring-accent focus-visible:after:ring-offset-2"
        >
          {label}
        </Link>
        <ArrowUpRight
          aria-hidden="true"
          className="ml-auto size-4 text-ink-muted transition-colors group-hover:text-accent"
        />
      </div>
      <div className="flex flex-wrap items-baseline justify-between gap-2">
        {pending ? (
          <span className="text-sm text-ink-muted">{t('resources.loading')}</span>
        ) : error !== null ? (
          <span className="flex items-center gap-2">
            <span className="text-xs text-ink-muted">{t('resources.unavailable')}</span>
            <Button variant="ghost" size="sm" className="relative z-10 min-h-11" onClick={onRetry}>
              {tCommon('actions.retry')}
            </Button>
          </span>
        ) : (
          <span className="text-2xl font-semibold tracking-tight text-ink tabular-nums">
            {count ?? 0}
          </span>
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
    <table
      role="table"
      className="block w-full table-fixed border-collapse overflow-hidden rounded-xl bg-surface ring-1 ring-border sm:table"
    >
      <caption className="sr-only">{t('logs.listLabel')}</caption>
      <thead className="hidden sm:table-header-group">
        <tr className="border-b border-border bg-surface-muted/60 text-left text-xs text-ink-muted">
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
      <tbody role="rowgroup" className="block sm:table-row-group">
        {entries.map((entry) => (
          <tr
            key={entry.id}
            role="row"
            className="grid grid-cols-2 gap-x-4 gap-y-3 border-b border-border p-4 align-top last:border-b-0 sm:table-row sm:p-0"
          >
            <td
              role="cell"
              className="text-xs leading-relaxed break-words text-ink-muted sm:px-4 sm:py-3"
            >
              <span className="mb-1 block font-medium sm:hidden">{t('logs.columns.when')}</span>
              {formatUtcDateTime(entry.ts)}
            </td>
            <td role="cell" className="text-sm font-medium break-words text-ink sm:px-4 sm:py-3">
              <span className="mb-1 block text-xs font-medium text-ink-muted sm:hidden">
                {t('logs.columns.event')}
              </span>
              {entry.type}
            </td>
            <td role="cell" className="text-xs break-all text-ink-muted sm:px-4 sm:py-3">
              <span className="mb-1 block font-medium sm:hidden">{t('logs.columns.chat')}</span>
              <span className="font-mono">{entry.chat_id}</span>
            </td>
            <td role="cell" className="text-xs break-words text-ink-muted sm:px-4 sm:py-3">
              <span className="mb-1 block font-medium sm:hidden">{t('logs.columns.agent')}</span>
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
  const tActivity = useTranslations('activity');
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
      icon: Bot,
      count: agentsQuery.data?.length ?? null,
      pending: agentsQuery.isPending,
      error: agentsQuery.error,
      onRetry: () => void agentsQuery.refetch(),
    },
    {
      href: hrefFor('/team'),
      label: t('resources.teams'),
      icon: Network,
      count: teamsQuery.data?.length ?? null,
      pending: teamsQuery.isPending,
      error: teamsQuery.error,
      onRetry: () => void teamsQuery.refetch(),
    },
    {
      href: hrefFor('/workspace'),
      label: t('resources.workspaces'),
      icon: FolderOpen,
      count: workspacesQuery.data?.length ?? null,
      pending: workspacesQuery.isPending,
      error: workspacesQuery.error,
      onRetry: () => void workspacesQuery.refetch(),
    },
  ];

  return (
    <div className="flex flex-col gap-6">
      <header className="flex flex-col gap-2">
        <nav aria-label={t('breadcrumbLabel')}>
          <ol className="flex flex-wrap items-center gap-2 text-xs break-words text-ink-muted">
            <li className="min-w-0 break-all">{company.name}</li>
            <li aria-hidden="true">/</li>
            <li className="min-w-0 font-medium break-all text-ink">{project.name}</li>
          </ol>
        </nav>
        <div className="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1">
          <h1 className="text-[1.75rem] leading-tight font-semibold tracking-tight text-balance">
            {t('title')}
          </h1>
          <p className="flex items-center gap-2 rounded-lg border border-border bg-surface px-3 py-2 text-xs font-medium text-ink-muted">
            <CalendarDays aria-hidden="true" className="size-4" />
            {t('todayHint')}
          </p>
        </div>
        <p className="text-sm leading-relaxed break-words text-ink-muted">
          {project.description ?? t('project.noDescription')}
        </p>
        <p className="text-xs text-ink-muted">
          <span>{t('project.idLabel')}: </span>
          <code className="font-mono break-all">{project.id}</code>
        </p>
      </header>

      <section aria-labelledby="overview-activity-title" className="flex flex-col gap-3">
        <h2 id="overview-activity-title" className="text-base font-semibold text-ink">
          {t('activity.title')}
        </h2>
        <Link
          href={hrefFor('/activity')}
          onClick={guardNavigationClick}
          className="inline-flex min-h-11 items-center gap-2 self-start text-sm font-medium text-accent underline-offset-4 hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent"
        >
          {tActivity('browse')}
          <ArrowUpRight aria-hidden="true" className="size-4" />
        </Link>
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
