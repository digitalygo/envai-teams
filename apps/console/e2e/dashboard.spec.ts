import { expect, test } from '@playwright/test';
import {
  appAlert,
  demoUser,
  mockAuthApi,
  unverifiedUser,
  userBody,
  requestsTo,
  type LoggedRequest,
} from './support';

test.describe('dashboard page', () => {
  test('shows the account identity from the me endpoint', async ({ page }) => {
    await mockAuthApi(page, { requests: [], user: demoUser });

    await page.goto('/console/dashboard/');

    await expect(page.getByRole('heading', { level: 1, name: 'Panoramica account' })).toBeVisible();
    await expect(page.getByText(demoUser.name).first()).toBeVisible();
    await expect(page.getByText(demoUser.email).first()).toBeVisible();
    await expect(page.getByText(demoUser.id)).toBeVisible();
    await expect(page.getByText('Verificata il 4 marzo 2026')).toBeVisible();
    await expect(page.getByText('Non attiva')).toBeVisible();
  });

  test('renders unverified accounts with the global flag only', async ({ page }) => {
    await mockAuthApi(page, { requests: [], user: unverifiedUser });

    await page.goto('/console/dashboard/');

    await expect(page.getByText(unverifiedUser.name).first()).toBeVisible();
    await expect(page.getByText('Non verificata')).toBeVisible();
    await expect(page.getByText('Attiva').first()).toBeVisible();
  });

  test('keeps account data out of the static html shell', async ({ page, request }) => {
    const exportedHtml = await request.get('/console/dashboard/');
    const exportedText = await exportedHtml.text();
    expect(exportedText).not.toContain(demoUser.email);
    expect(exportedText).not.toContain(demoUser.name);
    expect(exportedText).not.toContain(demoUser.id);

    await mockAuthApi(page, {
      requests: [],
      user: demoUser,
      me: { status: 200, body: userBody(demoUser), delayMs: 600 },
    });
    await page.goto('/console/dashboard/');

    await expect(page.getByText('Caricamento del profilo…')).toBeVisible();
    await expect(page.getByText(demoUser.email).first()).not.toBeVisible();
    await expect(page.getByText(demoUser.email).first()).toBeVisible();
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
