'use client';

import { useQuery, useQueryClient } from '@tanstack/react-query';
import { ChevronLeft, ChevronRight, Clock3, Coins, Cpu, X } from 'lucide-react';
import { useTranslations } from 'next-intl';
import Link from 'next/link';
import { useEffect, useId, useMemo, useRef, useState } from 'react';
import { ImageArtifactPreview } from '@/components/images/image-artifact-preview';
import { ImagesStatusBadge } from '@/components/images/images-status-badge';
import { ResourceErrorState, ResourceState } from '@/components/resource-state';
import { Button } from '@/components/ui/button';
import { ApiError } from '@/lib/api/errors';
import { formatUtcDateTime } from '@/lib/format-date';
import {
  beginCostRequestEpoch,
  isGenerationCostSuppressed,
  reconcileHistoryRowCost,
  suppressGenerationCost,
  useCostGuardVersion,
} from '@/lib/images/cost-guard';
import {
  buildLiveResultJson,
  buildPersistentSummaryJson,
  displayStatusForRow,
  formatDurationMs,
  formatHistoryCost,
  isMediaExpired,
} from '@/lib/images/filters';
import type { ImageGenerationStatusRecord, ImageHistoryRow } from '@/lib/images/schemas';
import {
  getImageGenerationStatus,
  getImageHistoryRecord,
  imageHistoryDetailQueryKey,
  imageStatusDetailQueryKey,
  isDefinitiveAccessError,
} from '@/lib/images/service';
import { guardNavigationClick } from '@/lib/tenancy/navigation-guard';
import { useProjectContext } from '@/lib/tenancy/project-context';
import type { TenancyScope } from '@/lib/tenancy/query-keys';
import { cn } from '@/lib/cn';

type DetailTab = 'preview' | 'json';

type DetailRow = readonly [string, string | null];

function SummaryGroup({ title, rows }: { title: string; rows: readonly DetailRow[] }) {
  const titleId = useId();
  return (
    <section aria-labelledby={titleId} className="border-t border-border pt-5">
      <h3 id={titleId} className="mb-4 text-sm font-semibold">
        {title}
      </h3>
      <dl className="space-y-3">
        {rows.map(([label, value]) => (
          <div
            key={label}
            className="grid min-w-0 grid-cols-[minmax(0,2fr)_minmax(0,3fr)] gap-4 text-sm"
          >
            <dt className="text-ink-muted">{label}</dt>
            <dd className="min-w-0 break-all font-mono text-xs leading-5 tabular-nums">
              {value ?? '—'}
            </dd>
          </div>
        ))}
      </dl>
    </section>
  );
}

export function ImageGenerationDetails({
  scope,
  row,
  opener,
  onClose,
  onHistoryAccessDenied,
  index,
  total,
  onPrevious,
  onNext,
}: {
  scope: TenancyScope;
  row: ImageHistoryRow;
  opener: HTMLElement | null;
  onClose: () => void;
  onHistoryAccessDenied?: (generationId: string, error: ApiError) => void;
  index: number;
  total: number;
  onPrevious: () => void;
  onNext: () => void;
}) {
  const t = useTranslations('images');
  const queryClient = useQueryClient();
  const { hrefFor } = useProjectContext();
  const dialogRef = useRef<HTMLDialogElement>(null);
  const closeRef = useRef<HTMLButtonElement>(null);
  const titleId = useId();
  const descriptionId = useId();
  const [activeTab, setActiveTab] = useState<DetailTab>('preview');
  const [nowMs, setNowMs] = useState(() => Date.now());
  const detailContextKey = `${scope.companyId}:${scope.projectId}:${row.id}`;
  const [blockedHistory, setBlockedHistory] = useState<{
    contextKey: string;
    error: ApiError;
  } | null>(null);
  const [blockedStatus, setBlockedStatus] = useState<{
    contextKey: string;
    error: ApiError;
  } | null>(null);
  const [confirmedHistoryContext, setConfirmedHistoryContext] = useState<string | null>(null);
  const [confirmedStatus, setConfirmedStatus] = useState<{
    contextKey: string;
    targetId: string;
    record: ImageGenerationStatusRecord;
  } | null>(null);
  const activeDetailContextRef = useRef(detailContextKey);
  const historyEpochRef = useRef(0);
  const deniedHistoryEpochRef = useRef(0);
  const statusEpochRef = useRef(0);
  const deniedStatusEpochRef = useRef(0);
  useCostGuardVersion(queryClient);

  useEffect(() => {
    activeDetailContextRef.current = detailContextKey;
  }, [detailContextKey]);

  const activeBlockedHistory =
    blockedHistory?.contextKey === detailContextKey ? blockedHistory.error : null;
  const activeBlockedStatus =
    blockedStatus?.contextKey === detailContextKey ? blockedStatus.error : null;

  const historyQuery = useQuery<ImageHistoryRow, ApiError>({
    queryKey: imageHistoryDetailQueryKey(scope, row.id),
    queryFn: async ({ signal }) => {
      const requestEpoch = ++historyEpochRef.current;
      const costRequestEpoch = beginCostRequestEpoch(queryClient);
      const requestContext = detailContextKey;
      try {
        const record = await getImageHistoryRecord(scope, row.id, signal);
        const arrivalMs = Date.now();
        if (
          signal.aborted ||
          requestContext !== activeDetailContextRef.current ||
          deniedHistoryEpochRef.current >= requestEpoch
        ) {
          throw new Error(signal.aborted ? 'aborted_history_reply' : 'stale_history_reply');
        }
        setNowMs(arrivalMs);
        setBlockedHistory((prev) => (prev?.contextKey === requestContext ? null : prev));
        setConfirmedHistoryContext(requestContext);
        return reconcileHistoryRowCost(queryClient, scope, record, costRequestEpoch, arrivalMs);
      } catch (err) {
        if (isDefinitiveAccessError(err)) {
          deniedHistoryEpochRef.current = Math.max(deniedHistoryEpochRef.current, requestEpoch);
          setBlockedHistory({ contextKey: requestContext, error: err });
          setConfirmedHistoryContext((prev) => (prev === requestContext ? null : prev));
          setConfirmedStatus((prev) => (prev?.contextKey === requestContext ? null : prev));
          onHistoryAccessDenied?.(row.id, err);
        }
        throw err;
      }
    },
    enabled: activeBlockedHistory === null,
    staleTime: 0,
  });

  const historyAccessError =
    activeBlockedHistory ??
    (historyQuery.isError && isDefinitiveAccessError(historyQuery.error)
      ? historyQuery.error
      : null);

  const hasFreshHistory =
    historyAccessError === null &&
    confirmedHistoryContext === detailContextKey &&
    historyQuery.isSuccess &&
    !historyQuery.isError &&
    historyQuery.data !== undefined;

  const activeRow = hasFreshHistory ? historyQuery.data : null;
  const expired = activeRow !== null ? isMediaExpired(activeRow.expires_at, nowMs) : false;
  const displayStatus = activeRow !== null ? displayStatusForRow(activeRow, nowMs) : null;

  const statusQuery = useQuery({
    queryKey: imageStatusDetailQueryKey(scope, activeRow?.id ?? row.id),
    queryFn: async ({ signal }) => {
      const targetId = activeRow?.id ?? row.id;
      const requestEpoch = ++statusEpochRef.current;
      const requestContext = detailContextKey;
      try {
        const record = await getImageGenerationStatus(scope, targetId, signal);
        const arrivalMs = Date.now();
        if (
          signal.aborted ||
          requestContext !== activeDetailContextRef.current ||
          deniedStatusEpochRef.current >= requestEpoch ||
          record.id !== targetId
        ) {
          throw new Error(signal.aborted ? 'aborted_status_reply' : 'stale_status_reply');
        }
        setNowMs(arrivalMs);
        if (
          isMediaExpired(record.expires_at, arrivalMs) ||
          (activeRow !== null && isMediaExpired(activeRow.expires_at, arrivalMs))
        ) {
          throw new Error('post_deadline_status_reply');
        }
        setBlockedStatus((prev) => (prev?.contextKey === requestContext ? null : prev));
        setConfirmedStatus({ contextKey: requestContext, targetId, record });
        return record;
      } catch (err) {
        if (isDefinitiveAccessError(err)) {
          deniedStatusEpochRef.current = Math.max(deniedStatusEpochRef.current, requestEpoch);
          setBlockedStatus({ contextKey: requestContext, error: err });
          setConfirmedStatus((prev) =>
            prev?.contextKey === requestContext && prev.targetId === targetId ? null : prev,
          );
          suppressGenerationCost(queryClient, scope, targetId);
        }
        throw err;
      }
    },
    enabled:
      activeRow !== null &&
      !expired &&
      historyAccessError === null &&
      activeBlockedStatus === null &&
      hasFreshHistory,
    retry: false,
    staleTime: 0,
    gcTime: 0,
  });

  const statusAccessError =
    activeBlockedStatus ??
    (statusQuery.isError && isDefinitiveAccessError(statusQuery.error) ? statusQuery.error : null);
  const statusTargetId = activeRow?.id ?? row.id;
  const hasFreshStatus =
    confirmedStatus !== null &&
    confirmedStatus.contextKey === detailContextKey &&
    confirmedStatus.targetId === statusTargetId;
  const liveStatusData =
    activeRow !== null &&
    !expired &&
    historyAccessError === null &&
    statusAccessError === null &&
    hasFreshStatus &&
    confirmedStatus !== null
      ? confirmedStatus.record
      : undefined;
  const isAwaitingFreshStatus =
    activeRow !== null &&
    !expired &&
    historyAccessError === null &&
    statusAccessError === null &&
    !hasFreshStatus &&
    (statusQuery.isPending || statusQuery.isFetching);
  const isCostSuppressed =
    activeRow !== null && isGenerationCostSuppressed(queryClient, scope, activeRow.id);
  const effectiveCost = activeRow === null || isCostSuppressed ? null : activeRow.cost;

  useEffect(() => {
    if (historyAccessError === null) {
      return;
    }
    queryClient.removeQueries({
      queryKey: imageHistoryDetailQueryKey(scope, row.id),
      exact: true,
    });
    queryClient.removeQueries({
      queryKey: imageStatusDetailQueryKey(scope, row.id),
      exact: true,
    });
  }, [historyAccessError, queryClient, row.id, scope]);

  useEffect(() => {
    if (statusAccessError === null || activeRow === null) {
      return;
    }
    queryClient.removeQueries({
      queryKey: imageStatusDetailQueryKey(scope, activeRow.id),
      exact: true,
    });
  }, [activeRow, queryClient, scope, statusAccessError]);

  useEffect(() => {
    if (historyAccessError !== null || activeRow === null) {
      return;
    }
    const expiryMs = Date.parse(activeRow.expires_at);
    const currentMs = Date.now();
    if (Number.isNaN(expiryMs)) {
      return;
    }
    if (currentMs >= expiryMs) {
      if (nowMs < expiryMs) {
        const timer = window.setTimeout(() => {
          setNowMs(Date.now());
        }, 0);
        return () => window.clearTimeout(timer);
      }
      return;
    }
    const remaining = Math.min(Math.max(0, expiryMs - currentMs), 2_147_483_647);
    const timer = window.setTimeout(() => {
      setNowMs(Date.now());
    }, remaining);
    return () => window.clearTimeout(timer);
  }, [activeRow, historyAccessError, nowMs]);

  useEffect(() => {
    function refreshNow() {
      setNowMs(Date.now());
    }
    function handleVisibility() {
      if (document.visibilityState === 'visible') {
        refreshNow();
      }
    }
    window.addEventListener('focus', refreshNow);
    document.addEventListener('visibilitychange', handleVisibility);
    return () => {
      window.removeEventListener('focus', refreshNow);
      document.removeEventListener('visibilitychange', handleVisibility);
    };
  }, []);

  useEffect(() => {
    if (expired && activeRow !== null) {
      queryClient.removeQueries({
        queryKey: imageStatusDetailQueryKey(scope, activeRow.id),
        exact: true,
      });
      queryClient.setQueryData<ImageHistoryRow>(
        imageHistoryDetailQueryKey(scope, activeRow.id),
        (cached) => {
          if (cached === undefined || cached.cost === null) {
            return cached;
          }
          return { ...cached, cost: null };
        },
      );
    }
  }, [activeRow, expired, queryClient, scope]);

  useEffect(() => {
    const dialog = dialogRef.current;
    if (dialog === null) {
      return;
    }
    const previousOverflow = document.body.style.overflow;
    document.body.style.overflow = 'hidden';
    if (typeof dialog.showModal === 'function') {
      dialog.showModal();
    } else {
      dialog.open = true;
    }
    closeRef.current?.focus();
    return () => {
      if (typeof dialog.close === 'function') {
        dialog.close();
      } else {
        dialog.open = false;
      }
      document.body.style.overflow = previousOverflow;
      if (opener !== null && opener.isConnected) {
        opener.focus();
      }
    };
  }, [opener]);

  const jsonContent = useMemo(() => {
    if (activeRow === null) {
      return '';
    }
    if (expired || liveStatusData === undefined) {
      return JSON.stringify(buildPersistentSummaryJson(activeRow), null, 2);
    }
    return JSON.stringify(buildLiveResultJson(liveStatusData), null, 2);
  }, [activeRow, expired, liveStatusData]);

  const summaryRows: readonly DetailRow[] =
    activeRow === null
      ? []
      : [
          [t('details.id'), activeRow.id],
          [t('details.rawStatus'), activeRow.status],
          [t('details.model'), activeRow.model],
          [t('details.provider'), activeRow.provider],
          [t('details.origin'), t('table.originNotRecorded')],
          [t('details.createdAt'), formatUtcDateTime(activeRow.created_at)],
          [
            t('details.submittedAt'),
            activeRow.submitted_at === null ? null : formatUtcDateTime(activeRow.submitted_at),
          ],
          [
            t('details.completedAt'),
            activeRow.completed_at === null ? null : formatUtcDateTime(activeRow.completed_at),
          ],
          [t('details.expiresAt'), formatUtcDateTime(activeRow.expires_at)],
          [t('details.queueMs'), formatDurationMs(activeRow.queue_ms)],
          [t('details.runMs'), formatDurationMs(activeRow.run_ms)],
          [t('details.totalMs'), formatDurationMs(activeRow.total_ms)],
          [t('details.cost'), formatHistoryCost(effectiveCost, activeRow.expires_at, nowMs)],
        ];

  const scopeKey = `${scope.companyId}:${scope.projectId}`;

  return (
    <dialog
      ref={dialogRef}
      aria-modal="true"
      aria-labelledby={titleId}
      aria-describedby={descriptionId}
      onCancel={(event) => {
        event.preventDefault();
        onClose();
      }}
      onClick={(event) => {
        if (event.target !== event.currentTarget) {
          return;
        }
        const bounds = event.currentTarget.getBoundingClientRect();
        if (
          event.clientX < bounds.left ||
          event.clientX >= bounds.right ||
          event.clientY < bounds.top ||
          event.clientY >= bounds.bottom
        ) {
          onClose();
        }
      }}
      onKeyDown={(event) => {
        if (event.key === 'Escape') {
          event.preventDefault();
          onClose();
          return;
        }
        if (event.key !== 'Tab') {
          return;
        }
        const controls = event.currentTarget.querySelectorAll<HTMLElement>(
          'button:not(:disabled), a[href], input:not(:disabled), select:not(:disabled), textarea:not(:disabled), [tabindex="0"]',
        );
        const first = controls[0];
        const last = controls[controls.length - 1];
        if (event.shiftKey && document.activeElement === first) {
          event.preventDefault();
          last?.focus();
        } else if (!event.shiftKey && document.activeElement === last) {
          event.preventDefault();
          first?.focus();
        }
      }}
      className="fixed inset-y-0 right-0 left-auto m-0 h-dvh max-h-none w-full max-w-none overflow-hidden border-0 border-l border-border bg-page p-0 text-ink shadow-2xl backdrop:bg-backdrop/40 sm:w-[min(44rem,calc(100vw-3rem))]"
    >
      <div className="flex h-full flex-col">
        <header className="flex shrink-0 items-start justify-between gap-4 border-b border-border px-5 py-5 sm:px-6">
          <div className="min-w-0">
            <h2 id={titleId} className="text-lg font-semibold">
              {t('details.title')}
            </h2>
            {hasFreshHistory && activeRow !== null && displayStatus !== null && (
              <div className="mt-3 flex flex-wrap items-center gap-2 text-xs">
                <ImagesStatusBadge status={displayStatus} />
                {activeRow.model.trim() !== '' ? (
                  <Link
                    href={hrefFor('/images/generate', { model: activeRow.model })}
                    onClick={guardNavigationClick}
                    aria-label={t('table.generateWithModel', { model: activeRow.model })}
                    className="max-w-full break-all rounded-md border border-border bg-surface px-2 py-1 font-mono text-accent underline-offset-4 transition-colors hover:border-accent hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent"
                  >
                    {activeRow.model}
                  </Link>
                ) : (
                  <span className="max-w-full break-all rounded-md border border-border bg-surface px-2 py-1 font-mono">
                    —
                  </span>
                )}
              </div>
            )}
          </div>
          <Button
            ref={closeRef}
            variant="ghost"
            className="size-11 shrink-0 p-0"
            aria-label={t('details.close')}
            onClick={onClose}
          >
            <X aria-hidden="true" className="size-5" />
          </Button>
        </header>

        <div className="min-h-0 flex-1 space-y-6 overflow-y-auto px-5 py-6 sm:px-6">
          <p id={descriptionId} className="text-xs leading-relaxed text-ink-muted">
            {t('details.metadataHint')}
          </p>

          {historyAccessError !== null ? (
            <ResourceErrorState
              error={historyAccessError}
              onRetry={() => {
                setBlockedHistory((prev) => (prev?.contextKey === detailContextKey ? null : prev));
                void historyQuery.refetch();
              }}
            />
          ) : historyQuery.isError ? (
            <ResourceErrorState
              error={historyQuery.error}
              onRetry={() => {
                void historyQuery.refetch();
              }}
            />
          ) : !hasFreshHistory || activeRow === null || displayStatus === null ? (
            <ResourceState variant="loading" title={t('details.loading')} compact />
          ) : (
            <>
              <dl className="grid grid-cols-3 gap-3">
                <div className="min-w-0 rounded-lg border border-border bg-surface px-3 py-3">
                  <dt className="flex items-center gap-1.5 text-xs text-ink-muted">
                    <Clock3 aria-hidden="true" className="size-3.5" />
                    {t('table.totalMs')}
                  </dt>
                  <dd className="mt-1.5 truncate text-sm font-medium tabular-nums">
                    {formatDurationMs(activeRow.total_ms)}
                  </dd>
                </div>
                <div className="min-w-0 rounded-lg border border-border bg-surface px-3 py-3">
                  <dt className="flex items-center gap-1.5 text-xs text-ink-muted">
                    <Cpu aria-hidden="true" className="size-3.5" />
                    {t('table.provider')}
                  </dt>
                  <dd className="mt-1.5 truncate text-sm font-medium">
                    {activeRow.provider ?? '—'}
                  </dd>
                </div>
                <div className="min-w-0 rounded-lg border border-border bg-surface px-3 py-3">
                  <dt className="flex items-center gap-1.5 text-xs text-ink-muted">
                    <Coins aria-hidden="true" className="size-3.5" />
                    {t('table.cost')}
                  </dt>
                  <dd className="mt-1.5 truncate text-sm font-medium tabular-nums">
                    {formatHistoryCost(effectiveCost, activeRow.expires_at, nowMs)}
                  </dd>
                </div>
              </dl>

              <div
                role="tablist"
                aria-label={t('details.title')}
                className="flex gap-1 rounded-lg border border-border bg-surface-muted p-1"
              >
                <button
                  type="button"
                  role="tab"
                  aria-selected={activeTab === 'preview'}
                  onClick={() => setActiveTab('preview')}
                  className={cn(
                    'min-h-9 flex-1 rounded-md px-3 text-sm font-medium transition-colors',
                    'focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent',
                    activeTab === 'preview'
                      ? 'bg-surface text-ink shadow-xs'
                      : 'text-ink-muted hover:text-ink',
                  )}
                >
                  {t('details.tabPreview')}
                </button>
                <button
                  type="button"
                  role="tab"
                  aria-selected={activeTab === 'json'}
                  onClick={() => setActiveTab('json')}
                  className={cn(
                    'min-h-9 flex-1 rounded-md px-3 text-sm font-medium transition-colors',
                    'focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent',
                    activeTab === 'json'
                      ? 'bg-surface text-ink shadow-xs'
                      : 'text-ink-muted hover:text-ink',
                  )}
                >
                  {expired || liveStatusData === undefined
                    ? t('details.tabSummaryJson')
                    : t('details.tabJson')}
                </button>
              </div>

              {activeTab === 'preview' ? (
                <ImageArtifactPreview
                  generationId={activeRow.id}
                  status={displayStatus}
                  expiresAt={activeRow.expires_at}
                  files={liveStatusData?.files}
                  statusLoading={isAwaitingFreshStatus}
                  statusError={
                    !expired
                      ? (statusAccessError ??
                        (statusQuery.isError ? (statusQuery.error as ApiError) : null))
                      : null
                  }
                  onRetryStatus={() => {
                    setBlockedStatus((prev) =>
                      prev?.contextKey === detailContextKey ? null : prev,
                    );
                    void statusQuery.refetch();
                  }}
                  scopeKey={scopeKey}
                  expired={expired}
                />
              ) : (
                <div className="space-y-3">
                  {expired || statusAccessError !== null ? (
                    <p className="text-xs text-ink-muted">{t('details.jsonSummaryNote')}</p>
                  ) : isAwaitingFreshStatus ? (
                    <ResourceState variant="loading" title={t('details.jsonLoading')} compact />
                  ) : liveStatusData === undefined ? (
                    <p className="text-xs text-ink-muted">{t('details.jsonSummaryNote')}</p>
                  ) : null}
                  <pre className="max-h-96 overflow-auto rounded-xl border border-border bg-surface p-4 font-mono text-xs leading-relaxed text-ink">
                    {jsonContent}
                  </pre>
                </div>
              )}

              <SummaryGroup title={t('details.summaryTitle')} rows={summaryRows} />
            </>
          )}
        </div>

        <footer className="flex shrink-0 items-center justify-between gap-3 border-t border-border px-5 py-4 sm:px-6">
          <Button variant="secondary" size="sm" disabled={index <= 0} onClick={onPrevious}>
            <ChevronLeft aria-hidden="true" className="size-4" />
            {t('table.previousPage')}
          </Button>
          <span className="text-xs text-ink-muted tabular-nums">
            {index + 1} / {total}
          </span>
          <Button variant="secondary" size="sm" disabled={index >= total - 1} onClick={onNext}>
            {t('table.nextPage')}
            <ChevronRight aria-hidden="true" className="size-4" />
          </Button>
        </footer>
      </div>
    </dialog>
  );
}
