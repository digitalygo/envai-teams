import type { AgentToolEntry, ProjectTool } from './schemas';

export const builtinToolNames = [
  'read',
  'list',
  'stat',
  'write',
  'delete_file',
  'execute',
  'skill_read',
  'exa_search',
  'exa_contents',
  'calculator',
  'convert_units',
  'cron',
  'generate_image',
  'register_artifact',
  'delegate_task',
  'set_chat_title',
] as const;

const retiredToolNames = new Set([
  'wiki_read',
  'wiki_ls',
  'wiki_write',
  'skill_list',
  'skill_write',
  'delete_artifact',
]);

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
    if (!retiredToolNames.has(entry.name) && !names.includes(entry.name)) {
      names.push(entry.name);
    }
  }
  for (const tool of args.projectTools) {
    if (tool.kind === 'server' && !retiredToolNames.has(tool.name) && !names.includes(tool.name)) {
      names.push(tool.name);
    }
  }
  return names.map((name) => ({ value: name, label: name }));
}

export function selectedToolNames(entries: readonly AgentToolEntry[]): string[] {
  return [
    ...new Set(entries.map((entry) => entry.name).filter((name) => !retiredToolNames.has(name))),
  ];
}

export function reconcileToolEntries(
  baseline: readonly AgentToolEntry[],
  selectedNames: readonly string[],
): AgentToolEntry[] {
  const selected = new Set(selectedNames.filter((name) => !retiredToolNames.has(name)));
  const baselineNames = new Set(baseline.map((entry) => entry.name));
  const preserved = baseline.filter((entry) => selected.has(entry.name));
  const appended = selectedNames
    .filter((name) => selected.has(name) && !baselineNames.has(name))
    .map((name) => ({ name }));
  return [...preserved, ...appended];
}
