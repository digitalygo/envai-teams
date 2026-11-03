import { expect, test, type Page } from '@playwright/test';
import { requestsTo, type LoggedRequest } from './support';
import { mockAuthOnboardingApi } from './auth-onboarding-support';

const inviteUrl = '/console/invitations/accept/';
const syntheticToken = 'synthetic-invite-token';

async function storageState(page: Page) {
  return page.evaluate(() => ({
    local: window.localStorage.length,
    session: window.sessionStorage.length,
  }));
}

async function fillInviteRegistration(page: Page, email = 'ada@example.com') {
  const region = page.getByRole('region', { name: 'Crea il tuo profilo' });
  await region.getByLabel('Nome completo').fill('Ada Lovelace');
  await region.getByLabel('Indirizzo email').fill(email);
  await region.getByLabel('Password', { exact: true }).fill('secret-value');
  await region.getByLabel('Conferma password').fill('secret-value');
  await region.getByRole('button', { name: 'Crea profilo' }).click();
}

test.describe('invitation acceptance page', () => {
  test('shows an invalid link message and makes no request without a fragment', async ({
    page,
  }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthOnboardingApi(page, { requests, session: 'anonymous' });

    await page.goto(inviteUrl);

    await expect(page.getByText('Il link non contiene il codice')).toBeVisible();
    await expect(page.getByRole('link', { name: "Vai all'accesso" })).toBeVisible();
    expect(requests).toHaveLength(0);
    expect(page.url()).not.toContain('token');
  });

  test('captures the token privately and scrubs it from the address bar', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthOnboardingApi(page, { requests, session: 'anonymous' });

    await page.goto(`${inviteUrl}#token=${syntheticToken}`);

    await expect(page.getByRole('region', { name: 'Crea il tuo profilo' })).toBeVisible();
    await expect(page).toHaveURL(/\/console\/invitations\/accept\/?$/);
    expect(page.url()).not.toContain(syntheticToken);
    expect(await page.content()).not.toContain(syntheticToken);
    await expect(page.getByLabel('Nome azienda')).toHaveCount(0);
    expect(requestsTo(requests, '/invitations/accept')).toHaveLength(0);
    expect(requestsTo(requests, '/auth/register-from-invitation')).toHaveLength(0);
    expect(await storageState(page)).toEqual({ local: 0, session: 0 });
  });

  test('keeps the token through the inline login and accepts only on confirmation', async ({
    page,
  }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthOnboardingApi(page, {
      requests,
      csrfTokens: ['csrf-accept-1', 'csrf-accept-2'],
      session: 'anonymous',
    });

    await page.goto(`${inviteUrl}#token=${syntheticToken}`);

    const loginRegion = page.getByRole('region', { name: 'Hai già un account?' });
    await loginRegion.getByLabel('Indirizzo email').fill('ada@example.com');
    await loginRegion.getByLabel('Password', { exact: true }).fill('secret-value');
    await loginRegion.getByRole('button', { name: 'Accedi' }).click();

    const accept = page.getByRole('button', { name: "Accetta l'invito" });
    await expect(accept).toBeVisible();
    expect(requestsTo(requests, '/invitations/accept')).toHaveLength(0);

    await accept.click();

    await expect(page).toHaveURL(/\/console\/account\/?(\?.*)?$/);
    const acceptRequest = requestsTo(requests, '/invitations/accept')[0];
    expect(acceptRequest?.body).toEqual({ token: syntheticToken });
    expect(acceptRequest?.headers['x-csrf-token']).toBe('csrf-accept-2');
    expect(acceptRequest?.headers['authorization']).toBeUndefined();
    expect(page.url()).not.toContain(syntheticToken);
    expect(await storageState(page)).toEqual({ local: 0, session: 0 });
  });

  test('creates the profile from the invitation without another company', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthOnboardingApi(page, {
      requests,
      csrfTokens: ['csrf-invite-1'],
      session: 'anonymous',
    });

    await page.goto(`${inviteUrl}#token=${syntheticToken}`);
    await fillInviteRegistration(page);

    await expect(page).toHaveURL(/\/console\/account\/?(\?.*)?$/);
    const registerRequest = requestsTo(requests, '/auth/register-from-invitation')[0];
    expect(registerRequest?.body).toEqual({
      token: syntheticToken,
      name: 'Ada Lovelace',
      email: 'ada@example.com',
      password: 'secret-value',
      password_confirmation: 'secret-value',
    });
    expect(registerRequest?.headers['x-csrf-token']).toBe('csrf-invite-1');
    expect(registerRequest?.headers['authorization']).toBeUndefined();
    expect(page.url()).not.toContain(syntheticToken);
  });

  test('instructs existing accounts to log in inline after a conflict', async ({ page }) => {
    await mockAuthOnboardingApi(page, {
      requests: [],
      session: 'anonymous',
      registerFromInvitation: {
        status: 409,
        body: { error: { type: 'conflict', message: 'Account exists.' } },
      },
    });

    await page.goto(`${inviteUrl}#token=${syntheticToken}`);
    await fillInviteRegistration(page);

    await expect(page.getByText('Accedi con il modulo qui sotto')).toBeVisible();
    await expect(
      page.getByRole('region', { name: 'Hai già un account?' }).getByLabel('Indirizzo email'),
    ).toBeVisible();
    await expect(page.getByRole('link', { name: 'Registrati' })).toHaveCount(0);
    expect(await page.content()).not.toContain(syntheticToken);
  });

  test('reports the email mismatch on the field', async ({ page }) => {
    await mockAuthOnboardingApi(page, {
      requests: [],
      session: 'anonymous',
      registerFromInvitation: {
        status: 422,
        body: {
          error: {
            type: 'validation_failed',
            details: { email: ['The email address does not match the invitation.'] },
          },
        },
      },
    });

    await page.goto(`${inviteUrl}#token=${syntheticToken}`);
    await fillInviteRegistration(page, 'wrong@example.com');

    await expect(page.getByText("L'indirizzo email non corrisponde all'invito.")).toBeVisible();
    await expect(
      page.getByRole('region', { name: 'Crea il tuo profilo' }).getByLabel('Indirizzo email'),
    ).toBeFocused();
    expect(await page.content()).not.toContain(syntheticToken);
  });

  test('shows a generic error for invalid or expired invitations', async ({ page }) => {
    await mockAuthOnboardingApi(page, {
      requests: [],
      session: 'authed',
      acceptInvitation: {
        status: 422,
        body: {
          error: {
            type: 'validation_failed',
            details: { token: ['The invitation is invalid or has expired.'] },
          },
        },
      },
    });

    await page.goto(`${inviteUrl}#token=${syntheticToken}`);
    await page.getByRole('button', { name: "Accetta l'invito" }).click();

    await expect(page.getByText("L'invito non è valido o è scaduto.")).toBeVisible();
    const content = await page.content();
    expect(content).not.toContain(syntheticToken);
    expect(content).not.toContain('The invitation is invalid or has expired.');
    await expect(page).toHaveURL(/\/console\/invitations\/accept\/?$/);
  });

  test('offers the account recovery link when the invitation is already accepted', async ({
    page,
  }) => {
    await mockAuthOnboardingApi(page, {
      requests: [],
      session: 'authed',
      acceptInvitation: {
        status: 409,
        body: { error: { type: 'conflict', message: 'You are already a member.' } },
      },
    });

    await page.goto(`${inviteUrl}#token=${syntheticToken}`);
    await page.getByRole('button', { name: "Accetta l'invito" }).click();

    await expect(page.getByText('Fai già parte di questa azienda.')).toBeVisible();
    await expect(page.getByRole('link', { name: 'Vai al tuo account' })).toHaveAttribute(
      'href',
      /\/console\/account/,
    );
  });
});
