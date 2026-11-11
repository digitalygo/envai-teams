import { beforeEach, describe, expect, it, vi } from 'vitest';
import {
  clearDeletionFeedback,
  publishDeletionFeedback,
  readDeletionFeedback,
  subscribeDeletionFeedback,
} from '@/lib/project-settings/deletion-feedback';

const feedback = {
  userId: 'usr_01j5abcdefghjkmnpqrstvwxyz',
  companyId: 'cmp_01j5abcdefghjkmnpqrstvwxyz',
  projectId: 'prj_01j5abcdefghjkmnpqrstvwxyz',
  projectName: 'Progetto Demo',
  outcome: 'completed' as const,
};

beforeEach(() => {
  clearDeletionFeedback();
});

describe('deletion feedback store', () => {
  it('starts empty and publishes scoped feedback', () => {
    expect(readDeletionFeedback()).toBeNull();
    publishDeletionFeedback(feedback);
    expect(readDeletionFeedback()).toEqual(feedback);
  });

  it('replaces the previous feedback instead of accumulating entries', () => {
    publishDeletionFeedback(feedback);
    publishDeletionFeedback({ ...feedback, outcome: 'pending' });
    expect(readDeletionFeedback()).toEqual({ ...feedback, outcome: 'pending' });
  });

  it('notifies subscribers on publish and clear and supports unsubscribe', () => {
    const listener = vi.fn();
    const unsubscribe = subscribeDeletionFeedback(listener);
    publishDeletionFeedback(feedback);
    expect(listener).toHaveBeenCalledTimes(1);
    clearDeletionFeedback();
    expect(listener).toHaveBeenCalledTimes(2);
    unsubscribe();
    publishDeletionFeedback(feedback);
    expect(listener).toHaveBeenCalledTimes(2);
  });

  it('ignores clearing when nothing is stored', () => {
    const listener = vi.fn();
    const unsubscribe = subscribeDeletionFeedback(listener);
    clearDeletionFeedback();
    expect(listener).not.toHaveBeenCalled();
    unsubscribe();
  });

  it('never leaks feedback between projects', () => {
    publishDeletionFeedback(feedback);
    clearDeletionFeedback();
    expect(readDeletionFeedback()).toBeNull();
    publishDeletionFeedback({ ...feedback, projectId: 'prj_other', projectName: 'Altro' });
    expect(readDeletionFeedback()?.projectId).toBe('prj_other');
  });
});
