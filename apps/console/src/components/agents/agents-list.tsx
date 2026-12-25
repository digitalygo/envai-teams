'use client';

import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useTranslations } from 'next-intl';
import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useMemo, useState } from 'react';
import { ResourceState, useApiErrorCopy } from '@/components/resource-state';
import { Badge } from '@/components/ui/badge';
import { prioritizeCreated, useResourceFeedback } from '@/components/resource-feedback';
import { cn } from '@/lib/cn';
import { Button } from '@/components/ui/button';
import { Card } from '@/components/ui/card';
import { ConfirmDialog } from '@/components/ui/dialog';
import { Field } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { Select } from '@/components/ui/select';
import { ApiError } from '@/lib/api/errors';
import { agentQueryKey, agentsQueryKey, deleteAgent } from '@/lib/agents/service';
import type { Agent, AgentMode } from '@/lib/agents/schemas';
import { formatDate } from '@/lib/format-date';
import type { TenancyScope } from '@/lib/tenancy/query-keys';
import { useProjectContext } from '@/lib/tenancy/project-context';

type ModeFilter = 'all' | 'primary' | 'subagent';

function isModeFilter(value: string): value is Exclude<ModeFilter, 'all'> {
  return value === 'primary' || value === 'subagent';
}

function ModeBadge({ mode }: { mode: AgentMode }) {
  const t = useTranslations('agents');
  return <Badge variant={mode === 'primary' ? 'accent' : 'neutral'}>{t(`modes.${mode}`)}</Badge>;
}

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

export function AgentsList({ agents }: { agents: readonly Agent[] }) {
  const t = useTranslations('agents');
  const router = useRouter();
  const queryClient = useQueryClient();
  const context = useProjectContext();
  const feedback = useResourceFeedback(context.scope, 'agents');
  const createdId = feedback?.kind === 'created' ? feedback.id : undefined;
  const [nameFilter, setNameFilter] = useState('');
  const [modeFilter, setModeFilter] = useState<ModeFilter>('all');
  const [deleteTarget, setDeleteTarget] = useState<Agent | null>(null);

  const filtered = useMemo(() => {
    const query = nameFilter.trim().toLowerCase();
    return agents.filter((agent) => {
      const matchesName = query === '' || agent.name.toLowerCase().includes(query);
      const matchesMode = modeFilter === 'all' || agent.mode === modeFilter;
      return matchesName && matchesMode;
    });
  }, [agents, nameFilter, modeFilter]);

  const deleteMutation = useMutation<{ target: Agent; scope: TenancyScope }, ApiError, Agent>({
    mutationFn: async (target) => {
      const scope = context.scope;
      if (scope === null) {
        throw new ApiError('server');
      }
      await deleteAgent({ projectId: scope.projectId, agentId: target.id });
      return { target, scope };
    },
    onSuccess: ({ target, scope }) => {
      queryClient.removeQueries({ queryKey: agentQueryKey(scope, target.id) });
      queryClient.setQueryData<Agent[]>(agentsQueryKey(scope), (current) =>
        current === undefined ? current : current.filter((agent) => agent.id !== target.id),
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
        <div className="flex flex-wrap items-end gap-3">
          <Field id="agents-filter" label={t('list.filterLabel')} labelHidden>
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
          <div className="w-48">
            <Field id="agents-mode-filter" label={t('list.modeFilterLabel')} labelHidden>
              {(control) => (
                <Select
                  {...control}
                  value={modeFilter}
                  onChange={(event) => {
                    const value = event.target.value;
                    setModeFilter(value === 'all' || isModeFilter(value) ? value : 'all');
                  }}
                >
                  <option value="all">{t('list.modeFilterAll')}</option>
                  <option value="primary">{t('modes.primary')}</option>
                  <option value="subagent">{t('modes.subagent')}</option>
                </Select>
              )}
            </Field>
          </div>
        </div>
        <div className="flex items-center gap-4">
          <p role="status" className="text-sm text-ink-muted">
            {t('list.count', { count: filtered.length })}
          </p>
          <Button onClick={() => router.push(context.hrefFor('/agents', { agent: 'new' }))}>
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
        agents.length === 0 ? (
          <ResourceState
            variant="empty"
            title={t('list.emptyTitle')}
            description={t('list.emptyBody')}
            action={{
              label: t('create'),
              onClick: () => router.push(context.hrefFor('/agents', { agent: 'new' })),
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
                  {t('list.modeColumn')}
                </th>
                <th scope="col" className="px-4 py-3 font-medium">
                  {t('list.modelColumn')}
                </th>
                <th scope="col" className="px-4 py-3 font-medium">
                  {t('list.descriptionColumn')}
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
              {prioritizeCreated(filtered, createdId).map((agent) => (
                <tr
                  key={agent.id}
                  className={cn(
                    'border-b border-border last:border-b-0',
                    agent.id === createdId && 'bg-accent-soft',
                  )}
                >
                  <td className="px-4 py-3 font-medium">
                    <Link
                      href={context.hrefFor('/agents', { agent: agent.id })}
                      className="rounded focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent focus-visible:ring-offset-2 focus-visible:ring-offset-surface"
                    >
                      {agent.name}
                    </Link>
                    {agent.id === createdId && (
                      <span className="ml-2">
                        <Badge variant="accent">{t('list.newBadge')}</Badge>
                      </span>
                    )}
                  </td>
                  <td className="px-4 py-3">
                    <ModeBadge mode={agent.mode} />
                  </td>
                  <td className="px-4 py-3">
                    {agent.model === null ? (
                      <span className="text-ink-muted">{t('list.modelDefault')}</span>
                    ) : (
                      <span className="font-mono text-xs">{agent.model}</span>
                    )}
                  </td>
                  <td className="max-w-64 px-4 py-3">
                    <span
                      className="block truncate text-ink-muted"
                      title={agent.description ?? undefined}
                    >
                      {agent.description ?? t('list.noDescription')}
                    </span>
                  </td>
                  <td className="px-4 py-3 text-ink-muted">
                    {formatDate(agent.updated_at) ?? agent.updated_at}
                  </td>
                  <td className="px-4 py-3">
                    <div className="flex items-center justify-end gap-1">
                      <Link
                        href={context.hrefFor('/agents', { agent: agent.id })}
                        aria-label={t('list.openAgent', { name: agent.name })}
                        className="inline-flex h-9 items-center rounded-lg px-3 text-sm font-medium text-ink transition-colors duration-150 hover:bg-surface-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent focus-visible:ring-offset-2 focus-visible:ring-offset-surface"
                      >
                        {t('list.open')}
                      </Link>
                      <Button
                        variant="ghost"
                        size="sm"
                        aria-label={t('list.deleteAgent', { name: agent.name })}
                        onClick={() => setDeleteTarget(agent)}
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
