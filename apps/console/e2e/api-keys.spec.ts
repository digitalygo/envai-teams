import { expect, test, type Page } from '@playwright/test';
import {
  createdApiKeyPayload,
  demoApiKey,
  demoCompany,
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
  expires_at: null,
  revoked_at: null,
  created_at: '2026-10-02T09:00:00.000000Z',
};

const secondApiKey: MockApiKey = {
  id: 'key_01j5demoapikey0000000second',
  project_id: demoProject.id,
  created_by_user_id: demoUser.id,
  name: 'chiave-seconda',
  scopes: ['completions:write'],
  expires_at: null,
  revoked_at: null,
  created_at: '2026-10-03T09:00:00.000000Z',
};

function spendLimitEnvelope(keyId: string, canManage = true) {
  return {
    data: {
      scope: 'api_key',
      scope_id: keyId,
      project_id: demoProject.id,
      api_key_id: keyId,
      amount: '25.000000000000',
      reset: null,
      period: null,
      can_manage: canManage,
    },
  };
}

async function stubKeySpendLimits(page: Page, requests: LoggedRequest[]): Promise<void> {
  await page.route(/\/api\/v1\/api-keys\/[^/]+\/spend-limit$/, async (route) => {
    requests.push({
      method: route.request().method(),
      url: route.request().url(),
      headers: route.request().headers(),
      body: route.request().postDataJSON() ?? null,
    });
    const keyId = decodeURIComponent(
      /\/api\/v1\/api-keys\/([^/]+)\/spend-limit$/.exec(route.request().url())?.[1] ?? '',
    );
    await route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify(spendLimitEnvelope(keyId)),
    });
  });
}

function postsTo(requests: LoggedRequest[], fragment: string): LoggedRequest[] {
  return requestsTo(requests, fragment).filter((request) => request.method === 'POST');
}

function deletesTo(requests: LoggedRequest[], fragment: string): LoggedRequest[] {
  return requestsTo(requests, fragment).filter((request) => request.method === 'DELETE');
}

async function openApiKeys(page: Page): Promise<void> {
  await page.goto('/console/api-keys/');
  await expect(page.getByRole('heading', { level: 1, name: 'Chiavi API' })).toBeVisible();
  await expect(page.getByRole('combobox', { name: /Progetto/ })).toHaveValue(demoProject.id);
}

function createDialog(page: Page) {
  return page.getByRole('dialog', { name: 'Crea una nuova chiave' });
}

async function openCreateDialog(page: Page): Promise<void> {
  await page.getByRole('button', { name: 'Crea chiave', exact: true }).click();
  await expect(createDialog(page)).toBeVisible();
}

async function submitCreate(page: Page): Promise<void> {
  const expiry = page.getByLabel('Scadenza');
  if ((await expiry.inputValue()) === '') await expiry.selectOption('30d');
  await createDialog(page).getByRole('button', { name: 'Crea e mostra il token' }).click();
}

test.describe('api keys management', () => {
  test('lists keys, creates one with a one-time reveal, survives reload and revokes', async ({
    page,
  }) => {
    await page.clock.setFixedTime(new Date('2026-10-24T09:00:00.000Z'));
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, { requests, user: demoUser, management: { apiKeys: [demoApiKey] } });

    await openApiKeys(page);
    await expect(page.getByText('chiave-demo')).toBeVisible();
    await expect(page.getByText('Ambito', { exact: true })).toHaveCount(0);
    await expect(page.getByText('completions:write', { exact: true })).toHaveCount(0);

    await openCreateDialog(page);
    await page.getByLabel('Nome della chiave').fill('chiave-nuova');
    await page.getByLabel('Scadenza').selectOption('1y');
    await submitCreate(page);

    const reveal = page.getByLabel('Token della chiave');
    await expect(reveal).toHaveValue(syntheticE2eToken);
    await expect(reveal).toHaveCount(1);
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

    await expect(dialog).toHaveCount(0);
    await expect(page.getByText('chiave-nuova', { exact: true })).toHaveCount(0);
    await page.getByRole('switch', { name: 'Mostra revocate e scadute' }).click();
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

  test('shows all 11 keys on demand and places the edit icon beside the state', async ({
    page,
  }) => {
    await page.setViewportSize({ width: 1356, height: 849 });
    const requests: LoggedRequest[] = [];
    const apiKeys = Array.from({ length: 11 }, (_, index) => ({
      ...demoApiKey,
      id: `key_01j5demoapikey000000${String(index).padStart(3, '0')}`,
      name: `chiave ${index + 1}`,
      revoked_at: index >= 6 && index < 10 ? '2026-10-04T09:00:00Z' : null,
      expires_at: index === 10 ? '2026-10-05T09:00:00Z' : null,
    }));
    await mockAuthApi(page, { requests, user: demoUser, management: { apiKeys } });
    await stubKeySpendLimits(page, requests);
    await openApiKeys(page);

    const list = page.getByRole('list', { name: 'Chiavi API del progetto' });
    const toggle = page.getByRole('switch', { name: 'Mostra revocate e scadute' });
    await expect(toggle).not.toBeChecked();
    await expect(list.getByRole('listitem')).toHaveCount(6);
    await expect(page.getByText('6 chiavi', { exact: true })).toBeVisible();
    await expect(list.getByText('Revocata')).toHaveCount(0);
    await expect(list.getByText('Scaduta')).toHaveCount(0);

    const card = list
      .getByRole('listitem')
      .filter({ has: page.getByText('chiave 1', { exact: true }) });
    const edit = card.getByRole('button', { name: 'Limite di spesa della chiave chiave 1' });
    const state = card.getByText('Attiva', { exact: true });
    await expect(edit).toHaveText('');
    await expect(edit.locator('svg')).toBeVisible();
    const stateBox = (await state.boundingBox())!;
    const editBox = (await edit.boundingBox())!;
    expect(editBox.x).toBeGreaterThanOrEqual(stateBox.x + stateBox.width);
    expect(
      Math.abs(editBox.y + editBox.height / 2 - stateBox.y - stateBox.height / 2),
    ).toBeLessThan(2);
    await edit.click();
    await expect(page.getByRole('dialog', { name: 'Limite di spesa' })).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(edit).toBeFocused();

    await toggle.focus();
    await toggle.press('Space');
    await expect(toggle).toBeChecked();
    await expect(list.getByRole('listitem')).toHaveCount(11);
    await expect(page.getByText('11 chiavi', { exact: true })).toBeVisible();
    await expect(list.getByText('Revocata')).toHaveCount(4);
    await expect(list.getByText('Scaduta')).toHaveCount(1);
    await list.getByText('chiave 11', { exact: true }).scrollIntoViewIfNeeded();
    await expect(list.getByText('chiave 11', { exact: true })).toBeInViewport();

    await page.reload();
    await expect(toggle).not.toBeChecked();
    await expect(list.getByRole('listitem')).toHaveCount(6);
  });

  test('keeps the token hidden from the page after dismissal and navigates safely', async ({
    page,
  }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, { requests, user: demoUser });

    await openApiKeys(page);
    await expect(page.getByText('Nessuna chiave API nel progetto')).toBeVisible();

    await openCreateDialog(page);
    await page.getByLabel('Nome della chiave').fill('chiave-nuova');
    await submitCreate(page);
    await expect(page.getByLabel('Token della chiave')).toHaveValue(syntheticE2eToken);
    await expect(page.getByLabel('Token della chiave')).toHaveCount(1);

    await page.keyboard.press('Escape');
    await expect(page.getByLabel('Token della chiave')).toHaveCount(0);
    expect(await page.content()).not.toContain(syntheticE2eToken);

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

    await openCreateDialog(page);
    await page.getByLabel('Nome della chiave').fill('chiave-effimera');
    await submitCreate(page);
    await expect(page.getByLabel('Token della chiave')).toHaveValue(syntheticE2eToken);

    await page.keyboard.press('Escape');
    await expect(page.getByLabel('Token della chiave')).toHaveCount(0);

    await page.getByRole('combobox', { name: /Progetto/ }).selectOption(secondaryProject.id);
    await expect(page.getByRole('combobox', { name: /Progetto/ })).toHaveValue(secondaryProject.id);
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
    await openCreateDialog(page);
    await page.getByLabel('Nome della chiave').fill('duplicata');
    await submitCreate(page);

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
    await openCreateDialog(page);
    await page.getByLabel('Nome della chiave').fill('senza-scadenza');
    await page.getByLabel('Scadenza').selectOption('never');
    await submitCreate(page);

    await expect(page.getByLabel('Token della chiave')).toHaveValue(syntheticE2eToken);
    await expect(page.getByText('senza-scadenza')).toBeVisible();
    await expect(page.getByText('Mai')).toBeVisible();
  });

  test('offers the one-hour preset and sends it in the create body', async ({ page }) => {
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
    await openCreateDialog(page);
    await expect(page.getByLabel('Scadenza')).toHaveValue('');
    await expect(page.getByRole('option', { name: 'Seleziona scadenza' })).toBeDisabled();
    await expect(page.getByRole('option', { name: '180 giorni', exact: true })).toHaveCount(1);
    await page.getByLabel('Nome della chiave').fill('chiave-oraria');
    await page.getByLabel('Scadenza').selectOption('1h');
    await submitCreate(page);

    await expect(page.getByLabel('Token della chiave')).toHaveValue(syntheticE2eToken);
    const post = postsTo(requests, '/api-keys')[0];
    expect(post?.body).toEqual({ name: 'chiave-oraria', expires_at: '1h' });
  });
});

test.describe('api key limits', () => {
  test('creates a key with an explicit zero limit and sends the spend_limit object', async ({
    page,
  }) => {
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
    await openCreateDialog(page);
    await expect(
      createDialog(page).getByRole('group', { name: 'Limite della chiave' }),
    ).toBeVisible();
    await page.getByLabel('Nome della chiave').fill('chiave-zero');
    await page.getByLabel('Tetto di spesa (EUR)').fill('0');
    await submitCreate(page);

    await expect(page.getByLabel('Token della chiave')).toHaveValue(syntheticE2eToken);
    const post = postsTo(requests, '/api-keys')[0];
    expect(post?.body).toEqual({
      name: 'chiave-zero',
      expires_at: '30d',
      spend_limit: { amount: '0.000000000000', reset: null },
    });
  });

  test('blocks an invalid initial limit without posting', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, { requests, user: demoUser, management: { apiKeys: [] } });

    await openApiKeys(page);
    await openCreateDialog(page);
    await page.getByLabel('Nome della chiave').fill('non-valida');
    await page.getByLabel('Tetto di spesa (EUR)').fill('9,12345678901234');
    await submitCreate(page);

    await expect(page.getByText('Il tetto di spesa non è valido.')).toBeVisible();
    await expect(page.getByLabel('Token della chiave')).toHaveCount(0);
    expect(postsTo(requests, '/api-keys')).toHaveLength(0);
  });

  test('hides the initial limit fieldset from assigned company members', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, {
      requests,
      user: demoUser,
      management: {
        companies: [{ ...demoCompany, role: 'user' }],
        apiKeys: [],
        createApiKey: ({ body }) => ({
          status: 201,
          body: { data: createdApiKeyPayload(demoProject.id, body) },
        }),
      },
    });

    await openApiKeys(page);
    await openCreateDialog(page);
    await expect(page.getByLabel('Tetto di spesa (EUR)')).toHaveCount(0);
    await page.getByLabel('Nome della chiave').fill('chiave-utente');
    await submitCreate(page);

    await expect(page.getByLabel('Token della chiave')).toHaveValue(syntheticE2eToken);
    const post = postsTo(requests, '/api-keys')[0];
    expect(post?.body).toEqual({ name: 'chiave-utente', expires_at: '30d' });
  });

  test('opens the key limit dialog only for the explicitly selected key', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, {
      requests,
      user: demoUser,
      management: { apiKeys: [demoApiKey, secondApiKey] },
    });
    await stubKeySpendLimits(page, requests);

    await openApiKeys(page);
    await expect(page.getByText('chiave-demo')).toBeVisible();
    await expect(page.getByText('chiave-seconda')).toBeVisible();
    expect(requestsTo(requests, '/spend-limit')).toHaveLength(0);

    await page.getByRole('button', { name: 'Limite di spesa della chiave chiave-demo' }).click();
    const dialog = page.getByRole('dialog', { name: 'Limite di spesa' });
    await expect(dialog).toBeVisible();
    await expect(dialog.getByText('25,00 €')).toBeVisible();
    await expect(dialog.getByRole('button', { name: 'Modifica limite' })).toBeVisible();
    const demoReads = requestsTo(requests, '/spend-limit').filter(
      (request) => request.method === 'GET',
    );
    expect(demoReads).toHaveLength(1);
    expect(demoReads[0]?.url).toContain('/api-keys/key_01j5demoapikey00000000a/spend-limit');

    await page.keyboard.press('Escape');
    await expect(dialog).toHaveCount(0);

    await page.getByRole('button', { name: 'Limite di spesa della chiave chiave-seconda' }).click();
    await expect(page.getByRole('dialog', { name: 'Limite di spesa' })).toBeVisible();
    const allReads = requestsTo(requests, '/spend-limit').filter(
      (request) => request.method === 'GET',
    );
    expect(allReads).toHaveLength(2);
    expect(allReads[1]?.url).toContain('/api-keys/key_01j5demoapikey0000000second/spend-limit');
  });
});

test.describe('api key copy on insecure connections', () => {
  test.use({ permissions: ['clipboard-read', 'clipboard-write'] });

  test('copies the one-time token through the legacy selection', async ({ page, context }) => {
    await context.addInitScript(() => {
      const originalClipboard = navigator.clipboard;
      Object.defineProperty(window, 'originalClipboardBinding', {
        value: originalClipboard,
        configurable: true,
      });
      Object.defineProperty(window, 'isSecureContext', { value: false, configurable: true });
      Object.defineProperty(navigator, 'clipboard', { value: undefined, configurable: true });
    });
    await mockAuthApi(page, {
      requests: [],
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
    await openCreateDialog(page);
    await page.getByLabel('Nome della chiave').fill('chiave-http');
    await submitCreate(page);
    await expect(page.getByLabel('Token della chiave')).toHaveValue(syntheticE2eToken);

    const clipboardBefore = await page.evaluate(() =>
      (
        window as unknown as { originalClipboardBinding: Clipboard }
      ).originalClipboardBinding.readText(),
    );
    expect(clipboardBefore).not.toBe(syntheticE2eToken);

    await page.getByRole('button', { name: 'Copia il token' }).click();
    await expect(page.getByText('Token copiato negli appunti.')).toBeVisible();

    const clipboardAfter = await page.evaluate(() =>
      (
        window as unknown as { originalClipboardBinding: Clipboard }
      ).originalClipboardBinding.readText(),
    );
    expect(clipboardAfter).toBe(syntheticE2eToken);
  });

  test('never reports a copied token when both copy paths fail', async ({ page, context }) => {
    await context.addInitScript(() => {
      Object.defineProperty(window, 'isSecureContext', { value: false, configurable: true });
      Object.defineProperty(navigator, 'clipboard', { value: undefined, configurable: true });
      document.execCommand = () => false;
    });
    await mockAuthApi(page, {
      requests: [],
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
    await openCreateDialog(page);
    await page.getByLabel('Nome della chiave').fill('chiave-manuale');
    await submitCreate(page);
    await expect(page.getByLabel('Token della chiave')).toHaveValue(syntheticE2eToken);

    await page.getByRole('button', { name: 'Copia il token' }).click();

    await expect(page.getByText('Token copiato negli appunti.')).toHaveCount(0);
    await expect(
      page.getByText(
        'La copia automatica non è disponibile su questa connessione. Seleziona il token qui sotto e copialo a mano.',
      ),
    ).toBeVisible();
    const selection = await page.getByLabel('Token della chiave').evaluate((element) => {
      const input = element as HTMLInputElement;
      return {
        start: input.selectionStart,
        end: input.selectionEnd,
        length: input.value.length,
      };
    });
    expect(selection).toEqual({
      start: 0,
      end: syntheticE2eToken.length,
      length: syntheticE2eToken.length,
    });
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

    await openCreateDialog(page);
    const dialogBox = await createDialog(page).boundingBox();
    expect(dialogBox?.x ?? Infinity).toBeGreaterThanOrEqual(8);
    expect((dialogBox?.x ?? 0) + (dialogBox?.width ?? 0)).toBeLessThanOrEqual(312);
    await page.getByLabel('Nome della chiave').fill('mobile');
    await page.getByLabel('Scadenza').selectOption('30d');
    await submitCreate(page);
    await expect(page.getByLabel('Token della chiave')).toHaveValue(syntheticE2eToken);
    const tokenFontSize = await page
      .getByLabel('Token della chiave')
      .evaluate((element) => window.getComputedStyle(element).fontSize);
    expect(tokenFontSize).toBe('16px');
    const scrollAfterCreate = await page.evaluate(() => document.documentElement.scrollWidth);
    expect(scrollAfterCreate).toBeLessThanOrEqual(320);
  });
});
