import {
  AxiosError,
  AxiosHeaders,
  type AxiosAdapter,
  type AxiosResponse,
  type InternalAxiosRequestConfig,
} from 'axios';
import { apiClient } from '@/lib/api/client';
import { testCompany, testUser } from '../helpers';
import type { RecordedRequest } from '../mock-api';
import {
  createTenancyMockApi,
  type TenancyCompaniesResponder,
  type TenancyPages,
} from '../tenancy-mock';
import type { Company, Project } from '@/lib/tenancy/schemas';
import type { CompanyInvitation } from '@/lib/company-invitations/schemas';
import type { CompanyMember, CompanyMemberRole } from '@/lib/company-members/schemas';

export type InvitationStub = {
  status: number;
  body?: unknown;
  delayMs?: number;
};

export type MemberStub = {
  status: number;
  body?: unknown;
  delayMs?: number;
};

export type CompanyInvitationMockOptions = {
  companies?: TenancyPages<Company> | TenancyCompaniesResponder;
  projects?: TenancyPages<Project>;
  invitations?: CompanyInvitation[];
  members?: CompanyMember[];
  companiesGate?: () => Promise<void>;
  list?: InvitationStub;
  listDelayMs?: number;
  memberList?: MemberStub;
  memberListDelayMs?: number;
  create?: InvitationStub | ((body: unknown, companyId: string) => InvitationStub);
  resend?: InvitationStub | ((invitationId: string, companyId: string) => InvitationStub);
  revoke?: InvitationStub;
  updateRole?: MemberStub | ((userId: string, role: string, companyId: string) => MemberStub);
  removeMember?: MemberStub | ((userId: string, companyId: string) => MemberStub);
  csrfTokens?: string[];
};

export type CompanyInvitationMock = {
  requests: RecordedRequest[];
  invitations: CompanyInvitation[];
  members: CompanyMember[];
};

// These fixtures model relative invitation lifetimes, not a calendar deadline.
const fixtureClock = Date.now();
const dayMs = 24 * 60 * 60 * 1000;
export const fixtureRenewedInvitationExpiresAt = new Date(fixtureClock + 60 * dayMs).toISOString();
export const fixtureExpiredInvitationExpiresAt = new Date(fixtureClock - 30 * dayMs).toISOString();

export const fixtureInvitation: CompanyInvitation = {
  id: 'cin_01j5invitation0000000000a',
  company_id: testCompany.id,
  email: 'invitee@example.com',
  role: 'user',
  status: 'pending',
  expires_at: new Date(fixtureClock + 30 * dayMs).toISOString(),
  accepted_user_id: null,
  accepted_at: null,
  invited_by_user_id: testUser.id,
  created_at: '2026-10-29T10:15:00.000000Z',
  updated_at: '2026-10-29T10:15:00.000000Z',
};

export const fixtureMember: CompanyMember = {
  id: 'cmb_01j5member00000000000000a',
  company_id: testCompany.id,
  user_id: testUser.id,
  name: testUser.name,
  email: testUser.email,
  role: 'admin',
  created_at: '2026-10-20T09:00:00.000000Z',
  updated_at: '2026-10-20T09:00:00.000000Z',
};

export const fixtureOtherMember: CompanyMember = {
  id: 'cmb_01j5member00000000000000b',
  company_id: testCompany.id,
  user_id: 'usr_01j5othermember000000000',
  name: 'Paolo Bianchi',
  email: 'paolo@example.com',
  role: 'user',
  created_at: '2026-10-21T09:00:00.000000Z',
  updated_at: '2026-10-21T09:00:00.000000Z',
};

export function invitationPage(invitations: CompanyInvitation[], page = 1, perPage = 10): unknown {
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

export function memberPage(members: CompanyMember[], page = 1, perPage = 10): unknown {
  const lastPage = Math.max(1, Math.ceil(members.length / perPage));
  const start = (page - 1) * perPage;
  return {
    data: members.slice(start, start + perPage),
    links: { first: null, last: null, prev: null, next: null },
    meta: {
      current_page: page,
      last_page: lastPage,
      per_page: perPage,
      total: members.length,
    },
  };
}

function parseBody(raw: unknown): unknown {
  if (typeof raw !== 'string') {
    return raw;
  }
  try {
    return JSON.parse(raw);
  } catch {
    return raw;
  }
}

function normalizeParams(params: unknown): Record<string, unknown> {
  return typeof params === 'object' && params !== null ? (params as Record<string, unknown>) : {};
}

function isExcludeAccepted(params: Record<string, unknown>): boolean {
  const value = params.exclude_accepted;
  return value !== undefined && value !== '' && value !== 0 && value !== '0' && value !== false;
}

function invitationEnvelope(invitation: CompanyInvitation): unknown {
  return { data: invitation };
}

function memberEnvelope(member: CompanyMember): unknown {
  return { data: member };
}

export function setCompanyInvitationMock(
  options: CompanyInvitationMockOptions = {},
): CompanyInvitationMock {
  const tenancy = createTenancyMockApi({
    companies: options.companies ?? [[testCompany]],
    projects: options.projects ?? [[]],
    companiesGate: options.companiesGate,
  });
  const invitations = (options.invitations ?? [fixtureInvitation]).map((invitation) => ({
    ...invitation,
  }));
  const members = (options.members ?? [fixtureMember, fixtureOtherMember]).map((member) => ({
    ...member,
  }));
  const requests: RecordedRequest[] = [];
  const csrfTokens = (options.csrfTokens ?? ['csrf-invitation-1']).slice();
  let createdIndex = 0;
  const adapter: AxiosAdapter = async (
    config: InternalAxiosRequestConfig,
  ): Promise<AxiosResponse> => {
    const method = (config.method ?? 'get').toLowerCase();
    const url = config.url ?? '';
    const headers = AxiosHeaders.from(config.headers).toJSON() as Record<string, unknown>;
    const params = normalizeParams(config.params);
    const data = parseBody(config.data);
    requests.push({ method, url, headers, params, data });

    if (method === 'get' && url === '/auth/csrf') {
      const csrfToken = csrfTokens.length > 1 ? csrfTokens.shift() : csrfTokens[0];
      return response(config, 200, { data: { csrf_token: csrfToken ?? 'csrf-invitation-1' } });
    }

    const memberMatch = /^\/companies\/([^/]+)\/members(?:\/([^/]+))?$/.exec(url);
    if (memberMatch !== null) {
      const companyId = decodeURIComponent(memberMatch[1] ?? '');
      const memberUserId =
        memberMatch[2] === undefined ? undefined : decodeURIComponent(memberMatch[2]);

      if (method === 'get' && memberUserId === undefined) {
        const page = Number(params.page ?? 1);
        const perPage = Number(params.per_page ?? 10);
        const companyMembers = members.filter((member) => member.company_id === companyId);
        const fallback: MemberStub = {
          status: 200,
          body: memberPage(companyMembers, page, perPage),
        };
        const listStub = options.memberList ?? fallback;
        return sendStub(config, {
          ...listStub,
          delayMs: listStub.delayMs ?? options.memberListDelayMs,
        });
      }

      if (method === 'put' && memberUserId !== undefined) {
        const role = (data as { role?: unknown } | null)?.role;
        const row = members.find(
          (member) => member.company_id === companyId && member.user_id === memberUserId,
        );
        const updated =
          row === undefined
            ? undefined
            : {
                ...row,
                role: (role === 'user' || role === 'admin' ? role : row.role) as CompanyMemberRole,
                updated_at: '2026-11-01T10:15:00.000000Z',
              };
        const configured = options.updateRole;
        const stub =
          configured === undefined
            ? { status: 200, body: memberEnvelope(updated ?? fixtureMember) }
            : typeof configured === 'function'
              ? configured(memberUserId, String(role), companyId)
              : configured;
        if (stub.status === 200 && row !== undefined && updated !== undefined) {
          Object.assign(row, updated);
        }
        return sendStub(config, stub);
      }

      if (method === 'delete' && memberUserId !== undefined) {
        const configured = options.removeMember;
        const stub =
          configured === undefined
            ? { status: 204 }
            : typeof configured === 'function'
              ? configured(memberUserId, companyId)
              : configured;
        if (stub.status === 204) {
          const index = members.findIndex(
            (member) => member.company_id === companyId && member.user_id === memberUserId,
          );
          if (index >= 0) {
            members.splice(index, 1);
          }
        }
        return sendStub(config, stub);
      }

      throw new AxiosError(`unexpected request: ${method} ${url}`, 'ERR_BAD_REQUEST', config, null);
    }

    const match = /^\/companies\/([^/]+)\/invitations(?:\/([^/]+)(?:\/(resend))?)?$/.exec(url);
    if (match === null) {
      return tenancy.adapter(config);
    }

    const companyId = decodeURIComponent(match[1] ?? '');
    const invitationId = match[2] === undefined ? undefined : decodeURIComponent(match[2]);
    const isResend = match[3] === 'resend';

    if (method === 'get' && invitationId === undefined) {
      const page = Number(params.page ?? 1);
      const perPage = Number(params.per_page ?? 10);
      const companyInvitations = invitations
        .filter((invitation) => invitation.company_id === companyId)
        .filter((invitation) => !isExcludeAccepted(params) || invitation.status !== 'accepted');
      const fallback: InvitationStub = {
        status: 200,
        body: invitationPage(companyInvitations, page, perPage),
      };
      const listStub = options.list ?? fallback;
      return sendStub(config, { ...listStub, delayMs: listStub.delayMs ?? options.listDelayMs });
    }

    if (method === 'post' && invitationId === undefined) {
      const defaultInvitation: CompanyInvitation = {
        ...fixtureInvitation,
        id: `cin_01j5created0000000000${String.fromCharCode(97 + createdIndex)}`,
        company_id: companyId,
        email:
          typeof (data as { email?: unknown } | null)?.email === 'string'
            ? (data as { email: string }).email
            : 'created@example.com',
        role: (data as { role?: CompanyInvitation['role'] } | null)?.role ?? 'user',
        created_at: '2026-10-30T10:15:00.000000Z',
        updated_at: '2026-10-30T10:15:00.000000Z',
      };
      const configured = options.create;
      const stub =
        configured === undefined
          ? { status: 201, body: invitationEnvelope(defaultInvitation) }
          : typeof configured === 'function'
            ? configured(data, companyId)
            : configured;
      if (stub.status === 201) {
        createdIndex += 1;
        invitations.unshift(defaultInvitation);
      }
      return sendStub(config, stub);
    }

    if (method === 'post' && invitationId !== undefined && isResend) {
      const row = invitations.find((invitation) => invitation.id === invitationId);
      const updated =
        row === undefined
          ? fixtureInvitation
          : {
              ...row,
              expires_at: fixtureRenewedInvitationExpiresAt,
              updated_at: '2026-10-30T10:15:00.000000Z',
            };
      const configured = options.resend;
      const stub =
        configured === undefined
          ? { status: 200, body: invitationEnvelope(updated) }
          : typeof configured === 'function'
            ? configured(invitationId, companyId)
            : configured;
      if (stub.status === 200 && row !== undefined) {
        Object.assign(row, updated);
      }
      return sendStub(config, stub);
    }

    if (method === 'delete' && invitationId !== undefined && !isResend) {
      const stub = options.revoke ?? { status: 204 };
      if (stub.status === 204) {
        const index = invitations.findIndex((invitation) => invitation.id === invitationId);
        if (index >= 0) {
          invitations.splice(index, 1);
        }
      }
      return sendStub(config, stub);
    }

    throw new AxiosError(`unexpected request: ${method} ${url}`, 'ERR_BAD_REQUEST', config, null);
  };

  apiClient.defaults.adapter = adapter;
  return { requests, invitations, members };
}

function response(
  config: InternalAxiosRequestConfig,
  status: number,
  data: unknown,
): AxiosResponse {
  return { data, status, statusText: '', headers: {}, config };
}

async function sendStub(
  config: InternalAxiosRequestConfig,
  stub: InvitationStub | MemberStub,
): Promise<AxiosResponse> {
  if (stub.delayMs !== undefined) {
    await new Promise((resolve) => setTimeout(resolve, stub.delayMs));
  }
  const result = response(config, stub.status, stub.body);
  if (stub.status >= 400) {
    throw new AxiosError('request failed', 'ERR_BAD_RESPONSE', config, null, result);
  }
  return result;
}
