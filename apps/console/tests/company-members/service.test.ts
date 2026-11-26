import { beforeEach, describe, expect, it } from 'vitest';
import {
  companyMembersQueryKey,
  companyMembersQueryPrefix,
  listCompanyMembers,
  removeCompanyMember,
  updateCompanyMemberRole,
} from '@/lib/company-members/service';
import type { CompanyMember } from '@/lib/company-members/schemas';
import { testCompany, testUser } from '../helpers';
import { headerValue } from '../mock-api';
import {
  fixtureMember,
  fixtureOtherMember,
  memberPage,
  setCompanyInvitationMock,
  type CompanyInvitationMock,
} from '../company-invitations/fixtures';

let mock: CompanyInvitationMock;

beforeEach(() => {
  mock = setCompanyInvitationMock();
});

function putRequests() {
  return mock.requests.filter((request) => request.method === 'put');
}

function deleteRequests() {
  return mock.requests.filter((request) => request.method === 'delete');
}

describe('company member service', () => {
  it('reads members with the membership id distinct from the user id and scoped keys', async () => {
    const page = await listCompanyMembers({ companyId: testCompany.id, page: 1 });
    const request = mock.requests.find((item) => item.url.endsWith('/members'));

    expect(request?.params).toEqual({ page: 1, per_page: 10 });
    expect(request?.headers).not.toHaveProperty('X-Envai-Project-Id');
    expect(request?.headers).not.toHaveProperty('Authorization');
    expect(page.meta).toEqual({ current_page: 1, last_page: 1, per_page: 10, total: 2 });
    expect(page.data[0]?.id).not.toBe(page.data[0]?.user_id);
    expect(page.data.map((member) => member.user_id)).toEqual([
      fixtureMember.user_id,
      fixtureOtherMember.user_id,
    ]);
    expect(companyMembersQueryKey({ companyId: testCompany.id, userId: testUser.id }, 3)).toEqual([
      'management',
      testCompany.id,
      '*',
      'company-members',
      testUser.id,
      '3',
    ]);
    expect(companyMembersQueryPrefix({ companyId: testCompany.id, userId: testUser.id })).toEqual([
      'management',
      testCompany.id,
      '*',
      'company-members',
      testUser.id,
    ]);
  });

  it('rejects blank company identifiers and invalid page arguments without a request', async () => {
    await expect(listCompanyMembers({ companyId: ' ', page: 1 })).rejects.toMatchObject({
      kind: 'notFound',
    });
    await expect(listCompanyMembers({ companyId: testCompany.id, page: 0 })).rejects.toMatchObject({
      kind: 'validation',
    });
    await expect(
      listCompanyMembers({ companyId: testCompany.id, page: 1, perPage: -1 }),
    ).rejects.toMatchObject({ kind: 'validation' });
    await expect(
      listCompanyMembers({ companyId: testCompany.id, page: 1.5 }),
    ).rejects.toMatchObject({ kind: 'validation' });
    expect(mock.requests).toHaveLength(0);
  });

  it('rejects rows belonging to another company and malformed pages', async () => {
    mock = setCompanyInvitationMock({
      memberList: {
        status: 200,
        body: memberPage([{ ...fixtureMember, company_id: 'cmp_other' }]),
      },
    });

    await expect(listCompanyMembers({ companyId: testCompany.id, page: 1 })).rejects.toMatchObject({
      kind: 'server',
    });

    mock = setCompanyInvitationMock({
      memberList: {
        status: 200,
        body: {
          data: [{ ...fixtureMember, role: 'owner' }],
          meta: { current_page: 1, last_page: 1, per_page: 10, total: 1 },
        },
      },
    });

    await expect(listCompanyMembers({ companyId: testCompany.id, page: 1 })).rejects.toMatchObject({
      kind: 'server',
    });
  });

  it('strips unexpected fields from member rows before returning them', async () => {
    const member = { ...fixtureMember, token: 'secret-member-token' } as CompanyMember;
    mock = setCompanyInvitationMock({ members: [member] });

    const page = await listCompanyMembers({ companyId: testCompany.id, page: 1 });

    expect(page.data[0]).not.toHaveProperty('token');
    expect(JSON.stringify(page)).not.toContain('secret-member-token');
  });

  it('updates a role through the user id path with a fresh CSRF token and no bearer', async () => {
    mock = setCompanyInvitationMock({ csrfTokens: ['csrf-member-1'] });

    const updated = await updateCompanyMemberRole({
      companyId: testCompany.id,
      userId: fixtureOtherMember.user_id,
      role: 'admin',
    });

    expect(updated.user_id).toBe(fixtureOtherMember.user_id);
    expect(updated.role).toBe('admin');
    expect(putRequests()).toHaveLength(1);
    expect(putRequests()[0]?.url).toBe(
      `/companies/${testCompany.id}/members/${fixtureOtherMember.user_id}`,
    );
    expect(putRequests()[0]?.data).toEqual({ role: 'admin' });
    expect(headerValue(putRequests()[0]?.headers ?? {}, 'X-CSRF-TOKEN')).toBe('csrf-member-1');
    expect(putRequests()[0]?.headers).not.toHaveProperty('Authorization');
    expect(putRequests()[0]?.url).not.toContain(fixtureOtherMember.id);
  });

  it('rejects invalid roles and blank identifiers before network access', async () => {
    await expect(
      updateCompanyMemberRole({
        companyId: testCompany.id,
        userId: fixtureOtherMember.user_id,
        role: 'owner' as 'user',
      }),
    ).rejects.toMatchObject({ kind: 'validation' });
    await expect(
      updateCompanyMemberRole({ companyId: ' ', userId: fixtureOtherMember.user_id, role: 'user' }),
    ).rejects.toMatchObject({ kind: 'notFound' });
    await expect(
      updateCompanyMemberRole({ companyId: testCompany.id, userId: ' ', role: 'user' }),
    ).rejects.toMatchObject({ kind: 'notFound' });
    expect(mock.requests).toHaveLength(0);
  });

  it('rejects role responses for another user or company', async () => {
    mock = setCompanyInvitationMock({
      updateRole: {
        status: 200,
        body: { data: { ...fixtureMember, user_id: 'usr_other' } },
      },
    });

    await expect(
      updateCompanyMemberRole({
        companyId: testCompany.id,
        userId: fixtureOtherMember.user_id,
        role: 'admin',
      }),
    ).rejects.toMatchObject({ kind: 'server' });

    mock = setCompanyInvitationMock({
      updateRole: {
        status: 200,
        body: { data: { ...fixtureMember, company_id: 'cmp_other' } },
      },
    });

    await expect(
      updateCompanyMemberRole({
        companyId: testCompany.id,
        userId: fixtureMember.user_id,
        role: 'user',
      }),
    ).rejects.toMatchObject({ kind: 'server' });
  });

  it('removes a member with DELETE on the user id path and an empty 204', async () => {
    mock = setCompanyInvitationMock({ csrfTokens: ['csrf-remove-1'] });

    await expect(
      removeCompanyMember({ companyId: testCompany.id, userId: fixtureOtherMember.user_id }),
    ).resolves.toBeUndefined();

    expect(deleteRequests()).toHaveLength(1);
    expect(deleteRequests()[0]?.url).toBe(
      `/companies/${testCompany.id}/members/${fixtureOtherMember.user_id}`,
    );
    expect(headerValue(deleteRequests()[0]?.headers ?? {}, 'X-CSRF-TOKEN')).toBe('csrf-remove-1');
    expect(deleteRequests()[0]?.headers).not.toHaveProperty('Authorization');
    expect(deleteRequests()[0]?.data).toBeUndefined();
    expect(deleteRequests()[0]?.url).not.toContain(fixtureOtherMember.id);
  });

  it('rejects blank removal identifiers without a request', async () => {
    await expect(
      removeCompanyMember({ companyId: testCompany.id, userId: ' ' }),
    ).rejects.toMatchObject({ kind: 'notFound' });
    await expect(
      removeCompanyMember({ companyId: ' ', userId: fixtureOtherMember.user_id }),
    ).rejects.toMatchObject({ kind: 'notFound' });
    expect(mock.requests).toHaveLength(0);
  });

  it.each([
    [401, 'unauthenticated'],
    [403, 'forbidden'],
    [409, 'conflict'],
    [419, 'csrf'],
    [429, 'rateLimit'],
  ] as const)('maps the mutation status %i without retrying', async (status, kind) => {
    mock = setCompanyInvitationMock({
      removeMember: {
        status,
        body: { error: { type: 'request_error', message: 'Request failed.' } },
      },
    });

    await expect(
      removeCompanyMember({ companyId: testCompany.id, userId: fixtureOtherMember.user_id }),
    ).rejects.toMatchObject({ kind });
    expect(deleteRequests()).toHaveLength(1);
  });
});
