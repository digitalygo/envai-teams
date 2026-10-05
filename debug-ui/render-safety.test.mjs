import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  createUi,
  makeFeeder,
  attachTestChat,
  agentRef,
  usage,
  flattenText
} from './test-harness.mjs';

const childAgent = agentRef({
  instance_id: 'ag_child_1',
  name: 'researcher',
  role: 'member',
  parent_id: 'ag_root_1'
});

function collectTagNames(node, acc = []) {
  if (node.tagName) {
    acc.push(node.tagName);
  }
  for (const child of node.children || []) {
    collectTagNames(child, acc);
  }
  return acc;
}

function collectByClass(node, className, acc = []) {
  if (node.className && String(node.className).split(' ').includes(className)) {
    acc.push(node);
  }
  for (const child of node.children || []) {
    collectByClass(child, className, acc);
  }
  return acc;
}

test('event payload strings render as text without any markup injection', () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = makeFeeder(ui);
  const hostile = '<script>alert(1)</script><img src=x onerror=alert(1)>';
  push({ type: 'turn.started', turn_id: 'cmpl_t1', data: { turn_id: 'cmpl_t1', input: hostile } });
  push({ type: 'agent.started', turn_id: 'cmpl_t1', agent: childAgent, data: {} });
  push({ type: 'agent.tool.start', turn_id: 'cmpl_t1', agent: childAgent, data: { call_id: 'call-1', tool_name: 'read_wiki', kind: 'builtin', args: { page: hostile } } });
  push({ type: 'agent.tool.complete', turn_id: 'cmpl_t1', agent: childAgent, data: { call_id: 'call-1', result: hostile, is_error: false, usage: usage() } });
  push({ type: 'agent.done', turn_id: 'cmpl_t1', agent: childAgent, data: { status: 'completed', summary: hostile, usage: usage(), duration_ms: 1 } });
  push({ type: 'agent.context.compacting', turn_id: 'cmpl_t1', agent: agentRef(), data: { turn_id: 'cmpl_t1', reason: hostile } });
  push({ type: 'agent.context.compacted', turn_id: 'cmpl_t1', agent: agentRef(), data: { turn_id: 'cmpl_t1', new_context: hostile } });
  push({ type: 'agent.tool.request', turn_id: 'cmpl_t1', agent: childAgent, data: { call_id: 'tc_hostile', tool_name: 'my_tool', kind: 'client', args: { payload: hostile }, signature: null } });
  push({ type: 'agent.tool.result', turn_id: 'cmpl_t1', agent: childAgent, data: { call_id: 'tc_hostile', output: hostile, is_error: false } });
  push({ type: 'agent.text.done', turn_id: 'cmpl_t1', agent: agentRef(), data: { text: hostile } });
  for (const root of [ui.elements.transcriptList, ui.elements.subagentList, ui.elements.clientToolList]) {
    const tags = collectTagNames(root);
    assert.ok(!tags.includes('script'));
    assert.ok(!tags.includes('img'));
    assert.ok(!tags.includes('svg'));
    assert.ok(flattenText(root).includes(hostile));
  }
});

test('client tool payloads render as text without any markup injection', () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = makeFeeder(ui);
  const hostile = '<iframe src=javascript:alert(1)>';
  push({ type: 'turn.started', turn_id: 'cmpl_t1', data: { turn_id: 'cmpl_t1', input: 'q' } });
  push({ type: 'agent.tool.request', turn_id: 'cmpl_t1', agent: childAgent, data: { call_id: 'tc_1', tool_name: 'my_tool', kind: 'client', args: { payload: hostile }, signature: null } });
  push({ type: 'agent.tool.result', turn_id: 'cmpl_t1', agent: childAgent, data: { call_id: 'tc_1', output: hostile, is_error: true } });
  const list = ui.elements.clientToolList;
  assert.ok(!collectTagNames(list).includes('iframe'));
  assert.ok(flattenText(list).includes(hostile));
  const pres = collectByClass(list, 'client-tool-pre');
  assert.ok(pres.length >= 2);
  for (const pre of pres) {
    assert.equal(pre.children.length, 0);
  }
});

test('statuses carry words and not only styling classes', () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = makeFeeder(ui);
  push({ type: 'agent.started', turn_id: 'cmpl_t1', agent: childAgent, data: {} });
  push({ type: 'agent.tool.request', turn_id: 'cmpl_t1', agent: childAgent, data: { call_id: 'tc_1', tool_name: 'my_tool', kind: 'client', args: {}, signature: null } });
  push({ type: 'agent.tool.result', turn_id: 'cmpl_t1', agent: childAgent, data: { call_id: 'tc_1', output: JSON.stringify({ code: 'tool_timeout', message: 'tool timed out' }), is_error: true } });
  push({ type: 'agent.done', turn_id: 'cmpl_t1', agent: childAgent, data: { status: 'failed', summary: 'went wrong', usage: usage(), duration_ms: 1 } });
  const pills = collectByClass(ui.elements.subagentList, 'status-pill')
    .concat(collectByClass(ui.elements.clientToolList, 'status-pill'));
  assert.ok(pills.length >= 2);
  for (const pill of pills) {
    assert.ok(pill.textContent.trim().length > 0);
  }
  const rendered = flattenText(ui.elements.subagentList) + flattenText(ui.elements.clientToolList);
  assert.ok(rendered.includes('failed'));
  assert.ok(rendered.includes('timed out'));
  const bubbles = collectByClass(ui.elements.transcriptList, 'done-bubble');
  assert.equal(bubbles.length, 1);
  assert.ok(bubbles[0].className.includes('failed'));
  assert.ok(flattenText(ui.elements.transcriptList).includes('researcher done: failed'));
});

test('closed cards without a result say so instead of showing an empty success', () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = makeFeeder(ui);
  push({ type: 'turn.started', turn_id: 'cmpl_t1', data: { turn_id: 'cmpl_t1', input: 'q' } });
  push({ type: 'agent.tool.request', turn_id: 'cmpl_t1', agent: childAgent, data: { call_id: 'tc_1', tool_name: 'my_tool', kind: 'client', args: {}, signature: null } });
  push({ type: 'turn.cancelled', turn_id: 'cmpl_t1', data: { turn_id: 'cmpl_t1', reason: 'user_cancelled', usage: usage(), cost: 0.5, chat_usage: usage(), chat_cost: 0.5 } });
  const rendered = flattenText(ui.elements.clientToolList);
  assert.ok(rendered.includes('No result recorded.'));
  assert.ok(!rendered.includes('resolved'));
  assert.ok(!rendered.includes('Output'));
});

test('per-agent usage snapshots show tokens and cost on the card', () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = makeFeeder(ui);
  push({ type: 'agent.started', turn_id: 'cmpl_t1', agent: childAgent, data: {} });
  push({ type: 'agent.done', turn_id: 'cmpl_t1', agent: childAgent, data: { status: 'completed', summary: 'ok', usage: usage({ input_tokens: 10, output_tokens: 5, cost_usd: 0.5 }), duration_ms: 1 } });
  const rendered = flattenText(ui.elements.subagentList);
  assert.ok(rendered.includes('15 tokens'));
  assert.ok(rendered.includes('$0.50'));
});
