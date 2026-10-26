import { expect, test } from '@playwright/test';
import {
  createdProjectPayload,
  demoCompany,
  demoProject,
  demoUser,
  mockAuthApi,
  requestsTo,
  type LoggedRequest,
  type MockCompany,
} from './support';

const createdProjectId = 'prj_01j5demoproject00000000new';

function postsTo(requests: LoggedRequest[], fragment: string): LoggedRequest[] {
  return requestsTo(requests, fragment).filter((request) => request.method === 'POST');
}

test.describe('project creation for admins', () => {
  test('creates a project from the dashboard and activates it', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, { requests, user: demoUser });

    await page.goto('/console/dashboard/');
    await expect(page.getByLabel('Progetto')).toHaveValue(demoProject.id);

    await page.getByRole('link', { name: 'Nuovo progetto' }).click();
    await expect(page).toHaveURL(`/console/projects/new/?company=${demoCompany.id}`);
    await expect(page.getByRole('heading', { name: 'Nuovo progetto' })).toBeVisible();
    await expect(page.getByText('Azienda di destinazione')).toBeVisible();

    await page.getByRole('button', { name: 'Crea progetto' }).click();
    await expect(page.getByText('Inserisci un nome per il progetto.')).toBeVisible();
    expect(postsTo(requests, '/companies/')).toHaveLength(0);

    await page.getByLabel('Descrizione').fill('Avvio operativo');
    await page.getByLabel('Nome del progetto').fill('Progetto Operativo');
    await page.getByRole('button', { name: 'Crea progetto' }).click();

    await expect(page).toHaveURL(
      `/console/dashboard/?company=${demoCompany.id}&project=${createdProjectId}`,
    );
    await expect(page.getByLabel('Progetto')).toHaveValue(createdProjectId);
    const post = postsTo(requests, `/companies/${demoCompany.id}/projects`)[0];
    expect(post?.headers['x-csrf-token']).toBeTruthy();
    expect(post?.headers['authorization']).toBeUndefined();
    expect(post?.body).toEqual({ name: 'Progetto Operativo', description: 'Avvio operativo' });

    await page.reload();
    await expect(page).toHaveURL(
      `/console/dashboard/?company=${demoCompany.id}&project=${createdProjectId}`,
    );
    await expect(page.getByLabel('Progetto')).toHaveValue(createdProjectId);
  });

  test('creates the first project of a company without projects', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, {
      requests,
      user: demoUser,
      management: { companies: [demoCompany], projects: [] },
    });

    await page.goto('/console/dashboard/');
    await expect(page.getByText('Nessun progetto disponibile')).toBeVisible();

    await page.getByRole('button', { name: 'Nuovo progetto' }).click();
    await expect(page).toHaveURL(`/console/projects/new/?company=${demoCompany.id}`);

    await page.getByLabel('Nome del progetto').fill('Progetto Operativo');
    await page.getByRole('button', { name: 'Crea progetto' }).click();

    await expect(page).toHaveURL(
      `/console/dashboard/?company=${demoCompany.id}&project=${createdProjectId}`,
    );
    await expect(page.getByLabel('Progetto')).toHaveValue(createdProjectId);
    const post = postsTo(requests, `/companies/${demoCompany.id}/projects`)[0];
    expect(post?.body).toEqual({ name: 'Progetto Operativo', description: null });
  });

  test('submits the create once despite repeated clicks', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, {
      requests,
      user: demoUser,
      management: {
        createProject: ({ companyId, body }) => ({
          status: 201,
          delayMs: 600,
          body: { data: createdProjectPayload(companyId, body) },
        }),
      },
    });

    await page.goto('/console/dashboard/');
    await expect(page.getByLabel('Progetto')).toHaveValue(demoProject.id);

    await page.getByRole('link', { name: 'Nuovo progetto' }).click();

    await page.getByLabel('Nome del progetto').fill('Progetto Operativo');
    await page.getByRole('button', { name: 'Crea progetto' }).click();
    const pending = page.getByRole('button', { name: 'Creazione in corso…' });
    await expect(pending).toBeDisabled();
    await page.evaluate(() => {
      document.querySelector<HTMLButtonElement>('form button[type="submit"]')?.click();
    });

    await expect(page).toHaveURL(
      `/console/dashboard/?company=${demoCompany.id}&project=${createdProjectId}`,
    );
    expect(postsTo(requests, `/companies/${demoCompany.id}/projects`)).toHaveLength(1);
  });

  test('keeps the draft and shows the server field error on a rejected create', async ({
    page,
  }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, {
      requests,
      user: demoUser,
      management: {
        createProject: () => ({
          status: 422,
          body: {
            error: {
              type: 'validation_error',
              message: 'The given data was invalid.',
              details: { name: ['Nome già presente.'] },
            },
          },
        }),
      },
    });

    await page.goto('/console/projects/new/');

    await page.getByLabel('Nome del progetto').fill('Progetto Duplicato');
    await page.getByLabel('Descrizione').fill('Note retained');
    await page.getByRole('button', { name: 'Crea progetto' }).click();

    await expect(page.getByText('Nome già presente.')).toBeVisible();
    await expect(page).toHaveURL(/\/console\/projects\/new\//);
    await expect(page.getByLabel('Nome del progetto')).toHaveValue('Progetto Duplicato');
    await expect(page.getByLabel('Descrizione')).toHaveValue('Note retained');
    expect(postsTo(requests, '/companies/')).toHaveLength(1);
  });
});

test.describe('project creation on mobile', () => {
  test.use({ viewport: { width: 320, height: 720 } });

  test('keeps the create form usable on a 320px viewport', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, { requests, user: demoUser });

    await page.goto('/console/projects/new/');

    const scrollWidth = await page.evaluate(() => document.documentElement.scrollWidth);
    expect(scrollWidth).toBeLessThanOrEqual(320);
    const nameInput = page.getByLabel('Nome del progetto');
    await expect(nameInput).toBeVisible();
    const nameBox = await nameInput.boundingBox();
    expect(nameBox?.height ?? 0).toBeGreaterThanOrEqual(44);

    await nameInput.fill('Progetto Operativo');
    await page.getByRole('button', { name: 'Crea progetto' }).click();
    await expect(page).toHaveURL(
      `/console/dashboard/?company=${demoCompany.id}&project=${createdProjectId}`,
    );
    await expect(page.getByLabel('Progetto')).toHaveValue(createdProjectId);
  });
});

test.describe('project creation is not offered to members', () => {
  const memberCompany: MockCompany = {
    ...demoCompany,
    role: 'user',
  };

  test('hides the entry points and rejects direct visits', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, {
      requests,
      user: demoUser,
      management: { companies: [memberCompany], projects: [demoProject] },
    });

    await page.goto('/console/dashboard/');
    await expect(page.getByLabel('Progetto')).toHaveValue(demoProject.id);
    await expect(page.getByRole('link', { name: 'Nuovo progetto' })).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Nuovo progetto' })).toHaveCount(0);

    await page.goto('/console/projects/new/');
    await expect(page.getByText('Non puoi creare progetti')).toBeVisible();
    await expect(page.getByLabel('Nome del progetto')).toHaveCount(0);
    expect(postsTo(requests, '/companies/')).toHaveLength(0);
  });
});
