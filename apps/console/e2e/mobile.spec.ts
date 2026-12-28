import { expect, test } from '@playwright/test';
import { demoApiKey, demoCompany, demoProject, demoUser, mockAuthApi } from './support';

test.use({ viewport: { width: 320, height: 720 } });

test.describe('mobile layout at 320px', () => {
  test('the login page reflows without horizontal scrolling', async ({ page }) => {
    await mockAuthApi(page, { requests: [], session: 'anonymous' });
    await page.goto('/console/login/');

    const scrollWidth = await page.evaluate(() => document.documentElement.scrollWidth);
    expect(scrollWidth).toBeLessThanOrEqual(320);
    await expect(page.getByRole('heading', { level: 1, name: 'Accedi' })).toBeVisible();
    await expect(page.getByLabel('Indirizzo email')).toBeVisible();
    await expect(page.locator('[data-console-theme]')).toHaveCount(0);
    await expect(page.locator('body')).toHaveCSS('background-color', 'rgb(255, 255, 255)');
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

    await page.getByRole('button', { name: 'Menu utente' }).click();
    const logoutButton = page.getByRole('menuitem', { name: 'Esci' });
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

    await expect(page.getByText('Addebiti', { exact: true })).toBeVisible();
    await expect(page.getByRole('heading', { name: 'Risorse', exact: true })).toBeVisible();
    await expect(
      page.getByRole('heading', { name: 'Chiamate recenti', exact: true }),
    ).toBeVisible();
    const scrollWidth = await page.evaluate(() => document.documentElement.scrollWidth);
    expect(scrollWidth).toBeLessThanOrEqual(320);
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

test.describe('compact management navigation', () => {
  test('keeps native context selectors always reachable in the header', async ({ page }) => {
    await mockAuthApi(page, { requests: [], user: demoUser });
    await page.goto('/console/dashboard/');
    await expect(page.getByRole('heading', { level: 1, name: 'Panoramica' })).toBeVisible();

    const header = page.getByRole('banner');
    const company = header.getByRole('combobox', { name: 'Azienda', exact: true });
    const project = header.getByRole('combobox', { name: 'Progetto', exact: true });
    await expect(company).toBeVisible();
    await expect(project).toBeVisible();
    await expect(page.getByRole('complementary').getByRole('combobox')).toHaveCount(0);
    const navigation = page.getByRole('navigation', { name: 'Sezioni della console' });
    for (const target of [company, project, ...(await navigation.getByRole('link').all())]) {
      expect((await target.boundingBox())?.height ?? 0).toBeGreaterThanOrEqual(44);
    }
    await expect(project).toHaveCSS('font-size', '16px');
    const selectedProject = await project.inputValue();
    await company.focus();
    await page.keyboard.press('Tab');
    await expect(project).toBeFocused();
    await page.keyboard.press('Shift+Tab');
    await expect(company).toBeFocused();
    await expect(project).toHaveValue(selectedProject);
    const heading = await page.getByRole('heading', { level: 1, name: 'Panoramica' }).boundingBox();
    expect(heading?.y ?? Infinity).toBeLessThan(420);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
      320,
    );
  });
});

test('skips the shell without hiding the overview heading below the sticky header', async ({
  page,
}) => {
  await mockAuthApi(page, { requests: [], user: demoUser });
  await page.goto('/console/dashboard/');
  await expect(page.getByRole('heading', { level: 1, name: 'Panoramica' })).toBeVisible();
  await page.keyboard.press('Tab');
  const skip = page.getByRole('link', { name: 'Vai al contenuto' });
  await expect(skip).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(page.getByRole('main')).toBeFocused();
  const header = await page.getByRole('banner').boundingBox();
  const heading = await page.getByRole('heading', { level: 1, name: 'Panoramica' }).boundingBox();
  expect(heading?.y ?? 0).toBeGreaterThanOrEqual((header?.y ?? 0) + (header?.height ?? 0));
});

test.describe('long account identity', () => {
  test.use({ viewport: { width: 768, height: 1024 } });

  test('keeps long names and email from pushing logout outside the viewport', async ({ page }) => {
    const longUser = {
      ...demoUser,
      name: 'Nome molto lungo '.repeat(12),
      email: `${'account'.repeat(25)}@example.com`,
    };
    await mockAuthApi(page, { requests: [], user: longUser });
    await page.goto('/console/dashboard/');
    await expect(page.getByRole('heading', { level: 1, name: 'Panoramica' })).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
      768,
    );
    await page.getByRole('button', { name: 'Menu utente' }).click();
    const logout = await page.getByRole('menuitem', { name: 'Esci' }).boundingBox();
    expect(logout).not.toBeNull();
    expect((logout?.x ?? 0) + (logout?.width ?? 0)).toBeLessThanOrEqual(768);
    expect(logout?.height ?? 0).toBeGreaterThanOrEqual(44);
  });
});

for (const width of [320, 768, 1280]) {
  test(`long company and project names stay usable at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    const companyName = 'Azienda con nome molto lungo '.repeat(8);
    const projectName = 'Progetto con nome molto lungo '.repeat(8);
    await mockAuthApi(page, {
      requests: [],
      user: demoUser,
      management: {
        companies: [{ ...demoCompany, name: companyName }],
        projects: [{ ...demoProject, name: projectName }],
      },
    });
    await page.goto('/console/dashboard/');
    await expect(page.getByRole('heading', { level: 1, name: 'Panoramica' })).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
      width,
    );
    const header = page.getByRole('banner');
    for (const [label, name] of [
      ['Azienda', companyName],
      ['Progetto', projectName],
    ] as const) {
      const selector = header.getByRole('combobox', { name: label, exact: true });
      await expect(selector).toHaveAttribute('title', name);
      const box = await selector.boundingBox();
      expect(box?.height ?? 0).toBeGreaterThanOrEqual(44);
      expect((box?.x ?? 0) + (box?.width ?? 0)).toBeLessThanOrEqual(width);
    }
    await expect(header.getByRole('link', { name: 'Nuovo progetto' })).toBeVisible();
  });
}

for (const viewport of [
  { width: 320, height: 700 },
  { width: 1280, height: 800 },
  { width: 1280, height: 500 },
]) {
  test(`sidebar user card remains reachable at ${viewport.width}x${viewport.height}`, async ({
    page,
  }) => {
    await page.emulateMedia({ colorScheme: 'dark' });
    await page.setViewportSize(viewport);
    await mockAuthApi(page, { requests: [], user: demoUser });
    await page.goto('/console/dashboard/');
    await expect(page.getByRole('heading', { level: 1, name: 'Panoramica' })).toBeVisible();
    const sidebar = page.getByRole('complementary');
    const card = sidebar.getByRole('region', { name: 'Account utente' });
    const trigger = card.getByRole('button', { name: 'Menu utente' });
    await trigger.scrollIntoViewIfNeeded();
    await trigger.click();
    const logout = card.getByRole('menuitem', { name: 'Esci' });
    await expect(logout).toBeVisible();
    await expect(logout).toBeVisible();
    await expect(page.getByRole('banner').getByRole('menuitem', { name: 'Esci' })).toHaveCount(0);
    expect((await logout.boundingBox())?.height ?? 0).toBeGreaterThanOrEqual(44);
    const navigation = await sidebar.getByRole('navigation').boundingBox();
    const footer = await card.boundingBox();
    expect(footer?.y ?? 0).toBeGreaterThanOrEqual((navigation?.y ?? 0) + (navigation?.height ?? 0));
    if (viewport.width >= 1024 && viewport.height >= 800) {
      const sidebarBox = await sidebar.boundingBox();
      expect(
        (sidebarBox?.height ?? 0) - ((footer?.y ?? 0) + (footer?.height ?? 0)),
      ).toBeLessThanOrEqual(25);
    }
    await expect(
      page.getByRole('banner').getByRole('combobox', { name: 'Progetto', exact: true }),
    ).toHaveCSS('color-scheme', 'dark');
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
      viewport.width,
    );
  });
}

test('the panel uses zinc surfaces, orange actions and a readable confirmation dialog', async ({
  page,
}) => {
  await page.emulateMedia({ colorScheme: 'dark' });
  await mockAuthApi(page, { requests: [], user: demoUser, management: { apiKeys: [demoApiKey] } });
  await page.goto('/console/api-keys/');
  await expect(page.getByRole('heading', { level: 1, name: 'Chiavi API' })).toBeVisible();
  await expect(page.locator('[data-console-theme]')).toHaveCSS('background-color', 'rgb(9, 9, 11)');
  const create = page.getByRole('button', { name: 'Crea chiave', exact: true });
  await expect(create).toHaveCSS('background-color', 'rgb(255, 105, 0)');
  await expect(create).toHaveCSS('color', 'rgb(9, 9, 11)');
  await create.hover();
  await expect(create).toHaveCSS('background-color', 'rgb(209, 89, 5)');
  await page.getByRole('button', { name: 'Revoca la chiave chiave-demo' }).click();
  const dialog = page.getByRole('dialog');
  await expect(dialog).toHaveCSS('background-color', 'rgb(24, 24, 27)');
  await expect(dialog).toHaveCSS('color', 'rgb(250, 250, 250)');
  expect(
    await dialog.evaluate((element) =>
      getComputedStyle(element).getPropertyValue('--color-backdrop').trim().toLowerCase(),
    ),
  ).toMatch(/^#000(000)?$/);
  expect(
    await dialog.evaluate((element) => getComputedStyle(element, '::backdrop').backgroundColor),
  ).toMatch(/[/,]\s*0\.6(?:0*)\)/);
  await dialog.getByRole('button', { name: 'Annulla' }).click();
  await expect(dialog).toHaveCount(0);
});
