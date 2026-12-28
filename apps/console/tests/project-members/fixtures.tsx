import {
  AxiosError,
  AxiosHeaders,
  type AxiosAdapter,
  type AxiosResponse,
  type InternalAxiosRequestConfig,
} from 'axios';
import { QueryClientProvider, type QueryClient } from '@tanstack/react-query';
import { NextIntlClientProvider } from 'next-intl';
import { render, type RenderOptions, type RenderResult } from '@testing-library/react';
import type { ReactElement, ReactNode } from 'react';
import { SaveOutcomeProvider } from '@/components/save-outcome';
import { messages } from '@/i18n/messages';
import projectMembersMessages from '../../messages/it/project-members.json';
import { apiClient } from '@/lib/api/client';
import type { CompanyMember } from '@/lib/company-members/schemas';
import type { ProjectAssignment } from '@/lib/project-members/schemas';
import { createTestQueryClient, testCompany, testProject, testUser } from '../helpers';
import type { RecordedRequest } from '../mock-api';

export const mergedMessages = { ...messages, projectMembers: projectMembersMessages };

export type ProjectMembersStub = {
  status: number;
  body?: unknown;
  delayMs?: number;
};

export type ProjectMembersMockOptions = {
  companyId?: string;
  companyMembers?: CompanyMember[];
  assignments?: ProjectAssignment[];
  companyMemberList?: ProjectMembersStub | ((page: number, perPage: number) => ProjectMembersStub);
  assignmentList?: ProjectMembersStub | ((page: number, perPage: number) => ProjectMembersStub);
  assign?: ProjectMembersStub | ((targetUserId: string) => ProjectMembersStub);
  remove?: ProjectMembersStub | ((targetUserId: string) => ProjectMembersStub);
  csrfTokens?: string[];
};

export type ProjectMembersMock = {
  requests: RecordedRequest[];
  companyMembers: CompanyMember[];
  assignments: ProjectAssignment[];
};

const rowTimestamp = '2026-10-20T09:00:00.000000Z';

export const adminSelf: CompanyMember = {
  id: 'cmb_pm_admin_self',
  company_id: testCompany.id,
  user_id: testUser.id,
  name: 'Ada Lovelace',
  email: 'ada@example.com',
  role: 'admin',
  created_at: rowTimestamp,
  updated_at: rowTimestamp,
};

export const adminOther: CompanyMember = {
  id: 'cmb_pm_admin_other',
  company_id: testCompany.id,
  user_id: 'usr_pm_admin_other',
  name: 'Giulia Ferrari',
  email: 'giulia@example.com',
  role: 'admin',
  created_at: rowTimestamp,
  updated_at: rowTimestamp,
};

export const assignedUser: CompanyMember = {
  id: 'cmb_pm_assigned_user',
  company_id: testCompany.id,
  user_id: 'usr_pm_assigned_user',
  name: 'Paolo Bianchi',
  email: 'paolo@example.com',
  role: 'user',
  created_at: rowTimestamp,
  updated_at: rowTimestamp,
};

export const homonymOne: CompanyMember = {
  id: 'cmb_pm_homonym_one',
  company_id: testCompany.id,
  user_id: 'usr_pm_homonym_one',
  name: 'Mario Rossi',
  email: 'mario.rossi1@example.com',
  role: 'user',
  created_at: rowTimestamp,
  updated_at: rowTimestamp,
};

export const homonymTwo: CompanyMember = {
  id: 'cmb_pm_homonym_two',
  company_id: testCompany.id,
  user_id: 'usr_pm_homonym_two',
  name: 'Mario Rossi',
  email: 'mario.rossi2@example.com',
  role: 'user',
  created_at: rowTimestamp,
  updated_at: rowTimestamp,
};

export const accentUser: CompanyMember = {
  id: 'cmb_pm_accent_user',
  company_id: testCompany.id,
  user_id: 'usr_pm_accent_user',
  name: 'José Álvarez',
  email: 'jose.alvarez@example.com',
  role: 'user',
  created_at: rowTimestamp,
  updated_at: rowTimestamp,
};

export function assignmentFor(
  member: CompanyMember,
  id: string,
  project = testProject,
): ProjectAssignment {
  return {
    id,
    company_id: member.company_id,
    project_id: project.id,
    user_id: member.user_id,
    name: member.name,
    email: member.email,
    created_at: rowTimestamp,
    updated_at: rowTimestamp,
  };
}

export const assignmentAssignedUser = assignmentFor(assignedUser, 'pmx_pm_assigned_user');

export const assignmentAdminSelf = assignmentFor(adminSelf, 'pmx_pm_admin_self');

export function defaultCompanyMembers(): CompanyMember[] {
  return [adminSelf, adminOther, assignedUser, homonymOne, homonymTwo, accentUser].map(
    (member) => ({
      ...member,
    }),
  );
}

export function defaultAssignments(): ProjectAssignment[] {
  return [assignmentAssignedUser, assignmentAdminSelf].map((assignment) => ({ ...assignment }));
}

export function extraCompanyMembers(count: number, companyId = testCompany.id): CompanyMember[] {
  return Array.from({ length: count }, (_unused, index) => ({
    id: `cmb_pm_extra_${index}`,
    company_id: companyId,
    user_id: `usr_pm_extra_${String(index).padStart(2, '0')}`,
    name: `Utente Extra ${String(index).padStart(2, '0')}`,
    email: `utente.extra${String(index).padStart(2, '0')}@example.com`,
    role: 'user' as const,
    created_at: rowTimestamp,
    updated_at: rowTimestamp,
  }));
}

export function assignmentsForMembers(
  members: readonly CompanyMember[],
  idPrefix = 'pmx_pm_extra',
): ProjectAssignment[] {
  return members.map((member, index) => assignmentFor(member, `${idPrefix}_${index}`));
}

export function assignmentPage(
  assignments: readonly ProjectAssignment[],
  page = 1,
  perPage = 10,
): unknown {
  const lastPage = Math.max(1, Math.ceil(assignments.length / perPage));
  const start = (page - 1) * perPage;
  return {
    data: assignments.slice(start, start + perPage),
    links: { first: null, last: null, prev: null, next: null },
    meta: {
      current_page: page,
      last_page: lastPage,
      per_page: perPage,
      total: assignments.length,
    },
  };
}

export function memberPage(members: readonly CompanyMember[], page = 1, perPage = 10): unknown {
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

function response(
  config: InternalAxiosRequestConfig,
  status: number,
  body: unknown,
): AxiosResponse {
  return { data: body, status, statusText: '', headers: {}, config };
}

async function sendStub(
  config: InternalAxiosRequestConfig,
  stub: ProjectMembersStub,
): Promise<AxiosResponse> {
  if (stub.delayMs !== undefined) {
    await new Promise((resolve) => setTimeout(resolve, stub.delayMs));
  }
  if (stub.status === 0) {
    throw new AxiosError('Network Error', 'ERR_NETWORK', config, null);
  }
  const result = response(config, stub.status, stub.body ?? null);
  if (stub.status >= 400) {
    throw new AxiosError('request failed', 'ERR_BAD_RESPONSE', config, null, result);
  }
  return result;
}

function resolveStub<Args extends unknown[]>(
  configured: ProjectMembersStub | ((...args: Args) => ProjectMembersStub) | undefined,
  fallback: ProjectMembersStub,
  args: Args,
): ProjectMembersStub {
  if (configured === undefined) {
    return fallback;
  }
  return typeof configured === 'function' ? configured(...args) : configured;
}

export function setProjectMembersMock(options: ProjectMembersMockOptions = {}): ProjectMembersMock {
  const companyId = options.companyId ?? testCompany.id;
  const companyMembers = (options.companyMembers ?? defaultCompanyMembers()).map((member) => ({
    ...member,
  }));
  const assignments = (options.assignments ?? defaultAssignments()).map((assignment) => ({
    ...assignment,
  }));
  const requests: RecordedRequest[] = [];
  const csrfTokens = (options.csrfTokens ?? ['csrf-project-members-1']).slice();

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
      return response(config, 200, {
        data: { csrf_token: csrfToken ?? 'csrf-project-members-1' },
      });
    }

    const companyMatch = /^\/companies\/([^/]+)\/members$/.exec(url);
    if (companyMatch !== null && method === 'get') {
      const requestedCompanyId = decodeURIComponent(companyMatch[1] ?? '');
      const page = Number(params.page ?? 1);
      const perPage = Number(params.per_page ?? 10);
      const scoped = companyMembers.filter((member) => member.company_id === requestedCompanyId);
      const stub = resolveStub(
        options.companyMemberList,
        {
          status: 200,
          body: memberPage(scoped, page, perPage),
        },
        [page, perPage],
      );
      return sendStub(config, stub);
    }

    const projectMatch = /^\/projects\/([^/]+)\/members(?:\/([^/]+))?$/.exec(url);
    if (projectMatch !== null) {
      const requestedProjectId = decodeURIComponent(projectMatch[1] ?? '');
      const targetUserId =
        projectMatch[2] === undefined ? undefined : decodeURIComponent(projectMatch[2]);

      if (method === 'get' && targetUserId === undefined) {
        const page = Number(params.page ?? 1);
        const perPage = Number(params.per_page ?? 10);
        const scoped = assignments.filter(
          (assignment) => assignment.project_id === requestedProjectId,
        );
        const stub = resolveStub(
          options.assignmentList,
          {
            status: 200,
            body: assignmentPage(scoped, page, perPage),
          },
          [page, perPage],
        );
        return sendStub(config, stub);
      }

      if (method === 'put' && targetUserId !== undefined) {
        const existing = assignments.find(
          (assignment) =>
            assignment.project_id === requestedProjectId && assignment.user_id === targetUserId,
        );
        const member = companyMembers.find((candidate) => candidate.user_id === targetUserId);
        const row: ProjectAssignment = existing ?? {
          id: `pmx_pm_created_${String(assignments.length)}`,
          company_id: companyId,
          project_id: requestedProjectId,
          user_id: targetUserId,
          name: member?.name ?? null,
          email: member?.email ?? null,
          created_at: rowTimestamp,
          updated_at: rowTimestamp,
        };
        const stub = resolveStub(options.assign, { status: 200, body: { data: row } }, [
          targetUserId,
        ]);
        if (stub.status === 200 && existing === undefined) {
          assignments.push(row);
        }
        return sendStub(config, stub);
      }

      if (method === 'delete' && targetUserId !== undefined) {
        const stub = resolveStub(options.remove, { status: 204 }, [targetUserId]);
        if (stub.status === 204) {
          const index = assignments.findIndex(
            (assignment) =>
              assignment.project_id === requestedProjectId && assignment.user_id === targetUserId,
          );
          if (index >= 0) {
            assignments.splice(index, 1);
          }
        }
        return sendStub(config, stub);
      }
    }

    throw new AxiosError(`unexpected request: ${method} ${url}`, 'ERR_BAD_REQUEST', config, null);
  };

  apiClient.defaults.adapter = adapter;
  return { requests, companyMembers, assignments };
}

export function renderProjectMembers(
  ui: ReactElement,
  options: RenderOptions = {},
): RenderResult & { queryClient: QueryClient } {
  const queryClient = createTestQueryClient();
  const result = render(ui, {
    ...options,
    wrapper: ({ children }: { children: ReactNode }) => (
      <NextIntlClientProvider locale="it" messages={mergedMessages} timeZone="Europe/Rome">
        <QueryClientProvider client={queryClient}>
          <SaveOutcomeProvider>{children}</SaveOutcomeProvider>
        </QueryClientProvider>
      </NextIntlClientProvider>
    ),
  });
  return { ...result, queryClient };
}

export function clickEvent() {
  return new MouseEvent('click', { bubbles: true, cancelable: true });
}
