import { describe, expect, it } from 'vitest';
import { fileContentError, skillFileTemplate } from '@/lib/filesystem/paths';
import {
  hasWorkspaceSkillDescription,
  isWorkspaceSkillDefinition,
} from '@/lib/filesystem/skill-frontmatter';

describe('workspace skill descriptions', () => {
  const skill = '/skills/review-guide/SKILL.md';
  const frontmatter = (header: string) => `---\n${header}\n---\n\n# Guida\n`;

  it('scopes validation to canonical and direct legacy definitions, not supporting files', () => {
    expect(isWorkspaceSkillDefinition(skill)).toBe(true);
    expect(isWorkspaceSkillDefinition('/skills/legacy.md')).toBe(true);
    expect(fileContentError('/skills/review-guide/REFERENCE.md', '# Riferimenti')).toBeNull();
    expect(fileContentError('/notes/SKILL.md', '# Riferimenti')).toBeNull();
    expect(fileContentError('/skills/legacy.md', '# Guida legacy')).toBe(
      'skillDescriptionRequired',
    );
  });

  it('generates YAML with the provided description protected from YAML syntax', () => {
    const description = 'Usa: "quando serve" # Revisione\n---\nSeconda riga.';
    const content = skillFileTemplate('Review guide', description);
    expect(content).toContain('name: "review-guide"');
    expect(content).toContain(JSON.stringify(description));
    expect(fileContentError(skill, content)).toBeNull();
  });

  it.each([
    'description: Usa quando devi rivedere il testo.',
    'description: |-\n  Rivedi il testo\n  ---\n  e confrontalo con le fonti.',
    'name: review-guide\ndescription: >\n  Quando serve\n  rivedere un documento.',
  ])('accepts a meaningful YAML string: %j', (header) => {
    expect(hasWorkspaceSkillDescription(frontmatter(header))).toBe(true);
  });

  it('understands BOM, CRLF and trailing delimiter whitespace', () => {
    expect(hasWorkspaceSkillDescription('\ufeff--- \r\ndescription: Una guida.\r\n---\t\r\n')).toBe(
      true,
    );
  });

  it.each([
    'name: guide',
    'description:',
    'description: " \u200b\u00a0 "',
    'description: 123',
    'description: true',
    'description: [Rivedi]',
    'nested: { description: Rivedi }',
    'description: Prima\ndescription: Seconda',
    'value: &desc Rivedi\ndescription: *desc',
    'description: !custom Rivedi',
    'description: "Rivedi\\0"',
    `description: "${'💡'.repeat(2048)}"`,
  ])('rejects an invalid or oversized description: %j', (header) => {
    expect(fileContentError(skill, frontmatter(header))).toBe('skillDescriptionRequired');
  });

  it('requires an opening and closing delimiter before the Markdown body', () => {
    expect(hasWorkspaceSkillDescription('# Guida\n\ndescription: testo')).toBe(false);
    expect(hasWorkspaceSkillDescription('---\ndescription: testo\n')).toBe(false);
  });
});
