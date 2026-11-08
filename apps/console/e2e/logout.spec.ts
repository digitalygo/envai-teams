import { expect, test } from '@playwright/test';
import { appAlert, demoUser, mockAuthApi, requestsTo, type LoggedRequest } from './support';

test.describe('logout flow', () => {
  test('closes the session with a fresh csrf token and returns to login', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, { requests, csrfTokens: ['csrf-logout'], user: demoUser });

    await page.goto('/console/dashboard/');
    await expect(page.getByText(demoUser.name).first()).toBeVisible();
    await page.getByRole('button', { name: 'Menu utente' }).click();
    await page.getByRole('menuitem', { name: 'Esci' }).click();

    await expect(page).toHaveURL(/\/console\/login\/?$/);
    const logoutRequest = requestsTo(requests, '/auth/session')[0];
    expect(logoutRequest?.method).toBe('DELETE');
    expect(logoutRequest?.headers['x-csrf-token']).toBe('csrf-logout');
    expect(logoutRequest?.headers['authorization']).toBeUndefined();
    expect(requests.findIndex((request) => request.url.includes('/auth/csrf'))).toBeLessThan(
      requests.findIndex((request) => request.url.includes('/auth/session')),
    );
  });

  test('allows logging in again after a logout', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, {
      requests,
      csrfTokens: ['csrf-1', 'csrf-2'],
      user: demoUser,
      session: 'anonymous',
      logout: { status: 204 },
    });

    await page.goto('/console/login/');
    await page.getByLabel('Indirizzo email').fill('ada@example.com');
    await page.getByLabel('Password').fill('secret-value');
    await page.getByRole('button', { name: 'Accedi' }).click();
    await expect(page.getByText(demoUser.name).first()).toBeVisible();

    await page.getByRole('button', { name: 'Menu utente' }).click();
    await page.getByRole('menuitem', { name: 'Esci' }).click();
    await expect(page).toHaveURL(/\/console\/login\/?$/);

    await page.getByLabel('Indirizzo email').fill('ada@example.com');
    await page.getByLabel('Password').fill('secret-value');
    await page.getByRole('button', { name: 'Accedi' }).click();
    await expect(page).toHaveURL(/\/console\/dashboard\/?(\?.*)?$/);
    await expect(page.getByText(demoUser.name).first()).toBeVisible();
  });

  test('handles a logout on an already expired session', async ({ page }) => {
    await mockAuthApi(page, {
      requests: [],
      user: demoUser,
      logout: {
        status: 401,
        body: { error: { type: 'unauthenticated', message: 'You must be authenticated.' } },
      },
    });

    await page.goto('/console/dashboard/');
    await expect(page.getByText(demoUser.name).first()).toBeVisible();
    await page.getByRole('button', { name: 'Menu utente' }).click();
    await page.getByRole('menuitem', { name: 'Esci' }).click();

    await expect(page).toHaveURL(/\/console\/login\/?$/);
    await expect(appAlert(page)).toHaveCount(0);
  });

  test('never claims the session closed when logout fails', async ({ page }) => {
    await mockAuthApi(page, {
      requests: [],
      user: demoUser,
      logout: { status: 503, body: { error: { type: 'server_error', message: 'down' } } },
    });

    await page.goto('/console/dashboard/');
    await expect(page.getByText(demoUser.name).first()).toBeVisible();
    await page.getByRole('button', { name: 'Menu utente' }).click();
    await page.getByRole('menuitem', { name: 'Esci' }).click();

    await expect(appAlert(page)).toHaveText(
      'Chiusura della sessione non riuscita. La sessione potrebbe essere ancora attiva: riprova.',
    );
    await expect(page).toHaveURL(/\/console\/dashboard\/?(\?.*)?$/);
    await expect(page.getByText(demoUser.name).first()).toBeVisible();
  });

  test('sends anonymous visitors back to login when the session expired', async ({ page }) => {
    await mockAuthApi(page, { requests: [], user: demoUser });

    await page.goto('/console/dashboard/');
    await expect(page.getByText(demoUser.name).first()).toBeVisible();

    await page.route('**/api/v1/auth/me', async (route) => {
      await route.fulfill({
        status: 401,
        contentType: 'application/json',
        body: JSON.stringify({
          error: { type: 'unauthenticated', message: 'You must be authenticated.' },
        }),
      });
    });
    await page.goto('/console/dashboard/');

    await expect(page).toHaveURL(/\/console\/login\/?$/);
  });

  test('keeps the root redirect consistent with the session state', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, {
      requests,
      user: demoUser,
      me: {
        status: 401,
        body: { error: { type: 'unauthenticated', message: 'You must be authenticated.' } },
      },
    });

    await page.goto('/console/');

    await expect(page).toHaveURL(/\/console\/login\/?$/);
  });
});
