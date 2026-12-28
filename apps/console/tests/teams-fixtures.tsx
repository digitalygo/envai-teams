import { SaveOutcomeProvider } from '@/components/save-outcome';
import { QueryClientProvider } from '@tanstack/react-query';
import { NextIntlClientProvider } from 'next-intl';
import { render, type RenderResult } from '@testing-library/react';
import type { ReactElement } from 'react';
import type { QueryClient } from '@tanstack/react-query';
import commonMessages from '../messages/it/common.json';
import agentsMessages from '../messages/it/agents.json';
import shellMessages from '../messages/it/shell.json';
import teamsMessages from '../messages/it/teams.json';
import tenancyMessages from '../messages/it/tenancy.json';
import { apiClient } from '@/lib/api/client';
import { ProjectProvider } from '@/lib/tenancy/project-context';
import { testAgentPrimary, testAgentSubagent, testAgentThird } from './agents-fixtures';
import { createTestQueryClient, testCompany, testProject, testUser } from './helpers';
import { createMockApi, type MockRoute, type RecordedRequest } from './mock-api';
import type { Agent } from '@/lib/agents/schemas';
import type { Team } from '@/lib/teams/schemas';

export const testAgentFourth: Agent = {
  ...testAgentSubagent,
  id: 'agt_01j5agentfourth0000000000d',
  name: 'traduzione-en',
  description: 'Traduzione dei contenuti in inglese.',
};

export const teamMessages = {
  common: commonMessages,
  shell: shellMessages,
  tenancy: tenancyMessages,
  teams: teamsMessages,
  agents: agentsMessages,
} as never;

export const testTeam: Team = {
  id: 'team_01j5teamone000000000000000a',
  project_id: testProject.id,
  created_by_user_id: testUser.id,
  name: 'team-ricerca',
  description: 'Ricerca e redazione dei contenuti.',
  orchestrator_id: testAgentPrimary.id,
  members: [
    {
      agent_definition_id: testAgentSubagent.id,
      name: 'bozze-testo',
      position: 0,
      role: 'scrittore',
    },
    {
      agent_definition_id: testAgentThird.id,
      name: 'revisione-legale',
      position: 1,
      role: null,
    },
  ],
  created_at: '2026-03-05T09:00:00.000000Z',
  updated_at: '2026-03-06T09:00:00.000000Z',
};

export const emptyTeam: Team = {
  ...testTeam,
  id: 'team_01j5teamempty0000000000000b',
  name: 'team-vuoto',
  description: null,
  members: [],
};

export const defaultTeamList = [testTeam, emptyTeam];

export function teamDetailRoute(team: Team): MockRoute {
  return {
    method: 'get',
    url: `/teams/${team.id}`,
    status: 200,
    data: { data: team },
  };
}

export function teamsRoutes(
  options: { teams?: Team[]; withAgents?: boolean; agents?: Agent[] } = {},
): MockRoute[] {
  const teams = options.teams ?? defaultTeamList;
  const withAgents = options.withAgents ?? true;
  const agents = options.agents ?? [
    testAgentPrimary,
    testAgentSubagent,
    testAgentThird,
    testAgentFourth,
  ];
  return [
    {
      method: 'get',
      url: '/companies',
      status: 200,
      data: {
        data: [testCompany],
        meta: { current_page: 1, last_page: 1, per_page: 100, total: 1 },
      },
    },
    {
      method: 'get',
      url: `/companies/${testCompany.id}/projects`,
      status: 200,
      data: {
        data: [testProject],
        meta: { current_page: 1, last_page: 1, per_page: 100, total: 1 },
      },
    },
    ...Array.from({ length: 3 }, () => ({
      method: 'get' as const,
      url: '/companies',
      status: 200,
      data: {
        data: [testCompany],
        meta: { current_page: 1, last_page: 1, per_page: 100, total: 1 },
      },
    })),
    ...Array.from({ length: 3 }, () => ({
      method: 'get' as const,
      url: `/companies/${testCompany.id}/projects`,
      status: 200,
      data: {
        data: [testProject],
        meta: { current_page: 1, last_page: 1, per_page: 100, total: 1 },
      },
    })),
    ...Array.from({ length: 8 }, () => ({
      method: 'get' as const,
      url: '/auth/csrf',
      status: 200,
      data: { data: { csrf_token: 'csrf-test' } },
    })),
    ...Array.from({ length: 3 }, () => ({
      method: 'get' as const,
      url: '/teams',
      status: 200,
      data: { data: teams },
    })),
    ...(withAgents
      ? Array.from({ length: 3 }, () => ({
          method: 'get' as const,
          url: '/agents',
          status: 200,
          data: { data: agents },
        }))
      : []),
  ];
}

export type RenderTeamsResult = RenderResult & {
  requests: RecordedRequest[];
  queryClient: QueryClient;
};

export function renderTeamsView(
  ui: ReactElement,
  options: { routes?: MockRoute[] } = {},
): RenderTeamsResult {
  const { adapter, requests } = createMockApi(options.routes ?? teamsRoutes());
  apiClient.defaults.adapter = adapter;
  const queryClient = createTestQueryClient();
  const result = render(
    <NextIntlClientProvider locale="it" messages={teamMessages} timeZone="Europe/Rome">
      <QueryClientProvider client={queryClient}>
        <ProjectProvider user={testUser}>
          <SaveOutcomeProvider>{ui}</SaveOutcomeProvider>
        </ProjectProvider>
      </QueryClientProvider>
    </NextIntlClientProvider>,
  );
  return { ...result, requests, queryClient };
}

export function renderTeamsScoped(
  ui: ReactElement,
  options: { routes?: MockRoute[] } = {},
): RenderTeamsResult & { rerenderTeams: (next: ReactElement) => void } {
  const { adapter, requests } = createMockApi(options.routes ?? teamsRoutes());
  apiClient.defaults.adapter = adapter;
  const queryClient = createTestQueryClient();
  const tree = (inner: ReactElement) => (
    <NextIntlClientProvider locale="it" messages={teamMessages} timeZone="Europe/Rome">
      <QueryClientProvider client={queryClient}>
        <ProjectProvider user={testUser}>
          <SaveOutcomeProvider>{inner}</SaveOutcomeProvider>
        </ProjectProvider>
      </QueryClientProvider>
    </NextIntlClientProvider>
  );
  const result = render(tree(ui));
  return {
    ...result,
    requests,
    queryClient,
    rerenderTeams: (next: ReactElement) => result.rerender(tree(next)),
  };
}

export function requestsToUrl(requests: RecordedRequest[], fragment: string): RecordedRequest[] {
  return requests.filter((request) => request.url.includes(fragment));
}
