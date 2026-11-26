import { execFileSync } from 'node:child_process';
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { resolveConfig } from 'prettier';
import { describe, expect, it } from 'vitest';

const packageRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const prettierCli = path.join(packageRoot, 'node_modules', 'prettier', 'bin', 'prettier.cjs');
const packageConfig = readFileSync(path.join(packageRoot, '.prettierrc.json'), 'utf8');
const packageIgnore = readFileSync(path.join(packageRoot, '.prettierignore'), 'utf8');

const twoSpaceSource = `const formatter = {
  tabWidth: 2,
  useTabs: false,
};
`;

const parentEditorConfig = `root = true

[*]
indent_style = space
indent_size = 4
`;

function makeFixture(): { fixtureRoot: string; fixtureApp: string; sampleFile: string } {
  const fixtureRoot = mkdtempSync(path.join(tmpdir(), 'console-prettier-config-'));
  writeFileSync(path.join(fixtureRoot, '.editorconfig'), parentEditorConfig);
  const fixtureApp = path.join(fixtureRoot, 'app');
  mkdirSync(fixtureApp);
  writeFileSync(path.join(fixtureApp, '.prettierrc.json'), packageConfig);
  writeFileSync(path.join(fixtureApp, '.prettierignore'), packageIgnore);
  const sampleFile = path.join(fixtureApp, 'sample.ts');
  writeFileSync(sampleFile, twoSpaceSource);
  return { fixtureRoot, fixtureApp, sampleFile };
}

describe('prettier configuration', () => {
  it('keeps explicit formatting options when a parent editorconfig sets a different indent size', async () => {
    const { fixtureRoot, sampleFile } = makeFixture();
    try {
      const resolved = await resolveConfig(sampleFile, { editorconfig: true });
      expect(resolved?.tabWidth).toBe(2);
      expect(resolved?.useTabs).toBe(false);
    } finally {
      rmSync(fixtureRoot, { recursive: true, force: true });
    }
  });

  it('passes the formatcheck CLI with a parent editorconfig present and no extra flags', () => {
    const { fixtureRoot, fixtureApp } = makeFixture();
    try {
      const output = execFileSync(process.execPath, [prettierCli, '--check', '.'], {
        cwd: fixtureApp,
        encoding: 'utf8',
      });
      expect(output).toContain('All matched files use Prettier code style');
    } finally {
      rmSync(fixtureRoot, { recursive: true, force: true });
    }
  });

  it('passes the formatcheck CLI beside a container workspace with mount placeholder configs', () => {
    const { fixtureRoot, fixtureApp } = makeFixture();
    try {
      const workspaceDir = path.join(fixtureApp, '.container-work-1001');
      mkdirSync(workspaceDir);
      writeFileSync(path.join(workspaceDir, '.prettierrc.json'), '');
      writeFileSync(path.join(workspaceDir, '.prettierignore'), '');
      const output = execFileSync(process.execPath, [prettierCli, '--check', '.'], {
        cwd: fixtureApp,
        encoding: 'utf8',
      });
      expect(output).toContain('All matched files use Prettier code style');
    } finally {
      rmSync(fixtureRoot, { recursive: true, force: true });
    }
  });
});
