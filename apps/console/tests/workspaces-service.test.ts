import { AxiosHeaders, type AxiosAdapter, type InternalAxiosRequestConfig } from 'axios';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { apiClient } from '@/lib/api/client';
import {
  createWorkspace,
  getWorkspace,
  listWorkspaces,
  updateWorkspace,
} from '@/lib/workspaces/service';
import { workspaceDescription, workspaceSchema } from '@/lib/workspaces/schemas';

const projectId = 'prj_01j5abcdefghjkmnpqrstvwxyz';
const workspaceId = 'wsp_01j5abcdefghjkmnpqrstvwxyz';
const responseWorkspace = {
  id: workspaceId,
  name: 'Ricerca',
  metadata: { description: 'Note condivise', retained: true },
  project_id: projectId,
  created_by_user_id: 'usr_01j5abcdefghjkmnpqrstvwxyz',
  created_at: '2026-10-22T10:00:00Z',
  updated_at: '2026-10-22T10:00:00Z',
};

type CapturedRequest = {
  method: string;
  url: string;
  headers: AxiosHeaders;
  body: unknown;
};

let requests: CapturedRequest[];
let previousAdapter = apiClient.defaults.adapter;

function bodyFor(config: InternalAxiosRequestConfig): unknown {
  if (typeof config.data !== 'string') {
    return config.data;
  }
  return JSON.parse(config.data) as unknown;
}

function configureAdapter() {
  const adapter: AxiosAdapter = async (config) => {
    requests.push({
      method: config.method?.toUpperCase() ?? 'GET',
      url: config.url ?? '',
      headers: AxiosHeaders.from(config.headers),
      body: bodyFor(config),
    });
    const isCsrfRequest = config.url === '/auth/csrf';
    const data = isCsrfRequest
      ? { data: { csrf_token: 'fresh-token' } }
      : config.method === 'get' && config.url === '/workspaces'
        ? { data: [responseWorkspace] }
        : { data: responseWorkspace };
    return {
      data,
      status: config.method === 'post' ? 201 : 200,
      statusText: 'OK',
      headers: new AxiosHeaders(),
      config,
    };
  };
  apiClient.defaults.adapter = adapter;
}

beforeEach(() => {
  requests = [];
  previousAdapter = apiClient.defaults.adapter;
  configureAdapter();
});

afterEach(() => {
  apiClient.defaults.adapter = previousAdapter;
});

describe('workspace service', () => {
  it('accepts the empty array metadata returned by new workspaces', () => {
    const workspace = workspaceSchema.parse({ ...responseWorkspace, metadata: [] });

    expect(workspace.metadata).toEqual([]);
    expect(workspaceDescription(workspace)).toBe('');
    expect(workspaceDescription({ ...workspace, metadata: { description: 'Note' } })).toBe('Note');
  });

  it('lists workspaces with the explicit project scope header', async () => {
    const workspaces = await listWorkspaces({ projectId });
    const request = requests.find((item) => item.url === '/workspaces');

    expect(workspaces).toHaveLength(1);
    expect(workspaces[0]?.name).toBe('Ricerca');
    expect(request?.headers.get('X-Envai-Project-Id')).toBe(projectId);
  });

  it('reads one scoped workspace and strips owner fields from the UI model', async () => {
    const workspace = await getWorkspace({ projectId, workspaceId });
    const request = requests.find((item) => item.url === `/workspaces/${workspaceId}`);

    expect(workspace.metadata).toEqual({ description: 'Note condivise', retained: true });
    expect(request?.headers.get('X-Envai-Project-Id')).toBe(projectId);
    expect(workspace).not.toHaveProperty('project_id');
    expect(workspace).not.toHaveProperty('created_by_user_id');
  });

  it('creates a workspace with fresh CSRF and no writable ownership fields', async () => {
    await createWorkspace({
      projectId,
      name: 'Nuovo workspace',
      metadata: { description: 'Descrizione' },
    });
    const request = requests.find((item) => item.method === 'POST');

    expect(request?.url).toBe('/workspaces');
    expect(request?.headers.get('X-Envai-Project-Id')).toBe(projectId);
    expect(request?.headers.get('X-CSRF-TOKEN')).toBe('fresh-token');
    expect(request?.body).toEqual({
      name: 'Nuovo workspace',
      metadata: { description: 'Descrizione' },
    });
  });

  it('omits metadata when no optional workspace description is provided', async () => {
    await createWorkspace({ projectId, name: 'Workspace senza descrizione' });
    await updateWorkspace({ projectId, workspaceId, name: 'Workspace senza descrizione' });
    const bodies = requests
      .filter((item) => item.method === 'POST' || item.method === 'PUT')
      .map((item) => item.body);

    expect(bodies).toEqual([
      { name: 'Workspace senza descrizione' },
      { name: 'Workspace senza descrizione' },
    ]);
  });

  it('updates a workspace using its captured project and resource identifiers', async () => {
    await updateWorkspace({
      projectId,
      workspaceId,
      name: 'Workspace aggiornato',
      metadata: { retained: true },
    });
    const request = requests.find((item) => item.method === 'PUT');

    expect(request?.url).toBe(`/workspaces/${workspaceId}`);
    expect(request?.headers.get('X-Envai-Project-Id')).toBe(projectId);
    expect(request?.headers.get('X-CSRF-TOKEN')).toBe('fresh-token');
    expect(request?.body).toEqual({ name: 'Workspace aggiornato', metadata: { retained: true } });
    expect(request?.body).not.toHaveProperty('project_id');
    expect(request?.body).not.toHaveProperty('created_by_user_id');
  });
});
