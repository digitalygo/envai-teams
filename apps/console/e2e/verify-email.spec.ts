import { expect, test, type Page } from '@playwright/test';
import {
  unsignedVerificationUrl,
  verificationEmailHash as fileHash,
  verificationSignatureFor,
  verificationUserId as userId,
} from '../tests/email-verification-fixtures';
import { mockAuthOnboardingApi } from './auth-onboarding-support';
import { requestsTo, type EndpointStub, type LoggedRequest } from './support';

const verificationPage = '/console/verify-email/';
const verificationOrigin = 'http://127.0.0.1:4173';
const unsignedUrl = unsignedVerificationUrl(verificationOrigin);
const signature = verificationSignatureFor(unsignedUrl);
const signedUrl = `${unsignedUrl}&signature=${signature}`;

function fragmentFor(candidate: string): string {
  return `${verificationPage}#verification_url=${encodeURIComponent(candidate)}`;
}

async function installPausedClock(page: Page) {
  await page.clock.install();
  await page.clock.pauseAt(Date.now());
}

async function mockVerificationApi(
  page: Page,
  options: {
    requests: LoggedRequest[];
    verify?: EndpointStub[] | EndpointStub;
  },
): Promise<void> {
  await mockAuthOnboardingApi(page, { requests: options.requests, session: 'anonymous' });
  const stubs = Array.isArray(options.verify)
    ? options.verify.slice()
    : [options.verify ?? { status: 200, body: { data: { email_verified: true } } }];
  await page.route('**/api/v1/auth/email/verify/**', async (route) => {
    const request = route.request();
    options.requests.push({
      method: request.method(),
      url: request.url(),
      headers: request.headers(),
      body: null,
    });
    const stub = stubs.length > 1 ? stubs.shift() : stubs[0];
    if (stub === undefined) {
      await route.fulfill({ status: 500, contentType: 'application/json', body: '{}' });
      return;
    }
    if (stub.delayMs !== undefined) {
      await new Promise((resolve) => setTimeout(resolve, stub.delayMs));
    }
    await route.fulfill({
      status: stub.status,
      contentType: 'application/json',
      body: JSON.stringify(stub.body ?? null),
    });
  });
}

test.describe('email verification page', () => {
  test('verifies the guest link privately and redirects to login after ten seconds', async ({
    page,
  }) => {
    const requests: LoggedRequest[] = [];
    await mockVerificationApi(page, { requests });
    await installPausedClock(page);

    await page.goto(fragmentFor(signedUrl));

    await expect(page.getByRole('heading', { level: 1, name: 'Email verificata' })).toBeVisible();
    await expect(page).toHaveURL(/\/console\/verify-email\/?$/);
    await expect(page.getByRole('link', { name: "Vai all'accesso" })).toHaveAttribute(
      'href',
      /\/console\/login/,
    );
    await expect(page.getByRole('status')).toHaveText(
      'Verrai reindirizzato automaticamente alla pagina di accesso tra 10 secondi.',
    );

    const verifyRequest = requestsTo(requests, '/auth/email/verify')[0];
    expect(verifyRequest).toBeDefined();
    expect(verifyRequest?.url).toBe(signedUrl);
    expect(verifyRequest?.headers['authorization']).toBeUndefined();

    expect(page.url()).not.toContain(signature);
    expect(await page.content()).not.toContain(signature);
    const storage = await page.evaluate(() => ({
      local: window.localStorage.length,
      session: window.sessionStorage.length,
    }));
    expect(storage).toEqual({ local: 0, session: 0 });

    await page.clock.fastForward(9_000);
    await expect(page).toHaveURL(/\/console\/verify-email\/?$/);
    await page.clock.fastForward(1_000);
    await expect(page).toHaveURL(/\/console\/login\/?$/);
  });

  test('keeps the automatic navigation off when the link is rejected', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await mockVerificationApi(page, {
      requests,
      verify: { status: 403, body: { error: { type: 'invalid_signature' } } },
    });
    await installPausedClock(page);

    await page.goto(fragmentFor(signedUrl));

    await expect(
      page.getByRole('heading', { level: 1, name: 'Link di verifica scaduto' }),
    ).toBeVisible();
    await expect(page.getByRole('link', { name: "Vai all'accesso" })).toBeVisible();
    await expect(page.getByRole('button', { name: 'Riprova la verifica' })).toHaveCount(0);
    expect(requestsTo(requests, '/auth/email/verify')).toHaveLength(1);

    await page.clock.fastForward(30_000);
    await expect(page).toHaveURL(/\/console\/verify-email\/?$/);
  });

  test('offers a retry after a server failure and verifies with the same private link', async ({
    page,
  }) => {
    const requests: LoggedRequest[] = [];
    await mockVerificationApi(page, {
      requests,
      verify: [
        { status: 500, body: { error: { type: 'server_error' } } },
        { status: 200, body: { data: { email_verified: true } } },
      ],
    });

    await page.goto(fragmentFor(signedUrl));

    await expect(
      page.getByRole('heading', { level: 1, name: 'Verifica non riuscita' }),
    ).toBeVisible();
    await page.getByRole('button', { name: 'Riprova la verifica' }).click();

    await expect(page.getByRole('heading', { level: 1, name: 'Email verificata' })).toBeVisible();
    const verifyRequests = requestsTo(requests, '/auth/email/verify');
    expect(verifyRequests).toHaveLength(2);
    expect(verifyRequests[0]?.url).toBe(signedUrl);
    expect(verifyRequests[1]?.url).toBe(signedUrl);
  });

  test('explains a malformed link and makes no verification request', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await mockVerificationApi(page, { requests });

    await page.goto(`${verificationPage}#verification_url=not-a-signed-url`);

    await expect(
      page.getByRole('heading', { level: 1, name: 'Link di verifica non valido' }),
    ).toBeVisible();
    await expect(page.getByRole('link', { name: "Vai all'accesso" })).toBeVisible();
    expect(requestsTo(requests, '/auth/email/verify')).toHaveLength(0);
  });

  test('rejects a cross-origin candidate without any request or secret leak', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await mockVerificationApi(page, { requests });
    const foreignUrl = `https://evil.example/api/v1/auth/email/verify/${userId}/${fileHash}?expires=1893456000&signature=${signature}`;

    await page.goto(fragmentFor(foreignUrl));

    await expect(
      page.getByRole('heading', { level: 1, name: 'Link di verifica non valido' }),
    ).toBeVisible();
    expect(requestsTo(requests, '/auth/email/verify')).toHaveLength(0);
    expect(page.url()).not.toContain(signature);
    expect(await page.content()).not.toContain(signature);
    const storage = await page.evaluate(() => ({
      local: window.localStorage.length,
      session: window.sessionStorage.length,
    }));
    expect(storage).toEqual({ local: 0, session: 0 });
  });

  test('navigates to the login page through the login link', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await mockVerificationApi(page, { requests });

    await page.goto(fragmentFor(signedUrl));
    await expect(page.getByRole('heading', { level: 1, name: 'Email verificata' })).toBeVisible();

    await page.getByRole('link', { name: "Vai all'accesso" }).click();

    await expect(page).toHaveURL(/\/console\/login\/?(\?.*)?$/);
    await expect(page.getByRole('heading', { level: 1, name: 'Accedi' })).toBeVisible();
    expect(await page.content()).not.toContain(signature);
  });
});
