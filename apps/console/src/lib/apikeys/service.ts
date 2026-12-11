import { z } from 'zod';
import { ApiError } from '@/lib/api/errors';
import { mutateResource, readResource } from '@/lib/api/request';
import { managementQueryKey, type TenancyScope } from '@/lib/tenancy/query-keys';
import {
  apiKeyCreatedSchema,
  apiKeyMetadataSchema,
  type ApiKeyCreateBody,
  type ApiKeyMetadata,
} from './schemas';

export function apiKeysQueryKey(scope: TenancyScope) {
  return managementQueryKey(scope, 'api-keys');
}

const apiKeyListSchema = z.array(apiKeyMetadataSchema);

const revokedResourceSchema = z.undefined();

export async function listApiKeys(args: {
  projectId: string;
  signal?: AbortSignal;
}): Promise<ApiKeyMetadata[]> {
  const items = await readResource({
    path: '/api-keys',
    projectId: args.projectId,
    signal: args.signal,
    schema: apiKeyListSchema,
    envelope: 'wrapped',
  });
  if (items.some((item) => item.project_id !== args.projectId)) {
    throw new ApiError('server');
  }
  return items;
}

export async function createApiKey(args: {
  projectId: string;
  body: ApiKeyCreateBody;
  onToken: (token: string) => void;
}): Promise<ApiKeyMetadata> {
  const created = await mutateResource({
    method: 'post',
    path: '/api-keys',
    projectId: args.projectId,
    body: args.body,
    schema: apiKeyCreatedSchema,
    envelope: 'wrapped',
  });
  if (created.project_id !== args.projectId) {
    throw new ApiError('server');
  }
  const { token, ...metadata } = created;
  args.onToken(token);
  return metadata;
}

export async function revokeApiKey(args: { projectId: string; keyId: string }): Promise<void> {
  await mutateResource({
    method: 'delete',
    path: `/api-keys/${encodeURIComponent(args.keyId)}`,
    projectId: args.projectId,
    schema: revokedResourceSchema,
    expectedStatus: 204,
  });
}
