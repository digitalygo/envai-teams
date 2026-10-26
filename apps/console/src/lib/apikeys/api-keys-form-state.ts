import type { ApiKeyCreateBody, ApiKeyExpiration } from './schemas';

export type ApiKeyFormState = {
  name: string;
  expiresAt: ApiKeyExpiration;
};

export const emptyApiKeyFormState: ApiKeyFormState = {
  name: '',
  expiresAt: '30d',
};

export const maxApiKeyNameCodepoints = 255;

export type ApiKeyFormIssue = 'nameRequired' | 'nameTooLong';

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
  return issues;
}

export function apiKeyCreatePayload(state: ApiKeyFormState): ApiKeyCreateBody {
  return { name: state.name, expires_at: state.expiresAt };
}
