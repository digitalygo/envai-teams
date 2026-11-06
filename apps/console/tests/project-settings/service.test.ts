import { afterEach, describe, expect, it } from 'vitest';
import { QueryClient } from '@tanstack/react-query';
import { apiClient } from '@/lib/api/client';
import { projectSpendLimitQueryKey } from '@/lib/billing/service';
import {
  deleteProject,
  getProjectMetadata,
  patchProjectMetadataCache,
  projectMetadataQueryKey,
  reconcileDeletedProject,
  updateProjectMetadata,
} from '@/lib/project-settings/service';
import { projectListQueryKey } from '@/lib/tenancy/query-keys';
import { createTestQueryClient, setTenancyMock, testCompany, testProject } from '../helpers';
import { createMockApi, headerValue, type MockRoute } from '../mock-api';
import { fixtureProjectCleanup, fixtureProjectResource } from './fixtures';

const scope = { companyId: testCompany.id, projectId: testProject.id };

function useRoutes(routes: MockRoute[]) {
  const { adapter, requests } = createMockApi(routes);
  apiClient.defaults.adapter = adapter;
  return { requests };
}

function csrfRoute(): MockRoute {
  return {
    method: 'get',
    url: '/auth/csrf',
    status: 200,
    data: { data: { csrf_token: 'csrf-service-test' } },
  };
}

afterEach(() => {
  setTenancyMock();
});

describe('getProjectMetadata', () => {
  it('reads the wrapped project resource for the requested scope', async () => {
    const { requests } = useRoutes([
      {
        method: 'get',
        url: `/projects/${testProject.id}`,
        status: 200,
        data: { data: fixtureProjectResource() },
      },
    ]);

    await expect(getProjectMetadata({ scope })).resolves.toEqual(fixtureProjectResource());
    expect(requests).toHaveLength(1);
    expect(headerValue(requests[0]!.headers, 'x-csrf-token')).toBeUndefined();
  });

  it('rejects a response that belongs to another company', async () => {
    useRoutes([
      {
        method: 'get',
        url: `/projects/${testProject.id}`,
        status: 200,
        data: { data: fixtureProjectResource({ company_id: 'cmp_other' }) },
      },
    ]);

    await expect(getProjectMetadata({ scope })).rejects.toMatchObject({ kind: 'server' });
  });

  it('rejects a response with a different project identity', async () => {
    useRoutes([
      {
        method: 'get',
        url: `/projects/${testProject.id}`,
        status: 200,
        data: { data: fixtureProjectResource({ id: 'prj_other' }) },
      },
    ]);

    await expect(getProjectMetadata({ scope })).rejects.toMatchObject({ kind: 'server' });
  });

  it('maps missing projects to notFound and forbidden access to forbidden', async () => {
    const routes: MockRoute[] = [
      {
        method: 'get',
        url: `/projects/${testProject.id}`,
        status: 404,
        data: { error: { type: 'not_found', message: 'Not found.' } },
      },
      {
        method: 'get',
        url: `/projects/${testProject.id}`,
        status: 403,
        data: { error: { type: 'forbidden', message: 'Forbidden.' } },
      },
    ];
    useRoutes(routes);

    await expect(getProjectMetadata({ scope })).rejects.toMatchObject({ kind: 'notFound' });
    await expect(getProjectMetadata({ scope })).rejects.toMatchObject({ kind: 'forbidden' });
  });

  it('refuses empty identifiers without any request', async () => {
    const { requests } = useRoutes([]);

    await expect(
      getProjectMetadata({ scope: { companyId: ' ', projectId: testProject.id } }),
    ).rejects.toMatchObject({ kind: 'notFound' });
    await expect(
      getProjectMetadata({ scope: { companyId: testCompany.id, projectId: '' } }),
    ).rejects.toMatchObject({ kind: 'notFound' });
    expect(requests).toHaveLength(0);
  });

  it('trims surrounding whitespace from identifiers', async () => {
    const { requests } = useRoutes([
      {
        method: 'get',
        url: `/projects/${testProject.id}`,
        status: 200,
        data: { data: fixtureProjectResource() },
      },
    ]);

    await expect(
      getProjectMetadata({
        scope: { companyId: ` ${testCompany.id} `, projectId: ` ${testProject.id} ` },
      }),
    ).resolves.toEqual(fixtureProjectResource());
    expect(requests[0]!.url).toBe(`/projects/${testProject.id}`);
  });
});

describe('updateProjectMetadata', () => {
  it('sends the name and description with csrf and returns the validated project', async () => {
    const { requests } = useRoutes([
      csrfRoute(),
      {
        method: 'put',
        url: `/projects/${testProject.id}`,
        status: 200,
        data: {
          data: fixtureProjectResource({
            name: 'Progetto aggiornato',
            description: 'Nuova descrizione',
          }),
        },
      },
    ]);

    await expect(
      updateProjectMetadata({
        scope,
        update: { name: 'Progetto aggiornato', description: 'Nuova descrizione' },
      }),
    ).resolves.toMatchObject({ name: 'Progetto aggiornato', description: 'Nuova descrizione' });

    const put = requests.find((request) => request.method === 'put');
    expect(put?.url).toBe(`/projects/${testProject.id}`);
    expect(put?.data).toEqual({ name: 'Progetto aggiornato', description: 'Nuova descrizione' });
    expect(headerValue(put!.headers, 'x-csrf-token')).toBe('csrf-service-test');
  });

  it('passes a null description for an emptied description', async () => {
    const { requests } = useRoutes([
      csrfRoute(),
      {
        method: 'put',
        url: `/projects/${testProject.id}`,
        status: 200,
        data: { data: fixtureProjectResource({ description: null }) },
      },
    ]);

    await updateProjectMetadata({ scope, update: { name: 'Progetto', description: null } });
    const put = requests.find((request) => request.method === 'put');
    expect(put?.data).toEqual({ name: 'Progetto', description: null });
  });

  it('requires the exact 200 status and rejects other success statuses', async () => {
    useRoutes([
      csrfRoute(),
      {
        method: 'put',
        url: `/projects/${testProject.id}`,
        status: 201,
        data: { data: fixtureProjectResource() },
      },
    ]);

    await expect(
      updateProjectMetadata({ scope, update: { name: 'Progetto', description: null } }),
    ).rejects.toMatchObject({ kind: 'server' });
  });

  it('rejects a stale response with another tenant or project identity', async () => {
    useRoutes([
      csrfRoute(),
      {
        method: 'put',
        url: `/projects/${testProject.id}`,
        status: 200,
        data: { data: fixtureProjectResource({ company_id: 'cmp_other' }) },
      },
      csrfRoute(),
      {
        method: 'put',
        url: `/projects/${testProject.id}`,
        status: 200,
        data: { data: fixtureProjectResource({ id: 'prj_other' }) },
      },
    ]);

    await expect(
      updateProjectMetadata({ scope, update: { name: 'Progetto', description: null } }),
    ).rejects.toMatchObject({ kind: 'server' });
    await expect(
      updateProjectMetadata({ scope, update: { name: 'Progetto', description: null } }),
    ).rejects.toMatchObject({ kind: 'server' });
  });

  it('surfaces server validation field errors', async () => {
    useRoutes([
      csrfRoute(),
      {
        method: 'put',
        url: `/projects/${testProject.id}`,
        status: 422,
        data: {
          error: {
            type: 'validation_error',
            message: 'Invalid.',
            details: { name: ['The name field is required.'] },
          },
        },
      },
    ]);

    await expect(
      updateProjectMetadata({ scope, update: { name: '', description: null } }),
    ).rejects.toMatchObject({
      kind: 'validation',
      fields: { name: ['The name field is required.'] },
    });
  });
});

describe('deleteProject', () => {
  it('deletes without a body and returns the wrapped cleanup resource', async () => {
    const { requests } = useRoutes([
      csrfRoute(),
      {
        method: 'delete',
        url: `/projects/${testProject.id}`,
        status: 200,
        data: { data: fixtureProjectCleanup() },
      },
    ]);

    await expect(deleteProject({ scope })).resolves.toEqual(fixtureProjectCleanup());
    const remove = requests.find((request) => request.method === 'delete');
    expect(remove?.url).toBe(`/projects/${testProject.id}`);
    expect(remove?.data).toBeUndefined();
    expect(headerValue(remove!.headers, 'x-csrf-token')).toBe('csrf-service-test');
  });

  it('rejects a 204 empty response instead of claiming success', async () => {
    useRoutes([csrfRoute(), { method: 'delete', url: `/projects/${testProject.id}`, status: 204 }]);

    await expect(deleteProject({ scope })).rejects.toMatchObject({ kind: 'server' });
  });

  it('rejects a cleanup resource for another project', async () => {
    useRoutes([
      csrfRoute(),
      {
        method: 'delete',
        url: `/projects/${testProject.id}`,
        status: 200,
        data: {
          data: {
            resource_type: 'project',
            resource_id: 'prj_other',
            cleanup: [],
          },
        },
      },
    ]);

    await expect(deleteProject({ scope })).rejects.toMatchObject({ kind: 'server' });
  });

  it('maps cron conflicts and missing projects to their own error kinds', async () => {
    useRoutes([
      csrfRoute(),
      {
        method: 'delete',
        url: `/projects/${testProject.id}`,
        status: 409,
        data: {
          error: { type: 'conflict', message: 'The chat is protected by an active chat cron.' },
        },
      },
      csrfRoute(),
      {
        method: 'delete',
        url: `/projects/${testProject.id}`,
        status: 404,
        data: { error: { type: 'not_found', message: 'Not found.' } },
      },
    ]);

    await expect(deleteProject({ scope })).rejects.toMatchObject({ kind: 'conflict' });
    await expect(deleteProject({ scope })).rejects.toMatchObject({ kind: 'notFound' });
  });

  it('rejects malformed cleanup payloads', async () => {
    useRoutes([
      csrfRoute(),
      {
        method: 'delete',
        url: `/projects/${testProject.id}`,
        status: 200,
        data: {
          data: {
            resource_type: 'project',
            resource_id: testProject.id,
            cleanup: [{ id: 'ccl_1', kind: 'project', status: 'erased', attempts: 0 }],
          },
        },
      },
    ]);

    await expect(deleteProject({ scope })).rejects.toMatchObject({ kind: 'server' });
  });
});

describe('cache reconciliation', () => {
  it('patches only the edited project inside the project list cache', () => {
    const queryClient = createTestQueryClient();
    const other = { ...testProject, id: 'prj_other', name: 'Altro progetto' };
    queryClient.setQueryData(projectListQueryKey(testCompany.id), [testProject, other]);

    patchProjectMetadataCache(queryClient, scope, fixtureProjectResource({ name: 'Rinominato' }));

    expect(queryClient.getQueryData(projectListQueryKey(testCompany.id))).toEqual([
      {
        ...testProject,
        name: 'Rinominato',
        description: testProject.description ?? null,
        updated_at: fixtureProjectResource().updated_at,
      },
      other,
    ]);
    expect(queryClient.getQueryData(projectMetadataQueryKey(scope))).toMatchObject({
      name: 'Rinominato',
    });
  });

  it('removes the deleted project and its scoped caches without touching other scopes', async () => {
    const queryClient = createTestQueryClient();
    const other = { ...testProject, id: 'prj_other', name: 'Altro progetto' };
    queryClient.setQueryData(projectListQueryKey(testCompany.id), [testProject, other]);
    queryClient.setQueryData(projectMetadataQueryKey(scope), fixtureProjectResource());
    queryClient.setQueryData(
      projectSpendLimitQueryKey({ companyId: testCompany.id, userId: 'usr_1' }, testProject.id),
      { amount: '50.000000000000' },
    );
    const otherScopeKey = projectMetadataQueryKey({
      companyId: testCompany.id,
      projectId: other.id,
    });
    queryClient.setQueryData(otherScopeKey, fixtureProjectResource({ id: other.id }));

    await reconcileDeletedProject(queryClient, scope, 'usr_1');

    expect(queryClient.getQueryData(projectListQueryKey(testCompany.id))).toEqual([other]);
    expect(queryClient.getQueryData(projectMetadataQueryKey(scope))).toBeUndefined();
    expect(
      queryClient.getQueryData(
        projectSpendLimitQueryKey({ companyId: testCompany.id, userId: 'usr_1' }, testProject.id),
      ),
    ).toBeUndefined();
    expect(queryClient.getQueryData(otherScopeKey)).toMatchObject({ id: other.id });
    expect(queryClient.getQueryData(projectListQueryKey(testCompany.id))).toHaveLength(1);
  });

  it('keeps the project list cache untouched when no cached rows exist', async () => {
    const queryClient = new QueryClient();
    await reconcileDeletedProject(queryClient, scope, 'usr_1');
    expect(queryClient.getQueryData(projectListQueryKey(testCompany.id))).toBeUndefined();
  });
});
