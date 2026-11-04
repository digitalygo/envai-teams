import { expect, test, type Page } from '@playwright/test';
import { appAlert, demoUser, requestsTo, type LoggedRequest } from './support';
import { mockAuthOnboardingApi } from './auth-onboarding-support';

const registrationUrl = '/console/register/';

async function fillRegistrationForm(page: Page) {
  await page.getByLabel('Nome completo').fill('Ada Lovelace');
  await page.getByLabel('Indirizzo email').fill('ada@example.com');
  await page.getByLabel('Nome azienda').fill('Azienda Alpha');
  await page.getByLabel('Password', { exact: true }).fill('secret-value');
  await page.getByLabel('Conferma password').fill('secret-value');
}

test.describe('registration page', () => {
  test('renders the accessible registration form with hidden passwords', async ({ page }) => {
    await mockAuthOnboardingApi(page, { requests: [], session: 'anonymous' });
    await page.goto(registrationUrl);

    await expect(
      page.getByRole('heading', { level: 1, name: 'Crea il tuo account' }),
    ).toBeVisible();
    await expect(page.getByLabel('Nome completo')).toHaveAttribute('autocomplete', 'name');
    await expect(page.getByLabel('Indirizzo email')).toHaveAttribute('autocomplete', 'email');
    await expect(page.getByLabel('Nome azienda')).toHaveAttribute('autocomplete', 'organization');
    await expect(page.getByLabel('Password', { exact: true })).toHaveAttribute(
      'autocomplete',
      'new-password',
    );
    await expect(page.getByLabel('Conferma password')).toHaveAttribute(
      'autocomplete',
      'new-password',
    );
    await expect(page.getByLabel('Password', { exact: true })).toHaveAttribute('type', 'password');
    await expect(page.getByLabel('Conferma password')).toHaveAttribute('type', 'password');
    await expect(page.getByRole('button', { name: 'Mostra password' })).toHaveCount(2);
    await expect(page.getByRole('link', { name: 'Accedi' })).toHaveAttribute(
      'href',
      /\/console\/login/,
    );
  });

  test('validates the fields before calling the api', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthOnboardingApi(page, { requests, session: 'anonymous' });

    await page.goto(registrationUrl);
    await page.getByRole('button', { name: 'Crea account' }).click();

    await expect(page.getByText('Inserisci il tuo nome completo.')).toBeVisible();
    await expect(page.getByLabel('Nome completo')).toBeFocused();
    expect(requestsTo(requests, '/auth/register')).toHaveLength(0);
    expect(requestsTo(requests, '/auth/csrf')).toHaveLength(0);
  });

  test('rejects weak or mismatched passwords on the client', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthOnboardingApi(page, { requests, session: 'anonymous' });

    await page.goto(registrationUrl);
    await fillRegistrationForm(page);
    await page.getByLabel('Password', { exact: true }).fill('short');
    await page.getByRole('button', { name: 'Crea account' }).click();

    await expect(page.getByText('La password deve contenere almeno 8 caratteri.')).toBeVisible();
    expect(requestsTo(requests, '/auth/register')).toHaveLength(0);

    await page.getByLabel('Password', { exact: true }).fill('secret-value');
    await page.getByLabel('Conferma password').fill('other-value');
    await page.getByRole('button', { name: 'Crea account' }).click();

    await expect(page.getByText('Le due password non coincidono.')).toBeVisible();
    expect(requestsTo(requests, '/auth/register')).toHaveLength(0);
  });

  test('rejects overlong values on the client', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthOnboardingApi(page, { requests, session: 'anonymous' });

    await page.goto(registrationUrl);
    await fillRegistrationForm(page);
    await page.getByLabel('Nome completo').fill('x'.repeat(256));
    await page.getByRole('button', { name: 'Crea account' }).click();

    await expect(page.getByText('Il nome non può superare i 255 caratteri.')).toBeVisible();
    await expect(page.getByLabel('Nome completo')).toBeFocused();
    expect(requestsTo(requests, '/auth/register')).toHaveLength(0);
    expect(requestsTo(requests, '/auth/csrf')).toHaveLength(0);
  });

  test('registers without opening a session and lands on the login page with the check email notice', async ({
    page,
  }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthOnboardingApi(page, {
      requests,
      csrfTokens: ['csrf-register-1'],
      session: 'anonymous',
    });

    await page.goto(registrationUrl);
    await fillRegistrationForm(page);
    await page.getByRole('button', { name: 'Crea account' }).click();

    await expect(page).toHaveURL(/\/console\/login\/\?registered=1$/);
    await expect(page.getByRole('heading', { level: 1, name: 'Accedi' })).toBeVisible();
    await expect(
      page.getByText(
        'Registrazione completata. Controlla la tua casella di posta e conferma il tuo indirizzo email per poter accedere.',
      ),
    ).toBeVisible();

    const csrfRequest = requestsTo(requests, '/auth/csrf')[0];
    const registerRequest = requestsTo(requests, '/auth/register')[0];
    expect(csrfRequest).toBeDefined();
    expect(registerRequest).toBeDefined();
    expect(requests.findIndex((request) => request.url.includes('/auth/csrf'))).toBeLessThan(
      requests.findIndex((request) => request.url.includes('/auth/register')),
    );
    expect(registerRequest?.headers['x-csrf-token']).toBe('csrf-register-1');
    expect(registerRequest?.headers['authorization']).toBeUndefined();
    expect(registerRequest?.body).toEqual({
      name: 'Ada Lovelace',
      email: 'ada@example.com',
      company_name: 'Azienda Alpha',
      password: 'secret-value',
      password_confirmation: 'secret-value',
    });
    expect(page.url()).not.toContain('secret-value');
  });

  test('reports a duplicate email from the server', async ({ page }) => {
    await mockAuthOnboardingApi(page, {
      requests: [],
      session: 'anonymous',
      register: {
        status: 422,
        body: {
          error: {
            type: 'validation_failed',
            details: { email: ['The email has already been taken.'] },
          },
        },
      },
    });

    await page.goto(registrationUrl);
    await fillRegistrationForm(page);
    await page.getByRole('button', { name: 'Crea account' }).click();

    await expect(appAlert(page)).toHaveText('I dati inseriti non sono validi.');
    await expect(page.getByText('Esiste già un account con questo indirizzo email.')).toBeVisible();
  });

  test('reports throttling', async ({ page }) => {
    await mockAuthOnboardingApi(page, {
      requests: [],
      session: 'anonymous',
      register: {
        status: 429,
        body: { error: { type: 'too_many_requests', message: 'slow down' } },
      },
    });

    await page.goto(registrationUrl);
    await fillRegistrationForm(page);
    await page.getByRole('button', { name: 'Crea account' }).click();

    await expect(appAlert(page)).toHaveText(
      'Troppe richieste di registrazione. Attendi qualche minuto e riprova.',
    );
  });

  test('toggles the password visibility without losing the value', async ({ page }) => {
    await mockAuthOnboardingApi(page, { requests: [], session: 'anonymous' });
    await page.goto(registrationUrl);

    const password = page.getByLabel('Password', { exact: true });
    await password.fill('secret-value');
    await page.getByRole('button', { name: 'Mostra password' }).first().click();

    await expect(page.getByLabel('Password', { exact: true })).toHaveAttribute('type', 'text');
    await expect(page.getByLabel('Password', { exact: true })).toHaveValue('secret-value');

    await page.getByRole('button', { name: 'Nascondi password' }).first().click();
    await expect(page.getByLabel('Password', { exact: true })).toHaveAttribute('type', 'password');
  });

  test('persists nothing, opens no session and calls no paid endpoint after registration', async ({
    page,
  }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthOnboardingApi(page, {
      requests,
      csrfTokens: ['csrf-register-2'],
      session: 'anonymous',
    });

    await page.goto(registrationUrl);
    await fillRegistrationForm(page);
    await page.getByRole('button', { name: 'Crea account' }).click();

    await expect(page).toHaveURL(/\/console\/login\/\?registered=1$/);
    await expect(page.getByRole('heading', { level: 1, name: 'Accedi' })).toBeVisible();
    await expect(
      page.getByText(
        'Registrazione completata. Controlla la tua casella di posta e conferma il tuo indirizzo email per poter accedere.',
      ),
    ).toBeVisible();
    await expect(page.getByText(demoUser.name)).toHaveCount(0);
    expect(requestsTo(requests, '/auth/me').length).toBeGreaterThanOrEqual(1);
    expect(await page.content()).not.toContain('ada@example.com');

    const storage = await page.evaluate(() => ({
      local: window.localStorage.length,
      session: window.sessionStorage.length,
    }));
    expect(storage.local).toBe(0);
    expect(storage.session).toBe(0);
    expect(requestsTo(requests, '/images')).toHaveLength(0);
    expect(requestsTo(requests, '/api-keys')).toHaveLength(0);
    expect(requestsTo(requests, '/completions')).toHaveLength(0);
  });
});
