import {
  AxiosError,
  AxiosHeaders,
  type AxiosAdapter,
  type AxiosResponse,
  type InternalAxiosRequestConfig,
} from 'axios';
import type { RecordedRequest } from './mock-api';
import type { Company, Project } from '@/lib/tenancy/schemas';

export type TenancyFailure = {
  status: number;
  data: unknown;
};

export type TenancyPages<Item> = Item[][] | TenancyFailure;

export type TenancyCompaniesResponder = () => Company[];

export type TenancyMockOptions = {
  companies?: TenancyPages<Company> | TenancyCompaniesResponder;
  projects?: TenancyPages<Project>;
  projectsByCompany?: Record<string, TenancyPages<Project>>;
  companiesDelayMs?: number;
  projectsDelayMs?: number;
  companiesGate?: () => Promise<void>;
};

export type TenancyMockApi = {
  adapter: AxiosAdapter;
  requests: RecordedRequest[];
};

function isFailure<Item>(pages: TenancyPages<Item>): pages is TenancyFailure {
  return !Array.isArray(pages);
}

function pageResponse<Item>(pages: Item[][], pageIndex: number): unknown {
  const lastPage = pages.length;
  const items = pages[Math.min(pageIndex, lastPage - 1)] ?? [];
  return {
    data: items,
    meta: {
      current_page: pageIndex + 1,
      last_page: lastPage,
      per_page: 100,
      total: pages.reduce((total, page) => total + page.length, 0),
    },
  };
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

function normalizeParams(params: unknown): Record<string, unknown> {
  if (typeof params !== 'object' || params === null) {
    return {};
  }
  return params as Record<string, unknown>;
}

export function createTenancyMockApi(options: TenancyMockOptions = {}): TenancyMockApi {
  const companiesOption = options.companies ?? [[]];
  const companiesResponder = typeof companiesOption === 'function' ? companiesOption : null;
  const companyPages: TenancyPages<Company> =
    typeof companiesOption === 'function' ? [[]] : companiesOption;
  const projectPages = options.projects ?? [[]];
  const companyCursor = { index: 0 };
  const projectCursors = new Map<string, number>();
  const requests: RecordedRequest[] = [];

  const adapter: AxiosAdapter = async (
    config: InternalAxiosRequestConfig,
  ): Promise<AxiosResponse> => {
    const method = (config.method ?? 'get').toLowerCase();
    const url = config.url ?? '';
    const headers = AxiosHeaders.from(config.headers).toJSON() as Record<string, unknown>;
    const params = normalizeParams(config.params);
    requests.push({ method, url, headers, params, data: parseBody(config.data) });

    const projectsMatch = /^\/companies\/([^/]+)\/projects$/.exec(url);
    const failureResponse = (failure: TenancyFailure): AxiosResponse => ({
      data: failure.data,
      status: failure.status,
      statusText: '',
      headers: {},
      config,
    });

    if (method === 'get' && url === '/companies') {
      if (options.companiesDelayMs !== undefined) {
        await new Promise((resolve) => setTimeout(resolve, options.companiesDelayMs));
      }
      const fetchIndex = companyCursor.index;
      companyCursor.index += 1;
      if (options.companiesGate !== undefined) {
        await options.companiesGate();
      }
      if (companiesResponder !== null) {
        const items = companiesResponder();
        return {
          data: {
            data: items,
            meta: {
              current_page: 1,
              last_page: 1,
              per_page: 100,
              total: items.length,
            },
          },
          status: 200,
          statusText: '',
          headers: {},
          config,
        };
      }
      if (isFailure(companyPages)) {
        throw new AxiosError(
          'request failed',
          'ERR_BAD_RESPONSE',
          config,
          null,
          failureResponse(companyPages),
        );
      }
      return {
        data: pageResponse(companyPages, fetchIndex),
        status: 200,
        statusText: '',
        headers: {},
        config,
      };
    }

    if (method === 'get' && projectsMatch !== null) {
      const companyId = projectsMatch[1] ?? '';
      const pages = options.projectsByCompany?.[companyId] ?? projectPages;
      if (options.projectsDelayMs !== undefined) {
        await new Promise((resolve) => setTimeout(resolve, options.projectsDelayMs));
      }
      if (isFailure(pages)) {
        throw new AxiosError(
          'request failed',
          'ERR_BAD_RESPONSE',
          config,
          null,
          failureResponse(pages),
        );
      }
      const index = projectCursors.get(companyId) ?? 0;
      projectCursors.set(companyId, index + 1);
      return {
        data: pageResponse(pages, index),
        status: 200,
        statusText: '',
        headers: {},
        config,
      };
    }

    throw new AxiosError(`unexpected request: ${method} ${url}`, 'ERR_BAD_REQUEST', config, null);
  };

  return { adapter, requests };
}
