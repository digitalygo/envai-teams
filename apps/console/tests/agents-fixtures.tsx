import { SaveOutcomeProvider } from '@/components/save-outcome';
import { QueryClientProvider } from '@tanstack/react-query';
import { NextIntlClientProvider } from 'next-intl';
import { render, type RenderResult } from '@testing-library/react';
import type { ReactElement } from 'react';
import type { QueryClient } from '@tanstack/react-query';
import agentsMessages from '../messages/it/agents.json';
import activityMessages from '../messages/it/activity.json';
import commonMessages from '../messages/it/common.json';
import markdownEditorMessages from '../messages/it/markdown-editor.json';
import shellMessages from '../messages/it/shell.json';
import tenancyMessages from '../messages/it/tenancy.json';
import { apiClient } from '@/lib/api/client';
import { ProjectProvider } from '@/lib/tenancy/project-context';
import type { Agent } from '@/lib/agents/schemas';
import { createTestQueryClient, testCompany, testProject, testUser } from './helpers';
import { createMockApi, type MockRoute, type RecordedRequest } from './mock-api';

export const featureMessages = {
  common: commonMessages,
  shell: shellMessages,
  tenancy: tenancyMessages,
  agents: agentsMessages,
  activity: activityMessages,
  markdownEditor: markdownEditorMessages,
} as never;

export const csrfRoute: MockRoute = {
  method: 'get',
  url: '/auth/csrf',
  status: 200,
  data: { data: { csrf_token: 'csrf-test' } },
};

export function times(count: number, factory: () => MockRoute): MockRoute[] {
  return Array.from({ length: count }, factory);
}

export function pageEnvelope(items: unknown[]): unknown {
  return {
    data: items,
    meta: { current_page: 1, last_page: 1, per_page: 100, total: items.length },
  };
}

export function companiesRoute(): MockRoute {
  return { method: 'get', url: '/companies', status: 200, data: pageEnvelope([testCompany]) };
}

export function projectsRoute(): MockRoute {
  return {
    method: 'get',
    url: `/companies/${testCompany.id}/projects`,
    status: 200,
    data: pageEnvelope([testProject]),
  };
}

export const testAgentPrimary: Agent = {
  id: 'agt_01j5agentprimary00000000000a',
  project_id: testProject.id,
  created_by_user_id: testUser.id,
  name: 'ricerca-mercato',
  description: 'Agente orchestratore della ricerca.',
  system_prompt: 'Sei l orchestratore della ricerca.',
  model: 'openai/gpt-5',
  mode: 'primary',
  tools_enabled: [{ name: 'read' }, { name: 'wiki_search', source: 'kept' }],
  external_tools_enabled: [{ name: 'send_email' }],
  permissions: { web: true },
  can_write_knowledge: true,
  can_write_skills: false,
  config: { style: 'conciso' },
  created_at: '2026-03-01T09:00:00.000000Z',
  updated_at: '2026-03-02T09:00:00.000000Z',
};

export const testAgentSubagent: Agent = {
  ...testAgentPrimary,
  id: 'agt_01j5agentsubagent0000000000b',
  name: 'bozze-testo',
  description: null,
  system_prompt: 'Scrivi bozze di testo.',
  model: null,
  mode: 'subagent',
  tools_enabled: [],
  external_tools_enabled: [],
  permissions: {},
  can_write_knowledge: false,
  can_write_skills: false,
  config: {},
  updated_at: '2026-03-03T09:00:00.000000Z',
};

export const testAgentThird: Agent = {
  ...testAgentSubagent,
  id: 'agt_01j5agentthird000000000000c',
  name: 'revisione-legale',
  description: 'Revisione della conformita.',
  model: 'anthropic/claude-4',
  updated_at: '2026-03-04T09:00:00.000000Z',
};

export const testAgentEmptyLists: Agent = {
  ...testAgentSubagent,
  id: 'agt_01j5agentemptylists000000e',
  name: 'agente-minimo',
  description: null,
  permissions: [],
  config: [],
  updated_at: '2026-03-07T09:00:00.000000Z',
};

export const testAgentStringPermissions: Agent = {
  ...testAgentSubagent,
  id: 'agt_01j5agentstringperms00000f',
  name: 'agente-permessi-lista',
  description: null,
  permissions: ['chat:read', 'memory:write'],
  config: [],
  updated_at: '2026-03-08T09:00:00.000000Z',
};

export const testAgentSecondPrimary: Agent = {
  ...testAgentPrimary,
  id: 'agt_01j5agentsecondprimary00g',
  name: 'pianificazione',
  description: 'Secondo orchestratore primario.',
  system_prompt: 'Sei il secondo orchestratore.',
  updated_at: '2026-03-09T09:00:00.000000Z',
};

export const testAgentForbiddenConfig: Agent = {
  ...testAgentSubagent,
  id: 'agt_01j5agentforbiddenconfig0h',
  name: 'agente-config-vietata',
  description: null,
  config: { limits: { Max_Tokens: 42 } },
  updated_at: '2026-03-10T09:00:00.000000Z',
};

export const testAgentDuplicateTools: Agent = {
  ...testAgentSubagent,
  id: 'agt_01j5agentduplicatetools00i',
  name: 'agente-strumenti-duplicati',
  description: null,
  tools_enabled: [
    { name: 'read' },
    { name: 'wiki_search', source: 'kept' },
    { name: 'read', extra: 1 },
    { name: 'legacy_tool', source: 'legacy' },
  ],
  updated_at: '2026-03-11T09:00:00.000000Z',
};

export const modelCatalogFixture = {
  object: 'list',
  data: [
    {
      id: 'openai/gpt-5',
      object: 'model',
      type: 'llm',
      display_name: 'GPT-5',
      deprecated: false,
    },
    {
      id: 'anthropic/claude-4',
      object: 'model',
      type: 'llm',
      display_name: null,
      deprecated: true,
    },
    { id: 'team_crm', object: 'model', type: 'team', owned_by: 'envai' },
  ],
  defaults: { orchestrator: 'openai/gpt-5', subagent: null },
};

export const clientToolsFixture = {
  data: [
    { id: 'tool_01', name: 'send_email', kind: 'client', description: null },
    { id: 'tool_02', name: 'lookup_order', kind: 'client', description: null },
    { id: 'tool_03', name: 'internal_tool', kind: 'server', description: null },
  ],
};

export const defaultAgentList = [testAgentPrimary, testAgentSubagent, testAgentThird];

export function agentDetailRoute(agent: Agent): MockRoute {
  return {
    method: 'get',
    url: `/agents/${agent.id}`,
    status: 200,
    data: { data: agent },
  };
}

export function agentsRoutes(options: { agents?: Agent[] } = {}): MockRoute[] {
  const agents = options.agents ?? defaultAgentList;
  return [
    ...times(3, () => companiesRoute()),
    ...times(3, () => projectsRoute()),
    ...times(8, () => csrfRoute),
    ...times(3, () => ({
      method: 'get' as const,
      url: '/agents',
      status: 200,
      data: { data: agents },
    })),
    ...times(3, () => ({
      method: 'get' as const,
      url: '/models',
      status: 200,
      data: modelCatalogFixture,
    })),
    ...times(3, () => ({
      method: 'get' as const,
      url: '/tools',
      status: 200,
      data: clientToolsFixture,
    })),
  ];
}

export type RenderAgentsResult = RenderResult & {
  requests: RecordedRequest[];
  queryClient: QueryClient;
};

export function renderAgentsView(
  ui: ReactElement,
  options: { routes?: MockRoute[] } = {},
): RenderAgentsResult {
  const { adapter, requests } = createMockApi(options.routes ?? agentsRoutes());
  apiClient.defaults.adapter = adapter;
  const queryClient = createTestQueryClient();
  const result = render(
    <NextIntlClientProvider locale="it" messages={featureMessages} timeZone="Europe/Rome">
      <QueryClientProvider client={queryClient}>
        <ProjectProvider user={testUser}>
          <SaveOutcomeProvider>{ui}</SaveOutcomeProvider>
        </ProjectProvider>
      </QueryClientProvider>
    </NextIntlClientProvider>,
  );
  return { ...result, requests, queryClient };
}

export function renderAgentsScoped(
  ui: ReactElement,
  options: { routes?: MockRoute[] } = {},
): RenderAgentsResult & { rerenderAgents: (next: ReactElement) => void } {
  const { adapter, requests } = createMockApi(options.routes ?? agentsRoutes());
  apiClient.defaults.adapter = adapter;
  const queryClient = createTestQueryClient();
  const tree = (inner: ReactElement) => (
    <NextIntlClientProvider locale="it" messages={featureMessages} timeZone="Europe/Rome">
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
    rerenderAgents: (next: ReactElement) => result.rerender(tree(next)),
  };
}

export function requestsToUrl(requests: RecordedRequest[], fragment: string): RecordedRequest[] {
  return requests.filter((request) => request.url.includes(fragment));
}
