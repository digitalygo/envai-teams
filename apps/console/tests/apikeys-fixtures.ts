import {
  AxiosError,
  AxiosHeaders,
  type AxiosAdapter,
  type AxiosResponse,
  type InternalAxiosRequestConfig,
} from 'axios';
import { apiClient } from '@/lib/api/client';
import type { SpendLimit } from '@/lib/billing/schemas';
import type { ApiKeyMetadata } from '@/lib/apikeys/schemas';
import type { Company, Project } from '@/lib/tenancy/schemas';
import { createTenancyMockApi, type TenancyPages } from './tenancy-mock';
import type { RecordedRequest } from './mock-api';

export const demoApiKey: ApiKeyMetadata = {
  id: 'key_01j5demoapikey00000000a',
  project_id: 'prj_01j5abcdefghjkmnpqrstvwxyz',
  created_by_user_id: 'usr_01j5abcdefghjkmnpqrstvwxyz',
  name: 'chiave-demo',
  scopes: ['completions:write'],
  expires_at: null,
  revoked_at: null,
  created_at: '2026-10-01T09:00:00.000000Z',
};

export type ApiKeysMockOptions = {
  companies?: TenancyPages<Company>;
  projects?: TenancyPages<Project>;
  apiKeys?: ApiKeyMetadata[];
  failApiKeys?: boolean;
};

export type ApiKeysMockApi = {
  adapter: AxiosAdapter;
  requests: RecordedRequest[];
};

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

function normalizeParams(params: unknown): Record<string, unknown> {
  if (typeof params !== 'object' || params === null) {
    return {};
  }
  return params as Record<string, unknown>;
}

export function createApiKeysMockApi(options: ApiKeysMockOptions = {}): ApiKeysMockApi {
  const tenancy = createTenancyMockApi({
    companies: options.companies ?? [[]],
    projects: options.projects ?? [[]],
  });
  const requests: RecordedRequest[] = [];
  const servedKeys = [...(options.apiKeys ?? [])];

  const adapter: AxiosAdapter = async (
    config: InternalAxiosRequestConfig,
  ): Promise<AxiosResponse> => {
    const method = (config.method ?? 'get').toLowerCase();
    const url = config.url ?? '';
    const headers = AxiosHeaders.from(config.headers).toJSON() as Record<string, unknown>;
    const params = normalizeParams(config.params);
    requests.push({ method, url, headers, params, data: parseBody(config.data) });

    if (method === 'get' && url === '/api-keys') {
      if (options.failApiKeys === true) {
        throw new AxiosError('request failed', 'ERR_BAD_RESPONSE', config, null, {
          data: {},
          status: 500,
          statusText: '',
          headers: {},
          config,
        } satisfies AxiosResponse);
      }
      return {
        data: { data: servedKeys },
        status: 200,
        statusText: '',
        headers: {},
        config,
      };
    }

    return tenancy.adapter(config);
  };

  return { adapter, requests };
}

export function setApiKeysMock(options: ApiKeysMockOptions = {}): ApiKeysMockApi {
  const mock = createApiKeysMockApi(options);
  apiClient.defaults.adapter = mock.adapter;
  return mock;
}

export function fixtureKeySpendLimit(overrides: Partial<SpendLimit> = {}): SpendLimit {
  return {
    scope: 'api_key',
    scope_id: 'key_01j5viewactive0000000a',
    project_id: 'prj_01j5abcdefghjkmnpqrstvwxyz',
    api_key_id: 'key_01j5viewactive0000000a',
    amount: '25.000000000000',
    reset: null,
    period: null,
    can_manage: true,
    ...overrides,
  };
}
