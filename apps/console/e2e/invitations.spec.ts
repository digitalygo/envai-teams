import { expect, test, type Page } from '@playwright/test';
import { requestsTo, unverifiedUser, type LoggedRequest } from './support';
import { mockAuthOnboardingApi } from './auth-onboarding-support';

const inviteUrl = '/console/invitations/accept/';
const syntheticToken = 'synthetic-invite-token';
const invitedEmail = 'ada@example.com';

const unknownAccountResolve = {
  status: 200,
  body: { data: { email: invitedEmail, account_exists: false } },
};

const existingAccountResolve = {
  status: 200,
  body: { data: { email: invitedEmail, account_exists: true } },
};

async function storageState(page: Page) {
  return page.evaluate(() => ({
    local: window.localStorage.length,
    session: window.sessionStorage.length,
  }));
}

async function tamperEmailValue(page: Page, fieldLabel: string) {
  const field = page.getByLabel(fieldLabel);
  await field.evaluate((element) => {
    const input = element as HTMLInputElement;
    input.value = 'evil@example.com';
    input.dispatchEvent(new Event('input', { bubbles: true }));
  });
  return field;
}

async function fillInviteRegistration(page: Page) {
  const region = page.getByRole('region', { name: 'Crea il tuo profilo' });
  await region.getByLabel('Nome completo').fill('Ada Lovelace');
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

  test('captures the token privately, scrubs it and shows only the register form', async ({
    page,
  }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthOnboardingApi(page, {
      requests,
      csrfTokens: ['csrf-resolve-1'],
      session: 'anonymous',
      resolveInvitation: unknownAccountResolve,
    });

    await page.goto(`${inviteUrl}#token=${syntheticToken}`);

    const registerRegion = page.getByRole('region', { name: 'Crea il tuo profilo' });
    await expect(registerRegion).toBeVisible();
    await expect(page.getByRole('region', { name: 'Hai già un account?' })).toHaveCount(0);
    await expect(page.getByLabel('Indirizzo email')).toHaveAttribute('readonly', '');
    await expect(page.getByLabel('Indirizzo email')).toHaveValue(invitedEmail);
    await expect(page.getByText("È l'indirizzo email dell'invito")).toBeVisible();
    await expect(page).toHaveURL(/\/console\/invitations\/accept\/?$/);
    expect(page.url()).not.toContain(syntheticToken);
    expect(await page.content()).not.toContain(syntheticToken);
    await expect(page.getByLabel('Nome azienda')).toHaveCount(0);
    expect(requestsTo(requests, '/invitations/accept')).toHaveLength(0);
    expect(requestsTo(requests, '/auth/register-from-invitation')).toHaveLength(0);
    const resolveRequest = requestsTo(requests, '/invitations/resolve')[0];
    expect(resolveRequest?.body).toEqual({ token: syntheticToken });
    expect(resolveRequest?.headers['x-csrf-token']).toBe('csrf-resolve-1');
    expect(resolveRequest?.headers['authorization']).toBeUndefined();
    expect(await storageState(page)).toEqual({ local: 0, session: 0 });
  });

  test('shows only the login form with the locked email for existing accounts', async ({
    page,
  }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthOnboardingApi(page, {
      requests,
      csrfTokens: ['csrf-resolve-1'],
      session: 'anonymous',
      resolveInvitation: existingAccountResolve,
    });

    await page.goto(`${inviteUrl}#token=${syntheticToken}`);

    const loginRegion = page.getByRole('region', { name: 'Hai già un account?' });
    await expect(loginRegion).toBeVisible();
    await expect(page.getByRole('region', { name: 'Crea il tuo profilo' })).toHaveCount(0);
    await expect(loginRegion.getByLabel('Indirizzo email')).toHaveAttribute('readonly', '');
    await expect(loginRegion.getByLabel('Indirizzo email')).toHaveValue(invitedEmail);
    await expect(page.getByRole('link', { name: 'Registrati' })).toHaveCount(0);
    expect(await page.content()).not.toContain(syntheticToken);
  });

  test('keeps the token through the inline login and accepts only on confirmation', async ({
    page,
  }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthOnboardingApi(page, {
      requests,
      csrfTokens: ['csrf-resolve-1', 'csrf-login-1', 'csrf-accept-1'],
      session: 'anonymous',
      resolveInvitation: existingAccountResolve,
    });

    await page.goto(`${inviteUrl}#token=${syntheticToken}`);

    const loginRegion = page.getByRole('region', { name: 'Hai già un account?' });
    await expect(loginRegion.getByLabel('Indirizzo email')).toHaveValue(invitedEmail);
    await loginRegion.getByLabel('Password', { exact: true }).fill('secret-value');
    await loginRegion.getByRole('button', { name: 'Accedi' }).click();

    const accept = page.getByRole('button', { name: "Accetta l'invito" });
    await expect(accept).toBeVisible();
    expect(requestsTo(requests, '/invitations/accept')).toHaveLength(0);

    await accept.click();

    await expect(page).toHaveURL(/\/console\/account\/?(\?.*)?$/);
    const loginRequest = requestsTo(requests, '/auth/login')[0];
    expect(loginRequest?.body).toEqual({ email: invitedEmail, password: 'secret-value' });
    expect(loginRequest?.headers['x-csrf-token']).toBe('csrf-login-1');
    const acceptRequest = requestsTo(requests, '/invitations/accept')[0];
    expect(acceptRequest?.body).toEqual({ token: syntheticToken });
    expect(acceptRequest?.headers['x-csrf-token']).toBe('csrf-accept-1');
    expect(acceptRequest?.headers['authorization']).toBeUndefined();
    expect(page.url()).not.toContain(syntheticToken);
    expect(await storageState(page)).toEqual({ local: 0, session: 0 });
  });

  test('creates the profile and lands on the guest login notice for an explicit login', async ({
    page,
  }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthOnboardingApi(page, {
      requests,
      csrfTokens: ['csrf-resolve-1', 'csrf-register-1', 'csrf-login-1'],
      session: 'anonymous',
      resolveInvitation: unknownAccountResolve,
    });

    await page.goto(`${inviteUrl}#token=${syntheticToken}`);
    await fillInviteRegistration(page);

    await expect(page).toHaveURL(/\/console\/login\/\?invitation_registered=1$/);
    await expect(
      page.getByText('Profilo creato e invito accettato. Accedi per continuare.'),
    ).toBeVisible();
    await expect(page.getByText('Controlla la tua casella di posta')).toHaveCount(0);
    expect(page.url()).not.toContain(syntheticToken);
    expect(page.url()).not.toContain(invitedEmail);

    const registerRequest = requestsTo(requests, '/auth/register-from-invitation')[0];
    expect(registerRequest?.body).toEqual({
      token: syntheticToken,
      name: 'Ada Lovelace',
      email: invitedEmail,
      password: 'secret-value',
      password_confirmation: 'secret-value',
    });
    expect(registerRequest?.headers['x-csrf-token']).toBe('csrf-register-1');
    expect(registerRequest?.headers['authorization']).toBeUndefined();

    await expect(page.getByRole('heading', { level: 1, name: 'Accedi' })).toBeVisible();
    await page.getByLabel('Indirizzo email').fill(invitedEmail);
    await page.getByLabel('Password', { exact: true }).fill('secret-value');
    await page.getByRole('button', { name: 'Accedi' }).click();

    await expect(page).toHaveURL(/\/console\/dashboard\/?(\?.*)?$/);
    const loginRequest = requestsTo(requests, '/auth/login')[0];
    expect(loginRequest?.headers['x-csrf-token']).toBe('csrf-login-1');
    expect(await storageState(page)).toEqual({ local: 0, session: 0 });
  });

  test('switches to the single login form when the account appears meanwhile', async ({ page }) => {
    await mockAuthOnboardingApi(page, {
      requests: [],
      csrfTokens: ['csrf-resolve-1', 'csrf-register-1'],
      session: 'anonymous',
      resolveInvitation: unknownAccountResolve,
      registerFromInvitation: {
        status: 409,
        body: { error: { type: 'conflict', message: 'Account exists.' } },
      },
    });

    await page.goto(`${inviteUrl}#token=${syntheticToken}`);
    await fillInviteRegistration(page);

    await expect(page.getByText('Accedi con il modulo qui sotto')).toBeVisible();
    await expect(page.getByRole('region', { name: 'Crea il tuo profilo' })).toHaveCount(0);
    const loginRegion = page.getByRole('region', { name: 'Hai già un account?' });
    await expect(loginRegion).toBeVisible();
    await expect(loginRegion.getByLabel('Indirizzo email')).toHaveValue(invitedEmail);
    await expect(page.getByRole('heading', { name: 'Hai già un account?' })).toBeFocused();
    await expect(page.getByRole('link', { name: 'Registrati' })).toHaveCount(0);
    expect(await page.content()).not.toContain(syntheticToken);
  });

  test('submits the resolved email even when the dom value is tampered with', async ({ page }) => {
    const registerRequests: LoggedRequest[] = [];
    await mockAuthOnboardingApi(page, {
      requests: registerRequests,
      csrfTokens: ['csrf-resolve-1', 'csrf-register-1'],
      session: 'anonymous',
      resolveInvitation: unknownAccountResolve,
    });

    await page.goto(`${inviteUrl}#token=${syntheticToken}`);
    await expect(page.getByLabel('Indirizzo email')).toHaveValue(invitedEmail);
    await tamperEmailValue(page, 'Indirizzo email');
    await fillInviteRegistration(page);

    await expect(page).toHaveURL(/\/console\/login\/\?invitation_registered=1$/);
    const registerRequest = requestsTo(registerRequests, '/auth/register-from-invitation')[0];
    expect(registerRequest?.body).toMatchObject({ email: invitedEmail });

    const loginRequests: LoggedRequest[] = [];
    await mockAuthOnboardingApi(page, {
      requests: loginRequests,
      csrfTokens: ['csrf-resolve-2', 'csrf-login-2'],
      session: 'anonymous',
      resolveInvitation: existingAccountResolve,
    });
    await page.goto(`${inviteUrl}#token=${syntheticToken}`);

    const loginRegion = page.getByRole('region', { name: 'Hai già un account?' });
    await tamperEmailValue(page, 'Indirizzo email');
    await loginRegion.getByLabel('Password', { exact: true }).fill('secret-value');
    const loginResponse = page.waitForResponse(
      (response) =>
        response.url().includes('/api/v1/auth/login') && response.request().method() === 'POST',
    );
    await loginRegion.getByRole('button', { name: 'Accedi' }).click();
    await loginResponse;

    const loginRequest = requestsTo(loginRequests, '/auth/login')[0];
    expect(loginRequest?.body).toEqual({ email: invitedEmail, password: 'secret-value' });
  });

  test('accepts only after an explicit confirmation for a matching signed-in identity', async ({
    page,
  }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthOnboardingApi(page, {
      requests,
      csrfTokens: ['csrf-resolve-1', 'csrf-accept-1'],
      session: 'authed',
      resolveInvitation: existingAccountResolve,
    });

    await page.goto(`${inviteUrl}#token=${syntheticToken}`);

    const accept = page.getByRole('button', { name: "Accetta l'invito" });
    await expect(accept).toBeVisible();
    await expect(page.getByRole('region', { name: 'Crea il tuo profilo' })).toHaveCount(0);
    await expect(page.getByRole('region', { name: 'Hai già un account?' })).toHaveCount(0);
    expect(requestsTo(requests, '/invitations/accept')).toHaveLength(0);

    await accept.click();

    await expect(page).toHaveURL(/\/console\/account\/?(\?.*)?$/);
    const acceptRequest = requestsTo(requests, '/invitations/accept')[0];
    expect(acceptRequest?.headers['x-csrf-token']).toBe('csrf-accept-1');
  });

  test('refuses the accept for a signed-in identity that does not match the invitation', async ({
    page,
  }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthOnboardingApi(page, {
      requests,
      session: 'authed',
      user: unverifiedUser,
      resolveInvitation: existingAccountResolve,
    });

    await page.goto(`${inviteUrl}#token=${syntheticToken}`);

    await expect(page.getByText("L'invito è destinato a un altro indirizzo email.")).toBeVisible();
    await expect(page.getByRole('button', { name: "Accetta l'invito" })).toHaveCount(0);
    await expect(page.getByRole('region', { name: 'Crea il tuo profilo' })).toHaveCount(0);
    await expect(page.getByRole('region', { name: 'Hai già un account?' })).toHaveCount(0);
    await expect(page.getByRole('link', { name: 'Vai al tuo account' })).toHaveAttribute(
      'href',
      /\/console\/account/,
    );
    expect(requestsTo(requests, '/invitations/accept')).toHaveLength(0);
    expect(requestsTo(requests, '/auth/session')).toHaveLength(0);
    expect(await page.content()).not.toContain(syntheticToken);
  });

  test('shows an explicit error and no forms for an invalid invitation', async ({ page }) => {
    await mockAuthOnboardingApi(page, {
      requests: [],
      session: 'anonymous',
      resolveInvitation: {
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

    await expect(page.getByText("L'invito non è valido o è scaduto.")).toBeVisible();
    await expect(page.getByLabel('Indirizzo email')).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Riprova' })).toHaveCount(0);
    await expect(page.getByRole('link', { name: "Vai all'accesso" })).toBeVisible();
    const content = await page.content();
    expect(content).not.toContain(syntheticToken);
    expect(content).not.toContain('The invitation is invalid or has expired.');
  });

  test('lets the user retry after a failed resolution', async ({ page }) => {
    await mockAuthOnboardingApi(page, { requests: [], session: 'anonymous' });
    let resolveCalls = 0;
    await page.route('**/api/v1/invitations/resolve', async (route) => {
      resolveCalls += 1;
      if (resolveCalls === 1) {
        await route.abort('failed');
        return;
      }
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({ data: { email: invitedEmail, account_exists: false } }),
      });
    });

    await page.goto(`${inviteUrl}#token=${syntheticToken}`);

    await expect(
      page.getByText('Impossibile contattare il server. Controlla la connessione e riprova.'),
    ).toBeVisible();
    await expect(page.getByLabel('Indirizzo email')).toHaveCount(0);

    await page.getByRole('button', { name: 'Riprova' }).click();

    await expect(page.getByRole('region', { name: 'Crea il tuo profilo' })).toBeVisible();
    expect(resolveCalls).toBe(2);
  });

  test('reports throttling and csrf failures from the resolver', async ({ page }) => {
    await mockAuthOnboardingApi(page, {
      requests: [],
      session: 'anonymous',
      resolveInvitation: {
        status: 429,
        body: { error: { type: 'too_many_requests' } },
      },
    });

    await page.goto(`${inviteUrl}#token=${syntheticToken}`);
    await expect(
      page.getByText('Troppe operazioni. Attendi qualche minuto e riprova.'),
    ).toBeVisible();
    await expect(page.getByLabel('Indirizzo email')).toHaveCount(0);

    await page.route('**/api/v1/invitations/resolve', async (route) => {
      await route.fulfill({
        status: 419,
        contentType: 'application/json',
        body: JSON.stringify({ error: { type: 'csrf_token_mismatch' } }),
      });
    });
    await page.goto('about:blank');
    await page.goto(`${inviteUrl}#token=${syntheticToken}`);
    await expect(page.getByText('Errore di sicurezza temporaneo. Riprova.')).toBeVisible();
    await expect(page.getByLabel('Indirizzo email')).toHaveCount(0);
    expect(await page.content()).not.toContain(syntheticToken);
  });

  test('reports the email mismatch on the field', async ({ page }) => {
    await mockAuthOnboardingApi(page, {
      requests: [],
      session: 'anonymous',
      resolveInvitation: unknownAccountResolve,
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
    await fillInviteRegistration(page);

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
      resolveInvitation: existingAccountResolve,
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
      resolveInvitation: existingAccountResolve,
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
