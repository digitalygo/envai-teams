import { describe, expect, it } from 'vitest';
import { ApiError } from '@/lib/api/errors';
import {
  companyInvitationCreatePayload,
  companyInvitationDisplayStatus,
  companyInvitationFormIssues,
  emptyCompanyInvitationFormState,
  isCompanyInvitationActionable,
} from '@/lib/company-invitations/form-state';
import { fixtureInvitation } from './fixtures';

describe('company invitation form state', () => {
  it('starts with the least privileged role', () => {
    expect(emptyCompanyInvitationFormState).toEqual({ email: '', role: 'user' });
  });

  it('reports required and malformed email addresses', () => {
    expect(companyInvitationFormIssues({ email: '  ', role: 'user' })).toEqual(['emailRequired']);
    expect(companyInvitationFormIssues({ email: 'not-an-email', role: 'user' })).toEqual([
      'emailInvalid',
    ]);
    expect(companyInvitationFormIssues({ email: ' person@example.com ', role: 'admin' })).toEqual(
      [],
    );
  });

  it('trims valid email and preserves only the supported company role', () => {
    expect(
      companyInvitationCreatePayload({ email: ' person@example.com ', role: 'admin' }),
    ).toEqual({ email: 'person@example.com', role: 'admin' });
  });

  it('rejects an invalid email or escalated role before submission', () => {
    expect(() => companyInvitationCreatePayload({ email: 'bad', role: 'user' })).toThrow(ApiError);
    let failure: unknown;
    try {
      companyInvitationCreatePayload({ email: 'person@example.com', role: 'super_admin' } as never);
    } catch (error) {
      failure = error;
    }
    expect(failure).toBeInstanceOf(ApiError);
    expect(failure).toMatchObject({ kind: 'validation' });
  });

  it('allows actions only for pending invitations with a future server expiry', () => {
    const now = Date.parse('2026-11-01T12:00:00.000Z');
    expect(isCompanyInvitationActionable(fixtureInvitation, now)).toBe(true);
    expect(isCompanyInvitationActionable({ ...fixtureInvitation, status: 'accepted' }, now)).toBe(
      false,
    );
    expect(isCompanyInvitationActionable({ ...fixtureInvitation, status: 'expired' }, now)).toBe(
      false,
    );
    expect(isCompanyInvitationActionable({ ...fixtureInvitation, status: 'revoked' }, now)).toBe(
      false,
    );
  });

  it('treats the expiry boundary as expired and disables mutations', () => {
    const expiry = '2026-11-01T12:00:00.000Z';
    const invitation = { ...fixtureInvitation, expires_at: expiry };
    const now = Date.parse(expiry);

    expect(isCompanyInvitationActionable(invitation, now)).toBe(false);
    expect(companyInvitationDisplayStatus(invitation, now)).toBe('expired');
  });

  it('preserves server statuses that are not locally expired pending invitations', () => {
    expect(companyInvitationDisplayStatus({ ...fixtureInvitation, status: 'accepted' })).toBe(
      'accepted',
    );
    expect(companyInvitationDisplayStatus({ ...fixtureInvitation, status: 'revoked' })).toBe(
      'revoked',
    );
    expect(companyInvitationDisplayStatus({ ...fixtureInvitation, status: 'expired' })).toBe(
      'expired',
    );
  });

  it('does not enable an invitation with an invalid expiry value', () => {
    const invitation = { ...fixtureInvitation, expires_at: 'not-a-date' };

    expect(isCompanyInvitationActionable(invitation)).toBe(false);
    expect(companyInvitationDisplayStatus(invitation)).toBe('pending');
  });
});
