import { z } from 'zod';

export const recordedReasoningEffortSchema = z.enum([
  'default',
  'none',
  'minimal',
  'low',
  'medium',
  'high',
  'xhigh',
  'max',
]);

export function recordedReasoningEffort(value: unknown) {
  const result = recordedReasoningEffortSchema.safeParse(value);
  return result.success ? result.data : null;
}
