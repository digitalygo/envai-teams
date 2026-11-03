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
import { createTenancyMockApi, type TenancyPages } from '../tenancy-mock';
import type { Company, Project } from '@/lib/tenancy/schemas';
import type { CompanyInvitation } from '@/lib/company-invitations/schemas';

export type InvitationStub = {
  status: number;
  body?: unknown;
  delayMs?: number;
};

export type CompanyInvitationMockOptions = {
  companies?: TenancyPages<Company>;
  projects?: TenancyPages<Project>;
  invitations?: CompanyInvitation[];
  list?: InvitationStub;
  listDelayMs?: number;
  create?: InvitationStub | ((body: unknown, companyId: string) => InvitationStub);
  resend?: InvitationStub | ((invitationId: string, companyId: string) => InvitationStub);
  revoke?: InvitationStub;
  csrfTokens?: string[];
};

export type CompanyInvitationMock = {
  requests: RecordedRequest[];
  invitations: CompanyInvitation[];
};

export const fixtureInvitation: CompanyInvitation = {
  id: 'cin_01j5invitation0000000000a',
  company_id: testCompany.id,
  email: 'invitee@example.com',
  role: 'user',
  status: 'pending',
  expires_at: '2027-01-01T00:00:00.000000Z',
  accepted_user_id: null,
  accepted_at: null,
  invited_by_user_id: testUser.id,
  created_at: '2026-10-29T10:15:00.000000Z',
  updated_at: '2026-10-29T10:15:00.000000Z',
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

function invitationEnvelope(invitation: CompanyInvitation): unknown {
  return { data: invitation };
}

export function setCompanyInvitationMock(
  options: CompanyInvitationMockOptions = {},
): CompanyInvitationMock {
  const tenancy = createTenancyMockApi({
    companies: options.companies ?? [[testCompany]],
    projects: options.projects ?? [[]],
  });
  const invitations = [...(options.invitations ?? [fixtureInvitation])];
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
      const companyInvitations = invitations.filter(
        (invitation) => invitation.company_id === companyId,
      );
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
              expires_at: '2027-02-01T00:00:00.000000Z',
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
  return { requests, invitations };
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
  stub: InvitationStub,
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
