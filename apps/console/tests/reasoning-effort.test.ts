import { describe, expect, it } from 'vitest';
import {
  recordedReasoningEffort,
  recordedReasoningEffortSchema,
} from '@/lib/models/reasoning-effort';

describe('recorded reasoning effort', () => {
  it.each(['default', 'none', 'minimal', 'low', 'medium', 'high', 'xhigh', 'max'])(
    'preserves %s without mapping it',
    (value) => {
      expect(recordedReasoningEffort(value)).toBe(value);
      expect(recordedReasoningEffortSchema.parse(value)).toBe(value);
    },
  );

  it('does not infer unknown, missing, or malformed effort', () => {
    for (const value of [
      undefined,
      null,
      '',
      'MAX',
      'private-prompt',
      42,
      true,
      ['max'],
      { secret: 'private' },
    ]) {
      expect(recordedReasoningEffort(value)).toBeNull();
      expect(recordedReasoningEffortSchema.safeParse(value).success).toBe(false);
    }
  });
});
