import { describe, expect, it } from 'vitest';
import {
  apiKeyCreatePayload,
  apiKeyFormIssues,
  emptyApiKeyFormState,
  isApiKeyFormDirty,
  maxApiKeyNameCodepoints,
} from '@/lib/apikeys/api-keys-form-state';

describe('apiKeyFormIssues', () => {
  it('requires a non-empty name', () => {
    expect(apiKeyFormIssues(emptyApiKeyFormState)).toEqual(['nameRequired']);
    expect(apiKeyFormIssues({ name: '   ', expiresAt: '30d' })).toEqual(['nameRequired']);
  });

  it('accepts a name of exactly 255 unicode codepoints', () => {
    const name = 'chiave-'.padEnd(252, 'a') + '🚀'.repeat(3);
    expect([...name].length).toBe(maxApiKeyNameCodepoints);
    expect(apiKeyFormIssues({ name, expiresAt: '30d' })).toEqual([]);
  });

  it('counts astral codepoints and rejects 256 of them', () => {
    const name = '🚀'.repeat(maxApiKeyNameCodepoints + 1);
    expect([...name].length).toBe(256);
    expect(apiKeyFormIssues({ name, expiresAt: '1y' })).toEqual(['nameTooLong']);
  });

  it('rejects 256 BMP characters', () => {
    const name = 'a'.repeat(maxApiKeyNameCodepoints + 1);
    expect(apiKeyFormIssues({ name, expiresAt: 'never' })).toEqual(['nameTooLong']);
  });

  it('accepts a valid name', () => {
    expect(apiKeyFormIssues({ name: 'ci-deploy', expiresAt: '90d' })).toEqual([]);
  });
});

describe('isApiKeyFormDirty', () => {
  it('is clean when empty', () => {
    expect(isApiKeyFormDirty(emptyApiKeyFormState)).toBe(false);
  });

  it('is dirty with a name or a non-default expiration', () => {
    expect(isApiKeyFormDirty({ name: 'k', expiresAt: '30d' })).toBe(true);
    expect(isApiKeyFormDirty({ name: '', expiresAt: '1y' })).toBe(true);
  });
});

describe('apiKeyCreatePayload', () => {
  it('maps the form to the contract body without scopes', () => {
    expect(apiKeyCreatePayload({ name: 'chiave demo', expiresAt: '1y' })).toEqual({
      name: 'chiave demo',
      expires_at: '1y',
    });
  });

  it('keeps the default expiration in the payload', () => {
    expect(apiKeyCreatePayload({ name: 'k', expiresAt: '30d' })).toEqual({
      name: 'k',
      expires_at: '30d',
    });
  });
});
