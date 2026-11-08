import { act, fireEvent, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useLayoutEffect } from 'react';
import { createRoot } from 'react-dom/client';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import tenancyMessages from '../messages/it/tenancy.json';
import commonMessages from '../messages/it/common.json';
import { ProjectCreateView } from '@/components/projects/project-create-view';
import { apiClient } from '@/lib/api/client';
import { ApiError } from '@/lib/api/errors';
import { useSession } from '@/lib/auth/hooks';
import type { AuthUser } from '@/lib/auth/schemas';
import { projectListQueryKey } from '@/lib/tenancy/query-keys';
import { ProjectProvider } from '@/lib/tenancy/project-context';
import type { Project } from '@/lib/tenancy/schemas';
import { createCompanyProject } from '@/lib/tenancy/service';
import {
  createProvidersWrapper,
  createTestQueryClient,
  renderWithProviders,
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
  push: vi.fn(),
  pathname: '/projects/new',
  searchParams: new URLSearchParams(''),
}));

vi.mock('next/navigation', () => ({
  useRouter: () => ({
    replace: navigation.replace,
    push: navigation.push,
    prefetch: vi.fn(),
    back: vi.fn(),
  }),
  usePathname: () => navigation.pathname,
  useSearchParams: () => navigation.searchParams,
}));

vi.mock('@/lib/tenancy/service', async () => {
  const actual =
    await vi.importActual<typeof import('@/lib/tenancy/service')>('@/lib/tenancy/service');
  return {
    ...actual,
    createCompanyProject: vi.fn(),
  };
});

const mockedCreate = vi.mocked(createCompanyProject);

vi.mock('@/lib/auth/hooks', async () => {
  const actual = await vi.importActual<typeof import('@/lib/auth/hooks')>('@/lib/auth/hooks');
  return {
    ...actual,
    useSession: vi.fn(),
  };
});

const mockedUseSession = vi.mocked(useSession);

function sessionFor(user: typeof testUser | typeof unverifiedUser) {
  return {
    data: user,
    error: null,
    isFetchedAfterMount: true,
  } as unknown as ReturnType<typeof useSession>;
}

const createdProject: Project = {
  id: 'prj_01j5newproject0000000000a',
  company_id: testCompany.id,
  name: 'Progetto Operativo',
  description: null,
  created_at: '2026-10-23T08:00:00.000000Z',
  updated_at: '2026-10-23T08:00:00.000000Z',
};

function deferred<Value>(): { promise: Promise<Value>; resolve: (value: Value) => void } {
  let resolve!: (value: Value) => void;
  const promise = new Promise<Value>((resolvePromise) => {
    resolve = resolvePromise;
  });
  return { promise, resolve };
}

type ReactActGlobal = typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean };

function readReactActEnvironment(): boolean | undefined {
  return (globalThis as ReactActGlobal).IS_REACT_ACT_ENVIRONMENT;
}

function writeReactActEnvironment(value: boolean | undefined) {
  (globalThis as ReactActGlobal).IS_REACT_ACT_ENVIRONMENT = value;
}

async function awaitMacrotasks(count = 2) {
  for (let task = 0; task < count; task += 1) {
    await new Promise((resolveTimer) => {
      setTimeout(resolveTimer, 0);
    });
  }
}

function CompletionDriver({
  generation,
  target,
  onTransition,
}: {
  generation: number;
  target: number;
  onTransition: () => void;
}) {
  useLayoutEffect(() => {
    if (generation === target) {
      onTransition();
    }
  }, [generation, target, onTransition]);
  return null;
}

function renderCreateView(user = testUser) {
  mockedUseSession.mockReturnValue(sessionFor(user));
  return renderWithProviders(
    <ProjectProvider user={user}>
      <ProjectCreateView />
    </ProjectProvider>,
  );
}

beforeEach(() => {
  vi.clearAllMocks();
  navigation.pathname = '/projects/new';
  navigation.searchParams = new URLSearchParams(
    `company=${testCompany.id}&project=${testProject.id}`,
  );
  setTenancyMock({ companies: [[testCompany]], projects: [[testProject]] });
});

describe('ProjectCreateView', () => {
  it('renders the accessible form with the destination company', async () => {
    renderCreateView();

    expect(
      await screen.findByRole('heading', { name: tenancyMessages.createProject.title }),
    ).toBeInTheDocument();
    expect(screen.getByLabelText(tenancyMessages.createProject.name)).toBeEnabled();
    expect(screen.getByLabelText(tenancyMessages.createProject.description)).toBeEnabled();
    expect(screen.getByText(tenancyMessages.createProject.company)).toBeInTheDocument();
    expect(screen.getAllByText(testCompany.name).length).toBeGreaterThan(0);
    expect(
      screen.getByRole('button', { name: tenancyMessages.createProject.submit }),
    ).toBeEnabled();
    expect(screen.getByRole('link', { name: tenancyMessages.createProject.back })).toHaveAttribute(
      'href',
      `/dashboard?company=${testCompany.id}&project=${testProject.id}`,
    );
  });

  it('blocks the form for ordinary members', async () => {
    setTenancyMock({ companies: [[{ ...testCompany, role: 'user' }]], projects: [[testProject]] });

    renderCreateView();

    expect(
      await screen.findByText(tenancyMessages.createProject.unauthorizedTitle),
    ).toBeInTheDocument();
    expect(screen.queryByLabelText(tenancyMessages.createProject.name)).not.toBeInTheDocument();
    expect(mockedCreate).not.toHaveBeenCalled();
  });

  it('blocks the form for unverified accounts', async () => {
    renderCreateView(unverifiedUser);

    expect(
      await screen.findByText(tenancyMessages.createProject.unauthorizedTitle),
    ).toBeInTheDocument();
    expect(screen.queryByLabelText(tenancyMessages.createProject.name)).not.toBeInTheDocument();
  });

  it('reports missing client validation without posting', async () => {
    const user = userEvent.setup();
    renderCreateView();
    await screen.findByRole('heading', { name: tenancyMessages.createProject.title });

    await user.type(
      screen.getByLabelText(tenancyMessages.createProject.description),
      'Bozza di descrizione',
    );
    await user.click(screen.getByRole('button', { name: tenancyMessages.createProject.submit }));

    expect(
      await screen.findByText(tenancyMessages.createProject.errors.nameRequired),
    ).toBeInTheDocument();
    expect(screen.getByText(tenancyMessages.createProject.errors.summary)).toBeInTheDocument();
    expect(mockedCreate).not.toHaveBeenCalled();
    expect(screen.getByLabelText(tenancyMessages.createProject.description)).toHaveValue(
      'Bozza di descrizione',
    );
  });

  it('keeps the input and shows server field errors on a rejected create', async () => {
    const user = userEvent.setup();
    mockedCreate.mockRejectedValueOnce(
      new ApiError('validation', 422, { name: ['Il nome è già stato usato.'] }),
    );
    renderCreateView();
    await screen.findByRole('heading', { name: tenancyMessages.createProject.title });

    await user.type(screen.getByLabelText(tenancyMessages.createProject.name), 'Progetto Demo');
    await user.type(
      screen.getByLabelText(tenancyMessages.createProject.description),
      'Note operative',
    );
    await user.click(screen.getByRole('button', { name: tenancyMessages.createProject.submit }));

    expect(await screen.findByText('Il nome è già stato usato.')).toBeInTheDocument();
    expect(screen.getByLabelText(tenancyMessages.createProject.name)).toHaveValue('Progetto Demo');
    expect(screen.getByLabelText(tenancyMessages.createProject.description)).toHaveValue(
      'Note operative',
    );
    expect(
      screen.getByRole('button', { name: tenancyMessages.createProject.submit }),
    ).toBeEnabled();
    expect(mockedCreate).toHaveBeenCalledTimes(1);

    mockedCreate.mockResolvedValueOnce(createdProject);
    await user.click(screen.getByRole('button', { name: commonMessages.actions.retry }));

    await waitFor(() =>
      expect(navigation.replace).toHaveBeenCalledWith(
        `/dashboard?company=${testCompany.id}&project=${createdProject.id}`,
      ),
    );
    expect(mockedCreate).toHaveBeenCalledTimes(2);
  });

  it('reports the server length limits and keeps the draft', async () => {
    const user = userEvent.setup();
    renderCreateView();
    await screen.findByRole('heading', { name: tenancyMessages.createProject.title });

    fireEvent.change(screen.getByLabelText(tenancyMessages.createProject.name), {
      target: { value: 'n'.repeat(256) },
    });
    fireEvent.change(screen.getByLabelText(tenancyMessages.createProject.description), {
      target: { value: 'd'.repeat(5001) },
    });
    await user.click(screen.getByRole('button', { name: tenancyMessages.createProject.submit }));

    expect(
      await screen.findByText(tenancyMessages.createProject.errors.nameTooLong),
    ).toBeInTheDocument();
    expect(
      screen.getByText(tenancyMessages.createProject.errors.descriptionTooLong),
    ).toBeInTheDocument();
    expect(mockedCreate).not.toHaveBeenCalled();
    expect(screen.getByLabelText(tenancyMessages.createProject.name)).toHaveValue('n'.repeat(256));
  });

  it('submits once despite repeated clicks', async () => {
    const user = userEvent.setup();
    const pending = deferred<Project>();
    mockedCreate.mockReturnValueOnce(pending.promise);
    renderCreateView();
    await screen.findByRole('heading', { name: tenancyMessages.createProject.title });

    await user.type(screen.getByLabelText(tenancyMessages.createProject.name), 'Progetto Demo');
    await user.click(screen.getByRole('button', { name: tenancyMessages.createProject.submit }));
    await user.click(screen.getByRole('button', { name: tenancyMessages.createProject.pending }));

    expect(mockedCreate).toHaveBeenCalledTimes(1);

    await act(async () => {
      pending.resolve(createdProject);
    });
    await waitFor(() =>
      expect(navigation.replace).toHaveBeenCalledWith(
        `/dashboard?company=${testCompany.id}&project=${createdProject.id}`,
      ),
    );
  });

  it('activates the created project and updates the company list', async () => {
    const user = userEvent.setup();
    const queryClient = createTestQueryClient();
    queryClient.setQueryData(projectListQueryKey(testCompany.id), [testProject]);
    mockedCreate.mockResolvedValueOnce(createdProject);

    const view = renderWithProviders(
      <ProjectProvider user={testUser}>
        <ProjectCreateView />
      </ProjectProvider>,
      { queryClient },
    );
    await screen.findByRole('heading', { name: tenancyMessages.createProject.title });

    apiClient.defaults.adapter = () => new Promise(() => {});

    await user.type(screen.getByLabelText(tenancyMessages.createProject.name), 'Progetto Demo');
    await user.click(screen.getByRole('button', { name: tenancyMessages.createProject.submit }));

    await waitFor(() =>
      expect(navigation.replace).toHaveBeenCalledWith(
        `/dashboard?company=${testCompany.id}&project=${createdProject.id}`,
      ),
    );
    const cached = queryClient.getQueryData<Project[]>(projectListQueryKey(testCompany.id));
    expect(cached?.map((project) => project.id)).toEqual([testProject.id, createdProject.id]);
    view.unmount();
  });

  it('ignores a created project that reports another company', async () => {
    const user = userEvent.setup();
    const queryClient = createTestQueryClient();
    queryClient.setQueryData(projectListQueryKey(testCompany.id), [testProject]);
    mockedCreate.mockResolvedValueOnce({ ...createdProject, company_id: 'cmp_altrove' });

    renderWithProviders(
      <ProjectProvider user={testUser}>
        <ProjectCreateView />
      </ProjectProvider>,
      { queryClient },
    );
    await screen.findByRole('heading', { name: tenancyMessages.createProject.title });

    await user.type(screen.getByLabelText(tenancyMessages.createProject.name), 'Progetto Demo');
    await user.click(screen.getByRole('button', { name: tenancyMessages.createProject.submit }));

    await waitFor(() => expect(mockedCreate).toHaveBeenCalled());
    await act(async () => {});
    expect(navigation.replace).not.toHaveBeenCalled();
    const cached = queryClient.getQueryData<Project[]>(projectListQueryKey(testCompany.id));
    expect(cached?.some((project) => project.id === createdProject.id)).toBe(false);
  });

  it('skips the activation when the view is gone before the response', async () => {
    const user = userEvent.setup();
    const queryClient = createTestQueryClient();
    queryClient.setQueryData(projectListQueryKey(testCompany.id), [testProject]);
    const pending = deferred<Project>();
    mockedCreate.mockReturnValueOnce(pending.promise);
    mockedUseSession.mockReturnValue(sessionFor(testUser));
    const view = renderWithProviders(
      <ProjectProvider user={testUser}>
        <ProjectCreateView />
      </ProjectProvider>,
      { queryClient },
    );
    await screen.findByRole('heading', { name: tenancyMessages.createProject.title });

    apiClient.defaults.adapter = () => new Promise(() => {});
    await user.type(screen.getByLabelText(tenancyMessages.createProject.name), 'Progetto Demo');
    await user.click(screen.getByRole('button', { name: tenancyMessages.createProject.submit }));
    view.unmount();

    await act(async () => {
      pending.resolve(createdProject);
    });
    await act(async () => {});
    expect(navigation.replace).not.toHaveBeenCalled();
    expect(queryClient.getQueryData<Project[]>(projectListQueryKey(testCompany.id))).toEqual([
      testProject,
    ]);
  });

  it('ignores a create that resolves between a user change and its passive effects', async () => {
    const switchedUser = {
      ...testUser,
      id: 'usr_01j7abcdefghjkmnpqrstvwxyz',
      name: 'Alan Turing',
      email: 'alan@example.com',
    };
    const queryClient = createTestQueryClient();
    queryClient.setQueryData(projectListQueryKey(testCompany.id), [testProject]);
    const pending = deferred<Project>();
    mockedCreate.mockReturnValueOnce(pending.promise);
    let currentUser = testUser;
    mockedUseSession.mockImplementation(() => sessionFor(currentUser));
    const Providers = createProvidersWrapper(queryClient);
    const container = document.body.appendChild(document.createElement('div'));
    const root = createRoot(container);
    let generation = 0;
    const treeFor = (user: AuthUser) => {
      generation += 1;
      return (
        <Providers>
          <CompletionDriver
            generation={generation}
            target={2}
            onTransition={() => {
              pending.resolve(createdProject);
            }}
          />
          <ProjectProvider user={user}>
            <ProjectCreateView />
          </ProjectProvider>
        </Providers>
      );
    };
    const previousActEnvironment = readReactActEnvironment();
    try {
      await act(async () => {
        root.render(treeFor(testUser));
      });
      expect(
        await screen.findByRole('heading', { name: tenancyMessages.createProject.title }),
      ).toBeInTheDocument();

      apiClient.defaults.adapter = () => new Promise(() => {});
      await act(async () => {
        fireEvent.change(screen.getByLabelText(tenancyMessages.createProject.name), {
          target: { value: 'Progetto Demo' },
        });
        fireEvent.click(screen.getByRole('button', { name: tenancyMessages.createProject.submit }));
      });
      expect(mockedCreate).toHaveBeenCalledTimes(1);

      currentUser = switchedUser;
      writeReactActEnvironment(false);
      root.render(treeFor(switchedUser));
      await awaitMacrotasks();
      writeReactActEnvironment(previousActEnvironment);

      const [mutation] = queryClient.getMutationCache().getAll();
      expect(mutation?.state.status).toBe('success');
      expect(navigation.replace).not.toHaveBeenCalled();
      expect(queryClient.getQueryData<Project[]>(projectListQueryKey(testCompany.id))).toEqual([
        testProject,
      ]);
    } finally {
      writeReactActEnvironment(previousActEnvironment);
      act(() => {
        root.unmount();
      });
      container.remove();
    }
  });

  it('ignores a deferred create after the session user changes', async () => {
    const user = userEvent.setup();
    const switchedUser = {
      ...testUser,
      id: 'usr_01j7abcdefghjkmnpqrstvwxyz',
      name: 'Alan Turing',
      email: 'alan@example.com',
    };
    const queryClient = createTestQueryClient();
    queryClient.setQueryData(projectListQueryKey(testCompany.id), [testProject]);
    const pending = deferred<Project>();
    mockedCreate.mockReturnValueOnce(pending.promise);
    let currentUser = testUser;
    mockedUseSession.mockImplementation(() => sessionFor(currentUser));
    const view = renderWithProviders(
      <ProjectProvider user={currentUser}>
        <ProjectCreateView />
      </ProjectProvider>,
      { queryClient },
    );
    await screen.findByRole('heading', { name: tenancyMessages.createProject.title });

    apiClient.defaults.adapter = () => new Promise(() => {});
    await user.type(screen.getByLabelText(tenancyMessages.createProject.name), 'Progetto Demo');
    await user.click(screen.getByRole('button', { name: tenancyMessages.createProject.submit }));
    expect(mockedCreate).toHaveBeenCalledTimes(1);

    currentUser = switchedUser;
    view.rerender(
      <ProjectProvider user={switchedUser}>
        <ProjectCreateView />
      </ProjectProvider>,
    );

    await act(async () => {
      pending.resolve(createdProject);
    });
    await act(async () => {});
    expect(navigation.replace).not.toHaveBeenCalled();
    expect(queryClient.getQueryData<Project[]>(projectListQueryKey(testCompany.id))).toEqual([
      testProject,
    ]);
    view.unmount();
  });

  it('ignores a create that resolves between a company change and its passive effects', async () => {
    const queryClient = createTestQueryClient();
    queryClient.setQueryData(projectListQueryKey(testCompany.id), [testProject]);
    queryClient.setQueryData(projectListQueryKey(secondaryCompany.id), [secondaryProject]);
    const pending = deferred<Project>();
    mockedCreate.mockReturnValueOnce(pending.promise);
    setTenancyMock({ companies: [[testCompany, secondaryCompany]], projects: [[testProject]] });
    mockedUseSession.mockReturnValue(sessionFor(testUser));
    const Providers = createProvidersWrapper(queryClient);
    const container = document.body.appendChild(document.createElement('div'));
    const root = createRoot(container);
    let generation = 0;
    const treeFor = () => {
      generation += 1;
      return (
        <Providers>
          <CompletionDriver
            generation={generation}
            target={2}
            onTransition={() => {
              pending.resolve(createdProject);
            }}
          />
          <ProjectProvider user={testUser}>
            <ProjectCreateView />
          </ProjectProvider>
        </Providers>
      );
    };
    const previousActEnvironment = readReactActEnvironment();
    try {
      await act(async () => {
        root.render(treeFor());
      });
      expect(
        await screen.findByRole('heading', { name: tenancyMessages.createProject.title }),
      ).toBeInTheDocument();

      apiClient.defaults.adapter = () => new Promise(() => {});
      await act(async () => {
        fireEvent.change(screen.getByLabelText(tenancyMessages.createProject.name), {
          target: { value: 'Progetto Demo' },
        });
        fireEvent.click(screen.getByRole('button', { name: tenancyMessages.createProject.submit }));
      });
      expect(mockedCreate).toHaveBeenCalledTimes(1);

      navigation.searchParams = new URLSearchParams(
        `company=${secondaryCompany.id}&project=${secondaryProject.id}`,
      );
      writeReactActEnvironment(false);
      root.render(treeFor());
      await awaitMacrotasks();
      writeReactActEnvironment(previousActEnvironment);

      const [mutation] = queryClient.getMutationCache().getAll();
      expect(mutation?.state.status).toBe('success');
      expect(navigation.replace).not.toHaveBeenCalled();
      expect(queryClient.getQueryData<Project[]>(projectListQueryKey(testCompany.id))).toEqual([
        testProject,
      ]);
      expect(queryClient.getQueryData<Project[]>(projectListQueryKey(secondaryCompany.id))).toEqual(
        [secondaryProject],
      );
    } finally {
      writeReactActEnvironment(previousActEnvironment);
      act(() => {
        root.unmount();
      });
      container.remove();
    }
  });

  it('ignores a deferred create after the selected company changes', async () => {
    const user = userEvent.setup();
    const queryClient = createTestQueryClient();
    queryClient.setQueryData(projectListQueryKey(testCompany.id), [testProject]);
    queryClient.setQueryData(projectListQueryKey(secondaryCompany.id), [secondaryProject]);
    const pending = deferred<Project>();
    mockedCreate.mockReturnValueOnce(pending.promise);
    setTenancyMock({ companies: [[testCompany, secondaryCompany]], projects: [[testProject]] });
    mockedUseSession.mockReturnValue(sessionFor(testUser));
    const view = renderWithProviders(
      <ProjectProvider user={testUser}>
        <ProjectCreateView />
      </ProjectProvider>,
      { queryClient },
    );
    await screen.findByRole('heading', { name: tenancyMessages.createProject.title });

    apiClient.defaults.adapter = () => new Promise(() => {});
    await user.type(screen.getByLabelText(tenancyMessages.createProject.name), 'Progetto Demo');
    await user.click(screen.getByRole('button', { name: tenancyMessages.createProject.submit }));
    expect(mockedCreate).toHaveBeenCalledTimes(1);

    navigation.searchParams = new URLSearchParams(
      `company=${secondaryCompany.id}&project=${secondaryProject.id}`,
    );
    view.rerender(
      <ProjectProvider user={testUser}>
        <ProjectCreateView />
      </ProjectProvider>,
    );

    await act(async () => {
      pending.resolve(createdProject);
    });
    await act(async () => {});
    expect(navigation.replace).not.toHaveBeenCalled();
    expect(queryClient.getQueryData<Project[]>(projectListQueryKey(testCompany.id))).toEqual([
      testProject,
    ]);
    expect(queryClient.getQueryData<Project[]>(projectListQueryKey(secondaryCompany.id))).toEqual([
      secondaryProject,
    ]);
    view.unmount();
  });

  it('asks before leaving with a dirty draft and honors the answer', async () => {
    const user = userEvent.setup();
    const confirm = vi.spyOn(window, 'confirm').mockReturnValue(false);
    renderCreateView();
    await screen.findByRole('heading', { name: tenancyMessages.createProject.title });

    await user.type(screen.getByLabelText(tenancyMessages.createProject.name), 'Bozza');
    await user.click(screen.getByRole('button', { name: tenancyMessages.createProject.cancel }));

    expect(confirm).toHaveBeenCalledWith(tenancyMessages.createProject.leaveWarning);
    expect(navigation.push).not.toHaveBeenCalled();

    confirm.mockReturnValue(true);
    await user.click(screen.getByRole('button', { name: tenancyMessages.createProject.cancel }));

    expect(navigation.push).toHaveBeenCalledWith(
      `/dashboard?company=${testCompany.id}&project=${testProject.id}`,
    );
    expect(mockedCreate).not.toHaveBeenCalled();
  });

  it('blocks leaving while the create is pending without asking', async () => {
    const user = userEvent.setup();
    const confirm = vi.spyOn(window, 'confirm').mockReturnValue(true);
    const pending = deferred<Project>();
    mockedCreate.mockReturnValueOnce(pending.promise);
    renderCreateView();
    await screen.findByRole('heading', { name: tenancyMessages.createProject.title });

    await user.type(screen.getByLabelText(tenancyMessages.createProject.name), 'Progetto Demo');
    await user.click(screen.getByRole('button', { name: tenancyMessages.createProject.submit }));
    await user.click(screen.getByRole('button', { name: tenancyMessages.createProject.cancel }));

    expect(confirm).not.toHaveBeenCalled();
    expect(navigation.push).not.toHaveBeenCalled();

    await act(async () => {
      pending.resolve(createdProject);
    });
  });

  it('disables the form and reports the pending state while creating', async () => {
    const user = userEvent.setup();
    const pending = deferred<Project>();
    mockedCreate.mockReturnValueOnce(pending.promise);
    renderCreateView();
    await screen.findByRole('heading', { name: tenancyMessages.createProject.title });

    await user.type(screen.getByLabelText(tenancyMessages.createProject.name), 'Progetto Demo');
    await user.click(screen.getByRole('button', { name: tenancyMessages.createProject.submit }));

    expect(screen.getByLabelText(tenancyMessages.createProject.name)).toBeDisabled();
    expect(screen.getByLabelText(tenancyMessages.createProject.description)).toBeDisabled();
    expect(
      screen.getByRole('button', { name: tenancyMessages.createProject.pending }),
    ).toBeDisabled();
    expect(
      screen.getByRole('button', { name: tenancyMessages.createProject.cancel }),
    ).toBeDisabled();

    await act(async () => {
      pending.resolve(createdProject);
    });
  });
});
