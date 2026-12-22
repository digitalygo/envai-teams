'use client';

import { useEffect, useRef, useState } from 'react';
import { useTranslations } from 'next-intl';
import { ResourceState } from '@/components/resource-state';
import { ApiError } from '@/lib/api/errors';
import { isMediaExpired, type ImageDisplayStatus } from '@/lib/images/filters';
import type { ImageResultFile } from '@/lib/images/schemas';
import { ArtifactFetchError, fetchArtifactBlob } from '@/lib/images/service';
import { rasterizeSvgBlobToPng, SvgRasterizeError } from '@/lib/images/svg-rasterize';

type LoadedArtifact = {
  artifactId: string;
  objectUrl: string;
  mimeType: string;
  size: number;
};

type PreviewState =
  | { kind: 'idle' }
  | { kind: 'loading' }
  | { kind: 'ready'; items: LoadedArtifact[] }
  | { kind: 'not_found' }
  | { kind: 'expired' }
  | { kind: 'error' };

type ImageArtifactPreviewProps = {
  generationId: string;
  status: ImageDisplayStatus;
  expiresAt: string;
  files?: readonly ImageResultFile[];
  statusLoading: boolean;
  statusError: ApiError | null;
  onRetryStatus?: () => void;
  scopeKey: string;
  expired: boolean;
};

export function ImageArtifactPreview({
  generationId,
  status,
  expiresAt,
  files,
  statusLoading,
  statusError,
  onRetryStatus,
  scopeKey,
  expired,
}: ImageArtifactPreviewProps) {
  const t = useTranslations('images');
  const [preview, setPreview] = useState<{ contextKey: string; state: PreviewState }>({
    contextKey: '',
    state: { kind: 'idle' },
  });
  const [reloadCounter, setReloadCounter] = useState(0);
  const objectUrlsRef = useRef<string[]>([]);
  const activeContextRef = useRef('');

  function revokeAll() {
    for (const url of objectUrlsRef.current) {
      URL.revokeObjectURL(url);
    }
    objectUrlsRef.current = [];
  }

  const filesKey = (files ?? [])
    .map((file) => `${file.artifact_id}:${file.download_url ?? ''}`)
    .join('|');
  const statusStateKey = statusError !== null ? 'status_error' : 'status_ok';
  const contextKey = `${scopeKey}:${generationId}:${expired ? 'expired' : 'live'}:${statusStateKey}:${filesKey}:${reloadCounter}`;

  useEffect(() => {
    activeContextRef.current = contextKey;
    revokeAll();

    if (
      expired ||
      statusError !== null ||
      isMediaExpired(expiresAt) ||
      status === 'expired_without_result'
    ) {
      return () => {
        revokeAll();
      };
    }

    if (files === undefined || files.length === 0) {
      return () => {
        revokeAll();
      };
    }

    const controller = new AbortController();

    const refuseAsExpired = () => {
      revokeAll();
      if (controller.signal.aborted || activeContextRef.current !== contextKey) {
        return;
      }
      setPreview({ contextKey, state: { kind: 'expired' } });
    };

    void (async () => {
      setPreview({ contextKey, state: { kind: 'loading' } });
      try {
        const loaded: LoadedArtifact[] = [];
        for (const file of files) {
          if (controller.signal.aborted || activeContextRef.current !== contextKey) {
            return;
          }
          if (isMediaExpired(expiresAt)) {
            refuseAsExpired();
            return;
          }
          const { blob, mimeType } = await fetchArtifactBlob(file.download_url, controller.signal);
          if (controller.signal.aborted || activeContextRef.current !== contextKey) {
            return;
          }
          if (isMediaExpired(expiresAt)) {
            refuseAsExpired();
            return;
          }
          let previewBlob = blob;
          let previewMimeType = mimeType;
          if (mimeType === 'image/svg+xml') {
            previewBlob = await rasterizeSvgBlobToPng(blob, controller.signal);
            previewMimeType = 'image/png';
          }
          if (controller.signal.aborted || activeContextRef.current !== contextKey) {
            return;
          }
          if (isMediaExpired(expiresAt)) {
            refuseAsExpired();
            return;
          }
          const objectUrl = URL.createObjectURL(previewBlob);
          objectUrlsRef.current.push(objectUrl);
          loaded.push({
            artifactId: file.artifact_id,
            objectUrl,
            mimeType: previewMimeType,
            size: file.size,
          });
        }
        if (controller.signal.aborted || activeContextRef.current !== contextKey) {
          revokeAll();
          return;
        }
        if (isMediaExpired(expiresAt)) {
          refuseAsExpired();
          return;
        }
        setPreview({ contextKey, state: { kind: 'ready', items: loaded } });
      } catch (err) {
        revokeAll();
        if (controller.signal.aborted || activeContextRef.current !== contextKey) {
          return;
        }
        if (isMediaExpired(expiresAt)) {
          setPreview({ contextKey, state: { kind: 'expired' } });
          return;
        }
        if (
          (err instanceof ArtifactFetchError && err.reason === 'not_found') ||
          err instanceof SvgRasterizeError
        ) {
          setPreview({ contextKey, state: { kind: 'not_found' } });
          return;
        }
        setPreview({ contextKey, state: { kind: 'error' } });
      }
    })();

    return () => {
      controller.abort();
      revokeAll();
    };
  }, [contextKey, expired, expiresAt, files, status, statusError]);

  const activePreview: PreviewState =
    preview.contextKey === contextKey ? preview.state : { kind: 'idle' };

  if (status === 'expired_without_result') {
    return (
      <ResourceState
        variant="empty"
        title={t('details.previewExpiredWithoutResult')}
        description={t('details.previewExpiredWithoutResultDescription')}
        compact
      />
    );
  }

  if (expired) {
    return (
      <ResourceState
        variant="empty"
        title={t('details.previewExpired')}
        description={t('details.previewExpiredDescription')}
        compact
      />
    );
  }

  if (activePreview.kind === 'expired') {
    return (
      <ResourceState
        variant="empty"
        title={t('details.previewExpired')}
        description={t('details.previewExpiredDescription')}
        compact
      />
    );
  }

  if (statusLoading && (files === undefined || files.length === 0)) {
    return <ResourceState variant="loading" title={t('details.previewLoading')} compact />;
  }

  if (statusError !== null) {
    if (statusError.kind === 'notFound') {
      return (
        <ResourceState
          variant="empty"
          title={t('details.previewUnavailable')}
          description={t('details.previewUnavailableDescription')}
          compact
        />
      );
    }
    return (
      <ResourceState
        variant="error"
        title={t('details.previewError')}
        description={t('details.previewUnavailableDescription')}
        action={
          onRetryStatus === undefined
            ? undefined
            : { label: t('details.retryPreview'), onClick: onRetryStatus }
        }
        compact
      />
    );
  }

  if (
    status === 'accepted' ||
    status === 'submitted' ||
    status === 'queued' ||
    status === 'processing'
  ) {
    return <ResourceState variant="loading" title={t('details.previewInProgress')} compact />;
  }

  if (status === 'failed') {
    return <ResourceState variant="error" title={t('details.previewFailed')} compact />;
  }

  if (status === 'cancelled') {
    return <ResourceState variant="empty" title={t('details.previewCancelled')} compact />;
  }

  if (files === undefined || files.length === 0) {
    return <ResourceState variant="empty" title={t('details.previewNoFiles')} compact />;
  }

  if (activePreview.kind === 'loading' || activePreview.kind === 'idle') {
    return <ResourceState variant="loading" title={t('details.previewLoading')} compact />;
  }

  if (activePreview.kind === 'not_found') {
    return (
      <ResourceState
        variant="empty"
        title={t('details.previewUnavailable')}
        description={t('details.previewUnavailableDescription')}
        compact
      />
    );
  }

  if (activePreview.kind === 'error') {
    return (
      <ResourceState
        variant="error"
        title={t('details.previewError')}
        action={{
          label: t('details.retryPreview'),
          onClick: () => setReloadCounter((count) => count + 1),
        }}
        compact
      />
    );
  }

  return (
    <div className="grid gap-4">
      {activePreview.items.map((item, idx) => (
        <figure
          key={item.artifactId}
          className="overflow-hidden rounded-xl border border-border bg-surface p-2"
        >
          <img
            src={item.objectUrl}
            alt={t('details.artifactAlt', { index: idx + 1, id: generationId })}
            className="max-h-[28rem] w-full rounded-lg object-contain outline outline-1 outline-black/10 dark:outline-white/10"
          />
          <figcaption className="mt-2 flex items-center justify-between gap-2 px-1 text-xs text-ink-muted">
            <span className="truncate font-mono">{item.artifactId}</span>
            <span className="tabular-nums">{item.mimeType}</span>
          </figcaption>
        </figure>
      ))}
    </div>
  );
}
