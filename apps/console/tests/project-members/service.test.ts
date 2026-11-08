import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import {
  assignProjectMember,
  listAllCompanyMembers,
  listAllProjectAssignments,
  loadProjectAccessSnapshot,
  projectMembersMaxPages,
  projectMembersQueryKey,
  projectMembersQueryPrefix,
  removeProjectMember,
  type ProjectMembersScope,
} from '@/lib/project-members/service';
import type { ProjectAssignment } from '@/lib/project-members/schemas';
import { headerValue } from '../mock-api';
import { testCompany, testProject, testUser } from '../helpers';
import {
  assignmentFor,
  assignmentPage,
  defaultAssignments,
  defaultCompanyMembers,
  extraCompanyMembers,
  homonymOne,
  homonymTwo,
  assignmentsForMembers,
  memberPage,
  setProjectMembersMock,
  type ProjectMembersMock,
  type ProjectMembersStub,
} from './fixtures';

const scope: ProjectMembersScope = {
  companyId: testCompany.id,
  projectId: testProject.id,
  userId: testUser.id,
};

let mock: ProjectMembersMock;

beforeEach(() => {
  mock = setProjectMembersMock();
});

afterEach(() => {
  mock.requests.length = 0;
});

function scopedAssignmentRow(index: number): ProjectAssignment {
  return {
    id: `pmx_cap_${index}`,
    company_id: testCompany.id,
    project_id: testProject.id,
    user_id: `usr_cap_${index}`,
    name: `Utente Cap ${String(index).padStart(2, '0')}`,
    email: `utente.cap${String(index).padStart(2, '0')}@example.com`,
    created_at: '2026-10-20T09:00:00.000000Z',
    updated_at: '2026-10-20T09:00:00.000000Z',
  };
}

describe('project members traversal', () => {
  it('collects every company member page and keeps the management cache key scoped', async () => {
    const members = [...defaultCompanyMembers(), ...extraCompanyMembers(105)];
    mock = setProjectMembersMock({ companyMembers: members });

    const result = await listAllCompanyMembers({
      companyId: testCompany.id,
      userId: testUser.id,
    });

    expect(result).toHaveLength(111);
    expect(result.map((member) => member.user_id)).toContain('usr_pm_extra_104');
    const gets = mock.requests.filter(
      (request) => request.method === 'get' && request.url.includes('/companies/'),
    );
    expect(gets).toHaveLength(2);
    expect(gets[0]?.params).toEqual({ page: 1, per_page: 100 });
    expect(gets[1]?.params).toEqual({ page: 2, per_page: 100 });
    expect(gets[0]?.headers).not.toHaveProperty('X-Envai-Project-Id');
    expect(projectMembersQueryPrefix(scope)).toEqual([
      'management',
      testCompany.id,
      testProject.id,
      'project-members',
      testUser.id,
    ]);
    expect(projectMembersQueryKey(scope)).toEqual([
      'management',
      testCompany.id,
      testProject.id,
      'project-members',
      testUser.id,
      'snapshot',
    ]);
    expect(projectMembersQueryKey(scope)[0]).toBe('management');
  });

  it('fetches 100 rows per request so the bounded traversal needs few requests', async () => {
    mock = setProjectMembersMock({
      companyMembers: [...defaultCompanyMembers(), ...extraCompanyMembers(6)],
    });

    await listAllCompanyMembers({ companyId: testCompany.id, userId: testUser.id });

    const gets = mock.requests.filter(
      (request) => request.method === 'get' && request.url.includes('/companies/'),
    );
    expect(gets).toHaveLength(1);
    expect(gets[0]?.params).toEqual({ page: 1, per_page: 100 });
  });

  it('collects every assignment page including rows that only appear on later pages', async () => {
    const assignments = [
      ...defaultAssignments(),
      ...assignmentsForMembers(extraCompanyMembers(105)),
    ];
    mock = setProjectMembersMock({ assignments });

    const result = await listAllProjectAssignments({
      companyId: testCompany.id,
      projectId: testProject.id,
      userId: testUser.id,
    });

    expect(result).toHaveLength(107);
    expect(result.map((row) => row.user_id)).toContain('usr_pm_extra_104');
    const gets = mock.requests.filter(
      (request) => request.method === 'get' && request.url.includes('/projects/'),
    );
    expect(gets).toHaveLength(2);
    expect(gets[0]?.params).toEqual({ page: 1, per_page: 100 });
    expect(gets[1]?.params).toEqual({ page: 2, per_page: 100 });
    expect(gets[1]?.url).toBe(`/projects/${testProject.id}/members`);
  });

  it('builds a merged snapshot whose rows and candidates span every page of both endpoints', async () => {
    const members = [...defaultCompanyMembers(), ...extraCompanyMembers(105)];
    const assignments = [
      ...defaultAssignments(),
      ...assignmentsForMembers(extraCompanyMembers(105)),
    ];
    mock = setProjectMembersMock({ companyMembers: members, assignments });

    const snapshot = await loadProjectAccessSnapshot({ ...scope });

    expect(snapshot.rows).toHaveLength(108);
    expect(snapshot.rows.map((row) => row.userId)).toContain('usr_pm_extra_104');
    expect(snapshot.candidates.map((candidate) => candidate.userId)).toEqual(
      expect.arrayContaining([homonymOne.user_id, homonymTwo.user_id]),
    );
  });

  it('rejects blank identifiers and invalid arguments without issuing a request', async () => {
    await expect(
      listAllCompanyMembers({ companyId: ' ', userId: testUser.id }),
    ).rejects.toMatchObject({ kind: 'notFound' });
    await expect(
      listAllProjectAssignments({ companyId: testCompany.id, projectId: ' ', userId: testUser.id }),
    ).rejects.toMatchObject({ kind: 'notFound' });
    await expect(
      listAllProjectAssignments({
        companyId: testCompany.id,
        projectId: testProject.id,
        userId: '',
      }),
    ).rejects.toMatchObject({ kind: 'notFound' });
    await expect(assignProjectMember({ ...scope, targetUserId: ' ' })).rejects.toMatchObject({
      kind: 'notFound',
    });
    await expect(removeProjectMember({ ...scope, targetUserId: ' ' })).rejects.toMatchObject({
      kind: 'notFound',
    });
    expect(mock.requests).toHaveLength(0);
  });

  it('rejects rows that belong to another company or project', async () => {
    mock = setProjectMembersMock({
      companyMemberList: {
        status: 200,
        body: memberPage([{ ...defaultCompanyMembers()[0]!, company_id: 'cmp_other' }]),
      },
    });
    await expect(
      listAllCompanyMembers({ companyId: testCompany.id, userId: testUser.id }),
    ).rejects.toMatchObject({ kind: 'server' });

    mock = setProjectMembersMock({
      assignmentList: {
        status: 200,
        body: assignmentPage([{ ...defaultAssignments()[0]!, project_id: 'prj_other' }]),
      },
    });
    await expect(
      listAllProjectAssignments({
        companyId: testCompany.id,
        projectId: testProject.id,
        userId: testUser.id,
      }),
    ).rejects.toMatchObject({ kind: 'server' });

    mock = setProjectMembersMock({
      assignmentList: {
        status: 200,
        body: assignmentPage([{ ...defaultAssignments()[0]!, company_id: 'cmp_other' }]),
      },
    });
    await expect(
      listAllProjectAssignments({
        companyId: testCompany.id,
        projectId: testProject.id,
        userId: testUser.id,
      }),
    ).rejects.toMatchObject({ kind: 'server' });
  });

  it('rejects malformed rows and malformed pages', async () => {
    mock = setProjectMembersMock({
      assignments: [{ ...defaultAssignments()[0]!, user_id: '' }],
    });
    await expect(
      listAllProjectAssignments({
        companyId: testCompany.id,
        projectId: testProject.id,
        userId: testUser.id,
      }),
    ).rejects.toMatchObject({ kind: 'server' });

    const brokenPage: ProjectMembersStub = {
      status: 200,
      body: { data: [], meta: { current_page: 1, per_page: 10, total: 0 } },
    };
    mock = setProjectMembersMock({ assignmentList: brokenPage });
    await expect(
      listAllProjectAssignments({
        companyId: testCompany.id,
        projectId: testProject.id,
        userId: testUser.id,
      }),
    ).rejects.toMatchObject({ kind: 'server' });

    mock = setProjectMembersMock({ companyMemberList: brokenPage });
    await expect(
      listAllCompanyMembers({ companyId: testCompany.id, userId: testUser.id }),
    ).rejects.toMatchObject({ kind: 'server' });
  });

  it('errors instead of truncating when pagination metadata is inconsistent', async () => {
    mock = setProjectMembersMock({
      assignmentList: (page) => ({
        status: 200,
        body: {
          data: [scopedAssignmentRow(page)],
          meta: { current_page: page + 1, last_page: 2, per_page: 10, total: 2 },
        },
      }),
    });
    await expect(
      listAllProjectAssignments({
        companyId: testCompany.id,
        projectId: testProject.id,
        userId: testUser.id,
      }),
    ).rejects.toMatchObject({ kind: 'server' });

    mock = setProjectMembersMock({
      assignmentList: (page) => ({
        status: 200,
        body: {
          data: [scopedAssignmentRow(page)],
          meta: {
            current_page: page,
            last_page: page === 1 ? 2 : 3,
            per_page: 10,
            total: page === 1 ? 2 : 3,
          },
        },
      }),
    });
    await expect(
      listAllProjectAssignments({
        companyId: testCompany.id,
        projectId: testProject.id,
        userId: testUser.id,
      }),
    ).rejects.toMatchObject({ kind: 'server' });

    mock = setProjectMembersMock({
      assignmentList: {
        status: 200,
        body: {
          data: [scopedAssignmentRow(1), scopedAssignmentRow(2), scopedAssignmentRow(3)],
          meta: { current_page: 1, last_page: 1, per_page: 10, total: 5 },
        },
      },
    });
    await expect(
      listAllProjectAssignments({
        companyId: testCompany.id,
        projectId: testProject.id,
        userId: testUser.id,
      }),
    ).rejects.toMatchObject({ kind: 'server' });
  });

  it('errors on duplicated users, empty pages mid-traversal, and unbounded traversal', async () => {
    const duplicate = scopedAssignmentRow(1);
    mock = setProjectMembersMock({
      assignmentList: (page) => ({
        status: 200,
        body: {
          data: page === 1 ? [duplicate] : [{ ...duplicate, id: 'pmx_other' }],
          meta: { current_page: page, last_page: 2, per_page: 10, total: 2 },
        },
      }),
    });
    await expect(
      listAllProjectAssignments({
        companyId: testCompany.id,
        projectId: testProject.id,
        userId: testUser.id,
      }),
    ).rejects.toMatchObject({ kind: 'server' });

    mock = setProjectMembersMock({
      assignmentList: (page) => ({
        status: 200,
        body: {
          data: page === 2 ? [] : [scopedAssignmentRow(1)],
          meta: { current_page: page, last_page: 3, per_page: 10, total: 1 },
        },
      }),
    });
    await expect(
      listAllProjectAssignments({
        companyId: testCompany.id,
        projectId: testProject.id,
        userId: testUser.id,
      }),
    ).rejects.toMatchObject({ kind: 'server' });

    mock = setProjectMembersMock({
      assignmentList: (page) => ({
        status: 200,
        body: {
          data: [scopedAssignmentRow(page)],
          meta: {
            current_page: page,
            last_page: projectMembersMaxPages + 5,
            per_page: 10,
            total: 30,
          },
        },
      }),
    });
    await expect(
      listAllProjectAssignments({
        companyId: testCompany.id,
        projectId: testProject.id,
        userId: testUser.id,
      }),
    ).rejects.toMatchObject({ kind: 'server' });
    expect(
      mock.requests.filter(
        (request) => request.method === 'get' && request.url.includes('/projects/'),
      ),
    ).toHaveLength(projectMembersMaxPages);
  });

  it('propagates cancellation and surfaces network failures without partial results', async () => {
    mock = setProjectMembersMock({
      companyMemberList: { status: 200, body: memberPage(defaultCompanyMembers()), delayMs: 60 },
    });
    const controller = new AbortController();
    const pending = listAllCompanyMembers({
      companyId: testCompany.id,
      userId: testUser.id,
      signal: controller.signal,
    });
    setTimeout(() => controller.abort(), 5);
    await expect(pending).rejects.toMatchObject({ kind: 'network' });

    mock = setProjectMembersMock({
      assignmentList: (page) =>
        page === 1
          ? { status: 200, body: assignmentPage(defaultAssignments(), 1, 1) }
          : { status: 0 },
    });
    await expect(
      listAllProjectAssignments({
        companyId: testCompany.id,
        projectId: testProject.id,
        userId: testUser.id,
      }),
    ).rejects.toMatchObject({ kind: 'network' });
  });
});

describe('project member writes', () => {
  it('assigns through the project member path with a CSRF token and no payload', async () => {
    mock = setProjectMembersMock({ csrfTokens: ['csrf-assign-1'] });

    const assignment = await assignProjectMember({
      ...scope,
      targetUserId: homonymOne.user_id,
    });

    expect(assignment.user_id).toBe(homonymOne.user_id);
    const writes = mock.requests.filter((request) => request.method !== 'get');
    const put = writes.find((request) => request.method === 'put');
    const csrf = mock.requests.find((request) => request.url === '/auth/csrf');
    expect(csrf).toBeDefined();
    expect(mock.requests.indexOf(csrf!)).toBeLessThan(mock.requests.indexOf(put!));
    expect(put?.url).toBe(`/projects/${testProject.id}/members/${homonymOne.user_id}`);
    expect(put?.data).toBeUndefined();
    expect(headerValue(put!.headers, 'X-CSRF-TOKEN')).toBe('csrf-assign-1');
    expect(put?.headers).not.toHaveProperty('Authorization');
  });

  it('stays idempotent across repeated assignments of the same user', async () => {
    mock = setProjectMembersMock();

    const first = await assignProjectMember({ ...scope, targetUserId: homonymOne.user_id });
    const second = await assignProjectMember({ ...scope, targetUserId: homonymOne.user_id });

    expect(first.id).toBe(second.id);
    expect(mock.requests.filter((request) => request.method === 'put')).toHaveLength(2);
  });

  it('rejects responses whose identity does not match the request scope', async () => {
    mock = setProjectMembersMock({
      assign: {
        status: 200,
        body: {
          data: {
            ...assignmentFor(homonymOne, 'pmx_foreign'),
            company_id: 'cmp_other',
            project_id: 'prj_other',
            user_id: 'usr_other',
            token: 'secret-assignment-token',
          },
        },
      },
    });

    await expect(
      assignProjectMember({ ...scope, targetUserId: homonymOne.user_id }),
    ).rejects.toMatchObject({ kind: 'server' });

    mock = setProjectMembersMock({ assign: { status: 201, body: { data: null } } });
    await expect(
      assignProjectMember({ ...scope, targetUserId: homonymOne.user_id }),
    ).rejects.toMatchObject({ kind: 'server' });
  });

  it('strips unexpected fields from a successful assignment response', async () => {
    mock = setProjectMembersMock({
      assign: {
        status: 200,
        body: {
          data: {
            ...assignmentFor(homonymOne, 'pmx_stripped'),
            token: 'secret-assignment-token',
          },
        },
      },
    });

    const assignment = await assignProjectMember({ ...scope, targetUserId: homonymOne.user_id });

    expect(assignment).not.toHaveProperty('token');
    expect(JSON.stringify(assignment)).not.toContain('secret-assignment-token');
  });

  it('removes only the project assignment and never touches company members or keys', async () => {
    mock = setProjectMembersMock({ csrfTokens: ['csrf-remove-1'] });

    await removeProjectMember({ ...scope, targetUserId: homonymOne.user_id });

    const deletes = mock.requests.filter((request) => request.method === 'delete');
    expect(deletes).toHaveLength(1);
    expect(deletes[0]?.url).toBe(`/projects/${testProject.id}/members/${homonymOne.user_id}`);
    expect(headerValue(deletes[0]!.headers, 'X-CSRF-TOKEN')).toBe('csrf-remove-1');
    expect(mock.requests.some((request) => request.url.includes('/companies/'))).toBe(false);
    expect(mock.requests.some((request) => request.url.includes('api-keys'))).toBe(false);
    expect(mock.requests.some((request) => request.method === 'post')).toBe(false);
  });
});
