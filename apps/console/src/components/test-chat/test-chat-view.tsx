'use client';

import { useQuery } from '@tanstack/react-query';
import { ArrowLeft, FlaskConical } from 'lucide-react';
import { useTranslations } from 'next-intl';
import Link from 'next/link';
import { useSearchParams } from 'next/navigation';
import { useState } from 'react';
import { ResourceErrorState, ResourceState } from '@/components/resource-state';
import { Field } from '@/components/ui/field';
import { Select } from '@/components/ui/select';
import type { ApiError } from '@/lib/api/errors';
import { guardNavigationClick, confirmNavigationLeave } from '@/lib/tenancy/navigation-guard';
import { useProjectContext, type TenancyScope } from '@/lib/tenancy/project-context';
import type { Team } from '@/lib/teams/schemas';
import { getTeam, teamQueryKey } from '@/lib/teams/service';
import type { Workspace } from '@/lib/workspaces/schemas';
import { listWorkspaces, workspacesQueryKey } from '@/lib/workspaces/service';
import { TestChatSession } from './test-chat-session';

function ScopedTestChat({
  scope,
  team,
  sessionIdentity,
}: {
  scope: TenancyScope;
  team: Team;
  sessionIdentity: string;
}) {
  const t = useTranslations('testChat');
  const [workspaceId, setWorkspaceId] = useState('');
  const workspaces = useQuery<Workspace[], ApiError>({
    queryKey: workspacesQueryKey(scope),
    queryFn: ({ signal }) => listWorkspaces({ projectId: scope.projectId, signal }),
  });
  const selected = workspaces.data?.find((workspace) => workspace.id === workspaceId);
  if (workspaces.isPending) return <ResourceState variant="loading" title={t('loading')} />;
  if (workspaces.isError)
    return (
      <ResourceErrorState error={workspaces.error} onRetry={() => void workspaces.refetch()} />
    );
  if (workspaces.data.length === 0)
    return (
      <ResourceState variant="empty" title={t('noWorkspace')} description={t('noWorkspaceBody')} />
    );
  return (
    <div className="flex flex-col gap-5">
      <div className="max-w-md">
        <Field id="test-chat-workspace" label={t('workspace')} hint={t('workspaceHint')}>
          {(control) => (
            <Select
              {...control}
              value={selected?.id ?? ''}
              onChange={(event) => {
                if (confirmNavigationLeave()) setWorkspaceId(event.target.value);
              }}
            >
              <option value="">{t('chooseWorkspace')}</option>
              {workspaces.data.map((workspace) => (
                <option key={workspace.id} value={workspace.id}>
                  {workspace.name}
                </option>
              ))}
            </Select>
          )}
        </Field>
      </div>
      {selected !== undefined && (
        <TestChatSession
          key={selected.id}
          projectId={scope.projectId}
          teamId={team.id}
          teamName={team.name}
          workspaceId={selected.id}
          sessionIdentity={sessionIdentity}
        />
      )}
    </div>
  );
}

export function TestChatView({ sessionIdentity }: { sessionIdentity: string }) {
  const t = useTranslations('testChat');
  const context = useProjectContext();
  const search = useSearchParams();
  const requested = search.get('team_id');
  const teamId = requested !== null && /^[A-Za-z0-9_-]{1,128}$/.test(requested) ? requested : null;
  const scope = context.scope;
  const team = useQuery<Team, ApiError>({
    queryKey:
      scope !== null && teamId !== null ? teamQueryKey(scope, teamId) : ['test-chat', 'idle'],
    queryFn: ({ signal }) =>
      getTeam({ projectId: scope?.projectId ?? '', teamId: teamId ?? '', signal }),
    enabled: scope !== null && teamId !== null,
  });
  if (scope === null) return null;
  return (
    <div className="mx-auto flex w-full max-w-5xl flex-col gap-6">
      <header className="space-y-3">
        <Link
          href={context.hrefFor('/team', teamId === null ? undefined : { team: teamId })}
          onClick={guardNavigationClick}
          className="inline-flex min-h-9 items-center gap-2 rounded text-sm text-ink-muted hover:text-ink focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent"
        >
          <ArrowLeft size={15} aria-hidden="true" />
          {t('back')}
        </Link>
        <div className="flex items-center gap-3">
          <FlaskConical size={22} className="text-accent" aria-hidden="true" />
          <h1 className="text-2xl font-semibold tracking-tight">{t('title')}</h1>
        </div>
        <p className="text-sm text-ink-muted">{t('description')}</p>
      </header>
      {teamId === null ? (
        <ResourceState variant="empty" title={t('selectTeam')} />
      ) : team.isPending ? (
        <ResourceState variant="loading" title={t('loading')} />
      ) : team.isError ? (
        <ResourceErrorState error={team.error} onRetry={() => void team.refetch()} />
      ) : team.data.project_id !== scope.projectId ? (
        <ResourceState variant="error" title={t('errors.forbidden')} />
      ) : (
        <section aria-label={team.data.name} className="space-y-5">
          <div>
            <h2 className="text-lg font-semibold">{team.data.name}</h2>
            <p className="text-sm text-ink-muted">
              {t('members', { count: team.data.members.length })}
            </p>
          </div>
          <ScopedTestChat
            key={`${sessionIdentity}:${scope.companyId}:${scope.projectId}:${team.data.id}`}
            scope={scope}
            team={team.data}
            sessionIdentity={sessionIdentity}
          />
        </section>
      )}
    </div>
  );
}
