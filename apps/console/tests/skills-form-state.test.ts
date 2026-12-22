import { describe, expect, it } from 'vitest';
import {
  emptyProjectSkillFormState,
  isProjectSkillFormDirty,
  projectSkillCreatePayload,
  projectSkillFormIssues,
  projectSkillFormStateFromSkill,
  projectSkillUpdatePayload,
} from '@/lib/skills/form-state';
import type { ProjectSkill } from '@/lib/skills/schemas';

const skill: ProjectSkill = {
  id: 'skl_01j5abcdefghjkmnpqrstvwxyz',
  project_id: 'prj_01j5abcdefghjkmnpqrstvwxyz',
  created_by_user_id: null,
  name: 'review_guide',
  description: null,
  content: '# Guida\n\nConserva gli spazi.  \n',
  created_at: '2026-10-27T09:00:00.000000Z',
  updated_at: '2026-10-27T09:00:00.000000Z',
};

describe('project skill form state', () => {
  it('starts empty and maps nullable descriptions and exact Markdown content', () => {
    expect(emptyProjectSkillFormState()).toEqual({ name: '', description: '', content: '' });
    expect(projectSkillFormStateFromSkill(skill)).toEqual({
      name: skill.name,
      description: '',
      content: skill.content,
    });
    expect(
      projectSkillFormStateFromSkill({ ...skill, description: 'Descrizione' }).description,
    ).toBe('Descrizione');
  });

  it('detects every field change without normalizing Markdown whitespace', () => {
    const initial = projectSkillFormStateFromSkill(skill);
    expect(isProjectSkillFormDirty(initial, initial)).toBe(false);
    expect(isProjectSkillFormDirty({ ...initial, name: 'review-guide' }, initial)).toBe(true);
    expect(isProjectSkillFormDirty({ ...initial, description: 'Descrizione' }, initial)).toBe(true);
    expect(isProjectSkillFormDirty({ ...initial, content: `${skill.content} ` }, initial)).toBe(
      true,
    );
  });

  it('accepts the documented project skill name pattern including the length limit', () => {
    const valid = {
      ...emptyProjectSkillFormState(),
      name: `a${'b'.repeat(63)}`,
      description: 'Descrivi come verificare una modifica.',
      content: '# Test',
    };
    expect(projectSkillFormIssues(valid)).toEqual([]);
    expect(projectSkillFormIssues({ ...valid, name: 'review_guide-v2' })).toEqual([]);
  });

  it.each([
    '',
    'Upper',
    'has space',
    'éclair',
    '1starts-with-number',
    `${'a'.repeat(65)}`,
    '\nname',
    'name\n',
  ])('rejects the invalid skill name %s', (name) => {
    expect(
      projectSkillFormIssues({ ...emptyProjectSkillFormState(), name, content: '# Test' }),
    ).toContain('nameInvalid');
  });

  it('rejects names reserved for built-in skills', () => {
    expect(
      projectSkillFormIssues({
        name: 'read_skills',
        description: 'Quando usare la skill.',
        content: '# Test',
      }),
    ).toEqual(['nameReserved']);
  });

  it('measures description and content limits in Unicode code points', () => {
    const maximum = '💡'.repeat(65535);
    const valid = { name: 'a', description: maximum, content: maximum };
    expect(projectSkillFormIssues(valid)).toEqual([]);
    expect(projectSkillFormIssues({ ...valid, description: `${maximum}💡` })).toContain(
      'descriptionTooLong',
    );
    expect(projectSkillFormIssues({ ...valid, content: `${maximum}💡` })).toContain(
      'contentTooLong',
    );
  });

  it.each(['', ' ', '\t\n', '\u00a0', '\u200b'])(
    'rejects a blank description %j',
    (description) => {
      expect(projectSkillFormIssues({ name: 'a', description, content: '# Guida' })).toEqual([
        'descriptionRequired',
      ]);
    },
  );

  it('rejects NUL in a description with visible text', () => {
    expect(
      projectSkillFormIssues({ name: 'a', description: 'Guida\0', content: '# Guida' }),
    ).toEqual(['descriptionContainsNull']);
  });

  it('requires meaningful content and rejects NUL without trimming saved content', () => {
    expect(
      projectSkillFormIssues({ name: 'a', description: 'Descrizione', content: ' \n\t' }),
    ).toEqual(['contentRequired']);
    expect(
      projectSkillFormIssues({ name: 'a', description: 'Descrizione', content: '# A\0B' }),
    ).toEqual(['contentContainsNull']);
    expect(
      projectSkillFormIssues({ name: 'a', description: 'Descrizione', content: '  # Titolo  \n' }),
    ).toEqual([]);
  });

  it('creates a payload with the exact nonblank description and Markdown', () => {
    expect(
      projectSkillCreatePayload({
        name: 'guide',
        description: '  descrizione  ',
        content: '  testo  ',
      }),
    ).toEqual({ name: 'guide', description: '  descrizione  ', content: '  testo  ' });
  });

  it('returns no update when values match the resource', () => {
    expect(projectSkillUpdatePayload(skill, projectSkillFormStateFromSkill(skill))).toBeNull();
  });

  it('sends only changed update fields and preserves whitespace', () => {
    const described = { ...skill, description: 'Descrizione' };
    expect(
      projectSkillUpdatePayload(described, {
        ...projectSkillFormStateFromSkill(described),
        content: '\n# Nuovo contenuto\n  ',
      }),
    ).toEqual({ content: '\n# Nuovo contenuto\n  ' });
    expect(
      projectSkillUpdatePayload(skill, {
        ...projectSkillFormStateFromSkill(skill),
        name: 'guide-v2',
        description: 'Descrizione',
        content: '# Modificato',
      }),
    ).toEqual({ name: 'guide-v2', description: 'Descrizione', content: '# Modificato' });
  });
});
