import { ApiError } from '@/lib/api/errors';
import { laravelPageSchema, mutateResource, readResource } from '@/lib/api/request';
import { moneyCompare, normalizeMoney, zeroMoney } from '@/lib/billing/money';
import { managementQueryKey } from '@/lib/tenancy/query-keys';
import {
  autoRechargeSchema,
  paymentMethodSetupSchema,
  spendLimitSchema,
  topupCheckoutSchema,
  topupQuoteSchema,
  transactionSchema,
  walletSchema,
  type AutoRecharge,
  type PaymentMethodSetup,
  type ResetSchedule,
  type SpendLimit,
  type TopupCheckout,
  type TopupQuote,
  type TransactionPage,
  type Wallet,
} from './schemas';

export type BillingScope = {
  companyId: string;
  userId: string;
};

export type AutoRechargeUpdate = {
  enabled: boolean;
  amount: string | null;
  threshold: string | null;
  consentVersion: string;
};

export type SpendLimitUpdate = {
  amount: string | null;
  reset: ResetSchedule | null;
};

const transactionPage = laravelPageSchema(transactionSchema);

function requireIdentifier(value: string): string {
  const trimmed = value.trim();
  if (trimmed === '') {
    throw new ApiError('notFound');
  }
  return trimmed;
}

export function billingWalletQueryKey(scope: BillingScope) {
  return managementQueryKey({ companyId: scope.companyId }, 'billing', scope.userId, 'wallet');
}

export function billingTransactionsQueryKey(scope: BillingScope, page: number) {
  return managementQueryKey(
    { companyId: scope.companyId },
    'billing',
    scope.userId,
    'transactions',
    String(page),
  );
}

export function projectSpendLimitQueryKey(scope: BillingScope, projectId: string) {
  return managementQueryKey(
    { companyId: scope.companyId },
    'billing',
    scope.userId,
    'spend-limit',
    'project',
    projectId,
  );
}

export function apiKeySpendLimitQueryKey(scope: BillingScope, apiKeyId: string) {
  return managementQueryKey(
    { companyId: scope.companyId },
    'billing',
    scope.userId,
    'spend-limit',
    'api-key',
    apiKeyId,
  );
}

export function trustedCheckoutUrl(raw: string): string | null {
  let parsed: URL;
  try {
    parsed = new URL(raw);
  } catch {
    return null;
  }
  if (parsed.protocol !== 'https:') {
    return null;
  }
  if (parsed.username !== '' || parsed.password !== '') {
    return null;
  }
  if (parsed.port !== '' && parsed.port !== '443') {
    return null;
  }
  const hostname = parsed.hostname.toLowerCase();
  if (hostname !== 'checkout.stripe.com' && hostname !== 'billing.stripe.com') {
    return null;
  }
  return parsed.toString();
}

export async function getWallet(args: {
  companyId: string;
  signal?: AbortSignal;
}): Promise<Wallet> {
  const companyId = requireIdentifier(args.companyId);
  const wallet = await readResource({
    path: `/companies/${encodeURIComponent(companyId)}/billing/wallet`,
    signal: args.signal,
    schema: walletSchema,
    envelope: 'wrapped',
  });
  if (wallet.company_id !== companyId) {
    throw new ApiError('server');
  }
  return wallet;
}

export async function listTransactions(args: {
  companyId: string;
  page: number;
  perPage: number;
  signal?: AbortSignal;
}): Promise<TransactionPage> {
  const companyId = requireIdentifier(args.companyId);
  return readResource({
    path: `/companies/${encodeURIComponent(companyId)}/billing/transactions`,
    params: { page: args.page, per_page: args.perPage },
    signal: args.signal,
    schema: transactionPage,
  });
}

export async function quoteTopup(args: {
  companyId: string;
  creditAmount: string;
}): Promise<TopupQuote> {
  const companyId = requireIdentifier(args.companyId);
  return mutateResource({
    method: 'post',
    path: `/companies/${encodeURIComponent(companyId)}/billing/top-up-quotes`,
    body: { credit_amount: args.creditAmount },
    schema: topupQuoteSchema,
    envelope: 'wrapped',
  });
}

export async function createTopup(args: {
  companyId: string;
  creditAmount: string;
  quoteVersion: string;
  consentVersion?: string | null;
}): Promise<TopupCheckout> {
  const companyId = requireIdentifier(args.companyId);
  const credit = normalizeMoney(args.creditAmount);
  if (credit === null || moneyCompare(credit, zeroMoney) <= 0) {
    throw new ApiError('validation');
  }
  const body: Record<string, unknown> = {
    credit_amount: args.creditAmount,
    quote_version: args.quoteVersion,
  };
  if (args.consentVersion !== undefined) {
    body.consent_version = args.consentVersion;
  }
  return mutateResource({
    method: 'post',
    path: `/companies/${encodeURIComponent(companyId)}/billing/top-ups`,
    body,
    schema: topupCheckoutSchema,
    envelope: 'wrapped',
  });
}

export async function setupPaymentMethod(args: {
  companyId: string;
  consentVersion: string;
}): Promise<PaymentMethodSetup> {
  const companyId = requireIdentifier(args.companyId);
  return mutateResource({
    method: 'post',
    path: `/companies/${encodeURIComponent(companyId)}/billing/payment-methods/setup`,
    body: { consent_version: args.consentVersion },
    schema: paymentMethodSetupSchema,
    envelope: 'wrapped',
  });
}

export async function updateAutoRecharge(args: {
  companyId: string;
  update: AutoRechargeUpdate;
}): Promise<AutoRecharge> {
  const companyId = requireIdentifier(args.companyId);
  return mutateResource({
    method: 'put',
    path: `/companies/${encodeURIComponent(companyId)}/billing/auto-recharge`,
    body: {
      enabled: args.update.enabled,
      amount: args.update.amount,
      threshold: args.update.threshold,
      consent_version: args.update.consentVersion,
    },
    schema: autoRechargeSchema,
    envelope: 'wrapped',
  });
}

export async function getProjectSpendLimit(args: {
  projectId: string;
  signal?: AbortSignal;
}): Promise<SpendLimit> {
  const projectId = requireIdentifier(args.projectId);
  const limit = await readResource({
    path: `/projects/${encodeURIComponent(projectId)}/spend-limit`,
    projectId,
    signal: args.signal,
    schema: spendLimitSchema,
    envelope: 'wrapped',
  });
  if (limit.project_id !== projectId || limit.api_key_id != null) {
    throw new ApiError('server');
  }
  return limit;
}

export async function updateProjectSpendLimit(args: {
  projectId: string;
  update: SpendLimitUpdate;
}): Promise<SpendLimit> {
  const projectId = requireIdentifier(args.projectId);
  const limit = await mutateResource({
    method: 'put',
    path: `/projects/${encodeURIComponent(projectId)}/spend-limit`,
    projectId,
    body: { amount: args.update.amount, reset: args.update.reset },
    schema: spendLimitSchema,
    envelope: 'wrapped',
  });
  if (limit.project_id !== projectId || limit.api_key_id != null) {
    throw new ApiError('server');
  }
  return limit;
}

function assertKnownKey(args: { apiKeyId: string; allowedKeyIds: readonly string[] }): string {
  const apiKeyId = requireIdentifier(args.apiKeyId);
  if (!args.allowedKeyIds.includes(apiKeyId)) {
    throw new ApiError('notFound');
  }
  return apiKeyId;
}

export async function getApiKeySpendLimit(args: {
  projectId: string;
  apiKeyId: string;
  allowedKeyIds: readonly string[];
  signal?: AbortSignal;
}): Promise<SpendLimit> {
  const projectId = requireIdentifier(args.projectId);
  const apiKeyId = assertKnownKey(args);
  const limit = await readResource({
    path: `/api-keys/${encodeURIComponent(apiKeyId)}/spend-limit`,
    projectId,
    signal: args.signal,
    schema: spendLimitSchema,
    envelope: 'wrapped',
  });
  if (limit.project_id !== projectId || limit.api_key_id !== apiKeyId) {
    throw new ApiError('server');
  }
  return limit;
}

export async function updateApiKeySpendLimit(args: {
  projectId: string;
  apiKeyId: string;
  allowedKeyIds: readonly string[];
  update: SpendLimitUpdate;
}): Promise<SpendLimit> {
  const projectId = requireIdentifier(args.projectId);
  const apiKeyId = assertKnownKey(args);
  const limit = await mutateResource({
    method: 'put',
    path: `/api-keys/${encodeURIComponent(apiKeyId)}/spend-limit`,
    projectId,
    body: { amount: args.update.amount, reset: args.update.reset },
    schema: spendLimitSchema,
    envelope: 'wrapped',
  });
  if (limit.project_id !== projectId || limit.api_key_id !== apiKeyId) {
    throw new ApiError('server');
  }
  return limit;
}
