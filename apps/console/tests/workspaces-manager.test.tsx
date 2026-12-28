import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { NextIntlClientProvider } from 'next-intl';
import { act, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import filesystemMessages from '../messages/it/filesystem.json';
import workspaceMessages from '../messages/it/workspaces.json';
import { messages } from '@/i18n/messages';
import { ApiError } from '@/lib/api/errors';
import type { Workspace } from '@/lib/workspaces/schemas';
import { SaveOutcomeProvider } from '@/components/save-outcome';
import { WorkspaceManager } from '@/components/workspaces/workspace-manager';
import {
  createWorkspace,
  getWorkspace,
  listWorkspaces,
  updateWorkspace,
} from '@/lib/workspaces/service';

const state = vi.hoisted(() => ({
  search: 'company=cmp-a&project=prj-a&workspace=wsp-a&path=%2F',
  context: null as unknown,
  push: vi.fn(),
  replace: vi.fn(),
}));

vi.mock('next/navigation', () => ({
  useRouter: () => ({ push: state.push, replace: state.replace }),
  useSearchParams: () => new URLSearchParams(state.search),
}));

vi.mock('@/lib/tenancy/project-context', async () => {
  const actual = await vi.importActual<typeof import('@/lib/tenancy/project-context')>(
    '@/lib/tenancy/project-context',
  );
  return {
    ...actual,
    useProjectContext: () => state.context as ReturnType<typeof actual.useProjectContext>,
  };
});

vi.mock('@/components/filesystem/filesystem-explorer', () => ({
  FilesystemExplorer: () => <div data-testid="filesystem-explorer" />,
}));

vi.mock('@/lib/workspaces/service', async () => {
  const actual = await vi.importActual<typeof import('@/lib/workspaces/service')>(
    '@/lib/workspaces/service',
  );
  return {
    ...actual,
    createWorkspace: vi.fn(),
    getWorkspace: vi.fn(),
    listWorkspaces: vi.fn(),
    updateWorkspace: vi.fn(),
  };
});

const scope = { companyId: 'cmp-a', projectId: 'prj-a' };

function projectContextFor(projectScope: { companyId: string; projectId: string }) {
  return {
    scope: projectScope,
    scopeKey: `${projectScope.companyId}:${projectScope.projectId}`,
    hrefFor: (path: string, extra?: Record<string, string>) => {
      const params = new URLSearchParams({
        company: projectScope.companyId,
        project: projectScope.projectId,
      });
      for (const [key, value] of Object.entries(extra ?? {})) {
        params.set(key, value);
      }
      return `${path}?${params.toString()}`;
    },
  };
}

const primaryWorkspace: Workspace = {
  id: 'wsp-a',
  name: 'Workspace alpha',
  metadata: { description: 'Descrizione iniziale', retained: 'keep' },
  created_at: null,
  updated_at: null,
};
const secondaryWorkspace: Workspace = {
  id: 'wsp-b',
  name: 'Workspace beta',
  metadata: {},
  created_at: null,
  updated_at: null,
};
const createdWorkspace: Workspace = {
  id: 'wsp-new',
  name: 'Workspace nuovo',
  metadata: { description: 'Nuove note' },
  created_at: null,
  updated_at: null,
};

function setWorkspaceUrl(
  workspaceId: string | null = 'wsp-a',
  projectScope: { companyId: string; projectId: string } = scope,
) {
  const params = new URLSearchParams({
    company: projectScope.companyId,
    project: projectScope.projectId,
  });
  if (workspaceId !== null) {
    params.set('workspace', workspaceId);
    params.set('path', '/');
  }
  state.search = params.toString();
}

function renderWorkspaceManager(workspaces?: Workspace[]) {
  if (workspaces !== undefined) {
    vi.mocked(listWorkspaces).mockResolvedValue(workspaces);
  }
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: Number.POSITIVE_INFINITY } },
  });
  const view = () => (
    <NextIntlClientProvider
      locale="it"
      messages={{ ...messages, workspaces: workspaceMessages, filesystem: filesystemMessages }}
      timeZone="Europe/Rome"
    >
      <QueryClientProvider client={queryClient}>
        <SaveOutcomeProvider route={`/workspace?${state.search}`}>
          <WorkspaceManager />
        </SaveOutcomeProvider>
      </QueryClientProvider>
    </NextIntlClientProvider>
  );
  const result = render(view());
  return {
    ...result,
    queryClient,
    rerenderWorkspaceManager: () => result.rerender(view()),
  };
}

beforeEach(() => {
  vi.clearAllMocks();
  setWorkspaceUrl();
  state.context = projectContextFor(scope);
  vi.mocked(listWorkspaces).mockResolvedValue([primaryWorkspace, secondaryWorkspace]);
  vi.mocked(getWorkspace).mockImplementation(async ({ workspaceId }) =>
    workspaceId === primaryWorkspace.id ? primaryWorkspace : secondaryWorkspace,
  );
  vi.mocked(createWorkspace).mockResolvedValue(createdWorkspace);
  vi.mocked(updateWorkspace).mockImplementation(async ({ workspaceId, name, metadata }) => ({
    ...primaryWorkspace,
    id: workspaceId,
    name,
    metadata,
  }));
});

afterEach(() => {
  vi.restoreAllMocks();
});

describe('workspace manager', () => {
  it('loads scoped workspaces and the selected workspace before showing its files', async () => {
    renderWorkspaceManager();

    expect(await screen.findByRole('heading', { name: 'Workspace' })).toBeInTheDocument();
    expect(await screen.findByText('Workspace alpha')).toBeInTheDocument();
    expect(screen.getByTestId('filesystem-explorer')).toBeInTheDocument();
    expect(listWorkspaces).toHaveBeenCalledWith(
      expect.objectContaining({ projectId: scope.projectId }),
    );
    expect(getWorkspace).toHaveBeenCalledWith(
      expect.objectContaining({
        projectId: scope.projectId,
        workspaceId: primaryWorkspace.id,
      }),
    );
  });

  it('creates a workspace without ownership fields and keeps feedback and drafts scoped', async () => {
    const user = userEvent.setup();
    const rendered = renderWorkspaceManager();
    await screen.findByTestId('filesystem-explorer');
    await user.click(await screen.findByRole('button', { name: 'Crea workspace' }));
    await user.type(screen.getByLabelText('Nome'), 'Workspace nuovo');
    await user.type(screen.getByLabelText('Descrizione'), 'Nuove note');
    await user.click(screen.getByRole('button', { name: 'Crea workspace' }));

    await waitFor(() =>
      expect(createWorkspace).toHaveBeenCalledWith({
        projectId: scope.projectId,
        name: 'Workspace nuovo',
        metadata: { description: 'Nuove note' },
      }),
    );
    expect(state.push).toHaveBeenCalledWith(expect.stringContaining('workspace=wsp-new'));
    expect(screen.queryByText('Workspace creato.')).not.toBeInTheDocument();
    vi.mocked(listWorkspaces).mockResolvedValue([
      primaryWorkspace,
      secondaryWorkspace,
      createdWorkspace,
    ]);
    vi.mocked(getWorkspace).mockImplementation(async ({ workspaceId }) =>
      workspaceId === primaryWorkspace.id
        ? primaryWorkspace
        : workspaceId === createdWorkspace.id
          ? createdWorkspace
          : secondaryWorkspace,
    );

    setWorkspaceUrl('wsp-new');
    rendered.rerenderWorkspaceManager();
    expect(await screen.findByText('Workspace creato.')).toBeInTheDocument();
    await screen.findByTestId('filesystem-explorer');
    const nameField = screen.getByLabelText('Nome');
    await user.clear(nameField);
    await user.type(nameField, 'Bozza progetto A');

    const otherScope = { companyId: 'cmp-b', projectId: 'prj-b' };
    state.context = projectContextFor(otherScope);
    setWorkspaceUrl('wsp-b', otherScope);
    rendered.rerenderWorkspaceManager();
    await waitFor(() => expect(screen.queryByText('Workspace creato.')).not.toBeInTheDocument());
    await screen.findByTestId('filesystem-explorer');
    expect(screen.getByLabelText('Nome')).toHaveValue(secondaryWorkspace.name);
    expect(updateWorkspace).not.toHaveBeenCalled();
  });

  it('creates a workspace without a description when the field is left blank', async () => {
    const user = userEvent.setup();
    renderWorkspaceManager();
    await user.click(await screen.findByRole('button', { name: 'Crea workspace' }));
    await user.type(screen.getByLabelText('Nome'), 'Workspace senza descrizione');
    await user.click(screen.getByRole('button', { name: 'Crea workspace' }));

    await waitFor(() =>
      expect(createWorkspace).toHaveBeenCalledWith({
        projectId: scope.projectId,
        name: 'Workspace senza descrizione',
      }),
    );
  });

  it('preserves unknown metadata while updating workspace details', async () => {
    const user = userEvent.setup();
    renderWorkspaceManager();
    await screen.findByTestId('filesystem-explorer');
    const nameField = screen.getByLabelText('Nome');
    await user.clear(nameField);
    await user.type(nameField, 'Workspace rinominato');
    const descriptionField = screen.getByLabelText('Descrizione');
    await user.clear(descriptionField);
    await user.type(descriptionField, 'Descrizione aggiornata');
    await user.click(screen.getByRole('button', { name: 'Salva modifiche' }));

    await waitFor(() =>
      expect(updateWorkspace).toHaveBeenCalledWith({
        projectId: scope.projectId,
        workspaceId: primaryWorkspace.id,
        name: 'Workspace rinominato',
        metadata: { description: 'Descrizione aggiornata', retained: 'keep' },
      }),
    );
    expect(await screen.findByText('Modifiche salvate.')).toBeInTheDocument();
  });

  it('preserves array metadata when adding a description', async () => {
    const user = userEvent.setup();
    const arrayWorkspace = { ...primaryWorkspace, metadata: ['preserved'] };
    vi.mocked(listWorkspaces).mockResolvedValue([arrayWorkspace]);
    vi.mocked(getWorkspace).mockResolvedValue(arrayWorkspace);
    renderWorkspaceManager([arrayWorkspace]);
    await screen.findByTestId('filesystem-explorer');
    await user.type(screen.getByLabelText('Descrizione'), 'Descrizione aggiunta');
    await user.click(screen.getByRole('button', { name: 'Salva modifiche' }));

    await waitFor(() =>
      expect(updateWorkspace).toHaveBeenCalledWith(
        expect.objectContaining({
          metadata: { '0': 'preserved', description: 'Descrizione aggiunta' },
        }),
      ),
    );
  });

  it('removes an empty description without dropping other metadata', async () => {
    const user = userEvent.setup();
    renderWorkspaceManager();
    await screen.findByTestId('filesystem-explorer');
    const descriptionField = screen.getByLabelText('Descrizione');
    await user.clear(descriptionField);
    await user.click(screen.getByRole('button', { name: 'Salva modifiche' }));

    await waitFor(() =>
      expect(updateWorkspace).toHaveBeenCalledWith(
        expect.objectContaining({
          metadata: { retained: 'keep' },
        }),
      ),
    );
  });

  it('asks before leaving a dirty workspace form', async () => {
    const user = userEvent.setup();
    const confirm = vi.spyOn(window, 'confirm').mockReturnValue(false);
    renderWorkspaceManager();
    await screen.findByTestId('filesystem-explorer');
    await user.clear(screen.getByLabelText('Nome'));
    await user.type(screen.getByLabelText('Nome'), 'Bozza locale');
    await user.click(screen.getByRole('button', { name: /Workspace beta/ }));

    expect(confirm).toHaveBeenCalledWith(workspaceMessages.leaveWarning);
    expect(state.push).not.toHaveBeenCalled();
  });

  it('switches workspace after the dirty form confirmation succeeds', async () => {
    const user = userEvent.setup();
    vi.spyOn(window, 'confirm').mockReturnValue(true);
    renderWorkspaceManager();
    await screen.findByTestId('filesystem-explorer');
    await user.clear(screen.getByLabelText('Nome'));
    await user.type(screen.getByLabelText('Nome'), 'Bozza locale');
    await user.click(screen.getByRole('button', { name: /Workspace beta/ }));

    expect(state.push).toHaveBeenCalledWith(expect.stringContaining('workspace=wsp-b'));
  });

  it('blocks workspace switching while a captured mutation is pending', async () => {
    const user = userEvent.setup();
    let resolveCreate: ((workspace: Workspace) => void) | undefined;
    vi.mocked(createWorkspace).mockImplementation(
      () =>
        new Promise((resolve) => {
          resolveCreate = resolve;
        }),
    );
    renderWorkspaceManager();
    await user.click(await screen.findByRole('button', { name: 'Crea workspace' }));
    await user.type(screen.getByLabelText('Nome'), 'In creazione');
    await user.click(screen.getByRole('button', { name: 'Crea workspace' }));
    await user.click(screen.getByRole('button', { name: /Workspace beta/ }));

    expect(
      await screen.findByText('Attendi la fine del salvataggio prima di cambiare workspace.'),
    ).toBeInTheDocument();
    await act(async () => {
      resolveCreate?.({ id: 'wsp-later', name: 'In creazione', metadata: {} });
    });
  });

  it('rejects a workspace ID that is absent from the scoped list without loading its files', async () => {
    setWorkspaceUrl('wsp-outside');
    renderWorkspaceManager();

    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Questo workspace non è disponibile nel progetto selezionato.',
    );
    expect(getWorkspace).not.toHaveBeenCalled();
    expect(screen.queryByTestId('filesystem-explorer')).not.toBeInTheDocument();
  });

  it('selects the first authorized workspace when the URL has no workspace ID', async () => {
    setWorkspaceUrl(null);
    renderWorkspaceManager();

    await screen.findByTestId('filesystem-explorer');
    await waitFor(() =>
      expect(state.replace).toHaveBeenCalledWith(expect.stringContaining('workspace=wsp-a')),
    );
  });

  it('shows a useful empty state when the project has no workspaces', async () => {
    vi.mocked(listWorkspaces).mockResolvedValue([]);
    setWorkspaceUrl(null);
    renderWorkspaceManager([]);

    expect(await screen.findByText('Nessun workspace')).toBeInTheDocument();
    expect(screen.getAllByRole('button', { name: 'Crea workspace' })).toHaveLength(2);
    expect(getWorkspace).not.toHaveBeenCalled();
  });

  it.each([
    ['unauthenticated', workspaceMessages.errors.api.unauthenticated],
    ['emailNotVerified', workspaceMessages.errors.api.emailNotVerified],
    ['forbidden', workspaceMessages.errors.api.forbidden],
    ['notFound', workspaceMessages.errors.api.notFound],
    ['conflict', workspaceMessages.errors.api.conflict],
    ['csrf', workspaceMessages.errors.api.csrf],
    ['validation', workspaceMessages.errors.api.validation],
    ['unavailable', workspaceMessages.errors.api.unavailable],
    ['rateLimit', workspaceMessages.errors.api.rateLimit],
    ['network', workspaceMessages.errors.api.network],
    ['server', workspaceMessages.errors.api.server],
  ] as const)('maps workspace update error %s to localized guidance', async (kind, message) => {
    vi.mocked(updateWorkspace).mockRejectedValue(new ApiError(kind));
    const user = userEvent.setup();
    renderWorkspaceManager();
    await screen.findByTestId('filesystem-explorer');
    await user.clear(screen.getByLabelText('Nome'));
    await user.type(screen.getByLabelText('Nome'), 'Workspace rinominato');
    await user.click(screen.getByRole('button', { name: 'Salva modifiche' }));

    expect(await screen.findByRole('alert')).toHaveTextContent(message);
  });

  it('reports an API 422 validation error on workspace creation', async () => {
    vi.mocked(createWorkspace).mockRejectedValue(new ApiError('validation', 422));
    const user = userEvent.setup();
    renderWorkspaceManager();
    await user.click(await screen.findByRole('button', { name: 'Crea workspace' }));
    await user.type(screen.getByLabelText('Nome'), 'Workspace nuovo');
    await user.click(screen.getByRole('button', { name: 'Crea workspace' }));

    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Controlla il nome e la descrizione inseriti.',
    );
  });

  it('renders the typed 404 workspace detail state', async () => {
    vi.mocked(getWorkspace).mockRejectedValue(new ApiError('notFound', 404));
    renderWorkspaceManager();

    expect(await screen.findByRole('alert')).toHaveTextContent(messages.common.errors.notFound);
  });

  it('shows the project-scoped loading error and retries the list request', async () => {
    vi.mocked(listWorkspaces).mockRejectedValue(new ApiError('unavailable', 503));
    const user = userEvent.setup();
    renderWorkspaceManager();
    await user.click(await screen.findByRole('button', { name: 'Riprova' }));

    expect(listWorkspaces).toHaveBeenCalledTimes(2);
  });
});
