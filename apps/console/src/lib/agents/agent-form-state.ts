import {
  containsForbiddenConfigKey,
  type Agent,
  type AgentMode,
  type AgentToolEntry,
  type JsonContainer,
} from './schemas';

export type AgentFormState = {
  name: string;
  description: string;
  systemPrompt: string;
  model: string;
  mode: AgentMode;
  toolsEnabled: AgentToolEntry[];
  externalToolsEnabled: AgentToolEntry[];
  permissionsText: string;
  canWriteKnowledge: boolean;
  canWriteSkills: boolean;
  configText: string;
};

export type AgentFormIssue =
  'nameRequired' | 'promptRequired' | 'permissionsInvalid' | 'configInvalid' | 'configForbiddenKey';

export type AgentRequestBody = Record<string, unknown>;

export function stableJsonText(value: unknown): string {
  return JSON.stringify(value, null, 2);
}

export function parseJsonContainer(
  text: string,
): { ok: true; value: JsonContainer } | { ok: false } {
  try {
    const parsed = JSON.parse(text) as unknown;
    if (typeof parsed === 'object' && parsed !== null) {
      return { ok: true, value: parsed as JsonContainer };
    }
    return { ok: false };
  } catch {
    return { ok: false };
  }
}

export function chatTitlePermission(text: string): boolean | null {
  const permissions = parseJsonContainer(text);
  if (!permissions.ok) {
    return null;
  }
  return Array.isArray(permissions.value) || permissions.value.set_chat_title !== false;
}

export function canEditChatTitlePermission(text: string): boolean {
  const permissions = parseJsonContainer(text);
  return permissions.ok && (!Array.isArray(permissions.value) || permissions.value.length === 0);
}

export function setChatTitlePermission(text: string, enabled: boolean): string {
  const permissions = parseJsonContainer(text);
  if (!permissions.ok || (Array.isArray(permissions.value) && permissions.value.length !== 0)) {
    return text;
  }
  const values = Array.isArray(permissions.value) ? {} : permissions.value;
  if ((values.set_chat_title !== false) === enabled) {
    return text;
  }
  return stableJsonText({ ...values, set_chat_title: enabled });
}

export function emptyAgentFormState(): AgentFormState {
  return {
    name: '',
    description: '',
    systemPrompt: '',
    model: '',
    mode: 'primary',
    toolsEnabled: [],
    externalToolsEnabled: [],
    permissionsText: stableJsonText([]),
    canWriteKnowledge: false,
    canWriteSkills: false,
    configText: stableJsonText([]),
  };
}

export function agentFormStateFromAgent(agent: Agent): AgentFormState {
  return {
    name: agent.name,
    description: agent.description ?? '',
    systemPrompt: agent.system_prompt,
    model: agent.model ?? '',
    mode: agent.mode,
    toolsEnabled: agent.tools_enabled.map((entry) => ({ ...entry })),
    externalToolsEnabled: agent.external_tools_enabled.map((entry) => ({ ...entry })),
    permissionsText: stableJsonText(agent.permissions),
    canWriteKnowledge: agent.can_write_knowledge,
    canWriteSkills: agent.can_write_skills,
    configText: stableJsonText(agent.config),
  };
}

function formValue(state: AgentFormState): unknown {
  const permissions = parseJsonContainer(state.permissionsText);
  const config = parseJsonContainer(state.configText);
  return {
    name: state.name,
    description: state.description,
    systemPrompt: state.systemPrompt,
    model: state.model,
    mode: state.mode,
    toolsEnabled: state.toolsEnabled,
    externalToolsEnabled: state.externalToolsEnabled,
    permissions: permissions.ok ? permissions.value : state.permissionsText,
    canWriteKnowledge: state.canWriteKnowledge,
    canWriteSkills: state.canWriteSkills,
    config: config.ok ? config.value : state.configText,
  };
}

export function isAgentFormDirty(state: AgentFormState, initial: AgentFormState): boolean {
  return JSON.stringify(formValue(state)) !== JSON.stringify(formValue(initial));
}

export function agentFormIssues(state: AgentFormState): AgentFormIssue[] {
  const issues: AgentFormIssue[] = [];
  if (state.name.trim() === '') {
    issues.push('nameRequired');
  }
  if (state.systemPrompt.trim() === '') {
    issues.push('promptRequired');
  }
  const permissions = parseJsonContainer(state.permissionsText);
  if (!permissions.ok) {
    issues.push('permissionsInvalid');
  }
  const config = parseJsonContainer(state.configText);
  if (!config.ok) {
    issues.push('configInvalid');
  } else if (containsForbiddenConfigKey(config.value)) {
    issues.push('configForbiddenKey');
  }
  return issues;
}

export function agentCreatePayload(state: AgentFormState): AgentRequestBody {
  const permissions = parseJsonContainer(state.permissionsText);
  const config = parseJsonContainer(state.configText);
  return {
    name: state.name,
    description: state.description === '' ? null : state.description,
    system_prompt: state.systemPrompt,
    model: state.model === '' ? null : state.model,
    mode: state.mode,
    tools_enabled: state.toolsEnabled,
    external_tools_enabled: state.externalToolsEnabled,
    permissions: permissions.ok ? permissions.value : [],
    can_write_knowledge: state.canWriteKnowledge,
    can_write_skills: state.canWriteSkills,
    config: config.ok ? config.value : [],
  };
}

function canonical(value: unknown): string {
  return JSON.stringify(value);
}

export function agentUpdatePayload(agent: Agent, state: AgentFormState): AgentRequestBody | null {
  const body: AgentRequestBody = {};
  const nextDescription = state.description === '' ? null : state.description;
  if (nextDescription !== (agent.description ?? null)) {
    body.description = nextDescription;
  }
  if (state.name !== agent.name) {
    body.name = state.name;
  }
  if (state.systemPrompt !== agent.system_prompt) {
    body.system_prompt = state.systemPrompt;
  }
  const nextModel = state.model === '' ? null : state.model;
  if (nextModel !== (agent.model ?? null)) {
    body.model = nextModel;
  }
  if (state.mode !== agent.mode) {
    body.mode = state.mode;
  }
  if (canonical(state.toolsEnabled) !== canonical(agent.tools_enabled)) {
    body.tools_enabled = state.toolsEnabled;
  }
  if (canonical(state.externalToolsEnabled) !== canonical(agent.external_tools_enabled)) {
    body.external_tools_enabled = state.externalToolsEnabled;
  }
  const permissions = parseJsonContainer(state.permissionsText);
  if (permissions.ok && canonical(permissions.value) !== canonical(agent.permissions)) {
    body.permissions = permissions.value;
  }
  if (state.canWriteKnowledge !== agent.can_write_knowledge) {
    body.can_write_knowledge = state.canWriteKnowledge;
  }
  if (state.canWriteSkills !== agent.can_write_skills) {
    body.can_write_skills = state.canWriteSkills;
  }
  const config = parseJsonContainer(state.configText);
  if (config.ok && canonical(config.value) !== canonical(agent.config)) {
    body.config = config.value;
  }
  return Object.keys(body).length === 0 ? null : body;
}

export function renameToolEntry(
  entries: readonly AgentToolEntry[],
  index: number,
  name: string,
): AgentToolEntry[] {
  return entries.map((entry, position) => (position === index ? { ...entry, name } : entry));
}

export function removeToolEntry(
  entries: readonly AgentToolEntry[],
  index: number,
): AgentToolEntry[] {
  return entries.filter((_, position) => position !== index);
}

export function appendToolEntry(
  entries: readonly AgentToolEntry[],
  name: string,
): AgentToolEntry[] {
  return [...entries, { name }];
}
