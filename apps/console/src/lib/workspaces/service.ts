import { managementQueryKey, type TenancyScope } from '@/lib/tenancy/query-keys';
import { mutateResource, readResource } from '@/lib/api/request';
import { workspaceListSchema, workspaceSchema, type Workspace } from './schemas';

export function workspacesQueryKey(scope: TenancyScope) {
  return managementQueryKey(scope, 'workspaces');
}

export function listWorkspaces(args: {
  projectId: string;
  signal?: AbortSignal;
}): Promise<Workspace[]> {
  return readResource({
    path: '/workspaces',
    projectId: args.projectId,
    signal: args.signal,
    schema: workspaceListSchema,
    envelope: 'wrapped',
  });
}

export function getWorkspace(args: {
  projectId: string;
  workspaceId: string;
  signal?: AbortSignal;
}): Promise<Workspace> {
  return readResource({
    path: `/workspaces/${encodeURIComponent(args.workspaceId)}`,
    projectId: args.projectId,
    signal: args.signal,
    schema: workspaceSchema,
    envelope: 'wrapped',
  });
}

export function createWorkspace(args: {
  projectId: string;
  name: string;
  metadata?: Record<string, unknown>;
}): Promise<Workspace> {
  return mutateResource({
    method: 'post',
    path: '/workspaces',
    projectId: args.projectId,
    body: {
      name: args.name,
      ...(args.metadata === undefined ? {} : { metadata: args.metadata }),
    },
    schema: workspaceSchema,
    envelope: 'wrapped',
  });
}

export function updateWorkspace(args: {
  projectId: string;
  workspaceId: string;
  name: string;
  metadata?: Record<string, unknown>;
}): Promise<Workspace> {
  return mutateResource({
    method: 'put',
    path: `/workspaces/${encodeURIComponent(args.workspaceId)}`,
    projectId: args.projectId,
    body: {
      name: args.name,
      ...(args.metadata === undefined ? {} : { metadata: args.metadata }),
    },
    schema: workspaceSchema,
    envelope: 'wrapped',
  });
}
