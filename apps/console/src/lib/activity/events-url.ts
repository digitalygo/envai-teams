import {
  activityFiltersMaxPerDimension,
  activityIdFilterMaxLength,
  activityTypeFilterMaxLength,
  canonicalActivityLogFilters,
  type ActivityLogFilters,
} from '@/lib/activity/service';
import { isSafeReportKeyId } from '@/lib/activity/url-state';

export type EventsFiltersParseResult =
  { ok: true; filters: ActivityLogFilters } | { ok: false; reason: 'secret' | 'invalid' };

type DimensionName = 'types' | 'workspace_ids' | 'api_key_ids';

type DimensionAccumulator = {
  numeric: Map<number, string>;
  appended: string[];
  malformed: boolean;
};

const dimensionLimits: Record<DimensionName, number> = {
  types: activityTypeFilterMaxLength,
  workspace_ids: activityIdFilterMaxLength,
  api_key_ids: activityIdFilterMaxLength,
};

function emptyAccumulator(): DimensionAccumulator {
  return { numeric: new Map(), appended: [], malformed: false };
}

function dimensionForKey(key: string): DimensionName | null {
  if (key === 'types' || key.startsWith('types[')) return 'types';
  if (key === 'workspace_ids' || key.startsWith('workspace_ids[')) return 'workspace_ids';
  if (key === 'api_key_ids' || key.startsWith('api_key_ids[')) return 'api_key_ids';
  return null;
}

function readDimensionEntry(
  accumulator: DimensionAccumulator,
  key: string,
  dimension: DimensionName,
  value: string,
): void {
  const rest = key.slice(dimension.length);
  if (rest === '[]') {
    accumulator.appended.push(value);
    return;
  }
  const match = /^\[(\d+)\]$/.exec(rest);
  if (match === null || String(Number(match[1])) !== match[1]) {
    accumulator.malformed = true;
    return;
  }
  const index = Number(match[1]);
  if (accumulator.numeric.has(index)) {
    accumulator.malformed = true;
    return;
  }
  accumulator.numeric.set(index, value);
}

function dimensionValues(accumulator: DimensionAccumulator): string[] | null {
  if (accumulator.malformed) return null;
  if (accumulator.numeric.size > 0 && accumulator.appended.length > 0) return null;
  if (accumulator.numeric.size > 0) {
    const indices = [...accumulator.numeric.keys()].sort((a, b) => a - b);
    if (indices.some((index, position) => index !== position)) return null;
    return indices.map((index) => accumulator.numeric.get(index) as string);
  }
  return accumulator.appended;
}

function validValues(values: string[], maxLength: number): boolean {
  return (
    values.length <= activityFiltersMaxPerDimension &&
    values.every((value) => value !== '' && value.length <= maxLength)
  );
}

export function parseEventsFilters(params: URLSearchParams): EventsFiltersParseResult {
  const accumulators: Record<DimensionName, DimensionAccumulator> = {
    types: emptyAccumulator(),
    workspace_ids: emptyAccumulator(),
    api_key_ids: emptyAccumulator(),
  };
  const scalars: Record<'type' | 'api_key_id' | 'chat_id', string[]> = {
    type: [],
    api_key_id: [],
    chat_id: [],
  };

  for (const [key, value] of params.entries()) {
    if (key === 'type' || key === 'api_key_id' || key === 'chat_id') {
      scalars[key].push(value);
      continue;
    }
    const dimension = dimensionForKey(key);
    if (dimension !== null) {
      readDimensionEntry(accumulators[dimension], key, dimension, value);
      continue;
    }
    if (/^(type|api_key_id|chat_id)\[/.test(key)) {
      return { ok: false, reason: 'invalid' };
    }
  }

  const rawApiKeyValues = [
    ...accumulators.api_key_ids.numeric.values(),
    ...accumulators.api_key_ids.appended,
    ...scalars.api_key_id,
  ];
  if (rawApiKeyValues.some((value) => !isSafeReportKeyId(value))) {
    return { ok: false, reason: 'secret' };
  }

  for (const name of Object.keys(accumulators) as DimensionName[]) {
    const scalarName = name === 'types' ? 'type' : name === 'api_key_ids' ? 'api_key_id' : null;
    const scalarValues = scalarName === null ? [] : scalars[scalarName];
    if (scalarValues.length > 1) {
      return { ok: false, reason: 'invalid' };
    }
    const values = dimensionValues(accumulators[name]);
    if (values === null) {
      return { ok: false, reason: 'invalid' };
    }
    if (scalarValues.length > 0 && values.length > 0) {
      return { ok: false, reason: 'invalid' };
    }
    const combined = [...(scalarValues.length > 0 ? scalarValues : values)].map((value) =>
      value.trim(),
    );
    if (!validValues(combined, dimensionLimits[name])) {
      return { ok: false, reason: 'invalid' };
    }
  }

  if (scalars.chat_id.length > 1) {
    return { ok: false, reason: 'invalid' };
  }
  const chatId = (scalars.chat_id[0] ?? '').trim();
  if (
    scalars.chat_id.length === 1 &&
    (chatId === '' || chatId.length > activityIdFilterMaxLength)
  ) {
    return { ok: false, reason: 'invalid' };
  }

  const types =
    (scalars.type.length > 0 ? scalars.type : dimensionValues(accumulators.types)) ?? [];
  const workspaceIds = dimensionValues(accumulators.workspace_ids) ?? [];
  const apiKeyIds =
    (scalars.api_key_id.length > 0
      ? scalars.api_key_id
      : dimensionValues(accumulators.api_key_ids)) ?? [];

  return {
    ok: true,
    filters: canonicalActivityLogFilters({
      types,
      workspaceIds,
      apiKeyIds,
      chatId,
    }),
  };
}

export function eventsFilterParams(filters: ActivityLogFilters): Record<string, string> {
  const canonical = canonicalActivityLogFilters(filters);
  const params: Record<string, string> = {};
  const dimensions: [string, string[]][] = [
    ['types', canonical.types],
    ['workspace_ids', canonical.workspaceIds],
    ['api_key_ids', canonical.apiKeyIds],
  ];
  for (const [name, values] of dimensions) {
    values.forEach((value, index) => {
      params[`${name}[${index}]`] = value;
    });
  }
  if (canonical.chatId !== '') {
    params.chat_id = canonical.chatId;
  }
  return params;
}
