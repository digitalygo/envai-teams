import { z } from 'zod';
import { apiClient } from '@/lib/api/client';
import { ApiError, toApiError } from '@/lib/api/errors';
import { projectScopeHeader, mutateResource, readResource } from '@/lib/api/request';
import { managementQueryKey, type TenancyScope } from '@/lib/tenancy/query-keys';
import { validateFilePath } from './paths';
import { workspaceFileSchema, type WorkspaceFile } from './schemas';

export function workspaceFilesQueryKey(scope: TenancyScope, workspaceId: string) {
  return managementQueryKey(scope, 'workspace', workspaceId, 'files');
}

export function workspaceFileQueryKey(scope: TenancyScope, workspaceId: string, path: string) {
  return [...workspaceFilesQueryKey(scope, workspaceId), path];
}

function assertFilePath(path: string, allowRoot: boolean): void {
  if (validateFilePath(path, allowRoot) !== null) {
    throw new ApiError('validation', 422);
  }
}

export async function readWorkspaceFile(args: {
  projectId: string;
  workspaceId: string;
  path: string;
  signal?: AbortSignal;
}): Promise<WorkspaceFile> {
  assertFilePath(args.path, true);
  return readResource({
    path: `/workspaces/${encodeURIComponent(args.workspaceId)}/files`,
    projectId: args.projectId,
    signal: args.signal,
    params: { path: args.path },
    schema: workspaceFileSchema,
    envelope: 'wrapped',
  });
}

export async function createWorkspaceFile(args: {
  projectId: string;
  workspaceId: string;
  path: string;
  content: string;
}): Promise<WorkspaceFile> {
  assertFilePath(args.path, false);
  return mutateResource({
    method: 'post',
    path: `/workspaces/${encodeURIComponent(args.workspaceId)}/files`,
    projectId: args.projectId,
    body: { path: args.path, content: args.content },
    schema: workspaceFileSchema,
    envelope: 'wrapped',
  });
}

export async function updateWorkspaceFile(args: {
  projectId: string;
  workspaceId: string;
  path: string;
  content: string;
}): Promise<WorkspaceFile> {
  assertFilePath(args.path, false);
  return mutateResource({
    method: 'put',
    path: `/workspaces/${encodeURIComponent(args.workspaceId)}/files`,
    projectId: args.projectId,
    body: { path: args.path, content: args.content },
    schema: workspaceFileSchema,
    envelope: 'wrapped',
  });
}

export async function deleteWorkspaceFile(args: {
  projectId: string;
  workspaceId: string;
  path: string;
  recursive: boolean;
}): Promise<void> {
  assertFilePath(args.path, false);
  await mutateResource({
    method: 'delete',
    path: `/workspaces/${encodeURIComponent(args.workspaceId)}/files`,
    projectId: args.projectId,
    body: { path: args.path, ...(args.recursive ? { recursive: true } : {}) },
    schema: z.unknown(),
    envelope: 'raw',
  });
}

export async function downloadWorkspaceFile(args: {
  projectId: string;
  workspaceId: string;
  path: string;
}): Promise<Blob> {
  assertFilePath(args.path, false);
  try {
    const response = await apiClient.get<Blob>(
      `/workspaces/${encodeURIComponent(args.workspaceId)}/files/download`,
      {
        params: { path: args.path },
        responseType: 'blob',
        headers: { [projectScopeHeader]: args.projectId },
      },
    );
    return response.data;
  } catch (error) {
    throw toApiError(error);
  }
}
