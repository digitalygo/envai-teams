import { beforeEach, describe, expect, it } from 'vitest';
import { apiClient } from '@/lib/api/client';
import {
  apiKeySpendLimitQueryKey,
  billingTransactionsQueryKey,
  billingWalletQueryKey,
  createTopup,
  getApiKeySpendLimit,
  getProjectSpendLimit,
  getWallet,
  listTransactions,
  projectSpendLimitQueryKey,
  quoteTopup,
  setupPaymentMethod,
  trustedCheckoutUrl,
  updateApiKeySpendLimit,
  updateAutoRecharge,
  updateProjectSpendLimit,
} from '@/lib/billing/service';
import { createMockApi, headerValue, type MockRoute } from './mock-api';
import {
  billingCompanyId,
  billingProjectId,
  billingUserId,
  fixtureCheckout,
  fixtureQuote,
  fixtureSpendLimit,
  fixtureSetup,
  fixtureWallet,
  fixtureTopupTransaction,
} from './billing-fixtures';

const csrfRoute: MockRoute = {
  method: 'get',
  url: '/auth/csrf',
  status: 200,
  data: { data: { csrf_token: 'csrf-synthetic' } },
};

function setRoutes(routes: MockRoute[]) {
  const mock = createMockApi([csrfRoute, ...routes]);
  apiClient.defaults.adapter = mock.adapter;
  return mock;
}

beforeEach(() => {
  setRoutes([]);
});

describe('billing query keys', () => {
  it('scopes wallet and limit keys by company and user', () => {
    const scope = { companyId: billingCompanyId, userId: billingUserId };
    expect(billingWalletQueryKey(scope)).toEqual([
      'management',
      billingCompanyId,
      '*',
      'billing',
      billingUserId,
      'wallet',
    ]);
    expect(billingTransactionsQueryKey(scope, 2)).toEqual([
      'management',
      billingCompanyId,
      '*',
      'billing',
      billingUserId,
      'transactions',
      '2',
    ]);
    expect(projectSpendLimitQueryKey(scope, billingProjectId)).toEqual([
      'management',
      billingCompanyId,
      '*',
      'billing',
      billingUserId,
      'spend-limit',
      'project',
      billingProjectId,
    ]);
    expect(apiKeySpendLimitQueryKey(scope, 'key_1')).toEqual([
      'management',
      billingCompanyId,
      '*',
      'billing',
      billingUserId,
      'spend-limit',
      'api-key',
      'key_1',
    ]);
  });
});

describe('trusted checkout urls', () => {
  it('accepts only https stripe checkout hosts', () => {
    expect(trustedCheckoutUrl('https://checkout.stripe.com/c/pay/cs_test')).toBe(
      'https://checkout.stripe.com/c/pay/cs_test',
    );
    expect(trustedCheckoutUrl('https://billing.stripe.com/p/session/cs_test')).toBe(
      'https://billing.stripe.com/p/session/cs_test',
    );
    expect(trustedCheckoutUrl('http://checkout.stripe.com/c/pay/cs_test')).toBeNull();
    expect(trustedCheckoutUrl('https://checkout.stripe.com.evil.example/c/pay')).toBeNull();
    expect(trustedCheckoutUrl('javascript:alert(1)')).toBeNull();
    expect(trustedCheckoutUrl('https://evil.example/checkout')).toBeNull();
    expect(trustedCheckoutUrl('not a url')).toBeNull();
  });

  it('rejects embedded credentials and non default ports', () => {
    expect(trustedCheckoutUrl('https://evil@checkout.stripe.com/c/pay/cs_test')).toBeNull();
    expect(trustedCheckoutUrl('https://user:pass@billing.stripe.com/p/session')).toBeNull();
    expect(trustedCheckoutUrl('https://checkout.stripe.com:4444/c/pay/cs_test')).toBeNull();
    expect(trustedCheckoutUrl('https://billing.stripe.com:8443/p/session/cs_test')).toBeNull();
  });

  it('normalizes the default https port and keeps legit paths and fragments', () => {
    expect(trustedCheckoutUrl('https://checkout.stripe.com:443/c/pay/cs_test?locale=it#step')).toBe(
      'https://checkout.stripe.com/c/pay/cs_test?locale=it#step',
    );
    expect(trustedCheckoutUrl('https://billing.stripe.com/p/session/cs_test#done')).toBe(
      'https://billing.stripe.com/p/session/cs_test#done',
    );
    expect(trustedCheckoutUrl('https://CHECKOUT.STRIPE.COM/c/pay/cs_test')).toBe(
      'https://checkout.stripe.com/c/pay/cs_test',
    );
  });
});

describe('wallet and transactions', () => {
  it('reads the wallet by company id without any project header', async () => {
    const mock = setRoutes([
      {
        method: 'get',
        url: `/companies/${billingCompanyId}/billing/wallet`,
        status: 200,
        data: { data: fixtureWallet },
      },
    ]);

    const wallet = await getWallet({ companyId: billingCompanyId });

    expect(wallet).toEqual(fixtureWallet);
    const request = mock.requests.find((candidate) => candidate.url.includes('/billing/wallet'));
    expect(request?.method).toBe('get');
    expect(headerValue(request?.headers ?? {}, 'X-Envai-Project-Id')).toBeUndefined();
    expect(headerValue(request?.headers ?? {}, 'X-CSRF-TOKEN')).toBeUndefined();
  });

  it('rejects a wallet that reports another company', async () => {
    setRoutes([
      {
        method: 'get',
        url: `/companies/${billingCompanyId}/billing/wallet`,
        status: 200,
        data: { data: { ...fixtureWallet, company_id: 'cmp_other' } },
      },
    ]);

    await expect(getWallet({ companyId: billingCompanyId })).rejects.toMatchObject({
      kind: 'server',
    });
  });

  it('rejects empty company ids before any request', async () => {
    const mock = setRoutes([]);
    await expect(getWallet({ companyId: '  ' })).rejects.toMatchObject({ kind: 'notFound' });
    expect(mock.requests).toHaveLength(0);
  });

  it('lists transactions with pagination params and no project header', async () => {
    const mock = setRoutes([
      {
        method: 'get',
        url: `/companies/${billingCompanyId}/billing/transactions`,
        status: 200,
        data: {
          data: [fixtureTopupTransaction],
          links: { first: null, last: null, prev: null, next: null },
          meta: { current_page: 2, last_page: 3, per_page: 10, total: 25 },
        },
      },
    ]);

    const page = await listTransactions({
      companyId: billingCompanyId,
      page: 2,
      perPage: 10,
    });

    expect(page.data).toEqual([fixtureTopupTransaction]);
    expect(page.meta.last_page).toBe(3);
    const request = mock.requests.find((candidate) =>
      candidate.url.includes('/billing/transactions'),
    );
    expect(request?.params).toEqual({ page: 2, per_page: 10 });
    expect(headerValue(request?.headers ?? {}, 'X-Envai-Project-Id')).toBeUndefined();
  });
});

describe('top-up mutations', () => {
  it('posts the quote body with csrf and returns the frozen quote', async () => {
    const mock = setRoutes([
      {
        method: 'post',
        url: `/companies/${billingCompanyId}/billing/top-up-quotes`,
        status: 200,
        data: { data: fixtureQuote('100.00') },
      },
    ]);

    const quote = await quoteTopup({ companyId: billingCompanyId, creditAmount: '100.00' });

    expect(quote.amount_before_tax).toBe('105.500000000000');
    const request = mock.requests.find((candidate) =>
      candidate.url.includes('/billing/top-up-quotes'),
    );
    expect(request?.method).toBe('post');
    expect(request?.data).toEqual({ credit_amount: '100.00' });
    expect(headerValue(request?.headers ?? {}, 'X-CSRF-TOKEN')).toBe('csrf-synthetic');
  });

  it('posts the top-up with the quote version and optional consent', async () => {
    const mock = setRoutes([
      {
        method: 'post',
        url: `/companies/${billingCompanyId}/billing/top-ups`,
        status: 200,
        data: {
          data: fixtureCheckout({
            creditAmount: '100.000000000000',
            beforeTax: '105.500000000000',
          }),
        },
      },
    ]);

    const created = await createTopup({
      companyId: billingCompanyId,
      creditAmount: '100.00',
      quoteVersion: 'quote-v1',
    });

    expect(created.checkout_url).toContain('https://checkout.stripe.com');
    const request = mock.requests.find((candidate) => candidate.url.includes('/billing/top-ups'));
    expect(request?.data).toEqual({ credit_amount: '100.00', quote_version: 'quote-v1' });
    expect(headerValue(request?.headers ?? {}, 'X-CSRF-TOKEN')).toBe('csrf-synthetic');

    const secondMock = setRoutes([
      {
        method: 'post',
        url: `/companies/${billingCompanyId}/billing/top-ups`,
        status: 200,
        data: {
          data: fixtureCheckout({
            creditAmount: '10.000000000000',
            beforeTax: '10.550000000000',
          }),
        },
      },
    ]);
    await createTopup({
      companyId: billingCompanyId,
      creditAmount: '10.00',
      quoteVersion: 'quote-v2',
      consentVersion: '2026-10-30',
    });
    const withConsent = secondMock.requests.find((candidate) =>
      candidate.url.includes('/billing/top-ups'),
    );
    expect(withConsent?.data).toEqual({
      credit_amount: '10.00',
      quote_version: 'quote-v2',
      consent_version: '2026-10-30',
    });
  });

  it('never creates a checkout for zero or negative credit', async () => {
    const mock = setRoutes([]);

    await expect(
      createTopup({
        companyId: billingCompanyId,
        creditAmount: '0.000000000000',
        quoteVersion: 'quote-v1',
      }),
    ).rejects.toMatchObject({ kind: 'validation' });
    await expect(
      createTopup({
        companyId: billingCompanyId,
        creditAmount: '-1.000000000000',
        quoteVersion: 'quote-v1',
      }),
    ).rejects.toMatchObject({ kind: 'validation' });
    expect(
      mock.requests.filter((candidate) => candidate.url.includes('/billing/top-ups')),
    ).toHaveLength(0);
  });

  it('posts the payment method setup with the consent version', async () => {
    const mock = setRoutes([
      {
        method: 'post',
        url: `/companies/${billingCompanyId}/billing/payment-methods/setup`,
        status: 200,
        data: { data: fixtureSetup },
      },
    ]);

    const setup = await setupPaymentMethod({
      companyId: billingCompanyId,
      consentVersion: '2026-10-30',
    });

    expect(setup.setup_id).toBe(fixtureSetup.setup_id);
    const request = mock.requests.find((candidate) =>
      candidate.url.includes('/billing/payment-methods/setup'),
    );
    expect(request?.data).toEqual({ consent_version: '2026-10-30' });
    expect(headerValue(request?.headers ?? {}, 'X-CSRF-TOKEN')).toBe('csrf-synthetic');
  });

  it('puts the auto recharge update as plain fields', async () => {
    const mock = setRoutes([
      {
        method: 'put',
        url: `/companies/${billingCompanyId}/billing/auto-recharge`,
        status: 200,
        data: { data: { ...fixtureWallet.auto_recharge, enabled: true } },
      },
    ]);

    await updateAutoRecharge({
      companyId: billingCompanyId,
      update: {
        enabled: true,
        amount: '25.500000000000',
        threshold: '5.500000000000',
        consentVersion: '2026-10-30',
      },
    });

    const request = mock.requests.find((candidate) =>
      candidate.url.includes('/billing/auto-recharge'),
    );
    expect(request?.data).toEqual({
      enabled: true,
      amount: '25.500000000000',
      threshold: '5.500000000000',
      consent_version: '2026-10-30',
    });
    expect(headerValue(request?.headers ?? {}, 'X-CSRF-TOKEN')).toBe('csrf-synthetic');
  });
});

describe('spend limit access', () => {
  it('reads and updates the project limit with the project header', async () => {
    const mock = setRoutes([
      {
        method: 'get',
        url: `/projects/${billingProjectId}/spend-limit`,
        status: 200,
        data: { data: fixtureSpendLimit() },
      },
      {
        method: 'put',
        url: `/projects/${billingProjectId}/spend-limit`,
        status: 200,
        data: { data: fixtureSpendLimit({ amount: null, reset: null }) },
      },
    ]);

    const limit = await getProjectSpendLimit({ projectId: billingProjectId });
    expect(limit.can_manage).toBe(true);
    const updated = await updateProjectSpendLimit({
      projectId: billingProjectId,
      update: { amount: null, reset: null },
    });
    expect(updated.amount).toBeNull();

    const read = mock.requests.find(
      (candidate) => candidate.method === 'get' && candidate.url.includes('/spend-limit'),
    );
    expect(headerValue(read?.headers ?? {}, 'X-Envai-Project-Id')).toBe(billingProjectId);
    const write = mock.requests.find(
      (candidate) => candidate.method === 'put' && candidate.url.includes('/projects/'),
    );
    expect(write?.data).toEqual({ amount: null, reset: null });
    expect(headerValue(write?.headers ?? {}, 'X-CSRF-TOKEN')).toBe('csrf-synthetic');
    expect(headerValue(write?.headers ?? {}, 'X-Envai-Project-Id')).toBe(billingProjectId);
  });

  it('never requests an arbitrary or cross project key limit', async () => {
    const mock = setRoutes([]);

    await expect(
      getApiKeySpendLimit({
        projectId: billingProjectId,
        apiKeyId: 'key_foreign',
        allowedKeyIds: ['key_known'],
      }),
    ).rejects.toMatchObject({ kind: 'notFound' });
    await expect(
      updateApiKeySpendLimit({
        projectId: billingProjectId,
        apiKeyId: 'key_foreign',
        allowedKeyIds: ['key_known'],
        update: { amount: null, reset: null },
      }),
    ).rejects.toMatchObject({ kind: 'notFound' });
    expect(mock.requests).toHaveLength(0);
  });

  it('reads and updates a known key limit with the mandatory project header', async () => {
    const keyLimit = fixtureSpendLimit({
      scope: 'api_key',
      scope_id: 'key_known',
      api_key_id: 'key_known',
    });
    const mock = setRoutes([
      {
        method: 'get',
        url: '/api-keys/key_known/spend-limit',
        status: 200,
        data: { data: keyLimit },
      },
      {
        method: 'put',
        url: '/api-keys/key_known/spend-limit',
        status: 200,
        data: { data: { ...keyLimit, amount: '0.000000000000' } },
      },
    ]);

    const limit = await getApiKeySpendLimit({
      projectId: billingProjectId,
      apiKeyId: 'key_known',
      allowedKeyIds: ['key_known'],
    });
    expect(limit.scope).toBe('api_key');
    const updated = await updateApiKeySpendLimit({
      projectId: billingProjectId,
      apiKeyId: 'key_known',
      allowedKeyIds: ['key_known'],
      update: { amount: '0', reset: null },
    });
    expect(updated.amount).toBe('0.000000000000');

    const read = mock.requests.find(
      (candidate) => candidate.method === 'get' && candidate.url.includes('/api-keys/'),
    );
    expect(headerValue(read?.headers ?? {}, 'X-Envai-Project-Id')).toBe(billingProjectId);
    const write = mock.requests.find(
      (candidate) => candidate.method === 'put' && candidate.url.includes('/api-keys/'),
    );
    expect(write?.data).toEqual({ amount: '0', reset: null });
    expect(headerValue(write?.headers ?? {}, 'X-Envai-Project-Id')).toBe(billingProjectId);
    expect(headerValue(write?.headers ?? {}, 'X-CSRF-TOKEN')).toBe('csrf-synthetic');
  });

  it('rejects a key limit payload bound to another project or key', async () => {
    setRoutes([
      {
        method: 'get',
        url: '/api-keys/key_known/spend-limit',
        status: 200,
        data: {
          data: fixtureSpendLimit({
            scope: 'api_key',
            scope_id: 'key_known',
            api_key_id: 'key_known',
            project_id: 'prj_other',
          }),
        },
      },
    ]);

    await expect(
      getApiKeySpendLimit({
        projectId: billingProjectId,
        apiKeyId: 'key_known',
        allowedKeyIds: ['key_known'],
      }),
    ).rejects.toMatchObject({ kind: 'server' });
  });
});

describe('typed errors', () => {
  it('maps billing and transport failures to typed api errors', async () => {
    setRoutes([
      {
        method: 'get',
        url: `/companies/${billingCompanyId}/billing/wallet`,
        status: 403,
        data: { error: { type: 'billing_error', code: 'billing_forbidden' } },
      },
    ]);
    await expect(getWallet({ companyId: billingCompanyId })).rejects.toMatchObject({
      kind: 'forbidden',
      apiType: 'billing_error',
    });

    setRoutes([
      {
        method: 'get',
        url: `/companies/${billingCompanyId}/billing/wallet`,
        status: 402,
        data: { error: { type: 'billing_error', code: 'billing_disabled' } },
      },
    ]);
    await expect(getWallet({ companyId: billingCompanyId })).rejects.toMatchObject({
      kind: 'server',
      apiType: 'billing_error',
    });

    setRoutes([
      {
        method: 'get',
        url: `/companies/${billingCompanyId}/billing/wallet`,
        status: 500,
        data: {},
      },
    ]);
    await expect(getWallet({ companyId: billingCompanyId })).rejects.toMatchObject({
      kind: 'server',
    });
  });
});
