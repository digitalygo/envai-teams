import type { QueryClient, QueryKey } from '@tanstack/react-query';
import { ApiError } from '@/lib/api/errors';
import { mutateResource, readResource } from '@/lib/api/request';
import { projectSpendLimitQueryKey } from '@/lib/billing/service';
import {
  clearManagementCache,
  managementQueryKey,
  projectListQueryKey,
  type TenancyScope,
} from '@/lib/tenancy/query-keys';
import type { Project } from '@/lib/tenancy/schemas';
import {
  projectCleanupSchema,
  projectResourceSchema,
  type ProjectCleanup,
  type ProjectResource,
} from './schemas';

export type { ProjectCleanup, ProjectResource };

export type ProjectMetadataUpdate = {
  name: string;
  description: string | null;
};

function requireIdentifier(value: string): string {
  const trimmed = value.trim();
  if (trimmed === '') {
    throw new ApiError('notFound');
  }
  return trimmed;
}

function normalizeScope(scope: TenancyScope): TenancyScope {
  return {
    companyId: requireIdentifier(scope.companyId),
    projectId: requireIdentifier(scope.projectId),
  };
}

function assertProjectIdentity(project: ProjectResource, scope: TenancyScope): void {
  if (project.id !== scope.projectId || project.company_id !== scope.companyId) {
    throw new ApiError('server');
  }
}

export function projectMetadataQueryKey(scope: TenancyScope): QueryKey {
  return managementQueryKey(
    { companyId: scope.companyId, projectId: scope.projectId },
    'project-settings',
    'metadata',
  );
}

export async function getProjectMetadata(args: {
  scope: TenancyScope;
  signal?: AbortSignal;
}): Promise<ProjectResource> {
  const scope = normalizeScope(args.scope);
  const project = await readResource({
    path: `/projects/${encodeURIComponent(scope.projectId)}`,
    schema: projectResourceSchema,
    envelope: 'wrapped',
    signal: args.signal,
  });
  assertProjectIdentity(project, scope);
  return project;
}

export async function updateProjectMetadata(args: {
  scope: TenancyScope;
  update: ProjectMetadataUpdate;
}): Promise<ProjectResource> {
  const scope = normalizeScope(args.scope);
  const project = await mutateResource({
    method: 'put',
    path: `/projects/${encodeURIComponent(scope.projectId)}`,
    body: { name: args.update.name, description: args.update.description },
    schema: projectResourceSchema,
    envelope: 'wrapped',
    expectedStatus: 200,
  });
  assertProjectIdentity(project, scope);
  return project;
}

export async function deleteProject(args: { scope: TenancyScope }): Promise<ProjectCleanup> {
  const scope = normalizeScope(args.scope);
  const result = await mutateResource({
    method: 'delete',
    path: `/projects/${encodeURIComponent(scope.projectId)}`,
    schema: projectCleanupSchema,
    envelope: 'wrapped',
    expectedStatus: 200,
  });
  if (result.resource_type !== 'project' || result.resource_id !== scope.projectId) {
    throw new ApiError('server');
  }
  return result;
}

export function patchProjectMetadataCache(
  queryClient: QueryClient,
  scope: TenancyScope,
  project: ProjectResource,
): void {
  queryClient.setQueryData(projectMetadataQueryKey(scope), project);
  queryClient.setQueryData<Project[]>(projectListQueryKey(scope.companyId), (rows) =>
    rows?.map((row) =>
      row.id === project.id
        ? {
            ...row,
            name: project.name,
            description: project.description ?? null,
            updated_at: project.updated_at,
          }
        : row,
    ),
  );
}

export async function reconcileDeletedProject(
  queryClient: QueryClient,
  scope: TenancyScope,
  userId: string,
): Promise<void> {
  queryClient.setQueryData<Project[]>(projectListQueryKey(scope.companyId), (rows) =>
    rows?.filter((row) => row.id !== scope.projectId),
  );
  queryClient.removeQueries({
    queryKey: projectSpendLimitQueryKey({ companyId: scope.companyId, userId }, scope.projectId),
  });
  await clearManagementCache(queryClient, { scope });
}
