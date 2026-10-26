import { afterEach, describe, expect, it } from 'vitest';
import { apiClient } from '@/lib/api/client';
import { projectScopeHeader } from '@/lib/api/request';
import { createCompanyProject, listCompanies, listCompanyProjects } from '@/lib/tenancy/service';
import { setTenancyMock, testCompany, testProject } from './helpers';
import { createMockApi, headerValue, type MockRoute } from './mock-api';

function useRoutes(routes: MockRoute[]) {
  const { adapter, requests } = createMockApi(routes);
  apiClient.defaults.adapter = adapter;
  return { requests };
}

afterEach(() => {
  setTenancyMock();
});

describe('listCompanies', () => {
  it('reads every page with the maximum page size', async () => {
    const { requests } = useRoutes([
      {
        method: 'get',
        url: '/companies',
        status: 200,
        params: { page: 1 },
        data: {
          data: [testCompany],
          meta: { current_page: 1, last_page: 2, per_page: 100, total: 2 },
        },
      },
      {
        method: 'get',
        url: '/companies',
        status: 200,
        params: { page: 2 },
        data: {
          data: [{ ...testCompany, id: 'cmp_second', name: 'Seconda azienda' }],
          meta: { current_page: 2, last_page: 2, per_page: 100, total: 2 },
        },
      },
    ]);

    const companies = await listCompanies();

    expect(companies.map((company) => company.name)).toEqual([testCompany.name, 'Seconda azienda']);
    expect(requests.map((request) => request.params)).toEqual([
      { page: 1, per_page: 100 },
      { page: 2, per_page: 100 },
    ]);
  });

  it('stops after the only page when the list is short', async () => {
    const { requests } = useRoutes([
      {
        method: 'get',
        url: '/companies',
        status: 200,
        data: {
          data: [testCompany],
          meta: { current_page: 1, last_page: 1, per_page: 100, total: 1 },
        },
      },
    ]);

    await expect(listCompanies()).resolves.toEqual([testCompany]);
    expect(requests).toHaveLength(1);
  });

  it('returns an empty list when no company is assigned', async () => {
    useRoutes([
      {
        method: 'get',
        url: '/companies',
        status: 200,
        data: { data: [], meta: { current_page: 1, last_page: 1, per_page: 100, total: 0 } },
      },
    ]);

    await expect(listCompanies()).resolves.toEqual([]);
  });

  it('maps the verified human requirement to its own error kind', async () => {
    useRoutes([
      {
        method: 'get',
        url: '/companies',
        status: 403,
        data: {
          error: { type: 'email_not_verified', message: 'Your email address is not verified.' },
        },
      },
    ]);

    await expect(listCompanies()).rejects.toMatchObject({
      kind: 'emailNotVerified',
      status: 403,
    });
  });

  it('rejects malformed pages as server errors', async () => {
    useRoutes([{ method: 'get', url: '/companies', status: 200, data: { data: [{ id: 1 }] } }]);

    await expect(listCompanies()).rejects.toMatchObject({ kind: 'server' });
  });
});

describe('listCompanyProjects', () => {
  it('reads the projects of a company with the scope header', async () => {
    const { requests } = useRoutes([
      {
        method: 'get',
        url: `/companies/${testCompany.id}/projects`,
        status: 200,
        params: { page: 1 },
        data: {
          data: [testProject],
          meta: { current_page: 1, last_page: 1, per_page: 100, total: 1 },
        },
      },
    ]);

    const projects = await listCompanyProjects({
      companyId: testCompany.id,
    });

    expect(projects).toEqual([testProject]);
    expect(headerValue(requests[0]?.headers ?? {}, projectScopeHeader)).toBeUndefined();
    expect(requests[0]?.url).toBe(`/companies/${testCompany.id}/projects`);
  });

  it('reads every project page of the selected company', async () => {
    useRoutes([
      {
        method: 'get',
        url: `/companies/${testCompany.id}/projects`,
        status: 200,
        params: { page: 1 },
        data: {
          data: [testProject],
          meta: { current_page: 1, last_page: 2, per_page: 100, total: 2 },
        },
      },
      {
        method: 'get',
        url: `/companies/${testCompany.id}/projects`,
        status: 200,
        params: { page: 2 },
        data: {
          data: [{ ...testProject, id: 'prj_second', name: 'Secondo progetto' }],
          meta: { current_page: 2, last_page: 2, per_page: 100, total: 2 },
        },
      },
    ]);

    const projects = await listCompanyProjects({ companyId: testCompany.id });

    expect(projects.map((project) => project.name)).toEqual([testProject.name, 'Secondo progetto']);
  });

  it('maps a missing company to a notFound error', async () => {
    useRoutes([
      {
        method: 'get',
        url: '/companies/cmp_missing/projects',
        status: 404,
        data: { error: { type: 'not_found', message: 'missing' } },
      },
    ]);

    await expect(listCompanyProjects({ companyId: 'cmp_missing' })).rejects.toMatchObject({
      kind: 'notFound',
      status: 404,
    });
  });
});

describe('createCompanyProject', () => {
  it('posts only the name and nullable description to the encoded company path', async () => {
    const { requests } = useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: { data: { csrf_token: 'csrf-1' } } },
      {
        method: 'post',
        url: `/companies/${encodeURIComponent('cmp alpha/beta')}/projects`,
        status: 201,
        data: { data: testProject },
      },
    ]);

    const created = await createCompanyProject({
      companyId: 'cmp alpha/beta',
      body: { name: 'Progetto Demo', description: null },
    });

    expect(created).toEqual(testProject);
    expect(requests[0]?.url).toBe('/auth/csrf');
    expect(requests[1]?.method).toBe('post');
    expect(requests[1]?.url).toBe(`/companies/${encodeURIComponent('cmp alpha/beta')}/projects`);
    expect(requests[1]?.data).toEqual({ name: 'Progetto Demo', description: null });
    expect(headerValue(requests[1]?.headers ?? {}, 'x-csrf-token')).toBe('csrf-1');
    expect(headerValue(requests[1]?.headers ?? {}, projectScopeHeader)).toBeUndefined();
    expect(headerValue(requests[1]?.headers ?? {}, 'authorization')).toBeUndefined();
  });

  it('sends a non-empty description unchanged', async () => {
    const { requests } = useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: { data: { csrf_token: 'csrf-1' } } },
      {
        method: 'post',
        url: `/companies/${testCompany.id}/projects`,
        status: 201,
        data: { data: testProject },
      },
    ]);

    await createCompanyProject({
      companyId: testCompany.id,
      body: { name: 'Progetto Demo', description: 'Note operative' },
    });

    expect(requests[1]?.data).toEqual({ name: 'Progetto Demo', description: 'Note operative' });
  });

  it('maps server validation errors to typed field messages', async () => {
    useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: { data: { csrf_token: 'csrf-1' } } },
      {
        method: 'post',
        url: `/companies/${testCompany.id}/projects`,
        status: 422,
        data: {
          error: {
            type: 'validation_error',
            message: 'The given data was invalid.',
            details: { name: ['Il nome è già stato usato.'] },
          },
        },
      },
    ]);

    await expect(
      createCompanyProject({ companyId: testCompany.id, body: { name: 'Progetto Demo' } }),
    ).rejects.toMatchObject({
      kind: 'validation',
      status: 422,
      fields: { name: ['Il nome è già stato usato.'] },
    });
  });

  it('maps unauthorized writes to their typed error kinds', async () => {
    const failures = [
      {
        status: 401,
        data: { error: { type: 'unauthenticated', message: 'no' } },
        kind: 'unauthenticated',
      },
      { status: 403, data: { error: { type: 'forbidden', message: 'no' } }, kind: 'forbidden' },
      {
        status: 403,
        data: { error: { type: 'email_not_verified', message: 'verify' } },
        kind: 'emailNotVerified',
      },
    ];
    for (const failure of failures) {
      const { adapter } = createMockApi([
        {
          method: 'get',
          url: '/auth/csrf',
          status: 200,
          data: { data: { csrf_token: 'csrf-1' } },
        },
        {
          method: 'post',
          url: `/companies/${testCompany.id}/projects`,
          status: failure.status,
          data: failure.data,
        },
      ]);
      apiClient.defaults.adapter = adapter;

      await expect(
        createCompanyProject({ companyId: testCompany.id, body: { name: 'Progetto Demo' } }),
      ).rejects.toMatchObject({ kind: failure.kind, status: failure.status });
    }
  });

  it('maps a missing company and a server failure to typed errors', async () => {
    useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: { data: { csrf_token: 'csrf-1' } } },
      {
        method: 'post',
        url: '/companies/cmp_missing/projects',
        status: 404,
        data: { error: { type: 'not_found', message: 'missing' } },
      },
    ]);

    await expect(
      createCompanyProject({ companyId: 'cmp_missing', body: { name: 'Progetto Demo' } }),
    ).rejects.toMatchObject({ kind: 'notFound', status: 404 });

    useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: { data: { csrf_token: 'csrf-2' } } },
      {
        method: 'post',
        url: `/companies/${testCompany.id}/projects`,
        status: 500,
        data: { error: { type: 'server_error', message: 'down' } },
      },
    ]);

    await expect(
      createCompanyProject({ companyId: testCompany.id, body: { name: 'Progetto Demo' } }),
    ).rejects.toMatchObject({ kind: 'server', status: 500 });
  });

  it('rejects responses that are not a wrapped project', async () => {
    useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: { data: { csrf_token: 'csrf-1' } } },
      {
        method: 'post',
        url: `/companies/${testCompany.id}/projects`,
        status: 201,
        data: { data: { id: 7 } },
      },
    ]);

    await expect(
      createCompanyProject({ companyId: testCompany.id, body: { name: 'Progetto Demo' } }),
    ).rejects.toMatchObject({ kind: 'server' });
  });
});
