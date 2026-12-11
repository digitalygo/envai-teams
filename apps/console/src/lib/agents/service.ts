import { z } from 'zod';
import { mutateResource, readResource } from '@/lib/api/request';
import { managementQueryKey, type TenancyScope } from '@/lib/tenancy/query-keys';
import {
  agentSchema,
  modelCatalogSchema,
  projectToolSchema,
  type Agent,
  type ModelCatalog,
  type ProjectTool,
} from './schemas';

export function agentsQueryKey(scope: TenancyScope) {
  return managementQueryKey(scope, 'agents');
}

export function agentQueryKey(scope: TenancyScope, agentId: string) {
  return managementQueryKey(scope, 'agents', agentId);
}

export function agentModelsQueryKey(scope: TenancyScope) {
  return managementQueryKey(scope, 'models');
}

export function clientToolsQueryKey(scope: TenancyScope) {
  return managementQueryKey(scope, 'tools');
}

const agentListSchema = z.array(agentSchema);

const deletedResourceSchema = z.undefined();

const clientToolsPageSchema = z.object({ data: z.array(projectToolSchema) });

export function listAgents(args: { projectId: string; signal?: AbortSignal }): Promise<Agent[]> {
  return readResource({
    path: '/agents',
    projectId: args.projectId,
    signal: args.signal,
    schema: agentListSchema,
    envelope: 'wrapped',
  });
}

export function getAgent(args: {
  projectId: string;
  agentId: string;
  signal?: AbortSignal;
}): Promise<Agent> {
  return readResource({
    path: `/agents/${encodeURIComponent(args.agentId)}`,
    projectId: args.projectId,
    signal: args.signal,
    schema: agentSchema,
    envelope: 'wrapped',
  });
}

export function createAgent(args: { projectId: string; body: unknown }): Promise<Agent> {
  return mutateResource({
    method: 'post',
    path: '/agents',
    projectId: args.projectId,
    body: args.body,
    schema: agentSchema,
    envelope: 'wrapped',
  });
}

export function updateAgent(args: {
  projectId: string;
  agentId: string;
  body: unknown;
}): Promise<Agent> {
  return mutateResource({
    method: 'put',
    path: `/agents/${encodeURIComponent(args.agentId)}`,
    projectId: args.projectId,
    body: args.body,
    schema: agentSchema,
    envelope: 'wrapped',
  });
}

export async function deleteAgent(args: { projectId: string; agentId: string }): Promise<void> {
  await mutateResource({
    method: 'delete',
    path: `/agents/${encodeURIComponent(args.agentId)}`,
    projectId: args.projectId,
    schema: deletedResourceSchema,
  });
}

export function listLlmModels(args: {
  projectId: string;
  signal?: AbortSignal;
}): Promise<ModelCatalog> {
  return readResource({
    path: '/models',
    projectId: args.projectId,
    signal: args.signal,
    schema: modelCatalogSchema,
    envelope: 'raw',
  });
}

export async function listClientTools(args: {
  projectId: string;
  signal?: AbortSignal;
}): Promise<ProjectTool[]> {
  const page = await readResource({
    path: '/tools',
    projectId: args.projectId,
    signal: args.signal,
    schema: clientToolsPageSchema,
    envelope: 'raw',
  });
  return page.data;
}
