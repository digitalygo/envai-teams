import { describe, expect, it } from 'vitest';
import {
  agentSchema,
  clientToolNames,
  containsForbiddenConfigKey,
  llmModelOptions,
  modelCatalogSchema,
} from '@/lib/agents/schemas';
import {
  testAgentEmptyLists,
  testAgentPrimary,
  testAgentStringPermissions,
} from './agents-fixtures';

describe('agentSchema', () => {
  it('parses a full agent resource', () => {
    const parsed = agentSchema.parse(testAgentPrimary);
    expect(parsed).toEqual(testAgentPrimary);
    expect(parsed.mode).toBe('primary');
  });

  it('keeps unknown properties of tool entries for round-trip', () => {
    const parsed = agentSchema.parse(testAgentPrimary);
    expect(parsed.tools_enabled[1]).toEqual({ name: 'wiki_search', source: 'kept' });
  });

  it('rejects an unknown mode', () => {
    expect(() => agentSchema.parse({ ...testAgentPrimary, mode: 'manager' })).toThrow();
  });

  it('accepts nullable model and description', () => {
    const parsed = agentSchema.parse({ ...testAgentPrimary, model: null, description: null });
    expect(parsed.model).toBeNull();
    expect(parsed.description).toBeNull();
  });

  it('accepts the real api empty list permissions and config', () => {
    const parsed = agentSchema.parse(testAgentEmptyLists);
    expect(parsed.permissions).toEqual([]);
    expect(parsed.config).toEqual([]);
  });

  it('accepts real api string list permissions next to object config', () => {
    const parsed = agentSchema.parse(testAgentStringPermissions);
    expect(parsed.permissions).toEqual(['chat:read', 'memory:write']);
  });

  it('accepts real api object permissions and config', () => {
    const parsed = agentSchema.parse(testAgentPrimary);
    expect(parsed.permissions).toEqual({ web: true });
    expect(parsed.config).toEqual({ style: 'conciso' });
  });

  it('rejects non-container permissions and config values', () => {
    expect(() => agentSchema.parse({ ...testAgentPrimary, permissions: 'web' })).toThrow();
    expect(() => agentSchema.parse({ ...testAgentPrimary, config: 3 })).toThrow();
    expect(() => agentSchema.parse({ ...testAgentPrimary, permissions: null })).toThrow();
  });
});

describe('modelCatalogSchema', () => {
  it('parses the unwrapped catalog envelope', () => {
    const parsed = modelCatalogSchema.parse({
      object: 'list',
      data: [{ id: 'openai/gpt-5', object: 'model', type: 'llm', display_name: 'GPT-5' }],
      defaults: { orchestrator: 'openai/gpt-5', subagent: null },
    });
    expect(parsed.data).toHaveLength(1);
    expect(parsed.defaults.orchestrator).toBe('openai/gpt-5');
  });

  it('keeps unknown entry properties', () => {
    const parsed = modelCatalogSchema.parse({
      object: 'list',
      data: [{ id: 'm', type: 'llm', pricing: { prompt: 1 } }],
      defaults: {},
    });
    expect(parsed.data[0]).toMatchObject({ id: 'm', pricing: { prompt: 1 } });
  });
});

describe('llmModelOptions', () => {
  it('returns only llm entries excluding teams', () => {
    const options = llmModelOptions([
      { id: 'a', type: 'llm' },
      { id: 'team_crm', type: 'team' },
      { id: 'b', type: 'llm' },
    ]);
    expect(options.map((entry) => entry.id)).toEqual(['a', 'b']);
  });
});

describe('clientToolNames', () => {
  it('maps client tools names only', () => {
    const names = clientToolNames([
      { id: '1', name: 'send_email', kind: 'client' },
      { id: '2', name: 'read', kind: 'server' },
      { id: '3', name: 'lookup_order', kind: 'client' },
    ]);
    expect(names).toEqual(['send_email', 'lookup_order']);
  });
});

describe('containsForbiddenConfigKey', () => {
  it('detects max_tokens at the top level', () => {
    expect(containsForbiddenConfigKey({ max_tokens: 100 })).toBe(true);
  });

  it('detects max_tokens case-insensitively at any depth', () => {
    expect(containsForbiddenConfigKey({ nested: { deeper: { MAX_TOKENS: 5 } } })).toBe(true);
  });

  it('detects max_tokens inside arrays', () => {
    expect(containsForbiddenConfigKey({ steps: [{ max_Tokens: 1 }] })).toBe(true);
  });

  it('accepts unrelated keys', () => {
    expect(containsForbiddenConfigKey({ style: 'conciso', limits: { turns: 3 } })).toBe(false);
  });

  it('accepts non-object values', () => {
    expect(containsForbiddenConfigKey('max_tokens')).toBe(false);
    expect(containsForbiddenConfigKey(null)).toBe(false);
  });
});
