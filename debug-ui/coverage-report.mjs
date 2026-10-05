import { execFileSync } from 'node:child_process';
import { readFileSync, readdirSync, writeFileSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { extractInlineScript, indexHtmlPath } from './test-harness.mjs';

const repoRoot = path.dirname(path.dirname(indexHtmlPath));

export const measuredScriptNames = ['test-harness.mjs', 'coverage-report.mjs'];

export function measuredScriptFiles() {
  return measuredScriptNames.map(name => ({
    name,
    source: readFileSync(fileURLToPath(new URL(`./${name}`, import.meta.url)), 'utf8')
  }));
}

export function parseChangedLines(diffText) {
  const changed = new Set();
  const lines = diffText.split('\n');
  let index = 0;
  while (index < lines.length) {
    const hunk = /^@@ -\d+(?:,\d+)? \+(\d+)(?:,(\d+))? @@/.exec(lines[index]);
    if (!hunk) {
      index += 1;
      continue;
    }
    let newLine = Number(hunk[1]);
    index += 1;
    while (index < lines.length && !lines[index].startsWith('@@') && !lines[index].startsWith('diff ')) {
      const line = lines[index];
      if (line.startsWith('\\')) {
        index += 1;
        continue;
      }
      if (line.startsWith('-') && !line.startsWith('---')) {
        index += 1;
        continue;
      }
      if (line.startsWith('+') && !line.startsWith('+++')) {
        changed.add(newLine);
      }
      newLine += 1;
      index += 1;
    }
  }
  return changed;
}

export function changedLinesFromGit(reference) {
  const diff = execFileSync('git', ['diff', '-U0', reference, '--', 'debug-ui/index.html'], {
    cwd: repoRoot,
    encoding: 'utf8'
  });
  return parseChangedLines(diff);
}

export function lineStartOffsets(source) {
  const starts = [0];
  for (let i = 0; i < source.length; i += 1) {
    if (source[i] === '\n') {
      starts.push(i + 1);
    }
  }
  return starts;
}

function isExecutableLine(text) {
  const trimmed = text.trim();
  if (!trimmed) {
    return false;
  }
  if (trimmed.startsWith('//') || trimmed.startsWith('/*') || trimmed.startsWith('*')) {
    return false;
  }
  return !/^[{}[\]();,]*$/.test(trimmed);
}

export function lineHitCounts(source, functionsList) {
  const starts = lineStartOffsets(source);
  const counts = new Map();
  for (const functions of functionsList) {
    const ranges = [];
    for (const fn of functions) {
      for (const range of fn.ranges) {
        ranges.push(range);
      }
    }
    for (let line = 0; line < starts.length; line += 1) {
      const lineEnd = line + 1 < starts.length ? starts[line + 1] : source.length;
      let probe = starts[line];
      while (probe < lineEnd && /\s/.test(source[probe])) {
        probe += 1;
      }
      if (probe >= lineEnd) {
        continue;
      }
      let innermost = null;
      for (const range of ranges) {
        if (range.startOffset <= probe && probe < range.endOffset) {
          if (!innermost || range.endOffset - range.startOffset < innermost.endOffset - innermost.startOffset) {
            innermost = range;
          }
        }
      }
      if (!innermost) {
        continue;
      }
      const merged = counts.get(line);
      counts.set(line, merged === undefined ? innermost.count : Math.max(merged, innermost.count));
    }
  }
  return counts;
}

export function verifyLineMapping(html, source, htmlLineOffset) {
  const htmlLines = html.split('\n');
  const anchors = ['function addEvent', 'function resolveClientTool', 'function renderUsage', 'function sendMessage'];
  for (const anchor of anchors) {
    const sourceLine = source.split('\n').findIndex(line => line.includes(anchor));
    if (sourceLine < 0) {
      throw new Error(`line mapping anchor missing from the inline script: ${anchor}`);
    }
    const htmlLine = sourceLine + htmlLineOffset;
    if (!htmlLines[htmlLine] || !htmlLines[htmlLine].includes(anchor)) {
      throw new Error(`line mapping broken for ${anchor}: expected index.html line ${htmlLine + 1}`);
    }
  }
  return true;
}

export function changedLineReport({ source, htmlLineOffset, functionsList, changedLines }) {
  const counts = lineHitCounts(source, functionsList);
  const sourceLines = source.split('\n');
  const covered = [];
  const uncovered = [];
  const nonExecutable = [];
  const outsideScript = [];
  const unmapped = [];
  for (const changedLine of [...changedLines].sort((a, b) => a - b)) {
    const sourceLine = changedLine - htmlLineOffset - 1;
    if (sourceLine < 0 || sourceLine >= sourceLines.length) {
      outsideScript.push(changedLine);
      continue;
    }
    if (!isExecutableLine(sourceLines[sourceLine])) {
      nonExecutable.push(changedLine);
      continue;
    }
    if (!counts.has(sourceLine)) {
      unmapped.push(changedLine);
      continue;
    }
    if (counts.get(sourceLine) > 0) {
      covered.push(changedLine);
    } else {
      uncovered.push(changedLine);
    }
  }
  const executable = covered.length + uncovered.length + unmapped.length;
  return {
    covered,
    uncovered,
    nonExecutable,
    outsideScript,
    unmapped,
    executable,
    percent: executable === 0 ? 100 : (covered.length / executable) * 100
  };
}

export function deltaFileLineReport(source, functionsList) {
  const changedLines = new Set();
  const lineCount = source.split('\n').length;
  for (let line = 1; line <= lineCount; line += 1) {
    changedLines.add(line);
  }
  return changedLineReport({ source, htmlLineOffset: 0, functionsList, changedLines });
}

export function collectScriptCoverages(coverageDir, scriptNames = ['index.html', ...measuredScriptNames]) {
  const functionsByScript = new Map(scriptNames.map(name => [name, []]));
  const artifacts = [];
  const artifactMapping = [];
  for (const name of readdirSync(coverageDir)) {
    if (!name.endsWith('.json')) {
      continue;
    }
    const filePath = path.join(coverageDir, name);
    artifacts.push(filePath);
    const document = JSON.parse(readFileSync(filePath, 'utf8'));
    const matched = [];
    for (const entry of document.result || []) {
      const url = String(entry.url || '');
      for (const scriptName of scriptNames) {
        if (url.endsWith(scriptName)) {
          functionsByScript.get(scriptName).push(entry.functions);
          if (!matched.includes(scriptName)) {
            matched.push(scriptName);
          }
        }
      }
    }
    artifactMapping.push({ artifact: filePath, scripts: matched });
  }
  return { functionsByScript, artifacts, artifactMapping };
}

export function coverageFailures(name, report, minimum) {
  const failures = [];
  if (report.unmapped.length > 0) {
    failures.push(`${name}: ${report.unmapped.length} executable lines without v8 range mapping (counted as uncovered)`);
  }
  if (report.percent < minimum) {
    failures.push(`${name}: coverage ${report.percent.toFixed(1)}% is below the ${minimum}% minimum`);
  }
  return failures;
}

function listOrNone(lines) {
  return lines.length ? lines.join(', ') : 'none';
}

function formatReport({ reference, changedCount, inline, artifactMapping, scriptReports, scriptStartLine, scriptEndLine }) {
  const mappingLines = artifactMapping.length
    ? artifactMapping.map(entry => `  - ${entry.artifact}: ${entry.scripts.length ? entry.scripts.join(', ') : 'no measured script'}`)
    : ['  - none'];
  const lines = [
    '# Debug ui delta coverage',
    '',
    '- raw v8 artifact mapping:',
    ...mappingLines,
    `- inline script mapped to debug-ui/index.html lines ${scriptStartLine}-${scriptEndLine}`,
    `- changed lines against ${reference}: ${changedCount}`,
    `- executable changed lines: ${inline.executable}`,
    `- covered changed lines: ${inline.covered.length}`,
    `- uncovered changed lines: ${listOrNone(inline.uncovered)}`,
    `- executable but unmapped changed lines (counted as uncovered): ${listOrNone(inline.unmapped)}`,
    `- non-executable changed lines (markup, style, blanks): ${inline.nonExecutable.length}`,
    `- changed lines outside the inline script: ${listOrNone(inline.outsideScript)}`,
    `- inline changed-line coverage: ${inline.percent.toFixed(1)}%`,
    '',
    '## Executable delta scripts',
    ''
  ];
  for (const entry of scriptReports) {
    lines.push(`- debug-ui/${entry.name}: ${entry.report.percent.toFixed(1)}% (${entry.report.covered.length} of ${entry.report.executable} executable lines covered, ${entry.report.unmapped.length} unmapped, ${entry.artifactCount} v8 artifacts)`);
  }
  return lines.join('\n');
}

function main() {
  const args = process.argv.slice(2);
  let coverageDir = process.env.NODE_V8_COVERAGE || '';
  let reference = 'HEAD';
  let outPath = '';
  let check = false;
  let minimum = 80;
  for (let i = 0; i < args.length; i += 1) {
    if (args[i] === '--changed-from') {
      reference = args[i + 1];
      i += 1;
    } else if (args[i] === '--out') {
      outPath = args[i + 1];
      i += 1;
    } else if (args[i] === '--check') {
      check = true;
    } else if (args[i] === '--min') {
      minimum = Number(args[i + 1]);
      i += 1;
    } else {
      coverageDir = args[i];
    }
  }
  if (!coverageDir) {
    console.error('usage: NODE_V8_COVERAGE=<dir> node debug-ui/coverage-report.mjs [coverageDir] [--changed-from <ref>] [--out <file>] [--check] [--min <percent>]');
    console.error('collect artifacts first: NODE_V8_COVERAGE=debug-ui/.coverage node --test debug-ui/*.test.mjs');
    process.exit(2);
  }
  const html = readFileSync(indexHtmlPath, 'utf8');
  const { source, htmlLineOffset } = extractInlineScript(html);
  verifyLineMapping(html, source, htmlLineOffset);
  const { functionsByScript, artifactMapping } = collectScriptCoverages(coverageDir);
  const changedLines = changedLinesFromGit(reference);
  const inline = changedLineReport({
    source,
    htmlLineOffset,
    functionsList: functionsByScript.get('index.html'),
    changedLines
  });
  const scriptReports = measuredScriptFiles().map(entry => ({
    name: entry.name,
    report: deltaFileLineReport(entry.source, functionsByScript.get(entry.name)),
    artifactCount: artifactMapping.filter(item => item.scripts.includes(entry.name)).length
  }));
  const text = formatReport({
    reference,
    changedCount: changedLines.size,
    inline,
    artifactMapping,
    scriptReports,
    scriptStartLine: htmlLineOffset + 2,
    scriptEndLine: htmlLineOffset + 1 + source.split('\n').length - 1
  });
  console.log(text);
  if (outPath) {
    writeFileSync(outPath, `${text}\n`);
  }
  if (check) {
    const scopes = [
      { name: 'debug-ui/index.html inline changed lines', report: inline },
      ...scriptReports.map(entry => ({ name: `debug-ui/${entry.name}`, report: entry.report }))
    ];
    const failures = scopes.flatMap(scope => coverageFailures(scope.name, scope.report, minimum));
    if (failures.length > 0) {
      failures.forEach(failure => console.error(failure));
      process.exit(1);
    }
  }
}

if (process.argv[1] && import.meta.url.endsWith(path.basename(process.argv[1]))) {
  main();
}
