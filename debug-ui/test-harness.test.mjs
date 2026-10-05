import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  createUi,
  extractInlineScript,
  flattenText,
  jsonResponse,
  errorResponse,
  deferred,
  sseResponse,
  makeEvent,
  agentRef,
  usage,
  attachTestChat,
  makeFeeder
} from './test-harness.mjs';

test('extractInlineScript returns the source and throws without an inline script block', () => {
  const { source, htmlLineOffset } = extractInlineScript('<p>before</p>\n<script>\nconst x = 1;\n</script>');
  assert.equal(source, '\nconst x = 1;\n');
  assert.equal(htmlLineOffset, 1);
  assert.throws(() => extractInlineScript('<!doctype html><p>no script</p>'), /no inline script block/);
  assert.throws(() => extractInlineScript('</script>'), /no inline script block/);
});

test('flattenText concatenates nested text and tolerates empty or textless nodes', () => {
  const ui = createUi();
  const parent = ui.evaluate('document.createElement("div")');
  const child = ui.evaluate('document.createElement("span")');
  child.textContent = 'inner';
  parent.append(child);
  parent.append(null);
  assert.equal(flattenText(parent), 'inner');
  assert.equal(flattenText(null), '');
  assert.equal(flattenText({ textContent: 'solo' }), 'solo');
  assert.equal(flattenText({ textContent: 42 }), '');
});

test('jsonResponse and errorResponse expose the contract shapes', async () => {
  const empty = jsonResponse(204, null);
  assert.equal(empty.ok, true);
  assert.equal(empty.status, 204);
  assert.equal(await empty.text(), '');
  const created = jsonResponse(201, { id: 'x' });
  assert.equal(created.ok, true);
  assert.equal(await created.text(), '{"id":"x"}');
  assert.equal(jsonResponse(199, {}).ok, false);
  assert.equal(jsonResponse(300, {}).ok, false);
  const failure = errorResponse(409, 'tool_already_resolved', 'already resolved');
  assert.equal(failure.ok, false);
  assert.deepEqual(JSON.parse(await failure.text()), {
    error: { type: 'error', code: 'tool_already_resolved', message: 'already resolved', details: null }
  });
});

test('deferred resolves and rejects the wrapped promise', async () => {
  const ok = deferred();
  ok.resolve('done');
  assert.equal(await ok.promise, 'done');
  const failed = deferred();
  failed.reject(new Error('boom'));
  await assert.rejects(failed.promise, /boom/);
});

test('sseResponse yields every chunk then completes', async () => {
  const response = sseResponse(['one', 'two']);
  const reader = response.body.getReader();
  const decoder = new TextDecoder();
  assert.equal(response.ok, true);
  assert.equal(response.status, 200);
  assert.equal(await response.text(), '');
  const first = await reader.read();
  assert.equal(first.done, false);
  assert.equal(decoder.decode(first.value), 'one');
  const second = await reader.read();
  assert.equal(decoder.decode(second.value), 'two');
  const end = await reader.read();
  assert.equal(end.done, true);
  assert.equal(end.value, undefined);
});

test('makeEvent, agentRef and usage fill defaults and accept overrides', () => {
  const defaults = makeEvent();
  assert.equal(defaults.seq, 1);
  assert.equal(defaults.id, 'evt_test_0');
  assert.equal(defaults.type, 'ping');
  const custom = makeEvent({ seq: 7, type: 'turn.started' });
  assert.equal(custom.seq, 7);
  assert.equal(custom.id, 'evt_test_7');
  assert.equal(custom.type, 'turn.started');
  assert.equal(agentRef().instance_id, 'ag_root_1');
  assert.equal(agentRef({ name: 'researcher' }).name, 'researcher');
  assert.equal(usage().cost_usd, 0.5);
  assert.equal(usage({ cost_usd: 0 }).cost_usd, 0);
});

test('attachTestChat selects a workspace and chat and makeFeeder numbers events', () => {
  const ui = createUi();
  const state = attachTestChat(ui);
  assert.equal(state.selectedWorkspace.id, 'ws_1');
  assert.equal(state.selectedChat.id, 'cht_test');
  const push = makeFeeder(ui);
  const first = push({});
  const second = push({});
  assert.equal(first.seq, 1);
  assert.equal(first.id, 'evt_test_1');
  assert.equal(second.seq, 2);
  assert.equal(second.id, 'evt_test_2');
});

test('createUi fetch rejects until stubbed and setFetch swaps the handler', async () => {
  const ui = createUi();
  await assert.rejects(ui.evaluate('fetch("/api/v1/tools")'), /fetch not stubbed/);
  const seen = [];
  ui.setFetch(async url => {
    seen.push(url);
    return jsonResponse(200, {});
  });
  await ui.evaluate('fetch("/api/v1/tools")');
  assert.deepEqual(seen, ['/api/v1/tools']);
  assert.equal(ui.evaluate('document.querySelector("#same") === document.querySelector("#same")'), true);
  assert.equal(ui.evaluate('window.localStorage.getItem("missing")'), null);
  ui.evaluate('window.localStorage.setItem("k", 42)');
  assert.equal(ui.evaluate('window.localStorage.getItem("k")'), '42');
});

test('the fake element api supports the dom surface the inline script uses', () => {
  const ui = createUi();
  const el = ui.evaluate('document.createElement("div")');
  const child = ui.evaluate('document.createTextNode("t")');
  assert.equal(el.tagName, 'div');
  assert.equal(child.tagName, '#text');
  el.append(child);
  assert.deepEqual(el.children, [child]);
  el.replaceChildren();
  assert.equal(el.children.length, 0);
  let handled = 0;
  el.addEventListener('click', event => {
    event.preventDefault();
    handled += 1;
  });
  el.dispatch('click');
  el.dispatch('submit');
  el.dispatch('click');
  assert.equal(handled, 2);
  el.setAttribute('aria-label', 'label');
  assert.equal(el.attributes.get('aria-label'), 'label');
  el.value = 'draft';
  el.checked = true;
  el.reset();
  assert.equal(el.value, '');
  assert.equal(el.checked, false);
  assert.throws(() => {
    el.innerHTML = '<b>markup</b>';
  }, /innerHTML is forbidden/);
});
