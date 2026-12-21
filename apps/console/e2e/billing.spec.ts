import { expect, test, type Page, type Route } from '@playwright/test';
import {
  demoCompany,
  demoProject,
  demoUser,
  mockAuthApi,
  requestsTo,
  type LoggedRequest,
  type MockCompany,
  type MockProject,
} from './support';

type BillingFixtureWallet = Record<string, unknown>;

const billingUser: MockCompany = {
  ...demoCompany,
  role: 'user',
};

const walletFixture: BillingFixtureWallet = {
  company_id: demoCompany.id,
  currency: 'EUR',
  balance: '0.003000000000',
  reserved: '0.001000000000',
  available: '0.002000000000',
  revision: 3,
  enabled: true,
  payments_configured: true,
  payment_method_configured: true,
  auto_recharge: {
    enabled: false,
    amount: '10.000000000000',
    threshold: '5.000000000000',
    state: 'idle',
    consent_version: null,
  },
};

const disabledWalletFixture: BillingFixtureWallet = {
  company_id: demoCompany.id,
  currency: 'EUR',
  balance: null,
  reserved: null,
  available: null,
  revision: 0,
  enabled: false,
  payments_configured: false,
  payment_method_configured: false,
  auto_recharge: {
    enabled: false,
    amount: '10.000000000000',
    threshold: '5.000000000000',
    state: 'disabled',
    consent_version: null,
  },
  capability: { configured: false, reason: 'billing_disabled', version: 'billing-v1' },
};

const projectLimitFixture: Record<string, unknown> = {
  scope: 'project',
  scope_id: demoProject.id,
  project_id: demoProject.id,
  api_key_id: null,
  amount: '50.000000000000',
  reset: {
    unit: 'day',
    every: 1,
    anchor_at: '2026-10-29T00:00:00+00:00',
    timezone: 'Europe/Rome',
  },
  period: {
    starts_at: '2026-10-29T00:00:00+00:00',
    ends_at: '2026-10-30T00:00:00+00:00',
    spent: '12.000000000000',
    reserved: '0.500000000000',
    remaining: '37.500000000000',
    reset_version: 1,
  },
  can_manage: true,
};

async function fulfillJson(route: Route, status: number, body: unknown): Promise<void> {
  await route.fulfill({
    status,
    contentType: 'application/json',
    body: status === 204 ? '' : JSON.stringify(body),
  });
}

function requestedCreditAmount(body: Record<string, unknown>): string {
  return typeof body.credit_amount === 'string' ? body.credit_amount : '0.000000000000';
}

function quoteBeforeTax(creditAmount: string): string {
  const units = BigInt(creditAmount.replace('-', '').replace('.', ''));
  const beforeTaxUnits = (units * 1055n + 500n) / 1000n;
  const digits = beforeTaxUnits.toString().padStart(13, '0');
  const sign = creditAmount.startsWith('-') ? '-' : '';
  return `${sign}${digits.slice(0, digits.length - 12)}.${digits.slice(-12)}`;
}

type BillingStubs = {
  requests: LoggedRequest[];
  wallet?: BillingFixtureWallet;
  walletStatus?: number;
  projectLimit?: Record<string, unknown>;
  checkoutUrl?: string;
  setupUrl?: string;
  quoteStatus?: number;
  failAutoRecharge?: boolean;
  settingsMembershipRole?: 'admin' | 'user';
  projectMembersStatus?: number;
};

function regexEscape(value: string): string {
  return value.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
}

function settingsPageEnvelope(
  items: unknown[],
  page: number,
  perPage: number,
): Record<string, unknown> {
  const lastPage = Math.max(1, Math.ceil(items.length / perPage));
  const start = (page - 1) * perPage;
  return {
    data: items.slice(start, start + perPage),
    meta: { current_page: page, last_page: lastPage, per_page: perPage, total: items.length },
  };
}

async function rejectUnhandledSettingsMethod(route: Route): Promise<void> {
  await fulfillJson(route, 405, {
    error: { type: 'method_not_allowed', message: 'Method not allowed.' },
  });
}

async function stubProjectSettingsReads(page: Page, stubs: BillingStubs): Promise<void> {
  const projectAnchor = new RegExp(`/api/v1/projects/${regexEscape(demoProject.id)}(?:\\?.*)?$`);
  const projectMembersAnchor = new RegExp(
    `/api/v1/projects/${regexEscape(demoProject.id)}/members(?:\\?.*)?$`,
  );
  const companyMembersAnchor = new RegExp(
    `/api/v1/companies/${regexEscape(demoCompany.id)}/members(?:\\?.*)?$`,
  );
  const settingsCompanyMembers = [
    {
      id: 'cmb_01j5billingmember000000a',
      company_id: demoCompany.id,
      user_id: demoUser.id,
      name: demoUser.name,
      email: demoUser.email,
      role: stubs.settingsMembershipRole ?? 'admin',
      created_at: '2026-10-20T09:00:00.000000Z',
      updated_at: '2026-10-20T09:00:00.000000Z',
    },
  ];

  await page.route(projectAnchor, async (route) => {
    const request = route.request();
    stubs.requests.push({
      method: request.method(),
      url: request.url(),
      headers: request.headers(),
      body: null,
    });
    if (request.method() !== 'GET') {
      await rejectUnhandledSettingsMethod(route);
      return;
    }
    await fulfillJson(route, 200, { data: demoProject });
  });

  await page.route(companyMembersAnchor, async (route) => {
    const request = route.request();
    stubs.requests.push({
      method: request.method(),
      url: request.url(),
      headers: request.headers(),
      body: null,
    });
    if (request.method() !== 'GET') {
      await rejectUnhandledSettingsMethod(route);
      return;
    }
    const url = new URL(request.url());
    const pageNumber = Number(url.searchParams.get('page') ?? 1);
    const perPage = Number(url.searchParams.get('per_page') ?? 100);
    await fulfillJson(
      route,
      200,
      settingsPageEnvelope(settingsCompanyMembers, pageNumber, perPage),
    );
  });

  await page.route(projectMembersAnchor, async (route) => {
    const request = route.request();
    stubs.requests.push({
      method: request.method(),
      url: request.url(),
      headers: request.headers(),
      body: null,
    });
    if (request.method() !== 'GET') {
      await rejectUnhandledSettingsMethod(route);
      return;
    }
    const url = new URL(request.url());
    const pageNumber = Number(url.searchParams.get('page') ?? 1);
    const perPage = Number(url.searchParams.get('per_page') ?? 100);
    if (stubs.projectMembersStatus !== undefined) {
      await fulfillJson(route, stubs.projectMembersStatus, {
        error: { type: 'not_found', message: 'Not found.' },
      });
      return;
    }
    await fulfillJson(route, 200, settingsPageEnvelope([], pageNumber, perPage));
  });
}

async function stubBillingApi(page: Page, stubs: BillingStubs): Promise<void> {
  await page.route(/\/api\/v1\/companies\/[^/]+\/billing\/wallet/, async (route) => {
    stubs.requests.push({
      method: route.request().method(),
      url: route.request().url(),
      headers: route.request().headers(),
      body: null,
    });
    if (stubs.walletStatus !== undefined) {
      await fulfillJson(route, stubs.walletStatus, { error: { type: 'server_error' } });
      return;
    }
    await fulfillJson(route, 200, { data: stubs.wallet ?? walletFixture });
  });

  await page.route(/\/api\/v1\/companies\/[^/]+\/billing\/transactions/, async (route) => {
    stubs.requests.push({
      method: route.request().method(),
      url: route.request().url(),
      headers: route.request().headers(),
      body: null,
    });
    await fulfillJson(route, 200, {
      data: [
        {
          id: 'btx_01j5transaction00000000b',
          kind: 'topup_credit',
          amount: '100.000000000000',
          currency: 'EUR',
          status: 'posted',
          created_at: '2026-10-29T11:00:00.000000Z',
          credit_amount: '100.000000000000',
          amount_paid: '105.500000000000',
          tax_amount: '23.210000000000',
        },
        {
          id: 'btx_01j5transaction00000000a',
          kind: 'consumption',
          amount: '-0.003000000000',
          currency: 'EUR',
          status: 'posted',
          created_at: '2026-10-29T10:15:00.000000Z',
        },
      ],
      links: { first: null, last: null, prev: null, next: null },
      meta: { current_page: 1, from: 1, last_page: 1, per_page: 10, to: 2, total: 2 },
    });
  });

  await page.route(/\/api\/v1\/companies\/[^/]+\/billing\/top-up-quotes/, async (route) => {
    const body = JSON.parse(route.request().postData() ?? '{}') as Record<string, unknown>;
    stubs.requests.push({
      method: route.request().method(),
      url: route.request().url(),
      headers: route.request().headers(),
      body,
    });
    if (stubs.quoteStatus !== undefined) {
      await fulfillJson(route, stubs.quoteStatus, { error: { type: 'server_error' } });
      return;
    }
    const creditAmount = requestedCreditAmount(body);
    await fulfillJson(route, 200, {
      data: {
        credit_amount: creditAmount,
        amount_before_tax: quoteBeforeTax(creditAmount),
        currency: 'EUR',
        quote_version: 'quote-v1',
        tax_status: 'pending',
      },
    });
  });

  await page.route(/\/api\/v1\/companies\/[^/]+\/billing\/top-ups/, async (route) => {
    const body = JSON.parse(route.request().postData() ?? '{}') as Record<string, unknown>;
    stubs.requests.push({
      method: route.request().method(),
      url: route.request().url(),
      headers: route.request().headers(),
      body,
    });
    const creditAmount = requestedCreditAmount(body);
    await fulfillJson(route, 200, {
      data: {
        topup_id: 'top_01j5topup000000000000a',
        checkout_url: stubs.checkoutUrl ?? 'https://checkout.stripe.com/c/pay/cs_test_fixture',
        credit_amount: creditAmount,
        amount_before_tax: quoteBeforeTax(creditAmount),
        currency: 'EUR',
        quote_version: 'quote-v1',
        tax_status: 'pending',
      },
    });
  });

  await page.route(
    /\/api\/v1\/companies\/[^/]+\/billing\/payment-methods\/setup/,
    async (route) => {
      stubs.requests.push({
        method: route.request().method(),
        url: route.request().url(),
        headers: route.request().headers(),
        body: JSON.parse(route.request().postData() ?? '{}'),
      });
      await fulfillJson(route, 200, {
        data: {
          setup_id: 'set_01j5setup000000000000a',
          checkout_url: stubs.setupUrl ?? 'https://checkout.stripe.com/setup/cs_test_fixture',
          consent_version: '2026-10-30',
        },
      });
    },
  );

  await page.route(/\/api\/v1\/companies\/[^/]+\/billing\/auto-recharge/, async (route) => {
    stubs.requests.push({
      method: route.request().method(),
      url: route.request().url(),
      headers: route.request().headers(),
      body: JSON.parse(route.request().postData() ?? '{}'),
    });
    if (stubs.failAutoRecharge === true) {
      await fulfillJson(route, 500, { error: { type: 'server_error' } });
      return;
    }
    const body = JSON.parse(route.request().postData() ?? '{}') as Record<string, unknown>;
    await fulfillJson(route, 200, {
      data: {
        enabled: Boolean(body.enabled),
        amount: body.amount ?? '10.000000000000',
        threshold: body.threshold ?? '5.000000000000',
        state: 'idle',
        consent_version: body.consent_version ?? '2026-10-30',
      },
    });
  });

  await page.route(/\/api\/v1\/projects\/[^/]+\/spend-limit/, async (route) => {
    stubs.requests.push({
      method: route.request().method(),
      url: route.request().url(),
      headers: route.request().headers(),
      body:
        route.request().method() === 'GET' ? null : JSON.parse(route.request().postData() ?? '{}'),
    });
    if (route.request().method() === 'PUT') {
      const body = JSON.parse(route.request().postData() ?? '{}') as Record<string, unknown>;
      await fulfillJson(route, 200, {
        data: {
          ...projectLimitFixture,
          amount: body.amount === null ? null : body.amount,
          reset: body.reset ?? null,
        },
      });
      return;
    }
    await fulfillJson(route, 200, { data: stubs.projectLimit ?? projectLimitFixture });
  });

  await stubProjectSettingsReads(page, stubs);
}

function postsToBilling(requests: LoggedRequest[], fragment: string): LoggedRequest[] {
  return requestsTo(requests, fragment).filter((request) => request.method === 'POST');
}

function putsToBilling(requests: LoggedRequest[], fragment: string): LoggedRequest[] {
  return requestsTo(requests, fragment).filter((request) => request.method === 'PUT');
}

async function openBillingPage(
  page: Page,
  stubs: BillingStubs,
  management: {
    companies?: MockCompany[];
    projects?: MockProject[];
    user?: typeof demoUser;
  } = {},
): Promise<void> {
  const companies = management.companies ?? [demoCompany];
  await mockAuthApi(page, {
    requests: stubs.requests,
    user: management.user ?? demoUser,
    management: {
      companies,
      projects: management.projects ?? [demoProject],
    },
  });
  const membershipRole =
    companies.find((company) => company.id === demoCompany.id)?.role === 'user' ? 'user' : 'admin';
  await stubBillingApi(page, { settingsMembershipRole: membershipRole, ...stubs });
  await page.goto(`/console/settings/company/billing/?company=${demoCompany.id}`);
}

test.describe('billing page desktop flow', () => {
  test('refreshes billing with a compact control and no redundant breadcrumb or writes', async ({
    page,
  }) => {
    const requests: LoggedRequest[] = [];
    await openBillingPage(page, { requests });

    await expect(page.getByRole('heading', { level: 1, name: 'Fatturazione' })).toBeVisible();
    await expect(page.getByRole('heading', { level: 2, name: 'Transazioni' })).toBeVisible();
    await expect(page.getByRole('list', { name: 'Transazioni' })).toBeVisible();
    await expect(page.getByRole('navigation', { name: 'Percorso' })).toHaveCount(0);

    const refresh = page.getByRole('button', { name: 'Aggiorna' });
    await expect(refresh).toBeEnabled();
    await expect(refresh).toHaveText('');
    await expect(refresh).toHaveCSS('width', '32px');
    await refresh.click();

    await expect.poll(() => requestsTo(requests, '/billing/wallet').length).toBe(2);
    await expect.poll(() => requestsTo(requests, '/billing/transactions').length).toBe(2);
    expect(requests.filter((request) => request.method !== 'GET')).toHaveLength(0);
  });

  test('runs the company funding flow with trusted stripe handoff', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await openBillingPage(page, { requests });

    await expect(page.getByRole('heading', { level: 1, name: 'Fatturazione' })).toBeVisible();
    expect(await page.locator('h1').count()).toBe(1);
    await expect(page.getByText('Credito disponibile')).toBeVisible();
    await expect(page.getByText('0,002 €', { exact: true })).toBeVisible();
    await expect(page.getByText('100,00 €').first()).toBeVisible();
    await expect(page.getByText('Credito contabilizzato')).toHaveCount(0);
    await expect(page.getByText('Riservato', { exact: true })).toHaveCount(0);
    await expect(page.getByText(/Stripe Tax/)).toHaveCount(0);

    expect(requests.filter((request) => request.method === 'POST')).toHaveLength(0);

    await page.getByRole('button', { name: 'Ricarica', exact: true }).click();
    const dialog = page.getByRole('dialog', { name: 'Ricarica credito' });
    await expect(dialog).toBeVisible();
    await dialog.getByLabel('Credito da ricaricare').fill('100,00');
    await dialog.getByRole('button', { name: 'Richiedi preventivo' }).click();
    await expect(dialog.getByText(/105,50 €/)).toBeVisible();
    await expect(dialog.getByText('Totale IVA esclusa')).toBeVisible();
    await expect(dialog.getByText(/Stripe Tax|Calcolata da/)).toHaveCount(0);
    await expect(dialog.getByText(/Importo in euro|Il preventivo non addebita nulla/)).toHaveCount(
      0,
    );

    const quotePosts = postsToBilling(requests, '/billing/top-up-quotes');
    expect(quotePosts).toHaveLength(1);
    expect(quotePosts[0]?.headers['x-csrf-token']).toBeTruthy();
    expect(quotePosts[0]?.body).toEqual({ credit_amount: '100.000000000000' });

    await dialog.getByRole('button', { name: 'Continua con il pagamento' }).click();
    const checkoutLink = dialog.getByRole('link', { name: 'Vai al pagamento' });
    await expect(checkoutLink).toBeVisible();
    await expect(checkoutLink).toHaveAttribute('href', /^https:\/\/checkout\.stripe\.com\//);
    await expect(checkoutLink).toHaveAttribute('rel', 'noopener noreferrer');
    expect(postsToBilling(requests, '/billing/top-ups')).toHaveLength(1);
    await expect(dialog.getByText('Credito richiesto: 100,00 €')).toBeVisible();
    await expect(dialog.getByText(/accreditato solo dopo|pagamento riuscito/i)).toHaveCount(0);

    await page.keyboard.press('Escape');
    await expect(dialog).toHaveCount(0);

    await page.getByRole('button', { name: 'Configura', exact: true }).click();
    const autoDialog = page.getByRole('dialog', { name: 'Configura la ricarica automatica' });
    await expect(autoDialog).toBeVisible();
    await page.getByRole('checkbox', { name: 'Ricarica automatica attiva' }).check();
    await page.getByLabel('Importo della ricarica').fill('25,50');
    await page.getByLabel('Soglia di attivazione').fill('5.5');
    await page.getByRole('checkbox', { name: /Autorizzo l'addebito automatico/ }).check();
    await page.getByRole('button', { name: 'Salva la configurazione' }).click();
    await expect(
      page.getByText('Configurazione della ricarica automatica aggiornata.'),
    ).toBeVisible();
    const autoPuts = putsToBilling(requests, '/billing/auto-recharge');
    expect(autoPuts).toHaveLength(1);
    expect(autoPuts[0]?.body).toEqual({
      enabled: true,
      amount: '25.500000000000',
      threshold: '5.500000000000',
      consent_version: '2026-10-30',
    });
  });

  test('edits the selected project cap only from project settings', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, {
      requests,
      management: { companies: [demoCompany], projects: [demoProject] },
    });
    await stubBillingApi(page, { requests });
    await page.goto(
      `/console/settings/project/?company=${demoCompany.id}&project=${demoProject.id}`,
    );

    await expect(
      page.getByRole('heading', { level: 1, name: 'Impostazioni del progetto' }),
    ).toBeVisible();
    await expect(page.getByText('50,00 €').first()).toBeVisible();
    expect(requestsTo(requests, '/billing/wallet')).toHaveLength(0);
    expect(requestsTo(requests, '/api-keys')).toHaveLength(0);

    await page.getByRole('button', { name: 'Modifica limite' }).click();
    await page.getByLabel('Tetto di spesa').fill('0.003');
    await page.getByRole('button', { name: 'Salva limite' }).click();
    await expect(page.getByText('Limite di spesa aggiornato.')).toBeVisible();

    const limitPuts = putsToBilling(requests, '/projects/');
    expect(limitPuts).toHaveLength(1);
    expect(limitPuts[0]?.body).toMatchObject({ amount: '0.003000000000' });
    expect(limitPuts[0]?.headers['x-envai-project-id']).toBe(demoProject.id);
    expect(putsToBilling(requests, '/api-keys/')).toHaveLength(0);
  });

  test('preserves company and project settings scope through browser back and forward', async ({
    page,
  }) => {
    const requests: LoggedRequest[] = [];
    await openBillingPage(page, { requests });

    const projectSettings = page.getByRole('link', { name: 'Impostazioni del progetto' });
    await expect(projectSettings).toHaveAttribute(
      'href',
      `/console/settings/project/?company=${demoCompany.id}&project=${demoProject.id}`,
    );
    await projectSettings.click();
    await expect(
      page.getByRole('heading', { level: 1, name: 'Impostazioni del progetto' }),
    ).toBeVisible();
    await expect(page).toHaveURL(
      new RegExp(
        `/console/settings/project/\\?company=${demoCompany.id}&project=${demoProject.id}`,
      ),
    );

    await page.goBack();
    await expect(page.getByRole('heading', { level: 1, name: 'Fatturazione' })).toBeVisible();
    await expect(page).toHaveURL(
      new RegExp(`/console/settings/company/billing/\\?company=${demoCompany.id}$`),
    );
    await page.goForward();
    await expect(
      page.getByRole('heading', { level: 1, name: 'Impostazioni del progetto' }),
    ).toBeVisible();
    await expect(page).toHaveURL(
      new RegExp(
        `/console/settings/project/\\?company=${demoCompany.id}&project=${demoProject.id}`,
      ),
    );
    expect(requestsTo(requests, '/billing/wallet')).toHaveLength(1);
  });

  test('revalidates management data and refetches the wallet once after a project members 404', async ({
    page,
  }) => {
    const requests: LoggedRequest[] = [];
    await openBillingPage(page, { requests, projectMembersStatus: 404 });

    const projectSettings = page.getByRole('link', { name: 'Impostazioni del progetto' });
    const membersSnapshot = page.waitForResponse((response) =>
      response.url().includes(`/api/v1/projects/${demoProject.id}/members`),
    );
    await projectSettings.click();
    expect((await membersSnapshot).status()).toBe(404);

    const walletRefetch = page.waitForResponse((response) =>
      response.url().includes('/billing/wallet'),
    );
    await page.goBack();
    expect((await walletRefetch).request().method()).toBe('GET');
    await expect(page.getByRole('heading', { level: 1, name: 'Fatturazione' })).toBeVisible();
    await expect(page).toHaveURL(
      new RegExp(`/console/settings/company/billing/\\?company=${demoCompany.id}$`),
    );
    expect(requestsTo(requests, '/billing/wallet')).toHaveLength(2);
    expect(requestsTo(requests, '/billing/top-up')).toHaveLength(0);
  });

  test('keeps a dirty project cap draft when navigation is canceled', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, {
      requests,
      management: { companies: [demoCompany], projects: [demoProject] },
    });
    await stubBillingApi(page, { requests });
    await page.goto(
      `/console/settings/project/?company=${demoCompany.id}&project=${demoProject.id}`,
    );
    await page.getByRole('button', { name: 'Modifica limite' }).click();
    const amount = page.getByLabel('Tetto di spesa');
    await amount.fill('99');
    page.once('dialog', async (dialog) => {
      expect(dialog.type()).toBe('confirm');
      await dialog.dismiss();
    });
    await page.getByRole('button', { name: 'Menu utente' }).click();
    await page.getByRole('menuitem', { name: 'Impostazioni aziendali' }).click();
    await expect(page).toHaveURL(/\/console\/settings\/project\//);
    await expect(amount).toHaveValue('99');
    await page.getByRole('button', { name: 'Annulla', exact: true }).click();
    await expect(page.getByText('50,00 €').first()).toBeVisible();
  });

  test('quotes only on click and never reloads a failed mutation automatically', async ({
    page,
  }) => {
    const requests: LoggedRequest[] = [];
    await openBillingPage(page, { requests, quoteStatus: 500 });

    await page.getByRole('button', { name: 'Ricarica', exact: true }).click();
    const dialog = page.getByRole('dialog', { name: 'Ricarica credito' });
    await dialog.getByLabel('Credito da ricaricare').fill('10,00');
    await dialog.getByRole('button', { name: 'Richiedi preventivo' }).click();
    await expect(dialog.getByRole('alert')).toBeVisible();
    expect(postsToBilling(requests, '/billing/top-up-quotes')).toHaveLength(1);
    await page.waitForTimeout(400);
    expect(postsToBilling(requests, '/billing/top-up-quotes')).toHaveLength(1);
  });

  test('refuses an untrusted checkout url without navigating anywhere', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await openBillingPage(page, {
      requests,
      checkoutUrl: 'https://evil.example/pay',
    });

    await page.getByRole('button', { name: 'Ricarica', exact: true }).click();
    const dialog = page.getByRole('dialog', { name: 'Ricarica credito' });
    await dialog.getByLabel('Credito da ricaricare').fill('10,00');
    await dialog.getByRole('button', { name: 'Richiedi preventivo' }).click();
    await expect(dialog.getByText(/10,55 €/)).toBeVisible();
    await dialog.getByRole('button', { name: 'Continua con il pagamento' }).click();
    await expect(dialog.getByText(/indirizzo di pagamento ricevuto non è valido/)).toBeVisible();
    await expect(dialog.getByRole('link', { name: 'Vai al pagamento' })).toHaveCount(0);
    expect(page.url()).toContain('/console/settings/company/billing/');
  });

  test('validates the automatic top-up minimums before saving', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await openBillingPage(page, { requests });

    await page.getByRole('button', { name: 'Configura', exact: true }).click();
    await page.getByRole('checkbox', { name: 'Ricarica automatica attiva' }).check();
    await page.getByLabel('Importo della ricarica').fill('9,99');
    await page.getByLabel('Soglia di attivazione').fill('4,99');
    await page.getByRole('button', { name: 'Salva la configurazione' }).click();
    await expect(page.getByText('importo della ricarica deve essere almeno 10,00 €')).toBeVisible();
    await expect(
      page.getByText('La soglia di attivazione deve essere almeno 5,00 €.'),
    ).toBeVisible();
    await expect(
      page.getByText('Per attivare la ricarica automatica serve la tua autorizzazione esplicita.'),
    ).toBeVisible();
    expect(putsToBilling(requests, '/billing/auto-recharge')).toHaveLength(0);
  });

  test('disables the automatic top-up at any time, mid-flight and without payments', async ({
    page,
  }) => {
    const requests: LoggedRequest[] = [];
    await openBillingPage(page, {
      requests,
      wallet: {
        ...walletFixture,
        payments_configured: false,
        payment_method_configured: false,
        auto_recharge: {
          enabled: true,
          amount: '10.000000000000',
          threshold: '5.000000000000',
          state: 'pending',
          consent_version: '2026-09-01',
        },
      },
    });

    await expect(page.getByText('Un pagamento è in attesa di conferma')).toBeVisible();
    expect(putsToBilling(requests, '/billing/auto-recharge')).toHaveLength(0);

    await page.getByRole('button', { name: 'Configura', exact: true }).click();
    const autoDialog = page.getByRole('dialog', { name: 'Configura la ricarica automatica' });
    await expect(autoDialog).toBeVisible();
    await expect(page.getByLabel('Importo della ricarica')).toBeDisabled();
    await expect(page.getByLabel('Soglia di attivazione')).toBeDisabled();
    await expect(page.getByRole('checkbox', { name: 'Ricarica automatica attiva' })).toBeDisabled();
    await page.getByText("Condizioni dell'addebito automatico").click();
    await expect(page.getByText(/una sola ricarica per volta/)).toBeVisible();
    await expect(page.getByText(/può partire subito dopo l'attivazione/)).toBeVisible();
    await expect(page.getByText(/già autorizzato può ancora completarsi/)).toBeVisible();
    await expect(page.getByText(/in qualsiasi momento/)).toBeVisible();
    await expect(page.getByText('Il collegamento non comporta addebiti.')).toBeVisible();
    await expect(autoDialog.getByText(/5,5%/)).toHaveCount(0);
    await autoDialog.getByRole('button', { name: 'Annulla' }).click();
    await expect(autoDialog).toHaveCount(0);

    await page.getByRole('button', { name: 'Disattiva la ricarica automatica' }).click();
    await expect(
      page.getByText('Ricarica automatica disattivata: nessun nuovo addebito automatico partirà.'),
    ).toBeVisible();
    await expect(
      page.getByText('La disattivazione blocca solo le nuove autorizzazioni automatiche.'),
    ).toBeVisible();
    await page.getByRole('button', { name: 'Configura', exact: true }).click();
    await expect(page.getByLabel('Importo della ricarica')).toBeDisabled();
    const autoPuts = putsToBilling(requests, '/billing/auto-recharge');
    expect(autoPuts).toHaveLength(1);
    expect(autoPuts[0]?.body).toEqual({
      enabled: false,
      amount: null,
      threshold: null,
      consent_version: '2026-09-01',
    });
    expect(autoPuts[0]?.headers['x-csrf-token']).toBeTruthy();
  });

  test('opens the payment method setup once with an explicit navigation', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await openBillingPage(page, {
      requests,
      wallet: {
        ...walletFixture,
        payment_method_configured: false,
      },
    });

    await page.getByRole('button', { name: 'Configura', exact: true }).click();
    await page.getByRole('button', { name: 'Collega metodo di pagamento' }).click();
    const setupLink = page.getByRole('link', { name: 'Vai alla configurazione' });
    await expect(setupLink).toBeVisible();
    await expect(setupLink).toHaveAttribute('href', /^https:\/\/checkout\.stripe\.com\//);
    const setupPosts = postsToBilling(requests, '/payment-methods/setup');
    expect(setupPosts).toHaveLength(1);
    expect(setupPosts[0]?.body).toEqual({ consent_version: '2026-10-30' });
  });
});

test.describe('billing page role and configuration states', () => {
  test('redirects old company admin bookmarks to company settings without a project', async ({
    page,
  }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, {
      requests,
      management: { companies: [demoCompany], projects: [demoProject] },
    });
    await stubBillingApi(page, { requests });
    await page.goto(`/console/billing/?company=${demoCompany.id}&project=${demoProject.id}`);

    await expect(page.getByRole('heading', { level: 1, name: 'Fatturazione' })).toBeVisible();
    await expect(page).toHaveURL(`/console/settings/company/billing/?company=${demoCompany.id}`);
    expect(requestsTo(requests, '/billing/wallet')).toHaveLength(1);
  });

  test('redirects old assigned user bookmarks to project settings without reading the wallet', async ({
    page,
  }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, {
      requests,
      user: demoUser,
      management: { companies: [billingUser], projects: [demoProject] },
    });
    await stubBillingApi(page, {
      requests,
      settingsMembershipRole: 'user',
      projectLimit: { ...projectLimitFixture, can_manage: false },
    });
    await page.goto(`/console/billing/?company=${demoCompany.id}&project=${demoProject.id}`);

    await expect(
      page.getByRole('heading', { level: 1, name: 'Impostazioni del progetto' }),
    ).toBeVisible();
    await expect(page).toHaveURL(
      `/console/settings/project/?company=${demoCompany.id}&project=${demoProject.id}`,
    );
    await expect(
      page.getByText('Puoi consultare i limiti che ti riguardano senza modificarli.'),
    ).toBeVisible();
    expect(requestsTo(requests, '/billing/wallet')).toHaveLength(0);
  });

  test('keeps assigned users out of the wallet and links them to project limits', async ({
    page,
  }) => {
    const requests: LoggedRequest[] = [];
    await openBillingPage(
      page,
      {
        requests,
        projectLimit: { ...projectLimitFixture, can_manage: false },
      },
      { companies: [billingUser] },
    );

    await expect(
      page.getByText('Il portafoglio, le ricariche e la ricarica automatica'),
    ).toBeVisible();
    await expect(page.getByRole('button', { name: 'Ricarica', exact: true })).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Configura', exact: true })).toHaveCount(0);
    expect(requestsTo(requests, '/billing/wallet')).toHaveLength(0);
    expect(requestsTo(requests, '/billing/top-up')).toHaveLength(0);
    expect(requestsTo(requests, '/spend-limit')).toHaveLength(0);

    const projectSettings = page.getByRole('link', {
      name: 'Apri le impostazioni del progetto per consultare i limiti.',
    });
    await expect(projectSettings).toHaveAttribute(
      'href',
      `/console/settings/project/?company=${demoCompany.id}&project=${demoProject.id}`,
    );
    await projectSettings.click();
    await expect(
      page.getByText('Puoi consultare i limiti che ti riguardano senza modificarli.'),
    ).toBeVisible();
    await expect(page.getByRole('button', { name: 'Modifica limite' })).toHaveCount(0);
    expect(requestsTo(requests, '/billing/wallet')).toHaveLength(0);
    expect(putsToBilling(requests, '/spend-limit')).toHaveLength(0);
  });

  test('states the disabled capability without inventing a zero balance', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await openBillingPage(page, { requests, wallet: disabledWalletFixture });

    await expect(page.getByText('Fatturazione non attiva')).toBeVisible();
    const walletCard = page.getByRole('region', { name: 'Portafoglio aziendale' });
    await expect(walletCard.getByText('0,00 €')).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Ricarica', exact: true })).toBeDisabled();
  });

  test('keeps the wallet usable for an admin when the company has no projects', async ({
    page,
  }) => {
    const requests: LoggedRequest[] = [];
    await openBillingPage(page, { requests }, { projects: [] });

    await expect(page.getByText('0,002 €', { exact: true })).toBeVisible();
    expect(requestsTo(requests, '/spend-limit')).toHaveLength(0);
    await page.getByRole('button', { name: 'Ricarica', exact: true }).click();
    await expect(page.getByRole('dialog', { name: 'Ricarica credito' })).toBeVisible();
  });

  test('does not load project or key caps on company billing settings', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await openBillingPage(page, { requests });

    await expect(page.getByText('0,002 €', { exact: true })).toBeVisible();
    await expect(page.getByText('Limiti di spesa', { exact: true })).toHaveCount(0);
    expect(requestsTo(requests, '/spend-limit')).toHaveLength(0);
    expect(requestsTo(requests, '/api-keys')).toHaveLength(0);
  });
});

test.describe('billing page keyboard, theme and responsive layout', () => {
  test('opens and closes the quote dialog with the keyboard', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await openBillingPage(page, { requests });

    const topupButton = page.getByRole('button', { name: 'Ricarica', exact: true });
    await topupButton.focus();
    await page.keyboard.press('Enter');
    const dialog = page.getByRole('dialog', { name: 'Ricarica credito' });
    await expect(dialog).toBeVisible();
    const focusedInDialog = await page.evaluate(() => {
      const active = document.activeElement;
      return active !== null && active.closest('dialog') !== null;
    });
    expect(focusedInDialog).toBe(true);
    await page.keyboard.press('Escape');
    await expect(dialog).toHaveCount(0);
    await expect(topupButton).toBeFocused();
  });

  test('keeps the dark theme and reflow across the billing screens', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await openBillingPage(page, { requests });

    await page.getByRole('switch', { name: 'Tema scuro' }).click();
    await expect(page.locator('[data-console-theme]')).toHaveAttribute(
      'data-console-theme',
      'dark',
    );
    await page.getByRole('switch', { name: 'Tema scuro' }).click();
    await expect(page.locator('[data-console-theme]')).toHaveAttribute(
      'data-console-theme',
      'light',
    );
    await expect(page.getByText('0,002 €', { exact: true })).toBeVisible();
  });

  test('reflows at 320px without horizontal overflow', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await page.setViewportSize({ width: 320, height: 720 });
    await openBillingPage(page, { requests });

    await expect(page.getByRole('heading', { level: 1, name: 'Fatturazione' })).toBeVisible();
    await expect(page.getByText('0,002 €', { exact: true })).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
      320,
    );

    const topupButton = page.getByRole('button', { name: 'Ricarica', exact: true });
    const box = await topupButton.boundingBox();
    expect(box?.height ?? 0).toBeGreaterThanOrEqual(44);

    await topupButton.click();
    const dialog = page.getByRole('dialog', { name: 'Ricarica credito' });
    await expect(dialog).toBeVisible();
    const dialogBox = await dialog.boundingBox();
    expect(dialogBox?.x ?? 0).toBeGreaterThanOrEqual(0);
    expect((dialogBox?.x ?? 0) + (dialogBox?.width ?? 0)).toBeLessThanOrEqual(320);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
      320,
    );
    await page.keyboard.press('Escape');
  });
});
