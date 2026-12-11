import { act, fireEvent, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import settingsMessages from '../../messages/it/settings.json';
import commonMessages from '../../messages/it/common.json';
import { ProjectMetadataSection } from '@/components/settings/project-settings/project-metadata-section';
import { sessionQueryKey } from '@/lib/auth/hooks';
import { projectMetadataQueryKey } from '@/lib/project-settings/service';
import { confirmNavigationLeave } from '@/lib/tenancy/navigation-guard';
import { companyQueryKey, projectListQueryKey } from '@/lib/tenancy/query-keys';
import type { Project } from '@/lib/tenancy/schemas';
import { renderWithProviders, testCompany, testProject } from '../helpers';
import {
  createDeferred,
  createProjectSettingsMockApi,
  fixtureProjectResource,
  projectCrudRequests,
  walletOrKeyRequests,
  type ProjectSettingsMock,
  type ProjectSettingsMockOptions,
} from './fixtures';

const metadata = settingsMessages.project.metadata;

const otherProject: Project = {
  ...testProject,
  id: 'prj_01j6abcdefghjkmnpqrstvwxyz',
  name: 'Progetto Beta',
};

function renderSection(
  options: ProjectSettingsMockOptions = {},
  canManage = true,
): { mock: ProjectSettingsMock } & ReturnType<typeof renderWithProviders> {
  const mock = createProjectSettingsMockApi(options);
  const result = renderWithProviders(
    <ProjectMetadataSection
      companyId={testCompany.id}
      projectId={testProject.id}
      userId="usr_01j5abcdefghjkmnpqrstvwxyz"
      canManage={canManage}
    />,
  );
  result.queryClient.setQueryData<Project[]>(projectListQueryKey(testCompany.id), [testProject]);
  return { mock, ...result };
}

function putRequests(mock: ProjectSettingsMock) {
  return projectCrudRequests(mock.requests).filter((request) => request.method === 'put');
}

beforeEach(() => {
  vi.clearAllMocks();
});

afterEach(() => {
  vi.restoreAllMocks();
});

describe('project metadata section', () => {
  it('loads the authoritative project metadata for the selected scope', async () => {
    const { mock } = renderSection();

    expect(await screen.findByLabelText(metadata.nameLabel)).toHaveValue(testProject.name);
    expect(screen.getByLabelText(metadata.descriptionLabel)).toHaveValue(testProject.description);
    expect(
      projectCrudRequests(mock.requests).filter((request) => request.method === 'get'),
    ).toHaveLength(1);
    expect(walletOrKeyRequests(mock.requests)).toHaveLength(0);
  });

  it('saves the name and description and updates the project list cache', async () => {
    const { mock, queryClient } = renderSection();
    const name = await screen.findByLabelText(metadata.nameLabel);

    fireEvent.change(name, { target: { value: 'Progetto aggiornato' } });
    fireEvent.change(screen.getByLabelText(metadata.descriptionLabel), {
      target: { value: 'Descrizione nuova' },
    });
    await userEvent.click(screen.getByRole('button', { name: metadata.saveAction }));

    expect(await screen.findByText(metadata.saved)).toBeInTheDocument();
    const puts = putRequests(mock);
    expect(puts).toHaveLength(1);
    expect(puts[0]!.data).toEqual({
      name: 'Progetto aggiornato',
      description: 'Descrizione nuova',
    });
    await waitFor(() =>
      expect(queryClient.getQueryData(projectListQueryKey(testCompany.id))).toEqual([
        {
          ...testProject,
          name: 'Progetto aggiornato',
          description: 'Descrizione nuova',
          updated_at: '2026-11-05T12:00:00.000000Z',
        },
      ]),
    );
  });

  it('sends an emptied description as null', async () => {
    const { mock } = renderSection();
    const description = await screen.findByLabelText(metadata.descriptionLabel);

    fireEvent.change(description, { target: { value: '' } });
    await userEvent.click(screen.getByRole('button', { name: metadata.saveAction }));

    await screen.findByText(metadata.saved);
    expect(putRequests(mock)[0]!.data).toEqual({
      name: testProject.name,
      description: null,
    });
  });

  it('counts unicode code points for name and description limits', async () => {
    const { mock } = renderSection();
    const name = await screen.findByLabelText(metadata.nameLabel);
    const description = screen.getByLabelText(metadata.descriptionLabel);

    fireEvent.change(name, { target: { value: '😀'.repeat(255) } });
    fireEvent.change(description, { target: { value: '😀'.repeat(2501) } });
    await userEvent.click(screen.getByRole('button', { name: metadata.saveAction }));

    await screen.findByText(metadata.saved);
    expect('😀'.repeat(255).length).toBe(510);
    expect('😀'.repeat(2501).length).toBe(5002);
    expect(putRequests(mock)).toHaveLength(1);

    fireEvent.change(name, { target: { value: '😀'.repeat(256) } });
    await userEvent.click(screen.getByRole('button', { name: metadata.saveAction }));
    expect(await screen.findByText(metadata.errors.nameTooLong)).toBeInTheDocument();
    expect(putRequests(mock)).toHaveLength(1);
  });

  it('requires a name and blocks the save', async () => {
    const { mock } = renderSection();
    const name = await screen.findByLabelText(metadata.nameLabel);

    fireEvent.change(name, { target: { value: '   ' } });
    await userEvent.click(screen.getByRole('button', { name: metadata.saveAction }));

    expect(await screen.findByText(metadata.errors.nameRequired)).toBeInTheDocument();
    expect(screen.getByText(metadata.errors.summary)).toHaveAttribute('role', 'alert');
    expect(putRequests(mock)).toHaveLength(0);
  });

  it('rejects a too long description before any request', async () => {
    const { mock } = renderSection();
    await screen.findByLabelText(metadata.nameLabel);

    fireEvent.change(screen.getByLabelText(metadata.descriptionLabel), {
      target: { value: 'a'.repeat(5001) },
    });
    await userEvent.click(screen.getByRole('button', { name: metadata.saveAction }));

    expect(await screen.findByText(metadata.errors.descriptionTooLong)).toBeInTheDocument();
    expect(putRequests(mock)).toHaveLength(0);
  });

  it('keeps the draft and shows server field errors on a failed save', async () => {
    const { mock } = renderSection({
      updateProject: {
        status: 422,
        body: {
          error: {
            type: 'validation_error',
            message: 'Invalid.',
            details: { name: ['Il nome è già in uso.'] },
          },
        },
      },
    });
    const name = await screen.findByLabelText(metadata.nameLabel);

    fireEvent.change(name, { target: { value: 'Nome ripetuto' } });
    await userEvent.click(screen.getByRole('button', { name: metadata.saveAction }));

    expect(await screen.findByText('Il nome è già in uso.')).toBeInTheDocument();
    expect(name).toHaveValue('Nome ripetuto');
    expect(putRequests(mock)).toHaveLength(1);
  });

  it('explains permission errors without touching the draft', async () => {
    const { mock } = renderSection({
      updateProject: {
        status: 403,
        body: { error: { type: 'forbidden', message: 'Forbidden.' } },
      },
    });
    const name = await screen.findByLabelText(metadata.nameLabel);

    fireEvent.change(name, { target: { value: 'Progetto segreto' } });
    await userEvent.click(screen.getByRole('button', { name: metadata.saveAction }));

    expect(await screen.findByText(metadata.errors.forbidden)).toBeInTheDocument();
    expect(name).toHaveValue('Progetto segreto');
    expect(putRequests(mock)).toHaveLength(1);
  });

  it('never retries a failed save automatically and keeps manual retry available', async () => {
    const { mock } = renderSection({
      updateProject: {
        status: 500,
        body: { error: { type: 'server_error', message: 'Down.' } },
      },
    });
    const name = await screen.findByLabelText(metadata.nameLabel);

    fireEvent.change(name, { target: { value: 'Progetto riprovato' } });
    await userEvent.click(screen.getByRole('button', { name: metadata.saveAction }));

    expect(await screen.findByText(commonMessages.errors.server)).toBeInTheDocument();
    await new Promise((resolve) => setTimeout(resolve, 30));
    expect(putRequests(mock)).toHaveLength(1);
    expect(screen.getByRole('button', { name: metadata.saveAction })).toBeEnabled();

    await userEvent.click(screen.getByRole('button', { name: metadata.saveAction }));
    await waitFor(() => expect(putRequests(mock)).toHaveLength(2));
  });

  it('reports network failures without claiming a save', async () => {
    renderSection({
      updateProject: { status: 0 },
    });
    const name = await screen.findByLabelText(metadata.nameLabel);

    fireEvent.change(name, { target: { value: 'Progetto offline' } });
    await userEvent.click(screen.getByRole('button', { name: metadata.saveAction }));

    expect(await screen.findByText(commonMessages.errors.network)).toBeInTheDocument();
    expect(screen.queryByText(metadata.saved)).toBeNull();
  });

  it('restores the snapshot on cancel and guards a dirty draft while navigating', async () => {
    const confirmSpy = vi.spyOn(window, 'confirm').mockReturnValue(false);
    renderSection();
    const name = await screen.findByLabelText(metadata.nameLabel);

    fireEvent.change(name, { target: { value: 'Bozza non salvata' } });
    expect(confirmNavigationLeave()).toBe(false);
    expect(confirmSpy).toHaveBeenCalledWith(metadata.leaveWarning);

    await userEvent.click(screen.getByRole('button', { name: metadata.cancelAction }));
    expect(name).toHaveValue(testProject.name);
    expect(confirmNavigationLeave()).toBe(true);
    confirmSpy.mockRestore();
  });

  it('shows a load failure as an explicit error state with retry', async () => {
    renderSection({
      project: {
        status: 404,
        body: { error: { type: 'not_found', message: 'Not found.' } },
      },
    });

    expect(await screen.findByText(commonMessages.errors.notFound)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: commonMessages.actions.retry })).toBeInTheDocument();
  });

  it('rejects a stale response from another company without editing it', async () => {
    renderSection({
      project: fixtureProjectResource({
        company_id: 'cmp_altra',
        name: 'Progetto di un altra azienda',
      }),
    });

    expect(await screen.findByText(commonMessages.errors.server)).toBeInTheDocument();
    expect(screen.queryByLabelText(metadata.nameLabel)).toBeNull();
  });

  it('shows general data read-only for assigned users without save controls', async () => {
    const { mock } = renderSection({}, false);

    expect(await screen.findByText(testProject.name)).toBeInTheDocument();
    expect(screen.getByText(testProject.description ?? '')).toBeInTheDocument();
    expect(screen.getByText(metadata.readOnlyNote)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: metadata.saveAction })).toBeNull();
    expect(screen.queryByRole('button', { name: metadata.cancelAction })).toBeNull();
    expect(screen.queryByLabelText(metadata.nameLabel)).toBeNull();
    expect(projectCrudRequests(mock.requests).map((request) => request.method)).toEqual(['get']);
    expect(walletOrKeyRequests(mock.requests)).toHaveLength(0);
  });

  it.each([
    { status: 403, errorBody: { type: 'forbidden', message: 'Forbidden.' } },
    { status: 401, errorBody: { type: 'unauthenticated', message: 'Unauthenticated.' } },
    { status: 404, errorBody: { type: 'not_found', message: 'Not found.' } },
  ])(
    'preserves the draft and revalidates tenancy and session access after a $status save failure',
    async ({ status, errorBody }) => {
      const { mock, queryClient } = renderSection({
        updateProject: { status, body: { error: errorBody } },
      });
      const invalidate = vi.spyOn(queryClient, 'invalidateQueries');
      const name = await screen.findByLabelText(metadata.nameLabel);

      fireEvent.change(name, { target: { value: 'Progetto segreto' } });
      await userEvent.click(screen.getByRole('button', { name: metadata.saveAction }));

      await waitFor(() => expect(putRequests(mock)).toHaveLength(1));
      await waitFor(() => expect(invalidate).toHaveBeenCalledWith({ queryKey: sessionQueryKey }));
      expect(invalidate).toHaveBeenCalledWith({ queryKey: companyQueryKey() });
      expect(invalidate).toHaveBeenCalledWith({ queryKey: projectListQueryKey(testCompany.id) });
      expect(name).toHaveValue('Progetto segreto');
    },
  );

  it('ignores a deferred save response that resolves after unmount', async () => {
    const gate = createDeferred<void>();
    const { mock, queryClient, unmount } = renderSection({
      updateProject: {
        status: 200,
        body: {
          data: fixtureProjectResource({
            name: 'Progetto aggiornato',
            description: 'Descrizione nuova',
            updated_at: '2026-11-05T12:00:00.000000Z',
          }),
        },
        defer: gate.promise,
      },
    });
    const name = await screen.findByLabelText(metadata.nameLabel);

    fireEvent.change(name, { target: { value: 'Progetto aggiornato' } });
    fireEvent.change(screen.getByLabelText(metadata.descriptionLabel), {
      target: { value: 'Descrizione nuova' },
    });
    await userEvent.click(screen.getByRole('button', { name: metadata.saveAction }));
    expect(putRequests(mock)).toHaveLength(1);
    unmount();

    await act(async () => {
      gate.resolve();
    });
    await act(async () => {});

    expect(queryClient.getQueryData(projectListQueryKey(testCompany.id))).toEqual([testProject]);
    expect(
      queryClient.getQueryData(
        projectMetadataQueryKey({ companyId: testCompany.id, projectId: testProject.id }),
      ),
    ).toEqual(fixtureProjectResource());
  });

  it('ignores a deferred save response that resolves after a scope identity change', async () => {
    const gate = createDeferred<void>();
    const mock = createProjectSettingsMockApi({
      updateProject: {
        status: 200,
        body: {
          data: fixtureProjectResource({
            name: 'Progetto aggiornato',
            description: null,
            updated_at: '2026-11-05T12:00:00.000000Z',
          }),
        },
        defer: gate.promise,
      },
    });
    const view = renderWithProviders(
      <ProjectMetadataSection
        companyId={testCompany.id}
        projectId={testProject.id}
        userId="usr_01j5abcdefghjkmnpqrstvwxyz"
        canManage
      />,
    );
    view.queryClient.setQueryData<Project[]>(projectListQueryKey(testCompany.id), [
      testProject,
      otherProject,
    ]);
    const name = await screen.findByLabelText(metadata.nameLabel);

    fireEvent.change(name, { target: { value: 'Progetto aggiornato' } });
    await userEvent.click(screen.getByRole('button', { name: metadata.saveAction }));
    expect(projectCrudRequests(mock.requests).filter((r) => r.method === 'put')).toHaveLength(1);

    view.rerender(
      <ProjectMetadataSection
        companyId={testCompany.id}
        projectId={otherProject.id}
        userId="usr_01j5abcdefghjkmnpqrstvwxyz"
        canManage
      />,
    );
    await act(async () => {
      gate.resolve();
    });
    await act(async () => {});

    expect(view.queryClient.getQueryData(projectListQueryKey(testCompany.id))).toEqual([
      testProject,
      otherProject,
    ]);
    expect(screen.queryByText(metadata.saved)).toBeNull();
  });
});
