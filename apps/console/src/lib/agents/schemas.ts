import { z } from 'zod';

export const agentModeSchema = z.enum(['primary', 'subagent']);

export type AgentMode = z.infer<typeof agentModeSchema>;

export const jsonContainerSchema = z.union([
  z.record(z.string(), z.unknown()),
  z.array(z.unknown()),
]);

export type JsonContainer = z.infer<typeof jsonContainerSchema>;

export const agentToolEntrySchema = z.looseObject({ name: z.string() });

export type AgentToolEntry = z.infer<typeof agentToolEntrySchema>;

export const agentSchema = z.object({
  id: z.string().min(1),
  project_id: z.string().min(1),
  created_by_user_id: z.string().nullish(),
  name: z.string(),
  description: z.string().nullish(),
  system_prompt: z.string(),
  model: z.string().nullish(),
  mode: agentModeSchema,
  tools_enabled: z.array(agentToolEntrySchema),
  external_tools_enabled: z.array(agentToolEntrySchema),
  permissions: jsonContainerSchema,
  can_write_knowledge: z.boolean(),
  can_write_skills: z.boolean(),
  config: jsonContainerSchema,
  created_at: z.string(),
  updated_at: z.string(),
});

export type Agent = z.infer<typeof agentSchema>;

export const modelCatalogEntrySchema = z.looseObject({
  id: z.string().min(1),
  type: z.string(),
  display_name: z.string().nullish(),
  deprecated: z.boolean().nullish(),
});

export type ModelCatalogEntry = z.infer<typeof modelCatalogEntrySchema>;

export const modelCatalogSchema = z.object({
  object: z.string(),
  data: z.array(modelCatalogEntrySchema),
  defaults: z.looseObject({
    orchestrator: z.string().nullish(),
    subagent: z.string().nullish(),
  }),
});

export type ModelCatalog = z.infer<typeof modelCatalogSchema>;

export const projectToolSchema = z.looseObject({
  id: z.string().min(1),
  name: z.string().min(1),
  kind: z.string(),
  description: z.string().nullish(),
});

export type ProjectTool = z.infer<typeof projectToolSchema>;

export function llmModelOptions(data: readonly ModelCatalogEntry[]): ModelCatalogEntry[] {
  return data.filter((entry) => entry.type === 'llm');
}

export function clientToolNames(tools: readonly ProjectTool[]): string[] {
  return tools.filter((tool) => tool.kind === 'client').map((tool) => tool.name);
}

const forbiddenConfigKeyPattern = /^max_tokens$/i;

export function containsForbiddenConfigKey(value: unknown): boolean {
  if (Array.isArray(value)) {
    return value.some(containsForbiddenConfigKey);
  }
  if (typeof value === 'object' && value !== null) {
    return Object.entries(value).some(
      ([key, nested]) => forbiddenConfigKeyPattern.test(key) || containsForbiddenConfigKey(nested),
    );
  }
  return false;
}
