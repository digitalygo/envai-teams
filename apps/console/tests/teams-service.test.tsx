import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  createTeam,
  deleteTeam,
  getTeam,
  listTeams,
  teamQueryKey,
  teamsQueryKey,
  updateTeam,
} from '@/lib/teams/service';
import { headerValue } from './mock-api';
import { setTenancyMock, testProject } from './helpers';
import {
  renderTeamsView,
  requestsToUrl,
  teamDetailRoute,
  teamsRoutes,
  testTeam,
} from './teams-fixtures';

const navigation = vi.hoisted(() => ({
  replace: vi.fn(),
  push: vi.fn(),
  prefetch: vi.fn(),
  back: vi.fn(),
  pathname: '/team',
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

describe('teams service', () => {
  it('lists teams with the project scope header', async () => {
    const { requests } = renderTeamsView(<span />);
    const teams = await listTeams({ projectId: testProject.id });
    expect(teams.map((team) => team.name)).toEqual(['team-ricerca', 'team-vuoto']);
    const read = requestsToUrl(requests, '/teams').find(
      (request) => request.method === 'get' && request.url === '/teams',
    );
    expect(headerValue(read?.headers ?? {}, 'X-Envai-Project-Id')).toBe(testProject.id);
  });

  it('gets a single team by encoded id', async () => {
    renderTeamsView(<span />, { routes: [...teamsRoutes(), teamDetailRoute(testTeam)] });
    const team = await getTeam({ projectId: testProject.id, teamId: testTeam.id });
    expect(team.id).toBe(testTeam.id);
    expect(team.members[0]?.name).toBe('bozze-testo');
  });

  it('creates a team with csrf and scope headers', async () => {
    const { requests } = renderTeamsView(<span />, {
      routes: [
        ...teamsRoutes(),
        { method: 'post', url: '/teams', status: 201, data: { data: testTeam } },
      ],
    });
    await createTeam({
      projectId: testProject.id,
      body: { name: 'nuovo-team', description: null, orchestrator_id: 'agt_1', members: [] },
    });
    const post = requestsToUrl(requests, '/teams').find((request) => request.method === 'post');
    expect(headerValue(post?.headers ?? {}, 'X-CSRF-TOKEN')).toBe('csrf-test');
    expect(headerValue(post?.headers ?? {}, 'X-Envai-Project-Id')).toBe(testProject.id);
  });

  it('updates a team with put', async () => {
    const { requests } = renderTeamsView(<span />, {
      routes: [
        ...teamsRoutes(),
        {
          method: 'put',
          url: `/teams/${testTeam.id}`,
          status: 200,
          data: { data: testTeam },
        },
      ],
    });
    await updateTeam({
      projectId: testProject.id,
      teamId: testTeam.id,
      body: { name: 'team-nuovo' },
    });
    const put = requestsToUrl(requests, `/teams/${testTeam.id}`).find(
      (request) => request.method === 'put',
    );
    expect(put?.data).toEqual({ name: 'team-nuovo' });
  });

  it('deletes a team and parses the empty 204 response', async () => {
    renderTeamsView(<span />, {
      routes: [...teamsRoutes(), { method: 'delete', url: `/teams/${testTeam.id}`, status: 204 }],
    });
    await expect(
      deleteTeam({ projectId: testProject.id, teamId: testTeam.id }),
    ).resolves.toBeUndefined();
  });

  it('maps 409 to a conflict ApiError', async () => {
    renderTeamsView(<span />, {
      routes: [
        ...teamsRoutes(),
        {
          method: 'delete',
          url: `/teams/${testTeam.id}`,
          status: 409,
          data: { error: { type: 'conflict', message: 'chats' } },
        },
      ],
    });
    await expect(
      deleteTeam({ projectId: testProject.id, teamId: testTeam.id }),
    ).rejects.toMatchObject({ kind: 'conflict' });
  });

  it('builds scoped query keys under the management root', () => {
    const scope = { companyId: 'cmp_1', projectId: 'prj_1' };
    expect(teamsQueryKey(scope)).toEqual(['management', 'cmp_1', 'prj_1', 'teams']);
    expect(teamQueryKey(scope, 'team_1')).toEqual([
      'management',
      'cmp_1',
      'prj_1',
      'teams',
      'team_1',
    ]);
  });
});
