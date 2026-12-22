import { describe, expect, it } from 'vitest';
import {
  apiKeyCreatePayload,
  apiKeyFormIssues,
  apiKeyLimitFormIssues,
  apiKeySpendLimitPayload,
  emptyApiKeyFormState,
  emptyApiKeyLimitFormState,
  isApiKeyFormDirty,
  isApiKeyLimitFormDirty,
  maxApiKeyNameCodepoints,
  type ApiKeyLimitFormState,
} from '@/lib/apikeys/api-keys-form-state';

describe('apiKeyFormIssues', () => {
  it('requires a non-empty name', () => {
    expect(apiKeyFormIssues(emptyApiKeyFormState)).toEqual(['nameRequired', 'expirationRequired']);
    expect(apiKeyFormIssues({ name: 'ci', expiresAt: '' })).toEqual(['expirationRequired']);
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

  it('keeps the explicitly selected 30-day expiration in the payload', () => {
    expect(apiKeyCreatePayload({ name: 'k', expiresAt: '30d' })).toEqual({
      name: 'k',
      expires_at: '30d',
    });
  });
});

function limitState(overrides: Partial<ApiKeyLimitFormState> = {}): ApiKeyLimitFormState {
  return { ...emptyApiKeyLimitFormState(), ...overrides };
}

describe('apiKeyLimitFormIssues', () => {
  it('accepts an empty limit and an explicit zero cap', () => {
    expect(apiKeyLimitFormIssues(limitState())).toEqual([]);
    expect(apiKeyLimitFormIssues(limitState({ amount: '0' }))).toEqual([]);
    expect(apiKeyLimitFormIssues(limitState({ amount: '0,003' }))).toEqual([]);
    expect(apiKeyLimitFormIssues(limitState({ amount: '1.234567890123' }))).toEqual([]);
    expect(apiKeyLimitFormIssues(limitState({ amount: '25,50' }))).toEqual([]);
  });

  it('rejects malformed, negative and over-precise amounts', () => {
    expect(apiKeyLimitFormIssues(limitState({ amount: '1.2345678901234' }))).toEqual([
      'limitAmountInvalid',
    ]);
    expect(apiKeyLimitFormIssues(limitState({ amount: '1.2.3' }))).toEqual(['limitAmountInvalid']);
    expect(apiKeyLimitFormIssues(limitState({ amount: 'venti euro' }))).toEqual([
      'limitAmountInvalid',
    ]);
    expect(apiKeyLimitFormIssues(limitState({ amount: '-5' }))).toEqual(['limitAmountNegative']);
  });

  it('ignores calendar fields in no-reset mode', () => {
    expect(
      apiKeyLimitFormIssues(
        limitState({ amount: '10', resetMode: 'none', every: '0', anchorAt: '', timezone: 'Mars' }),
      ),
    ).toEqual([]);
  });

  it('validates cadence, anchor and timezone in calendar mode', () => {
    const calendar: Partial<ApiKeyLimitFormState> = {
      resetMode: 'calendar',
      unit: 'week',
      every: '2',
      anchorAt: '2026-11-01T09:00',
      timezone: 'Europe/Rome',
    };
    expect(apiKeyLimitFormIssues(limitState({ ...calendar, amount: '25,50' }))).toEqual([]);
    expect(apiKeyLimitFormIssues(limitState({ ...calendar, every: '0' }))).toEqual([
      'limitEveryInvalid',
    ]);
    expect(apiKeyLimitFormIssues(limitState({ ...calendar, every: '1.5' }))).toEqual([
      'limitEveryInvalid',
    ]);
    expect(apiKeyLimitFormIssues(limitState({ ...calendar, anchorAt: '' }))).toEqual([
      'limitAnchorRequired',
    ]);
    expect(apiKeyLimitFormIssues(limitState({ ...calendar, timezone: 'Mars/Phobos' }))).toEqual([
      'limitTimezoneInvalid',
    ]);
    expect(
      apiKeyLimitFormIssues(
        limitState({ ...calendar, every: '0', anchorAt: '', timezone: 'Mars/Phobos' }),
      ),
    ).toEqual(['limitEveryInvalid', 'limitAnchorRequired', 'limitTimezoneInvalid']);
  });
});

describe('isApiKeyLimitFormDirty', () => {
  it('is clean when empty', () => {
    expect(isApiKeyLimitFormDirty(limitState())).toBe(false);
    expect(isApiKeyLimitFormDirty(emptyApiKeyLimitFormState())).toBe(false);
  });

  it('is dirty on every limit field change', () => {
    expect(isApiKeyLimitFormDirty(limitState({ amount: '5' }))).toBe(true);
    expect(isApiKeyLimitFormDirty(limitState({ resetMode: 'calendar' }))).toBe(true);
    expect(isApiKeyLimitFormDirty(limitState({ unit: 'month' }))).toBe(true);
    expect(isApiKeyLimitFormDirty(limitState({ every: '2' }))).toBe(true);
    expect(isApiKeyLimitFormDirty(limitState({ anchorAt: '2026-11-01T09:00' }))).toBe(true);
    expect(isApiKeyLimitFormDirty(limitState({ timezone: 'Europe/Rome' }))).toBe(true);
  });
});

describe('apiKeySpendLimitPayload', () => {
  it('omits the whole object when the amount is blank', () => {
    expect(apiKeySpendLimitPayload(limitState())).toBeUndefined();
    expect(apiKeySpendLimitPayload(limitState({ amount: '   ' }))).toBeUndefined();
  });

  it('omits the whole object even with a configured reset and a blank amount', () => {
    expect(
      apiKeySpendLimitPayload(
        limitState({
          resetMode: 'calendar',
          every: '2',
          anchorAt: '2026-11-01T09:00',
          timezone: 'Europe/Rome',
        }),
      ),
    ).toBeUndefined();
  });

  it('maps zero to an explicit zero cap distinct from no limit', () => {
    expect(apiKeySpendLimitPayload(limitState({ amount: '0' }))).toEqual({
      amount: '0.000000000000',
      reset: null,
    });
    expect(apiKeySpendLimitPayload(limitState({ amount: '0,00' }))).toEqual({
      amount: '0.000000000000',
      reset: null,
    });
  });

  it('normalizes exact decimal amounts to the money contract', () => {
    expect(apiKeySpendLimitPayload(limitState({ amount: '25,50' }))?.amount).toBe(
      '25.500000000000',
    );
    expect(apiKeySpendLimitPayload(limitState({ amount: '0,003' }))?.amount).toBe('0.003000000000');
    expect(apiKeySpendLimitPayload(limitState({ amount: '1.234567890123' }))?.amount).toBe(
      '1.234567890123',
    );
  });

  it('maps calendar mode to the contract reset schedule', () => {
    expect(
      apiKeySpendLimitPayload(
        limitState({
          amount: '25,50',
          resetMode: 'calendar',
          unit: 'week',
          every: '2',
          anchorAt: '2026-11-01T09:00',
          timezone: 'Europe/Rome',
        }),
      ),
    ).toEqual({
      amount: '25.500000000000',
      reset: {
        unit: 'week',
        every: 2,
        anchor_at: '2026-11-01T09:00:00Z',
        timezone: 'Europe/Rome',
      },
    });
  });

  it('never produces a payload for invalid limits', () => {
    expect(apiKeySpendLimitPayload(limitState({ amount: '1.2345678901234' }))).toBeUndefined();
    expect(apiKeySpendLimitPayload(limitState({ amount: '-5' }))).toBeUndefined();
    expect(
      apiKeySpendLimitPayload(
        limitState({ amount: '5', resetMode: 'calendar', every: '0', anchorAt: '' }),
      ),
    ).toBeUndefined();
  });
});

describe('apiKeyCreatePayload with an initial limit', () => {
  it('omits spend_limit without a limit state and with a blank limit', () => {
    expect(apiKeyCreatePayload({ name: 'k', expiresAt: '30d' })).toEqual({
      name: 'k',
      expires_at: '30d',
    });
    expect(apiKeyCreatePayload({ name: 'k', expiresAt: '30d' }, limitState())).toEqual({
      name: 'k',
      expires_at: '30d',
    });
  });

  it('adds an explicit zero cap beside name and expiration', () => {
    expect(
      apiKeyCreatePayload({ name: 'k', expiresAt: '1h' }, limitState({ amount: '0' })),
    ).toEqual({
      name: 'k',
      expires_at: '1h',
      spend_limit: { amount: '0.000000000000', reset: null },
    });
  });

  it('adds the calendar spend_limit for a configured limit', () => {
    expect(
      apiKeyCreatePayload(
        { name: 'k', expiresAt: 'never' },
        limitState({
          amount: '25,50',
          resetMode: 'calendar',
          unit: 'day',
          every: '1',
          anchorAt: '2026-11-01T00:00',
          timezone: 'UTC',
        }),
      ),
    ).toEqual({
      name: 'k',
      expires_at: 'never',
      spend_limit: {
        amount: '25.500000000000',
        reset: {
          unit: 'day',
          every: 1,
          anchor_at: '2026-11-01T00:00:00Z',
          timezone: 'UTC',
        },
      },
    });
  });
});
