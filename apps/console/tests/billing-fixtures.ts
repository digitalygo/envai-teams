import {
  AxiosError,
  AxiosHeaders,
  type AxiosAdapter,
  type AxiosResponse,
  type InternalAxiosRequestConfig,
} from 'axios';
import { apiClient } from '@/lib/api/client';
import type { ApiKeyMetadata } from '@/lib/apikeys/schemas';
import type {
  AutoRecharge,
  PaymentMethodSetup,
  SpendLimit,
  TopupCheckout,
  TopupQuote,
  Transaction,
  Wallet,
} from '@/lib/billing/schemas';
import type { Company, Project } from '@/lib/tenancy/schemas';
import { normalizeMoney } from '@/lib/billing/money';
import type { RecordedRequest } from './mock-api';
import { createTenancyMockApi, type TenancyPages } from './tenancy-mock';

export type BillingStub = { status: number; body?: unknown; delayMs?: number };

export type BillingMockOptions = {
  companies?: TenancyPages<Company>;
  projects?: TenancyPages<Project>;
  apiKeys?: ApiKeyMetadata[];
  wallet?: Wallet | BillingStub;
  transactions?: Transaction[] | BillingStub;
  quote?: TopupQuote | BillingStub;
  topup?: TopupCheckout | BillingStub;
  setup?: PaymentMethodSetup | BillingStub;
  autoRecharge?: AutoRecharge | BillingStub;
  projectLimits?: Record<string, SpendLimit | BillingStub>;
  keyLimits?: Record<string, SpendLimit | BillingStub>;
  checkoutUrl?: string;
  setupUrl?: string;
};

export type BillingMockApi = {
  adapter: AxiosAdapter;
  requests: RecordedRequest[];
};

export const billingCompanyId = 'cmp_01j5abcdefghjkmnpqrstvwxyz';
export const billingProjectId = 'prj_01j5abcdefghjkmnpqrstvwxyz';
export const billingUserId = 'usr_01j5abcdefghjkmnpqrstvwxyz';
export const billingKeyId = 'key_01j5demoapikey00000000a';

export const fixtureWallet: Wallet = {
  company_id: billingCompanyId,
  currency: 'EUR',
  balance: '1234.560000000000',
  reserved: '0.500000000000',
  available: '1234.060000000000',
  revision: 7,
  enabled: true,
  payments_configured: true,
  payment_method_configured: true,
  financial_state: 'normal',
  financial_review_reason: null,
  auto_recharge: {
    enabled: false,
    amount: '10.000000000000',
    threshold: '5.000000000000',
    state: 'idle',
    consent_version: null,
  },
};

export const tinyWallet: Wallet = {
  ...fixtureWallet,
  balance: '0.003000000000',
  reserved: '0.001000000000',
  available: '0.002000000000',
};

export const negativeWallet: Wallet = {
  ...fixtureWallet,
  balance: '-0.003000000000',
  reserved: '0.000000000000',
  available: '-0.003000000000',
};

export const disabledWallet: Wallet = {
  company_id: billingCompanyId,
  currency: 'EUR',
  balance: null,
  reserved: null,
  available: null,
  revision: 0,
  enabled: false,
  payments_configured: false,
  payment_method_configured: false,
  financial_state: null,
  financial_review_reason: null,
  auto_recharge: {
    enabled: false,
    amount: '10.000000000000',
    threshold: '5.000000000000',
    state: 'disabled',
    consent_version: null,
  },
  capability: { configured: false, reason: 'billing_disabled', version: 'billing-v1' },
};

export const unconfiguredWallet: Wallet = {
  ...fixtureWallet,
  payments_configured: false,
  payment_method_configured: false,
};

export const reviewWallet: Wallet = {
  ...fixtureWallet,
  financial_state: 'review_required',
  financial_review_reason: 'refund_partial',
};

export const unknownReasonWallet: Wallet = {
  ...fixtureWallet,
  financial_state: 'review_required',
  financial_review_reason: 'motivo_sconosciuto_42',
};

export const fixtureTransaction: Transaction = {
  id: 'btx_01j5transaction00000000a',
  kind: 'consumption',
  amount: '-0.003000000000',
  currency: 'EUR',
  status: 'posted',
  created_at: '2026-10-29T10:15:00.000000Z',
};

export const fixtureTopupTransaction: Transaction = {
  id: 'btx_01j5transaction00000000b',
  kind: 'topup_credit',
  amount: '100.000000000000',
  currency: 'EUR',
  status: 'posted',
  created_at: '2026-10-29T11:00:00.000000Z',
  credit_amount: '100.000000000000',
  amount_paid: '105.500000000000',
  tax_amount: '23.210000000000',
};

export function fixtureSpendLimit(overrides: Partial<SpendLimit> = {}): SpendLimit {
  return {
    scope: 'project',
    scope_id: billingProjectId,
    project_id: billingProjectId,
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
    ...overrides,
  };
}

export function fixtureQuote(creditAmount: string): TopupQuote {
  const normalizedCredit = normalizeMoney(creditAmount) ?? '0.000000000000';
  const negative = normalizedCredit.startsWith('-');
  const units = BigInt(normalizedCredit.replace('-', '').replace('.', ''));
  const beforeTaxUnits = (units * 1055n + 500n) / 1000n;
  const digits = beforeTaxUnits.toString().padStart(13, '0');
  const beforeTax = `${negative ? '-' : ''}${digits.slice(0, digits.length - 12)}.${digits.slice(-12)}`;
  return {
    credit_amount: normalizedCredit,
    amount_before_tax: beforeTax,
    currency: 'EUR',
    quote_version: 'quote-v1',
    tax_status: 'pending',
  };
}

export function fixtureCheckout(args: {
  creditAmount: string;
  beforeTax: string;
  url?: string;
}): TopupCheckout {
  return {
    topup_id: 'top_01j5topup000000000000a',
    checkout_url: args.url ?? 'https://checkout.stripe.com/c/pay/cs_test_fixture',
    credit_amount: args.creditAmount,
    amount_before_tax: args.beforeTax,
    currency: 'EUR',
    quote_version: 'quote-v1',
    tax_status: 'pending',
  };
}

export const fixtureSetup: PaymentMethodSetup = {
  setup_id: 'set_01j5setup000000000000a',
  checkout_url: 'https://checkout.stripe.com/setup/cs_test_fixture',
  consent_version: '2026-10-30',
};

function isStub(value: unknown): value is BillingStub {
  return typeof value === 'object' && value !== null && 'status' in value;
}

function parseBody(raw: unknown): unknown {
  if (typeof raw === 'string') {
    try {
      return JSON.parse(raw);
    } catch {
      return raw;
    }
  }
  return raw;
}

function normalizeParams(params: unknown): Record<string, unknown> {
  if (typeof params !== 'object' || params === null) {
    return {};
  }
  return params as Record<string, unknown>;
}

function toRecord(body: unknown): Record<string, unknown> {
  return typeof body === 'object' && body !== null ? (body as Record<string, unknown>) : {};
}

function envelope(data: unknown): unknown {
  return { data };
}

function transactionPage(items: Transaction[], page: number): unknown {
  return {
    data: items,
    links: { first: null, last: null, prev: null, next: null },
    meta: {
      current_page: page,
      from: items.length === 0 ? null : 1,
      last_page: 1,
      per_page: 10,
      to: items.length === 0 ? null : items.length,
      total: items.length,
    },
  };
}

function defaultLimit(
  scope: 'project' | 'api_key',
  scopeId: string,
  projectId: string,
): SpendLimit {
  return fixtureSpendLimit({
    scope,
    scope_id: scopeId,
    project_id: projectId,
    api_key_id: scope === 'api_key' ? scopeId : null,
  });
}

export function createBillingMockApi(options: BillingMockOptions = {}): BillingMockApi {
  const tenancy = createTenancyMockApi({
    companies: options.companies ?? [[]],
    projects: options.projects ?? [[]],
  });
  const requests: RecordedRequest[] = [];
  const servedKeys = [...(options.apiKeys ?? [])];

  function respond(fixture: unknown, fallback: unknown): AxiosResponse {
    if (isStub(fixture)) {
      return {
        data: fixture.body ?? null,
        status: fixture.status,
        statusText: '',
        headers: {},
        config: {} as InternalAxiosRequestConfig,
      };
    }
    return {
      data: envelope(fixture ?? fallback),
      status: 200,
      statusText: '',
      headers: {},
      config: {} as InternalAxiosRequestConfig,
    };
  }

  function delayFor(fixture: unknown): Promise<void> {
    const delayMs = isStub(fixture) ? (fixture.delayMs ?? 0) : 0;
    return delayMs > 0 ? new Promise((resolve) => setTimeout(resolve, delayMs)) : Promise.resolve();
  }

  const adapter: AxiosAdapter = async (
    config: InternalAxiosRequestConfig,
  ): Promise<AxiosResponse> => {
    const method = (config.method ?? 'get').toLowerCase();
    const url = config.url ?? '';
    const headers = AxiosHeaders.from(config.headers).toJSON() as Record<string, unknown>;
    const params = normalizeParams(config.params);
    const body = parseBody(config.data);
    requests.push({ method, url, headers, params, data: body });

    const failure = (fixture: BillingStub): AxiosError => {
      return new AxiosError('request failed', 'ERR_BAD_RESPONSE', config, null, {
        data: fixture.body ?? null,
        status: fixture.status,
        statusText: '',
        headers: {},
        config,
      } as AxiosResponse);
    };

    if (method === 'get' && url === '/auth/csrf') {
      return {
        data: { data: { csrf_token: 'csrf-billing-fixture' } },
        status: 200,
        statusText: '',
        headers: {},
        config,
      };
    }

    if (method === 'get' && url === '/api-keys') {
      const projectId = String(
        headers['X-Envai-Project-Id'] ?? headers['x-envai-project-id'] ?? '',
      );
      return {
        data: { data: servedKeys.filter((key) => key.project_id === projectId) },
        status: 200,
        statusText: '',
        headers: {},
        config,
      };
    }

    const walletMatch = /^\/companies\/([^/]+)\/billing\/wallet$/.exec(url);
    if (method === 'get' && walletMatch !== null) {
      const fixture = options.wallet ?? fixtureWallet;
      await delayFor(fixture);
      if (isStub(fixture) && fixture.status >= 400) {
        throw failure(fixture);
      }
      return respond(fixture, fixtureWallet);
    }

    const transactionsMatch = /^\/companies\/([^/]+)\/billing\/transactions$/.exec(url);
    if (method === 'get' && transactionsMatch !== null) {
      const fixture = options.transactions ?? [fixtureTransaction];
      await delayFor(fixture);
      if (isStub(fixture)) {
        if (fixture.status >= 400) {
          throw failure(fixture);
        }
        return respond(fixture, fixtureTransaction);
      }
      return {
        data: transactionPage(fixture, Number(params.page ?? 1)),
        status: 200,
        statusText: '',
        headers: {},
        config,
      };
    }

    const quoteMatch = /^\/companies\/([^/]+)\/billing\/top-up-quotes$/.exec(url);
    if (method === 'post' && quoteMatch !== null) {
      const input = toRecord(body);
      const creditAmount = String(input.credit_amount ?? '0');
      const fixture = options.quote ?? fixtureQuote(creditAmount);
      await delayFor(fixture);
      if (isStub(fixture) && fixture.status >= 400) {
        throw failure(fixture);
      }
      return respond(fixture, fixtureQuote(creditAmount));
    }

    const topupMatch = /^\/companies\/([^/]+)\/billing\/top-ups$/.exec(url);
    if (method === 'post' && topupMatch !== null) {
      const input = toRecord(body);
      const creditAmount = normalizeMoney(String(input.credit_amount ?? '0')) ?? '0.000000000000';
      const quote = fixtureQuote(creditAmount);
      const fixture =
        options.topup ??
        fixtureCheckout({
          creditAmount: quote.credit_amount,
          beforeTax: quote.amount_before_tax,
          url: options.checkoutUrl,
        });
      await delayFor(fixture);
      if (isStub(fixture) && fixture.status >= 400) {
        throw failure(fixture);
      }
      return respond(
        fixture,
        fixtureCheckout({ creditAmount, beforeTax: quote.amount_before_tax }),
      );
    }

    const setupMatch = /^\/companies\/([^/]+)\/billing\/payment-methods\/setup$/.exec(url);
    if (method === 'post' && setupMatch !== null) {
      const fixture = options.setup ?? {
        ...fixtureSetup,
        checkout_url: options.setupUrl ?? fixtureSetup.checkout_url,
      };
      await delayFor(fixture);
      if (isStub(fixture) && fixture.status >= 400) {
        throw failure(fixture);
      }
      return respond(fixture, fixtureSetup);
    }

    const autoMatch = /^\/companies\/([^/]+)\/billing\/auto-recharge$/.exec(url);
    if (method === 'put' && autoMatch !== null) {
      const input = toRecord(body);
      const fixture = options.autoRecharge ?? {
        ...fixtureWallet.auto_recharge,
        enabled: Boolean(input.enabled),
        consent_version: String(input.consent_version ?? '2026-10-30'),
      };
      await delayFor(fixture);
      if (isStub(fixture) && fixture.status >= 400) {
        throw failure(fixture);
      }
      return respond(fixture, fixtureWallet.auto_recharge);
    }

    const projectLimitMatch = /^\/projects\/([^/]+)\/spend-limit$/.exec(url);
    if (projectLimitMatch !== null) {
      const projectId = decodeURIComponent(projectLimitMatch[1] ?? '');
      const fixture =
        options.projectLimits?.[projectId] ?? defaultLimit('project', projectId, projectId);
      if (isStub(fixture)) {
        if (fixture.status >= 400) {
          throw failure(fixture);
        }
        return respond(fixture, fixture);
      }
      if (method === 'put') {
        const input = toRecord(body);
        const updated: SpendLimit = {
          ...(fixture as SpendLimit),
          amount: input.amount === null ? null : normalizeMoney(String(input.amount)),
          reset:
            input.reset === null
              ? null
              : ((fixture as SpendLimit).reset ?? {
                  unit: 'day',
                  every: 1,
                  anchor_at: '2026-10-29T00:00:00+00:00',
                  timezone: 'UTC',
                }),
        };
        return respond(updated, updated);
      }
      return respond(fixture, fixture);
    }

    const keyLimitMatch = /^\/api-keys\/([^/]+)\/spend-limit$/.exec(url);
    if (keyLimitMatch !== null) {
      const apiKeyId = decodeURIComponent(keyLimitMatch[1] ?? '');
      const projectId = String(
        headers['X-Envai-Project-Id'] ?? headers['x-envai-project-id'] ?? '',
      );
      const fixture = options.keyLimits?.[apiKeyId] ?? defaultLimit('api_key', apiKeyId, projectId);
      if (isStub(fixture)) {
        if (fixture.status >= 400) {
          throw failure(fixture);
        }
        return respond(fixture, fixture);
      }
      return respond(fixture, fixture);
    }

    return tenancy.adapter(config);
  };

  return { adapter, requests };
}

export function setBillingMock(options: BillingMockOptions = {}): BillingMockApi {
  const mock = createBillingMockApi(options);
  apiClient.defaults.adapter = mock.adapter;
  return mock;
}

export function billingRequests(requests: RecordedRequest[], fragment: string): RecordedRequest[] {
  return requests.filter((request) => request.url.includes(fragment));
}
