import { expect, test, type Locator, type Page } from '@playwright/test';
import {
  createdApiKeyPayload,
  demoApiKey,
  demoProject,
  demoUser,
  mockAuthApi,
  syntheticE2eToken,
  type MockApiKey,
} from './support';

type Box = { x: number; y: number; width: number; height: number };
type Viewport = { width: number; height: number };

function makeKeys(count: number): MockApiKey[] {
  return Array.from({ length: count }, (_unused, index) => ({
    id: `key_01j5dialogfixture${String(index).padStart(5, '0')}`,
    project_id: demoProject.id,
    created_by_user_id: demoUser.id,
    name: `chiave-${index + 1}`,
    scopes: ['completions:write'],
    expires_at: '2099-01-01T00:00:00.000000Z',
    revoked_at: null,
    created_at: '2026-10-01T09:00:00.000000Z',
  }));
}

async function openApiKeys(page: Page): Promise<void> {
  await page.goto('/console/api-keys/');
  await expect(page.getByRole('heading', { level: 1, name: 'Chiavi API' })).toBeVisible();
}

function createDialog(page: Page): Locator {
  return page.getByRole('dialog', { name: 'Crea una nuova chiave' });
}

function revokeDialog(page: Page): Locator {
  return page.getByRole('dialog', { name: 'Revocare la chiave?' });
}

function createButton(page: Page): Locator {
  return page.getByRole('button', { name: 'Crea chiave', exact: true });
}

async function openCreateDialog(page: Page): Promise<void> {
  await createButton(page).click();
  await expect(createDialog(page)).toBeVisible();
}

function expectCentered(box: Box | null, viewport: Viewport): void {
  if (box === null) {
    throw new Error('missing dialog bounding box');
  }
  expect(Math.abs(box.x + box.width / 2 - viewport.width / 2)).toBeLessThan(2);
  expect(Math.abs(box.y + box.height / 2 - viewport.height / 2)).toBeLessThan(2);
}

test.describe('dialog geometry', () => {
  const desktop: Viewport = { width: 1280, height: 800 };

  test('centers the create dialog and the shared revoke dialog on the desktop viewport', async ({
    page,
  }) => {
    await page.setViewportSize(desktop);
    await mockAuthApi(page, {
      requests: [],
      user: demoUser,
      management: { apiKeys: [demoApiKey] },
    });

    await openApiKeys(page);
    await openCreateDialog(page);
    const createBox = await createDialog(page).boundingBox();
    expectCentered(createBox, desktop);
    expect(createBox?.width ?? Infinity).toBeLessThanOrEqual(448);
    await page.keyboard.press('Escape');

    await page.getByRole('button', { name: 'Revoca la chiave chiave-demo' }).click();
    const revokeBox = await revokeDialog(page).boundingBox();
    expectCentered(revokeBox, desktop);
    expect(revokeBox?.width ?? Infinity).toBeLessThanOrEqual(448);
  });

  test('fits the create dialog inside a 320px viewport with safe insets', async ({ page }) => {
    const viewport: Viewport = { width: 320, height: 720 };
    await page.setViewportSize(viewport);
    await mockAuthApi(page, {
      requests: [],
      user: demoUser,
      management: { apiKeys: [demoApiKey] },
    });

    await openApiKeys(page);
    await openCreateDialog(page);
    const box = await createDialog(page).boundingBox();
    expectCentered(box, viewport);
    expect(box?.x ?? Infinity).toBeGreaterThanOrEqual(8);
    expect((box?.x ?? 0) + (box?.width ?? 0)).toBeLessThanOrEqual(312);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
      320,
    );
  });

  test('keeps the create dialog centered on a short viewport and scrolls inside it', async ({
    page,
  }) => {
    const viewport: Viewport = { width: 1280, height: 320 };
    await page.setViewportSize(viewport);
    await mockAuthApi(page, {
      requests: [],
      user: demoUser,
      management: { apiKeys: [demoApiKey] },
    });

    await openApiKeys(page);
    await openCreateDialog(page);
    const box = await createDialog(page).boundingBox();
    expectCentered(box, viewport);
    expect(box?.height ?? Infinity).toBeLessThanOrEqual(viewport.height - 32);
    const scrollsInside = await createDialog(page).evaluate(
      (element) => element.scrollHeight > element.clientHeight,
    );
    expect(scrollsInside).toBe(true);
  });

  test('stays centered over a scrolled page', async ({ page }) => {
    const viewport: Viewport = { width: 1280, height: 800 };
    await page.setViewportSize(viewport);
    await mockAuthApi(page, {
      requests: [],
      user: demoUser,
      management: { apiKeys: makeKeys(8) },
    });

    await openApiKeys(page);
    const lastRevoke = page.getByRole('button', { name: 'Revoca la chiave chiave-8' });
    await lastRevoke.scrollIntoViewIfNeeded();
    expect(await page.evaluate(() => window.scrollY)).toBeGreaterThan(0);
    await lastRevoke.click();
    expectCentered(await revokeDialog(page).boundingBox(), viewport);
  });
});

test.describe('dialog focus and dismissal', () => {
  test('moves focus into the dialog and restores it after escape and backdrop dismissal', async ({
    page,
  }) => {
    await mockAuthApi(page, {
      requests: [],
      user: demoUser,
      management: { apiKeys: [demoApiKey] },
    });
    await openApiKeys(page);

    const opener = createButton(page);
    await opener.click();
    await expect(page.getByLabel('Nome della chiave')).toBeFocused();
    await page.keyboard.press('Escape');
    await expect(createDialog(page)).toHaveCount(0);
    await expect(opener).toBeFocused();

    await opener.click();
    await expect(page.getByLabel('Nome della chiave')).toBeFocused();
    await page.mouse.click(8, 8);
    await expect(createDialog(page)).toHaveCount(0);
    await expect(opener).toBeFocused();

    await opener.click();
    await expect(page.getByLabel('Nome della chiave')).toBeFocused();
    const box = await createDialog(page).boundingBox();
    if (box === null) {
      throw new Error('missing dialog bounding box');
    }
    await page.mouse.click(box.x + box.width / 2, box.y + box.height + 8);
    await expect(createDialog(page)).toHaveCount(0);
    await expect(opener).toBeFocused();
  });

  test('blocks escape and backdrop dismissal while the create is pending', async ({ page }) => {
    await mockAuthApi(page, {
      requests: [],
      user: demoUser,
      management: {
        apiKeys: [demoApiKey],
        createApiKey: ({ body }) => ({
          status: 201,
          body: { data: createdApiKeyPayload(demoProject.id, body) },
          delayMs: 800,
        }),
      },
    });
    await openApiKeys(page);
    await openCreateDialog(page);
    await page.getByLabel('Nome della chiave').fill('in-corso');
    await page.getByLabel('Scadenza').selectOption('30d');
    await createDialog(page).getByRole('button', { name: 'Crea e mostra il token' }).click();
    await expect(
      createDialog(page).getByRole('button', { name: 'Creazione in corso…' }),
    ).toBeVisible();

    await page.keyboard.press('Escape');
    await expect(createDialog(page)).toBeVisible();
    await page.mouse.click(8, 8);
    await expect(createDialog(page)).toBeVisible();

    await expect(page.getByRole('dialog', { name: 'Chiave creata' })).toBeVisible();
  });

  test('keeps keyboard focus inside the open dialog', async ({ page }) => {
    await mockAuthApi(page, {
      requests: [],
      user: demoUser,
      management: { apiKeys: [demoApiKey] },
    });
    await openApiKeys(page);
    await openCreateDialog(page);

    for (let step = 0; step < 8; step += 1) {
      await page.keyboard.press('Tab');
      expect(
        await page.evaluate(() => document.activeElement?.closest('dialog') ?? null),
      ).not.toBeNull();
    }
    for (let step = 0; step < 3; step += 1) {
      await page.keyboard.press('Shift+Tab');
      expect(
        await page.evaluate(() => document.activeElement?.closest('dialog') ?? null),
      ).not.toBeNull();
    }
  });
});

for (const scheme of ['light', 'dark'] as const) {
  test.describe(`modal surfaces in ${scheme} mode`, () => {
    const surface = scheme === 'dark' ? 'rgb(24, 24, 27)' : 'rgb(255, 255, 255)';
    const ink = scheme === 'dark' ? 'rgb(250, 250, 250)' : 'rgb(9, 9, 11)';

    test('renders readable surfaces for the create dialog, the shared revoke dialog and another consumer', async ({
      page,
    }) => {
      await page.emulateMedia({ colorScheme: scheme });
      await mockAuthApi(page, {
        requests: [],
        user: demoUser,
        management: { apiKeys: [demoApiKey] },
      });

      await openApiKeys(page);
      await openCreateDialog(page);
      await expect(createDialog(page)).toHaveCSS('background-color', surface);
      await expect(createDialog(page)).toHaveCSS('color', ink);
      await page.keyboard.press('Escape');

      await page.getByRole('button', { name: 'Revoca la chiave chiave-demo' }).click();
      await expect(revokeDialog(page)).toHaveCSS('background-color', surface);
      await expect(revokeDialog(page)).toHaveCSS('color', ink);
      await page.keyboard.press('Escape');

      await page.goto('/console/agents/');
      await expect(page.getByRole('heading', { level: 1, name: 'Agenti' })).toBeVisible();
      await page.getByRole('button', { name: "Elimina l'agente ricerca-mercato" }).click();
      const agentDialog = page.getByRole('dialog', { name: "Eliminare l'agente?" });
      await expect(agentDialog).toHaveCSS('background-color', surface);
      await expect(agentDialog).toHaveCSS('color', ink);
    });
  });
}

test.describe('dialog edge hits on a short viewport', () => {
  test.use({ permissions: ['clipboard-read', 'clipboard-write'] });

  test('keeps the one-time token and its copy flow after border and scrollbar clicks', async ({
    page,
  }) => {
    const viewport: Viewport = { width: 1280, height: 320 };
    await page.setViewportSize(viewport);
    await mockAuthApi(page, {
      requests: [],
      user: demoUser,
      management: {
        apiKeys: [demoApiKey],
        createApiKey: ({ body }) => ({
          status: 201,
          body: { data: createdApiKeyPayload(demoProject.id, body) },
        }),
      },
    });

    await openApiKeys(page);
    await openCreateDialog(page);
    await page.getByLabel('Nome della chiave').fill('chiave-corta');
    await page.getByLabel('Scadenza').selectOption('30d');
    await createDialog(page).getByRole('button', { name: 'Crea e mostra il token' }).click();

    const revealDialog = page.getByRole('dialog', { name: 'Chiave creata' });
    await expect(revealDialog).toBeVisible();
    const box = await revealDialog.boundingBox();
    expectCentered(box, viewport);
    expect(box?.height ?? Infinity).toBeLessThanOrEqual(viewport.height - 32);
    if (box === null) {
      throw new Error('missing dialog bounding box');
    }
    const scrollsInside = await revealDialog.evaluate(
      (element) => element.scrollHeight > element.clientHeight,
    );
    expect(scrollsInside).toBe(true);

    await page.mouse.click(box.x + box.width / 2, box.y + 0.5);
    await page.mouse.click(box.x + box.width - 6, box.y + box.height / 2);
    await expect(revealDialog).toBeVisible();
    await expect(page.getByLabel('Token della chiave')).toHaveValue(syntheticE2eToken);

    await revealDialog.getByRole('button', { name: 'Copia il token' }).click();
    await expect(page.getByText('Token copiato negli appunti.')).toBeVisible();
    await revealDialog.getByRole('button', { name: 'Ho copiato il token' }).click();
    await expect(revealDialog).toHaveCount(0);
  });
});
