import { afterEach, describe, expect, it, vi } from 'vitest';
import { ApiError } from '@/lib/api/errors';
import {
  createAgent,
  deleteAgent,
  getAgent,
  listAgents,
  listClientTools,
  listLlmModels,
  updateAgent,
} from '@/lib/agents/service';
import { headerValue } from './mock-api';
import { setTenancyMock, testProject } from './helpers';
import {
  agentDetailRoute,
  agentsRoutes,
  modelCatalogFixture,
  renderAgentsView,
  requestsToUrl,
  testAgentPrimary,
} from './agents-fixtures';

const navigation = vi.hoisted(() => ({
  replace: vi.fn(),
  push: vi.fn(),
  prefetch: vi.fn(),
  back: vi.fn(),
  pathname: '/agents',
  searchParams: new URLSearchParams(''),
}));

vi.mock('next/navigation', () => ({
  useRouter: () => navigation,
  usePathname: () => navigation.pathname,
  useSearchParams: () => navigation.searchParams,
}));

afterEach(() => {
  setTenancyMock();
});

describe('agents service', () => {
  it('lists agents with the project scope header', async () => {
    const { requests } = renderAgentsView(<span />, {
      routes: agentsRoutes(),
    });
    const agents = await listAgents({ projectId: testProject.id });
    expect(agents.map((agent) => agent.name)).toEqual([
      'ricerca-mercato',
      'bozze-testo',
      'revisione-legale',
    ]);
    const scoped = requestsToUrl(requests, '/agents').filter(
      (request) => request.method === 'get' && !request.url.includes('companies'),
    );
    expect(headerValue(scoped[0]?.headers ?? {}, 'X-Envai-Project-Id')).toBe(testProject.id);
  });

  it('gets a single agent by encoded id', async () => {
    renderAgentsView(<span />, {
      routes: [...agentsRoutes(), agentDetailRoute(testAgentPrimary)],
    });
    const agent = await getAgent({ projectId: testProject.id, agentId: testAgentPrimary.id });
    expect(agent.id).toBe(testAgentPrimary.id);
  });

  it('creates an agent with csrf and scope headers', async () => {
    const { requests } = renderAgentsView(<span />, {
      routes: [
        ...agentsRoutes(),
        { method: 'post', url: '/agents', status: 201, data: { data: testAgentPrimary } },
      ],
    });
    const created = await createAgent({
      projectId: testProject.id,
      body: { name: 'nuovo', system_prompt: 'p', mode: 'primary' },
    });
    expect(created.id).toBe(testAgentPrimary.id);
    const post = requestsToUrl(requests, '/agents').find((request) => request.method === 'post');
    expect(post).toBeDefined();
    expect(headerValue(post?.headers ?? {}, 'X-CSRF-TOKEN')).toBe('csrf-test');
    expect(headerValue(post?.headers ?? {}, 'X-Envai-Project-Id')).toBe(testProject.id);
    expect(post?.data).toEqual({ name: 'nuovo', system_prompt: 'p', mode: 'primary' });
  });

  it('updates an agent with put', async () => {
    const { requests } = renderAgentsView(<span />, {
      routes: [
        ...agentsRoutes(),
        {
          method: 'put',
          url: `/agents/${testAgentPrimary.id}`,
          status: 200,
          data: { data: testAgentPrimary },
        },
      ],
    });
    await updateAgent({
      projectId: testProject.id,
      agentId: testAgentPrimary.id,
      body: { system_prompt: 'aggiornato' },
    });
    const put = requestsToUrl(requests, `/agents/${testAgentPrimary.id}`).find(
      (request) => request.method === 'put',
    );
    expect(put?.data).toEqual({ system_prompt: 'aggiornato' });
  });

  it('deletes an agent and parses the empty 204 response', async () => {
    const { requests } = renderAgentsView(<span />, {
      routes: [
        ...agentsRoutes(),
        { method: 'delete', url: `/agents/${testAgentPrimary.id}`, status: 204 },
      ],
    });
    await expect(
      deleteAgent({ projectId: testProject.id, agentId: testAgentPrimary.id }),
    ).resolves.toBeUndefined();
    const del = requestsToUrl(requests, `/agents/${testAgentPrimary.id}`).find(
      (request) => request.method === 'delete',
    );
    expect(del).toBeDefined();
  });

  it('reads the raw model catalog', async () => {
    const { requests } = renderAgentsView(<span />, { routes: agentsRoutes() });
    const catalog = await listLlmModels({ projectId: testProject.id });
    expect(catalog.object).toBe('list');
    expect(catalog.defaults.orchestrator).toBe('openai/gpt-5');
    expect(modelCatalogFixture.data).toHaveLength(3);
    const read = requestsToUrl(requests, '/models')[0];
    expect(headerValue(read?.headers ?? {}, 'X-Envai-Project-Id')).toBe(testProject.id);
  });

  it('reads project client tools from the raw page envelope', async () => {
    renderAgentsView(<span />, { routes: agentsRoutes() });
    const tools = await listClientTools({ projectId: testProject.id });
    expect(tools.map((tool) => tool.name)).toEqual(['send_email', 'lookup_order', 'internal_tool']);
  });

  it('maps 409 to a conflict ApiError', async () => {
    renderAgentsView(<span />, {
      routes: [
        ...agentsRoutes(),
        {
          method: 'delete',
          url: `/agents/${testAgentPrimary.id}`,
          status: 409,
          data: { error: { type: 'conflict', message: 'orchestrator' } },
        },
      ],
    });
    await expect(
      deleteAgent({ projectId: testProject.id, agentId: testAgentPrimary.id }),
    ).rejects.toMatchObject({ kind: 'conflict' } satisfies Partial<ApiError>);
  });
});
