import { expect, test } from '@playwright/test';
import {
  appAlert,
  demoCompany,
  demoProject,
  demoUser,
  mockAuthApi,
  unverifiedUser,
  userBody,
  requestsTo,
  type LoggedRequest,
} from './support';

test.describe('account page', () => {
  test('shows the account identity from the me endpoint', async ({ page }) => {
    await mockAuthApi(page, { requests: [], user: demoUser });

    await page.goto('/console/account/');

    await expect(page.getByRole('heading', { level: 1, name: 'Panoramica account' })).toBeVisible();
    await expect(page.getByText(demoUser.name).first()).toBeVisible();
    await expect(page.getByText(demoUser.email).first()).toBeVisible();
    await expect(page.getByText(demoUser.id)).toBeVisible();
    await expect(page.getByText('Verificata il 4 marzo 2026')).toBeVisible();
    await expect(page.getByText('Amministrazione globale')).toHaveCount(0);
    await expect(
      page.getByText('Profilo autenticato e stato della sessione corrente.'),
    ).toHaveCount(0);
  });

  test('renders unverified accounts with the global flag only', async ({ page }) => {
    await mockAuthApi(page, { requests: [], user: unverifiedUser });

    await page.goto('/console/account/');

    await expect(page.getByText(unverifiedUser.name).first()).toBeVisible();
    await expect(page.getByText('Non verificata')).toBeVisible();
    await expect(page.getByText('Attiva').first()).toBeVisible();
    await expect(page.getByText('Amministrazione globale', { exact: true })).toBeVisible();
  });

  test('shows the selected company admin role without claiming global administration', async ({
    page,
  }) => {
    await mockAuthApi(page, {
      requests: [],
      user: demoUser,
      management: { companies: [{ ...demoCompany, role: 'admin' }] },
    });
    await page.goto(`/console/account/?company=${demoCompany.id}`);
    await expect(page.getByText('Amministrazione aziendale', { exact: true })).toBeVisible();
    await expect(page.getByText(`Sei amministratore di ${demoCompany.name}.`)).toBeVisible();
    const activeBadges = page.getByText('Attiva', { exact: true });
    await expect(activeBadges).toHaveCount(2);
    const verifiedColors = await page.getByText('Verificata', { exact: true }).evaluate((badge) => {
      const { color, backgroundColor } = getComputedStyle(badge);
      return [color, backgroundColor];
    });
    const activeColors = await activeBadges.evaluateAll((badges) =>
      badges.map((badge) => {
        const { color, backgroundColor } = getComputedStyle(badge);
        return [color, backgroundColor];
      }),
    );
    expect(activeColors).toEqual([verifiedColors, verifiedColors]);
    await expect(page.getByText('Amministrazione globale')).toHaveCount(0);
  });

  test('keeps account data out of the static html shell', async ({ page, request }) => {
    const exportedHtml = await request.get('/console/account/');
    const exportedText = await exportedHtml.text();
    expect(exportedText).not.toContain(demoUser.email);
    expect(exportedText).not.toContain(demoUser.name);
    expect(exportedText).not.toContain(demoUser.id);

    await mockAuthApi(page, {
      requests: [],
      user: demoUser,
      me: { status: 200, body: userBody(demoUser), delayMs: 600 },
    });
    await page.goto('/console/account/');

    await expect(page.getByText('Caricamento in corso…')).toBeVisible();
    await expect(page.getByText(demoUser.email).first()).not.toBeVisible();
    await expect(page.getByText(demoUser.email).first()).toBeVisible();
  });
});

test.describe('management shell', () => {
  test('shows the selected project on the overview page', async ({ page }) => {
    await mockAuthApi(page, { requests: [], user: demoUser });

    await page.goto('/console/dashboard/');

    await expect(page.getByRole('heading', { level: 1, name: 'Panoramica' })).toBeVisible();
    await expect(page.getByText(demoProject.description ?? '')).toHaveCount(0);
    await expect(page.getByText('ID progetto')).toHaveCount(0);
    await expect(page.getByText(demoProject.id)).toHaveCount(0);
    await expect(page.getByText('Oggi · UTC', { exact: true })).toHaveCount(0);
    await expect(page.locator('.lucide-calendar-days')).toHaveCount(0);
    await expect(page.getByRole('navigation', { name: 'Contesto attivo' })).toHaveCount(0);
    await expect(page.getByText(demoCompany.id)).toHaveCount(0);
    const sidebar = page.getByRole('navigation', { name: 'Sezioni della console' });
    await expect(sidebar.getByRole('link', { name: 'Panoramica' })).toHaveAttribute(
      'href',
      new RegExp(`company=${demoCompany.id}.*project=${demoProject.id}`),
    );
    await page.getByRole('button', { name: 'Menu utente' }).click();
    await expect(
      page.getByRole('menu', { name: 'Menu utente' }).getByRole('menuitem', { name: 'Account' }),
    ).toBeVisible();
    await page.keyboard.press('Escape');
    for (const [label, path] of [
      ['Team', '/team'],
      ['Agenti', '/agents'],
      ['Workspace', '/workspace'],
    ] as const) {
      await expect(sidebar.getByRole('link', { name: label })).toHaveAttribute(
        'href',
        new RegExp(`${path}/?\\?company=${demoCompany.id}.*project=${demoProject.id}`),
      );
    }
  });

  test('redirects anonymous visitors to the login page', async ({ page }) => {
    await mockAuthApi(page, {
      requests: [],
      me: {
        status: 401,
        body: { error: { type: 'unauthenticated', message: 'You must be authenticated.' } },
      },
    });

    await page.goto('/console/dashboard/');

    await expect(page).toHaveURL(/\/console\/login\/?$/);
  });

  test('shows a distinct retry path for network failures', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, { requests, user: demoUser });
    let failNext = true;
    await page.route('**/api/v1/auth/me', async (route) => {
      if (failNext) {
        failNext = false;
        await route.abort('failed');
        return;
      }
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify(userBody(demoUser)),
      });
    });

    await page.goto('/console/dashboard/');

    await expect(appAlert(page)).toContainText(
      'Impossibile contattare il server. Controlla la connessione e riprova.',
    );
    await page.getByRole('button', { name: 'Riprova' }).click();
    await expect(page.getByText(demoUser.name).first()).toBeVisible();
  });

  test('reloads and keeps working from the session cookie', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, { requests, user: demoUser });

    await page.goto('/console/dashboard/');
    await expect(page.getByText(demoUser.name).first()).toBeVisible();

    await page.reload();
    await expect(page.getByText(demoUser.name).first()).toBeVisible();
    expect(requestsTo(requests, '/auth/me').length).toBeGreaterThanOrEqual(2);
    for (const meRequest of requestsTo(requests, '/auth/me')) {
      expect(meRequest.headers['authorization']).toBeUndefined();
      expect(meRequest.headers['accept']).toBe('application/json');
    }
  });
});

test.describe('overview desktop layout', () => {
  test.use({ viewport: { width: 1440, height: 1000 } });

  test('keeps the operational blocks inside the first desktop viewport', async ({ page }) => {
    await mockAuthApi(page, { requests: [], user: demoUser });

    await page.goto('/console/dashboard/');

    for (const label of [
      'Addebiti',
      'Chiamate AI',
      'Turni registrati',
      'Risorse',
      'Chiamate recenti',
    ]) {
      const block = page.getByText(label, { exact: true });
      await expect(block).toBeVisible();
      const box = await block.boundingBox();
      expect((box?.y ?? Infinity) + (box?.height ?? Infinity)).toBeLessThanOrEqual(1000);
    }
  });
});

test('shows actual recent-call columns in the responsive overview without exposing events', async ({
  page,
}) => {
  const requests: LoggedRequest[] = [];
  await mockAuthApi(page, { requests, user: demoUser });
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/console/dashboard/');
  const calls = page.getByRole('region', { name: 'Chiamate recenti' });
  await expect(calls.getByText('mistralai/mistral-5-flash')).toBeVisible();
  await expect(calls.getByText('0,0007 €')).toBeVisible();
  await expect(page.getByText('turn.completed')).toHaveCount(0);
  expect(requestsTo(requests, '/recent-calls')[0]?.headers['x-envai-project-id']).toBe(
    demoProject.id,
  );
  await expect
    .poll(() => page.evaluate(() => document.documentElement.scrollWidth))
    .toBeLessThanOrEqual(390);
});

test('opens a resource from the full card target and retains the project scope', async ({
  page,
}) => {
  await mockAuthApi(page, { requests: [], user: demoUser });
  await page.goto('/console/dashboard/');
  const resources = page.getByRole('region', { name: 'Risorse', exact: true });
  const card = resources
    .getByRole('listitem')
    .filter({ has: page.getByRole('link', { name: 'Agenti', exact: true }) });
  const cardBounds = await card.boundingBox();
  if (cardBounds === null) {
    throw new Error('Resource card is not visible');
  }
  await card.click({ position: { x: cardBounds.width - 20, y: cardBounds.height - 20 } });
  await expect(page.getByRole('heading', { level: 1, name: 'Agenti' })).toBeVisible();
  await expect(page).toHaveURL(
    new RegExp(`/agents/?.*company=${demoCompany.id}.*project=${demoProject.id}`),
  );
  await page.goBack();
  await expect(page.getByRole('heading', { level: 1, name: 'Panoramica' })).toBeVisible();
});
