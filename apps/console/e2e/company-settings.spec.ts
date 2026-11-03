import { expect, test } from '@playwright/test';
import {
  companyInvitationFixture,
  mockCompanySettingsApi,
  unverifiedCompanySettingsUser,
} from './company-settings-fixtures';
import { demoCompany, demoUser, requestsTo, type MockCompany } from './support';

function invitationRequests(requests: Parameters<typeof requestsTo>[0]) {
  return requestsTo(requests, '/invitations');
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

    await page.getByRole('button', { name: 'Invita una persona' }).first().click();
    const createDialog = page.getByRole('dialog');
    const role = createDialog.getByLabel('Ruolo');
    await expect(role.locator('option')).toHaveCount(2);
    await page.getByLabel('Indirizzo email').fill('collega@example.com');
    await role.selectOption('admin');
    await createDialog.getByRole('button', { name: 'Invita una persona' }).click();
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
    await expect(
      page.getByText(
        'La gestione degli inviti è riservata agli amministratori aziendali e ai super amministratori.',
      ),
    ).toBeVisible();
    expect(invitationRequests(userFixture.requests)).toHaveLength(0);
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
});
