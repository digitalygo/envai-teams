import { describe, expect, it } from 'vitest';
import { modelCatalogEntrySchema, type ModelCatalogEntry } from '@/lib/agents/schemas';
import {
  capabilityValue,
  emptyFilters,
  filterDirectory,
  formatRate,
  formatRelease,
  formatTokens,
  listProviders,
  modelName,
  modelOutputs,
  modelProvider,
  providerName,
  toggleValue,
} from '@/lib/models/directory';

function model(id: string, fields: Partial<ModelCatalogEntry> = {}): ModelCatalogEntry {
  return { id, type: 'llm', ...fields };
}

const imageTools = model('openai/vision', {
  owned_by: 'openai',
  display_name: ' Vision  ',
  created: 1_767_225_600,
  context_length: 1_048_576,
  architecture: { input_modalities: ['text', 'image', 'file'], output_modalities: ['text'] },
  supported_parameters: ['tools', 'structured_outputs', 'reasoning'],
  catalog_pricing: { prompt: 0, completion: 2 },
  open_weights: false,
  routing_only: [],
});
const imageOnly = model('anthropic/vision', {
  created: 1_767_225_601,
  context_length: 10_000,
  architecture: { input_modalities: ['image', 'audio'], output_modalities: ['text'] },
  supported_parameters: [],
  catalog_pricing: { prompt: 1.5, completion: 0.4 },
  open_weights: true,
});
const textTools = model('deepseek/text', { supported_parameters: ['tools'] });
const team = model('envai/team', { type: 'team' });

describe('model directory selectors', () => {
  it('combines capabilities with AND, providers with OR and excludes teams', () => {
    const entries = [team, imageTools, imageOnly, textTools];
    expect(
      filterDirectory(entries, {
        ...emptyFilters,
        capabilities: ['image', 'tools'],
        providers: ['anthropic', 'openai'],
      }),
    ).toEqual([imageTools]);
    expect(
      filterDirectory(entries, { ...emptyFilters, capabilities: ['audio', 'openWeights'] }),
    ).toEqual([imageOnly]);
    expect(
      filterDirectory(entries, { ...emptyFilters, providers: ['anthropic', 'deepseek'] }),
    ).toEqual([imageOnly, textTools]);
    expect(filterDirectory(entries, { ...emptyFilters, query: '  OpenAI ' })).toEqual([imageTools]);
    expect(listProviders(entries)).toEqual(['anthropic', 'deepseek', 'openai']);
  });

  it('sorts by newest, name, limits and each tariff with unknowns last', () => {
    const entries = [textTools, imageTools, imageOnly];
    expect(filterDirectory(entries, emptyFilters)).toEqual([imageOnly, imageTools, textTools]);
    expect(filterDirectory(entries, { ...emptyFilters, order: 'context' })).toEqual([
      imageTools,
      imageOnly,
      textTools,
    ]);
    expect(filterDirectory(entries, { ...emptyFilters, order: 'prompt' })).toEqual([
      imageTools,
      imageOnly,
      textTools,
    ]);
    expect(filterDirectory(entries, { ...emptyFilters, order: 'completion' })).toEqual([
      imageOnly,
      imageTools,
      textTools,
    ]);
    expect(filterDirectory(entries, { ...emptyFilters, order: 'name' })).toEqual([
      imageOnly,
      textTools,
      imageTools,
    ]);
    const a = model('x/a', { display_name: 'Same' });
    const b = model('x/b', { display_name: 'Same' });
    expect(filterDirectory([b, a], emptyFilters)).toEqual([a, b]);
  });

  it('distinguishes known false, absent metadata, zero prices and configured routing', () => {
    const parsed = modelCatalogEntrySchema.parse(imageTools);
    expect(parsed.routing_only).toEqual([]);
    expect(parsed.open_weights).toBe(false);
    expect(modelCatalogEntrySchema.parse(textTools).routing_only).toBeUndefined();
    expect(capabilityValue(imageTools, 'document')).toBe(true);
    expect(capabilityValue(imageTools, 'structured')).toBe(true);
    expect(capabilityValue(imageTools, 'video')).toBe(false);
    expect(capabilityValue(imageTools, 'reasoning')).toBe(true);
    expect(capabilityValue(textTools, 'openWeights')).toBeNull();
    expect(capabilityValue(textTools, 'image')).toBeNull();
    expect(formatRate(parsed, 'prompt')).toBe('0');
    expect(formatRate(textTools, 'completion')).toBeNull();
    expect(modelOutputs(imageTools)).toEqual(['text']);
    expect(modelOutputs(textTools)).toBeNull();
    expect(modelProvider(model('standalone'))).toBeNull();
    expect(modelName(imageTools)).toBe('Vision');
    expect(providerName('provider-test')).toBe('provider-test');
    expect(formatTokens(1_048_576, true)).toBe('1,05 M');
    expect(formatTokens(1_048_576)).toBe('1.048.576');
    expect(formatTokens(12_000, true)).toBe('12 k');
    expect(formatTokens(900, true)).toBe('900');
    expect(formatTokens(null)).toBeNull();
    expect(formatRelease(1_767_225_600)).toBe('1 gen 2026');
    expect(formatRelease(Number.MAX_SAFE_INTEGER)).toBeNull();
    expect(formatRelease(null)).toBeNull();
    expect(toggleValue([1, 2, 3], 4, 3)).toEqual([1, 2, 3]);
    expect(toggleValue([1, 2, 3], 2)).toEqual([1, 3]);
    expect(toggleValue([1], 2)).toEqual([1, 2]);
  });
});
