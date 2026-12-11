import { z } from 'zod';

export const chatSchema = z.object({
  id: z.string().min(1),
  workspace_id: z.string().min(1),
  project_id: z.string().min(1),
  team_id: z.string().min(1),
  title: z.string().nullable(),
  created_at: z.string(),
  updated_at: z.string(),
});

export type TestChat = z.infer<typeof chatSchema>;

export const chatCapabilitiesSchema = z.object({
  protocol_version: z.literal(3),
  contract_version: z.literal(3),
  supported_contract_versions: z.array(z.number()).refine((versions) => versions.includes(3)),
  legacy_v2_mode: z.string(),
  families: z.array(z.string()),
  event_types: z.array(z.string()),
  tool_kinds: z.array(z.string()),
  features: z.array(z.string()),
});

export type ChatCapabilities = z.infer<typeof chatCapabilitiesSchema>;
