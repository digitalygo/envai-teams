import type { QueryKey } from '@tanstack/react-query';
import { ApiError } from '@/lib/api/errors';
import { readResource } from '@/lib/api/request';
import { imageFiltersToApiParams, type ImageHistoryFilters } from '@/lib/images/filters';
import {
  imageGenerationStatusRecordSchema,
  imageHistoryPageSchema,
  imageHistoryRowSchema,
  modelCatalogListSchema,
  type ImageGenerationStatusRecord,
  type ImageHistoryPage,
  type ImageHistoryRow,
  type ModelCatalogEntry,
} from '@/lib/images/schemas';
import { managementQueryKey, type TenancyScope } from '@/lib/tenancy/query-keys';

export const allowedArtifactMimeTypes = new Set([
  'image/png',
  'image/jpeg',
  'image/webp',
  'image/svg+xml',
  'image/gif',
]);

export function imagesListQueryKey(
  scope: TenancyScope,
  filters: ImageHistoryFilters,
  cursor: string | null,
): QueryKey {
  return managementQueryKey(
    scope,
    'images',
    'list',
    filters.status,
    filters.model,
    filters.createdAfter,
    filters.createdBefore,
    cursor ?? '',
  );
}

export function imageHistoryDetailQueryKey(scope: TenancyScope, recordId: string): QueryKey {
  return managementQueryKey(scope, 'images', 'history', recordId);
}

export function imageStatusDetailQueryKey(scope: TenancyScope, recordId: string): QueryKey {
  return managementQueryKey(scope, 'images', 'status', recordId);
}

export function imageModelsQueryKey(scope: TenancyScope): QueryKey {
  return managementQueryKey(scope, 'images', 'models');
}

export async function listImageGenerations(
  scope: TenancyScope,
  filters: ImageHistoryFilters,
  cursor: string | null,
  signal?: AbortSignal,
): Promise<ImageHistoryPage> {
  return readResource({
    path: '/images/generations',
    projectId: scope.projectId,
    params: imageFiltersToApiParams(filters, cursor),
    schema: imageHistoryPageSchema,
    envelope: 'raw',
    signal,
  });
}

export async function getImageHistoryRecord(
  scope: TenancyScope,
  recordId: string,
  signal?: AbortSignal,
): Promise<ImageHistoryRow> {
  return readResource({
    path: `/images/history/${encodeURIComponent(recordId)}`,
    projectId: scope.projectId,
    schema: imageHistoryRowSchema,
    envelope: 'wrapped',
    signal,
  });
}

export async function getImageGenerationStatus(
  scope: TenancyScope,
  recordId: string,
  signal?: AbortSignal,
): Promise<ImageGenerationStatusRecord> {
  return readResource({
    path: `/images/generations/${encodeURIComponent(recordId)}`,
    projectId: scope.projectId,
    params: { require_encryption: '1' },
    schema: imageGenerationStatusRecordSchema,
    envelope: 'wrapped',
    signal,
  });
}

export async function listImageModels(
  scope: TenancyScope,
  signal?: AbortSignal,
): Promise<ModelCatalogEntry[]> {
  return readResource({
    path: '/images/models',
    projectId: scope.projectId,
    schema: modelCatalogListSchema,
    envelope: 'wrapped',
    signal,
  });
}

export function validateArtifactDownloadUrl(
  downloadUrl: string | null | undefined,
  origin?: string,
): string | null {
  if (typeof downloadUrl !== 'string' || downloadUrl.trim() === '') {
    return null;
  }
  const baseOrigin = origin ?? (typeof window !== 'undefined' ? window.location.origin : '');
  if (baseOrigin === '') {
    return null;
  }
  try {
    const parsed = new URL(downloadUrl, baseOrigin);
    if (parsed.origin !== baseOrigin) {
      return null;
    }
    if (parsed.pathname !== '/api/v1/artifacts/download') {
      return null;
    }
    const generation = parsed.searchParams.get('generation');
    const artifact = parsed.searchParams.get('artifact');
    const signature = parsed.searchParams.get('signature');
    if (
      generation === null ||
      generation === '' ||
      artifact === null ||
      artifact === '' ||
      signature === null ||
      signature === ''
    ) {
      return null;
    }
    return `${parsed.pathname}${parsed.search}`;
  } catch {
    return null;
  }
}

export function isDefinitiveAccessError(error: unknown): error is ApiError {
  return (
    error instanceof ApiError &&
    (error.kind === 'unauthenticated' || error.kind === 'forbidden' || error.kind === 'notFound')
  );
}

export class ArtifactFetchError extends Error {
  readonly reason: 'invalid_url' | 'not_found' | 'invalid_mime' | 'network';
  readonly status: number | null;

  constructor(
    reason: 'invalid_url' | 'not_found' | 'invalid_mime' | 'network',
    status: number | null = null,
  ) {
    super(reason);
    this.name = 'ArtifactFetchError';
    this.reason = reason;
    this.status = status;
  }
}

export async function fetchArtifactBlob(
  downloadUrl: string | null | undefined,
  signal?: AbortSignal,
  origin?: string,
): Promise<{ blob: Blob; mimeType: string }> {
  const safePath = validateArtifactDownloadUrl(downloadUrl, origin);
  if (safePath === null) {
    throw new ArtifactFetchError('invalid_url');
  }
  let response: Response;
  try {
    response = await fetch(safePath, {
      method: 'GET',
      credentials: 'same-origin',
      cache: 'no-store',
      redirect: 'error',
      referrerPolicy: 'no-referrer',
      signal,
    });
  } catch {
    throw new ArtifactFetchError('network');
  }
  if (!response.ok) {
    if (response.status === 404) {
      throw new ArtifactFetchError('not_found', 404);
    }
    throw new ArtifactFetchError('network', response.status);
  }
  const rawType = response.headers.get('content-type') ?? '';
  const mimeType = rawType.split(';')[0]?.trim().toLowerCase() ?? '';
  if (!allowedArtifactMimeTypes.has(mimeType)) {
    throw new ArtifactFetchError('invalid_mime', response.status);
  }
  const blob = await response.blob();
  const effectiveType =
    blob.type !== '' ? (blob.type.split(';')[0]?.trim().toLowerCase() ?? '') : mimeType;
  if (!allowedArtifactMimeTypes.has(effectiveType)) {
    throw new ArtifactFetchError('invalid_mime', response.status);
  }
  return { blob, mimeType: effectiveType };
}
