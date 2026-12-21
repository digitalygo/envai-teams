import { hasWorkspaceSkillDescription, isWorkspaceSkillDefinition } from './skill-frontmatter';

export const maxFilePathBytes = 1024;
export const maxFileSegmentBytes = 255;
export const maxFileContentBytes = 10 * 1024 * 1024;
export const maxFileContentLines = 10000;
export const maxMemoryCodePoints = 24000;

export type FilePathError =
  | 'absolute'
  | 'root'
  | 'trailingSlash'
  | 'emptySegment'
  | 'dotSegment'
  | 'backslash'
  | 'control'
  | 'tooLong'
  | 'segmentTooLong';
export type FileContentError =
  | 'empty'
  | 'invalidUtf8'
  | 'tooManyBytes'
  | 'tooManyLines'
  | 'memoryTooLong'
  | 'skillDescriptionRequired';

export function validateFilePath(path: string, allowRoot = true): FilePathError | null {
  if (path === '/') {
    return allowRoot ? null : 'root';
  }
  if (!path.startsWith('/')) {
    return 'absolute';
  }
  if (path.endsWith('/')) {
    return 'trailingSlash';
  }
  if (path.includes('\\')) {
    return 'backslash';
  }
  if (/[\u0000-\u001f\u007f]/u.test(path)) {
    return 'control';
  }
  if (path.includes('..') || path.split('/').some((segment) => segment === '.')) {
    return 'dotSegment';
  }
  if (new TextEncoder().encode(path).length > maxFilePathBytes) {
    return 'tooLong';
  }
  const segments = path.slice(1).split('/');
  if (segments.some((segment) => segment.length === 0)) {
    return 'emptySegment';
  }
  if (segments.some((segment) => new TextEncoder().encode(segment).length > maxFileSegmentBytes)) {
    return 'segmentTooLong';
  }
  return null;
}

export function validateWorkspaceCreatePath(path: string): FilePathError | 'managedWiki' | null {
  const error = validateFilePath(path, false);
  if (error !== null) {
    return error;
  }
  return path === '/wiki' || path.startsWith('/wiki/') ? 'managedWiki' : null;
}

export function responsePathToRequestPath(path: string): string | null {
  if (path === '') {
    return '/';
  }
  if (path.startsWith('/')) {
    return null;
  }
  const canonical = `/${path}`;
  return validateFilePath(canonical, false) === null ? canonical : null;
}

export function parentFilePath(path: string): string {
  if (path === '/' || !path.includes('/')) {
    return '/';
  }
  const parent = path.slice(0, path.lastIndexOf('/'));
  return parent === '' ? '/' : parent;
}

export function childFilePath(directoryPath: string, name: string): string {
  const path = directoryPath === '/' ? `/${name}` : `${directoryPath}/${name}`;
  return validateFilePath(path, false) === null ? path : '';
}

export function workspaceEntryLabel(path: string, name: string, wikiPagesLabel: string): string {
  return path === '/wiki/artifacts' ? wikiPagesLabel : name;
}

export function filePathBreadcrumbs(path: string): Array<{ label: string; path: string }> {
  const breadcrumbs = [{ label: '/', path: '/' }];
  if (path === '/') {
    return breadcrumbs;
  }
  let current = '';
  for (const segment of path.slice(1).split('/')) {
    current += `/${segment}`;
    breadcrumbs.push({ label: segment, path: current });
  }
  return breadcrumbs;
}

export function fileContentError(path: string, content: string): FileContentError | null {
  if (content.length === 0) {
    return 'empty';
  }
  if (!isWellFormedUnicode(content)) {
    return 'invalidUtf8';
  }
  if (new TextEncoder().encode(content).length > maxFileContentBytes) {
    return 'tooManyBytes';
  }
  const lines = content.split('\n').length - (content.endsWith('\n') ? 1 : 0);
  if (lines > maxFileContentLines) {
    return 'tooManyLines';
  }
  if (path === '/MEMORY.md' && [...content].length > maxMemoryCodePoints) {
    return 'memoryTooLong';
  }
  if (isWorkspaceSkillDefinition(path) && !hasWorkspaceSkillDescription(content)) {
    return 'skillDescriptionRequired';
  }
  return null;
}

export function isPlainTextFile(file: { name: string; mime_type: string | null }): boolean {
  const extension = file.name.split('.').pop()?.toLowerCase() ?? '';
  if (
    ['md', 'markdown', 'txt', 'json', 'csv', 'html', 'htm', 'xml', 'yaml', 'yml', 'svg'].includes(
      extension,
    )
  ) {
    return true;
  }
  return (
    file.mime_type?.startsWith('text/') === true ||
    ['application/json', 'application/yaml', 'application/xml'].includes(file.mime_type ?? '')
  );
}

export function skillFilePath(name: string): string | null {
  const slug = skillSlug(name);
  if (!/^[a-z0-9]+(?:-[a-z0-9]+)*$/u.test(slug)) {
    return null;
  }
  return `/skills/${slug}/SKILL.md`;
}

function skillSlug(name: string): string {
  return name.trim().toLowerCase().replace(/\s+/gu, '-');
}

export function skillFileTemplate(name: string, description: string): string {
  const title = JSON.stringify(skillSlug(name));
  const summary = JSON.stringify(description);
  return `---\nname: ${title}\ndescription: ${summary}\n---\n\n# ${name.trim()}\n`;
}

export function memoryFileTemplate(): string {
  return '# Memoria\n';
}

function isWellFormedUnicode(value: string): boolean {
  for (let index = 0; index < value.length; index += 1) {
    const code = value.charCodeAt(index);
    if (code >= 0xd800 && code <= 0xdbff) {
      const next = value.charCodeAt(index + 1);
      if (!(next >= 0xdc00 && next <= 0xdfff)) {
        return false;
      }
      index += 1;
      continue;
    }
    if (code >= 0xdc00 && code <= 0xdfff) {
      return false;
    }
  }
  return true;
}
