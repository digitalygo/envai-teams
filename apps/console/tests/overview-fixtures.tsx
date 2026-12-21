import {
  AxiosError,
  AxiosHeaders,
  type AxiosAdapter,
  type AxiosResponse,
  type InternalAxiosRequestConfig,
} from 'axios';
import { apiClient } from '@/lib/api/client';
import type { Agent } from '@/lib/agents/schemas';
import type { ProjectLogEntry, RecentCall, UsageReportDay } from '@/lib/overview/schemas';
import { utcToday } from '@/lib/overview/service';
import type { Team } from '@/lib/teams/schemas';
import type { Workspace } from '@/lib/workspaces/schemas';
import { createTenancyMockApi, type TenancyPages } from './tenancy-mock';
import type { RecordedRequest } from './mock-api';
import type { Company, Project } from '@/lib/tenancy/schemas';
import { testProject, testUser } from './helpers';

export type OverviewFailure = {
  status: number;
  data: unknown;
};

export type OverviewPages<Item> = Item[] | OverviewFailure;

export type OverviewMockOptions = {
  companies?: TenancyPages<Company>;
  projects?: TenancyPages<Project>;
  projectsByCompany?: Record<string, TenancyPages<Project>>;
  agents?: OverviewPages<Agent>;
  teams?: OverviewPages<Team>;
  workspaces?: OverviewPages<Workspace>;
  usage?: OverviewPages<UsageReportDay>;
  recentCalls?: OverviewPages<RecentCall>;
};

export type OverviewMockApi = {
  adapter: AxiosAdapter;
  requests: RecordedRequest[];
};

export const overviewAgent: Agent = {
  id: 'agt_01j5overviewagent00000000a',
  project_id: testProject.id,
  created_by_user_id: testUser.id,
  name: 'ricerca-mercato',
  description: null,
  system_prompt: 'Coordina la ricerca.',
  model: 'openai/gpt-5',
  mode: 'primary',
  tools_enabled: [],
  external_tools_enabled: [],
  permissions: {},
  can_write_knowledge: false,
  can_write_skills: false,
  config: {},
  created_at: '2026-03-01T09:00:00.000000Z',
  updated_at: '2026-03-01T09:00:00.000000Z',
};

export const overviewAgentSecond: Agent = {
  ...overviewAgent,
  id: 'agt_01j5overviewagent00000000b',
  name: 'bozze-testo',
  mode: 'subagent',
};

export const overviewTeam: Team = {
  id: 'team_01j5overviewteam00000000a',
  project_id: testProject.id,
  created_by_user_id: testUser.id,
  name: 'team-ricerca',
  description: null,
  orchestrator_id: overviewAgent.id,
  members: [],
  created_at: '2026-03-05T09:00:00.000000Z',
  updated_at: '2026-03-06T09:00:00.000000Z',
};

export const overviewWorkspace: Workspace = {
  id: 'wsp_01j5overviewworkspace000a',
  name: 'workspace-demo',
  metadata: {},
  created_at: '2026-03-07T09:00:00.000000Z',
  updated_at: '2026-03-07T09:00:00.000000Z',
};

export function usageDay(overrides: Partial<UsageReportDay> = {}): UsageReportDay {
  return {
    date: utcToday(),
    totals: [],
    invocation_count: 0,
    unknown_invocations: 0,
    not_submitted_invocations: 0,
    completion_count: 0,
    by_api_key: [],
    media: {
      totals: [],
      priced_observations: 0,
      unknown_observations: 0,
      unknown_currency_observations: 0,
      by_api_key: [],
    },
    by_project: null,
    ...overrides,
  };
}

export function logEntry(overrides: Partial<ProjectLogEntry> = {}): ProjectLogEntry {
  return {
    id: 'evt_01j5overviewevent000000a',
    project_id: testProject.id,
    api_key_id: 'key_01j5overviewkey0000000a',
    actor_api_key_id: null,
    chat_id: 'cht_01j5overviewchat000000a',
    workspace_id: overviewWorkspace.id,
    seq: 1,
    turn_id: 'cmpl_01j5overviewturn000000a',
    type: 'turn.completed',
    ts: '2026-03-08T10:15:00Z',
    agent: { id: overviewAgent.id, role: 'primary' },
    data: { status: 'completed' },
    ...overrides,
  };
}

export function recentCall(overrides: Partial<RecentCall> = {}): RecentCall {
  return {
    id: 'ainv_01j5calls000000000000000a',
    started_at: '2026-03-08T10:15:00Z',
    model: 'mistralai/mistral-5-flash',
    provider: 'openrouter',
    input_tokens: 1200,
    output_tokens: 42,
    cost: { currency: 'USD', amount: '0.000768150000' },
    customer_cost: { currency: 'EUR', amount: '0.0007' },
    ...overrides,
  };
}

export function reportPage(items: unknown[]): unknown {
  return {
    data: items,
    links: { first: null, last: null, prev: null, next: null },
    meta: {
      current_page: 1,
      from: items.length === 0 ? null : 1,
      last_page: 1,
      per_page: 31,
      to: items.length === 0 ? null : items.length,
      total: items.length,
    },
  };
}

function isFailure<Item>(pages: OverviewPages<Item>): pages is OverviewFailure {
  return !Array.isArray(pages);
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

function responseFor<Item>(
  config: InternalAxiosRequestConfig,
  pages: OverviewPages<Item>,
  wrap: (items: unknown[]) => unknown,
): AxiosResponse {
  const response = (data: unknown, status: number): AxiosResponse => ({
    data,
    status,
    statusText: '',
    headers: {},
    config,
  });
  if (isFailure(pages)) {
    throw new AxiosError('request failed', 'ERR_BAD_RESPONSE', config, null, {
      ...response(pages.data, pages.status),
    });
  }
  return response(wrap(pages), 200);
}

function listEnvelope(items: unknown[]): unknown {
  return { data: items };
}

export function createOverviewMockApi(options: OverviewMockOptions = {}): OverviewMockApi {
  const tenancy = createTenancyMockApi({
    companies: options.companies ?? [[]],
    projects: options.projects ?? [[]],
    projectsByCompany: options.projectsByCompany,
  });
  const requests: RecordedRequest[] = [];

  const adapter: AxiosAdapter = async (
    config: InternalAxiosRequestConfig,
  ): Promise<AxiosResponse> => {
    const method = (config.method ?? 'get').toLowerCase();
    const url = config.url ?? '';
    const headers = AxiosHeaders.from(config.headers).toJSON() as Record<string, unknown>;
    const params = normalizeParams(config.params);
    requests.push({ method, url, headers, params, data: parseBody(config.data) });

    if (method !== 'get') {
      return tenancy.adapter(config);
    }
    if (url === '/agents') {
      return responseFor(config, options.agents ?? [], listEnvelope);
    }
    if (url === '/teams') {
      return responseFor(config, options.teams ?? [], listEnvelope);
    }
    if (url === '/workspaces') {
      return responseFor(config, options.workspaces ?? [], listEnvelope);
    }
    if (/^\/projects\/[^/]+\/usage$/.test(url)) {
      return responseFor(config, options.usage ?? [], reportPage);
    }
    if (/^\/projects\/[^/]+\/recent-calls$/.test(url)) {
      return responseFor(config, options.recentCalls ?? [], listEnvelope);
    }
    return tenancy.adapter(config);
  };

  return { adapter, requests };
}

export function setOverviewMock(options: OverviewMockOptions = {}): OverviewMockApi {
  const mock = createOverviewMockApi(options);
  apiClient.defaults.adapter = mock.adapter;
  return mock;
}
