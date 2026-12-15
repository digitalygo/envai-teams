import type { QueryClient } from '@tanstack/react-query';
import { useSyncExternalStore } from 'react';
import type { ApiError } from '@/lib/api/errors';
import { isMediaExpired } from '@/lib/images/filters';
import type { ImageHistoryPage, ImageHistoryRow } from '@/lib/images/schemas';
import { imageHistoryDetailQueryKey, imageStatusDetailQueryKey } from '@/lib/images/service';
import { managementQueryKey, type TenancyScope } from '@/lib/tenancy/query-keys';

const MAX_TRACKED_GENERATIONS = 512;

type GenerationCostState = {
  watermarkEpoch: number;
  suppressed: boolean;
  latestCost: ImageHistoryRow['cost'];
  expiresAtMs: number | null;
};

type ScopedDenialState = {
  deniedEpoch: number;
  error: ApiError;
};

type CostGuardStore = {
  epoch: number;
  version: number;
  states: Map<string, GenerationCostState>;
  scopeDenials: Map<string, ScopedDenialState>;
  rowDenials: Map<string, number>;
  listeners: Set<() => void>;
};

const stores = new WeakMap<QueryClient, CostGuardStore>();

function getStore(queryClient: QueryClient): CostGuardStore {
  let store = stores.get(queryClient);
  if (store === undefined) {
    store = {
      epoch: 0,
      version: 0,
      states: new Map(),
      scopeDenials: new Map(),
      rowDenials: new Map(),
      listeners: new Set(),
    };
    stores.set(queryClient, store);
  }
  return store;
}

function scopeCacheKey(scope: TenancyScope): string {
  return `${scope.companyId}:${scope.projectId}`;
}

function generationKey(scope: TenancyScope, generationId: string): string {
  return `${scope.companyId}:${scope.projectId}:${generationId}`;
}

function parseExpiresAtMs(expiresAt: string): number | null {
  const parsed = Date.parse(expiresAt);
  return Number.isNaN(parsed) ? null : parsed;
}

function costsEqual(a: ImageHistoryRow['cost'], b: ImageHistoryRow['cost']): boolean {
  if (a === b) {
    return true;
  }
  if (a === null || b === null) {
    return false;
  }
  return a.amount === b.amount && a.currency === b.currency;
}

function pruneStates(store: CostGuardStore, nowMs: number): void {
  for (const [key, state] of store.states) {
    if (state.expiresAtMs !== null && state.expiresAtMs <= nowMs) {
      store.states.delete(key);
    }
  }
  while (store.states.size > MAX_TRACKED_GENERATIONS) {
    const oldestKey = store.states.keys().next().value;
    if (oldestKey === undefined) {
      break;
    }
    store.states.delete(oldestKey);
  }
}

function setGenerationState(
  store: CostGuardStore,
  key: string,
  nextState: GenerationCostState,
): void {
  store.states.delete(key);
  store.states.set(key, nextState);
  pruneStates(store, Date.now());
}

function scrubGenerationCaches(
  queryClient: QueryClient,
  scope: TenancyScope,
  generationIds: ReadonlySet<string>,
): boolean {
  if (generationIds.size === 0) {
    return false;
  }
  let scrubbed = false;

  for (const generationId of generationIds) {
    queryClient.setQueryData<ImageHistoryRow>(
      imageHistoryDetailQueryKey(scope, generationId),
      (cached) => {
        if (cached === undefined || cached.cost === null) {
          return cached;
        }
        scrubbed = true;
        return { ...cached, cost: null };
      },
    );
  }

  queryClient.setQueriesData<ImageHistoryPage>(
    { queryKey: managementQueryKey(scope, 'images', 'list') },
    (page) => {
      if (page === undefined) {
        return page;
      }
      let changed = false;
      const nextData = page.data.map((item) => {
        if (generationIds.has(item.id) && item.cost !== null) {
          changed = true;
          scrubbed = true;
          return { ...item, cost: null };
        }
        return item;
      });
      return changed ? { ...page, data: nextData } : page;
    },
  );

  return scrubbed;
}

function notifyListeners(store: CostGuardStore): void {
  store.version += 1;
  for (const listener of store.listeners) {
    listener();
  }
}

export function subscribeCostGuard(queryClient: QueryClient, listener: () => void): () => void {
  const store = getStore(queryClient);
  store.listeners.add(listener);
  return () => {
    store.listeners.delete(listener);
  };
}

export function useCostGuardVersion(queryClient: QueryClient): number {
  return useSyncExternalStore(
    (listener) => subscribeCostGuard(queryClient, listener),
    () => getStore(queryClient).version,
    () => getStore(queryClient).version,
  );
}

export function beginCostRequestEpoch(queryClient: QueryClient): number {
  const store = getStore(queryClient);
  store.epoch += 1;
  return store.epoch;
}

export function isGenerationCostSuppressed(
  queryClient: QueryClient,
  scope: TenancyScope,
  generationId: string,
): boolean {
  return Boolean(getStore(queryClient).states.get(generationKey(scope, generationId))?.suppressed);
}

export function suppressGenerationCost(
  queryClient: QueryClient,
  scope: TenancyScope,
  generationId: string,
): number {
  const store = getStore(queryClient);
  store.epoch += 1;
  const deniedEpoch = store.epoch;
  const key = generationKey(scope, generationId);
  const existing = store.states.get(key);
  setGenerationState(store, key, {
    watermarkEpoch: deniedEpoch,
    suppressed: true,
    latestCost: null,
    expiresAtMs: existing?.expiresAtMs ?? null,
  });
  scrubGenerationCaches(queryClient, scope, new Set([generationId]));
  notifyListeners(store);
  return deniedEpoch;
}

type ReconcileOutcome = {
  row: ImageHistoryRow;
  needsScrub: boolean;
  changedSuppression: boolean;
};

function reconcileRow(
  store: CostGuardStore,
  scope: TenancyScope,
  row: ImageHistoryRow,
  requestStartEpoch: number,
  arrivalMs: number = Date.now(),
): ReconcileOutcome {
  const key = generationKey(scope, row.id);
  const existing = store.states.get(key);
  const expiresAtMs = parseExpiresAtMs(row.expires_at) ?? existing?.expiresAtMs ?? null;

  if (isMediaExpired(row.expires_at, arrivalMs)) {
    if (existing === undefined || requestStartEpoch >= existing.watermarkEpoch) {
      setGenerationState(store, key, {
        watermarkEpoch: requestStartEpoch,
        suppressed: true,
        latestCost: null,
        expiresAtMs,
      });
    } else if (!existing.suppressed) {
      setGenerationState(store, key, {
        watermarkEpoch: existing.watermarkEpoch,
        suppressed: true,
        latestCost: null,
        expiresAtMs,
      });
    }
    return {
      row: row.cost === null ? row : { ...row, cost: null },
      needsScrub: true,
      changedSuppression: existing?.suppressed === false,
    };
  }

  if (existing !== undefined && requestStartEpoch < existing.watermarkEpoch) {
    if (existing.suppressed) {
      return {
        row: row.cost === null ? row : { ...row, cost: null },
        needsScrub: false,
        changedSuppression: false,
      };
    }
    return {
      row: costsEqual(row.cost, existing.latestCost) ? row : { ...row, cost: existing.latestCost },
      needsScrub: false,
      changedSuppression: false,
    };
  }

  if (row.cost === null) {
    setGenerationState(store, key, {
      watermarkEpoch: requestStartEpoch,
      suppressed: true,
      latestCost: null,
      expiresAtMs,
    });
    return {
      row,
      needsScrub: true,
      changedSuppression: existing?.suppressed === false,
    };
  }

  setGenerationState(store, key, {
    watermarkEpoch: requestStartEpoch,
    suppressed: false,
    latestCost: row.cost,
    expiresAtMs,
  });
  return {
    row,
    needsScrub: false,
    changedSuppression: existing?.suppressed === true,
  };
}

export function reconcileHistoryRowCost(
  queryClient: QueryClient,
  scope: TenancyScope,
  row: ImageHistoryRow,
  requestStartEpoch: number,
  arrivalMs: number = Date.now(),
): ImageHistoryRow {
  const store = getStore(queryClient);
  const outcome = reconcileRow(store, scope, row, requestStartEpoch, arrivalMs);
  const scrubbed = outcome.needsScrub
    ? scrubGenerationCaches(queryClient, scope, new Set([row.id]))
    : false;
  if (scrubbed || outcome.changedSuppression) {
    notifyListeners(store);
  }
  return outcome.row;
}

export function reconcileListPageCosts(
  queryClient: QueryClient,
  scope: TenancyScope,
  page: ImageHistoryPage,
  requestStartEpoch: number,
  arrivalMs: number = Date.now(),
): ImageHistoryPage {
  const store = getStore(queryClient);
  let changed = false;
  let changedSuppression = false;
  const scrubIds = new Set<string>();

  const nextData = page.data.map((row) => {
    const outcome = reconcileRow(store, scope, row, requestStartEpoch, arrivalMs);
    if (outcome.row !== row) {
      changed = true;
    }
    if (outcome.needsScrub) {
      scrubIds.add(row.id);
    }
    if (outcome.changedSuppression) {
      changedSuppression = true;
    }
    return outcome.row;
  });

  const scrubbed = scrubGenerationCaches(queryClient, scope, scrubIds);
  if (scrubbed || changedSuppression) {
    notifyListeners(store);
  }
  return changed ? { ...page, data: nextData } : page;
}

export function applySuppressedCostsToRows(
  queryClient: QueryClient,
  scope: TenancyScope,
  rows: readonly ImageHistoryRow[],
): ImageHistoryRow[] {
  const store = getStore(queryClient);
  if (store.states.size === 0) {
    return rows as ImageHistoryRow[];
  }
  let changed = false;
  const next = rows.map((row) => {
    if (row.cost !== null && store.states.get(generationKey(scope, row.id))?.suppressed) {
      changed = true;
      return { ...row, cost: null };
    }
    return row;
  });
  return changed ? next : (rows as ImageHistoryRow[]);
}

export function clearScopedImageCaches(queryClient: QueryClient, scope: TenancyScope): void {
  const listPrefix = managementQueryKey(scope, 'images', 'list');
  const historyPrefix = managementQueryKey(scope, 'images', 'history');
  const statusPrefix = managementQueryKey(scope, 'images', 'status');
  void queryClient.cancelQueries({ queryKey: listPrefix });
  queryClient.removeQueries({ queryKey: listPrefix });
  void queryClient.cancelQueries({ queryKey: historyPrefix });
  queryClient.removeQueries({ queryKey: historyPrefix });
  void queryClient.cancelQueries({ queryKey: statusPrefix });
  queryClient.removeQueries({ queryKey: statusPrefix });
}

function removeGenerationFromListCaches(
  queryClient: QueryClient,
  scope: TenancyScope,
  generationId: string,
): void {
  queryClient.setQueriesData<ImageHistoryPage>(
    { queryKey: managementQueryKey(scope, 'images', 'list') },
    (page) => {
      if (page === undefined) {
        return page;
      }
      const nextData = page.data.filter((item) => item.id !== generationId);
      return nextData.length === page.data.length ? page : { ...page, data: nextData };
    },
  );
}

export function clearGenerationCaches(
  queryClient: QueryClient,
  scope: TenancyScope,
  generationId: string,
): void {
  const historyKey = imageHistoryDetailQueryKey(scope, generationId);
  const statusKey = imageStatusDetailQueryKey(scope, generationId);
  void queryClient.cancelQueries({ queryKey: historyKey, exact: true });
  queryClient.removeQueries({ queryKey: historyKey, exact: true });
  void queryClient.cancelQueries({ queryKey: statusKey, exact: true });
  queryClient.removeQueries({ queryKey: statusKey, exact: true });
  removeGenerationFromListCaches(queryClient, scope, generationId);
}

export function recordHistoryAccessDenial(
  queryClient: QueryClient,
  scope: TenancyScope,
  generationId: string,
  error: ApiError,
): number {
  const store = getStore(queryClient);
  store.epoch += 1;
  const deniedEpoch = store.epoch;

  if (error.kind === 'unauthenticated' || error.kind === 'forbidden') {
    store.scopeDenials.set(scopeCacheKey(scope), { deniedEpoch, error });
    clearScopedImageCaches(queryClient, scope);
  } else if (error.kind === 'notFound') {
    store.rowDenials.set(generationKey(scope, generationId), deniedEpoch);
    clearGenerationCaches(queryClient, scope, generationId);
    void queryClient.invalidateQueries({
      queryKey: managementQueryKey(scope, 'images', 'list'),
    });
  }

  notifyListeners(store);
  return deniedEpoch;
}

export function recordListAccessDenial(
  queryClient: QueryClient,
  scope: TenancyScope,
  error: ApiError,
): number {
  const store = getStore(queryClient);
  store.epoch += 1;
  const deniedEpoch = store.epoch;
  store.scopeDenials.set(scopeCacheKey(scope), { deniedEpoch, error });
  clearScopedImageCaches(queryClient, scope);
  notifyListeners(store);
  return deniedEpoch;
}

export function getScopedListDenial(
  queryClient: QueryClient,
  scope: TenancyScope,
): ScopedDenialState | null {
  return getStore(queryClient).scopeDenials.get(scopeCacheKey(scope)) ?? null;
}

export function reconcileListPageAccess(
  queryClient: QueryClient,
  scope: TenancyScope,
  page: ImageHistoryPage,
  requestStartEpoch: number,
): ImageHistoryPage | null {
  const store = getStore(queryClient);
  const sKey = scopeCacheKey(scope);
  const scopeDenial = store.scopeDenials.get(sKey);
  let changedDenial = false;

  if (scopeDenial !== undefined) {
    if (requestStartEpoch <= scopeDenial.deniedEpoch) {
      return null;
    }
    store.scopeDenials.delete(sKey);
    changedDenial = true;
  }

  if (store.rowDenials.size === 0) {
    if (changedDenial) {
      notifyListeners(store);
    }
    return page;
  }

  let filtered = false;
  const nextData: ImageHistoryRow[] = [];
  for (const row of page.data) {
    const rKey = generationKey(scope, row.id);
    const deniedRowEpoch = store.rowDenials.get(rKey);
    if (deniedRowEpoch !== undefined) {
      if (requestStartEpoch <= deniedRowEpoch) {
        filtered = true;
        continue;
      }
      store.rowDenials.delete(rKey);
      changedDenial = true;
    }
    nextData.push(row);
  }

  if (changedDenial) {
    notifyListeners(store);
  }
  return filtered ? { ...page, data: nextData } : page;
}

export function filterVisibleListRows(
  queryClient: QueryClient,
  scope: TenancyScope,
  rows: readonly ImageHistoryRow[],
): ImageHistoryRow[] {
  const store = getStore(queryClient);
  if (store.scopeDenials.has(scopeCacheKey(scope))) {
    return [];
  }
  if (store.rowDenials.size === 0) {
    return rows as ImageHistoryRow[];
  }
  let changed = false;
  const next = rows.filter((row) => {
    if (store.rowDenials.has(generationKey(scope, row.id))) {
      changed = true;
      return false;
    }
    return true;
  });
  return changed ? next : (rows as ImageHistoryRow[]);
}
