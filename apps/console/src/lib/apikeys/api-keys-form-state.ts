import {
  emptySpendLimitFormState,
  isSpendLimitFormDirty,
  spendLimitFormIssues,
  spendLimitUpdateBody,
  type SpendLimitFormIssue,
  type SpendLimitFormState,
} from '@/lib/billing/form-state';
import type { ApiKeyCreateBody, ApiKeyExpiration, ApiKeySpendLimit } from './schemas';

export type ApiKeyFormState = {
  name: string;
  expiresAt: ApiKeyExpiration | '';
};

export const emptyApiKeyFormState: ApiKeyFormState = {
  name: '',
  expiresAt: '',
};

export const maxApiKeyNameCodepoints = 255;

export type ApiKeyFormIssue = 'nameRequired' | 'nameTooLong' | 'expirationRequired';

export function isApiKeyFormDirty(state: ApiKeyFormState): boolean {
  return (
    state.name !== emptyApiKeyFormState.name || state.expiresAt !== emptyApiKeyFormState.expiresAt
  );
}

function codePointLength(value: string): number {
  return [...value].length;
}

export function apiKeyFormIssues(state: ApiKeyFormState): ApiKeyFormIssue[] {
  const issues: ApiKeyFormIssue[] = [];
  if (state.name.trim() === '') {
    issues.push('nameRequired');
  }
  if (codePointLength(state.name) > maxApiKeyNameCodepoints) {
    issues.push('nameTooLong');
  }
  if (state.expiresAt === '') {
    issues.push('expirationRequired');
  }
  return issues;
}

export function apiKeyCreatePayload(
  state: ApiKeyFormState & { expiresAt: ApiKeyExpiration },
  limit?: SpendLimitFormState,
): ApiKeyCreateBody {
  const payload: ApiKeyCreateBody = { name: state.name, expires_at: state.expiresAt };
  const spendLimit = limit === undefined ? undefined : apiKeySpendLimitPayload(limit);
  if (spendLimit !== undefined) {
    payload.spend_limit = spendLimit;
  }
  return payload;
}

export type ApiKeyLimitFormState = SpendLimitFormState;

export type ApiKeyLimitFormIssue = SpendLimitFormIssue;

export const emptyApiKeyLimitFormState = emptySpendLimitFormState;

export function isApiKeyLimitFormDirty(state: SpendLimitFormState): boolean {
  return isSpendLimitFormDirty(state, emptySpendLimitFormState());
}

export function apiKeyLimitFormIssues(state: SpendLimitFormState): SpendLimitFormIssue[] {
  return spendLimitFormIssues(state);
}

export function apiKeySpendLimitPayload(limit: SpendLimitFormState): ApiKeySpendLimit | undefined {
  const body = spendLimitUpdateBody(limit);
  if (body === null || body.amount === null) {
    return undefined;
  }
  return { amount: body.amount, reset: body.reset };
}
