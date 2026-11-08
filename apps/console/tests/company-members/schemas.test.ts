import { describe, expect, it } from 'vitest';
import {
  companyMemberPageSchema,
  companyMemberRoleUpdateSchema,
  companyMemberSchema,
} from '@/lib/company-members/schemas';
import { fixtureMember, fixtureOtherMember } from '../company-invitations/fixtures';

const validMember = { ...fixtureMember };

describe('company member schemas', () => {
  it('accepts a full member resource with nullable name and email', () => {
    expect(companyMemberSchema.parse(validMember)).toEqual(validMember);
    expect(
      companyMemberSchema.parse({ ...fixtureOtherMember, name: null, email: null }),
    ).toMatchObject({ name: null, email: null });
  });

  it('rejects members without a distinct user id or with unknown roles', () => {
    expect(companyMemberSchema.safeParse({ ...validMember, user_id: '' }).success).toBe(false);
    expect(companyMemberSchema.safeParse({ ...validMember, user_id: null }).success).toBe(false);
    expect(companyMemberSchema.safeParse({ ...validMember, role: 'owner' }).success).toBe(false);
    expect(companyMemberSchema.safeParse({ ...validMember, role: null }).success).toBe(false);
    expect(companyMemberSchema.safeParse({ ...validMember, id: '' }).success).toBe(false);
    expect(companyMemberSchema.safeParse({ ...validMember, company_id: 7 }).success).toBe(false);
  });

  it('rejects malformed pagination envelopes', () => {
    expect(
      companyMemberPageSchema.safeParse({
        data: [validMember],
        meta: { current_page: 0, last_page: 1, per_page: 10, total: 1 },
      }).success,
    ).toBe(false);
    expect(
      companyMemberPageSchema.safeParse({
        data: [validMember],
        meta: { current_page: 1, last_page: 0, per_page: 10, total: 1 },
      }).success,
    ).toBe(false);
    expect(
      companyMemberPageSchema.safeParse({
        data: [validMember],
        meta: { current_page: 1, last_page: 1, per_page: 0, total: 1 },
      }).success,
    ).toBe(false);
    expect(
      companyMemberPageSchema.safeParse({
        data: [validMember],
        meta: { current_page: 1, last_page: 1, per_page: 10, total: -1 },
      }).success,
    ).toBe(false);
    expect(companyMemberPageSchema.safeParse({ data: [validMember] }).success).toBe(false);
  });

  it('accepts only user or admin role updates and nothing else', () => {
    expect(companyMemberRoleUpdateSchema.parse({ role: 'user' })).toEqual({ role: 'user' });
    expect(companyMemberRoleUpdateSchema.parse({ role: 'admin' })).toEqual({ role: 'admin' });
    expect(companyMemberRoleUpdateSchema.safeParse({ role: 'owner' }).success).toBe(false);
    expect(companyMemberRoleUpdateSchema.safeParse({}).success).toBe(false);
    expect(
      companyMemberRoleUpdateSchema.safeParse({ role: 'admin', user_id: 'usr_x' }).success,
    ).toBe(false);
    expect(
      companyMemberRoleUpdateSchema.safeParse({ role: 'admin', is_super_admin: true }).success,
    ).toBe(false);
  });
});
