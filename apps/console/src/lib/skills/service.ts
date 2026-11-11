import { z } from 'zod';
import { mutateResource, readResource } from '@/lib/api/request';
import { managementQueryKey, type TenancyScope } from '@/lib/tenancy/query-keys';
import { projectSkillListSchema, projectSkillSchema, type ProjectSkill } from './schemas';
import type { ProjectSkillCreatePayload, ProjectSkillUpdatePayload } from './form-state';

export function projectSkillsQueryKey(scope: TenancyScope) {
  return managementQueryKey(scope, 'project-skills');
}

export function projectSkillQueryKey(scope: TenancyScope, skillId: string) {
  return managementQueryKey(scope, 'project-skills', skillId);
}

const deletedResourceSchema = z.undefined();

function projectSkillsPath(projectId: string): string {
  return `/projects/${encodeURIComponent(projectId)}/skills`;
}

export function listProjectSkills(args: {
  projectId: string;
  signal?: AbortSignal;
}): Promise<ProjectSkill[]> {
  return readResource({
    path: projectSkillsPath(args.projectId),
    projectId: args.projectId,
    signal: args.signal,
    schema: projectSkillListSchema,
    envelope: 'wrapped',
  });
}

export function getProjectSkill(args: {
  projectId: string;
  skillId: string;
  signal?: AbortSignal;
}): Promise<ProjectSkill> {
  return readResource({
    path: `${projectSkillsPath(args.projectId)}/${encodeURIComponent(args.skillId)}`,
    projectId: args.projectId,
    signal: args.signal,
    schema: projectSkillSchema,
    envelope: 'wrapped',
  });
}

export function createProjectSkill(args: {
  projectId: string;
  body: ProjectSkillCreatePayload;
}): Promise<ProjectSkill> {
  return mutateResource({
    method: 'post',
    path: projectSkillsPath(args.projectId),
    projectId: args.projectId,
    body: args.body,
    schema: projectSkillSchema,
    envelope: 'wrapped',
    expectedStatus: 201,
  });
}

export function updateProjectSkill(args: {
  projectId: string;
  skillId: string;
  body: ProjectSkillUpdatePayload;
}): Promise<ProjectSkill> {
  return mutateResource({
    method: 'put',
    path: `${projectSkillsPath(args.projectId)}/${encodeURIComponent(args.skillId)}`,
    projectId: args.projectId,
    body: args.body,
    schema: projectSkillSchema,
    envelope: 'wrapped',
    expectedStatus: 200,
  });
}

export async function deleteProjectSkill(args: {
  projectId: string;
  skillId: string;
}): Promise<void> {
  await mutateResource({
    method: 'delete',
    path: `${projectSkillsPath(args.projectId)}/${encodeURIComponent(args.skillId)}`,
    projectId: args.projectId,
    schema: deletedResourceSchema,
    expectedStatus: 204,
  });
}
