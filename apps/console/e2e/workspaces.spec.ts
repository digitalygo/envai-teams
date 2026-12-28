import { expect, test } from '@playwright/test';
import {
  appAlert,
  demoCompany,
  demoProject,
  demoUser,
  mockAuthApi,
  type LoggedRequest,
  type MockWorkspace,
} from './support';

type WorkspaceFixture = MockWorkspace & {
  project_id: string;
  created_by_user_id: string;
};

const workspace: WorkspaceFixture = {
  id: 'wsp_01j5abcdefghjkmnpqrstvwxyz',
  name: 'Workspace iniziale',
  metadata: { description: 'Descrizione iniziale', retained: 'keep' },
  project_id: demoProject.id,
  created_by_user_id: demoUser.id,
  created_at: '2026-10-22T10:00:00Z',
  updated_at: '2026-10-22T10:00:00Z',
};

test.describe('workspace management', () => {
  test('creates and edits a workspace with project-scoped API requests', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    let workspaces: MockWorkspace[] = [workspace];
    const createdWorkspace: MockWorkspace = {
      ...workspace,
      id: 'wsp_01j6abcdefghjkmnpqrstvwxyz',
      name: 'Workspace nuovo',
      metadata: { description: 'Note condivise' },
    };
    await mockAuthApi(page, { requests, user: demoUser });
    await page.route(/\/api\/v1\/workspaces(?:\/[^/?]+)?$/, async (route) => {
      const request = route.request();
      const path = new URL(request.url()).pathname;
      if (request.method() === 'GET' && path === '/api/v1/workspaces') {
        await route.fulfill({
          status: 200,
          contentType: 'application/json',
          body: JSON.stringify({ data: workspaces }),
        });
        return;
      }
      if (request.method() === 'POST' && path === '/api/v1/workspaces') {
        const body = request.postDataJSON() as Record<string, unknown>;
        workspaces = [...workspaces, createdWorkspace];
        requests.push({
          method: request.method(),
          url: request.url(),
          headers: request.headers(),
          body,
        });
        await route.fulfill({
          status: 201,
          contentType: 'application/json',
          body: JSON.stringify({ data: createdWorkspace }),
        });
        return;
      }
      if (request.method() === 'GET' && path.endsWith(`/${createdWorkspace.id}`)) {
        await route.fulfill({
          status: 200,
          contentType: 'application/json',
          body: JSON.stringify({ data: createdWorkspace }),
        });
        return;
      }
      if (request.method() === 'GET' && path.endsWith(`/${workspace.id}`)) {
        await route.fulfill({
          status: 200,
          contentType: 'application/json',
          body: JSON.stringify({ data: workspace }),
        });
        return;
      }
      if (request.method() === 'PUT' && path.endsWith(`/${createdWorkspace.id}`)) {
        const body = request.postDataJSON() as Record<string, unknown>;
        requests.push({
          method: request.method(),
          url: request.url(),
          headers: request.headers(),
          body,
        });
        const updated: MockWorkspace = {
          ...createdWorkspace,
          name: String(body.name),
          metadata: body.metadata as Record<string, unknown>,
        };
        workspaces = workspaces.map((item) => (item.id === updated.id ? updated : item));
        await route.fulfill({
          status: 200,
          contentType: 'application/json',
          body: JSON.stringify({ data: updated }),
        });
        return;
      }
      await route.fulfill({
        status: 404,
        contentType: 'application/json',
        body: JSON.stringify({ error: { type: 'not_found' } }),
      });
    });
    await page.route(/\/api\/v1\/workspaces\/[^/]+\/files(?:\?.*)?$/, async (route) => {
      const url = new URL(route.request().url());
      const requestedPath = url.searchParams.get('path') ?? '/';
      if (route.request().method() === 'GET' && requestedPath === '/') {
        await route.fulfill({
          status: 200,
          contentType: 'application/json',
          body: JSON.stringify({
            data: {
              path: '',
              name: '',
              type: 'directory',
              size: 0,
              modified_at: null,
              mime_type: null,
              entries: [],
            },
          }),
        });
        return;
      }
      await route.fulfill({
        status: 404,
        contentType: 'application/json',
        body: JSON.stringify({ error: { type: 'not_found' } }),
      });
    });

    await page.goto(
      `/console/workspace/?company=${demoCompany.id}&project=${demoProject.id}&workspace=${workspace.id}&path=%2F`,
    );
    await expect(page.getByRole('heading', { level: 1, name: 'Workspace' })).toBeVisible();
    await page.getByRole('button', { name: 'Crea workspace', exact: true }).click();
    const createForm = page.locator('#workspace-create');
    await createForm.getByLabel('Nome', { exact: true }).fill('Workspace nuovo');
    await createForm.getByLabel('Descrizione', { exact: true }).fill('Note condivise');
    await createForm.getByRole('button', { name: 'Crea workspace', exact: true }).click();

    await expect(page).toHaveURL(/workspace=.*wsp_01j6abcdefghjkmnpqrstvwxyz/);
    await expect(page.locator('[data-save-outcome=success]')).toHaveText(/Workspace creato/);
    const editForm = page.locator('#workspace-edit');
    await editForm.getByLabel('Nome', { exact: true }).fill('Workspace aggiornato');
    await editForm.getByLabel('Descrizione', { exact: true }).fill('Descrizione aggiornata');
    await editForm.getByRole('button', { name: 'Salva modifiche', exact: true }).click();
    await expect(page.locator('[data-save-outcome=success]')).toHaveText(/Modifiche salvate/);

    const createRequest = requests.find(
      (request) => request.method === 'POST' && request.url.endsWith('/workspaces'),
    );
    const updateRequest = requests.find((request) => request.method === 'PUT');
    expect(createRequest?.headers['x-envai-project-id']).toBe(demoProject.id);
    expect(createRequest?.headers['x-csrf-token']).toBeDefined();
    expect(createRequest?.body).toEqual({
      name: 'Workspace nuovo',
      metadata: { description: 'Note condivise' },
    });
    expect(createRequest?.body).not.toHaveProperty('project_id');
    expect(createRequest?.body).not.toHaveProperty('created_by_user_id');
    expect(updateRequest?.headers['x-envai-project-id']).toBe(demoProject.id);
    expect(updateRequest?.body).toEqual({
      name: 'Workspace aggiornato',
      metadata: { description: 'Descrizione aggiornata' },
    });
  });

  test('rejects a workspace ID outside the scoped list without requesting its files', async ({
    page,
  }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, { requests, user: demoUser });
    await page.route('**/api/v1/workspaces', async (route) => {
      requests.push({
        method: route.request().method(),
        url: route.request().url(),
        headers: route.request().headers(),
        body: null,
      });
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({ data: [workspace] }),
      });
    });
    await page.route('**/api/v1/workspaces/*/files**', async (route) => {
      requests.push({
        method: route.request().method(),
        url: route.request().url(),
        headers: route.request().headers(),
        body: null,
      });
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({ data: {} }),
      });
    });

    await page.goto(
      `/console/workspace/?company=${demoCompany.id}&project=${demoProject.id}&workspace=wsp_from_another_project&path=%2F`,
    );

    await expect(appAlert(page)).toContainText(
      'Questo workspace non è disponibile nel progetto selezionato.',
    );
    expect(requests.some((request) => request.url.includes('/files'))).toBe(false);
  });
});
