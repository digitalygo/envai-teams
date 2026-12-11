import {
  AxiosError,
  AxiosHeaders,
  type AxiosAdapter,
  type InternalAxiosRequestConfig,
} from 'axios';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { apiClient } from '@/lib/api/client';
import {
  createWorkspaceFile,
  deleteWorkspaceFile,
  downloadWorkspaceFile,
  readWorkspaceFile,
  updateWorkspaceFile,
} from '@/lib/filesystem/service';

const projectId = 'prj_01j5abcdefghjkmnpqrstvwxyz';
const workspaceId = 'wsp_01j5abcdefghjkmnpqrstvwxyz';
const rootFile = {
  path: '',
  name: '',
  type: 'directory',
  size: 0,
  modified_at: null,
  mime_type: null,
  entries: [
    {
      path: 'skills',
      name: 'skills',
      type: 'directory',
      size: 0,
      modified_at: null,
      mime_type: null,
    },
    {
      path: 'page.html',
      name: 'page.html',
      type: 'file',
      size: 26,
      modified_at: null,
      mime_type: 'text/html',
    },
  ],
};
const textFile = {
  path: 'page.html',
  name: 'page.html',
  type: 'file',
  size: 26,
  modified_at: null,
  mime_type: 'text/html',
  content: '<script>alert(1)</script>',
};

type CapturedRequest = {
  method: string;
  url: string;
  params: unknown;
  headers: AxiosHeaders;
  body: unknown;
  responseType: string | undefined;
};

let requests: CapturedRequest[];
let previousAdapter = apiClient.defaults.adapter;

function bodyFor(config: InternalAxiosRequestConfig): unknown {
  if (typeof config.data !== 'string') {
    return config.data;
  }
  return JSON.parse(config.data) as unknown;
}

function capture(config: InternalAxiosRequestConfig) {
  requests.push({
    method: config.method?.toUpperCase() ?? 'GET',
    url: config.url ?? '',
    params: config.params,
    headers: AxiosHeaders.from(config.headers),
    body: bodyFor(config),
    responseType: config.responseType,
  });
}

function configureAdapter() {
  const adapter: AxiosAdapter = async (config) => {
    capture(config);
    if (config.url === '/auth/csrf') {
      return {
        data: { data: { csrf_token: 'fresh-token' } },
        status: 200,
        statusText: 'OK',
        headers: new AxiosHeaders(),
        config,
      };
    }
    if (config.url?.endsWith('/files/download')) {
      return {
        data: new Blob(['binary bytes'], { type: 'application/octet-stream' }),
        status: 200,
        statusText: 'OK',
        headers: new AxiosHeaders({ 'content-type': 'application/octet-stream' }),
        config,
      };
    }
    if (config.method === 'delete') {
      return {
        data: '',
        status: 204,
        statusText: 'No Content',
        headers: new AxiosHeaders(),
        config,
      };
    }
    const payload =
      config.method === 'get' && config.params?.path === '/'
        ? rootFile
        : config.method === 'get'
          ? textFile
          : config.method === 'post'
            ? { ...textFile, path: 'skills/review/SKILL.md', name: 'SKILL.md', content: undefined }
            : { ...textFile, content: undefined };
    return {
      data: { data: payload },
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

describe('filesystem service', () => {
  it('reads a directory using an absolute request path and canonicalizes relative response paths', async () => {
    const directory = await readWorkspaceFile({ projectId, workspaceId, path: '/' });
    const request = requests.find((item) => item.url.endsWith('/files'));

    expect(request?.params).toEqual({ path: '/' });
    expect(request?.headers.get('X-Envai-Project-Id')).toBe(projectId);
    expect(directory.path).toBe('/');
    expect(directory.entries?.map((entry) => entry.path)).toEqual(['/skills', '/page.html']);
  });

  it.each(['file descriptor', 'directory entry'] as const)(
    'rejects absolute paths in a returned %s',
    async (location) => {
      const invalidPayload =
        location === 'file descriptor'
          ? { ...textFile, path: '/absolute/path.html' }
          : {
              ...rootFile,
              entries: [
                ...rootFile.entries,
                {
                  path: '/absolute/path',
                  name: 'path',
                  type: 'directory',
                  size: 0,
                  modified_at: null,
                  mime_type: null,
                },
              ],
            };
      const adapter: AxiosAdapter = async (config) => ({
        data: { data: invalidPayload },
        status: 200,
        statusText: 'OK',
        headers: new AxiosHeaders(),
        config,
      });
      apiClient.defaults.adapter = adapter;

      await expect(readWorkspaceFile({ projectId, workspaceId, path: '/' })).rejects.toMatchObject({
        kind: 'server',
      });
    },
  );

  it('reads text as content without changing the safe text payload', async () => {
    const file = await readWorkspaceFile({ projectId, workspaceId, path: '/page.html' });

    expect(file.path).toBe('/page.html');
    expect(file.content).toBe('<script>alert(1)</script>');
  });

  it('creates nested files through Laravel with only the requested path and content', async () => {
    const file = await createWorkspaceFile({
      projectId,
      workspaceId,
      path: '/skills/review/SKILL.md',
      content: '# Review\n',
    });
    const request = requests.find((item) => item.method === 'POST');

    expect(file.path).toBe('/skills/review/SKILL.md');
    expect(request?.headers.get('X-Envai-Project-Id')).toBe(projectId);
    expect(request?.headers.get('X-CSRF-TOKEN')).toBe('fresh-token');
    expect(request?.body).toEqual({ path: '/skills/review/SKILL.md', content: '# Review\n' });
  });

  it('updates a file with fresh CSRF and the captured project header', async () => {
    await updateWorkspaceFile({
      projectId,
      workspaceId,
      path: '/page.html',
      content: '<p>Plain text</p>',
    });
    const request = requests.find((item) => item.method === 'PUT');

    expect(request?.headers.get('X-Envai-Project-Id')).toBe(projectId);
    expect(request?.headers.get('X-CSRF-TOKEN')).toBe('fresh-token');
    expect(request?.body).toEqual({ path: '/page.html', content: '<p>Plain text</p>' });
  });

  it('deletes files and sends recursive only when explicitly requested', async () => {
    await deleteWorkspaceFile({ projectId, workspaceId, path: '/notes.txt', recursive: false });
    await deleteWorkspaceFile({ projectId, workspaceId, path: '/notes', recursive: true });
    const requestsForDelete = requests.filter((item) => item.method === 'DELETE');

    expect(requestsForDelete[0]?.body).toEqual({ path: '/notes.txt' });
    expect(requestsForDelete[1]?.body).toEqual({ path: '/notes', recursive: true });
    expect(
      requestsForDelete.every((item) => item.headers.get('X-Envai-Project-Id') === projectId),
    ).toBe(true);
  });

  it('downloads bytes through the scoped Laravel endpoint', async () => {
    const blob = await downloadWorkspaceFile({
      projectId,
      workspaceId,
      path: '/assets/archive.bin',
    });
    const request = requests.find((item) => item.url.endsWith('/files/download'));

    expect(blob).toBeInstanceOf(Blob);
    expect(request?.params).toEqual({ path: '/assets/archive.bin' });
    expect(request?.responseType).toBe('blob');
    expect(request?.headers.get('X-Envai-Project-Id')).toBe(projectId);
  });

  it('rejects invalid paths before sending any request', async () => {
    await expect(
      readWorkspaceFile({ projectId, workspaceId, path: '/../../secret.txt' }),
    ).rejects.toMatchObject({ kind: 'validation', status: 422 });
    expect(requests).toHaveLength(0);
  });

  it('maps binary storage failures to the typed unavailable error', async () => {
    const adapter: AxiosAdapter = async (config) => {
      capture(config);
      throw new AxiosError('Unavailable', 'ERR_BAD_RESPONSE', config, undefined, {
        data: { error: { type: 'unavailable' } },
        status: 503,
        statusText: 'Service Unavailable',
        headers: new AxiosHeaders(),
        config,
      });
    };
    apiClient.defaults.adapter = adapter;

    await expect(
      downloadWorkspaceFile({ projectId, workspaceId, path: '/assets/archive.bin' }),
    ).rejects.toMatchObject({ kind: 'unavailable', status: 503 });
  });
});
