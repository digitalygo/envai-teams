import { describe, expect, it } from 'vitest';
import { projectSkillListSchema, projectSkillSchema } from '@/lib/skills/schemas';

const skill = {
  id: 'skl_01j5abcdefghjkmnpqrstvwxyz',
  project_id: 'prj_01j5abcdefghjkmnpqrstvwxyz',
  created_by_user_id: null,
  name: 'review-guide',
  description: null,
  content: '# Review\n\nKeep Markdown as text.\n',
  created_at: '2026-10-27T09:00:00.000000Z',
  updated_at: '2026-10-27T09:00:00.000000Z',
};

describe('projectSkillSchema', () => {
  it('parses the complete API resource and preserves its content', () => {
    expect(projectSkillSchema.parse(skill)).toEqual(skill);
  });

  it('accepts nullable creator and description fields', () => {
    expect(
      projectSkillSchema.parse({ ...skill, created_by_user_id: 'usr_1', description: 'Note' }),
    ).toMatchObject({ created_by_user_id: 'usr_1', description: 'Note' });
  });

  it.each([
    { ...skill, id: '' },
    { ...skill, project_id: '' },
    { ...skill, created_by_user_id: 12 },
    { ...skill, description: 12 },
    { ...skill, content: null },
    { ...skill, created_at: null },
    { ...skill, updated_at: 12 },
  ])('rejects invalid API resource data', (invalid) => {
    expect(() => projectSkillSchema.parse(invalid)).toThrow();
  });
});

describe('projectSkillListSchema', () => {
  it('parses an array of project skills including an empty list', () => {
    expect(projectSkillListSchema.parse([skill])).toEqual([skill]);
    expect(projectSkillListSchema.parse([])).toEqual([]);
  });

  it('rejects a non-array collection', () => {
    expect(() => projectSkillListSchema.parse({ data: [skill] })).toThrow();
  });
});
