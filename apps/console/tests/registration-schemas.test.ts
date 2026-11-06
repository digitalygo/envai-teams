import { describe, expect, it } from 'vitest';
import { parseInvitationToken } from '@/lib/auth/invitation';
import {
  invitationRegistrationSchema,
  invitationResolutionSchema,
  publicRegistrationSchema,
  registrationEmailIsValid,
  registrationPasswordsMatch,
} from '@/lib/auth/schemas';

const validPublicRegistration = {
  name: 'Ada Lovelace',
  email: 'ada@example.com',
  company_name: 'Azienda Alpha',
  password: 'secret-value',
  password_confirmation: 'secret-value',
};

describe('publicRegistrationSchema', () => {
  it('parses a valid payload and trims name and email', () => {
    const parsed = publicRegistrationSchema.parse({
      ...validPublicRegistration,
      name: '  Ada Lovelace  ',
      email: '  ada@example.com  ',
    });
    expect(parsed.name).toBe('Ada Lovelace');
    expect(parsed.email).toBe('ada@example.com');
  });

  it('enforces the server bounds of 255 characters and 8 password characters', () => {
    expect(() =>
      publicRegistrationSchema.parse({ ...validPublicRegistration, name: 'x'.repeat(256) }),
    ).toThrow();
    expect(() =>
      publicRegistrationSchema.parse({ ...validPublicRegistration, company_name: 'x'.repeat(256) }),
    ).toThrow();
    expect(() =>
      publicRegistrationSchema.parse({
        ...validPublicRegistration,
        email: 'x'.repeat(251) + '@a.io',
      }),
    ).toThrow();
    expect(() =>
      publicRegistrationSchema.parse({
        ...validPublicRegistration,
        password: 'x'.repeat(7),
        password_confirmation: 'x'.repeat(7),
      }),
    ).toThrow();
    expect(() =>
      publicRegistrationSchema.parse({
        ...validPublicRegistration,
        password: 'x'.repeat(256),
        password_confirmation: 'x'.repeat(256),
      }),
    ).toThrow();
    expect(() =>
      publicRegistrationSchema.parse({ ...validPublicRegistration, name: '   ' }),
    ).toThrow();
    expect(publicRegistrationSchema.parse(validPublicRegistration)).toEqual(
      validPublicRegistration,
    );
  });
});

describe('invitationRegistrationSchema', () => {
  it('requires the token and carries no company name', () => {
    const parsed = invitationRegistrationSchema.parse({
      token: 'invite-token-value',
      name: 'Ada Lovelace',
      email: 'ada@example.com',
      password: 'secret-value',
      password_confirmation: 'secret-value',
    });
    expect(parsed.token).toBe('invite-token-value');
    expect(parsed).not.toHaveProperty('company_name');
    expect(() =>
      invitationRegistrationSchema.parse({
        ...validPublicRegistration,
        name: 'Ada Lovelace',
        token: '',
      }),
    ).toThrow();
    expect(() =>
      invitationRegistrationSchema.parse({
        token: 'x'.repeat(256),
        name: 'Ada Lovelace',
        email: 'ada@example.com',
        password: 'secret-value',
        password_confirmation: 'secret-value',
      }),
    ).toThrow();
  });
});

describe('invitationResolutionSchema', () => {
  it('parses the strict resolution envelope for both account states', () => {
    expect(
      invitationResolutionSchema.parse({
        data: { email: 'ada@example.com', account_exists: false },
      }),
    ).toEqual({ data: { email: 'ada@example.com', account_exists: false } });
    expect(
      invitationResolutionSchema.parse({
        data: { email: 'ada@example.com', account_exists: true },
      }).data.account_exists,
    ).toBe(true);
  });

  it('rejects an invalid email address and non-boolean account flags', () => {
    expect(() =>
      invitationResolutionSchema.parse({
        data: { email: 'not-an-email', account_exists: false },
      }),
    ).toThrow();
    expect(() =>
      invitationResolutionSchema.parse({
        data: { email: 'ada@example.com', account_exists: 'yes' },
      }),
    ).toThrow();
    expect(() =>
      invitationResolutionSchema.parse({
        data: { email: 'ada@example.com', account_exists: 1 },
      }),
    ).toThrow();
  });

  it('rejects missing envelopes and unknown envelope fields', () => {
    expect(() => invitationResolutionSchema.parse({})).toThrow();
    expect(() => invitationResolutionSchema.parse({ data: {} })).toThrow();
    expect(() =>
      invitationResolutionSchema.parse({
        data: { email: 'ada@example.com', account_exists: false },
        token: 'invite-token-value',
      }),
    ).toThrow();
    expect(() =>
      invitationResolutionSchema.parse({
        data: { email: 'ada@example.com', account_exists: false, user_id: 'usr_1' },
      }),
    ).toThrow();
  });
});

describe('registration helpers', () => {
  it('validates the email format and the confirmation match', () => {
    expect(registrationEmailIsValid('ada@example.com')).toBe(true);
    expect(registrationEmailIsValid('not-an-email')).toBe(false);
    expect(registrationPasswordsMatch('secret-value', 'secret-value')).toBe(true);
    expect(registrationPasswordsMatch('secret-value', 'other-value')).toBe(false);
  });
});

describe('parseInvitationToken', () => {
  it('reads the token from the fragment and nothing else', () => {
    expect(parseInvitationToken('#token=invite-token-value')).toBe('invite-token-value');
    expect(parseInvitationToken('#token=invite-token-value&next=account')).toBe(
      'invite-token-value',
    );
    expect(parseInvitationToken('token=invite-token-value')).toBe('invite-token-value');
    expect(parseInvitationToken('#token=part%20one')).toBe('part one');
  });

  it('treats missing or invalid fragments as absent', () => {
    expect(parseInvitationToken('')).toBeNull();
    expect(parseInvitationToken('#')).toBeNull();
    expect(parseInvitationToken('#token=')).toBeNull();
    expect(parseInvitationToken('#token')).toBeNull();
    expect(parseInvitationToken('#other=value')).toBeNull();
    expect(parseInvitationToken('#token=' + 'x'.repeat(256))).toBeNull();
  });
});
