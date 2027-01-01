import { beforeEach, describe, expect, it } from 'vitest';
import { ApiError } from '@/lib/api/errors';
import {
  companyInvitationsQueryKey,
  companyInvitationsQueryPrefix,
  createCompanyInvitation,
  listCompanyInvitations,
  resendCompanyInvitation,
  revokeCompanyInvitation,
} from '@/lib/company-invitations/service';
import type { CompanyInvitation } from '@/lib/company-invitations/schemas';
import { testCompany, testUser } from '../helpers';
import { headerValue } from '../mock-api';
import {
  fixtureInvitation,
  fixtureRenewedInvitationExpiresAt,
  invitationPage,
  setCompanyInvitationMock,
  type CompanyInvitationMock,
} from './fixtures';

let mock: CompanyInvitationMock;

beforeEach(() => {
  mock = setCompanyInvitationMock();
});

describe('company invitation service', () => {
  it('reads the selected page with company and user-scoped query keys only', async () => {
    const invitations = Array.from({ length: 11 }, (_, index) => ({
      ...fixtureInvitation,
      id: `cin_${index}`,
      email: `invitee${index}@example.com`,
    }));
    mock = setCompanyInvitationMock({ invitations });
    const page = await listCompanyInvitations({ companyId: testCompany.id, page: 2 });
    const request = mock.requests.find((item) => item.url.endsWith('/invitations'));

    expect(page.meta).toEqual({ current_page: 2, last_page: 2, per_page: 10, total: 11 });
    expect(page.data).toHaveLength(1);
    expect(page.data[0]?.email).toBe('invitee10@example.com');
    expect(request?.params).toEqual({ page: 2, per_page: 10 });
    expect(request?.headers).not.toHaveProperty('X-Envai-Project-Id');
    expect(request?.headers).not.toHaveProperty('Authorization');
    expect(
      companyInvitationsQueryKey({ companyId: testCompany.id, userId: testUser.id }, 2),
    ).toEqual(['management', testCompany.id, '*', 'company-invitations', testUser.id, 'all', '2']);
  });

  it('sends the numeric exclude accepted flag and keys the filtered view apart', async () => {
    mock = setCompanyInvitationMock({
      invitations: [
        fixtureInvitation,
        {
          ...fixtureInvitation,
          id: 'cin_accepted',
          email: 'accepted@example.com',
          status: 'accepted',
        },
      ],
    });

    const page = await listCompanyInvitations({
      companyId: testCompany.id,
      page: 1,
      excludeAccepted: true,
    });
    const request = mock.requests.find((item) => item.url.endsWith('/invitations'));

    expect(request?.params).toEqual({ page: 1, per_page: 10, exclude_accepted: 1 });
    expect(page.data.map((invitation) => invitation.email)).toEqual([fixtureInvitation.email]);
    expect(
      companyInvitationsQueryKey({ companyId: testCompany.id, userId: testUser.id }, 1, 'open'),
    ).toEqual(['management', testCompany.id, '*', 'company-invitations', testUser.id, 'open', '1']);
  });

  it('keeps the default listing unfiltered for callers that need every status', async () => {
    mock = setCompanyInvitationMock({
      invitations: [
        fixtureInvitation,
        {
          ...fixtureInvitation,
          id: 'cin_accepted',
          email: 'accepted@example.com',
          status: 'accepted',
        },
      ],
    });

    const page = await listCompanyInvitations({ companyId: testCompany.id, page: 1 });
    const request = mock.requests.find((item) => item.url.endsWith('/invitations'));

    expect(request?.params).not.toHaveProperty('exclude_accepted');
    expect(page.data).toHaveLength(2);
    expect(
      companyInvitationsQueryPrefix({ companyId: testCompany.id, userId: testUser.id }),
    ).toEqual(['management', testCompany.id, '*', 'company-invitations', testUser.id]);
  });

  it('strips an unexpected token field from list resources before returning them', async () => {
    const invitation = {
      ...fixtureInvitation,
      token: 'secret-invitation-token',
    } as CompanyInvitation;
    mock = setCompanyInvitationMock({ invitations: [invitation] });

    const result = await listCompanyInvitations({ companyId: testCompany.id, page: 1 });

    expect(result.data[0]).not.toHaveProperty('token');
    expect(JSON.stringify(result)).not.toContain('secret-invitation-token');
  });

  it('rejects rows belonging to another company', async () => {
    mock = setCompanyInvitationMock({
      list: {
        status: 200,
        body: invitationPage([{ ...fixtureInvitation, company_id: 'cmp_other' }]),
      },
    });

    await expect(
      listCompanyInvitations({ companyId: testCompany.id, page: 1 }),
    ).rejects.toMatchObject({ kind: 'server' });
  });

  it('rejects invalid page arguments without issuing a request', async () => {
    await expect(
      listCompanyInvitations({ companyId: testCompany.id, page: 0 }),
    ).rejects.toMatchObject({ kind: 'validation' });
    await expect(
      listCompanyInvitations({ companyId: testCompany.id, page: 1, perPage: -1 }),
    ).rejects.toMatchObject({ kind: 'validation' });
    expect(mock.requests).toHaveLength(0);
  });

  it('rejects malformed page metadata and a null invitation status', async () => {
    mock = setCompanyInvitationMock({
      list: {
        status: 200,
        body: {
          data: [{ ...fixtureInvitation, status: null }],
          meta: { current_page: null, last_page: 1, per_page: 10, total: 1 },
        },
      },
    });

    await expect(
      listCompanyInvitations({ companyId: testCompany.id, page: 1 }),
    ).rejects.toMatchObject({ kind: 'server' });
  });

  it('creates only a user or admin invitation with a fresh CSRF token', async () => {
    mock = setCompanyInvitationMock({ csrfTokens: ['csrf-first'] });

    const invitation = await createCompanyInvitation({
      companyId: testCompany.id,
      body: { email: '  new@example.com  ', role: 'admin' },
    });
    const request = mock.requests.find((item) => item.method === 'post');
    const csrf = mock.requests.find((item) => item.url === '/auth/csrf');

    expect(invitation.role).toBe('admin');
    expect(request?.url).toBe(`/companies/${testCompany.id}/invitations`);
    expect(request?.data).toEqual({ email: 'new@example.com', role: 'admin' });
    expect(headerValue(request?.headers ?? {}, 'X-CSRF-TOKEN')).toBe('csrf-first');
    expect(request?.headers).not.toHaveProperty('Authorization');
    expect(csrf).toBeDefined();
  });

  it('rejects invalid email and role payloads without making a request', async () => {
    await expect(
      createCompanyInvitation({
        companyId: testCompany.id,
        body: { email: 'not-an-email', role: 'user' },
      }),
    ).rejects.toBeInstanceOf(ApiError);
    await expect(
      createCompanyInvitation({
        companyId: testCompany.id,
        body: { email: 'new@example.com', role: 'super_admin' } as never,
      }),
    ).rejects.toMatchObject({ kind: 'validation' });

    expect(mock.requests.filter((request) => request.method === 'post')).toHaveLength(0);
  });

  it('rejects a create response for a different company and ignores returned tokens', async () => {
    mock = setCompanyInvitationMock({
      create: {
        status: 201,
        body: {
          data: { ...fixtureInvitation, company_id: 'cmp_other', token: 'must-not-be-kept' },
        },
      },
    });

    await expect(
      createCompanyInvitation({
        companyId: testCompany.id,
        body: { email: 'new@example.com', role: 'user' },
      }),
    ).rejects.toMatchObject({ kind: 'server' });
  });

  it('rejects mutation resources that are not pending invitations', async () => {
    mock = setCompanyInvitationMock({
      create: {
        status: 201,
        body: { data: { ...fixtureInvitation, status: 'accepted' } },
      },
    });

    await expect(
      createCompanyInvitation({
        companyId: testCompany.id,
        body: { email: 'new@example.com', role: 'user' },
      }),
    ).rejects.toMatchObject({ kind: 'server' });
  });

  it('resends through the explicit endpoint and returns only the renewed resource', async () => {
    const invitation = await resendCompanyInvitation({
      companyId: testCompany.id,
      invitationId: fixtureInvitation.id,
    });
    const request = mock.requests.find((item) => item.url.endsWith('/resend'));

    expect(request?.method).toBe('post');
    expect(request?.url).toBe(
      `/companies/${testCompany.id}/invitations/${fixtureInvitation.id}/resend`,
    );
    expect(headerValue(request?.headers ?? {}, 'X-CSRF-TOKEN')).toBe('csrf-invitation-1');
    expect(invitation.expires_at).toBe(fixtureRenewedInvitationExpiresAt);
    expect(Date.parse(invitation.expires_at)).toBeGreaterThan(
      Date.parse(fixtureInvitation.expires_at),
    );
    expect(invitation).not.toHaveProperty('token');
  });

  it('rejects a resend resource with a different id or company', async () => {
    mock = setCompanyInvitationMock({
      resend: {
        status: 200,
        body: {
          data: { ...fixtureInvitation, id: 'cin_other', company_id: 'cmp_other' },
        },
      },
    });

    await expect(
      resendCompanyInvitation({
        companyId: testCompany.id,
        invitationId: fixtureInvitation.id,
      }),
    ).rejects.toMatchObject({ kind: 'server' });
  });

  it('revokes with DELETE, fresh CSRF and a 204 response without a JSON body', async () => {
    mock = setCompanyInvitationMock({ csrfTokens: ['csrf-revoke'] });

    await expect(
      revokeCompanyInvitation({
        companyId: testCompany.id,
        invitationId: fixtureInvitation.id,
      }),
    ).resolves.toBeUndefined();
    const request = mock.requests.find((item) => item.method === 'delete');

    expect(request?.url).toBe(`/companies/${testCompany.id}/invitations/${fixtureInvitation.id}`);
    expect(headerValue(request?.headers ?? {}, 'X-CSRF-TOKEN')).toBe('csrf-revoke');
    expect(request?.headers).not.toHaveProperty('Authorization');
    expect(request?.data).toBeUndefined();
  });

  it.each([
    [401, 'unauthenticated'],
    [409, 'conflict'],
    [419, 'csrf'],
    [429, 'rateLimit'],
  ] as const)(
    'maps mutation status %i without retrying or changing the invitation',
    async (status, kind) => {
      mock = setCompanyInvitationMock({
        create: {
          status,
          body: { error: { type: 'request_error', message: 'Request failed.' } },
        },
      });

      await expect(
        createCompanyInvitation({
          companyId: testCompany.id,
          body: { email: 'new@example.com', role: 'user' },
        }),
      ).rejects.toMatchObject({ kind });
      expect(mock.requests.filter((request) => request.method === 'post')).toHaveLength(1);
    },
  );

  it('rejects blank company and invitation identifiers before network access', async () => {
    await expect(listCompanyInvitations({ companyId: ' ', page: 1 })).rejects.toMatchObject({
      kind: 'notFound',
    });
    await expect(
      revokeCompanyInvitation({ companyId: testCompany.id, invitationId: ' ' }),
    ).rejects.toMatchObject({ kind: 'notFound' });
    expect(mock.requests).toHaveLength(0);
  });

  it('parses the Laravel collection envelope and leaves pagination values intact', async () => {
    const invitations = Array.from({ length: 21 }, (_, index) => ({
      ...fixtureInvitation,
      id: `cin_${index}`,
      email: `invitee${index}@example.com`,
    }));
    mock = setCompanyInvitationMock({
      list: {
        status: 200,
        body: invitationPage(invitations, 3, 10),
      },
    });

    const result = await listCompanyInvitations({ companyId: testCompany.id, page: 3 });

    expect(result.meta).toEqual({ current_page: 3, last_page: 3, per_page: 10, total: 21 });
    expect(result.data).toHaveLength(1);
  });
});
