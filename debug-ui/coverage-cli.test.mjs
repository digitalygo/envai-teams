import { test } from 'node:test';
import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { mkdtempSync, readFileSync, writeFileSync, existsSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { extractInlineScript, indexHtmlPath } from './test-harness.mjs';

const reporterPath = fileURLToPath(new URL('./coverage-report.mjs', import.meta.url));
const harnessPath = fileURLToPath(new URL('./test-harness.mjs', import.meta.url));
const repoRoot = path.dirname(path.dirname(indexHtmlPath));
const inlineSource = extractInlineScript(readFileSync(indexHtmlPath, 'utf8')).source;
const harnessSource = readFileSync(harnessPath, 'utf8');
const reporterSource = readFileSync(reporterPath, 'utf8');

function fullRange(source, count) {
  return [{ functionName: '', ranges: [{ startOffset: 0, endOffset: source.length + 1, count }] }];
}

function partialRange(endOffset, count) {
  return [{ functionName: '', ranges: [{ startOffset: 0, endOffset, count }] }];
}

function artifactUrl(filePath) {
  return `file://${filePath}`;
}

function writeArtifact(dir, name, entries) {
  const filePath = path.join(dir, name);
  writeFileSync(filePath, JSON.stringify({ result: entries }));
  return filePath;
}

function runReporter(args, envOverrides = {}) {
  const env = { ...process.env };
  for (const [key, value] of Object.entries(envOverrides)) {
    if (value === null) {
      delete env[key];
    } else {
      env[key] = value;
    }
  }
  return spawnSync(process.execPath, [reporterPath, ...args], {
    cwd: repoRoot,
    encoding: 'utf8',
    env
  });
}

function freshDir() {
  return mkdtempSync(path.join(tmpdir(), 'debug-ui-cli-'));
}

function fullyMappedArtifact(dir, name, count) {
  return writeArtifact(dir, name, [
    { url: artifactUrl(indexHtmlPath), functions: fullRange(inlineSource, count) },
    { url: artifactUrl(harnessPath), functions: fullRange(harnessSource, count) },
    { url: artifactUrl(reporterPath), functions: fullRange(reporterSource, count) }
  ]);
}

test('the reporter prints usage and exits 2 without a coverage directory', () => {
  const run = runReporter([''], { NODE_V8_COVERAGE: null });
  assert.equal(run.status, 2);
  assert.ok(run.stderr.includes('usage:'));
});

test('the reporter passes --check at 100% with full v8 mapping and writes the --out report', () => {
  const dir = freshDir();
  const all = fullyMappedArtifact(dir, 'all.json', 1);
  const out = path.join(dir, 'report.md');
  const run = runReporter([dir, '--changed-from', 'HEAD', '--check', '--min', '100', '--out', out]);
  assert.equal(run.status, 0, run.stderr);
  assert.ok(run.stdout.includes('raw v8 artifact mapping:'));
  assert.ok(run.stdout.includes(`${all}: index.html, test-harness.mjs, coverage-report.mjs`));
  assert.ok(run.stdout.includes('inline changed-line coverage: 100.0%'));
  assert.ok(run.stdout.includes('debug-ui/test-harness.mjs: 100.0%'));
  assert.ok(run.stdout.includes('debug-ui/coverage-report.mjs: 100.0%'));
  assert.ok(existsSync(out));
  const written = readFileSync(out, 'utf8');
  assert.ok(written.startsWith('# Debug ui delta coverage'));
  assert.ok(written.endsWith('\n'));
  assert.ok(!written.endsWith('\n\n'));
});

test('the reporter exits 1 below the --min threshold without an unmapped failure', () => {
  const dir = freshDir();
  fullyMappedArtifact(dir, 'zero.json', 0);
  const run = runReporter([dir, '--check', '--min', '50']);
  assert.equal(run.status, 1);
  assert.ok(run.stderr.includes('below the 50% minimum'));
  assert.ok(!run.stderr.includes('without v8 range mapping'));
});

test('unmapped executable script lines fail the check instead of reporting a false 100', () => {
  const dir = freshDir();
  writeArtifact(dir, 'partial.json', [
    { url: artifactUrl(indexHtmlPath), functions: fullRange(inlineSource, 1) },
    { url: artifactUrl(harnessPath), functions: partialRange(200, 1) },
    { url: artifactUrl(reporterPath), functions: fullRange(reporterSource, 1) }
  ]);
  const run = runReporter([dir, '--check', '--min', '80']);
  assert.equal(run.status, 1);
  assert.ok(run.stderr.includes('debug-ui/test-harness.mjs'));
  assert.ok(run.stderr.includes('without v8 range mapping'));
  assert.ok(run.stdout.includes('debug-ui/test-harness.mjs:'));
  assert.ok(!run.stdout.includes('debug-ui/test-harness.mjs: 100.0%'));
});

test('artifacts missing a measured script fail the check and the mapping names what is absent', () => {
  const dir = freshDir();
  const inlineOnly = writeArtifact(dir, 'inline-only.json', [
    { url: artifactUrl(indexHtmlPath), functions: fullRange(inlineSource, 1) }
  ]);
  const stray = writeArtifact(dir, 'stray.json', [
    { url: 'file:///somewhere/else/other.js', functions: [] }
  ]);
  const run = runReporter([dir, '--check', '--min', '80']);
  assert.equal(run.status, 1);
  assert.ok(run.stderr.includes('debug-ui/test-harness.mjs'));
  assert.ok(run.stderr.includes('debug-ui/coverage-report.mjs'));
  assert.ok(run.stdout.includes(`${inlineOnly}: index.html`));
  assert.ok(run.stdout.includes(`${stray}: no measured script`));
  assert.ok(run.stdout.includes('debug-ui/test-harness.mjs: 0.0%'));
  assert.ok(run.stdout.includes('0 v8 artifacts'));
});

test('an empty coverage directory reports no artifacts and still exits 0 without --check', () => {
  const dir = freshDir();
  const run = runReporter([dir]);
  assert.equal(run.status, 0, run.stderr);
  assert.ok(run.stdout.includes('raw v8 artifact mapping:\n  - none'));
  assert.ok(run.stdout.includes('debug-ui/test-harness.mjs: 0.0%'));
  assert.ok(run.stdout.includes('debug-ui/coverage-report.mjs: 0.0%'));
});

test('the coverage directory falls back to NODE_V8_COVERAGE', () => {
  const dir = freshDir();
  fullyMappedArtifact(dir, 'all.json', 1);
  const run = runReporter(['--changed-from', 'HEAD', '--check', '--min', '100'], { NODE_V8_COVERAGE: dir });
  assert.equal(run.status, 0, run.stderr);
  assert.ok(run.stdout.includes('changed lines against HEAD:'));
});
