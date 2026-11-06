import type { ProjectCleanupOutcome } from './schemas';

export type ProjectDeletionFeedback = {
  userId: string;
  companyId: string;
  projectId: string;
  projectName: string;
  outcome: ProjectCleanupOutcome;
};

let snapshot: ProjectDeletionFeedback | null = null;
const listeners = new Set<() => void>();

function emit(): void {
  for (const listener of listeners) {
    listener();
  }
}

export function publishDeletionFeedback(feedback: ProjectDeletionFeedback): void {
  snapshot = { ...feedback };
  emit();
}

export function readDeletionFeedback(): ProjectDeletionFeedback | null {
  return snapshot;
}

export function clearDeletionFeedback(): void {
  if (snapshot === null) {
    return;
  }
  snapshot = null;
  emit();
}

export function subscribeDeletionFeedback(listener: () => void): () => void {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}
