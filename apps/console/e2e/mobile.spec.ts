import { expect, test } from '@playwright/test';
import { demoUser, mockAuthApi } from './support';

test.use({ viewport: { width: 320, height: 720 } });

test.describe('mobile layout at 320px', () => {
  test('the login page reflows without horizontal scrolling', async ({ page }) => {
    await mockAuthApi(page, { requests: [], session: 'anonymous' });
    await page.goto('/console/login/');

    const scrollWidth = await page.evaluate(() => document.documentElement.scrollWidth);
    expect(scrollWidth).toBeLessThanOrEqual(320);
    await expect(page.getByRole('heading', { level: 1, name: 'Accedi' })).toBeVisible();
    await expect(page.getByLabel('Indirizzo email')).toBeVisible();
  });

  test('form fields render at 16px with touch targets of at least 44px', async ({ page }) => {
    await mockAuthApi(page, { requests: [], session: 'anonymous' });
    await page.goto('/console/login/');

    const emailInput = page.getByLabel('Indirizzo email');
    const passwordInput = page.getByLabel('Password');
    const submitButton = page.getByRole('button', { name: 'Accedi' });

    await expect(emailInput).toHaveCSS('font-size', '16px');
    await expect(passwordInput).toHaveCSS('font-size', '16px');

    for (const target of [emailInput, passwordInput, submitButton]) {
      const box = await target.boundingBox();
      expect(box?.height ?? 0).toBeGreaterThanOrEqual(44);
    }
  });

  test('the account page reflows and keeps logout reachable', async ({ page }) => {
    await mockAuthApi(page, { requests: [], user: demoUser });

    await page.goto('/console/account/');

    const scrollWidth = await page.evaluate(() => document.documentElement.scrollWidth);
    expect(scrollWidth).toBeLessThanOrEqual(320);
    await expect(page.getByText(demoUser.email).first()).toBeVisible();
    await expect(page.getByText('Identità')).toBeVisible();

    const logoutButton = page.getByRole('button', { name: 'Esci' });
    await expect(logoutButton).toBeVisible();
    const box = await logoutButton.boundingBox();
    expect(box?.height ?? 0).toBeGreaterThanOrEqual(44);
  });

  test('status cards stack into a single column', async ({ page }) => {
    await mockAuthApi(page, { requests: [], user: demoUser });

    await page.goto('/console/account/');

    const verification = page.getByText('Verifica email');
    const session = page.getByText('Sessione', { exact: true });
    await expect(verification).toBeVisible();
    await expect(session).toBeVisible();

    const verificationBox = await verification.boundingBox();
    const sessionBox = await session.boundingBox();
    expect(verificationBox?.y ?? 0).toBeLessThan(sessionBox?.y ?? 0);
  });

  test('the project overview reflows without horizontal scrolling', async ({ page }) => {
    await mockAuthApi(page, { requests: [], user: demoUser });

    await page.goto('/console/dashboard/');

    const scrollWidth = await page.evaluate(() => document.documentElement.scrollWidth);
    expect(scrollWidth).toBeLessThanOrEqual(320);
    await expect(page.getByText('Spesa osservata', { exact: true })).toBeVisible();
    await expect(page.getByText('Risorse', { exact: true })).toBeVisible();
    await expect(page.getByText('Registrazioni recenti', { exact: true })).toBeVisible();
  });
});

test.describe('mobile login viewport at 320x700', () => {
  test.use({ viewport: { width: 320, height: 700 } });

  test('the compact brand header keeps the login form above the fold', async ({ page }) => {
    await mockAuthApi(page, { requests: [], session: 'anonymous' });

    await page.goto('/console/login/');

    const submitButton = page.getByRole('button', { name: 'Accedi' });
    await expect(submitButton).toBeVisible();
    const submitBox = await submitButton.boundingBox();
    expect((submitBox?.y ?? 0) + (submitBox?.height ?? 0)).toBeLessThanOrEqual(700);
    const brandPanel = page.getByText('La console della tua organizzazione');
    await expect(brandPanel).toBeHidden();
    const scrollY = await page.evaluate(() => window.scrollY);
    expect(scrollY).toBe(0);
  });
});
