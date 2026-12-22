import { afterEach, describe, expect, it } from 'vitest';
import { apiClient } from '@/lib/api/client';
import {
  createProjectSkill,
  deleteProjectSkill,
  getProjectSkill,
  listProjectSkills,
  projectSkillQueryKey,
  projectSkillsQueryKey,
  updateProjectSkill,
} from '@/lib/skills/service';
import {
  setTenancyMock,
  testCompany,
  testProject,
  secondaryCompany,
  secondaryProject,
} from './helpers';
import { createMockApi, headerValue, type MockRoute } from './mock-api';

const projectId = 'prj/alpha';
const skillId = 'skl/guide';
const skill = {
  id: skillId,
  project_id: projectId,
  created_by_user_id: null,
  name: 'guide',
  description: null,
  content: '\n# Guide\n\n',
  created_at: '2026-10-27T09:00:00.000000Z',
  updated_at: '2026-10-27T09:00:00.000000Z',
};

function useRoutes(routes: MockRoute[]) {
  const { adapter, requests } = createMockApi(routes);
  apiClient.defaults.adapter = adapter;
  return { requests };
}

afterEach(() => {
  setTenancyMock();
});

describe('project skill query keys', () => {
  it('includes company and project scope for lists and details', () => {
    expect(projectSkillsQueryKey({ companyId: testCompany.id, projectId: testProject.id })).toEqual(
      ['management', testCompany.id, testProject.id, 'project-skills'],
    );
    expect(
      projectSkillQueryKey(
        { companyId: secondaryCompany.id, projectId: secondaryProject.id },
        's1',
      ),
    ).toEqual(['management', secondaryCompany.id, secondaryProject.id, 'project-skills', 's1']);
  });
});

describe('project skill service', () => {
  it('lists resources from the project URI and sends the project header', async () => {
    const { requests } = useRoutes([
      {
        method: 'get',
        url: '/projects/prj%2Falpha/skills',
        status: 200,
        data: { data: [skill] },
      },
    ]);

    await expect(listProjectSkills({ projectId })).resolves.toEqual([skill]);
    expect(requests[0]?.url).toBe('/projects/prj%2Falpha/skills');
    expect(headerValue(requests[0]?.headers ?? {}, 'X-Envai-Project-Id')).toBe(projectId);
  });

  it('reads a single skill with encoded project and skill identifiers', async () => {
    const { requests } = useRoutes([
      {
        method: 'get',
        url: '/projects/prj%2Falpha/skills/skl%2Fguide',
        status: 200,
        data: { data: skill },
      },
    ]);

    await expect(getProjectSkill({ projectId, skillId })).resolves.toEqual(skill);
    expect(requests[0]?.url).toBe('/projects/prj%2Falpha/skills/skl%2Fguide');
    expect(headerValue(requests[0]?.headers ?? {}, 'X-Envai-Project-Id')).toBe(projectId);
  });

  it('creates with CSRF and project headers and sends only editable fields', async () => {
    const { requests } = useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: { data: { csrf_token: 'csrf-1' } } },
      {
        method: 'post',
        url: '/projects/prj%2Falpha/skills',
        status: 201,
        data: { data: skill },
      },
    ]);

    await expect(
      createProjectSkill({
        projectId,
        body: { name: 'guide', description: 'Quando usare la skill.', content: '# Guide' },
      }),
    ).resolves.toEqual(skill);
    const request = requests[1];
    expect(headerValue(request?.headers ?? {}, 'X-Envai-Project-Id')).toBe(projectId);
    expect(headerValue(request?.headers ?? {}, 'X-CSRF-TOKEN')).toBe('csrf-1');
    expect(headerValue(request?.headers ?? {}, 'authorization')).toBeUndefined();
    expect(request?.data).toEqual({
      name: 'guide',
      description: 'Quando usare la skill.',
      content: '# Guide',
    });
    expect(request?.data).not.toHaveProperty('project_id');
    expect(request?.data).not.toHaveProperty('created_by_user_id');
  });

  it('updates only the provided fields with PUT and current CSRF', async () => {
    const { requests } = useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: { data: { csrf_token: 'csrf-2' } } },
      {
        method: 'put',
        url: '/projects/prj%2Falpha/skills/skl%2Fguide',
        status: 200,
        data: { data: { ...skill, content: '# Updated' } },
      },
    ]);

    await updateProjectSkill({ projectId, skillId, body: { content: '# Updated' } });
    const request = requests[1];
    expect(request?.method).toBe('put');
    expect(headerValue(request?.headers ?? {}, 'X-Envai-Project-Id')).toBe(projectId);
    expect(headerValue(request?.headers ?? {}, 'X-CSRF-TOKEN')).toBe('csrf-2');
    expect(request?.data).toEqual({ content: '# Updated' });
    expect(request?.data).not.toHaveProperty('project_id');
    expect(request?.data).not.toHaveProperty('created_by_user_id');
  });

  it('deletes with CSRF, project scope, and the expected 204 response', async () => {
    const { requests } = useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: { data: { csrf_token: 'csrf-3' } } },
      {
        method: 'delete',
        url: '/projects/prj%2Falpha/skills/skl%2Fguide',
        status: 204,
      },
    ]);

    await expect(deleteProjectSkill({ projectId, skillId })).resolves.toBeUndefined();
    expect(requests[1]?.method).toBe('delete');
    expect(headerValue(requests[1]?.headers ?? {}, 'X-Envai-Project-Id')).toBe(projectId);
    expect(headerValue(requests[1]?.headers ?? {}, 'X-CSRF-TOKEN')).toBe('csrf-3');
  });

  it('maps foreign detail and server validation responses to typed errors', async () => {
    useRoutes([
      {
        method: 'get',
        url: '/projects/prj%2Falpha/skills/skl%2Fguide',
        status: 404,
        data: { error: { type: 'not_found', message: 'missing' } },
      },
    ]);
    await expect(getProjectSkill({ projectId, skillId })).rejects.toMatchObject({
      kind: 'notFound',
      status: 404,
    });

    useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: { data: { csrf_token: 'csrf-4' } } },
      {
        method: 'post',
        url: '/projects/prj%2Falpha/skills',
        status: 422,
        data: {
          error: {
            type: 'validation_error',
            message: 'invalid',
            details: { name: ['Nome non valido.'] },
          },
        },
      },
    ]);
    await expect(
      createProjectSkill({
        projectId,
        body: { name: 'Guide', description: 'Quando usare la skill.', content: '# Guide' },
      }),
    ).rejects.toMatchObject({
      kind: 'validation',
      status: 422,
      fields: { name: ['Nome non valido.'] },
    });
  });

  it('rejects responses that violate the project skill contract', async () => {
    useRoutes([
      {
        method: 'get',
        url: '/projects/prj%2Falpha/skills',
        status: 200,
        data: { data: [{ ...skill, content: null }] },
      },
    ]);
    await expect(listProjectSkills({ projectId })).rejects.toMatchObject({ kind: 'server' });
  });
});
