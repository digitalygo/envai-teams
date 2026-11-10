import type { AgentToolEntry, ProjectTool } from './schemas';

export const builtinToolNames = [
  'read',
  'list',
  'stat',
  'write',
  'execute',
  'wiki_read',
  'wiki_ls',
  'wiki_write',
  'skill_read',
  'skill_list',
  'skill_write',
  'exa_search',
  'exa_contents',
  'calculator',
  'convert_units',
  'cron',
  'delegate_task',
  'set_chat_title',
] as const;

export type ToolSelectOption = {
  value: string;
  label: string;
};

export function toolSelectOptions(args: {
  projectTools: readonly ProjectTool[];
  storedEntries: readonly AgentToolEntry[];
}): ToolSelectOption[] {
  const names: string[] = [...builtinToolNames];
  for (const entry of args.storedEntries) {
    if (!names.includes(entry.name)) {
      names.push(entry.name);
    }
  }
  for (const tool of args.projectTools) {
    if (tool.kind === 'server' && !names.includes(tool.name)) {
      names.push(tool.name);
    }
  }
  return names.map((name) => ({ value: name, label: name }));
}

export function selectedToolNames(entries: readonly AgentToolEntry[]): string[] {
  return [...new Set(entries.map((entry) => entry.name))];
}

export function reconcileToolEntries(
  baseline: readonly AgentToolEntry[],
  selectedNames: readonly string[],
): AgentToolEntry[] {
  const selected = new Set(selectedNames);
  const baselineNames = new Set(baseline.map((entry) => entry.name));
  const preserved = baseline.filter((entry) => selected.has(entry.name));
  const appended = selectedNames
    .filter((name) => !baselineNames.has(name))
    .map((name) => ({ name }));
  return [...preserved, ...appended];
}
