import {
  AxiosError,
  AxiosHeaders,
  type AxiosAdapter,
  type AxiosResponse,
  type InternalAxiosRequestConfig,
} from 'axios';
import { apiClient } from '@/lib/api/client';
import type { SpendLimit } from '@/lib/billing/schemas';
import type { ProjectCleanup, ProjectResource } from '@/lib/project-settings/schemas';
import type { Company, Project } from '@/lib/tenancy/schemas';
import type { RecordedRequest } from '../mock-api';
import { fixtureSpendLimit } from '../billing-fixtures';
import { testCompany, testProject } from '../helpers';

export type ProjectSettingsStub = {
  status: number;
  body?: unknown;
  delayMs?: number;
  defer?: Promise<void>;
};

export type ProjectSettingsUpdateInput = {
  name: string;
  description: string | null;
};

export type ProjectDeleteOutcome = ProjectCleanup | ProjectSettingsStub;

export type ProjectSettingsMockOptions = {
  companies?: Company[];
  projects?: Project[];
  project?: ProjectResource | ProjectSettingsStub;
  updateProject?: ProjectSettingsStub | ((input: ProjectSettingsUpdateInput) => ProjectResource);
  deleteProject?: ProjectDeleteOutcome | ((attempt: number) => ProjectDeleteOutcome);
  spendLimit?: SpendLimit | ProjectSettingsStub;
};

export type ProjectSettingsMock = {
  requests: RecordedRequest[];
};

export function fixtureProjectResource(overrides: Partial<ProjectResource> = {}): ProjectResource {
  return {
    id: testProject.id,
    company_id: testCompany.id,
    name: testProject.name,
    description: testProject.description ?? null,
    created_at: testProject.created_at ?? null,
    updated_at: testProject.updated_at ?? null,
    ...overrides,
  };
}

export function fixtureProjectCleanup(overrides: Partial<ProjectCleanup> = {}): ProjectCleanup {
  return {
    resource_type: 'project',
    resource_id: testProject.id,
    cleanup: [
      {
        id: 'ccl_01j5cleanupintent00000a',
        kind: 'project',
        status: 'completed',
        attempts: 1,
        deadline_at: '2026-11-05T10:00:00.000000Z',
        started_at: '2026-11-05T09:55:00.000000Z',
        finished_at: '2026-11-05T10:00:00.000000Z',
        last_error_code: null,
      },
    ],
    ...overrides,
  };
}

export function pendingProjectCleanup(): ProjectCleanup {
  return fixtureProjectCleanup({
    cleanup: [
      {
        id: 'ccl_01j5cleanupintent00000b',
        kind: 'workspace',
        status: 'pending',
        attempts: 0,
        deadline_at: '2026-11-05T10:05:00.000000Z',
        started_at: null,
        finished_at: null,
        last_error_code: null,
      },
    ],
  });
}

function isStub(value: unknown): value is ProjectSettingsStub {
  return typeof value === 'object' && value !== null && 'status' in value;
}

function parseBody(raw: unknown): unknown {
  if (typeof raw === 'string') {
    try {
      return JSON.parse(raw);
    } catch {
      return raw;
    }
  }
  return raw;
}

function pageEnvelope(items: unknown[]): unknown {
  return {
    data: items,
    meta: { current_page: 1, last_page: 1, per_page: 100, total: items.length },
  };
}

function wrapped(data: unknown): unknown {
  return { data };
}

export function createProjectSettingsMockApi(
  options: ProjectSettingsMockOptions = {},
): ProjectSettingsMock {
  const companies = options.companies ?? [testCompany];
  const projects = [...(options.projects ?? [testProject])];
  const servedProject: ProjectResource = fixtureProjectResource(
    isStub(options.project) ? {} : (options.project ?? {}),
  );
  const requests: RecordedRequest[] = [];
  let deleteAttempt = 0;

  async function delayFor(stub: ProjectSettingsStub): Promise<void> {
    const delayMs = stub.delayMs ?? 0;
    if (delayMs > 0) {
      await new Promise((resolve) => setTimeout(resolve, delayMs));
    }
  }

  function failure(config: InternalAxiosRequestConfig, stub: ProjectSettingsStub): AxiosError {
    if (stub.status === 0) {
      return new AxiosError('network error', 'ERR_NETWORK', config, null);
    }
    return new AxiosError('request failed', 'ERR_BAD_RESPONSE', config, null, {
      data: stub.body ?? null,
      status: stub.status,
      statusText: '',
      headers: {},
      config,
    } as AxiosResponse);
  }

  async function respondStub(
    config: InternalAxiosRequestConfig,
    stub: ProjectSettingsStub,
  ): Promise<AxiosResponse> {
    await delayFor(stub);
    if (stub.defer !== undefined) {
      await stub.defer;
    }
    if (stub.status === 0 || stub.status >= 400) {
      throw failure(config, stub);
    }
    return {
      data: stub.body ?? null,
      status: stub.status,
      statusText: '',
      headers: {},
      config,
    };
  }

  const adapter: AxiosAdapter = async (config) => {
    const method = (config.method ?? 'get').toLowerCase();
    const url = config.url ?? '';
    const headers = AxiosHeaders.from(config.headers).toJSON() as Record<string, unknown>;
    const body = parseBody(config.data);
    requests.push({ method, url, headers, params: config.params ?? {}, data: body });

    if (method === 'get' && url === '/auth/csrf') {
      return {
        data: { data: { csrf_token: 'csrf-project-settings' } },
        status: 200,
        statusText: '',
        headers: {},
        config,
      };
    }

    if (method === 'get' && url === '/companies') {
      return {
        data: pageEnvelope(companies),
        status: 200,
        statusText: '',
        headers: {},
        config,
      };
    }

    const listMatch = /^\/companies\/([^/]+)\/projects$/.exec(url);
    if (method === 'get' && listMatch !== null) {
      return {
        data: pageEnvelope(projects),
        status: 200,
        statusText: '',
        headers: {},
        config,
      };
    }

    const spendLimitMatch = /^\/projects\/([^/]+)\/spend-limit$/.exec(url);
    if (method === 'get' && spendLimitMatch !== null) {
      const fixture =
        options.spendLimit ??
        fixtureSpendLimit({
          scope_id: spendLimitMatch[1] ?? '',
          project_id: spendLimitMatch[1] ?? '',
        });
      if (isStub(fixture)) {
        return respondStub(config, fixture);
      }
      return {
        data: wrapped(fixture),
        status: 200,
        statusText: '',
        headers: {},
        config,
      };
    }

    const projectMatch = /^\/projects\/([^/]+)$/.exec(url);
    if (projectMatch !== null) {
      const projectId = projectMatch[1] ?? '';
      if (method === 'get') {
        if (options.project !== undefined && isStub(options.project)) {
          return respondStub(config, options.project);
        }
        return {
          data: wrapped(servedProject),
          status: 200,
          statusText: '',
          headers: {},
          config,
        };
      }
      if (method === 'put') {
        const input = (body ?? {}) as Partial<ProjectSettingsUpdateInput>;
        const update: ProjectSettingsUpdateInput = {
          name: typeof input.name === 'string' ? input.name : servedProject.name,
          description:
            input.description === undefined
              ? (servedProject.description ?? null)
              : input.description,
        };
        const custom = options.updateProject;
        if (custom !== undefined && isStub(custom)) {
          return respondStub(config, custom);
        }
        const saved =
          custom !== undefined && !isStub(custom)
            ? custom(update)
            : fixtureProjectResource({
                id: projectId,
                name: update.name,
                description: update.description,
                updated_at: '2026-11-05T12:00:00.000000Z',
              });
        Object.assign(servedProject, saved);
        return {
          data: wrapped(saved),
          status: 200,
          statusText: '',
          headers: {},
          config,
        };
      }
      if (method === 'delete') {
        const configured = options.deleteProject;
        const custom: ProjectDeleteOutcome =
          typeof configured === 'function'
            ? configured(deleteAttempt)
            : (configured ?? fixtureProjectCleanup({ resource_id: projectId }));
        deleteAttempt += 1;
        if (isStub(custom)) {
          return respondStub(config, custom);
        }
        return {
          data: wrapped(custom),
          status: 200,
          statusText: '',
          headers: {},
          config,
        };
      }
    }

    throw new AxiosError(`unexpected request: ${method} ${url}`, 'ERR_BAD_REQUEST', config, null);
  };

  apiClient.defaults.adapter = adapter;
  return { requests };
}

export function csrfRequest(requests: RecordedRequest[]): RecordedRequest | undefined {
  return requests.find((request) => request.url === '/auth/csrf');
}

export function createDeferred<Value>(): {
  promise: Promise<Value>;
  resolve: (value: Value) => void;
} {
  let resolve!: (value: Value) => void;
  const promise = new Promise<Value>((resolvePromise) => {
    resolve = resolvePromise;
  });
  return { promise, resolve };
}

export function requestsToUrl(requests: RecordedRequest[], fragment: string): RecordedRequest[] {
  return requests.filter((request) => request.url.includes(fragment));
}

export function projectCrudRequests(
  requests: RecordedRequest[],
  projectId: string = testProject.id,
): RecordedRequest[] {
  return requests.filter(
    (request) =>
      /^\/projects\//.test(request.url) &&
      request.url === `/projects/${projectId}` &&
      !request.url.includes('spend-limit'),
  );
}

export function memberRequests(requests: RecordedRequest[]): RecordedRequest[] {
  return requests.filter((request) => request.url.includes('/members'));
}

export function walletOrKeyRequests(requests: RecordedRequest[]): RecordedRequest[] {
  return requests.filter(
    (request) => request.url.includes('/billing/wallet') || request.url.includes('/api-keys'),
  );
}
