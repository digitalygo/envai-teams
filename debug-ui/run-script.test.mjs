import { test } from 'node:test';
import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { chmodSync, existsSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const runPath = fileURLToPath(new URL('./run.sh', import.meta.url));

function runScript(overrides = {}) {
  const dir = mkdtempSync(path.join(tmpdir(), 'envai-debug-ui-run-'));
  const nodeOutput = path.join(dir, 'fake-node.txt');
  const openOutput = path.join(dir, 'opened.txt');
  const fakeNode = path.join(dir, 'node');
  writeFileSync(fakeNode, '#!/usr/bin/env bash\nprintf \'HOST=%s\\nPORT=%s\\nEDGE_URL=%s\\nARGS=%s\\n\' "${HOST-}" "${PORT-}" "${EDGE_URL-}" "$*" > "${FAKE_NODE_OUT}"\n');
  for (const opener of ['open', 'xdg-open']) {
    const fakeOpener = path.join(dir, opener);
    writeFileSync(fakeOpener, '#!/usr/bin/env bash\necho opened > "${FAKE_OPEN_OUT}"\n');
    chmodSync(fakeOpener, 0o755);
  }
  chmodSync(fakeNode, 0o755);
  const env = {
    ...process.env,
    PATH: `${dir}:${process.env.PATH}`,
    OPEN_BROWSER: '0',
    FAKE_NODE_OUT: nodeOutput,
    FAKE_OPEN_OUT: openOutput
  };
  delete env.HOST;
  delete env.PORT;
  delete env.EDGE_URL;
  Object.assign(env, overrides);
  const result = spawnSync('bash', [runPath], { encoding: 'utf8', env });
  return {
    result,
    recorded: readFileSync(nodeOutput, 'utf8'),
    opened: existsSync(openOutput)
  };
}

test('run.sh forwards the loopback host default and the edge default to the server process', () => {
  const { result, recorded, opened } = runScript();
  assert.equal(result.status, 0, result.stderr);
  assert.ok(recorded.includes('HOST=127.0.0.1'));
  assert.ok(recorded.includes('PORT=3333'));
  assert.ok(recorded.includes('EDGE_URL=http://localhost:8111'));
  assert.ok(recorded.includes('ARGS=server.mjs'));
  assert.ok(result.stdout.includes('http://127.0.0.1:3333'));
  assert.equal(opened, false);
});

test('run.sh forwards the manual trial host port and edge overrides', () => {
  const { result, recorded, opened } = runScript({
    HOST: 'ui.example.test',
    PORT: '4444',
    EDGE_URL: 'http://edge.example.test:8111'
  });
  assert.equal(result.status, 0, result.stderr);
  assert.ok(recorded.includes('HOST=ui.example.test'));
  assert.ok(recorded.includes('PORT=4444'));
  assert.ok(recorded.includes('EDGE_URL=http://edge.example.test:8111'));
  assert.ok(result.stdout.includes('http://ui.example.test:4444'));
  assert.equal(opened, false);
});

test('run.sh opens the browser only when OPEN_BROWSER is enabled', () => {
  const disabled = runScript({ OPEN_BROWSER: '0' });
  assert.equal(disabled.opened, false);
  const enabled = runScript({ OPEN_BROWSER: '1' });
  assert.equal(enabled.result.status, 0, enabled.result.stderr);
  assert.equal(enabled.opened, true);
});
