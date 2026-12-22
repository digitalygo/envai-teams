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

const estimateAmountSchema = z.string().regex(/^[0-9]{1,18}(?:\.[0-9]{1,12})?$/);

const modelCostPercentilesSchema = z.discriminatedUnion('status', [
  z.object({ status: z.literal('insufficient_data') }),
  z.object({
    status: z.literal('available'),
    p25: estimateAmountSchema,
    p75: estimateAmountSchema,
    p95: estimateAmountSchema,
    band: z.enum(['low', 'medium', 'high', 'very_high']),
  }),
]);

export const modelCostEstimateSchema = z.object({
  currency: z.literal('EUR'),
  aggregate: modelCostPercentilesSchema,
  by_reasoning: z.record(z.string().regex(/^[a-z][a-z0-9_-]{0,31}$/), modelCostPercentilesSchema),
});

export type ModelCostEstimate = z.infer<typeof modelCostEstimateSchema>;

const modelCacheReadSchema = z.object({
  percentage: z.number().min(0).max(100),
  measured_calls: z.number().int().positive(),
  window_days: z.number().int().positive(),
});

export const modelCatalogEntrySchema = z.looseObject({
  id: z.string().min(1),
  type: z.string(),
  display_name: z.string().nullish(),
  description: z.string().nullish().catch(null),
  owned_by: z.string().nullish().catch(null),
  created: z.number().int().nullish().catch(null),
  selectable: z.boolean().nullish().catch(null),
  context_length: z.number().int().positive().nullish().catch(null),
  max_completion_tokens: z.number().int().positive().nullish().catch(null),
  architecture: z
    .object({
      input_modalities: z.array(z.string()).nullish().catch(null),
      output_modalities: z.array(z.string()).nullish().catch(null),
    })
    .nullish()
    .catch(null),
  supported_parameters: z.array(z.string()).nullish().catch(null),
  catalog_pricing: z.record(z.string(), z.number().nonnegative()).nullish().catch(null),
  routing_only: z.array(z.string()).nullish().catch(null),
  open_weights: z.boolean().nullish().catch(null),
  deprecated: z.boolean().nullish(),
  cost_estimate: modelCostEstimateSchema.nullish().catch(null),
  observed_cache_read: modelCacheReadSchema.nullish().catch(null),
  observed_providers: z.array(z.string()).nullish().catch(null),
  observed_team_availability: z
    .object({
      percentage: z.number().min(0).max(100),
      successful_calls: z.number().int().nonnegative(),
      measured_calls: z.number().int().positive(),
      window_days: z.number().int().positive(),
    })
    .refine(
      ({ successful_calls, measured_calls, percentage }) =>
        successful_calls <= measured_calls &&
        Math.abs((successful_calls / measured_calls) * 100 - percentage) <= 0.010000000001,
    )
    .nullish()
    .catch(null),
  observed_team_performance: z
    .object({
      window_days: z.number().int().positive(),
      measured_turns: z.number().int().positive(),
      duration_p50_ms: z.number().positive(),
      duration_p95_ms: z.number().positive(),
    })
    .nullish()
    .catch(null),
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
