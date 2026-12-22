'use client';

import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useTranslations } from 'next-intl';
import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useMemo, useState } from 'react';
import { ResourceState, useApiErrorCopy } from '@/components/resource-state';
import { prioritizeCreated, useResourceFeedback } from '@/components/resource-feedback';
import { cn } from '@/lib/cn';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card } from '@/components/ui/card';
import { ConfirmDialog } from '@/components/ui/dialog';
import { Field } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { ApiError } from '@/lib/api/errors';
import type { Agent } from '@/lib/agents/schemas';
import { formatDate } from '@/lib/format-date';
import type { TenancyScope } from '@/lib/tenancy/query-keys';
import { useProjectContext } from '@/lib/tenancy/project-context';
import { deleteTeam, teamQueryKey, teamsQueryKey } from '@/lib/teams/service';
import type { Team } from '@/lib/teams/schemas';

function DismissibleError({
  error,
  dismissLabel,
  onDismiss,
}: {
  error: ApiError;
  dismissLabel: string;
  onDismiss: () => void;
}) {
  const copy = useApiErrorCopy(error);
  return (
    <ResourceState
      compact
      variant="error"
      title={copy.title}
      description={copy.description}
      action={{ label: dismissLabel, onClick: onDismiss }}
    />
  );
}

export function TeamsList({ teams, agents }: { teams: readonly Team[]; agents: readonly Agent[] }) {
  const t = useTranslations('teams');
  const router = useRouter();
  const queryClient = useQueryClient();
  const context = useProjectContext();
  const feedback = useResourceFeedback(context.scope, 'teams');
  const createdId = feedback?.kind === 'created' ? feedback.id : undefined;
  const [nameFilter, setNameFilter] = useState('');
  const [deleteTarget, setDeleteTarget] = useState<Team | null>(null);

  const agentNames = useMemo(() => {
    const names = new Map<string, string>();
    for (const agent of agents) {
      names.set(agent.id, agent.name);
    }
    return names;
  }, [agents]);

  const filtered = useMemo(() => {
    const query = nameFilter.trim().toLowerCase();
    if (query === '') {
      return [...teams];
    }
    return teams.filter((team) => team.name.toLowerCase().includes(query));
  }, [teams, nameFilter]);

  const deleteMutation = useMutation<{ target: Team; scope: TenancyScope }, ApiError, Team>({
    mutationFn: async (target) => {
      const scope = context.scope;
      if (scope === null) {
        throw new ApiError('server');
      }
      await deleteTeam({ projectId: scope.projectId, teamId: target.id });
      return { target, scope };
    },
    onSuccess: ({ target, scope }) => {
      queryClient.removeQueries({ queryKey: teamQueryKey(scope, target.id) });
      queryClient.setQueryData<Team[]>(teamsQueryKey(scope), (current) =>
        current === undefined ? current : current.filter((team) => team.id !== target.id),
      );
      setDeleteTarget(null);
    },
    onError: () => {
      setDeleteTarget(null);
    },
  });

  const confirmDelete = () => {
    if (deleteTarget === null || deleteMutation.isPending) {
      return;
    }
    deleteMutation.mutate(deleteTarget);
  };

  return (
    <div className="flex flex-col gap-8">
      <header className="flex flex-col gap-2">
        <h1 className="text-[1.75rem] leading-tight font-semibold tracking-tight text-balance">
          {t('title')}
        </h1>
        <p className="text-base leading-relaxed text-ink-muted">{t('subtitle')}</p>
      </header>

      <div className="flex flex-wrap items-end justify-between gap-4">
        <Field id="teams-filter" label={t('list.filterLabel')} labelHidden>
          {(control) => (
            <Input
              {...control}
              type="search"
              className="w-64"
              placeholder={t('list.filterPlaceholder')}
              value={nameFilter}
              onChange={(event) => setNameFilter(event.target.value)}
            />
          )}
        </Field>
        <div className="flex items-center gap-4">
          <p role="status" className="text-sm text-ink-muted">
            {t('list.count', { count: filtered.length })}
          </p>
          <Button onClick={() => router.push(context.hrefFor('/team', { team: 'new' }))}>
            {t('create')}
          </Button>
        </div>
      </div>

      {deleteMutation.isError && deleteMutation.error !== null && (
        <DismissibleError
          error={deleteMutation.error}
          dismissLabel={t('list.deleteErrorDismiss')}
          onDismiss={() => deleteMutation.reset()}
        />
      )}

      {filtered.length === 0 ? (
        teams.length === 0 ? (
          <ResourceState
            variant="empty"
            title={t('list.emptyTitle')}
            description={t('list.emptyBody')}
            action={{
              label: t('create'),
              onClick: () => router.push(context.hrefFor('/team', { team: 'new' })),
            }}
          />
        ) : (
          <ResourceState
            variant="empty"
            title={t('list.filteredEmptyTitle')}
            description={t('list.filteredEmptyBody')}
          />
        )
      ) : (
        <Card className="overflow-x-auto">
          <table className="w-full min-w-[48rem] text-sm">
            <caption className="sr-only">{t('list.tableLabel')}</caption>
            <thead>
              <tr className="border-b border-border text-left text-ink-muted">
                <th scope="col" className="px-4 py-3 font-medium">
                  {t('list.nameColumn')}
                </th>
                <th scope="col" className="px-4 py-3 font-medium">
                  {t('list.orchestratorColumn')}
                </th>
                <th scope="col" className="px-4 py-3 font-medium">
                  {t('list.membersColumn')}
                </th>
                <th scope="col" className="px-4 py-3 font-medium">
                  {t('list.updatedColumn')}
                </th>
                <th scope="col" className="px-4 py-3 text-right font-medium">
                  {t('list.actionsColumn')}
                </th>
              </tr>
            </thead>
            <tbody>
              {prioritizeCreated(filtered, createdId).map((team) => (
                <tr
                  key={team.id}
                  className={cn(
                    'border-b border-border last:border-b-0',
                    team.id === createdId && 'bg-accent-soft',
                  )}
                >
                  <td className="px-4 py-3 font-medium">
                    <Link
                      href={context.hrefFor('/team', { team: team.id })}
                      className="rounded focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent focus-visible:ring-offset-2 focus-visible:ring-offset-surface"
                    >
                      {team.name}
                    </Link>
                    {team.id === createdId && (
                      <span className="ml-2">
                        <Badge variant="accent">{t('list.newBadge')}</Badge>
                      </span>
                    )}
                  </td>
                  <td className="px-4 py-3">
                    <span className="font-mono text-xs text-ink-muted">
                      {agentNames.get(team.orchestrator_id) ?? team.orchestrator_id}
                    </span>
                  </td>
                  <td className="px-4 py-3 text-ink-muted">
                    {t('list.membersCount', { count: team.members.length })}
                  </td>
                  <td className="px-4 py-3 text-ink-muted">
                    {formatDate(team.updated_at) ?? team.updated_at}
                  </td>
                  <td className="px-4 py-3">
                    <div className="flex items-center justify-end gap-1">
                      <Link
                        href={context.hrefFor('/team', { team: team.id })}
                        aria-label={t('list.openTeam', { name: team.name })}
                        className="inline-flex h-9 items-center rounded-lg px-3 text-sm font-medium text-ink transition-colors duration-150 hover:bg-surface-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent focus-visible:ring-offset-2 focus-visible:ring-offset-surface"
                      >
                        {t('list.open')}
                      </Link>
                      <Link
                        href={context.hrefFor('/team/test', { team_id: team.id })}
                        aria-label={t('testNamed', { name: team.name })}
                        className="inline-flex h-9 items-center rounded-lg px-3 text-sm font-medium text-accent hover:bg-accent-soft focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent"
                      >
                        {t('test')}
                      </Link>
                      <Button
                        variant="ghost"
                        size="sm"
                        aria-label={t('list.deleteTeam', { name: team.name })}
                        onClick={() => setDeleteTarget(team)}
                      >
                        {t('list.delete')}
                      </Button>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </Card>
      )}

      <ConfirmDialog
        open={deleteTarget !== null}
        title={t('list.deleteTitle')}
        description={
          deleteTarget === null ? undefined : t('list.deleteBody', { name: deleteTarget.name })
        }
        confirmLabel={t('list.deleteConfirm')}
        cancelLabel={t('cancel')}
        onConfirm={confirmDelete}
        onCancel={() => setDeleteTarget(null)}
      />
    </div>
  );
}
