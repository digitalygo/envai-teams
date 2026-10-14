import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { once } from 'node:events';
import { fileURLToPath } from 'node:url';
import { createUi, attachTestChat } from './test-harness.mjs';

async function waitFor(check, description) {
  const deadline = Date.now() + 7000;
  while (!check()) {
    if (Date.now() >= deadline) {
      throw new Error(`Timed out waiting for ${description}`);
    }
    await new Promise(resolve => setTimeout(resolve, 5));
  }
}

const server = spawn(process.execPath, [fileURLToPath(new URL('./server.mjs', import.meta.url))], {
  env: { ...process.env, HOST: '127.0.0.1', PORT: '0', EDGE_URL: process.env.DEBUG_UI_GATEWAY_URL },
  stdio: ['ignore', 'pipe', 'pipe']
});
const interfaces = [];
try {
  const origin = await new Promise((resolve, reject) => {
    let stdout = '';
    let stderr = '';
    server.stdout.on('data', chunk => {
      stdout += chunk;
      const match = stdout.match(/Debug ui listening on (http:\/\/[^\s]+)/);
      if (match) resolve(match[1]);
    });
    server.stderr.on('data', chunk => { stderr += chunk; });
    server.once('error', reject);
    server.once('exit', code => reject(new Error(`Proxy exited ${code}: ${stderr}`)));
  });
  const traces = [];
  const ui = createUi({ fetch: async (path, options) => {
    const response = await fetch(origin + path, options);
    traces.push({ path, status: response.status, selector: options.headers.get('X-Envai-Contract-Version'), acknowledged: response.headers.get('X-Envai-Contract-Version') });
    return response;
  } });
  interfaces.push(ui);
  attachTestChat(ui);
  ui.state().selectedChat.id = 'cht_1';
  ui.elements.apiKey.value = 'synthetic-debug-ui-token';

  for (const operation of ['messages', 'cancel', 'steer', 'tool-output']) {
    for (const selector of [null, '3']) {
      const headers = { Authorization: 'Bearer synthetic-debug-ui-token', 'Content-Type': 'application/json' };
      if (selector) headers['X-Envai-Contract-Version'] = selector;
      const response = await fetch(`${origin}/api/v1/chats/cht_1/${operation}`, { method: 'POST', headers, body: '{}' });
      assert.equal(response.status, 426);
      assert.equal(response.headers.get('X-Envai-Required-Contract-Version'), '3');
      assert.equal((await response.json()).error.code, 'contract_upgrade_required');
    }
  }
  const before = await fetch(`${origin}/api/v1/debug-fixture/state`);
  assert.equal((await before.json()).provider_calls, 0);
  const historical = await fetch(`${origin}/api/v1/chats/cht_1/events`, { signal: AbortSignal.timeout(5000) });
  assert.equal(historical.status, 200);
  assert.equal(historical.headers.get('X-Envai-Contract-Version'), '2');
  assert.equal(await historical.text(), '');
  const legacyUi = createUi({ fetch: (path, options) => {
    options.headers.delete('X-Envai-Contract-Version');
    return fetch(origin + path.replace('/api/v1/atp/v3/', '/api/v1/'), options);
  } });
  attachTestChat(legacyUi);
  legacyUi.state().selectedChat.id = 'cht_1';
  await legacyUi.invoke('streamEvents');
  assert.equal(legacyUi.state().streamMessageKind, 'error');
  assert.match(legacyUi.state().streamMessage, /did not acknowledge/);
  assert.equal(legacyUi.state().streamController, null);

  ui.elements.message.value = 'synthetic integration message';
  await ui.invoke('sendMessage');
  assert.ok(ui.state().turnId, ui.state().turnMessage);
  const turnId = ui.state().turnId;
  const knownZero = process.env.DEBUG_UI_SCENARIO === 'known-zero';
  const cancel = process.env.DEBUG_UI_SCENARIO === 'cancel';
  if (!knownZero) {
    await waitFor(() => ui.state().clientTools.size === 1, 'the replayed client-tool request');
    assert.equal(ui.state().streamMessage, 'Streaming events.');
    assert.ok(ui.state().events.every(event => event.v === 3));
    const requestSequence = ui.state().lastSeq;
    ui.elements.message.value = 'synthetic steer note';
    await ui.invoke('steerTurn');
    assert.match(ui.state().turnMessage, /Steer note recorded/);
    await waitFor(() => ui.state().events.some(event => event.type === 'turn.steered' && event.seq > requestSequence), 'the live steer event');
    const entry = [...ui.state().clientTools.values()][0];
    await ui.invoke('resolveClientTool', entry, '{"synthetic":true}', false, { textContent: '', className: '' });
    await waitFor(() => entry.hasResult, 'the live authoritative tool result');
    assert.equal(entry.output, '{"synthetic":true}');

    if (cancel) {
      await ui.invoke('cancelTurn');
    } else {
      const release = await fetch(`${origin}/api/v1/debug-fixture/release`, { method: 'POST' });
      assert.equal(release.status, 204);
    }
  }
  await waitFor(() => ui.state().closedTurnIds.has(turnId), 'the live terminal event');
  const terminal = ui.state().events.find(event => event.type === (cancel ? 'turn.cancelled' : 'turn.completed'));
  assert.ok(terminal);
  assert.equal(terminal.data.cost, knownZero ? 0 : null);
  assert.equal(terminal.data.usage.cost_usd, knownZero ? 0 : null);
  assert.equal(ui.elements.costCount.textContent, knownZero ? '$0.00' : 'Unknown');
  assert.ok(ui.elements.chatLifetime.textContent.endsWith(knownZero ? '$0.00' : 'Unknown'));
  ui.invoke('stopEventStream');

  const replay = createUi({ fetch: (path, options) => fetch(origin + path, options) });
  interfaces.push(replay);
  attachTestChat(replay);
  replay.state().selectedChat.id = 'cht_1';
  const replaying = replay.invoke('streamEvents');
  await waitFor(() => replay.state().closedTurnIds.has(turnId), 'the v3 terminal replay');
  assert.equal(replay.elements.costCount.textContent, ui.elements.costCount.textContent);
  assert.equal(replay.state().events.filter(event => event.type === terminal.type).length, 1);
  assert.ok(replay.state().events.every(event => event.v === 3));
  assert.equal(replay.state().streamMessage, 'Streaming events.');
  replay.invoke('stopEventStream');
  await replaying;

  const incompatible = await fetch(`${origin}/api/v1/chats/cht_1/events`);
  assert.equal(incompatible.status, 426);
  assert.equal((await incompatible.json()).error.code, 'contract_upgrade_required');
  for (const trace of traces) {
    assert.ok(trace.path.startsWith('/api/v1/atp/v3/chats/cht_1/'));
    assert.equal(trace.selector, '3');
    assert.equal(trace.acknowledged, '3');
    assert.ok([200, 202, 204].includes(trace.status), JSON.stringify(trace));
  }
  assert.equal(traces.length, knownZero ? 2 : cancel ? 5 : 4);
  console.log(JSON.stringify({ scenario: process.env.DEBUG_UI_SCENARIO, traces, terminal: terminal.type, renderedCost: ui.elements.costCount.textContent, replayedEvents: replay.state().events.length }));
} finally {
  for (const ui of interfaces) ui.invoke('stopEventStream');
  if (server.exitCode === null) {
    const exited = once(server, 'exit');
    server.kill('SIGTERM');
    await exited;
  }
}
