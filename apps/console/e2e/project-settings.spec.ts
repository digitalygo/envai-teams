import { expect, test, type Page } from '@playwright/test';
import billingMessages from '../messages/it/billing.json';
import commonMessages from '../messages/it/common.json';
import projectMembersMessages from '../messages/it/project-members.json';
import settingsMessages from '../messages/it/settings.json';
import tenancyMessages from '../messages/it/tenancy.json';
import {
  assignmentFor,
  disabledBillingStub,
  giuliaMember,
  mockProjectSettingsApi,
  paoloMember,
  pendingDeleteStub,
  projectSettingsSpendLimit,
  projectSettingsSelfMember,
  type ProjectSettingsFixtureOptions,
} from './project-settings-fixtures';
import { demoCompany, demoProject, requestsTo, type LoggedRequest } from './support';

const metadata = settingsMessages.project.metadata;
const deletion = settingsMessages.project.deletion;
const feedback = settingsMessages.project.feedback;

async function openProjectSettings(page: Page, options: ProjectSettingsFixtureOptions = {}) {
  const fixture = await mockProjectSettingsApi(page, options);
  await page.goto(`/console/settings/project/?company=${demoCompany.id}&project=${demoProject.id}`);
  await expect(
    page.getByRole('heading', { level: 1, name: settingsMessages.project.title }),
  ).toBeVisible();
  return fixture;
}

function projectRequests(requests: LoggedRequest[], method: string) {
  return requestsTo(requests, `/api/v1/projects/${demoProject.id}`).filter(
    (request) =>
      request.method === method &&
      !request.url.includes('/members') &&
      !request.url.includes('/spend-limit'),
  );
}

test.describe('project settings', () => {
  test('renders general data, project users, spending limit and deletion in order', async ({
    page,
  }, testInfo) => {
    await page.setViewportSize({ width: 1356, height: 849 });
    const fixture = await openProjectSettings(page);

    await expect(page.getByRole('navigation', { name: 'Percorso' })).toHaveCount(0);
    const headings = page.locator('main h2');
    await expect(headings.nth(0)).toHaveText(metadata.title);
    await expect(headings.nth(1)).toHaveText(projectMembersMessages.title);
    await expect(headings.nth(2)).toHaveText(settingsMessages.project.limitTitle);
    await expect(headings.nth(3)).toHaveText(deletion.title);

    const table = page.getByRole('table', { name: projectMembersMessages.listLabel });
    const adminBadge = table.getByText(projectMembersMessages.badges.admin, { exact: true });
    const companyBadge = table.getByText(projectMembersMessages.badges.companyAccess, {
      exact: true,
    });

    for (const [left, right] of [
      [adminBadge, companyBadge],
      [headings.nth(2), page.getByRole('button', { name: billingMessages.limits.editAction })],
      [headings.nth(3), page.getByRole('button', { name: deletion.action })],
    ] as const) {
      await expect(left).toBeVisible();
      await expect(right).toBeVisible();
      const leftBounds = (await left.boundingBox())!;
      const rightBounds = (await right.boundingBox())!;
      expect(rightBounds.x).toBeGreaterThanOrEqual(leftBounds.x + leftBounds.width);
      expect(
        Math.abs(leftBounds.y + leftBounds.height / 2 - rightBounds.y - rightBounds.height / 2),
      ).toBeLessThan(2);
    }
    await expect(
      page.getByText('Elimina definitivamente questo progetto', { exact: false }),
    ).toHaveCount(0);
    expect(projectRequests(fixture.requests, 'DELETE')).toHaveLength(0);
    expect(requestsTo(fixture.requests, '/billing/wallet')).toHaveLength(0);
    expect(requestsTo(fixture.requests, '/api-keys')).toHaveLength(0);
    expect(requestsTo(fixture.requests, '/members').filter((r) => r.method !== 'GET')).toHaveLength(
      0,
    );

    await page.screenshot({ path: testInfo.outputPath('desktop.png'), fullPage: true });
  });

  test('renames the project and updates the selector immediately', async ({ page }) => {
    const fixture = await openProjectSettings(page);

    const nameField = page.getByLabel(metadata.nameLabel);
    await nameField.fill('Progetto rinominato');
    await page.getByRole('button', { name: metadata.saveAction }).click();

    await expect(page.getByText(metadata.saved)).toBeVisible();
    await expect(nameField).toHaveValue('Progetto rinominato');
    await expect(
      page.locator('#shell-project-select option').filter({ hasText: 'Progetto rinominato' }),
    ).toHaveCount(1);

    const puts = projectRequests(fixture.requests, 'PUT');
    expect(puts).toHaveLength(1);
    expect(puts[0]?.body).toEqual({
      name: 'Progetto rinominato',
      description: demoProject.description,
    });
    expect(puts[0]?.headers['x-csrf-token']).toBeTruthy();
  });

  test('assigns a company member through the keyboard typeahead', async ({ page }) => {
    const fixture = await openProjectSettings(page);

    const typeahead = page.getByRole('combobox', {
      name: projectMembersMessages.assign.fieldLabel,
    });
    await typeahead.fill('paolo');
    const listbox = page.getByRole('listbox', { name: projectMembersMessages.assign.listLabel });
    await expect(listbox).toBeVisible();
    await expect(listbox.getByRole('option')).toHaveCount(1);

    await typeahead.press('Escape');
    await expect(listbox).toHaveCount(0);

    await typeahead.clear();
    await typeahead.fill('paolo');
    await typeahead.press('ArrowDown');
    await typeahead.press('Enter');
    await expect(typeahead).toHaveValue(paoloMember.name ?? '');

    await page.getByRole('button', { name: projectMembersMessages.assign.submit }).click();
    await expect(
      page.getByText(
        projectMembersMessages.assign.assigned.replace('{email}', paoloMember.email ?? ''),
      ),
    ).toBeVisible();
    await expect(
      page
        .getByRole('table', { name: projectMembersMessages.listLabel })
        .getByText('paolo@example.com'),
    ).toBeVisible();

    const assigns = requestsTo(fixture.requests, `/members/${paoloMember.user_id}`).filter(
      (request) => request.method === 'PUT',
    );
    expect(assigns).toHaveLength(1);
    expect(assigns[0]?.headers['x-csrf-token']).toBeTruthy();
  });

  for (const width of [1280, 390]) {
    test(`keeps a failed assignment ready to retry with one top banner at ${width}px`, async ({
      page,
    }, testInfo) => {
      await page.setViewportSize({ width, height: 720 });
      const fixture = await openProjectSettings(page, {
        assignMember: {
          status: 403,
          body: { error: { type: 'forbidden', message: 'Forbidden.' } },
        },
      });
      const input = page.getByRole('combobox', { name: projectMembersMessages.assign.fieldLabel });
      const submit = page.getByRole('button', { name: projectMembersMessages.assign.submit });
      await expect(input).toBeEnabled();
      for (let i = 0; i < 40 && !(await input.evaluate((el) => el.matches(':focus'))); i++) {
        await page.keyboard.press('Tab');
      }
      await expect(input).toBeFocused();
      await page.keyboard.type('paolo');
      await expect(page.getByRole('option', { name: /Paolo/ })).toBeVisible();
      await page.keyboard.press('ArrowDown');
      await page.keyboard.press('Enter');
      await page.keyboard.press('Tab');
      await expect(submit).toBeFocused();
      await page.keyboard.press('Enter');

      const banner = page.locator('[data-save-outcome=error]');
      await expect(banner.getByRole('alert')).toHaveText(commonMessages.errors.forbidden);
      await expect(page.getByRole('alert').filter({ hasText: /\S/ })).toHaveCount(1);
      await expect(banner).toHaveClass(/text-danger/);
      await expect(banner).toBeInViewport({ ratio: 1 });
      expect((await banner.boundingBox())!.y).toBeLessThan(144);
      await expect(input).toHaveValue(paoloMember.name ?? '');
      await expect(submit).toBeEnabled();
      const writes = fixture.requests.filter((request) => request.method !== 'GET');
      expect(writes).toEqual([
        expect.objectContaining({
          method: 'PUT',
          url: new URL(
            `/api/v1/projects/${demoProject.id}/members/${paoloMember.user_id}`,
            page.url(),
          ).href,
        }),
      ]);
      await testInfo.attach('assignment-error', {
        body: await page.screenshot(),
        contentType: 'image/png',
      });
    });
  }

  test('states disabled billing without inventing limits or wallet reads', async ({ page }) => {
    const fixture = await openProjectSettings(page, { spendLimit: disabledBillingStub() });

    await expect(
      page.getByRole('heading', { level: 2, name: settingsMessages.project.limitTitle }),
    ).toBeVisible();
    await expect(page.getByText(billingMessages.limits.disabledTitle).first()).toBeVisible();
    await expect(page.getByRole('button', { name: billingMessages.limits.editAction })).toHaveCount(
      0,
    );
    expect(requestsTo(fixture.requests, '/billing/wallet')).toHaveLength(0);
    expect(requestsTo(fixture.requests, '/api-keys')).toHaveLength(0);
  });

  test('guards the deletion with the exact name and reports pending cleanup', async ({ page }) => {
    const fixture = await openProjectSettings(page, {
      projects: [demoProject],
      deleteProject: pendingDeleteStub(),
    });

    await page.getByRole('button', { name: deletion.action }).click();
    const dialog = page.getByRole('dialog');
    await expect(dialog).toBeVisible();
    await expect(dialog.getByText(deletion.confirmWarning)).toBeVisible();

    const confirm = dialog.getByRole('button', { name: deletion.confirmAction });
    const confirmation = dialog.getByLabel(deletion.confirmNameLabel);
    await expect(confirm).toBeDisabled();
    await confirmation.fill(demoProject.name.toLowerCase());
    await expect(confirm).toBeDisabled();
    expect(projectRequests(fixture.requests, 'DELETE')).toHaveLength(0);

    await confirmation.fill(demoProject.name);
    await expect(confirm).toBeEnabled();
    await confirm.click();

    await page.waitForURL(new RegExp(`/console/dashboard/\\?company=${demoCompany.id}`));
    await expect(
      page.getByText(feedback.pendingBody.replace('{name}', demoProject.name)),
    ).toBeVisible();
    await expect(
      page.getByText(feedback.completedBody.replace('{name}', demoProject.name)),
    ).toHaveCount(0);
    await expect(page.getByText(tenancyMessages.states.noProjectsTitle)).toBeVisible();

    const deletes = projectRequests(fixture.requests, 'DELETE');
    expect(deletes).toHaveLength(1);
    expect(deletes[0]?.body).toBeNull();
    expect(deletes[0]?.headers['x-csrf-token']).toBeTruthy();
  });

  test('points the keys warning link at the scoped console api-keys page', async ({ page }) => {
    const fixture = await openProjectSettings(page, {
      projectMembers: [assignmentFor(paoloMember)],
    });

    await page
      .getByRole('button', {
        name: projectMembersMessages.removeActionFor.replace('{email}', paoloMember.email ?? ''),
      })
      .click();
    const dialog = page.getByRole('dialog');
    await expect(dialog).toBeVisible();
    await expect(dialog.getByText(projectMembersMessages.remove.keysWarning)).toBeVisible();

    const keysLink = dialog.getByRole('link', { name: projectMembersMessages.remove.keysLink });
    await expect(keysLink).toHaveAttribute(
      'href',
      `/console/api-keys/?company=${demoCompany.id}&project=${demoProject.id}`,
    );

    await dialog.getByRole('button', { name: projectMembersMessages.remove.cancel }).click();
    await expect(dialog).toHaveCount(0);
    expect(new URL(page.url()).pathname).toBe('/console/settings/project/');
    expect(projectRequests(fixture.requests, 'DELETE')).toHaveLength(0);
    expect(requestsTo(fixture.requests, '/api-keys')).toHaveLength(0);
  });

  test('scrolls keyboard-highlighted typeahead options into view inside the list', async ({
    page,
  }, testInfo) => {
    const directory = Array.from({ length: 9 }, (_, index) => ({
      id: `cmb_01j5settingsmemberdir${String(index).padStart(2, '0')}`,
      company_id: demoCompany.id,
      user_id: `usr_01j5typedirectory${String(index).padStart(2, '0')}`,
      name: `Membro Tipo ${index + 1}`,
      email: `membro.tipo${index + 1}@example.com`,
      role: 'user' as const,
      created_at: '2026-10-25T09:00:00.000000Z',
      updated_at: '2026-10-25T09:00:00.000000Z',
    }));
    const fixture = await openProjectSettings(page, {
      companyMembers: [projectSettingsSelfMember, ...directory],
    });

    const typeahead = page.getByRole('combobox', {
      name: projectMembersMessages.assign.fieldLabel,
    });
    await typeahead.fill('membro tipo');
    const listbox = page.getByRole('listbox', { name: projectMembersMessages.assign.listLabel });
    await expect(listbox).toBeVisible();
    await expect(listbox.getByRole('option')).toHaveCount(directory.length);

    for (let index = 0; index < directory.length - 1; index += 1) {
      await typeahead.press('ArrowDown');
    }

    const activeId = await typeahead.getAttribute('aria-activedescendant');
    expect(activeId).toBeTruthy();
    const activeOption = page.locator(`[id="${activeId}"]`);
    const listboxBox = await listbox.boundingBox();
    const optionBox = await activeOption.boundingBox();
    expect(listboxBox).not.toBeNull();
    expect(optionBox).not.toBeNull();
    expect(optionBox!.y).toBeGreaterThanOrEqual(listboxBox!.y - 1);
    expect(optionBox!.y + optionBox!.height).toBeLessThanOrEqual(
      listboxBox!.y + listboxBox!.height + 1,
    );

    const activeName = (await activeOption.innerText()).split('\n')[0] ?? '';
    expect(directory.some((member) => member.name === activeName)).toBe(true);
    await page.screenshot({ path: testInfo.outputPath('typeahead.png') });

    await typeahead.press('Escape');
    await expect(listbox).toHaveCount(0);

    for (let index = 0; index < directory.length - 1; index += 1) {
      await typeahead.press('ArrowDown');
    }
    const reopenedId = await typeahead.getAttribute('aria-activedescendant');
    expect(reopenedId).toBeTruthy();
    const reopenedName =
      (await page.locator(`[id="${reopenedId}"]`).innerText()).split('\n')[0] ?? '';
    await typeahead.press('Enter');
    await expect(typeahead).toHaveValue(reopenedName);

    await page.getByRole('button', { name: projectMembersMessages.assign.submit }).click();
    const selected = directory.find((member) => member.name === reopenedName);
    expect(selected).toBeDefined();
    await expect(
      page.getByText(
        projectMembersMessages.assign.assigned.replace('{email}', selected!.email ?? ''),
      ),
    ).toBeVisible();
    const assigns = requestsTo(fixture.requests, `/members/${selected!.user_id}`).filter(
      (request) => request.method === 'PUT',
    );
    expect(assigns).toHaveLength(1);
    expect(assigns[0]?.headers['x-csrf-token']).toBeTruthy();
  });

  test('keeps the page usable on a small viewport', async ({ page }, testInfo) => {
    await page.setViewportSize({ width: 375, height: 667 });
    await openProjectSettings(page, {
      projectMembers: [assignmentFor(paoloMember), assignmentFor(giuliaMember)],
    });

    await expect(page.getByRole('heading', { level: 2, name: metadata.title })).toBeVisible();
    await expect(
      page.getByRole('heading', { level: 2, name: settingsMessages.project.limitTitle }),
    ).toBeVisible();
    const overflow = await page.evaluate(
      () => document.documentElement.scrollWidth - window.innerWidth,
    );
    expect(overflow).toBeLessThanOrEqual(0);

    const table = page.getByRole('table', { name: projectMembersMessages.listLabel });
    await expect(table).toBeVisible();
    const wrapper = table.locator('xpath=..');
    const wrapperBox = await wrapper.boundingBox();
    expect(wrapperBox).not.toBeNull();

    const removeButton = page.getByRole('button', {
      name: projectMembersMessages.removeActionFor.replace('{email}', paoloMember.email ?? ''),
    });
    await removeButton.scrollIntoViewIfNeeded();
    await expect(removeButton).toBeVisible();
    const buttonBox = await removeButton.boundingBox();
    expect(buttonBox?.x ?? Number.NaN).toBeGreaterThanOrEqual(wrapperBox!.x - 1);
    expect((buttonBox?.x ?? Number.NaN) + (buttonBox?.width ?? 0)).toBeLessThanOrEqual(
      wrapperBox!.x + wrapperBox!.width + 1,
    );

    const badge = table.getByText(projectMembersMessages.badges.assigned).first();
    await badge.scrollIntoViewIfNeeded();
    const badgeBox = await badge.boundingBox();
    expect(badgeBox?.x ?? Number.NaN).toBeGreaterThanOrEqual(wrapperBox!.x - 1);
    expect((badgeBox?.x ?? Number.NaN) + (badgeBox?.width ?? 0)).toBeLessThanOrEqual(
      wrapperBox!.x + wrapperBox!.width + 1,
    );

    const overflowAfterScroll = await page.evaluate(
      () => document.documentElement.scrollWidth - window.innerWidth,
    );
    expect(overflowAfterScroll).toBeLessThanOrEqual(0);

    await removeButton.focus();
    await page.keyboard.press('Enter');
    const removeDialog = page.getByRole('dialog');
    await expect(removeDialog).toBeVisible();
    await removeDialog.getByRole('button', { name: projectMembersMessages.remove.cancel }).click();
    await expect(removeDialog).toHaveCount(0);

    await page.screenshot({ path: testInfo.outputPath('mobile.png'), fullPage: true });

    await page.getByRole('button', { name: deletion.action }).click();
    await expect(page.getByRole('dialog')).toBeVisible();
    await expect(
      page.getByRole('dialog').getByRole('button', { name: deletion.confirmAction }),
    ).toBeVisible();
  });

  test('keeps assigned users away from the members section and deletion', async ({ page }) => {
    const fixture = await openProjectSettings(page, {
      company: { ...demoCompany, role: 'user' },
      spendLimit: {
        status: 200,
        body: { data: { ...projectSettingsSpendLimit(), can_manage: false } },
      },
    });

    await expect(page.getByText(metadata.readOnlyNote)).toBeVisible();
    await expect(page.getByRole('button', { name: metadata.saveAction })).toHaveCount(0);
    await expect(page.getByRole('table', { name: projectMembersMessages.listLabel })).toHaveCount(
      0,
    );
    await expect(page.getByRole('button', { name: deletion.action })).toHaveCount(0);
    const headings = page.locator('main h2');
    await expect(headings.nth(0)).toHaveText(metadata.title);
    await expect(headings.nth(1)).toHaveText(settingsMessages.project.limitTitle);
    await expect(headings.nth(2)).toHaveCount(0);
    expect(requestsTo(fixture.requests, '/members')).toHaveLength(0);
  });
});
