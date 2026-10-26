import {
  AxiosError,
  AxiosHeaders,
  type AxiosAdapter,
  type AxiosResponse,
  type InternalAxiosRequestConfig,
} from 'axios';

export type MockMethod = 'get' | 'post' | 'put' | 'patch' | 'delete';

export type MockRoute = {
  method: MockMethod;
  url: string;
  status: number;
  data?: unknown;
  delayMs?: number;
  params?: Record<string, string | number>;
};

export type RecordedRequest = {
  method: string;
  url: string;
  headers: Record<string, unknown>;
  params: Record<string, unknown>;
  data: unknown;
};

export function headerValue(headers: Record<string, unknown>, name: string): unknown {
  const target = name.toLowerCase();
  for (const [key, value] of Object.entries(headers)) {
    if (key.toLowerCase() === target) {
      return value;
    }
  }
  return undefined;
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

function matchesParams(route: MockRoute, params: Record<string, unknown>): boolean {
  if (route.params === undefined) {
    return true;
  }
  return Object.entries(route.params).every(
    ([key, value]) => String(params[key] ?? '') === String(value),
  );
}

export function createMockApi(routes: MockRoute[]) {
  const queue = routes.slice();
  const requests: RecordedRequest[] = [];

  const adapter: AxiosAdapter = async (
    config: InternalAxiosRequestConfig,
  ): Promise<AxiosResponse> => {
    const method = (config.method ?? 'get').toLowerCase();
    const url = config.url ?? '';
    const headers = AxiosHeaders.from(config.headers).toJSON() as Record<string, unknown>;
    const params = normalizeParams(config.params);
    requests.push({ method, url, headers, params, data: parseBody(config.data) });

    const index = queue.findIndex(
      (candidate) =>
        candidate.method === method && candidate.url === url && matchesParams(candidate, params),
    );
    if (index === -1) {
      throw new AxiosError(`unexpected request: ${method} ${url}`, 'ERR_BAD_REQUEST', config, null);
    }
    const route = queue.splice(index, 1)[0] as MockRoute;

    if (route.delayMs !== undefined) {
      await new Promise((resolve) => setTimeout(resolve, route.delayMs));
    }

    const response: AxiosResponse = {
      data: route.data ?? null,
      status: route.status,
      statusText: '',
      headers: {},
      config,
    };
    if (route.status >= 400) {
      throw new AxiosError('request failed', 'ERR_BAD_RESPONSE', config, null, response);
    }
    return response;
  };

  return { adapter, requests };
}
