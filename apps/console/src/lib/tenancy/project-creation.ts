import type { Company } from '@/lib/tenancy/schemas';

export type ProjectFormState = {
  name: string;
  description: string;
};

export type ProjectFormIssue = 'nameRequired' | 'nameTooLong' | 'descriptionTooLong';

const projectNameMaxLength = 255;
const projectDescriptionMaxLength = 5000;

export function emptyProjectFormState(): ProjectFormState {
  return { name: '', description: '' };
}

export function isProjectFormDirty(state: ProjectFormState): boolean {
  return state.name !== '' || state.description !== '';
}

function codePointLength(value: string): number {
  return [...value].length;
}

export function projectFormIssues(state: ProjectFormState): ProjectFormIssue[] {
  const issues: ProjectFormIssue[] = [];
  if (state.name.trim() === '') {
    issues.push('nameRequired');
  }
  if (codePointLength(state.name) > projectNameMaxLength) {
    issues.push('nameTooLong');
  }
  if (codePointLength(state.description) > projectDescriptionMaxLength) {
    issues.push('descriptionTooLong');
  }
  return issues;
}

export function projectCreatePayload(state: ProjectFormState): Record<string, unknown> {
  return {
    name: state.name,
    description: state.description === '' ? null : state.description,
  };
}

export function canCreateCompanyProject(args: {
  company: Company | null;
  emailVerified: boolean;
  isSuperAdmin: boolean;
}): boolean {
  if (args.company === null || !args.emailVerified) {
    return false;
  }
  return args.isSuperAdmin || args.company.role === 'admin';
}
