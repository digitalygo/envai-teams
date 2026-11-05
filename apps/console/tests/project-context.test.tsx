import { act, render, renderHook, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { ReactNode } from 'react';
import { useQuery, type QueryClient } from '@tanstack/react-query';
import type { AuthUser } from '@/lib/auth/schemas';
import {
  buildScopedHref,
  ProjectProvider,
  resolveCompanyId,
  resolveProjectId,
  scopeKeyFor,
  useDraftGuard,
  useProjectContext,
} from '@/lib/tenancy/project-context';
import { confirmNavigationLeave } from '@/lib/tenancy/navigation-guard';
import { clearManagementCache, managementQueryKey } from '@/lib/tenancy/query-keys';
import {
  createProvidersWrapper,
  createTestQueryClient,
  secondaryCompany,
  secondaryProject,
  setTenancyMock,
  testCompany,
  testProject,
  testUser,
  unverifiedUser,
} from './helpers';

const navigation = vi.hoisted(() => ({
  replace: vi.fn(),
  pathname: '/dashboard',
  searchParams: new URLSearchParams(''),
}));

vi.mock('next/navigation', () => ({
  useRouter: () => ({
    replace: navigation.replace,
    push: vi.fn(),
    prefetch: vi.fn(),
    back: vi.fn(),
  }),
  usePathname: () => navigation.pathname,
  useSearchParams: () => navigation.searchParams,
}));

function projectWrapper(queryClient: QueryClient) {
  const Providers = createProvidersWrapper(queryClient);
  return function ProjectWrapper({ children }: { children: ReactNode }) {
    return (
      <Providers>
        <ProjectProvider user={testUser}>{children}</ProjectProvider>
      </Providers>
    );
  };
}

function renderProjectContext(queryClient = createTestQueryClient()) {
  return renderHook(() => useProjectContext(), {
    wrapper: projectWrapper(queryClient),
    initialProps: {},
  });
}

type Deferred<Value> = {
  promise: Promise<Value>;
  resolve: (value: Value) => void;
};

function deferred<Value>(): Deferred<Value> {
  let resolve!: (value: Value) => void;
  const promise = new Promise<Value>((resolvePromise) => {
    resolve = resolvePromise;
  });
  return { promise, resolve };
}

function ScopeResourceProbe({
  fetches,
  started,
}: {
  fetches: Map<string, Deferred<string[]>>;
  started: string[];
}) {
  const { scope, scopeKey } = useProjectContext();
  const query = useQuery<string[]>({
    queryKey: managementQueryKey(scope, 'teams'),
    queryFn: () => {
      started.push(scopeKey ?? '');
      return fetches.get(scopeKey ?? '')?.promise ?? Promise.resolve([]);
    },
    enabled: scope !== null,
  });
  return <p>{query.data === undefined ? 'teams in attesa' : `teams:${query.data.join(',')}`}</p>;
}

beforeEach(() => {
  vi.clearAllMocks();
  navigation.pathname = '/dashboard';
  navigation.searchParams = new URLSearchParams('');
  setTenancyMock();
});

describe('scope helpers', () => {
  it('resolves the requested company and falls back to the first one only without a request', () => {
    expect(resolveCompanyId({ companies: [], requestedId: 'cmp_1' })).toBeNull();
    expect(
      resolveCompanyId({ companies: [testCompany, secondaryCompany], requestedId: 'cmp_1' }),
    ).toBeNull();
    expect(
      resolveCompanyId({
        companies: [testCompany, secondaryCompany],
        requestedId: secondaryCompany.id,
      }),
    ).toBe(secondaryCompany.id);
    expect(
      resolveCompanyId({ companies: [testCompany, secondaryCompany], requestedId: null }),
    ).toBe(testCompany.id);
    expect(resolveCompanyId({ companies: [testCompany, secondaryCompany], requestedId: '' })).toBe(
      testCompany.id,
    );
  });

  it('resolves the requested project and falls back to the first one only without a request', () => {
    expect(resolveProjectId({ projects: [], requestedId: 'prj_1' })).toBeNull();
    expect(
      resolveProjectId({ projects: [testProject, secondaryProject], requestedId: 'prj_1' }),
    ).toBeNull();
    expect(
      resolveProjectId({
        projects: [testProject, secondaryProject],
        requestedId: secondaryProject.id,
      }),
    ).toBe(secondaryProject.id);
    expect(resolveProjectId({ projects: [testProject, secondaryProject], requestedId: null })).toBe(
      testProject.id,
    );
    expect(resolveProjectId({ projects: [testProject, secondaryProject], requestedId: '' })).toBe(
      testProject.id,
    );
  });

  it('builds scoped links with allowlisted query params only', () => {
    const searchParams = new URLSearchParams('company=cmp_1&project=prj_1&draft=hello');

    expect(buildScopedHref({ path: '/team', searchParams })).toBe(
      '/team?company=cmp_1&project=prj_1',
    );
    expect(
      buildScopedHref({
        path: '/workspace',
        searchParams,
        companyId: 'cmp_2',
        projectId: 'prj_2',
        extraParams: { file: 'wfl_1' },
      }),
    ).toBe('/workspace?company=cmp_2&project=prj_2&file=wfl_1');
    expect(
      buildScopedHref({ path: '/login', searchParams, companyId: null, projectId: null }),
    ).toBe('/login');
    expect(
      buildScopedHref({ path: '/team', searchParams, companyId: 'cmp_2', projectId: null }),
    ).toBe('/team?company=cmp_2');
  });

  it('builds scoped links without a query when no scope is known', () => {
    expect(buildScopedHref({ path: '/dashboard', searchParams: new URLSearchParams('') })).toBe(
      '/dashboard',
    );
    expect(
      buildScopedHref({
        path: '/dashboard',
        searchParams: new URLSearchParams(''),
        companyId: null,
        projectId: null,
      }),
    ).toBe('/dashboard');
  });

  it('exposes a comparable scope key', () => {
    expect(scopeKeyFor(null)).toBeNull();
    expect(scopeKeyFor({ companyId: 'cmp_1', projectId: 'prj_1' })).toBe('cmp_1:prj_1');
  });
});

describe('useDraftGuard', () => {
  it('lets clean forms leave without asking', () => {
    const confirmSpy = vi.spyOn(window, 'confirm').mockReturnValue(false);
    const { result } = renderHook(() => useDraftGuard({ dirty: false, message: 'Perdere?' }));

    expect(result.current.confirmLeave()).toBe(true);
    expect(confirmSpy).not.toHaveBeenCalled();
    confirmSpy.mockRestore();
  });

  it('asks before discarding a dirty draft', () => {
    const confirmSpy = vi.spyOn(window, 'confirm').mockReturnValue(false);
    const { result } = renderHook(() => useDraftGuard({ dirty: true, message: 'Perdere?' }));

    expect(result.current.confirmLeave()).toBe(false);
    expect(confirmSpy).toHaveBeenCalledWith('Perdere?');
    confirmSpy.mockRestore();
  });

  it('guards the browser unload only while the draft is dirty', () => {
    const { rerender } = renderHook(
      ({ dirty }: { dirty: boolean }) => useDraftGuard({ dirty, message: 'Perdere?' }),
      { initialProps: { dirty: true } },
    );

    const dirtyEvent = new Event('beforeunload', { cancelable: true });
    window.dispatchEvent(dirtyEvent);
    expect(dirtyEvent.defaultPrevented).toBe(true);

    rerender({ dirty: false });
    const cleanEvent = new Event('beforeunload', { cancelable: true });
    window.dispatchEvent(cleanEvent);
    expect(cleanEvent.defaultPrevented).toBe(false);
  });

  it('blocks leaving without asking while a mutation is pending', () => {
    const confirmSpy = vi.spyOn(window, 'confirm').mockReturnValue(true);
    const { result } = renderHook(() =>
      useDraftGuard({ dirty: true, message: 'Perdere?', pending: true }),
    );

    expect(result.current.confirmLeave()).toBe(false);
    expect(confirmSpy).not.toHaveBeenCalled();
    expect(confirmNavigationLeave()).toBe(false);
    confirmSpy.mockRestore();
  });

  it('registers the draft with the shared navigation guards and releases it on unmount', () => {
    const confirmSpy = vi.spyOn(window, 'confirm').mockReturnValue(false);
    const { unmount } = renderHook(() => useDraftGuard({ dirty: true, message: 'Perdere?' }));

    expect(confirmNavigationLeave()).toBe(false);
    expect(confirmSpy).toHaveBeenCalledWith('Perdere?');

    unmount();
    expect(confirmNavigationLeave()).toBe(true);
    confirmSpy.mockRestore();
  });

  it('keeps confirmLeave stable across renders with the same options', () => {
    const { result, rerender } = renderHook(
      (options: { dirty: boolean; message: string }) => useDraftGuard(options),
      { initialProps: { dirty: true, message: 'Perdere?' } },
    );
    const first = result.current.confirmLeave;

    rerender({ dirty: true, message: 'Perdere?' });

    expect(result.current.confirmLeave).toBe(first);
  });
});

describe('useProjectContext', () => {
  it('requires the project provider', () => {
    expect(() =>
      renderHook(() => useProjectContext(), {
        wrapper: createProvidersWrapper(createTestQueryClient()),
      }),
    ).toThrow('useProjectContext must be used inside ProjectProvider');
  });

  it('confirms the scope of the first company and project', async () => {
    setTenancyMock({ companies: [[testCompany]], projects: [[testProject]] });
    const queryClient = createTestQueryClient();

    const { result } = renderHook(() => useProjectContext(), {
      wrapper: projectWrapper(queryClient),
    });

    await waitFor(() => expect(result.current.status).toBe('ready'));
    expect(result.current.scope).toEqual({ companyId: testCompany.id, projectId: testProject.id });
    expect(result.current.scopeKey).toBe(`${testCompany.id}:${testProject.id}`);
    expect(result.current.company).toEqual(testCompany);
    expect(result.current.project).toEqual(testProject);
    expect(result.current.emailVerified).toBe(true);
    await waitFor(() =>
      expect(navigation.replace).toHaveBeenCalledWith(
        `/dashboard?company=${testCompany.id}&project=${testProject.id}`,
      ),
    );
  });

  it('keeps the selection carried by the url', async () => {
    navigation.searchParams = new URLSearchParams(
      `company=${secondaryCompany.id}&project=${secondaryProject.id}`,
    );
    setTenancyMock({
      companies: [[testCompany, secondaryCompany]],
      projects: [[secondaryProject]],
    });

    const { result } = renderProjectContext();

    await waitFor(() => expect(result.current.status).toBe('ready'));
    expect(result.current.companyId).toBe(secondaryCompany.id);
    expect(result.current.projectId).toBe(secondaryProject.id);
    expect(navigation.replace).not.toHaveBeenCalled();
  });

  it('reports the empty companies state without inventing a scope', async () => {
    const { result } = renderProjectContext();

    await waitFor(() => expect(result.current.status).toBe('empty-companies'));
    expect(result.current.scope).toBeNull();
    expect(result.current.pending).toBe(false);
    expect(result.current.companies).toEqual([]);
  });

  it('reports the no projects state for a company without assignments', async () => {
    setTenancyMock({ companies: [[testCompany]], projects: [[]] });

    const { result } = renderProjectContext();

    await waitFor(() => expect(result.current.status).toBe('no-projects'));
    expect(result.current.companyId).toBe(testCompany.id);
    expect(result.current.projectId).toBeNull();
  });

  it('reports typed read errors and retries on reload', async () => {
    setTenancyMock({
      companies: { status: 503, data: { error: { type: 'server_error' } } },
    });

    const { result } = renderProjectContext();

    await waitFor(() => expect(result.current.status).toBe('error'));
    expect(result.current.error?.kind).toBe('unavailable');

    act(() => {
      result.current.reload();
    });
    await waitFor(() => expect(result.current.status).toBe('error'));
    expect(result.current.error?.kind).toBe('unavailable');
  });

  it('navigates to a new project keeping the allowlisted scope only', async () => {
    navigation.searchParams = new URLSearchParams(`company=${testCompany.id}&draft=hello`);
    setTenancyMock({ companies: [[testCompany]], projects: [[testProject]] });

    const { result } = renderProjectContext();
    await waitFor(() => expect(result.current.status).toBe('ready'));

    act(() => {
      result.current.selectProject(secondaryProject.id);
    });

    expect(navigation.replace).toHaveBeenCalledWith(
      `/dashboard?company=${testCompany.id}&project=${secondaryProject.id}`,
    );
  });

  it('drops the stale project when the company changes from project settings', async () => {
    navigation.pathname = '/settings/project';
    navigation.searchParams = new URLSearchParams(`project=${testProject.id}`);
    setTenancyMock({ companies: [[testCompany]], projects: [[testProject]] });

    const { result } = renderProjectContext();
    await waitFor(() => expect(result.current.status).toBe('ready'));
    navigation.replace.mockClear();

    act(() => {
      result.current.selectCompany(secondaryCompany.id);
    });

    expect(navigation.replace).toHaveBeenCalledWith(
      `/settings/project?company=${secondaryCompany.id}`,
    );
  });

  it('keeps an unknown company in the url without issuing other project queries', async () => {
    navigation.searchParams = new URLSearchParams('company=cmp_scomparsa');
    const tenancyMock = setTenancyMock({ companies: [[testCompany]], projects: [[testProject]] });

    const { result } = renderProjectContext();

    await waitFor(() => expect(result.current.status).toBe('company-not-found'));
    expect(result.current.companyId).toBeNull();
    expect(result.current.projectId).toBeNull();
    expect(result.current.scope).toBeNull();
    expect(navigation.replace).not.toHaveBeenCalled();
    expect(tenancyMock.requests.filter((request) => request.url.includes('/projects'))).toEqual([]);
  });

  it('keeps an unknown project in the url without issuing other project queries', async () => {
    navigation.searchParams = new URLSearchParams(
      `company=${testCompany.id}&project=prj_scomparsa`,
    );
    const tenancyMock = setTenancyMock({ companies: [[testCompany]], projects: [[testProject]] });

    const { result } = renderProjectContext();

    await waitFor(() => expect(result.current.status).toBe('project-not-found'));
    expect(result.current.projectId).toBeNull();
    expect(result.current.scope).toBeNull();
    expect(navigation.replace).not.toHaveBeenCalled();
    expect(tenancyMock.requests.map((request) => request.url)).toEqual([
      '/companies',
      `/companies/${testCompany.id}/projects`,
    ]);
  });

  it('asks the draft guard before switching company or project', async () => {
    const confirmSpy = vi.spyOn(window, 'confirm').mockReturnValue(false);
    navigation.searchParams = new URLSearchParams(
      `company=${testCompany.id}&project=${testProject.id}`,
    );
    setTenancyMock({ companies: [[testCompany, secondaryCompany]], projects: [[testProject]] });

    const { result } = renderHook(
      () => ({
        context: useProjectContext(),
        draftGuard: useDraftGuard({ dirty: true, message: 'Perdere?' }),
      }),
      { wrapper: projectWrapper(createTestQueryClient()) },
    );
    await waitFor(() => expect(result.current.context.status).toBe('ready'));

    act(() => {
      result.current.context.selectCompany(secondaryCompany.id);
    });
    expect(confirmSpy).toHaveBeenCalledWith('Perdere?');
    expect(navigation.replace).not.toHaveBeenCalled();

    confirmSpy.mockReturnValue(true);
    act(() => {
      result.current.context.selectProject(secondaryProject.id);
    });
    expect(navigation.replace).toHaveBeenCalledWith(
      `/dashboard?company=${testCompany.id}&project=${secondaryProject.id}`,
    );
    confirmSpy.mockRestore();
  });

  it('blocks company or project switches while a mutation is pending without asking', async () => {
    const confirmSpy = vi.spyOn(window, 'confirm').mockReturnValue(true);
    navigation.searchParams = new URLSearchParams(
      `company=${testCompany.id}&project=${testProject.id}`,
    );
    setTenancyMock({ companies: [[testCompany, secondaryCompany]], projects: [[testProject]] });

    const { result } = renderHook(
      () => ({
        context: useProjectContext(),
        draftGuard: useDraftGuard({ dirty: false, message: 'Perdere?', pending: true }),
      }),
      { wrapper: projectWrapper(createTestQueryClient()) },
    );
    await waitFor(() => expect(result.current.context.status).toBe('ready'));

    act(() => {
      result.current.context.selectCompany(secondaryCompany.id);
    });
    act(() => {
      result.current.context.selectProject(secondaryProject.id);
    });
    expect(confirmSpy).not.toHaveBeenCalled();
    expect(navigation.replace).not.toHaveBeenCalled();
    confirmSpy.mockRestore();
  });

  it('builds project and company links with only their required scope', async () => {
    navigation.searchParams = new URLSearchParams(
      `company=${testCompany.id}&project=${testProject.id}&draft=hello`,
    );
    setTenancyMock({ companies: [[testCompany]], projects: [[testProject]] });

    const { result } = renderProjectContext();
    await waitFor(() => expect(result.current.status).toBe('ready'));

    expect(result.current.hrefFor('/workspace')).toBe(
      `/workspace?company=${testCompany.id}&project=${testProject.id}`,
    );
    expect(result.current.hrefFor('/workspace', { file: 'wfl_1' })).toBe(
      `/workspace?company=${testCompany.id}&project=${testProject.id}&file=wfl_1`,
    );
    expect(result.current.companyHrefFor('/settings/company/billing')).toBe(
      `/settings/company/billing?company=${testCompany.id}`,
    );
    expect(result.current.projectHrefFor('/settings/project')).toBe(
      `/settings/project?company=${testCompany.id}&project=${testProject.id}`,
    );
  });

  it('clears the previous scope cache when the context changes', async () => {
    navigation.searchParams = new URLSearchParams(`company=${testCompany.id}`);
    setTenancyMock({
      companies: [[testCompany, secondaryCompany]],
      projectsByCompany: {
        [testCompany.id]: [[testProject]],
        [secondaryCompany.id]: [[secondaryProject]],
      },
    });
    const queryClient = createTestQueryClient();
    const previousScopeKey = managementQueryKey(
      { companyId: testCompany.id, projectId: testProject.id },
      'teams',
    );
    const nextScopeKey = managementQueryKey(
      { companyId: secondaryCompany.id, projectId: secondaryProject.id },
      'teams',
    );
    queryClient.setQueryData(previousScopeKey, [{ id: 'team_1' }]);
    queryClient.setQueryData(nextScopeKey, [{ id: 'team_2' }]);

    const { result, rerender } = renderHook(() => useProjectContext(), {
      wrapper: projectWrapper(queryClient),
      initialProps: {},
    });

    await waitFor(() => expect(result.current.status).toBe('ready'));
    expect(result.current.projectId).toBe(testProject.id);
    expect(queryClient.getQueryData(previousScopeKey)).toEqual([{ id: 'team_1' }]);

    navigation.searchParams = new URLSearchParams(`company=${secondaryCompany.id}`);
    rerender();

    await waitFor(() => expect(result.current.projectId).toBe(secondaryProject.id));
    await waitFor(() => expect(queryClient.getQueryData(previousScopeKey)).toBeUndefined());
    expect(queryClient.getQueryData(nextScopeKey)).toEqual([{ id: 'team_2' }]);
    expect(queryClient.getQueryData(managementQueryKey(null, 'companies'))).toBeDefined();
  });

  it('keeps the new scope fetches alive while the previous scope cache is cleared', async () => {
    const scopeAKey = `${testCompany.id}:${testProject.id}`;
    const scopeBKey = `${secondaryCompany.id}:${secondaryProject.id}`;
    const fetches = new Map<string, Deferred<string[]>>([
      [scopeAKey, deferred<string[]>()],
      [scopeBKey, deferred<string[]>()],
    ]);
    const started: string[] = [];
    navigation.searchParams = new URLSearchParams(
      `company=${testCompany.id}&project=${testProject.id}`,
    );
    setTenancyMock({
      companies: [[testCompany, secondaryCompany]],
      projectsByCompany: {
        [testCompany.id]: [[testProject]],
        [secondaryCompany.id]: [[secondaryProject]],
      },
    });
    const queryClient = createTestQueryClient();
    const Providers = createProvidersWrapper(queryClient);
    const tree = () => (
      <Providers>
        <ProjectProvider user={testUser}>
          <ScopeResourceProbe fetches={fetches} started={started} />
        </ProjectProvider>
      </Providers>
    );
    const view = render(tree());

    await waitFor(() => expect(started).toContain(scopeAKey));

    navigation.searchParams = new URLSearchParams(
      `company=${secondaryCompany.id}&project=${secondaryProject.id}`,
    );
    view.rerender(tree());

    await waitFor(() => expect(started).toContain(scopeBKey));
    fetches.get(scopeBKey)?.resolve(['team_b']);
    expect(await screen.findByText('teams:team_b')).toBeInTheDocument();

    fetches.get(scopeAKey)?.resolve(['team_a']);
    await waitFor(() =>
      expect(
        queryClient.getQueryData(
          managementQueryKey({ companyId: testCompany.id, projectId: testProject.id }, 'teams'),
        ),
      ).toBeUndefined(),
    );
    expect(screen.queryByText('teams:team_a')).not.toBeInTheDocument();
    expect(screen.getByText('teams:team_b')).toBeInTheDocument();
  });

  it('clears only the requested scope cache on demand', async () => {
    const queryClient = createTestQueryClient();
    const scopeAKey = managementQueryKey(
      { companyId: testCompany.id, projectId: testProject.id },
      'teams',
    );
    const scopeBKey = managementQueryKey(
      { companyId: secondaryCompany.id, projectId: secondaryProject.id },
      'teams',
    );
    queryClient.setQueryData(scopeAKey, [{ id: 'team_1' }]);
    queryClient.setQueryData(scopeBKey, [{ id: 'team_2' }]);

    await clearManagementCache(queryClient, {
      scope: { companyId: testCompany.id, projectId: testProject.id },
    });

    expect(queryClient.getQueryData(scopeAKey)).toBeUndefined();
    expect(queryClient.getQueryData(scopeBKey)).toEqual([{ id: 'team_2' }]);
  });

  it('clears the whole management cache on demand', async () => {
    const queryClient = createTestQueryClient();
    const resourceKey = managementQueryKey(
      { companyId: testCompany.id, projectId: testProject.id },
      'teams',
    );
    queryClient.setQueryData(resourceKey, [{ id: 'team_1' }]);

    await clearManagementCache(queryClient);

    expect(queryClient.getQueryData(resourceKey)).toBeUndefined();
  });
});

describe('project creation context', () => {
  function renderContextFor(user: AuthUser, queryClient = createTestQueryClient()) {
    const Providers = createProvidersWrapper(queryClient);
    return renderHook(() => useProjectContext(), {
      wrapper: function Wrapper({ children }: { children: ReactNode }) {
        return (
          <Providers>
            <ProjectProvider user={user}>{children}</ProjectProvider>
          </Providers>
        );
      },
    });
  }

  it('offers creation to company admins with a scoped link', async () => {
    setTenancyMock({ companies: [[testCompany]], projects: [[testProject]] });

    const { result } = renderContextFor(testUser);

    await waitFor(() => expect(result.current.status).toBe('ready'));
    expect(result.current.canCreateProject).toBe(true);
    expect(result.current.createProjectHref).toBe(`/projects/new?company=${testCompany.id}`);
  });

  it('never offers creation to ordinary members of the selected company', async () => {
    navigation.searchParams = new URLSearchParams(`company=${secondaryCompany.id}`);
    setTenancyMock({
      companies: [[testCompany, secondaryCompany]],
      projects: [[secondaryProject]],
    });

    const { result } = renderContextFor(testUser);

    await waitFor(() => expect(result.current.status).toBe('ready'));
    expect(result.current.canCreateProject).toBe(false);
    expect(result.current.createProjectHref).toBe(`/projects/new?company=${secondaryCompany.id}`);
  });

  it('offers creation to global super admins without a company role', async () => {
    setTenancyMock({ companies: [[{ ...testCompany, role: null }]], projects: [[testProject]] });

    const { result } = renderContextFor({ ...testUser, is_super_admin: true });

    await waitFor(() => expect(result.current.status).toBe('ready'));
    expect(result.current.canCreateProject).toBe(true);
    expect(result.current.createProjectHref).toBe(`/projects/new?company=${testCompany.id}`);
  });

  it('never offers creation for a missing role without the super admin flag', async () => {
    setTenancyMock({ companies: [[{ ...testCompany, role: null }]], projects: [[testProject]] });

    const { result } = renderContextFor(testUser);

    await waitFor(() => expect(result.current.status).toBe('ready'));
    expect(result.current.canCreateProject).toBe(false);
    expect(result.current.createProjectHref).toBe(`/projects/new?company=${testCompany.id}`);
  });

  it('offers no creation link without a company or a verified email', async () => {
    const { result } = renderContextFor(testUser);

    await waitFor(() => expect(result.current.status).toBe('empty-companies'));
    expect(result.current.canCreateProject).toBe(false);
    expect(result.current.createProjectHref).toBeNull();

    const unverified = renderContextFor(unverifiedUser);

    expect(unverified.result.current.canCreateProject).toBe(false);
    expect(unverified.result.current.createProjectHref).toBeNull();
  });

  it('builds the creation link without the project scope of the current page', async () => {
    navigation.searchParams = new URLSearchParams(
      `company=${testCompany.id}&project=${testProject.id}`,
    );
    setTenancyMock({ companies: [[testCompany]], projects: [[testProject]] });

    const { result } = renderContextFor(testUser);

    await waitFor(() => expect(result.current.status).toBe('ready'));
    expect(result.current.createProjectHref).toBe(`/projects/new?company=${testCompany.id}`);
  });

  it('keeps the project scope empty on pages that are not project scoped', async () => {
    const Providers = createProvidersWrapper(createTestQueryClient());
    setTenancyMock({ companies: [[testCompany]], projects: [[testProject]] });

    const { result } = renderHook(() => useProjectContext(), {
      wrapper: function Wrapper({ children }: { children: ReactNode }) {
        return (
          <Providers>
            <ProjectProvider user={testUser} projectScoped={false}>
              {children}
            </ProjectProvider>
          </Providers>
        );
      },
      initialProps: {},
    });

    await waitFor(() => expect(result.current.status).toBe('no-projects'));
    expect(result.current.companyId).toBe(testCompany.id);
    expect(result.current.projectId).toBeNull();
    expect(result.current.scope).toBeNull();
    expect(result.current.canCreateProject).toBe(true);
    expect(result.current.companyHrefFor('/settings/company/billing')).toBe(
      `/settings/company/billing?company=${testCompany.id}`,
    );
    expect(result.current.projectHrefFor('/settings/project')).toBe(
      `/settings/project?company=${testCompany.id}&project=${testProject.id}`,
    );
    expect(navigation.replace).not.toHaveBeenCalled();
  });

  it('does not block non project scoped pages on an unrelated projects request failure', async () => {
    const Providers = createProvidersWrapper(createTestQueryClient());
    setTenancyMock({
      companies: [[testCompany]],
      projects: { status: 503, data: { error: { type: 'server_error' } } },
    });

    const { result } = renderHook(() => useProjectContext(), {
      wrapper: function Wrapper({ children }: { children: ReactNode }) {
        return (
          <Providers>
            <ProjectProvider user={testUser} projectScoped={false}>
              {children}
            </ProjectProvider>
          </Providers>
        );
      },
      initialProps: {},
    });

    await waitFor(() => expect(result.current.companyId).toBe(testCompany.id));
    await new Promise((resolve) => setTimeout(resolve, 80));
    expect(result.current.status).toBe('no-projects');
    expect(result.current.error).toBeNull();
    expect(result.current.projectHrefFor('/settings/project')).toBe(
      `/settings/project?company=${testCompany.id}`,
    );
  });

  it('does not wait for unrelated projects on non project scoped pages', async () => {
    const Providers = createProvidersWrapper(createTestQueryClient());
    setTenancyMock({
      companies: [[testCompany]],
      projects: [[testProject]],
      projectsDelayMs: 2000,
    });

    const { result } = renderHook(() => useProjectContext(), {
      wrapper: function Wrapper({ children }: { children: ReactNode }) {
        return (
          <Providers>
            <ProjectProvider user={testUser} projectScoped={false}>
              {children}
            </ProjectProvider>
          </Providers>
        );
      },
      initialProps: {},
    });

    await waitFor(() => expect(result.current.status).toBe('no-projects'), { timeout: 800 });
    expect(result.current.companyId).toBe(testCompany.id);
  });

  it('still reports projects failures on project scoped pages', async () => {
    setTenancyMock({
      companies: [[testCompany]],
      projects: { status: 503, data: { error: { type: 'server_error' } } },
    });

    const { result } = renderProjectContext();

    await waitFor(() => expect(result.current.status).toBe('error'));
    expect(result.current.error?.kind).toBe('unavailable');
  });
});
