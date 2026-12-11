import { expect, test, type Locator } from '@playwright/test';
import { demoCompany, demoUser, mockAuthApi } from './support';

const companySelect = '#shell-company-select';
const projectSelect = '#shell-project-select';

const companyPlaceholder = "Seleziona un'azienda";
const projectPlaceholder = 'Seleziona un progetto';

test.use({ colorScheme: 'light' });

async function computedOpacity(select: Locator): Promise<string> {
  return select.evaluate((element) => getComputedStyle(element).opacity);
}

async function expectTransparentHitTarget(select: Locator): Promise<void> {
  expect(await computedOpacity(select)).toBe('0');
  const label = select.locator('xpath=..');
  const selectBox = await select.boundingBox();
  const labelBox = await label.boundingBox();
  expect(selectBox?.height).toBeCloseTo(44);
  expect(selectBox).toEqual(labelBox);
}

async function expectPlaceholderShown(select: Locator, placeholder: string): Promise<void> {
  const label = select.locator('xpath=..');
  await expect(label.locator('span[aria-hidden="true"]')).toHaveText(placeholder);
  await expect(label.locator('span[aria-hidden="true"]')).toBeVisible();
}

test.describe('header context selectors', () => {
  test('keeps disabled selects transparent over the placeholders in both themes', async ({
    page,
  }) => {
    await mockAuthApi(page, {
      requests: [],
      user: demoUser,
      management: { companies: [], projects: [] },
    });

    await page.goto('/console/dashboard/');

    const company = page.locator(companySelect);
    const project = page.locator(projectSelect);
    await expect(company).toBeDisabled();
    await expect(project).toBeDisabled();
    await expect(company).toHaveAccessibleName('Azienda');
    await expect(project).toHaveAccessibleName('Progetto');
    await expect(company).toHaveValue('');
    await expect(project).toHaveValue('');

    const themeSwitch = page.getByRole('banner').getByRole('switch');
    await expect(themeSwitch).toBeVisible();
    for (const mode of ['dark', 'light']) {
      await themeSwitch.click();
      await expect(page.locator('[data-console-theme]')).toHaveAttribute(
        'data-console-theme',
        mode,
      );
      await expectTransparentHitTarget(company);
      await expectTransparentHitTarget(project);
      await expectPlaceholderShown(company, companyPlaceholder);
      await expectPlaceholderShown(project, projectPlaceholder);
    }
  });

  test('keeps the enabled company select transparent while the project placeholder shows', async ({
    page,
  }) => {
    await mockAuthApi(page, {
      requests: [],
      user: demoUser,
      management: { companies: [demoCompany], projects: [] },
    });

    await page.goto('/console/dashboard/');

    const company = page.locator(companySelect);
    const project = page.locator(projectSelect);
    await expect(company).toBeEnabled();
    await expect(project).toBeDisabled();
    await expect(company).toHaveValue(demoCompany.id);
    await expect(project).toHaveValue('');
    await expectPlaceholderShown(company, demoCompany.name);
    await expectPlaceholderShown(project, projectPlaceholder);
    expect(await computedOpacity(company)).toBe('0');
    expect(await computedOpacity(project)).toBe('0');
  });
});
