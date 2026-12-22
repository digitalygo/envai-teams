import { containsSkillDescriptionText } from './description';
import type { ProjectSkill } from './schemas';

export type ProjectSkillFormState = {
  name: string;
  description: string;
  content: string;
};

export type ProjectSkillFormIssue =
  | 'nameInvalid'
  | 'nameReserved'
  | 'descriptionRequired'
  | 'descriptionContainsNull'
  | 'descriptionTooLong'
  | 'contentRequired'
  | 'contentContainsNull'
  | 'contentTooLong';

export type ProjectSkillCreatePayload = {
  name: string;
  description: string;
  content: string;
};

export type ProjectSkillUpdatePayload = Partial<ProjectSkillCreatePayload>;

const reservedSkillNames = new Set([
  'filesystem',
  'read_wiki',
  'read_skills',
  'memory',
  'execute',
  'server_tools',
  'write_wiki',
  'create_skills',
]);
const maximumTextLength = 65535;

function unicodeLength(value: string): number {
  return Array.from(value).length;
}

export function emptyProjectSkillFormState(): ProjectSkillFormState {
  return { name: '', description: '', content: '' };
}

export function projectSkillFormStateFromSkill(skill: ProjectSkill): ProjectSkillFormState {
  return {
    name: skill.name,
    description: skill.description ?? '',
    content: skill.content,
  };
}

export function isProjectSkillFormDirty(
  state: ProjectSkillFormState,
  initial: ProjectSkillFormState,
): boolean {
  return (
    state.name !== initial.name ||
    state.description !== initial.description ||
    state.content !== initial.content
  );
}

function isValidSkillName(name: string): boolean {
  return name.length > 0 && name.length <= 64 && /^[a-z]/.test(name) && !/[^a-z0-9_-]/.test(name);
}

export function projectSkillFormIssues(state: ProjectSkillFormState): ProjectSkillFormIssue[] {
  const issues: ProjectSkillFormIssue[] = [];
  if (!isValidSkillName(state.name)) {
    issues.push('nameInvalid');
  } else if (reservedSkillNames.has(state.name)) {
    issues.push('nameReserved');
  }
  if (!containsSkillDescriptionText(state.description)) {
    issues.push('descriptionRequired');
  }
  if (state.description.includes('\0')) {
    issues.push('descriptionContainsNull');
  }
  if (unicodeLength(state.description) > maximumTextLength) {
    issues.push('descriptionTooLong');
  }
  if (state.content.trim() === '') {
    issues.push('contentRequired');
  }
  if (state.content.includes('\0')) {
    issues.push('contentContainsNull');
  }
  if (unicodeLength(state.content) > maximumTextLength) {
    issues.push('contentTooLong');
  }
  return issues;
}

export function projectSkillCreatePayload(state: ProjectSkillFormState): ProjectSkillCreatePayload {
  return {
    name: state.name,
    description: state.description,
    content: state.content,
  };
}

export function projectSkillUpdatePayload(
  skill: ProjectSkill,
  state: ProjectSkillFormState,
): ProjectSkillUpdatePayload | null {
  const body: ProjectSkillUpdatePayload = {};
  if (state.name !== skill.name) {
    body.name = state.name;
  }
  if (state.description !== (skill.description ?? '')) {
    body.description = state.description;
  }
  if (state.content !== skill.content) {
    body.content = state.content;
  }
  return Object.keys(body).length === 0 ? null : body;
}
