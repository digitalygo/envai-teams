import { describe, expect, it } from 'vitest';
import {
  apiKeyCreatedSchema,
  apiKeyCreateBodySchema,
  apiKeyExpirationSchema,
  apiKeyMetadataSchema,
} from '@/lib/apikeys/schemas';
import { apiKeyStatus } from '@/lib/apikeys/status';
import type { ApiKeyMetadata } from '@/lib/apikeys/schemas';

const baseMetadata: ApiKeyMetadata = {
  id: 'key_01j5synthetic0000000000aa',
  project_id: 'prj_01j5abcdefghjkmnpqrstvwxyz',
  created_by_user_id: 'usr_01j5abcdefghjkmnpqrstvwxyz',
  name: 'ci-deploy',
  scopes: ['completions:write'],
  expires_at: '2026-11-22T09:00:00.000000Z',
  revoked_at: null,
  created_at: '2026-10-23T09:00:00.000000Z',
};

describe('apiKeyMetadataSchema', () => {
  it('parses complete metadata', () => {
    const parsed = apiKeyMetadataSchema.parse(baseMetadata);
    expect(parsed).toEqual(baseMetadata);
  });

  it('keeps nullable provenance, expiry and revocation', () => {
    const parsed = apiKeyMetadataSchema.parse({
      ...baseMetadata,
      created_by_user_id: null,
      expires_at: null,
      revoked_at: '2026-10-23T10:00:00.000000Z',
    });
    expect(parsed.created_by_user_id).toBeNull();
    expect(parsed.expires_at).toBeNull();
    expect(parsed.revoked_at).toBe('2026-10-23T10:00:00.000000Z');
  });

  it('strips unknown fields including any leaked token field', () => {
    const parsed = apiKeyMetadataSchema.parse({
      ...baseMetadata,
      token: 'envai_sk_synthetic-should-never-survive',
      token_hash: 'synthetic-hash',
      kid: 'sig_synthetic',
    });
    expect(parsed).not.toHaveProperty('token');
    expect(parsed).not.toHaveProperty('token_hash');
    expect(parsed).not.toHaveProperty('kid');
    expect(Object.keys(parsed).sort()).toEqual(
      [
        'created_at',
        'created_by_user_id',
        'expires_at',
        'id',
        'name',
        'project_id',
        'revoked_at',
        'scopes',
      ].sort(),
    );
  });

  it('rejects a scope outside the fixed completions:write contract', () => {
    expect(
      apiKeyMetadataSchema.safeParse({
        ...baseMetadata,
        scopes: ['files:read'],
      }).success,
    ).toBe(false);
  });

  it('rejects metadata without a scope', () => {
    expect(apiKeyMetadataSchema.safeParse({ ...baseMetadata, scopes: [] }).success).toBe(false);
  });

  it('rejects missing required fields', () => {
    expect(apiKeyMetadataSchema.safeParse({ id: baseMetadata.id }).success).toBe(false);
  });
});

describe('apiKeyCreatedSchema', () => {
  it('parses metadata plus the one-time token', () => {
    const parsed = apiKeyCreatedSchema.parse({
      ...baseMetadata,
      token: 'envai_sk_synthetic-unit-test-token',
    });
    expect(parsed.token).toBe('envai_sk_synthetic-unit-test-token');
    expect(parsed.name).toBe('ci-deploy');
  });

  it('rejects a creation response without the token', () => {
    expect(apiKeyCreatedSchema.safeParse(baseMetadata).success).toBe(false);
  });
});

describe('apiKeyCreateBodySchema', () => {
  it('accepts the fixed payload shape with every allowed expiration', () => {
    for (const expires_at of ['1h', '1d', '7d', '30d', '90d', '180d', '1y', 'never'] as const) {
      expect(apiKeyCreateBodySchema.parse({ name: 'ci-deploy', expires_at })).toEqual({
        name: 'ci-deploy',
        expires_at,
      });
    }
  });

  it('accepts the short one-hour preset for managed credentials', () => {
    expect(apiKeyCreateBodySchema.parse({ name: 'chat-di-prova', expires_at: '1h' })).toEqual({
      name: 'chat-di-prova',
      expires_at: '1h',
    });
  });

  it('rejects unknown expirations and empty names', () => {
    for (const expires_at of ['5d', '2h', '3600s', '']) {
      expect(apiKeyCreateBodySchema.safeParse({ name: 'ci-deploy', expires_at }).success).toBe(
        false,
      );
    }
    expect(apiKeyCreateBodySchema.safeParse({ name: '', expires_at: '30d' }).success).toBe(false);
  });

  it('exposes exactly the eight contract expirations in order', () => {
    expect(apiKeyExpirationSchema.options).toEqual([
      '1h',
      '1d',
      '7d',
      '30d',
      '90d',
      '180d',
      '1y',
      'never',
    ]);
  });
});

describe('apiKeySpendLimitSchema', () => {
  it('accepts an omitted spend_limit and a present one with null amount and reset', () => {
    expect(apiKeyCreateBodySchema.parse({ name: 'k', expires_at: '30d' })).toEqual({
      name: 'k',
      expires_at: '30d',
    });
    expect(
      apiKeyCreateBodySchema.parse({
        name: 'k',
        expires_at: '30d',
        spend_limit: { amount: null, reset: null },
      }),
    ).toEqual({
      name: 'k',
      expires_at: '30d',
      spend_limit: { amount: null, reset: null },
    });
  });

  it('accepts the contract zero example and a full reset schedule', () => {
    expect(
      apiKeyCreateBodySchema.parse({
        name: 'k',
        expires_at: '1h',
        spend_limit: { amount: '0', reset: null },
      }).spend_limit,
    ).toEqual({ amount: '0', reset: null });
    const spend_limit = {
      amount: '0.000000000000',
      reset: {
        unit: 'week',
        every: 2,
        anchor_at: '2026-11-01T09:00:00Z',
        timezone: 'Europe/Rome',
      },
    };
    expect(
      apiKeyCreateBodySchema.parse({ name: 'k', expires_at: '1h', spend_limit }).spend_limit,
    ).toEqual(spend_limit);
  });

  it('rejects a null spend_limit, missing keys and unknown keys inside the object', () => {
    expect(
      apiKeyCreateBodySchema.safeParse({ name: 'k', expires_at: '30d', spend_limit: null }).success,
    ).toBe(false);
    expect(
      apiKeyCreateBodySchema.safeParse({
        name: 'k',
        expires_at: '30d',
        spend_limit: { amount: '1.000000000000' },
      }).success,
    ).toBe(false);
    expect(
      apiKeyCreateBodySchema.safeParse({
        name: 'k',
        expires_at: '30d',
        spend_limit: { reset: null },
      }).success,
    ).toBe(false);
    expect(
      apiKeyCreateBodySchema.safeParse({
        name: 'k',
        expires_at: '30d',
        spend_limit: { amount: '1.000000000000', reset: null, currency: 'EUR' },
      }).success,
    ).toBe(false);
  });

  it('rejects empty amounts and malformed reset schedules', () => {
    const body = { name: 'k', expires_at: '30d' } as const;
    expect(
      apiKeyCreateBodySchema.safeParse({ ...body, spend_limit: { amount: '', reset: null } })
        .success,
    ).toBe(false);
    for (const reset of [
      { unit: 'year', every: 1, anchor_at: '2026-11-01T09:00:00Z', timezone: 'UTC' },
      { unit: 'day', every: 0, anchor_at: '2026-11-01T09:00:00Z', timezone: 'UTC' },
      { unit: 'day', every: 1.5, anchor_at: '2026-11-01T09:00:00Z', timezone: 'UTC' },
      { unit: 'day', every: 2, anchor_at: '', timezone: 'UTC' },
      { unit: 'day', every: 2, anchor_at: '2026-11-01T09:00:00Z', timezone: '' },
    ]) {
      expect(
        apiKeyCreateBodySchema.safeParse({
          ...body,
          spend_limit: { amount: '1.000000000000', reset },
        }).success,
      ).toBe(false);
    }
  });
});

describe('apiKeyStatus', () => {
  const now = new Date('2026-10-23T12:00:00.000000Z');

  it('reports active keys', () => {
    expect(apiKeyStatus(baseMetadata, now)).toBe('active');
  });

  it('reports revoked keys before expiry', () => {
    expect(apiKeyStatus({ ...baseMetadata, revoked_at: '2026-10-20T08:00:00.000000Z' }, now)).toBe(
      'revoked',
    );
  });

  it('reports expired keys', () => {
    expect(apiKeyStatus({ ...baseMetadata, expires_at: '2026-10-23T11:59:59.000000Z' }, now)).toBe(
      'expired',
    );
  });

  it('reports keys without expiry as active until revoked', () => {
    expect(apiKeyStatus({ ...baseMetadata, expires_at: null }, now)).toBe('active');
  });
});
