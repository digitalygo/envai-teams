import { expect, test, type Page } from '@playwright/test';
import {
  createdApiKeyPayload,
  demoApiKey,
  demoProject,
  demoUser,
  mockAuthApi,
  requestsTo,
  syntheticE2eToken,
  type LoggedRequest,
  type MockApiKey,
} from './support';

const secondaryProject = {
  ...demoProject,
  id: 'prj_01j6demoproject000000000b',
  name: 'Progetto Beta',
};

const secondaryApiKey: MockApiKey = {
  id: 'key_01j6demoapikey00000000b',
  project_id: secondaryProject.id,
  created_by_user_id: demoUser.id,
  name: 'chiave-beta',
  scopes: ['completions:write'],
  expires_at: '2026-11-22T09:00:00.000000Z',
  revoked_at: null,
  created_at: '2026-10-02T09:00:00.000000Z',
};

function postsTo(requests: LoggedRequest[], fragment: string): LoggedRequest[] {
  return requestsTo(requests, fragment).filter((request) => request.method === 'POST');
}

function deletesTo(requests: LoggedRequest[], fragment: string): LoggedRequest[] {
  return requestsTo(requests, fragment).filter((request) => request.method === 'DELETE');
}

async function openApiKeys(page: Page): Promise<void> {
  await page.goto('/console/api-keys/');
  await expect(page.getByRole('heading', { level: 1, name: 'Chiavi API' })).toBeVisible();
  await expect(page.getByLabel('Progetto')).toHaveValue(demoProject.id);
}

test.describe('api keys management', () => {
  test('lists keys, creates one with a one-time reveal, survives reload and revokes', async ({
    page,
  }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, { requests, user: demoUser, management: { apiKeys: [demoApiKey] } });

    await openApiKeys(page);
    await expect(page.getByText('chiave-demo')).toBeVisible();
    await expect(page.getByText('completions:write').first()).toBeVisible();

    await page.getByLabel('Nome della chiave').fill('chiave-nuova');
    await page.getByLabel('Scadenza').selectOption('1y');
    await page.getByRole('button', { name: 'Crea chiave' }).click();

    const reveal = page.getByLabel('Token della chiave');
    await expect(reveal).toHaveValue(syntheticE2eToken);
    const post = postsTo(requests, '/api-keys')[0];
    expect(post?.headers['x-csrf-token']).toBeTruthy();
    expect(post?.headers['x-envai-project-id']).toBe(demoProject.id);
    expect(post?.headers['authorization']).toBeUndefined();
    expect(post?.body).toEqual({ name: 'chiave-nuova', expires_at: '1y' });

    await expect(page.getByText('chiave-nuova')).toBeVisible();

    await page.getByRole('button', { name: 'Ho copiato il token' }).click();
    await expect(reveal).toHaveCount(0);

    await page.reload();
    await expect(page.getByText('chiave-nuova')).toBeVisible();
    await expect(page.getByText('chiave-demo')).toBeVisible();
    await expect(page.getByText(syntheticE2eToken)).toHaveCount(0);
    await expect(page.getByLabel('Token della chiave')).toHaveCount(0);

    await page.getByRole('button', { name: 'Revoca la chiave chiave-nuova' }).click();
    const dialog = page.getByRole('dialog');
    await expect(dialog).toContainText('Revocare la chiave?');
    await dialog.getByRole('button', { name: 'Revoca chiave' }).click();

    await expect(page.getByText('Revocata')).toBeVisible();
    await expect(page.getByRole('button', { name: 'Revoca la chiave chiave-nuova' })).toHaveCount(
      0,
    );
    const revoked = deletesTo(requests, '/api-keys/')[0];
    expect(revoked?.headers['x-envai-project-id']).toBe(demoProject.id);
    expect(revoked?.url).toContain(
      `/api-keys/${encodeURIComponent('key_01j5demoapikey00000000new')}`,
    );
  });

  test('keeps the token hidden from the page after dismissal and navigates safely', async ({
    page,
  }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, { requests, user: demoUser });

    await openApiKeys(page);
    await expect(page.getByText('Nessuna chiave API nel progetto')).toBeVisible();

    await page.getByLabel('Nome della chiave').fill('chiave-nuova');
    await page.getByRole('button', { name: 'Crea chiave' }).click();
    await expect(page.getByLabel('Token della chiave')).toHaveValue(syntheticE2eToken);

    await page.getByRole('link', { name: 'Panoramica' }).click();
    await expect(page.getByRole('heading', { level: 1, name: 'Panoramica' })).toBeVisible();
    expect(await page.content()).not.toContain(syntheticE2eToken);

    await page.getByRole('link', { name: 'Chiavi API' }).click();
    await expect(page.getByText('chiave-nuova')).toBeVisible();
    await expect(page.getByLabel('Token della chiave')).toHaveCount(0);
    await expect(page.getByText(syntheticE2eToken)).toHaveCount(0);
  });

  test('clears the reveal and switches the list when the project scope changes', async ({
    page,
  }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, {
      requests,
      user: demoUser,
      management: {
        projects: [demoProject, secondaryProject],
        apiKeys: [demoApiKey, secondaryApiKey],
      },
    });

    await openApiKeys(page);
    await expect(page.getByText('chiave-demo')).toBeVisible();

    await page.getByLabel('Nome della chiave').fill('chiave-effimera');
    await page.getByRole('button', { name: 'Crea chiave' }).click();
    await expect(page.getByLabel('Token della chiave')).toHaveValue(syntheticE2eToken);

    await page.getByLabel('Progetto').selectOption(secondaryProject.id);
    await expect(page.getByLabel('Progetto')).toHaveValue(secondaryProject.id);
    await expect(page.getByText('chiave-beta')).toBeVisible();
    await expect(page.getByText('chiave-demo')).toHaveCount(0);
    await expect(page.getByLabel('Token della chiave')).toHaveCount(0);
    await expect(page.getByText('chiave-effimera')).toHaveCount(0);

    const listCalls = requestsTo(requests, '/api-keys').filter(
      (request) => request.method === 'GET',
    );
    expect(
      listCalls.some((request) => request.headers['x-envai-project-id'] === secondaryProject.id),
    ).toBe(true);
    expect(
      listCalls.some((request) => request.headers['x-envai-project-id'] === demoProject.id),
    ).toBe(true);
  });

  test('keeps the create draft and shows the server rejection', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, {
      requests,
      user: demoUser,
      management: {
        createApiKey: () => ({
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

    await openApiKeys(page);
    await page.getByLabel('Nome della chiave').fill('duplicata');
    await page.getByRole('button', { name: 'Crea chiave' }).click();

    await expect(page.getByText('Nome già presente.')).toBeVisible();
    await expect(page.getByLabel('Nome della chiave')).toHaveValue('duplicata');
    await expect(page.getByLabel('Token della chiave')).toHaveCount(0);
    expect(postsTo(requests, '/api-keys')).toHaveLength(1);
  });

  test('reports a failing revoke without marking the key revoked', async ({ page }) => {
    await mockAuthApi(page, {
      requests: [],
      user: demoUser,
      management: {
        apiKeys: [demoApiKey],
        revokeApiKey: {
          status: 503,
          body: { error: { type: 'service_unavailable', message: 'redis down' } },
        },
      },
    });

    await openApiKeys(page);
    await page.getByRole('button', { name: 'Revoca la chiave chiave-demo' }).click();
    await page.getByRole('dialog').getByRole('button', { name: 'Revoca chiave' }).click();

    await expect(page.getByText('Servizio non disponibile')).toBeVisible();
    await expect(page.getByText('Attiva')).toBeVisible();
    await expect(page.getByText('Revocata')).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Revoca la chiave chiave-demo' })).toBeVisible();
  });

  test('responds to a create with a body that mirrors the request metadata', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, {
      requests,
      user: demoUser,
      management: {
        apiKeys: [],
        createApiKey: ({ body }) => ({
          status: 201,
          body: { data: createdApiKeyPayload(demoProject.id, body) },
        }),
      },
    });

    await openApiKeys(page);
    await page.getByLabel('Nome della chiave').fill('senza-scadenza');
    await page.getByLabel('Scadenza').selectOption('never');
    await page.getByRole('button', { name: 'Crea chiave' }).click();

    await expect(page.getByLabel('Token della chiave')).toHaveValue(syntheticE2eToken);
    await expect(page.getByText('senza-scadenza')).toBeVisible();
    await expect(page.getByText('Mai')).toBeVisible();
  });
});

test.describe('api keys on mobile', () => {
  test.use({ viewport: { width: 320, height: 720 } });

  test('the api keys page reflows without horizontal scrolling and keeps revoke reachable', async ({
    page,
  }) => {
    await mockAuthApi(page, {
      requests: [],
      user: demoUser,
      management: { apiKeys: [demoApiKey] },
    });

    await openApiKeys(page);

    const scrollWidth = await page.evaluate(() => document.documentElement.scrollWidth);
    expect(scrollWidth).toBeLessThanOrEqual(320);
    await expect(page.getByText('chiave-demo')).toBeVisible();
    const revoke = page.getByRole('button', { name: 'Revoca la chiave chiave-demo' });
    await expect(revoke).toBeVisible();
    const box = await revoke.boundingBox();
    expect(box?.height ?? 0).toBeGreaterThanOrEqual(36);

    await page.getByLabel('Nome della chiave').fill('mobile');
    await page.getByLabel('Scadenza').selectOption('30d');
    await page.getByRole('button', { name: 'Crea chiave' }).click();
    await expect(page.getByLabel('Token della chiave')).toHaveValue(syntheticE2eToken);
    const tokenFontSize = await page
      .getByLabel('Token della chiave')
      .evaluate((element) => window.getComputedStyle(element).fontSize);
    expect(tokenFontSize).toBe('16px');
    const scrollAfterCreate = await page.evaluate(() => document.documentElement.scrollWidth);
    expect(scrollAfterCreate).toBeLessThanOrEqual(320);
  });
});
