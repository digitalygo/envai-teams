import { afterEach, describe, expect, it } from 'vitest';
import {
  agentCreatePayload,
  agentFormIssues,
  agentFormStateFromAgent,
  agentUpdatePayload,
  appendToolEntry,
  canEditChatTitlePermission,
  chatTitlePermission,
  emptyAgentFormState,
  isAgentFormDirty,
  parseJsonContainer,
  removeToolEntry,
  renameToolEntry,
  setChatTitlePermission,
  stableJsonText,
} from '@/lib/agents/agent-form-state';
import { setTenancyMock } from './helpers';
import {
  testAgentDuplicateTools,
  testAgentEmptyLists,
  testAgentForbiddenConfig,
  testAgentPrimary,
  testAgentStringPermissions,
} from './agents-fixtures';

afterEach(() => {
  setTenancyMock();
});

describe('chat title permission', () => {
  it.each([
    '[]',
    '{}',
    '{"set_chat_title":true}',
    '{"read":false}',
    '{"set_chat_title":null}',
    '{"set_chat_title":"false"}',
    '{"set_chat_title":0}',
  ])('defaults to enabled for %s without modifying stored permissions', (text) => {
    expect(chatTitlePermission(text)).toBe(true);
    expect(canEditChatTitlePermission(text)).toBe(true);
    expect(setChatTitlePermission(text, true)).toBe(text);
  });

  it('flips the exact key, retaining every unrelated permission and default payload semantics', () => {
    const original = '{"read":false,"nested":{"future":1},"opaque":["value"]}';
    const disabled = setChatTitlePermission(original, false);
    expect(JSON.parse(disabled)).toEqual({
      read: false,
      nested: { future: 1 },
      opaque: ['value'],
      set_chat_title: false,
    });
    expect(chatTitlePermission(disabled)).toBe(false);
    expect(setChatTitlePermission(disabled, false)).toBe(disabled);
    expect(JSON.parse(setChatTitlePermission(disabled, true))).toEqual({
      read: false,
      nested: { future: 1 },
      opaque: ['value'],
      set_chat_title: true,
    });
    const creation = emptyAgentFormState();
    expect(agentCreatePayload(creation).permissions).toEqual([]);
    expect(
      agentCreatePayload({
        ...creation,
        permissionsText: setChatTitlePermission(creation.permissionsText, false),
      }).permissions,
    ).toEqual({ set_chat_title: false });
  });

  it.each(['{broken', 'null'])('does not overwrite ambiguous or invalid JSON %s', (text) => {
    expect(chatTitlePermission(text)).toBeNull();
    expect(canEditChatTitlePermission(text)).toBe(false);
    expect(setChatTitlePermission(text, false)).toBe(text);
    expect(setChatTitlePermission(text, true)).toBe(text);
  });
  it('reflects legacy enabled permission without converting a nonempty list', () => {
    const list = '["opaque"]';
    expect(chatTitlePermission(list)).toBe(true);
    expect(canEditChatTitlePermission(list)).toBe(false);
    expect(setChatTitlePermission(list, false)).toBe(list);
    expect(setChatTitlePermission(list, true)).toBe(list);
  });

  it('can explicitly replace a legacy nonboolean key while preserving other values', () => {
    expect(
      JSON.parse(setChatTitlePermission('{"set_chat_title":"false","read":true}', false)),
    ).toEqual({ set_chat_title: false, read: true });
  });
});

describe('agentFormStateFromAgent', () => {
  it('maps every agent field including opaque json text', () => {
    const state = agentFormStateFromAgent(testAgentPrimary);
    expect(state).toEqual({
      name: testAgentPrimary.name,
      description: testAgentPrimary.description,
      systemPrompt: testAgentPrimary.system_prompt,
      model: testAgentPrimary.model,
      mode: 'primary',
      toolsEnabled: testAgentPrimary.tools_enabled,
      externalToolsEnabled: testAgentPrimary.external_tools_enabled,
      permissionsText: stableJsonText(testAgentPrimary.permissions),
      canWriteKnowledge: true,
      canWriteSkills: false,
      configText: stableJsonText(testAgentPrimary.config),
    });
  });

  it('normalizes null model and description to empty strings', () => {
    const state = agentFormStateFromAgent({
      ...testAgentPrimary,
      model: null,
      description: null,
    });
    expect(state.model).toBe('');
    expect(state.description).toBe('');
  });
});

describe('emptyAgentFormState', () => {
  it('starts with a primary mode and empty json containers matching the real api shape', () => {
    const state = emptyAgentFormState();
    expect(state.mode).toBe('primary');
    expect(state.permissionsText).toBe('[]');
    expect(state.configText).toBe('[]');
    expect(isAgentFormDirty(state, emptyAgentFormState())).toBe(false);
  });
});

describe('isAgentFormDirty', () => {
  it('detects a prompt change and ignores formatting-only json changes', () => {
    const initial = agentFormStateFromAgent(testAgentPrimary);
    expect(isAgentFormDirty(initial, initial)).toBe(false);

    const reformatted = {
      ...initial,
      permissionsText: JSON.stringify(testAgentPrimary.permissions),
    };
    expect(isAgentFormDirty(reformatted, initial)).toBe(false);

    const changedPrompt = { ...initial, systemPrompt: 'altro prompt' };
    expect(isAgentFormDirty(changedPrompt, initial)).toBe(true);
  });

  it('treats broken json as a change', () => {
    const initial = agentFormStateFromAgent(testAgentPrimary);
    const broken = { ...initial, configText: '{not json' };
    expect(isAgentFormDirty(broken, initial)).toBe(true);
  });
});

describe('agentFormIssues', () => {
  it('requires name and prompt', () => {
    const issues = agentFormIssues(emptyAgentFormState());
    expect(issues).toEqual(['nameRequired', 'promptRequired']);
  });

  it('reports invalid permissions json', () => {
    const state = {
      ...emptyAgentFormState(),
      name: 'a',
      systemPrompt: 'p',
      permissionsText: '{nope',
    };
    expect(agentFormIssues(state)).toEqual(['permissionsInvalid']);
  });

  it('reports invalid config json', () => {
    const state = { ...emptyAgentFormState(), name: 'a', systemPrompt: 'p', configText: 'nope' };
    expect(agentFormIssues(state)).toEqual(['configInvalid']);
  });

  it('rejects nested case-insensitive max_tokens without touching the server', () => {
    const state = {
      ...emptyAgentFormState(),
      name: 'a',
      systemPrompt: 'p',
      configText: '{"limits":{"MAX_tokens":10}}',
    };
    expect(agentFormIssues(state)).toEqual(['configForbiddenKey']);
  });

  it('accepts a valid complete state', () => {
    expect(agentFormIssues(agentFormStateFromAgent(testAgentPrimary))).toEqual([]);
  });
});

describe('agentCreatePayload', () => {
  it('sends the full body with explicit nulls', () => {
    const state = {
      ...emptyAgentFormState(),
      name: 'nuovo',
      description: 'desc',
      systemPrompt: 'prompt',
      model: 'openai/gpt-5',
      mode: 'subagent' as const,
      toolsEnabled: [{ name: 'read' }],
      canWriteSkills: true,
    };
    expect(agentCreatePayload(state)).toEqual({
      name: 'nuovo',
      description: 'desc',
      system_prompt: 'prompt',
      model: 'openai/gpt-5',
      mode: 'subagent',
      tools_enabled: [{ name: 'read' }],
      external_tools_enabled: [],
      permissions: [],
      can_write_knowledge: false,
      can_write_skills: true,
      config: [],
    });
  });

  it('maps empty model and description to null', () => {
    const payload = agentCreatePayload({
      ...emptyAgentFormState(),
      name: 'n',
      systemPrompt: 'p',
    });
    expect(payload.model).toBeNull();
    expect(payload.description).toBeNull();
  });
});

describe('agentUpdatePayload', () => {
  it('returns null when nothing changed', () => {
    const state = agentFormStateFromAgent(testAgentPrimary);
    expect(agentUpdatePayload(testAgentPrimary, state)).toBeNull();
  });

  it('sends only the changed prompt so an out-of-catalog model does not block', () => {
    const state = { ...agentFormStateFromAgent(testAgentPrimary), systemPrompt: 'solo prompt' };
    expect(agentUpdatePayload(testAgentPrimary, state)).toEqual({
      system_prompt: 'solo prompt',
    });
  });

  it('clears the model with an explicit null', () => {
    const state = { ...agentFormStateFromAgent(testAgentPrimary), model: '' };
    expect(agentUpdatePayload(testAgentPrimary, state)).toEqual({ model: null });
  });

  it('clears the description with an explicit null', () => {
    const state = { ...agentFormStateFromAgent(testAgentPrimary), description: '' };
    expect(agentUpdatePayload(testAgentPrimary, state)).toEqual({ description: null });
  });

  it('includes tools with their extra properties preserved', () => {
    const state = agentFormStateFromAgent(testAgentPrimary);
    const next = [...state.toolsEnabled, { name: 'execute' }];
    const payload = agentUpdatePayload(testAgentPrimary, { ...state, toolsEnabled: next });
    expect(payload).toEqual({
      tools_enabled: [
        { name: 'read' },
        { name: 'wiki_search', source: 'kept' },
        { name: 'execute' },
      ],
    });
  });

  it('ignores json formatting but sends parsed values when content changes', () => {
    const state = agentFormStateFromAgent(testAgentPrimary);
    const reformatted = {
      ...state,
      configText: JSON.stringify(testAgentPrimary.config),
    };
    expect(agentUpdatePayload(testAgentPrimary, reformatted)).toBeNull();

    const changed = { ...state, configText: '{"style":"dettagliato"}' };
    expect(agentUpdatePayload(testAgentPrimary, changed)).toEqual({
      config: { style: 'dettagliato' },
    });
  });

  it('sends boolean and mode flips', () => {
    const state = {
      ...agentFormStateFromAgent(testAgentPrimary),
      canWriteSkills: true,
      mode: 'subagent' as const,
    };
    expect(agentUpdatePayload(testAgentPrimary, state)).toEqual({
      can_write_skills: true,
      mode: 'subagent',
    });
  });
});

describe('tool entry helpers', () => {
  it('renames an entry while keeping its extra properties', () => {
    const renamed = renameToolEntry(testAgentPrimary.tools_enabled, 1, 'wiki_list_categories');
    expect(renamed[1]).toEqual({ name: 'wiki_list_categories', source: 'kept' });
    expect(renamed[0]).toEqual({ name: 'read' });
  });

  it('removes and appends entries', () => {
    const removed = removeToolEntry(testAgentPrimary.tools_enabled, 0);
    expect(removed).toEqual([{ name: 'wiki_search', source: 'kept' }]);
    const appended = appendToolEntry(removed, 'execute');
    expect(appended).toEqual([{ name: 'wiki_search', source: 'kept' }, { name: 'execute' }]);
  });
});

describe('real api json containers', () => {
  it('keeps a loaded forbidden config intact and flags it as a blocking issue', () => {
    const state = agentFormStateFromAgent(testAgentForbiddenConfig);
    expect(state.configText).toBe(stableJsonText(testAgentForbiddenConfig.config));
    expect(agentFormIssues(state)).toEqual(['configForbiddenKey']);
    const promptOnly = { ...state, systemPrompt: 'altro prompt' };
    expect(agentUpdatePayload(testAgentForbiddenConfig, promptOnly)).toEqual({
      system_prompt: 'altro prompt',
    });
    expect(agentUpdatePayload(testAgentForbiddenConfig, promptOnly)).not.toHaveProperty('config');
  });

  it('round-trips duplicated tool entries with their metadata in the dirty check', () => {
    const state = agentFormStateFromAgent(testAgentDuplicateTools);
    expect(isAgentFormDirty(state, state)).toBe(false);
    const withoutRead = {
      ...state,
      toolsEnabled: state.toolsEnabled.filter((entry) => entry.name !== 'read'),
    };
    expect(isAgentFormDirty(withoutRead, state)).toBe(true);
  });

  it('maps empty list permissions and config from the real api without changes', () => {
    const state = agentFormStateFromAgent(testAgentEmptyLists);
    expect(state.permissionsText).toBe('[]');
    expect(state.configText).toBe('[]');
    expect(agentFormIssues(state)).toEqual([]);
    expect(agentUpdatePayload(testAgentEmptyLists, state)).toBeNull();
  });

  it('maps string list permissions from the real api and preserves them on untouched updates', () => {
    const state = agentFormStateFromAgent(testAgentStringPermissions);
    expect(state.permissionsText).toBe('[\n  "chat:read",\n  "memory:write"\n]');
    expect(agentFormIssues(state)).toEqual([]);
    const promptOnly = { ...state, systemPrompt: 'altro prompt' };
    expect(agentUpdatePayload(testAgentStringPermissions, promptOnly)).toEqual({
      system_prompt: 'altro prompt',
    });
  });

  it('sends the json container the user typed without normalizing arrays to objects', () => {
    const state = {
      ...agentFormStateFromAgent(testAgentEmptyLists),
      permissionsText: '["chat:read"]',
      configText: '[]',
    };
    expect(agentUpdatePayload(testAgentEmptyLists, state)).toEqual({
      permissions: ['chat:read'],
    });
  });

  it('sends object config changes while empty list config stays untouched', () => {
    const state = {
      ...agentFormStateFromAgent(testAgentStringPermissions),
      configText: '{"style":"conciso"}',
    };
    expect(agentUpdatePayload(testAgentStringPermissions, state)).toEqual({
      config: { style: 'conciso' },
    });
  });

  it('rejects non-container json values for permissions and config', () => {
    const state = {
      ...emptyAgentFormState(),
      name: 'a',
      systemPrompt: 'p',
      permissionsText: 'true',
      configText: '"testo"',
    };
    expect(agentFormIssues(state)).toEqual(['permissionsInvalid', 'configInvalid']);
  });
});

describe('parseJsonContainer', () => {
  it('accepts json objects and arrays only', () => {
    expect(parseJsonContainer('{"a":1}')).toEqual({ ok: true, value: { a: 1 } });
    expect(parseJsonContainer('[]')).toEqual({ ok: true, value: [] });
    expect(parseJsonContainer('["chat:read"]')).toEqual({ ok: true, value: ['chat:read'] });
    expect(parseJsonContainer('null')).toEqual({ ok: false });
    expect(parseJsonContainer('3')).toEqual({ ok: false });
    expect(parseJsonContainer('"testo"')).toEqual({ ok: false });
    expect(parseJsonContainer('broken')).toEqual({ ok: false });
  });
});
