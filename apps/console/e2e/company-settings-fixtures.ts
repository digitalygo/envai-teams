import type { Page, Route } from '@playwright/test';
import {
  demoCompany,
  demoUser,
  mockAuthApi,
  unverifiedUser,
  type LoggedRequest,
  type MockCompany,
  type MockUser,
} from './support';

export type CompanyInvitationFixture = {
  id: string;
  company_id: string;
  email: string;
  role: 'user' | 'admin';
  status: 'pending' | 'accepted' | 'expired' | 'revoked';
  expires_at: string;
  accepted_user_id: string | null;
  accepted_at: string | null;
  invited_by_user_id: string | null;
  created_at: string;
  updated_at: string;
};

export type CompanySettingsFixtureOptions = {
  user?: MockUser;
  company?: MockCompany;
  invitations?: CompanyInvitationFixture[];
};

export type CompanySettingsFixture = {
  requests: LoggedRequest[];
  invitations: CompanyInvitationFixture[];
};

export const companyInvitationFixture: CompanyInvitationFixture = {
  id: 'cin_01j5invitation0000000000a',
  company_id: demoCompany.id,
  email: 'invitee@example.com',
  role: 'user',
  status: 'pending',
  expires_at: '2027-01-01T00:00:00.000000Z',
  accepted_user_id: null,
  accepted_at: null,
  invited_by_user_id: demoUser.id,
  created_at: '2026-10-29T10:15:00.000000Z',
  updated_at: '2026-10-29T10:15:00.000000Z',
};

function pageEnvelope(
  invitations: CompanyInvitationFixture[],
  page: number,
  perPage: number,
): unknown {
  const lastPage = Math.max(1, Math.ceil(invitations.length / perPage));
  const start = (page - 1) * perPage;
  return {
    data: invitations.slice(start, start + perPage),
    links: { first: null, last: null, prev: null, next: null },
    meta: {
      current_page: page,
      last_page: lastPage,
      per_page: perPage,
      total: invitations.length,
    },
  };
}

function fulfillJson(route: Route, status: number, body: unknown) {
  return route.fulfill({ status, contentType: 'application/json', body: JSON.stringify(body) });
}

function recordRequest(route: Route, requests: LoggedRequest[], body: unknown = null): void {
  const request = route.request();
  requests.push({
    method: request.method(),
    url: request.url(),
    headers: request.headers(),
    body,
  });
}

export async function mockCompanySettingsApi(
  page: Page,
  options: CompanySettingsFixtureOptions = {},
): Promise<CompanySettingsFixture> {
  const company = options.company ?? demoCompany;
  const user = options.user ?? demoUser;
  const requests: LoggedRequest[] = [];
  const invitations = [...(options.invitations ?? [companyInvitationFixture])];
  let createdIndex = 0;

  await mockAuthApi(page, {
    requests,
    user,
    management: { companies: [company], projects: [] },
  });

  await page.route(
    /\/api\/v1\/companies\/[^/]+\/invitations(?:\/[^/?]+(?:\/resend)?)?(?:\?.*)?$/,
    async (route) => {
      const request = route.request();
      const url = new URL(request.url());
      const segments = url.pathname.split('/').filter(Boolean);
      const companyId = decodeURIComponent(segments[3] ?? '');
      const invitationId = segments[5] === undefined ? undefined : decodeURIComponent(segments[5]);
      const isResend = segments[6] === 'resend';
      let body: unknown = null;
      if (request.method() === 'POST') {
        body = request.postDataJSON();
      }
      recordRequest(route, requests, body);

      if (request.method() === 'GET' && invitationId === undefined) {
        const rows = invitations.filter((invitation) => invitation.company_id === companyId);
        const pageNumber = Number(url.searchParams.get('page') ?? 1);
        const perPage = Number(url.searchParams.get('per_page') ?? 10);
        await fulfillJson(route, 200, pageEnvelope(rows, pageNumber, perPage));
        return;
      }

      if (request.method() === 'POST' && invitationId === undefined) {
        const data = body as { email: string; role: 'user' | 'admin' };
        const created: CompanyInvitationFixture = {
          ...companyInvitationFixture,
          id: `cin_01j5created0000000000${String.fromCharCode(97 + createdIndex)}`,
          company_id: companyId,
          email: data.email,
          role: data.role,
          created_at: '2026-10-30T10:15:00.000000Z',
          updated_at: '2026-10-30T10:15:00.000000Z',
        };
        createdIndex += 1;
        invitations.unshift(created);
        await fulfillJson(route, 201, { data: created });
        return;
      }

      if (request.method() === 'POST' && invitationId !== undefined && isResend) {
        const invitation = invitations.find((candidate) => candidate.id === invitationId);
        if (invitation === undefined) {
          await fulfillJson(route, 404, { error: { type: 'not_found', message: 'Not found.' } });
          return;
        }
        invitation.expires_at = '2027-02-01T00:00:00.000000Z';
        invitation.updated_at = '2026-10-30T10:15:00.000000Z';
        await fulfillJson(route, 200, { data: invitation });
        return;
      }

      if (request.method() === 'DELETE' && invitationId !== undefined && !isResend) {
        const index = invitations.findIndex((candidate) => candidate.id === invitationId);
        if (index >= 0) {
          invitations.splice(index, 1);
        }
        await route.fulfill({ status: 204 });
        return;
      }

      await fulfillJson(route, 405, {
        error: { type: 'method_not_allowed', message: 'Method not allowed.' },
      });
    },
  );

  return { requests, invitations };
}

export const unverifiedCompanySettingsUser = unverifiedUser;
