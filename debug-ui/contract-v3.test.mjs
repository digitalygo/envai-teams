import { test } from 'node:test';
import assert from 'node:assert/strict';
import { createUi, attachTestChat, jsonResponse, sseResponse, makeFeeder, usage, agentRef, flattenText } from './test-harness.mjs';

const atpPrefix = '/api/v1/atp/v3/chats/';

function selectedUi(fetch) {
  const ui = createUi({ fetch });
  attachTestChat(ui);
  ui.elements.apiKey.value = 'synthetic-contract-token';
  ui.elements.message.value = 'synthetic message';
  return ui;
}

async function invokeCaller(ui, caller) {
  if (caller === 'sendMessage') {
    ui.state().streamController = new AbortController();
  } else if (caller === 'cancelTurn' || caller === 'steerTurn') {
    ui.state().turnId = 'cmpl_contract';
  }
  if (caller === 'resolveClientTool') {
    const entry = { callId: 'call_contract', status: 'pending', hasResult: false };
    ui.state().clientTools.set(entry.callId, entry);
    await ui.invoke(caller, entry, '{}', false, { textContent: '', className: '' });
    return entry.error;
  }
  await ui.invoke(caller);
  return caller === 'streamEvents' ? ui.state().streamMessage : ui.state().turnMessage;
}

const callers = [
  ['sendMessage', 'messages'],
  ['cancelTurn', 'cancel'],
  ['steerTurn', 'steer'],
  ['resolveClientTool', 'tool-output'],
  ['streamEvents', 'events?after=0']
];

for (const [caller, route] of callers) {
  test(`${caller} selects the v3 route and exact header`, async () => {
    const requests = [];
    const ui = selectedUi(async (path, options) => {
      requests.push({ path, options });
      return caller === 'streamEvents' ? sseResponse([]) : jsonResponse(202, { turn_id: 'cmpl_contract' });
    });
    await invokeCaller(ui, caller);
    assert.equal(requests.length, 1);
    const [{ path, options }] = requests;
    assert.equal(path, `${atpPrefix}cht_test/${route}`);
    assert.equal(options.headers.get('X-Envai-Contract-Version'), '3');
    assert.equal(options.headers.get('Authorization'), 'Bearer synthetic-contract-token');
    assert.equal(options.method || 'GET', caller === 'streamEvents' ? 'GET' : 'POST');
  });

  for (const acknowledgement of [null, '2', '3,2', '03']) {
    test(`${caller} rejects acknowledgement ${String(acknowledgement)} before applying the response`, async () => {
      let cancelled = false;
      const ui = selectedUi(async () => ({
        ok: true,
        status: 202,
        headers: new Headers(acknowledgement === null ? {} : { 'X-Envai-Contract-Version': acknowledgement }),
        text() { throw new Error('An incompatible payload must not be read'); },
        body: { cancel() { cancelled = true; }, getReader() { throw new Error('An incompatible stream must not be read'); } }
      }));
      assert.match(await invokeCaller(ui, caller), /did not acknowledge ATP contract version 3/);
      assert.equal(cancelled, true);
      assert.equal(ui.state().events.length, 0);
      if (caller === 'sendMessage') {
        assert.equal(ui.state().turnId, null);
        assert.equal(ui.elements.message.value, 'synthetic message');
      }
      if (caller === 'streamEvents') {
        assert.equal(ui.state().streamController, null);
        assert.equal(ui.state().streamMessageKind, 'error');
      }
    });
  }
}

test('contract acknowledgement is not required for control-plane APIs', async () => {
  const requests = [];
  const ui = selectedUi(async (path, options) => {
    requests.push({ path, options });
    return jsonResponse(200, { data: [] }, {});
  });
  const workspaces = await ui.invoke('loadWorkspaces');
  assert.deepEqual(requests.map(request => request.path), ['/api/v1/workspaces', '/api/v1/tools']);
  for (const request of requests) {
    assert.equal(request.options.headers.has('X-Envai-Contract-Version'), false);
  }
  assert.equal(workspaces.length, 0);
  assert.equal(ui.state().workspaces.length, 0);
  assert.equal(ui.state().selectedWorkspace, null);
});

test('v3 upgrade errors retain the gateway explanation and never activate a stream', async () => {
  const ui = selectedUi(async () => jsonResponse(426, { error: { code: 'contract_upgrade_required', message: 'use contract version 3' } }, {}));
  await ui.invoke('streamEvents');
  assert.equal(ui.state().streamMessage, 'Stream error: use contract version 3');
  assert.equal(ui.state().streamController, null);
  assert.equal(ui.state().events.length, 0);
});

test('a bodyless success without the contract acknowledgement fails closed', async () => {
  const ui = selectedUi(async () => jsonResponse(204, null, {}));
  await assert.rejects(ui.invoke('api', `${atpPrefix}cht_test/cancel`, { method: 'POST' }), /did not acknowledge/);
});

for (const value of [null, undefined, NaN, Infinity, -1, '', '0', false]) {
  test(`unknown or invalid cost ${String(value)} never becomes a known zero`, () => {
    const ui = selectedUi();
    const push = makeFeeder(ui);
    assert.equal(ui.elements.costCount.textContent, 'Unknown');
    push({ v: 3, type: 'turn.completed', data: { turn_id: 'cmpl_contract', usage: usage({ cost_usd: value }), cost: value, chat_usage: usage({ cost_usd: value }), chat_cost: value } });
    assert.equal(ui.state().turnUsage.costUsd, null);
    assert.equal(ui.state().chatLifetime.costUsd, null);
    assert.equal(ui.elements.costCount.textContent, 'Unknown');
    assert.match(ui.elements.chatLifetime.textContent, /Unknown/);
    assert.doesNotMatch(flattenText(ui.elements.transcriptList), /\$0\.00/);
  });
}

for (const value of [0, 1.25]) {
  test(`known cost ${value} is retained in terminal, activity and agent rendering`, () => {
    const ui = selectedUi();
    const push = makeFeeder(ui);
    const child = agentRef({ instance_id: 'ag_child', parent_id: 'ag_root', role: 'member' });
    push({ v: 3, type: 'agent.done', agent: child, data: { status: 'completed', usage: usage({ cost_usd: value }) } });
    push({ v: 3, type: 'turn.completed', data: { turn_id: 'cmpl_contract', usage: usage({ cost_usd: value }), chat_usage: usage({ cost_usd: value }) } });
    const cost = `$${value.toFixed(2)}`;
    assert.equal(ui.elements.costCount.textContent, cost);
    assert.ok(flattenText(ui.elements.subagentList).includes(cost));
    assert.ok(flattenText(ui.elements.transcriptList).includes(cost));
    assert.ok(ui.elements.chatLifetime.textContent.includes(cost));
    assert.equal(ui.invoke('usageSummary', { cost_usd: value }), `0 tokens | ${cost}`);
  });
}

test('explicit unknown terminal totals take precedence over nested numeric costs', () => {
  const ui = selectedUi();
  makeFeeder(ui)({ v: 3, type: 'turn.completed', data: { turn_id: 'cmpl_contract', cost: null, usage: usage(), chat_cost: null, chat_usage: usage() } });
  assert.equal(ui.elements.costCount.textContent, 'Unknown');
  assert.match(ui.elements.chatLifetime.textContent, /Unknown/);
});

test('an unknown agent cost remains unknown after further known usage', () => {
  const ui = selectedUi();
  const push = makeFeeder(ui);
  const child = agentRef({ instance_id: 'ag_child', parent_id: 'ag_root', role: 'member' });
  for (const cost of [0.5, null, 0.25]) {
    push({ v: 3, type: 'agent.tool.complete', agent: child, data: { call_id: `call_${cost}`, usage: usage({ cost_usd: cost }) } });
  }
  assert.equal(ui.state().subagents.get('ag_child').costUsd, null);
  assert.match(flattenText(ui.elements.subagentList), /Unknown/);
  assert.equal(ui.invoke('usageSummary', {}), '');
  assert.equal(ui.invoke('usageSummary', { cost_usd: null }), '0 tokens | Unknown');
});
