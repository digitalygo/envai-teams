import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import commonMessages from '../../messages/it/common.json';
import settingsMessages from '../../messages/it/settings.json';
import { ProjectMetadataSection } from '@/components/settings/project-settings/project-metadata-section';
import { ProjectDeleteSection } from '@/components/settings/project-settings/project-delete-section';
import {
  clearDeletionFeedback,
  readDeletionFeedback,
} from '@/lib/project-settings/deletion-feedback';
import { sessionQueryKey } from '@/lib/auth/hooks';
import { confirmNavigationLeave } from '@/lib/tenancy/navigation-guard';
import { ProjectProvider } from '@/lib/tenancy/project-context';
import { companyQueryKey, projectListQueryKey } from '@/lib/tenancy/query-keys';
import type { Project } from '@/lib/tenancy/schemas';
import { renderWithProviders, testCompany, testProject, testUser } from '../helpers';
import { headerValue } from '../mock-api';
import {
  createDeferred,
  createProjectSettingsMockApi,
  fixtureProjectCleanup,
  pendingProjectCleanup,
  projectCrudRequests,
  type ProjectSettingsMock,
  type ProjectSettingsMockOptions,
} from './fixtures';

const deletion = settingsMessages.project.deletion;
const metadata = settingsMessages.project.metadata;
const feedback = settingsMessages.project.feedback;

const otherProject: Project = {
  ...testProject,
  id: 'prj_01j6abcdefghjkmnpqrstvwxyz',
  name: 'Progetto Beta',
};

const navigation = vi.hoisted(() => ({
  replace: vi.fn(),
  push: vi.fn(),
  pathname: '/settings/project',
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

function renderDeleteSection(options: ProjectSettingsMockOptions = {}) {
  const mock = createProjectSettingsMockApi(options);
  const result = renderWithProviders(
    <ProjectProvider user={testUser}>
      <ProjectDeleteSection
        companyId={testCompany.id}
        projectId={testProject.id}
        projectName={testProject.name}
        userId={testUser.id}
      />
    </ProjectProvider>,
  );
  return { mock, ...result };
}

async function openDialog(): Promise<HTMLElement> {
  await userEvent.click(screen.getByRole('button', { name: deletion.action }));
  return screen.getByRole('dialog');
}

async function typeConfirmation(dialog: HTMLElement, value: string): Promise<void> {
  const input = within(dialog).getByLabelText(deletion.confirmNameLabel);
  fireEvent.change(input, { target: { value } });
}

function deleteRequests(mock: ProjectSettingsMock) {
  return projectCrudRequests(mock.requests).filter((request) => request.method === 'delete');
}

beforeEach(() => {
  vi.clearAllMocks();
  clearDeletionFeedback();
  navigation.searchParams = new URLSearchParams('');
});

afterEach(() => {
  vi.restoreAllMocks();
});

describe('project delete section', () => {
  it('guards the confirmation with the exact project name', async () => {
    renderDeleteSection();
    const dialog = await openDialog();

    expect(within(dialog).getByText(deletion.confirmBody)).toBeInTheDocument();
    expect(within(dialog).getByText(deletion.confirmWarning)).toBeInTheDocument();
    const confirm = within(dialog).getByRole('button', { name: deletion.confirmAction });
    expect(confirm).toBeDisabled();

    await typeConfirmation(dialog, testProject.name.toLowerCase());
    expect(confirm).toBeDisabled();
    await typeConfirmation(dialog, 'Progetto Dem');
    expect(confirm).toBeDisabled();
    await typeConfirmation(dialog, testProject.name);
    expect(confirm).toBeEnabled();
  });

  it('closes the dialog on cancel without any request', async () => {
    const { mock } = renderDeleteSection();
    const dialog = await openDialog();

    await userEvent.click(within(dialog).getByRole('button', { name: deletion.cancelAction }));
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(projectCrudRequests(mock.requests)).toHaveLength(0);
  });

  it('deletes without a body, reconciles the caches, and reports completed cleanup', async () => {
    const { mock, queryClient } = renderDeleteSection({ projects: [testProject, otherProject] });
    const dialog = await openDialog();
    await typeConfirmation(dialog, testProject.name);
    await userEvent.click(within(dialog).getByRole('button', { name: deletion.confirmAction }));

    await waitFor(() => expect(navigation.push).toHaveBeenCalledTimes(1));
    expect(navigation.push).toHaveBeenCalledWith(`/dashboard?company=${testCompany.id}`);
    expect(readDeletionFeedback()).toEqual({
      userId: testUser.id,
      companyId: testCompany.id,
      projectId: testProject.id,
      projectName: testProject.name,
      outcome: 'completed',
    });

    const deletes = deleteRequests(mock);
    expect(deletes).toHaveLength(1);
    expect(deletes[0]!.url).toBe(`/projects/${testProject.id}`);
    expect(deletes[0]!.data).toBeUndefined();
    expect(headerValue(deletes[0]!.headers, 'x-csrf-token')).toBe('csrf-project-settings');
    await waitFor(() =>
      expect(queryClient.getQueryData(projectListQueryKey(testCompany.id))).toEqual([otherProject]),
    );
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  it('reports pending cleanup without claiming a physical purge', async () => {
    renderDeleteSection({
      projects: [testProject, otherProject],
      deleteProject: pendingProjectCleanup(),
    });
    const dialog = await openDialog();
    await typeConfirmation(dialog, testProject.name);
    await userEvent.click(within(dialog).getByRole('button', { name: deletion.confirmAction }));

    await waitFor(() => expect(readDeletionFeedback()?.outcome).toBe('pending'));
    expect(readDeletionFeedback()).toMatchObject({ projectName: testProject.name });
  });

  it('explains cron conflicts instead of generic server copy and never retries', async () => {
    const { mock } = renderDeleteSection({
      deleteProject: {
        status: 409,
        body: {
          error: { type: 'conflict', message: 'The chat is protected by an active chat cron.' },
        },
      },
    });
    const dialog = await openDialog();
    await typeConfirmation(dialog, testProject.name);
    await userEvent.click(within(dialog).getByRole('button', { name: deletion.confirmAction }));

    expect(await within(dialog).findByText(deletion.conflictTitle)).toBeInTheDocument();
    expect(within(dialog).getByText(deletion.conflictBody)).toBeInTheDocument();
    expect(within(dialog).queryByText(commonMessages.errors.conflict)).toBeNull();
    expect(within(dialog).getByLabelText(deletion.confirmNameLabel)).toHaveValue(testProject.name);
    await new Promise((resolve) => setTimeout(resolve, 30));
    expect(deleteRequests(mock)).toHaveLength(1);
    expect(screen.getByRole('dialog')).toBeInTheDocument();
    expect(navigation.push).not.toHaveBeenCalled();
    expect(readDeletionFeedback()).toBeNull();
  });

  it('treats 404 as unconfirmed and never as proof of deletion', async () => {
    const { mock } = renderDeleteSection({
      project: { status: 404, body: { error: { type: 'not_found', message: 'Not found.' } } },
      deleteProject: {
        status: 404,
        body: { error: { type: 'not_found', message: 'Not found.' } },
      },
    });
    const dialog = await openDialog();
    await typeConfirmation(dialog, testProject.name);
    await userEvent.click(within(dialog).getByRole('button', { name: deletion.confirmAction }));

    expect(await within(dialog).findByText(deletion.notAccessibleTitle)).toBeInTheDocument();
    expect(within(dialog).getByText(deletion.notAccessibleBody)).toBeInTheDocument();
    expect(readDeletionFeedback()).toBeNull();
    expect(navigation.push).not.toHaveBeenCalled();

    await userEvent.click(within(dialog).getByRole('button', { name: deletion.verifyAction }));
    expect(await within(dialog).findByText(deletion.verifyNotAccessible)).toBeInTheDocument();
    const projectReads = projectCrudRequests(mock.requests).filter(
      (request) => request.method === 'get',
    );
    expect(projectReads).toHaveLength(1);
    expect(deleteRequests(mock)).toHaveLength(1);
  });

  it('lets a verified still-existing project be deleted again manually', async () => {
    const { mock } = renderDeleteSection({
      deleteProject: (attempt) =>
        attempt === 0
          ? { status: 404, body: { error: { type: 'not_found', message: 'Not found.' } } }
          : fixtureProjectCleanup({ resource_id: testProject.id }),
    });
    const dialog = await openDialog();
    await typeConfirmation(dialog, testProject.name);
    await userEvent.click(within(dialog).getByRole('button', { name: deletion.confirmAction }));
    await within(dialog).findByText(deletion.notAccessibleTitle);

    await userEvent.click(within(dialog).getByRole('button', { name: deletion.verifyAction }));
    expect(await within(dialog).findByText(deletion.verifyStillExists)).toBeInTheDocument();
    expect(deleteRequests(mock)).toHaveLength(1);

    await typeConfirmation(dialog, testProject.name);
    await userEvent.click(within(dialog).getByRole('button', { name: deletion.confirmAction }));
    await waitFor(() => expect(navigation.push).toHaveBeenCalledTimes(1));
    expect(deleteRequests(mock)).toHaveLength(2);
  });

  it('keeps an unknown network outcome unconfirmed and offers verification only', async () => {
    const { mock } = renderDeleteSection({ deleteProject: { status: 0 } });
    const dialog = await openDialog();
    await typeConfirmation(dialog, testProject.name);
    await userEvent.click(within(dialog).getByRole('button', { name: deletion.confirmAction }));

    expect(await within(dialog).findByText(deletion.unknownTitle)).toBeInTheDocument();
    expect(within(dialog).getByText(deletion.unknownBody)).toBeInTheDocument();
    expect(readDeletionFeedback()).toBeNull();
    expect(navigation.push).not.toHaveBeenCalled();
    await new Promise((resolve) => setTimeout(resolve, 30));
    expect(deleteRequests(mock)).toHaveLength(1);

    await userEvent.click(within(dialog).getByRole('button', { name: deletion.verifyAction }));
    expect(await within(dialog).findByText(deletion.verifyStillExists)).toBeInTheDocument();
  });

  it('blocks duplicate submits while a delete is in flight', async () => {
    const { mock } = renderDeleteSection({
      deleteProject: {
        status: 200,
        body: { data: { resource_type: 'project', resource_id: testProject.id, cleanup: [] } },
        delayMs: 30,
      },
    });
    const dialog = await openDialog();
    await typeConfirmation(dialog, testProject.name);
    const confirm = within(dialog).getByRole('button', { name: deletion.confirmAction });
    fireEvent.click(confirm);
    fireEvent.click(confirm);

    await waitFor(() => expect(navigation.push).toHaveBeenCalledTimes(1));
    expect(deleteRequests(mock)).toHaveLength(1);
  });

  it('explains permission loss without success claims', async () => {
    const { mock } = renderDeleteSection({
      deleteProject: {
        status: 403,
        body: { error: { type: 'forbidden', message: 'Forbidden.' } },
      },
    });
    const dialog = await openDialog();
    await typeConfirmation(dialog, testProject.name);
    await userEvent.click(within(dialog).getByRole('button', { name: deletion.confirmAction }));

    expect(await within(dialog).findByText(deletion.forbiddenBody)).toBeInTheDocument();
    expect(readDeletionFeedback()).toBeNull();
    expect(navigation.push).not.toHaveBeenCalled();
    expect(deleteRequests(mock)).toHaveLength(1);
  });

  it('deletes the last project of a company without blocking the flow', async () => {
    const { mock, queryClient } = renderDeleteSection({ projects: [testProject] });
    const dialog = await openDialog();
    await typeConfirmation(dialog, testProject.name);
    await userEvent.click(within(dialog).getByRole('button', { name: deletion.confirmAction }));

    await waitFor(() =>
      expect(navigation.push).toHaveBeenCalledWith(`/dashboard?company=${testCompany.id}`),
    );
    await waitFor(() =>
      expect(queryClient.getQueryData(projectListQueryKey(testCompany.id))).toEqual([]),
    );
    expect(readDeletionFeedback()?.outcome).toBe('completed');
    expect(deleteRequests(mock)).toHaveLength(1);
  });

  it('blocks navigation while the delete request is in flight without asking', async () => {
    const confirmSpy = vi.spyOn(window, 'confirm').mockReturnValue(true);
    const gate = createDeferred<void>();
    renderDeleteSection({
      deleteProject: {
        status: 200,
        body: { data: fixtureProjectCleanup({ resource_id: testProject.id }) },
        defer: gate.promise,
      },
    });
    const dialog = await openDialog();
    await typeConfirmation(dialog, testProject.name);
    fireEvent.click(within(dialog).getByRole('button', { name: deletion.confirmAction }));

    expect(confirmNavigationLeave()).toBe(false);
    expect(confirmSpy).not.toHaveBeenCalled();

    await act(async () => {
      gate.resolve();
    });
    await waitFor(() => expect(navigation.push).toHaveBeenCalledTimes(1));
    await waitFor(() => expect(confirmNavigationLeave()).toBe(true));
  });

  it('respects unsaved metadata draft guards before the destructive delete', async () => {
    const confirmSpy = vi.spyOn(window, 'confirm').mockReturnValue(false);
    const mock = createProjectSettingsMockApi();
    renderWithProviders(
      <ProjectProvider user={testUser}>
        <div>
          <ProjectMetadataSection
            companyId={testCompany.id}
            projectId={testProject.id}
            userId={testUser.id}
            canManage
          />
          <ProjectDeleteSection
            companyId={testCompany.id}
            projectId={testProject.id}
            projectName={testProject.name}
            userId={testUser.id}
          />
        </div>
      </ProjectProvider>,
    );

    const name = await screen.findByLabelText(metadata.nameLabel);
    fireEvent.change(name, { target: { value: 'Bozza non salvata' } });
    const dialog = await openDialog();
    await typeConfirmation(dialog, testProject.name);
    await userEvent.click(within(dialog).getByRole('button', { name: deletion.confirmAction }));

    expect(confirmSpy).toHaveBeenCalledWith(metadata.leaveWarning);
    expect(deleteRequests(mock)).toHaveLength(0);
    expect(screen.getByRole('dialog')).toBeInTheDocument();

    confirmSpy.mockReturnValue(true);
    await userEvent.click(within(dialog).getByRole('button', { name: deletion.confirmAction }));
    await waitFor(() => expect(navigation.push).toHaveBeenCalledTimes(1));
    expect(deleteRequests(mock)).toHaveLength(1);
  });

  it('keeps the confirm action disabled after an unconfirmed network outcome until a read confirms the project', async () => {
    const { mock } = renderDeleteSection({
      deleteProject: (attempt) =>
        attempt === 0 ? { status: 0 } : fixtureProjectCleanup({ resource_id: testProject.id }),
    });
    const dialog = await openDialog();
    await typeConfirmation(dialog, testProject.name);
    const confirm = within(dialog).getByRole('button', { name: deletion.confirmAction });
    await userEvent.click(confirm);

    expect(await within(dialog).findByText(deletion.unknownTitle)).toBeInTheDocument();
    const nameInput = within(dialog).getByLabelText(deletion.confirmNameLabel);
    expect(nameInput).toHaveValue('');

    await typeConfirmation(dialog, testProject.name);
    expect(confirm).toBeDisabled();
    fireEvent.click(confirm);
    await new Promise((resolve) => setTimeout(resolve, 30));
    expect(deleteRequests(mock)).toHaveLength(1);

    await userEvent.click(within(dialog).getByRole('button', { name: deletion.verifyAction }));
    expect(await within(dialog).findByText(deletion.verifyStillExists)).toBeInTheDocument();
    expect(confirm).toBeDisabled();
    expect(nameInput).toHaveValue('');

    await typeConfirmation(dialog, testProject.name);
    expect(confirm).toBeEnabled();
    await userEvent.click(confirm);
    await waitFor(() => expect(navigation.push).toHaveBeenCalledTimes(1));
    expect(deleteRequests(mock)).toHaveLength(2);
  });

  it('treats a malformed success response as unconfirmed and blocks any retry', async () => {
    const { mock } = renderDeleteSection({
      deleteProject: {
        status: 200,
        body: { data: { resource_type: 'project', cleanup: [] } },
      },
    });
    const dialog = await openDialog();
    await typeConfirmation(dialog, testProject.name);
    await userEvent.click(within(dialog).getByRole('button', { name: deletion.confirmAction }));

    expect(await within(dialog).findByText(deletion.unknownTitle)).toBeInTheDocument();
    expect(within(dialog).getByText(deletion.unknownBody)).toBeInTheDocument();
    await typeConfirmation(dialog, testProject.name);
    expect(within(dialog).getByRole('button', { name: deletion.confirmAction })).toBeDisabled();
    fireEvent.click(within(dialog).getByRole('button', { name: deletion.confirmAction }));
    await new Promise((resolve) => setTimeout(resolve, 30));
    expect(deleteRequests(mock)).toHaveLength(1);
    expect(readDeletionFeedback()).toBeNull();
    expect(navigation.push).not.toHaveBeenCalled();
  });

  it('treats an unexpected empty success status as unconfirmed and blocks any retry', async () => {
    const { mock } = renderDeleteSection({
      deleteProject: { status: 204 },
    });
    const dialog = await openDialog();
    await typeConfirmation(dialog, testProject.name);
    await userEvent.click(within(dialog).getByRole('button', { name: deletion.confirmAction }));

    expect(await within(dialog).findByText(deletion.unknownTitle)).toBeInTheDocument();
    expect(within(dialog).getByText(deletion.unknownBody)).toBeInTheDocument();
    await typeConfirmation(dialog, testProject.name);
    expect(within(dialog).getByRole('button', { name: deletion.confirmAction })).toBeDisabled();
    fireEvent.click(within(dialog).getByRole('button', { name: deletion.confirmAction }));
    await new Promise((resolve) => setTimeout(resolve, 30));
    expect(deleteRequests(mock)).toHaveLength(1);
    expect(readDeletionFeedback()).toBeNull();
    expect(navigation.push).not.toHaveBeenCalled();
  });

  it('keeps retry blocked when the verification read cannot see the project', async () => {
    const { mock } = renderDeleteSection({
      deleteProject: { status: 0 },
      project: { status: 404, body: { error: { type: 'not_found', message: 'Not found.' } } },
    });
    const dialog = await openDialog();
    await typeConfirmation(dialog, testProject.name);
    await userEvent.click(within(dialog).getByRole('button', { name: deletion.confirmAction }));
    await within(dialog).findByText(deletion.unknownTitle);

    await userEvent.click(within(dialog).getByRole('button', { name: deletion.verifyAction }));
    expect(await within(dialog).findByText(deletion.verifyNotAccessible)).toBeInTheDocument();

    await typeConfirmation(dialog, testProject.name);
    expect(within(dialog).getByRole('button', { name: deletion.confirmAction })).toBeDisabled();
    fireEvent.click(within(dialog).getByRole('button', { name: deletion.confirmAction }));
    await new Promise((resolve) => setTimeout(resolve, 30));
    expect(deleteRequests(mock)).toHaveLength(1);
    expect(readDeletionFeedback()).toBeNull();
    expect(navigation.push).not.toHaveBeenCalled();
  });

  it('never claims deletion success when the verification read loses permission', async () => {
    renderDeleteSection({
      deleteProject: { status: 0 },
      project: { status: 403, body: { error: { type: 'forbidden', message: 'Forbidden.' } } },
    });
    const dialog = await openDialog();
    await typeConfirmation(dialog, testProject.name);
    await userEvent.click(within(dialog).getByRole('button', { name: deletion.confirmAction }));
    await within(dialog).findByText(deletion.unknownTitle);

    await userEvent.click(within(dialog).getByRole('button', { name: deletion.verifyAction }));
    expect(await within(dialog).findByText(commonMessages.errors.forbidden)).toBeInTheDocument();
    expect(within(dialog).queryByText(deletion.verifyStillExists)).toBeNull();
    expect(screen.queryByText(feedback.title)).toBeNull();
    expect(readDeletionFeedback()).toBeNull();
    expect(navigation.push).not.toHaveBeenCalled();
    await typeConfirmation(dialog, testProject.name);
    expect(within(dialog).getByRole('button', { name: deletion.confirmAction })).toBeDisabled();
  });

  it('ignores a deferred delete response that resolves after unmount', async () => {
    const gate = createDeferred<void>();
    const { mock, queryClient, unmount } = renderDeleteSection({
      projects: [testProject, otherProject],
      deleteProject: {
        status: 200,
        body: { data: fixtureProjectCleanup({ resource_id: testProject.id }) },
        defer: gate.promise,
      },
    });
    queryClient.setQueryData(projectListQueryKey(testCompany.id), [testProject, otherProject]);
    const dialog = await openDialog();
    await typeConfirmation(dialog, testProject.name);
    fireEvent.click(within(dialog).getByRole('button', { name: deletion.confirmAction }));
    await waitFor(() => expect(deleteRequests(mock)).toHaveLength(1));
    unmount();

    await act(async () => {
      gate.resolve();
    });
    await act(async () => {});

    expect(navigation.push).not.toHaveBeenCalled();
    expect(readDeletionFeedback()).toBeNull();
    expect(queryClient.getQueryData(projectListQueryKey(testCompany.id))).toEqual([
      testProject,
      otherProject,
    ]);
  });

  it('ignores a deferred delete response that resolves after a scope identity change', async () => {
    const gate = createDeferred<void>();
    const mock = createProjectSettingsMockApi({
      projects: [testProject, otherProject],
      deleteProject: {
        status: 200,
        body: { data: fixtureProjectCleanup({ resource_id: testProject.id }) },
        defer: gate.promise,
      },
    });
    const view = renderWithProviders(
      <ProjectProvider user={testUser}>
        <ProjectDeleteSection
          companyId={testCompany.id}
          projectId={testProject.id}
          projectName={testProject.name}
          userId={testUser.id}
        />
      </ProjectProvider>,
    );
    view.queryClient.setQueryData(projectListQueryKey(testCompany.id), [testProject, otherProject]);
    const dialog = await openDialog();
    await typeConfirmation(dialog, testProject.name);
    fireEvent.click(within(dialog).getByRole('button', { name: deletion.confirmAction }));
    await waitFor(() => expect(deleteRequests(mock)).toHaveLength(1));

    view.rerender(
      <ProjectProvider user={testUser}>
        <ProjectDeleteSection
          companyId={testCompany.id}
          projectId={otherProject.id}
          projectName={otherProject.name}
          userId={testUser.id}
        />
      </ProjectProvider>,
    );
    const staleDialog = screen.getByRole('dialog');
    await act(async () => {
      gate.resolve();
    });
    await act(async () => {});

    expect(navigation.push).not.toHaveBeenCalled();
    expect(readDeletionFeedback()).toBeNull();
    expect(view.queryClient.getQueryData(projectListQueryKey(testCompany.id))).toEqual([
      testProject,
      otherProject,
    ]);
    expect(within(staleDialog).getByRole('button', { name: deletion.pending })).toBeInTheDocument();
    expect(within(staleDialog).queryByText(deletion.unknownTitle)).toBeNull();
  });

  it.each([
    { status: 403, errorBody: { type: 'forbidden', message: 'Forbidden.' } },
    { status: 401, errorBody: { type: 'unauthenticated', message: 'Unauthenticated.' } },
    { status: 404, errorBody: { type: 'not_found', message: 'Not found.' } },
  ])(
    'revalidates tenancy and session access after a $status delete failure',
    async ({ status, errorBody }) => {
      const { mock, queryClient } = renderDeleteSection({
        deleteProject: { status, body: { error: errorBody } },
      });
      const invalidate = vi.spyOn(queryClient, 'invalidateQueries');
      const dialog = await openDialog();
      await typeConfirmation(dialog, testProject.name);
      await userEvent.click(within(dialog).getByRole('button', { name: deletion.confirmAction }));

      await waitFor(() => expect(deleteRequests(mock)).toHaveLength(1));
      await waitFor(() => expect(invalidate).toHaveBeenCalledWith({ queryKey: sessionQueryKey }));
      expect(invalidate).toHaveBeenCalledWith({ queryKey: companyQueryKey() });
      expect(invalidate).toHaveBeenCalledWith({ queryKey: projectListQueryKey(testCompany.id) });
      expect(readDeletionFeedback()).toBeNull();
    },
  );
});
