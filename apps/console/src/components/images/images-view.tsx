'use client';

import { useQuery, useQueryClient, type QueryClient } from '@tanstack/react-query';
import { Sparkles } from 'lucide-react';
import { useTranslations } from 'next-intl';
import Link from 'next/link';
import { useRouter, useSearchParams } from 'next/navigation';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { ImageGenerationDetails } from '@/components/images/image-generation-details';
import { ImagesFiltersBar } from '@/components/images/images-filters-bar';
import { ImagesTable } from '@/components/images/images-table';
import { ResourceErrorState, ResourceState } from '@/components/resource-state';
import { ApiError } from '@/lib/api/errors';
import {
  applySuppressedCostsToRows,
  beginCostRequestEpoch,
  clearScopedImageCaches,
  filterVisibleListRows,
  getScopedListDenial,
  reconcileListPageAccess,
  reconcileListPageCosts,
  recordHistoryAccessDenial,
  recordListAccessDenial,
  useCostGuardVersion,
} from '@/lib/images/cost-guard';
import {
  emptyImageHistoryFilters,
  imageFiltersToUrlParams,
  isMediaExpired,
  parseImageFiltersFromSearchParams,
  validateImageDateRange,
  type ImageHistoryFilters,
} from '@/lib/images/filters';
import type {
  ImageGenerationStatusRecord,
  ImageHistoryPage,
  ImageHistoryRow,
  ModelCatalogEntry,
} from '@/lib/images/schemas';
import {
  imageModelsQueryKey,
  imagesListQueryKey,
  isDefinitiveAccessError,
  listImageGenerations,
  listImageModels,
} from '@/lib/images/service';
import { confirmNavigationLeave, guardNavigationClick } from '@/lib/tenancy/navigation-guard';
import { useProjectContext } from '@/lib/tenancy/project-context';
import { managementQueryKey, type TenancyScope } from '@/lib/tenancy/query-keys';

type SelectionState = {
  row: ImageHistoryRow;
  opener: HTMLElement | null;
};

function sanitizeExpiredImageCaches(
  queryClient: QueryClient,
  scope: TenancyScope,
  referenceMs: number,
) {
  queryClient.setQueriesData<ImageHistoryPage>(
    { queryKey: managementQueryKey(scope, 'images', 'list') },
    (page) => {
      if (page === undefined) {
        return page;
      }
      let changed = false;
      const nextData = page.data.map((item) => {
        if (item.cost !== null && isMediaExpired(item.expires_at, referenceMs)) {
          changed = true;
          return { ...item, cost: null };
        }
        return item;
      });
      return changed ? { ...page, data: nextData } : page;
    },
  );

  queryClient.setQueriesData<ImageHistoryRow>(
    { queryKey: managementQueryKey(scope, 'images', 'history') },
    (record) => {
      if (record === undefined) {
        return record;
      }
      if (record.cost !== null && isMediaExpired(record.expires_at, referenceMs)) {
        return { ...record, cost: null };
      }
      return record;
    },
  );

  for (const [queryKey, statusRecord] of queryClient.getQueriesData<ImageGenerationStatusRecord>({
    queryKey: managementQueryKey(scope, 'images', 'status'),
  })) {
    if (statusRecord !== undefined && isMediaExpired(statusRecord.expires_at, referenceMs)) {
      queryClient.removeQueries({ queryKey, exact: true });
    }
  }
}

function ImagesHistoryPanel({ scope, projectName }: { scope: TenancyScope; projectName: string }) {
  const t = useTranslations('images');
  const params = useSearchParams();
  const router = useRouter();
  const queryClient = useQueryClient();
  const { hrefFor } = useProjectContext();

  const parsedFilters = useMemo(() => parseImageFiltersFromSearchParams(params), [params]);
  const [cursorStack, setCursorStack] = useState<(string | null)[]>([null]);
  const [selection, setSelection] = useState<SelectionState | null>(null);
  const [nowMs, setNowMs] = useState(() => Date.now());

  const currentCursor = cursorStack[cursorStack.length - 1] ?? null;
  const activeFilters = parsedFilters.ok ? parsedFilters.filters : emptyImageHistoryFilters();
  const validRange =
    parsedFilters.ok &&
    validateImageDateRange(activeFilters.createdAfter, activeFilters.createdBefore);

  const scopeKey = `${scope.companyId}:${scope.projectId}`;
  const listContextKey = `${scopeKey}:${activeFilters.status}:${activeFilters.model}:${activeFilters.createdAfter}:${activeFilters.createdBefore}:${currentCursor ?? ''}`;
  const costGuardVersion = useCostGuardVersion(queryClient);
  void costGuardVersion;
  const [blockedList, setBlockedList] = useState<{
    scopeKey: string;
    error: ApiError;
  } | null>(null);
  const [awaitingFreshListAfterDenial, setAwaitingFreshListAfterDenial] = useState(false);
  const activeListContextRef = useRef(listContextKey);
  const listEpochRef = useRef(0);
  const deniedListEpochRef = useRef(0);
  const selectedIdRef = useRef<string | null>(null);

  useEffect(() => {
    activeListContextRef.current = listContextKey;
  }, [listContextKey]);

  const updateSelection = useCallback((next: SelectionState | null) => {
    selectedIdRef.current = next?.row.id ?? null;
    setSelection(next);
  }, []);

  const clearSelectedDetailState = useCallback(() => {
    selectedIdRef.current = null;
    setSelection(null);
  }, []);

  const activeBlockedList = blockedList?.scopeKey === scopeKey ? blockedList.error : null;

  const syncClockAndCaches = useCallback(
    (referenceMs = Date.now()) => {
      setNowMs(referenceMs);
      sanitizeExpiredImageCaches(queryClient, scope, referenceMs);
    },
    [queryClient, scope],
  );

  useEffect(() => {
    function refreshNow() {
      syncClockAndCaches(Date.now());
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
  }, [syncClockAndCaches]);

  const modelsQuery = useQuery<ModelCatalogEntry[], ApiError>({
    queryKey: imageModelsQueryKey(scope),
    queryFn: ({ signal }) => listImageModels(scope, signal),
    staleTime: 60_000,
  });

  const listQuery = useQuery<ImageHistoryPage, ApiError>({
    queryKey: imagesListQueryKey(scope, activeFilters, currentCursor),
    queryFn: async ({ signal }) => {
      const requestEpoch = ++listEpochRef.current;
      const costRequestEpoch = beginCostRequestEpoch(queryClient);
      const requestContext = listContextKey;
      try {
        const page = await listImageGenerations(scope, activeFilters, currentCursor, signal);
        const arrivalMs = Date.now();
        if (
          requestContext !== activeListContextRef.current ||
          deniedListEpochRef.current >= requestEpoch
        ) {
          throw new Error('stale_list_reply');
        }
        setNowMs(arrivalMs);
        const accessReconciled = reconcileListPageAccess(
          queryClient,
          scope,
          page,
          costRequestEpoch,
        );
        if (accessReconciled === null) {
          throw new Error('stale_list_reply');
        }
        const reconciledPage = reconcileListPageCosts(
          queryClient,
          scope,
          accessReconciled,
          costRequestEpoch,
        );
        setBlockedList((prev) => (prev?.scopeKey === scopeKey ? null : prev));
        setAwaitingFreshListAfterDenial(false);
        return reconciledPage;
      } catch (err) {
        if (isDefinitiveAccessError(err)) {
          deniedListEpochRef.current = Math.max(deniedListEpochRef.current, requestEpoch);
          setBlockedList({ scopeKey, error: err });
          setAwaitingFreshListAfterDenial(true);
          clearSelectedDetailState();
          recordListAccessDenial(queryClient, scope, err);
        }
        throw err;
      }
    },
    enabled: parsedFilters.ok && validRange && activeBlockedList === null,
    staleTime: 0,
  });

  const scopedDenial = getScopedListDenial(queryClient, scope);
  const listAccessError =
    activeBlockedList ??
    (listQuery.isError && isDefinitiveAccessError(listQuery.error) ? listQuery.error : null);

  useEffect(() => {
    if (listAccessError === null) {
      return;
    }
    clearScopedImageCaches(queryClient, scope);
  }, [listAccessError, queryClient, scope]);

  const rawRows = useMemo(
    () =>
      listAccessError !== null || awaitingFreshListAfterDenial || scopedDenial !== null
        ? []
        : (listQuery.data?.data ?? []),
    [awaitingFreshListAfterDenial, listAccessError, listQuery.data, scopedDenial],
  );
  const visibleRows = filterVisibleListRows(queryClient, scope, rawRows);
  const rows = applySuppressedCostsToRows(queryClient, scope, visibleRows);

  useEffect(() => {
    if (listQuery.data !== undefined) {
      sanitizeExpiredImageCaches(queryClient, scope, nowMs);
    }
  }, [listQuery.data, nowMs, queryClient, scope]);

  useEffect(() => {
    if (rows.length === 0) {
      return;
    }
    const currentMs = Date.now();
    let needsImmediateSync = false;
    let nearestExpiryMs = Infinity;
    for (const row of rows) {
      const expiryMs = Date.parse(row.expires_at);
      if (Number.isNaN(expiryMs)) {
        continue;
      }
      if (expiryMs <= currentMs) {
        if (!isMediaExpired(row.expires_at, nowMs)) {
          needsImmediateSync = true;
        }
        continue;
      }
      if (expiryMs < nearestExpiryMs) {
        nearestExpiryMs = expiryMs;
      }
    }
    const delay = needsImmediateSync
      ? 0
      : Number.isFinite(nearestExpiryMs)
        ? Math.min(Math.max(0, nearestExpiryMs - currentMs), 2_147_483_647)
        : null;
    if (delay === null) {
      return;
    }
    const timer = window.setTimeout(() => {
      syncClockAndCaches(Date.now());
    }, delay);
    return () => window.clearTimeout(timer);
  }, [nowMs, rows, syncClockAndCaches]);

  function applyFilters(next: ImageHistoryFilters) {
    if (!confirmNavigationLeave()) {
      return;
    }
    setCursorStack([null]);
    updateSelection(null);
    router.push(hrefFor('/images', imageFiltersToUrlParams(next)));
  }

  function handleRefresh() {
    syncClockAndCaches(Date.now());
    setBlockedList((prev) => (prev?.scopeKey === scopeKey ? null : prev));
    void queryClient.invalidateQueries({
      queryKey: imagesListQueryKey(scope, activeFilters, currentCursor),
      exact: true,
    });
  }

  const handleHistoryAccessDenied = useCallback(
    (generationId: string, error: ApiError) => {
      recordHistoryAccessDenial(queryClient, scope, generationId, error);
      if (error.kind === 'unauthenticated' || error.kind === 'forbidden') {
        deniedListEpochRef.current = Math.max(deniedListEpochRef.current, listEpochRef.current + 1);
        setBlockedList({ scopeKey, error });
        setAwaitingFreshListAfterDenial(true);
      }
    },
    [queryClient, scope, scopeKey],
  );

  const nextCursor = listQuery.data?.meta.next_cursor ?? null;
  const hasFiltersApplied =
    activeFilters.status !== '' ||
    activeFilters.model !== '' ||
    activeFilters.createdAfter !== '' ||
    activeFilters.createdBefore !== '';

  const selectedIndex =
    selection === null ? -1 : rows.findIndex((item) => item.id === selection.row.id);

  return (
    <div className="flex min-w-0 flex-col gap-6">
      <header className="flex flex-wrap items-start justify-between gap-4">
        <div className="flex flex-col gap-2">
          <p className="text-xs font-medium break-all text-ink-muted">{projectName}</p>
          <h1 className="text-[1.75rem] font-semibold tracking-tight">{t('title')}</h1>
          <p className="text-sm text-ink-muted">{t('subtitle')}</p>
        </div>
        <Link
          href={hrefFor('/images/generate')}
          onClick={guardNavigationClick}
          className="inline-flex min-h-11 items-center gap-2 self-start rounded-lg bg-accent-fill px-5 text-sm font-medium text-accent-contrast transition-colors hover:bg-accent-fill-strong focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent focus-visible:ring-offset-2 focus-visible:ring-offset-page"
        >
          <Sparkles aria-hidden="true" className="size-4" />
          {t('generateAction')}
        </Link>
      </header>

      <ImagesFiltersBar
        filters={activeFilters}
        models={modelsQuery.data ?? []}
        isFetching={listQuery.isFetching}
        onChange={applyFilters}
        onRefresh={handleRefresh}
      />

      {!parsedFilters.ok ? (
        <ResourceState
          variant="error"
          title={t('filters.invalidUrlFilters')}
          description={t('filters.invalidDateRangeHint')}
          action={{
            label: t('filters.resetInvalidFilters'),
            onClick: () => applyFilters(emptyImageHistoryFilters()),
          }}
        />
      ) : !validRange ? (
        <ResourceState
          variant="error"
          title={t('filters.invalidDateRange')}
          description={t('filters.invalidDateRangeHint')}
          action={{
            label: t('filters.reset'),
            onClick: () => applyFilters(emptyImageHistoryFilters()),
          }}
        />
      ) : listAccessError !== null ? (
        <ResourceErrorState
          error={listAccessError}
          onRetry={() => {
            setBlockedList((prev) => (prev?.scopeKey === scopeKey ? null : prev));
            void listQuery.refetch();
          }}
        />
      ) : listQuery.isPending || awaitingFreshListAfterDenial ? (
        listQuery.isError ? (
          <ResourceErrorState error={listQuery.error} onRetry={() => void listQuery.refetch()} />
        ) : (
          <ResourceState variant="loading" title={t('table.loading')} />
        )
      ) : listQuery.isError ? (
        <ResourceErrorState error={listQuery.error} onRetry={() => void listQuery.refetch()} />
      ) : rows.length === 0 ? (
        <ResourceState
          variant="empty"
          title={hasFiltersApplied ? t('table.emptyFilteredTitle') : t('table.emptyTitle')}
          description={
            hasFiltersApplied ? t('table.emptyFilteredDescription') : t('table.emptyDescription')
          }
          action={
            hasFiltersApplied
              ? {
                  label: t('filters.reset'),
                  onClick: () => applyFilters(emptyImageHistoryFilters()),
                }
              : undefined
          }
        />
      ) : (
        <ImagesTable
          rows={rows}
          nowMs={nowMs}
          pageNumber={cursorStack.length}
          hasPreviousPage={cursorStack.length > 1}
          hasNextPage={nextCursor !== null}
          onPreviousPage={() =>
            setCursorStack((stack) => (stack.length > 1 ? stack.slice(0, -1) : stack))
          }
          onNextPage={() => {
            if (nextCursor !== null) {
              setCursorStack((stack) => [...stack, nextCursor]);
            }
          }}
          onSelectRow={(row, opener) => {
            if (
              listAccessError !== null ||
              awaitingFreshListAfterDenial ||
              getScopedListDenial(queryClient, scope) !== null
            ) {
              return;
            }
            updateSelection({ row, opener });
          }}
        />
      )}

      {selection !== null && (
        <ImageGenerationDetails
          key={`${scopeKey}:${selection.row.id}`}
          scope={scope}
          row={selection.row}
          opener={selection.opener}
          onClose={() => updateSelection(null)}
          onHistoryAccessDenied={handleHistoryAccessDenied}
          index={selectedIndex >= 0 ? selectedIndex : 0}
          total={rows.length}
          onPrevious={() => {
            if (selectedIndex > 0) {
              const prev = rows[selectedIndex - 1];
              if (prev !== undefined) {
                updateSelection({ row: prev, opener: selection.opener });
              }
            }
          }}
          onNext={() => {
            if (selectedIndex >= 0 && selectedIndex < rows.length - 1) {
              const next = rows[selectedIndex + 1];
              if (next !== undefined) {
                updateSelection({ row: next, opener: selection.opener });
              }
            }
          }}
        />
      )}
    </div>
  );
}

export function ImagesView() {
  const { scope, project } = useProjectContext();
  if (scope === null || project === null) {
    return null;
  }
  return (
    <ImagesHistoryPanel
      key={`${scope.companyId}:${scope.projectId}`}
      scope={scope}
      projectName={project.name}
    />
  );
}
