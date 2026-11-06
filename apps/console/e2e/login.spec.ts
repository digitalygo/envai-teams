import { expect, test } from '@playwright/test';
import { appAlert, demoUser, mockAuthApi, requestsTo, type LoggedRequest } from './support';

test.describe('login page', () => {
  test('renders the brand panel and an accessible form', async ({ page }) => {
    await mockAuthApi(page, { requests: [], session: 'anonymous' });
    await page.goto('/console/login/');

    await expect(page.getByRole('heading', { level: 1, name: 'Accedi' })).toBeVisible();
    await expect(page.getByText('La console della tua organizzazione')).toBeVisible();
    await expect(page.getByLabel('Indirizzo email')).toHaveAttribute('autocomplete', 'email');
    await expect(page.getByLabel('Password')).toHaveAttribute('autocomplete', 'current-password');
    await expect(page.getByRole('button', { name: 'Accedi' })).toBeVisible();
  });

  test('validates the fields before calling the api', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, { requests, session: 'anonymous' });

    await page.goto('/console/login/');
    await page.getByRole('button', { name: 'Accedi' }).click();

    await expect(page.getByText('Inserisci il tuo indirizzo email.')).toBeVisible();
    await expect(page.getByLabel('Indirizzo email')).toBeFocused();
    expect(requestsTo(requests, '/auth/login')).toHaveLength(0);
    expect(requestsTo(requests, '/auth/csrf')).toHaveLength(0);
  });

  test('reports rejected credentials without navigating', async ({ page }) => {
    await mockAuthApi(page, {
      requests: [],
      session: 'anonymous',
      login: { status: 401, body: { error: { type: 'unauthenticated', message: 'nope' } } },
    });

    await page.goto('/console/login/');
    await page.getByLabel('Indirizzo email').fill('ada@example.com');
    await page.getByLabel('Password').fill('wrong-value');
    await page.getByRole('button', { name: 'Accedi' }).click();

    await expect(appAlert(page)).toHaveText('Email o password non validi.');
    await expect(page).toHaveURL(/\/console\/login\/?$/);
  });

  test('distinguishes network failures from rejected credentials', async ({ page }) => {
    await mockAuthApi(page, { requests: [], session: 'anonymous' });
    await page.route('**/api/v1/auth/login', (route) => route.abort('failed'));

    await page.goto('/console/login/');
    await page.getByLabel('Indirizzo email').fill('ada@example.com');
    await page.getByLabel('Password').fill('secret-value');
    await page.getByRole('button', { name: 'Accedi' }).click();

    await expect(appAlert(page)).toHaveText(
      'Impossibile contattare il server. Controlla la connessione e riprova.',
    );
  });

  test('reports throttling', async ({ page }) => {
    await mockAuthApi(page, {
      requests: [],
      session: 'anonymous',
      login: { status: 429, body: { error: { type: 'too_many_requests', message: 'slow down' } } },
    });

    await page.goto('/console/login/');
    await page.getByLabel('Indirizzo email').fill('ada@example.com');
    await page.getByLabel('Password').fill('secret-value');
    await page.getByRole('button', { name: 'Accedi' }).click();

    await expect(appAlert(page)).toHaveText(
      'Troppi tentativi di accesso. Attendi qualche minuto e riprova.',
    );
  });

  test('logs in with a fresh csrf token and reaches the dashboard', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, {
      requests,
      csrfTokens: ['csrf-first'],
      user: demoUser,
      session: 'anonymous',
    });

    await page.goto('/console/login/');
    await page.getByLabel('Indirizzo email').fill('ada@example.com');
    await page.getByLabel('Password').fill('secret-value');
    await page.getByRole('button', { name: 'Accedi' }).click();

    await expect(page).toHaveURL(/\/console\/dashboard\/?(\?.*)?$/);
    await expect(page.getByText(demoUser.name).first()).toBeVisible();

    const csrfRequest = requestsTo(requests, '/auth/csrf')[0];
    const loginRequest = requestsTo(requests, '/auth/login')[0];
    expect(csrfRequest).toBeDefined();
    expect(loginRequest).toBeDefined();
    expect(requests.findIndex((request) => request.url.includes('/auth/csrf'))).toBeLessThan(
      requests.findIndex((request) => request.url.includes('/auth/login')),
    );
    expect(loginRequest?.headers['x-csrf-token']).toBe('csrf-first');
    expect(loginRequest?.headers['authorization']).toBeUndefined();
    expect(loginRequest?.headers['accept']).toBe('application/json');
    expect(loginRequest?.body).toEqual({ email: 'ada@example.com', password: 'secret-value' });
  });

  test('fetches a new csrf token for every login attempt', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, {
      requests,
      csrfTokens: ['csrf-one', 'csrf-two'],
      session: 'anonymous',
      login: { status: 401, body: { error: { type: 'unauthenticated', message: 'nope' } } },
    });

    await page.goto('/console/login/');
    await page.getByLabel('Indirizzo email').fill('ada@example.com');
    await page.getByLabel('Password').fill('secret-value');
    await page.getByRole('button', { name: 'Accedi' }).click();
    await expect(appAlert(page)).toBeVisible();

    await page.getByRole('button', { name: 'Accedi' }).click();
    await expect(appAlert(page)).toBeVisible();

    const loginRequests = requestsTo(requests, '/auth/login');
    expect(loginRequests.map((request) => request.headers['x-csrf-token'])).toEqual([
      'csrf-one',
      'csrf-two',
    ]);
    expect(requestsTo(requests, '/auth/csrf')).toHaveLength(2);
  });

  test('redirects already authenticated visitors after a fresh me response', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, { requests, user: demoUser });

    await page.goto('/console/login/');

    await expect(page).toHaveURL(/\/console\/dashboard\/?(\?.*)?$/);
    await expect(page.getByText(demoUser.name).first()).toBeVisible();
    expect(requestsTo(requests, '/auth/me').length).toBeGreaterThanOrEqual(1);
    await expect(page.getByLabel('Indirizzo email')).toHaveCount(0);
  });

  test('reveals and hides the password with an accessible toggle', async ({ page }) => {
    await mockAuthApi(page, { requests: [], session: 'anonymous' });
    await page.goto('/console/login/');

    const password = page.getByLabel('Password');
    const toggle = page.getByRole('button', { name: 'Mostra password' });
    await expect(password).toHaveAttribute('type', 'password');
    await expect(toggle).toHaveAttribute('aria-pressed', 'false');
    await expect(toggle).toHaveAttribute('type', 'button');

    await password.fill('secret-value');
    await toggle.click();

    await expect(page.getByLabel('Password')).toHaveAttribute('type', 'text');
    await expect(page.getByLabel('Password')).toHaveValue('secret-value');
    await expect(page.getByRole('button', { name: 'Nascondi password' })).toHaveAttribute(
      'aria-pressed',
      'true',
    );

    await page.getByRole('button', { name: 'Nascondi password' }).click();
    await expect(page.getByLabel('Password')).toHaveAttribute('type', 'password');
    await expect(page.getByLabel('Password')).toHaveValue('secret-value');
  });

  test('toggles the password from the keyboard', async ({ page }) => {
    await mockAuthApi(page, { requests: [], session: 'anonymous' });
    await page.goto('/console/login/');

    const toggle = page.getByRole('button', { name: 'Mostra password' });
    await toggle.focus();
    await page.keyboard.press('Enter');

    await expect(page.getByRole('button', { name: 'Nascondi password' })).toBeVisible();
    await expect(page.getByLabel('Password')).toHaveAttribute('type', 'text');
  });

  test('links to the public registration page', async ({ page }) => {
    await mockAuthApi(page, { requests: [], session: 'anonymous' });
    await page.goto('/console/login/');

    const registerLink = page.getByRole('link', { name: 'Registrati' });
    await expect(registerLink).toBeVisible();
    await expect(registerLink).toHaveAttribute('href', /\/console\/register/);
  });

  test('shows the invitation registration notice without the check email notice', async ({
    page,
  }) => {
    await mockAuthApi(page, { requests: [], session: 'anonymous' });
    await page.goto('/console/login/?invitation_registered=1');

    await expect(
      page.getByText('Profilo creato e invito accettato. Accedi per continuare.'),
    ).toBeVisible();
    await expect(page.getByText('Controlla la tua casella di posta')).toHaveCount(0);
  });

  test('never shows the check email notice when both registration markers are present', async ({
    page,
  }) => {
    await mockAuthApi(page, { requests: [], session: 'anonymous' });
    await page.goto('/console/login/?registered=1&invitation_registered=1');

    await expect(
      page.getByText('Profilo creato e invito accettato. Accedi per continuare.'),
    ).toBeVisible();
    await expect(page.getByText('Controlla la tua casella di posta')).toHaveCount(0);
  });
});
