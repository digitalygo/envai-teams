'use client';

import { useQuery } from '@tanstack/react-query';
import { useTranslations } from 'next-intl';
import { useSearchParams } from 'next/navigation';
import { ResourceErrorState, ResourceState } from '@/components/resource-state';
import { ApiError } from '@/lib/api/errors';
import type { Agent } from '@/lib/agents/schemas';
import { agentsQueryKey, listAgents } from '@/lib/agents/service';
import { useProjectContext } from '@/lib/tenancy/project-context';
import { TeamEditorPage } from '@/components/teams/team-editor';
import { TeamsList } from '@/components/teams/teams-list';
import { listTeams, teamsQueryKey } from '@/lib/teams/service';
import type { Team } from '@/lib/teams/schemas';

export function TeamsView() {
  const t = useTranslations('teams');
  const context = useProjectContext();
  const searchParams = useSearchParams();
  const teamParam = searchParams.get('team');
  const scope = context.scope;

  const teamsQuery = useQuery<Team[], ApiError>({
    queryKey: scope !== null ? teamsQueryKey(scope) : ['teams', 'view-idle'],
    queryFn: ({ signal }) => listTeams({ projectId: scope?.projectId ?? '', signal }),
    enabled: scope !== null,
  });

  const agentsQuery = useQuery<Agent[], ApiError>({
    queryKey: scope !== null ? agentsQueryKey(scope) : ['teams', 'agents-idle'],
    queryFn: ({ signal }) => listAgents({ projectId: scope?.projectId ?? '', signal }),
    enabled: scope !== null,
  });

  if (scope === null) {
    return null;
  }

  if (teamParam !== null) {
    return (
      <TeamEditorPage
        mode={teamParam === 'new' ? 'create' : 'edit'}
        teamId={teamParam === 'new' ? undefined : teamParam}
        agents={agentsQuery.data ?? []}
      />
    );
  }

  if (teamsQuery.isPending) {
    return <ResourceState variant="loading" title={t('states.loading')} />;
  }

  if (teamsQuery.isError && teamsQuery.error !== null) {
    return (
      <ResourceErrorState error={teamsQuery.error} onRetry={() => void teamsQuery.refetch()} />
    );
  }

  return <TeamsList teams={teamsQuery.data ?? []} agents={agentsQuery.data ?? []} />;
}
