import { z } from 'zod';
import { apiClient } from '@/lib/api/client';
import { ApiError, toApiError } from '@/lib/api/errors';
import { fetchCsrfToken } from '@/lib/auth/service';

export const projectScopeHeader = 'X-Envai-Project-Id';

export type ResourceEnvelope = 'auto' | 'wrapped' | 'raw';

export type ResourceRequestBase = {
  path: string;
  projectId?: string;
  signal?: AbortSignal;
  envelope?: ResourceEnvelope;
};

export type ReadResourceArgs<Schema extends z.ZodType> = ResourceRequestBase & {
  schema: Schema;
  params?: Record<string, string | number>;
};

export type MutateResourceMethod = 'post' | 'put' | 'patch' | 'delete';

export type MutateResourceArgs<Schema extends z.ZodType> = ResourceRequestBase & {
  method: MutateResourceMethod;
  schema: Schema;
  body?: unknown;
  expectedStatus?: number;
};

export type LaravelPageMeta = {
  current_page: number;
  last_page: number;
  per_page: number;
  total: number;
};

export type LaravelPage<Item> = {
  data: Item[];
  meta: LaravelPageMeta;
};

export function laravelPageSchema<Item extends z.ZodType>(item: Item) {
  return z.object({
    data: z.array(item),
    meta: z.object({
      current_page: z.number(),
      last_page: z.number(),
      per_page: z.number(),
      total: z.number(),
    }),
  });
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null;
}

function isEmptyPayload(payload: unknown): boolean {
  return payload === null || payload === undefined || payload === '';
}

function parsePayload<Schema extends z.ZodType>(
  payload: unknown,
  schema: Schema,
  envelope: ResourceEnvelope,
): z.infer<Schema> {
  if (isEmptyPayload(payload)) {
    return schema.parse(undefined);
  }
  if (envelope === 'raw') {
    return schema.parse(payload);
  }
  const wrapped = isRecord(payload) && 'data' in payload ? payload.data : undefined;
  if (envelope === 'wrapped') {
    return schema.parse(wrapped);
  }
  const wrappedResult = schema.safeParse(wrapped);
  if (wrappedResult.success) {
    return wrappedResult.data;
  }
  return schema.parse(payload);
}

function scopeHeaders(projectId?: string): Record<string, string> {
  return projectId === undefined ? {} : { [projectScopeHeader]: projectId };
}

export async function readResource<Schema extends z.ZodType>(
  args: ReadResourceArgs<Schema>,
): Promise<z.infer<Schema>> {
  try {
    const response = await apiClient.get(args.path, {
      signal: args.signal,
      params: args.params,
      headers: scopeHeaders(args.projectId),
    });
    return parsePayload(response.data, args.schema, args.envelope ?? 'auto');
  } catch (error) {
    throw toApiError(error);
  }
}

export async function mutateResource<Schema extends z.ZodType>(
  args: MutateResourceArgs<Schema>,
): Promise<z.infer<Schema>> {
  try {
    const csrfToken = await fetchCsrfToken();
    const response = await apiClient.request({
      method: args.method,
      url: args.path,
      data: args.body,
      signal: args.signal,
      headers: { ...scopeHeaders(args.projectId), 'X-CSRF-TOKEN': csrfToken },
    });
    if (args.expectedStatus !== undefined && response.status !== args.expectedStatus) {
      throw new ApiError('server', response.status);
    }
    return parsePayload(response.data, args.schema, args.envelope ?? 'auto');
  } catch (error) {
    throw toApiError(error);
  }
}
