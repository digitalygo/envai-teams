import { describe, expect, it } from 'vitest';
import {
  childFilePath,
  fileContentError,
  filePathBreadcrumbs,
  isPlainTextFile,
  memoryFileTemplate,
  parentFilePath,
  responsePathToRequestPath,
  skillFilePath,
  skillFileTemplate,
  validateFilePath,
} from '@/lib/filesystem/paths';

describe('filesystem paths', () => {
  it('validates absolute paths, root access, and protected syntax', () => {
    expect(validateFilePath('/', true)).toBeNull();
    expect(validateFilePath('/', false)).toBe('root');
    expect(validateFilePath('notes.txt')).toBe('absolute');
    expect(validateFilePath('/notes/')).toBe('trailingSlash');
    expect(validateFilePath('/notes//draft.md')).toBe('emptySegment');
    expect(validateFilePath('/notes/../draft.md')).toBe('dotSegment');
    expect(validateFilePath('/notes/./draft.md')).toBe('dotSegment');
    expect(validateFilePath('/notes..md')).toBe('dotSegment');
    expect(validateFilePath('/notes\\draft.md')).toBe('backslash');
    expect(validateFilePath('/notes/\u0000draft.md')).toBe('control');
  });

  it('enforces UTF-8 path and segment byte limits', () => {
    expect(validateFilePath(`/${'a'.repeat(1024)}`)).toBe('tooLong');
    expect(validateFilePath(`/${'é'.repeat(128)}`)).toBe('segmentTooLong');
    expect(validateFilePath(`/${'a'.repeat(255)}`)).toBeNull();
  });

  it('converts relative API paths to canonical request paths', () => {
    expect(responsePathToRequestPath('')).toBe('/');
    expect(responsePathToRequestPath('skills/review/SKILL.md')).toBe('/skills/review/SKILL.md');
    expect(responsePathToRequestPath('/skills/review/SKILL.md')).toBeNull();
    expect(responsePathToRequestPath('skills/../private.md')).toBeNull();
  });

  it('builds safe child paths, parent paths, and breadcrumbs', () => {
    expect(childFilePath('/', 'notes.md')).toBe('/notes.md');
    expect(childFilePath('/skills', 'draft.md')).toBe('/skills/draft.md');
    expect(childFilePath('/skills', '../draft.md')).toBe('');
    expect(parentFilePath('/')).toBe('/');
    expect(parentFilePath('/notes.md')).toBe('/');
    expect(parentFilePath('/skills/review/SKILL.md')).toBe('/skills/review');
    expect(filePathBreadcrumbs('/skills/review/SKILL.md')).toEqual([
      { label: '/', path: '/' },
      { label: 'skills', path: '/skills' },
      { label: 'review', path: '/skills/review' },
      { label: 'SKILL.md', path: '/skills/review/SKILL.md' },
    ]);
    expect(filePathBreadcrumbs('/')).toEqual([{ label: '/', path: '/' }]);
  });

  it('validates non-empty UTF-8 text under the byte and line caps', () => {
    expect(fileContentError('/notes.txt', '')).toBe('empty');
    expect(fileContentError('/notes.txt', '\ud800')).toBe('invalidUtf8');
    expect(fileContentError('/notes.txt', '\udc00')).toBe('invalidUtf8');
    expect(fileContentError('/notes.txt', 'a'.repeat(10 * 1024 * 1024))).toBeNull();
    expect(fileContentError('/notes.txt', 'a'.repeat(10 * 1024 * 1024 + 1))).toBe('tooManyBytes');
    expect(
      fileContentError('/notes.txt', Array.from({ length: 10000 }, () => 'x').join('\n')),
    ).toBeNull();
    expect(
      fileContentError('/notes.txt', Array.from({ length: 10001 }, () => 'x').join('\n')),
    ).toBe('tooManyLines');
  });

  it('counts memory limits in Unicode code points', () => {
    expect(fileContentError('/MEMORY.md', '😀'.repeat(24000))).toBeNull();
    expect(fileContentError('/MEMORY.md', '😀'.repeat(24001))).toBe('memoryTooLong');
    expect(fileContentError('/memory.md', '😀'.repeat(24001))).toBeNull();
  });

  it('treats HTML, Markdown, and SVG as editable text without previewing them', () => {
    expect(isPlainTextFile({ name: 'page.html', mime_type: 'text/html' })).toBe(true);
    expect(isPlainTextFile({ name: 'guide.md', mime_type: 'text/markdown' })).toBe(true);
    expect(isPlainTextFile({ name: 'icon.svg', mime_type: 'image/svg+xml' })).toBe(true);
    expect(isPlainTextFile({ name: 'data.json', mime_type: 'application/json' })).toBe(true);
    expect(isPlainTextFile({ name: 'image.png', mime_type: 'image/png' })).toBe(false);
    expect(isPlainTextFile({ name: 'unknown', mime_type: null })).toBe(false);
  });

  it('creates a skill file path and readable templates', () => {
    expect(skillFilePath('API Review')).toBe('/skills/api-review/SKILL.md');
    expect(skillFilePath('')).toBeNull();
    expect(skillFilePath('../escape')).toBeNull();
    expect(skillFileTemplate('API Review', 'Quando rivedi una API.')).toContain('# API Review');
    expect(memoryFileTemplate()).toBe('# Memoria\n');
  });
});
