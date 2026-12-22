import type { ModelCatalogEntry } from '@/lib/agents/schemas';

export const capabilities = [
  'image',
  'audio',
  'video',
  'document',
  'reasoning',
  'tools',
  'structured',
  'openWeights',
] as const;

export const modelOrders = ['recent', 'name', 'context', 'prompt', 'completion'] as const;

export const rateKeys = [
  'prompt',
  'completion',
  'input_cache_read',
  'input_cache_write',
  'input_cache_write_1h',
] as const;

export type Capability = (typeof capabilities)[number];
export type ModelOrder = (typeof modelOrders)[number];
export type RateKey = (typeof rateKeys)[number];

export type DirectoryFilters = {
  query: string;
  providers: readonly string[];
  capabilities: readonly Capability[];
  order: ModelOrder;
};

export const emptyFilters: DirectoryFilters = {
  query: '',
  providers: [],
  capabilities: [],
  order: 'recent',
};

const providers: Record<string, string> = {
  anthropic: 'Anthropic',
  deepseek: 'DeepSeek',
  'google-ai-studio': 'Google AI Studio',
  google: 'Google',
  meta: 'Meta',
  minimax: 'MiniMax',
  mistral: 'Mistral',
  mistralai: 'Mistral',
  moonshotai: 'Moonshot AI',
  nvidia: 'NVIDIA',
  openai: 'OpenAI',
  openrouter: 'OpenRouter',
  qwen: 'Qwen',
  tencent: 'Tencent',
  thinkingmachines: 'Thinking Machines',
  'x-ai': 'xAI',
  xai: 'xAI',
  xiaomi: 'Xiaomi',
  'z-ai': 'Z.ai',
  zai: 'Z.ai',
};

const numberFormat = new Intl.NumberFormat('it-IT', { maximumSignificantDigits: 12 });
const shortFormat = new Intl.NumberFormat('it-IT', { maximumFractionDigits: 2 });
const dateFormat = new Intl.DateTimeFormat('it-IT', { dateStyle: 'medium', timeZone: 'UTC' });

export function providerName(id: string) {
  return Object.hasOwn(providers, id) ? (providers[id] ?? id) : id;
}

export function modelName(model: ModelCatalogEntry) {
  return model.display_name?.trim() || model.id;
}

export function modelProvider(model: ModelCatalogEntry) {
  return model.owned_by ?? (model.id.includes('/') ? (model.id.split('/')[0] ?? null) : null);
}

export function modelInputs(model: ModelCatalogEntry) {
  return model.architecture?.input_modalities ?? null;
}

export function modelOutputs(model: ModelCatalogEntry) {
  return model.architecture?.output_modalities ?? null;
}

export function capabilityValue(model: ModelCatalogEntry, capability: Capability): boolean | null {
  const parameters = model.supported_parameters;
  switch (capability) {
    case 'openWeights':
      return model.open_weights ?? null;
    case 'reasoning':
      return parameters?.some((key) => key === 'reasoning' || key === 'include_reasoning') ?? null;
    case 'tools':
      return parameters?.includes('tools') ?? null;
    case 'structured':
      return parameters?.includes('structured_outputs') ?? null;
    case 'document':
      return (
        modelInputs(model)?.some((modality) => modality === 'document' || modality === 'file') ??
        null
      );
    default:
      return modelInputs(model)?.includes(capability) ?? null;
  }
}

export function priceRate(model: ModelCatalogEntry, key: RateKey) {
  return model.catalog_pricing?.[key] ?? null;
}

export function formatRate(model: ModelCatalogEntry, key: RateKey) {
  const rate = priceRate(model, key);
  return rate === null ? null : numberFormat.format(rate);
}

export function formatTokens(value: number | null | undefined, compact = false) {
  if (value == null) return null;
  if (!compact || value < 1000) return numberFormat.format(value);
  return value >= 1_000_000
    ? `${shortFormat.format(value / 1_000_000)} M`
    : `${shortFormat.format(value / 1000)} k`;
}

export function formatRelease(value: number | null | undefined) {
  if (value == null) return null;
  const date = new Date(value * 1000);
  return Number.isNaN(date.getTime()) ? null : dateFormat.format(date);
}

export function compareModelNames(left: ModelCatalogEntry, right: ModelCatalogEntry) {
  return (
    modelName(left).localeCompare(modelName(right), 'it', { numeric: true }) ||
    left.id.localeCompare(right.id, 'en')
  );
}

function compareNumbers(
  a: number | null | undefined,
  b: number | null | undefined,
  ascending: boolean,
) {
  if (a == null) return b == null ? 0 : 1;
  if (b == null) return -1;
  return ascending ? a - b : b - a;
}

export function filterDirectory(entries: readonly ModelCatalogEntry[], filters: DirectoryFilters) {
  const needle = filters.query.trim().toLocaleLowerCase('it');
  return entries
    .filter((model) => {
      if (model.type !== 'llm') return false;
      const provider = modelProvider(model);
      if (filters.providers.length && (provider === null || !filters.providers.includes(provider)))
        return false;
      if (
        needle &&
        ![modelName(model), model.id, provider === null ? '' : providerName(provider)].some(
          (value) => value.toLocaleLowerCase('it').includes(needle),
        )
      )
        return false;
      return filters.capabilities.every(
        (capability) => capabilityValue(model, capability) === true,
      );
    })
    .sort((left, right) => {
      switch (filters.order) {
        case 'recent':
          return (
            compareNumbers(left.created, right.created, false) || compareModelNames(left, right)
          );
        case 'context':
          return (
            compareNumbers(left.context_length, right.context_length, false) ||
            compareModelNames(left, right)
          );
        case 'prompt':
        case 'completion':
          return (
            compareNumbers(priceRate(left, filters.order), priceRate(right, filters.order), true) ||
            compareModelNames(left, right)
          );
        default:
          return compareModelNames(left, right);
      }
    });
}

export function listProviders(entries: readonly ModelCatalogEntry[]) {
  const ids = new Set<string>();
  for (const model of entries) {
    const id = modelProvider(model);
    if (model.type === 'llm' && id !== null) ids.add(id);
  }
  return [...ids].sort((a, b) => providerName(a).localeCompare(providerName(b), 'it'));
}

export function toggleValue<T>(values: readonly T[], value: T, limit = Infinity): readonly T[] {
  if (values.includes(value)) return values.filter((entry) => entry !== value);
  return values.length >= limit ? values : [...values, value];
}
