import { expect, test } from '@playwright/test';
import { demoCompany, demoProject, demoUser, mockAuthApi } from './support';

test('shows the Envai logo without duplicating the console name on desktop and mobile', async ({
  page,
}) => {
  await page.emulateMedia({ colorScheme: 'light' });
  await page.setViewportSize({ width: 1142, height: 849 });
  await mockAuthApi(page, { requests: [], user: demoUser });
  await page.goto(`/console/account/?company=${demoCompany.id}&project=${demoProject.id}`);

  const sidebar = page.getByRole('complementary');
  const logo = sidebar.locator('img[src="/console/brand/envai-logo.svg"]');
  await expect(sidebar.getByText('Envai Teams', { exact: true })).toBeVisible();
  const nav = sidebar.getByRole('navigation', { name: 'Sezioni della console' });
  await expect(nav.getByText('Progetto', { exact: true })).toHaveCount(0);
  const overviewItem = nav.getByRole('link', { name: 'Panoramica', exact: true });
  const desktop = await overviewItem.boundingBox();
  expect(desktop?.height).toBeCloseTo(34.75, 1);
  expect(
    await sidebar.evaluate((element) => element.scrollHeight - element.clientHeight),
  ).toBeLessThanOrEqual(1);

  await expect(logo).toBeVisible();
  await expect(logo).toHaveAttribute('alt', '');
  await expect
    .poll(() => logo.evaluate((image: HTMLImageElement) => image.naturalWidth))
    .toBeGreaterThan(0);

  const themeToggle = page.getByRole('switch', { name: 'Tema scuro' });
  await expect(themeToggle).not.toBeChecked();
  await themeToggle.click();
  await expect(themeToggle).toBeChecked();
  await expect(logo).toBeVisible();
  await expect(logo).toHaveCSS('width', '36px');

  await page.setViewportSize({ width: 390, height: 844 });
  expect((await overviewItem.boundingBox())?.height).toBeGreaterThanOrEqual(44);
  await expect(logo).toBeVisible();
  await expect(logo).toHaveCSS('width', '36px');
  await expect(sidebar.getByText('Envai Teams', { exact: true })).toBeVisible();
});
