import { expect, test } from '@playwright/test';
import settingsMessages from '../messages/it/settings.json';
import shellMessages from '../messages/it/shell.json';
import {
  companyInvitationFixture,
  companyMemberFixture,
  mockCompanySettingsApi,
  otherCompanyMemberFixture,
  unverifiedCompanySettingsUser,
} from './company-settings-fixtures';
import {
  appAlert,
  demoCompany,
  demoProject,
  demoUser,
  requestsTo,
  type MockCompany,
} from './support';

const members = settingsMessages.company.members;
const invitations = settingsMessages.company.invitations;

function invitationRequests(requests: Parameters<typeof requestsTo>[0]) {
  return requestsTo(requests, '/invitations');
}

function memberRequests(requests: Parameters<typeof requestsTo>[0]) {
  return requestsTo(requests, '/members');
}

function companiesListGets(requests: Parameters<typeof requestsTo>[0]) {
  return requests.filter(
    (request) => request.method === 'GET' && /\/api\/v1\/companies(?:\?|$)/.test(request.url),
  );
}

test.describe('company invitation settings', () => {
  test('lists, creates, resends and revokes invitations without a project or real email delivery', async ({
    page,
  }) => {
    const fixture = await mockCompanySettingsApi(page, {
      invitations: [companyInvitationFixture],
    });

    await page.goto('/console/settings/company/');
    await expect(
      page.getByRole('heading', { level: 1, name: 'Impostazioni aziendali' }),
    ).toBeVisible();
    await expect(page.getByText(companyInvitationFixture.email)).toBeVisible();
    await expect(page.getByText(/nessun progetto/i)).toHaveCount(0);

    await page.getByRole('button', { name: 'Invita', exact: true }).first().click();
    const createDialog = page.getByRole('dialog');
    const role = createDialog.getByLabel('Ruolo');
    await expect(role.locator('option')).toHaveCount(2);
    await page.getByLabel('Indirizzo email').fill('collega@example.com');
    await role.selectOption('admin');
    await createDialog.getByRole('button', { name: 'Invita', exact: true }).click();
    await expect(
      page.getByText("Invito creato. La consegna dell'email non è confermata."),
    ).toBeVisible();

    const create = fixture.requests.find(
      (request) => request.method === 'POST' && request.url.endsWith('/invitations'),
    );
    expect(create?.body).toEqual({ email: 'collega@example.com', role: 'admin' });
    expect(create?.headers['x-csrf-token']).toBeTruthy();
    expect(create?.headers.authorization).toBeUndefined();

    await page
      .getByRole('button', {
        name: `Invia di nuovo l'invito per ${companyInvitationFixture.email}`,
      })
      .click();
    await expect(
      page.getByText(/Il link precedente non è più valido.*consegna dell'email non è confermata/),
    ).toBeVisible();
    const resend = fixture.requests.find((request) => request.url.endsWith('/resend'));
    expect(resend?.method).toBe('POST');
    expect(resend?.headers['x-csrf-token']).toBeTruthy();

    await page
      .getByRole('button', { name: `Revoca l'invito per ${companyInvitationFixture.email}` })
      .click();
    const revokeDialog = page.getByRole('dialog');
    await expect(revokeDialog).toBeVisible();
    await revokeDialog.getByRole('button', { name: 'Revoca invito' }).click();
    await expect(page.getByText(companyInvitationFixture.email)).toHaveCount(0);
    const revoke = fixture.requests.find((request) => request.method === 'DELETE');
    expect(revoke?.headers['x-csrf-token']).toBeTruthy();
    expect(revoke?.headers.authorization).toBeUndefined();
    expect(
      invitationRequests(fixture.requests).filter((request) => request.method === 'DELETE'),
    ).toHaveLength(1);
    await expect(page.locator('body')).not.toContainText(/email inviata|token/i);
  });

  test('paginates the company invitation list from Laravel metadata', async ({ page }) => {
    const invitations = Array.from({ length: 11 }, (_, index) => ({
      ...companyInvitationFixture,
      id: `cin_page_${index}`,
      email: `persona${index}@example.com`,
    }));
    const fixture = await mockCompanySettingsApi(page, { invitations });

    await page.goto('/console/settings/company/');
    await expect(page.getByText('persona0@example.com')).toBeVisible();
    await expect(page.getByText('persona10@example.com')).toHaveCount(0);
    await page.getByRole('button', { name: 'Successiva' }).click();
    await expect(page.getByText('persona10@example.com')).toBeVisible();
    await expect(page.getByText('Pagina 2 di 2')).toBeVisible();
    expect(invitationRequests(fixture.requests)).toHaveLength(2);
  });

  test('does not expose invitations to a company user', async ({ page }) => {
    const userCompany: MockCompany = { ...demoCompany, role: 'user' };
    const userFixture = await mockCompanySettingsApi(page, { company: userCompany });

    await page.goto('/console/settings/company/');
    await expect(page.getByText(settingsMessages.company.accessDeniedBody)).toBeVisible();
    expect(invitationRequests(userFixture.requests)).toHaveLength(0);
    expect(memberRequests(userFixture.requests)).toHaveLength(0);
  });

  test('does not fetch invitations for an unverified user', async ({ page }) => {
    const fixture = await mockCompanySettingsApi(page, {
      user: unverifiedCompanySettingsUser,
      company: demoCompany,
    });

    await page.goto('/console/settings/company/');
    await expect(
      page.getByText('Devi verificare il tuo indirizzo email per usare le funzioni di gestione.'),
    ).toBeVisible();
    expect(invitationRequests(fixture.requests)).toHaveLength(0);
  });

  test('allows a super admin and does not query an explicitly unknown company', async ({
    page,
  }) => {
    const fixture = await mockCompanySettingsApi(page, {
      user: { ...demoUser, is_super_admin: true },
      company: { ...demoCompany, role: 'user' },
    });

    await page.goto('/console/settings/company/');
    await expect(page.getByText(companyInvitationFixture.email)).toBeVisible();
    expect(invitationRequests(fixture.requests)).toHaveLength(1);

    await page.goto(`/console/settings/company/?company=cmp_unknown`);
    await expect(page.getByText('Azienda non disponibile')).toBeVisible();
    expect(invitationRequests(fixture.requests)).toHaveLength(1);
  });

  test('manages members in an accessible table with truthful confirmations', async ({ page }) => {
    const fixture = await mockCompanySettingsApi(page, {
      members: [companyMemberFixture, otherCompanyMemberFixture],
    });

    await page.goto('/console/settings/company/');
    const membersTable = page.getByRole('table', { name: members.listLabel });
    await expect(membersTable).toBeVisible();
    for (const header of [
      members.columns.name,
      members.columns.email,
      members.columns.role,
      members.columns.actions,
    ]) {
      await expect(membersTable.getByRole('columnheader', { name: header })).toBeVisible();
    }
    const invitationsTable = page.getByRole('table', { name: invitations.listLabel });
    await expect(
      invitationsTable.getByRole('columnheader', { name: invitations.columns.status }),
    ).toBeVisible();
    await expect(
      membersTable
        .getByRole('row', { name: new RegExp(demoUser.name) })
        .getByText(members.selfBadge),
    ).toBeVisible();

    await page
      .getByLabel(members.roleSelectLabel.replace('{email}', otherCompanyMemberFixture.email ?? ''))
      .selectOption('admin');
    const roleDialog = page.getByRole('dialog');
    await expect(roleDialog.getByText(/paolo@example\.com/)).toBeVisible();
    await roleDialog.getByRole('button', { name: members.roleConfirm }).click();
    await expect(page.getByText(members.roleUpdated)).toBeVisible();
    const put = memberRequests(fixture.requests).find((request) => request.method === 'PUT');
    expect(put?.url).toContain(`/members/${otherCompanyMemberFixture.user_id}`);
    expect(put?.body).toEqual({ role: 'admin' });
    expect(put?.headers['x-csrf-token']).toBeTruthy();
    expect(put?.headers.authorization).toBeUndefined();
    await expect(
      page.getByLabel(
        members.roleSelectLabel.replace('{email}', otherCompanyMemberFixture.email ?? ''),
      ),
    ).toHaveValue('admin');

    await page
      .getByRole('button', {
        name: members.removeActionFor.replace('{email}', otherCompanyMemberFixture.email ?? ''),
      })
      .click();
    const removeDialog = page.getByRole('dialog');
    await expect(
      removeDialog.getByText(
        members.removeDescription.replace('{email}', otherCompanyMemberFixture.email ?? ''),
      ),
    ).toBeVisible();
    await removeDialog.getByRole('button', { name: members.cancel }).click();
    expect(
      memberRequests(fixture.requests).filter((request) => request.method === 'DELETE'),
    ).toHaveLength(0);

    await page
      .getByRole('button', {
        name: members.removeActionFor.replace('{email}', otherCompanyMemberFixture.email ?? ''),
      })
      .click();
    await page.getByRole('dialog').getByRole('button', { name: members.removeConfirm }).click();
    await expect(page.getByText(otherCompanyMemberFixture.email ?? '')).toHaveCount(0);
    const del = memberRequests(fixture.requests).find((request) => request.method === 'DELETE');
    expect(del?.url).toContain(`/members/${otherCompanyMemberFixture.user_id}`);
    expect(del?.headers['x-csrf-token']).toBeTruthy();
    expect(del?.headers.authorization).toBeUndefined();
  });

  test('keeps the member row and states the admin requirement after a 409 conflict', async ({
    page,
  }) => {
    const fixture = await mockCompanySettingsApi(page, {
      members: [companyMemberFixture, otherCompanyMemberFixture],
      removeMember: {
        status: 409,
        body: { error: { type: 'conflict', message: 'A company must retain at least one admin.' } },
      },
    });

    await page.goto('/console/settings/company/');
    await page
      .getByRole('button', {
        name: members.removeActionFor.replace('{email}', otherCompanyMemberFixture.email ?? ''),
      })
      .click();
    await page.getByRole('dialog').getByRole('button', { name: members.removeConfirm }).click();

    await expect(appAlert(page)).toHaveText(members.lastAdminError);
    await expect(
      page
        .getByRole('table', { name: members.listLabel })
        .getByRole('cell', { name: otherCompanyMemberFixture.email ?? '', exact: true }),
    ).toBeVisible();
    expect(
      memberRequests(fixture.requests).filter((request) => request.method === 'DELETE'),
    ).toHaveLength(1);
  });

  test('excludes accepted invitations through the server filter before pagination', async ({
    page,
  }) => {
    const accepted: typeof companyInvitationFixture = {
      ...companyInvitationFixture,
      id: 'cin_accepted00000000000000000a',
      email: 'accettata@example.com',
      status: 'accepted',
      accepted_user_id: 'usr_accepted000000000000000',
      accepted_at: '2026-10-25T10:15:00.000000Z',
    };
    const fixture = await mockCompanySettingsApi(page, {
      invitations: [companyInvitationFixture, accepted],
    });

    await page.goto('/console/settings/company/');

    await expect(page.getByText(companyInvitationFixture.email)).toBeVisible();
    await expect(page.getByText(accepted.email)).toHaveCount(0);
    await expect(page.getByRole('navigation', { name: invitations.pagination.label })).toHaveCount(
      0,
    );
    const listGet = invitationRequests(fixture.requests).find(
      (request) => request.method === 'GET',
    );
    expect(listGet?.url).toContain('exclude_accepted=1');
  });

  test('navigates to company settings from the user menu link after warming the cache', async ({
    page,
  }) => {
    const fixture = await mockCompanySettingsApi(page, {
      members: [companyMemberFixture, otherCompanyMemberFixture],
      projects: [demoProject],
    });

    await page.goto('/console/dashboard/');
    await expect(page.getByRole('heading', { level: 1, name: 'Panoramica' })).toBeVisible();
    await page.evaluate(() => {
      (window as unknown as { __consoleSpaMarker?: string }).__consoleSpaMarker = 'warm';
    });

    await page.getByRole('button', { name: 'Menu utente' }).click();
    await page
      .getByRole('menu', { name: 'Menu utente' })
      .getByRole('menuitem', { name: shellMessages.nav.companySettings })
      .click();

    await expect(
      page.getByRole('heading', { level: 1, name: settingsMessages.company.title }),
    ).toBeVisible();
    await expect(page.getByRole('table', { name: members.listLabel })).toBeVisible();
    expect(
      await page.evaluate(
        () => (window as unknown as { __consoleSpaMarker?: string }).__consoleSpaMarker,
      ),
    ).toBe('warm');
    expect(companiesListGets(fixture.requests).length).toBeGreaterThanOrEqual(2);
  });
});

test.describe('company settings header layout on desktop', () => {
  test.use({ viewport: { width: 1440, height: 900 } });

  test('aligns the create action with the company heading and the main content right edge', async ({
    page,
  }) => {
    await mockCompanySettingsApi(page, {
      invitations: [companyInvitationFixture],
      members: [companyMemberFixture, otherCompanyMemberFixture],
    });

    await page.goto('/console/settings/company/');

    const createAction = page.getByRole('button', { name: invitations.createAction }).first();
    const heading = page.getByRole('heading', { level: 1, name: settingsMessages.company.title });
    await expect(page.getByRole('navigation', { name: 'Percorso' })).toHaveCount(0);
    await expect(createAction).toBeVisible();
    await expect(heading).toBeVisible();
    await expect(page.getByText(/Gestisci membri e inviti per/)).toHaveCount(0);
    expect(await createAction.evaluate((element) => element.closest('nav') === null)).toBe(true);

    const actionBox = await createAction.boundingBox();
    const headingBox = await heading.boundingBox();
    expect(actionBox).not.toBeNull();
    expect(headingBox).not.toBeNull();

    const headingCenter = (headingBox?.y ?? 0) + (headingBox?.height ?? 0) / 2;
    const actionCenter = (actionBox?.y ?? 0) + (actionBox?.height ?? 0) / 2;
    expect(Math.abs(actionCenter - headingCenter)).toBeLessThanOrEqual(2);

    const headingRowBox = await heading.locator('..').boundingBox();
    expect(headingRowBox).not.toBeNull();
    const contentRight = (headingRowBox?.x ?? 0) + (headingRowBox?.width ?? 0);
    const actionRight = (actionBox?.x ?? 0) + (actionBox?.width ?? 0);
    expect(Math.abs(actionRight - contentRight)).toBeLessThanOrEqual(2);
    expect(actionBox?.x ?? 0).toBeGreaterThan((headingBox?.x ?? 0) + (headingBox?.width ?? 0));
  });

  test('shows the invitation table above the member users table', async ({ page }) => {
    await mockCompanySettingsApi(page, {
      invitations: [companyInvitationFixture],
      members: [companyMemberFixture, otherCompanyMemberFixture],
    });

    await page.goto('/console/settings/company/');
    const invitationsTable = page.getByRole('table', { name: invitations.listLabel });
    const membersTable = page.getByRole('table', { name: members.listLabel });
    await expect(invitationsTable).toBeVisible();
    await expect(membersTable).toBeVisible();

    const invitationsBox = await invitationsTable.boundingBox();
    const membersBox = await membersTable.boundingBox();
    expect(invitationsBox).not.toBeNull();
    expect(membersBox).not.toBeNull();
    expect(invitationsBox?.y ?? 0).toBeLessThan(membersBox?.y ?? 0);
  });

  test('keeps the create action reachable beside the heading when only accepted invitations exist', async ({
    page,
  }) => {
    const accepted: typeof companyInvitationFixture = {
      ...companyInvitationFixture,
      id: 'cin_accepted00000000000000000b',
      email: 'solo-accettata@example.com',
      status: 'accepted',
      accepted_user_id: 'usr_accepted000000000000000',
      accepted_at: '2026-10-25T10:15:00.000000Z',
    };
    await mockCompanySettingsApi(page, { invitations: [accepted] });

    await page.goto('/console/settings/company/');

    const createAction = page.getByRole('button', { name: invitations.createAction }).first();
    await expect(page.getByRole('navigation', { name: 'Percorso' })).toHaveCount(0);
    await expect(createAction).toBeVisible();
    const heading = page.getByRole('heading', { level: 1, name: settingsMessages.company.title });
    await expect(heading).toBeVisible();

    const actionBox = await createAction.boundingBox();
    const headingBox = await heading.boundingBox();
    expect(actionBox).not.toBeNull();
    expect(headingBox).not.toBeNull();
    const headingCenter = (headingBox?.y ?? 0) + (headingBox?.height ?? 0) / 2;
    const actionCenter = (actionBox?.y ?? 0) + (actionBox?.height ?? 0) / 2;
    expect(Math.abs(actionCenter - headingCenter)).toBeLessThanOrEqual(2);

    await expect(page.getByRole('table', { name: members.listLabel })).toBeVisible();
    await expect(page.getByText(accepted.email)).toHaveCount(0);
    await expect(page.getByRole('table', { name: invitations.listLabel })).toHaveCount(0);
    await expect(page.getByRole('heading', { level: 2, name: invitations.title })).toHaveCount(0);
  });
});

test.describe('company settings tables on mobile', () => {
  test.use({ viewport: { width: 320, height: 720 } });

  test('keep their table semantics and scroll inside their own containers', async ({ page }) => {
    await mockCompanySettingsApi(page, {
      members: [companyMemberFixture, otherCompanyMemberFixture],
    });

    await page.goto('/console/settings/company/');
    const membersTable = page.getByRole('table', { name: members.listLabel });
    await expect(membersTable).toBeVisible();
    for (const header of [
      members.columns.name,
      members.columns.email,
      members.columns.role,
      members.columns.actions,
    ]) {
      await expect(membersTable.getByRole('columnheader', { name: header })).toBeAttached();
    }
    const invitationsTable = page.getByRole('table', { name: invitations.listLabel });
    await expect(
      invitationsTable.getByRole('columnheader', { name: invitations.columns.status }),
    ).toBeAttached();
    await expect(membersTable.getByText(members.selfBadge)).toBeVisible();

    for (const table of [membersTable, invitationsTable]) {
      const scroller = table.locator('xpath=..');
      await expect(scroller).toHaveClass(/overflow-x-auto/);
      const scrollerBox = await scroller.boundingBox();
      expect(scrollerBox).not.toBeNull();
      expect((scrollerBox?.x ?? 0) + (scrollerBox?.width ?? 0)).toBeLessThanOrEqual(321);
      expect(await scroller.evaluate((element) => element.scrollWidth > element.clientWidth)).toBe(
        true,
      );
    }

    const overflow = await page.evaluate(() => {
      const confinedInScroller = (element: Element): boolean => {
        let node: Element | null = element.parentElement;
        while (node !== null && node !== document.body) {
          if (window.getComputedStyle(node).overflowX !== 'visible') {
            return true;
          }
          node = node.parentElement;
        }
        return false;
      };
      const offenders = Array.from(document.querySelectorAll('body *'))
        .filter((element) => {
          const rect = element.getBoundingClientRect();
          return rect.width > 0 && rect.right > document.documentElement.clientWidth + 1;
        })
        .filter((element) => !confinedInScroller(element))
        .map((element) => {
          const rect = element.getBoundingClientRect();
          return {
            tag: element.tagName.toLowerCase(),
            className: (element.getAttribute('class') ?? '').slice(0, 140),
            right: Math.round(rect.right),
            width: Math.round(rect.width),
          };
        })
        .sort((a, b) => b.right - a.right)
        .slice(0, 12);
      return { scrollWidth: document.documentElement.scrollWidth, offenders };
    });
    expect(overflow.offenders).toEqual([]);
    expect(overflow.scrollWidth).toBeLessThanOrEqual(320);

    const headerCreateAction = page.getByRole('button', { name: invitations.createAction });
    await expect(page.getByRole('navigation', { name: 'Percorso' })).toHaveCount(0);
    await expect(headerCreateAction).toBeVisible();
    const createActionBox = await headerCreateAction.boundingBox();
    const headingRowBox = await page
      .getByRole('heading', { level: 1, name: settingsMessages.company.title })
      .locator('..')
      .boundingBox();
    expect(createActionBox).not.toBeNull();
    expect(headingRowBox).not.toBeNull();
    const actionRight = (createActionBox?.x ?? 0) + (createActionBox?.width ?? 0);
    const headerRight = (headingRowBox?.x ?? 0) + (headingRowBox?.width ?? 0);
    expect(actionRight).toBeLessThanOrEqual(320);
    expect(Math.abs(actionRight - headerRight)).toBeLessThanOrEqual(2);
  });
});
