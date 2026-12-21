import { isMap, isScalar, parseDocument, visit } from 'yaml';
import { containsSkillDescriptionText } from '@/lib/skills/description';

const maxFrontmatterBytes = 8192;

export function isWorkspaceSkillDefinition(path: string): boolean {
  return /^\/skills\/[^/]+(?:\/SKILL\.md)?$/u.test(path);
}

function boundedFrontmatter(content: string): string | null {
  const openingEnd = content.indexOf('\n');
  if (openingEnd === -1 || !/^\uFEFF?---[ \t]*\r?$/u.test(content.slice(0, openingEnd))) {
    return null;
  }

  const start = openingEnd + 1;
  let cursor = start;
  while (cursor < content.length && cursor - start <= maxFrontmatterBytes) {
    const newline = content.indexOf('\n', cursor);
    const line = content.slice(cursor, newline === -1 ? content.length : newline);
    if (/^---[ \t]*\r?$/u.test(line)) {
      const header = content.slice(start, cursor);
      return new TextEncoder().encode(header).length <= maxFrontmatterBytes ? header : null;
    }
    if (newline === -1) return null;
    cursor = newline + 1;
  }
  return null;
}

export function hasWorkspaceSkillDescription(content: string): boolean {
  const header = boundedFrontmatter(content);
  if (header === null) return false;
  try {
    const document = parseDocument(header, { uniqueKeys: true });
    if (document.errors.length > 0 || document.warnings.length > 0 || !isMap(document.contents)) {
      return false;
    }
    const description = document.get('description', true);
    if (
      !isScalar(description) ||
      typeof description.value !== 'string' ||
      description.value.includes('\0') ||
      !containsSkillDescriptionText(description.value)
    ) {
      return false;
    }
    let hasAlias = false;
    visit(document, {
      Alias() {
        hasAlias = true;
        return visit.BREAK;
      },
    });
    return !hasAlias;
  } catch {
    return false;
  }
}
