import { z } from 'zod';
import { projectSchema, type Project } from '@/lib/tenancy/schemas';

export const projectResourceSchema = projectSchema;

export type ProjectResource = Project;

export const cleanupStatusSchema = z.enum(['pending', 'processing', 'completed', 'failed']);

export type CleanupStatus = z.infer<typeof cleanupStatusSchema>;

export const cleanupIntentSchema = z.object({
  id: z.string().min(1),
  kind: z.string().min(1),
  status: cleanupStatusSchema,
  attempts: z.number(),
  deadline_at: z.string().nullish(),
  started_at: z.string().nullish(),
  finished_at: z.string().nullish(),
  last_error_code: z.string().nullish(),
});

export type CleanupIntent = z.infer<typeof cleanupIntentSchema>;

export const projectCleanupSchema = z.object({
  resource_type: z.literal('project'),
  resource_id: z.string().min(1),
  cleanup: z.array(cleanupIntentSchema),
});

export type ProjectCleanup = z.infer<typeof projectCleanupSchema>;

export type ProjectCleanupOutcome = 'completed' | 'pending';

export function projectCleanupOutcome(cleanup: readonly CleanupIntent[]): ProjectCleanupOutcome {
  return cleanup.every((intent) => intent.status === 'completed') ? 'completed' : 'pending';
}
