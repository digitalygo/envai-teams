import { z } from 'zod';
import { resetScheduleSchema } from '@/lib/billing/schemas';

export const apiKeyScopeSchema = z.literal('completions:write');

export type ApiKeyScope = z.infer<typeof apiKeyScopeSchema>;

export const apiKeyMetadataSchema = z.object({
  id: z.string().min(1),
  project_id: z.string().min(1),
  created_by_user_id: z.string().min(1).nullable(),
  name: z.string().min(1),
  scopes: z.array(apiKeyScopeSchema).min(1),
  expires_at: z.string().min(1).nullable(),
  revoked_at: z.string().min(1).nullable(),
  created_at: z.string().min(1),
});

export type ApiKeyMetadata = z.infer<typeof apiKeyMetadataSchema>;

export const apiKeyCreatedSchema = apiKeyMetadataSchema.extend({
  token: z.string().min(1),
});

export type ApiKeyCreated = z.infer<typeof apiKeyCreatedSchema>;

export const apiKeyExpirationSchema = z.enum([
  '1h',
  '1d',
  '7d',
  '30d',
  '90d',
  '180d',
  '1y',
  'never',
]);

export type ApiKeyExpiration = z.infer<typeof apiKeyExpirationSchema>;

export const apiKeySpendLimitSchema = z
  .object({
    amount: z.string().min(1).nullable(),
    reset: resetScheduleSchema.nullable(),
  })
  .strict();

export type ApiKeySpendLimit = z.infer<typeof apiKeySpendLimitSchema>;

export const apiKeyCreateBodySchema = z.object({
  name: z.string().min(1),
  expires_at: apiKeyExpirationSchema,
  spend_limit: apiKeySpendLimitSchema.optional(),
});

export type ApiKeyCreateBody = z.infer<typeof apiKeyCreateBodySchema>;
