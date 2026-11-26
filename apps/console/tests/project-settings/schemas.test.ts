import { describe, expect, it } from 'vitest';
import {
  cleanupIntentSchema,
  projectCleanupOutcome,
  projectCleanupSchema,
  projectResourceSchema,
  type CleanupIntent,
} from '@/lib/project-settings/schemas';
import { fixtureProjectCleanup, fixtureProjectResource } from './fixtures';

function completedIntent(overrides: Partial<CleanupIntent> = {}): CleanupIntent {
  return {
    id: 'ccl_01j5cleanupintent00000a',
    kind: 'project',
    status: 'completed',
    attempts: 1,
    deadline_at: null,
    started_at: null,
    finished_at: null,
    last_error_code: null,
    ...overrides,
  };
}

describe('projectResourceSchema', () => {
  it('accepts every project resource field', () => {
    expect(projectResourceSchema.parse(fixtureProjectResource())).toEqual(fixtureProjectResource());
  });

  it('rejects a project without identity fields', () => {
    expect(() => projectResourceSchema.parse({ name: 'Senza identità' })).toThrow();
    expect(() => projectResourceSchema.parse(fixtureProjectResource({ id: '' }))).toThrow();
  });
});

describe('cleanupIntentSchema', () => {
  it.each(['pending', 'processing', 'completed', 'failed'] as const)(
    'accepts the cleanup status %s',
    (status) => {
      expect(cleanupIntentSchema.parse(completedIntent({ status }))).toMatchObject({ status });
    },
  );

  it('rejects unknown cleanup statuses', () => {
    expect(() =>
      cleanupIntentSchema.parse(completedIntent({ status: 'erased' as 'pending' })),
    ).toThrow();
  });

  it('keeps timestamps and error codes nullable', () => {
    expect(
      cleanupIntentSchema.parse(
        completedIntent({
          started_at: '2026-11-05T09:00:00.000000Z',
          last_error_code: 'cleanup_internal_error',
        }),
      ),
    ).toMatchObject({
      started_at: '2026-11-05T09:00:00.000000Z',
      last_error_code: 'cleanup_internal_error',
    });
  });
});

describe('projectCleanupSchema', () => {
  it('parses the wrapped delete payload', () => {
    expect(projectCleanupSchema.parse(fixtureProjectCleanup())).toEqual(fixtureProjectCleanup());
  });

  it('rejects a cleanup resource for another resource type', () => {
    expect(() =>
      projectCleanupSchema.parse({ ...fixtureProjectCleanup(), resource_type: 'workspace' }),
    ).toThrow();
    expect(() =>
      projectCleanupSchema.parse({ ...fixtureProjectCleanup(), resource_id: '' }),
    ).toThrow();
  });
});

describe('projectCleanupOutcome', () => {
  it('reports completed only when every intent is completed', () => {
    expect(projectCleanupOutcome([])).toBe('completed');
    expect(projectCleanupOutcome([completedIntent(), completedIntent({ id: 'ccl_2' })])).toBe(
      'completed',
    );
  });

  it('reports pending while any intent is pending, processing, or failed', () => {
    expect(
      projectCleanupOutcome([
        completedIntent(),
        completedIntent({ id: 'ccl_2', status: 'pending' }),
      ]),
    ).toBe('pending');
    expect(projectCleanupOutcome([completedIntent({ status: 'processing' })])).toBe('pending');
    expect(projectCleanupOutcome([completedIntent({ status: 'failed' })])).toBe('pending');
  });
});
