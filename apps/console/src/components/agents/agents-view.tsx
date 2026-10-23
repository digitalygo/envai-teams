'use client';

import { useQuery } from '@tanstack/react-query';
import { useTranslations } from 'next-intl';
import { useSearchParams } from 'next/navigation';
import { AgentsList } from '@/components/agents/agents-list';
import { AgentEditorPage } from '@/components/agents/agent-editor';
import { ResourceErrorState, ResourceState } from '@/components/resource-state';
import { agentsQueryKey, listAgents } from '@/lib/agents/service';
import type { Agent } from '@/lib/agents/schemas';
import { ApiError } from '@/lib/api/errors';
import { useProjectContext } from '@/lib/tenancy/project-context';

export function AgentsView() {
  const t = useTranslations('agents');
  const context = useProjectContext();
  const searchParams = useSearchParams();
  const agentParam = searchParams.get('agent');
  const scope = context.scope;

  const listQuery = useQuery<Agent[], ApiError>({
    queryKey: scope !== null ? agentsQueryKey(scope) : ['agents', 'view-idle'],
    queryFn: ({ signal }) => listAgents({ projectId: scope?.projectId ?? '', signal }),
    enabled: scope !== null,
  });

  if (scope === null) {
    return null;
  }

  if (agentParam !== null) {
    return (
      <AgentEditorPage
        mode={agentParam === 'new' ? 'create' : 'edit'}
        agentId={agentParam === 'new' ? undefined : agentParam}
      />
    );
  }

  if (listQuery.isPending) {
    return <ResourceState variant="loading" title={t('states.loading')} />;
  }

  if (listQuery.isError && listQuery.error !== null) {
    return <ResourceErrorState error={listQuery.error} onRetry={() => void listQuery.refetch()} />;
  }

  return <AgentsList agents={listQuery.data ?? []} />;
}
