import { test } from 'node:test';
import assert from 'node:assert/strict';
import { mkdtempSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { createUi, indexHtmlPath } from './test-harness.mjs';
import {
  parseChangedLines,
  lineHitCounts,
  verifyLineMapping,
  changedLineReport,
  deltaFileLineReport,
  coverageFailures,
  collectScriptCoverages
} from './coverage-report.mjs';

test('the vm script line offset maps back to the original inline index.html lines', () => {
  const ui = createUi();
  assert.equal(verifyLineMapping(ui.html, ui.source, ui.htmlLineOffset), true);
  const htmlLines = ui.html.split('\n');
  const expectedLine = htmlLines.findIndex(line => line.includes('const number = Number(value);')) + 1;
  assert.ok(expectedLine > 0);
  let stack = '';
  try {
    ui.invoke('numberValue', Symbol('boom'));
    assert.fail('numberValue should throw on a symbol');
  } catch (error) {
    stack = String(error.stack);
  }
  const frame = new RegExp(`${path.basename(indexHtmlPath).replace('.', '\\.')}(?::(\\d+))?`).exec(stack);
  assert.ok(frame, `stack should mention index.html: ${stack}`);
  assert.equal(Number(frame[1]), expectedLine);
});

test('parseChangedLines collects only added lines from unified diff hunks', () => {
  const diff = [
    'diff --git a/debug-ui/index.html b/debug-ui/index.html',
    '--- a/debug-ui/index.html',
    '+++ b/debug-ui/index.html',
    '@@ -10,2 +10,3 @@',
    '+added line',
    '+second added line',
    '+third added line',
    '@@ -20 +21,0 @@',
    '-removed line',
    '@@ -30,1 +30,1 @@',
    '-old',
    '+new',
    '\\ No newline at end of file'
  ].join('\n');
  const changed = parseChangedLines(diff);
  assert.deepEqual([...changed].sort((a, b) => a - b), [10, 11, 12, 30]);
});

test('lineHitCounts reads the innermost v8 range for each source line', () => {
  const source = 'function f() {\n  return 1;\n}\nfunction g() {\n  return 2;\n}\n';
  const fBlock = source.indexOf('function f');
  const gBlock = source.indexOf('function g');
  const functions = [
    { functionName: '', ranges: [{ startOffset: 0, endOffset: source.length, count: 1 }] },
    { functionName: 'f', ranges: [{ startOffset: fBlock, endOffset: gBlock, count: 2 }] },
    { functionName: 'g', ranges: [{ startOffset: gBlock, endOffset: source.length, count: 0 }] }
  ];
  const counts = lineHitCounts(source, [functions]);
  assert.equal(counts.get(0), 2);
  assert.equal(counts.get(1), 2);
  assert.equal(counts.get(2), 2);
  assert.equal(counts.get(3), 0);
  assert.equal(counts.get(4), 0);
  assert.equal(counts.get(5), 0);
  assert.equal(counts.has(6), false);
});

test('changedLineReport separates covered, uncovered, non-executable and outside lines', () => {
  const source = 'function f() {\n  return 1;\n}\nfunction g() {\n  return 2;\n}\n';
  const fBlock = source.indexOf('function f');
  const gBlock = source.indexOf('function g');
  const functions = [
    { functionName: '', ranges: [{ startOffset: 0, endOffset: source.length, count: 1 }] },
    { functionName: 'f', ranges: [{ startOffset: fBlock, endOffset: gBlock, count: 2 }] },
    { functionName: 'g', ranges: [{ startOffset: gBlock, endOffset: source.length, count: 0 }] }
  ];
  const report = changedLineReport({
    source,
    htmlLineOffset: 2,
    functionsList: [functions],
    changedLines: new Set([1, 3, 4, 5, 6, 7])
  });
  assert.deepEqual(report.outsideScript, [1]);
  assert.deepEqual(report.nonExecutable, [5]);
  assert.deepEqual(report.covered, [3, 4]);
  assert.deepEqual(report.uncovered, [6, 7]);
  assert.equal(report.executable, 4);
  assert.equal(report.percent, 50);
});

test('collectScriptCoverages merges the vm script artifacts of every test process', () => {
  const ui = createUi();
  const dir = mkdtempSync(path.join(tmpdir(), 'debug-ui-coverage-'));
  const functions = [
    { functionName: '', ranges: [{ startOffset: 0, endOffset: ui.source.length, count: 1 }] }
  ];
  writeFileSync(path.join(dir, 'coverage-one.json'), JSON.stringify({
    result: [{ url: `file://${indexHtmlPath}`, functions }]
  }));
  writeFileSync(path.join(dir, 'coverage-two.json'), JSON.stringify({
    result: [{ url: 'file:///somewhere/else/other.js', functions: [] }]
  }));
  const { functionsByScript, artifacts, artifactMapping } = collectScriptCoverages(dir);
  assert.equal(functionsByScript.get('index.html').length, 1);
  assert.equal(artifacts.length, 2);
  assert.deepEqual(artifactMapping, [
    { artifact: path.join(dir, 'coverage-one.json'), scripts: ['index.html'] },
    { artifact: path.join(dir, 'coverage-two.json'), scripts: [] }
  ]);
  const changedLine = ui.htmlLineOffset + 2;
  const report = changedLineReport({
    source: ui.source,
    htmlLineOffset: ui.htmlLineOffset,
    functionsList: functionsByScript.get('index.html'),
    changedLines: new Set([changedLine])
  });
  assert.deepEqual(report.covered, [changedLine]);
  assert.equal(report.percent, 100);
});

test('verifyLineMapping rejects a missing anchor and a shifted anchor', () => {
  assert.throws(() => verifyLineMapping('markup only\n', 'const x = 1;\n', 0), /anchor missing/);
  assert.throws(() => verifyLineMapping('first\nsecond\n', 'function addEvent() {}\n', 1), /line mapping broken/);
});

test('executable but unmapped changed lines count as uncovered and never report 100', () => {
  const source = 'const a = 1;\nconst b = 2;\nconst c = 3;\n';
  const functions = [
    { functionName: 'f', ranges: [{ startOffset: 0, endOffset: source.indexOf('\n') + 1, count: 1 }] }
  ];
  const report = changedLineReport({
    source,
    htmlLineOffset: 0,
    functionsList: [functions],
    changedLines: new Set([1, 2, 3])
  });
  assert.deepEqual(report.covered, [1]);
  assert.deepEqual(report.unmapped, [2, 3]);
  assert.deepEqual(report.uncovered, []);
  assert.equal(report.executable, 3);
  assert.equal(Math.round(report.percent), 33);
  assert.ok(report.percent < 100);
});

test('comment, brace-only and blank changed lines are non-executable', () => {
  const source = '// note\nconst a = 1;\n/* block */\n* star\n{\n}\n';
  const functions = [
    { functionName: '', ranges: [{ startOffset: 0, endOffset: source.length, count: 1 }] }
  ];
  const report = changedLineReport({
    source,
    htmlLineOffset: 0,
    functionsList: [functions],
    changedLines: new Set([1, 2, 3, 4, 5, 6, 7])
  });
  assert.deepEqual(report.nonExecutable, [1, 3, 4, 5, 6, 7]);
  assert.deepEqual(report.covered, [2]);
  assert.equal(report.executable, 1);
});

test('missing v8 artifacts leave every executable line unmapped and the check fails', () => {
  const source = 'const a = 1;\nconst b = 2;\n\nfunction f() {\n  return a + b;\n}\n';
  const report = deltaFileLineReport(source, []);
  assert.equal(report.covered.length, 0);
  assert.equal(report.uncovered.length, 0);
  assert.equal(report.unmapped.length, 4);
  assert.equal(report.executable, 4);
  assert.equal(report.percent, 0);
  const failures = coverageFailures('debug-ui/script.mjs', report, 80);
  assert.ok(failures.some(line => line.includes('without v8 range mapping')));
  assert.ok(failures.some(line => line.includes('below the 80% minimum')));
});

test('a single unmapped executable line fails the check even above the minimum', () => {
  const lines = [];
  for (let i = 0; i < 10; i += 1) {
    lines.push(`const v${i} = ${i};`);
  }
  const source = `${lines.join('\n')}\n`;
  const holeStart = source.indexOf('const v5');
  const holeEnd = source.indexOf('const v6');
  const functions = [
    {
      functionName: 'f',
      ranges: [
        { startOffset: 0, endOffset: holeStart, count: 4 },
        { startOffset: holeEnd, endOffset: source.length, count: 4 }
      ]
    }
  ];
  const changedLines = new Set();
  for (let i = 1; i <= 10; i += 1) {
    changedLines.add(i);
  }
  const report = changedLineReport({ source, htmlLineOffset: 0, functionsList: [functions], changedLines });
  assert.deepEqual(report.covered, [1, 2, 3, 4, 5, 7, 8, 9, 10]);
  assert.deepEqual(report.unmapped, [6]);
  assert.ok(report.percent > 80 && report.percent < 100);
  const failures = coverageFailures('debug-ui/script.mjs', report, 80);
  assert.equal(failures.length, 1);
  assert.ok(failures[0].includes('without v8 range mapping'));
});

test('collectScriptCoverages reports artifacts that miss a measured script', () => {
  const ui = createUi();
  const dir = mkdtempSync(path.join(tmpdir(), 'debug-ui-coverage-missing-'));
  const functions = [
    { functionName: '', ranges: [{ startOffset: 0, endOffset: ui.source.length, count: 1 }] }
  ];
  writeFileSync(path.join(dir, 'coverage-inline.json'), JSON.stringify({
    result: [{ url: `file://${indexHtmlPath}`, functions }]
  }));
  writeFileSync(path.join(dir, 'notes.txt'), 'ignored');
  const { functionsByScript, artifacts, artifactMapping } = collectScriptCoverages(dir);
  assert.equal(artifacts.length, 1);
  assert.equal(functionsByScript.get('index.html').length, 1);
  assert.equal(functionsByScript.get('test-harness.mjs').length, 0);
  assert.equal(functionsByScript.get('coverage-report.mjs').length, 0);
  assert.deepEqual(artifactMapping, [
    { artifact: path.join(dir, 'coverage-inline.json'), scripts: ['index.html'] }
  ]);
  const harnessReport = deltaFileLineReport('const x = 1;\n', functionsByScript.get('test-harness.mjs'));
  assert.equal(harnessReport.percent, 0);
  const failures = coverageFailures('debug-ui/test-harness.mjs', harnessReport, 80);
  assert.ok(failures.some(line => line.includes('without v8 range mapping')));
});
