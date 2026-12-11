import type { Page, Route } from '@playwright/test';
import {
  demoCompany,
  demoProject,
  demoUser,
  fulfill,
  mockAuthApi,
  type EndpointStub,
  type LoggedRequest,
  type MockCompany,
  type MockProject,
  type MockUser,
} from './support';

export type ProjectSettingsMemberFixture = {
  id: string;
  company_id: string;
  user_id: string;
  name: string | null;
  email: string | null;
  role: 'user' | 'admin';
  created_at: string;
  updated_at: string;
};

export type ProjectAssignmentFixture = {
  id: string;
  company_id: string;
  project_id: string;
  user_id: string;
  name: string | null;
  email: string | null;
  created_at: string;
  updated_at: string;
};

export type ProjectSettingsFixtureOptions = {
  user?: MockUser;
  company?: MockCompany;
  projects?: MockProject[];
  project?: MockProject | EndpointStub;
  updateProject?: EndpointStub | ((body: unknown) => EndpointStub);
  deleteProject?: EndpointStub;
  spendLimit?: EndpointStub;
  companyMembers?: ProjectSettingsMemberFixture[];
  projectMembers?: ProjectAssignmentFixture[];
  assignMember?: EndpointStub | ((userId: string) => EndpointStub);
  removeMember?: EndpointStub | ((userId: string) => EndpointStub);
};

export type ProjectSettingsFixture = {
  requests: LoggedRequest[];
  companyMembers: ProjectSettingsMemberFixture[];
  projectMembers: ProjectAssignmentFixture[];
};

export const projectSettingsSelfMember: ProjectSettingsMemberFixture = {
  id: 'cmb_01j5settingsmember000000a',
  company_id: demoCompany.id,
  user_id: demoUser.id,
  name: demoUser.name,
  email: demoUser.email,
  role: 'admin',
  created_at: '2026-10-20T09:00:00.000000Z',
  updated_at: '2026-10-20T09:00:00.000000Z',
};

export const paoloMember: ProjectSettingsMemberFixture = {
  id: 'cmb_01j5settingsmember000000b',
  company_id: demoCompany.id,
  user_id: 'usr_01j5paolobianchi0000000',
  name: 'Paolo Bianchi',
  email: 'paolo@example.com',
  role: 'user',
  created_at: '2026-10-21T09:00:00.000000Z',
  updated_at: '2026-10-21T09:00:00.000000Z',
};

export const giuliaMember: ProjectSettingsMemberFixture = {
  id: 'cmb_01j5settingsmember000000c',
  company_id: demoCompany.id,
  user_id: 'usr_01j5giuliarossi00000000',
  name: 'Giulia Rossi',
  email: 'giulia@example.com',
  role: 'user',
  created_at: '2026-10-22T09:00:00.000000Z',
  updated_at: '2026-10-22T09:00:00.000000Z',
};

export function assignmentFor(member: ProjectSettingsMemberFixture): ProjectAssignmentFixture {
  return {
    id: `pas_01j5assignment${member.user_id.slice(-6)}`,
    company_id: member.company_id,
    project_id: demoProject.id,
    user_id: member.user_id,
    name: member.name,
    email: member.email,
    created_at: '2026-10-23T09:00:00.000000Z',
    updated_at: '2026-10-23T09:00:00.000000Z',
  };
}

export function projectSettingsSpendLimit(
  projectId: string = demoProject.id,
): Record<string, unknown> {
  return {
    scope: 'project',
    scope_id: projectId,
    project_id: projectId,
    api_key_id: null,
    amount: '50.000000000000',
    reset: {
      unit: 'day',
      every: 1,
      anchor_at: '2026-10-29T00:00:00+00:00',
      timezone: 'Europe/Rome',
    },
    period: {
      starts_at: '2026-10-29T00:00:00+00:00',
      ends_at: '2026-10-30T00:00:00+00:00',
      spent: '12.000000000000',
      reserved: '0.500000000000',
      remaining: '37.500000000000',
      reset_version: 1,
    },
    can_manage: true,
  };
}

export function disabledBillingStub(): EndpointStub {
  return {
    status: 402,
    body: { error: { type: 'billing_error', code: 'billing_disabled' } },
  };
}

export function completedDeleteStub(projectId: string = demoProject.id): EndpointStub {
  return {
    status: 200,
    body: {
      data: {
        resource_type: 'project',
        resource_id: projectId,
        cleanup: [
          {
            id: 'ccl_01j5settingscleanup0000a',
            kind: 'project',
            status: 'completed',
            attempts: 1,
            deadline_at: '2026-11-05T10:00:00.000000Z',
            started_at: '2026-11-05T09:55:00.000000Z',
            finished_at: '2026-11-05T10:00:00.000000Z',
            last_error_code: null,
          },
        ],
      },
    },
  };
}

export function pendingDeleteStub(projectId: string = demoProject.id): EndpointStub {
  return {
    status: 200,
    body: {
      data: {
        resource_type: 'project',
        resource_id: projectId,
        cleanup: [
          {
            id: 'ccl_01j5settingscleanup0000b',
            kind: 'workspace',
            status: 'pending',
            attempts: 0,
            deadline_at: '2026-11-05T10:05:00.000000Z',
            started_at: null,
            finished_at: null,
            last_error_code: null,
          },
        ],
      },
    },
  };
}

function pageEnvelope(items: unknown[], page: number, perPage: number): unknown {
  const lastPage = Math.max(1, Math.ceil(items.length / perPage));
  const start = (page - 1) * perPage;
  return {
    data: items.slice(start, start + perPage),
    meta: {
      current_page: page,
      last_page: lastPage,
      per_page: perPage,
      total: items.length,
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

function parseBody(route: Route): unknown {
  const raw = route.request().postData();
  if (raw === null) {
    return null;
  }
  try {
    return JSON.parse(raw);
  } catch {
    return raw;
  }
}

export async function mockProjectSettingsApi(
  page: Page,
  options: ProjectSettingsFixtureOptions = {},
): Promise<ProjectSettingsFixture> {
  const company = options.company ?? demoCompany;
  const user = options.user ?? demoUser;
  const requests: LoggedRequest[] = [];
  const companyMembers = [
    ...(options.companyMembers ?? [projectSettingsSelfMember, paoloMember, giuliaMember]),
  ].map((member) => ({ ...member }));
  const projectMembers = [...(options.projectMembers ?? [])].map((row) => ({ ...row }));
  let assignmentIndex = 0;

  await mockAuthApi(page, {
    requests,
    user,
    management: { companies: [company], projects: options.projects ?? [demoProject] },
  });

  await page.route(/\/api\/v1\/projects\/[^/]+\/spend-limit(\?.*)?$/, async (route) => {
    recordRequest(route, requests);
    const stub = options.spendLimit ?? {
      status: 200,
      body: { data: projectSettingsSpendLimit() },
    };
    await fulfill(route, stub);
  });

  await page.route(/\/api\/v1\/companies\/[^/]+\/members(?:\/[^/]+)?(\?.*)?$/, async (route) => {
    const request = route.request();
    const url = new URL(request.url());
    recordRequest(route, requests);
    if (request.method() !== 'GET') {
      await fulfillJson(route, 405, {
        error: { type: 'method_not_allowed', message: 'Method not allowed.' },
      });
      return;
    }
    const pageNumber = Number(url.searchParams.get('page') ?? 1);
    const perPage = Number(url.searchParams.get('per_page') ?? 10);
    await fulfillJson(route, 200, pageEnvelope(companyMembers, pageNumber, perPage));
  });

  await page.route(/\/api\/v1\/projects\/[^/]+\/members(?:\/[^/]+)?(\?.*)?$/, async (route) => {
    const request = route.request();
    const url = new URL(request.url());
    const segments = url.pathname.split('/').filter(Boolean);
    const targetUserId = segments[5] === undefined ? undefined : decodeURIComponent(segments[5]);
    let body: unknown = null;
    if (request.method() === 'PUT') {
      body = parseBody(route);
    }
    recordRequest(route, requests, body);

    if (request.method() === 'GET' && targetUserId === undefined) {
      const pageNumber = Number(url.searchParams.get('page') ?? 1);
      const perPage = Number(url.searchParams.get('per_page') ?? 10);
      await fulfillJson(route, 200, pageEnvelope(projectMembers, pageNumber, perPage));
      return;
    }

    if (request.method() === 'PUT' && targetUserId !== undefined) {
      const stub =
        typeof options.assignMember === 'function'
          ? options.assignMember(targetUserId)
          : options.assignMember;
      if (stub !== undefined) {
        await fulfill(route, stub);
        return;
      }
      const member = companyMembers.find((candidate) => candidate.user_id === targetUserId);
      if (member === undefined) {
        await fulfillJson(route, 404, { error: { type: 'not_found', message: 'Not found.' } });
        return;
      }
      assignmentIndex += 1;
      const created: ProjectAssignmentFixture = {
        id: `pas_01j5createdassignment00${assignmentIndex}`,
        company_id: member.company_id,
        project_id: demoProject.id,
        user_id: member.user_id,
        name: member.name,
        email: member.email,
        created_at: '2026-10-24T09:00:00.000000Z',
        updated_at: '2026-10-24T09:00:00.000000Z',
      };
      const existing = projectMembers.findIndex((row) => row.user_id === targetUserId);
      if (existing >= 0) {
        projectMembers.splice(existing, 1, created);
      } else {
        projectMembers.push(created);
      }
      await fulfillJson(route, 200, { data: created });
      return;
    }

    if (request.method() === 'DELETE' && targetUserId !== undefined) {
      const stub =
        typeof options.removeMember === 'function'
          ? options.removeMember(targetUserId)
          : options.removeMember;
      if (stub !== undefined) {
        await fulfill(route, stub);
        return;
      }
      const index = projectMembers.findIndex((row) => row.user_id === targetUserId);
      if (index >= 0) {
        projectMembers.splice(index, 1);
      }
      await route.fulfill({ status: 204 });
      return;
    }

    await fulfillJson(route, 405, {
      error: { type: 'method_not_allowed', message: 'Method not allowed.' },
    });
  });

  await page.route(/\/api\/v1\/projects\/[^/]+(\?.*)?$/, async (route) => {
    const request = route.request();
    const url = new URL(request.url());
    const projectId = decodeURIComponent(url.pathname.split('/').filter(Boolean).pop() ?? '');
    let body: unknown = null;
    if (request.method() === 'PUT') {
      body = parseBody(route);
    }
    recordRequest(route, requests, body);

    if (request.method() === 'GET') {
      const fixture = options.project ?? demoProject;
      if ('status' in fixture) {
        await fulfill(route, fixture);
        return;
      }
      await fulfillJson(route, 200, { data: fixture });
      return;
    }

    if (request.method() === 'PUT') {
      const stub =
        typeof options.updateProject === 'function'
          ? options.updateProject(body)
          : options.updateProject;
      if (stub !== undefined) {
        await fulfill(route, stub);
        return;
      }
      const input = (body ?? {}) as { name?: string; description?: string | null };
      await fulfillJson(route, 200, {
        data: {
          ...demoProject,
          id: projectId,
          name: typeof input.name === 'string' ? input.name : demoProject.name,
          description:
            input.description === undefined ? demoProject.description : input.description,
          updated_at: '2026-11-05T12:00:00.000000Z',
        },
      });
      return;
    }

    if (request.method() === 'DELETE') {
      const stub = options.deleteProject ?? completedDeleteStub(projectId);
      await fulfill(route, stub);
      return;
    }

    await fulfillJson(route, 405, {
      error: { type: 'method_not_allowed', message: 'Method not allowed.' },
    });
  });

  return { requests, companyMembers, projectMembers };
}
