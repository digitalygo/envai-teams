import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  createUi,
  makeFeeder,
  attachTestChat,
  agentRef,
  usage,
  jsonResponse,
  errorResponse,
  deferred,
  flattenText
} from './test-harness.mjs';

const childAgent = agentRef({
  instance_id: 'ag_child_1',
  name: 'researcher',
  role: 'member',
  parent_id: 'ag_root_1'
});

const otherChildAgent = agentRef({
  instance_id: 'ag_child_2',
  name: 'writer',
  role: 'member',
  parent_id: 'ag_root_1'
});

const timeoutOutput = JSON.stringify({ code: 'tool_timeout', message: 'tool timed out' });

function toolRow(ui, instanceId, callId) {
  return ui.state().subagents.get(instanceId).tools.get(callId);
}

test('agent.tool.complete respects is_error and distinguishes timeouts in tool rows', () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = makeFeeder(ui);
  push({ type: 'agent.started', turn_id: 'cmpl_t1', agent: childAgent, data: {} });
  push({ type: 'agent.tool.start', turn_id: 'cmpl_t1', agent: childAgent, data: { call_id: 'call-1', tool_name: 'read_wiki', kind: 'builtin', args: { page: 'a' } } });
  push({ type: 'agent.tool.complete', turn_id: 'cmpl_t1', agent: childAgent, data: { call_id: 'call-1', result: 'fine', is_error: false, usage: usage() } });
  push({ type: 'agent.tool.start', turn_id: 'cmpl_t1', agent: childAgent, data: { call_id: 'call-2', tool_name: 'read_wiki', kind: 'builtin', args: {} } });
  push({ type: 'agent.tool.complete', turn_id: 'cmpl_t1', agent: childAgent, data: { call_id: 'call-2', result: 'boom', is_error: true, usage: usage() } });
  push({ type: 'agent.tool.start', turn_id: 'cmpl_t1', agent: childAgent, data: { call_id: 'call-3', tool_name: 'read_wiki', kind: 'builtin', args: {} } });
  push({ type: 'agent.tool.complete', turn_id: 'cmpl_t1', agent: childAgent, data: { call_id: 'call-3', result: timeoutOutput, is_error: true, usage: usage() } });
  assert.equal(toolRow(ui, 'ag_child_1', 'call-1').status, 'ok');
  assert.equal(toolRow(ui, 'ag_child_1', 'call-2').status, 'error');
  assert.equal(toolRow(ui, 'ag_child_1', 'call-3').status, 'timed_out');
  const rendered = flattenText(ui.elements.subagentList);
  assert.ok(rendered.includes('timed out'));
  assert.ok(rendered.includes('error'));
  assert.ok(rendered.includes('ok'));
});

test('agent.tool.result respects is_error in subagent tool rows and client tool cards', () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = makeFeeder(ui);
  push({ type: 'agent.started', turn_id: 'cmpl_t1', agent: childAgent, data: {} });
  push({ type: 'agent.tool.request', turn_id: 'cmpl_t1', agent: childAgent, data: { call_id: 'tc_error', tool_name: 'my_tool', kind: 'client', args: { a: 1 }, signature: null } });
  push({ type: 'agent.tool.result', turn_id: 'cmpl_t1', agent: childAgent, data: { call_id: 'tc_error', output: 'exploded', is_error: true } });
  push({ type: 'agent.tool.request', turn_id: 'cmpl_t1', agent: childAgent, data: { call_id: 'tc_timeout', tool_name: 'my_tool', kind: 'client', args: {}, signature: null } });
  push({ type: 'agent.tool.result', turn_id: 'cmpl_t1', agent: childAgent, data: { call_id: 'tc_timeout', output: timeoutOutput, is_error: true } });
  push({ type: 'agent.tool.request', turn_id: 'cmpl_t1', agent: childAgent, data: { call_id: 'tc_ok', tool_name: 'my_tool', kind: 'client', args: {}, signature: null } });
  push({ type: 'agent.tool.result', turn_id: 'cmpl_t1', agent: childAgent, data: { call_id: 'tc_ok', output: 'done', is_error: false } });
  assert.equal(toolRow(ui, 'ag_child_1', 'tc_error').status, 'error');
  assert.equal(toolRow(ui, 'ag_child_1', 'tc_timeout').status, 'timed_out');
  assert.equal(toolRow(ui, 'ag_child_1', 'tc_ok').status, 'ok');
  assert.equal(ui.state().clientTools.get('tc_error').status, 'error');
  assert.equal(ui.state().clientTools.get('tc_timeout').status, 'timed_out');
  assert.equal(ui.state().clientTools.get('tc_ok').status, 'resolved');
  const cards = flattenText(ui.elements.clientToolList);
  assert.ok(cards.includes('Error output'));
  assert.ok(cards.includes('timed out'));
  assert.ok(cards.includes('exploded'));
});

test('client tool calls record the owning agent and turn', () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = makeFeeder(ui);
  push({ type: 'turn.started', turn_id: 'cmpl_t1', data: { turn_id: 'cmpl_t1', input: 'q' } });
  push({ type: 'agent.tool.request', turn_id: 'cmpl_t1', agent: childAgent, data: { call_id: 'tc_1', tool_name: 'my_tool', kind: 'client', args: {}, signature: null } });
  const entry = ui.state().clientTools.get('tc_1');
  assert.equal(entry.agentInstanceId, 'ag_child_1');
  assert.equal(entry.agentName, 'researcher');
  assert.equal(entry.turnId, 'cmpl_t1');
  assert.ok(flattenText(ui.elements.clientToolList).includes('researcher'));
  assert.ok(flattenText(ui.elements.clientToolList).includes('turn cmpl_t1'));
});

test('pending calls close cancelled on agent cancellation without fabricated results', () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = makeFeeder(ui);
  push({ type: 'agent.started', turn_id: 'cmpl_t1', agent: childAgent, data: {} });
  push({ type: 'agent.tool.request', turn_id: 'cmpl_t1', agent: childAgent, data: { call_id: 'tc_1', tool_name: 'my_tool', kind: 'client', args: {}, signature: null } });
  push({ type: 'agent.done', turn_id: 'cmpl_t1', agent: childAgent, data: { status: 'cancelled', summary: 'stopped', usage: usage(), duration_ms: 1 } });
  const entry = ui.state().clientTools.get('tc_1');
  assert.equal(entry.status, 'cancelled');
  assert.equal(entry.output, '');
  assert.equal(entry.hasResult, false);
  assert.ok(entry.note.includes('Closed at cancellation'));
  const cards = flattenText(ui.elements.clientToolList);
  assert.ok(cards.includes('No result recorded.'));
  assert.ok(!cards.includes('resolved'));
  assert.equal(toolRow(ui, 'ag_child_1', 'tc_1').status, 'cancelled');
});

test('pending calls close failed on agent failure and on unexplained agent completion', () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = makeFeeder(ui);
  push({ type: 'agent.started', turn_id: 'cmpl_t1', agent: childAgent, data: {} });
  push({ type: 'agent.tool.request', turn_id: 'cmpl_t1', agent: childAgent, data: { call_id: 'tc_fail', tool_name: 'my_tool', kind: 'client', args: {}, signature: null } });
  push({ type: 'agent.failed', turn_id: 'cmpl_t1', agent: childAgent, data: { code: 'exploded', message: 'it exploded' } });
  push({ type: 'agent.started', turn_id: 'cmpl_t1', agent: otherChildAgent, data: {} });
  push({ type: 'agent.tool.request', turn_id: 'cmpl_t1', agent: otherChildAgent, data: { call_id: 'tc_done', tool_name: 'my_tool', kind: 'client', args: {}, signature: null } });
  push({ type: 'agent.done', turn_id: 'cmpl_t1', agent: otherChildAgent, data: { status: 'completed', summary: 'ok', usage: usage(), duration_ms: 1 } });
  assert.equal(ui.state().clientTools.get('tc_fail').status, 'failed');
  assert.equal(ui.state().clientTools.get('tc_done').status, 'failed');
  assert.ok(ui.state().clientTools.get('tc_fail').note.includes('Closed at terminal'));
  assert.equal(ui.state().clientTools.get('tc_fail').output, '');
  assert.equal(ui.state().clientTools.get('tc_done').hasResult, false);
});

test('agent terminals only close the calls of their own agent', () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = makeFeeder(ui);
  push({ type: 'agent.started', turn_id: 'cmpl_t1', agent: childAgent, data: {} });
  push({ type: 'agent.started', turn_id: 'cmpl_t1', agent: otherChildAgent, data: {} });
  push({ type: 'agent.tool.request', turn_id: 'cmpl_t1', agent: childAgent, data: { call_id: 'tc_a', tool_name: 'my_tool', kind: 'client', args: {}, signature: null } });
  push({ type: 'agent.tool.request', turn_id: 'cmpl_t1', agent: otherChildAgent, data: { call_id: 'tc_b', tool_name: 'my_tool', kind: 'client', args: {}, signature: null } });
  push({ type: 'agent.done', turn_id: 'cmpl_t1', agent: childAgent, data: { status: 'cancelled', summary: 's', usage: usage(), duration_ms: 1 } });
  assert.equal(ui.state().clientTools.get('tc_a').status, 'cancelled');
  assert.equal(ui.state().clientTools.get('tc_b').status, 'pending');
});

test('turn terminals close every remaining pending or submitted call', () => {
  const cases = [
    ['turn.cancelled', { turn_id: 'cmpl_t1', reason: 'user_cancelled', usage: usage(), cost: 0.5, chat_usage: usage(), chat_cost: 0.5 }, 'cancelled'],
    ['turn.failed', { turn_id: 'cmpl_t1', code: 'upstream', message: 'down', usage: usage(), cost: 0.5, chat_usage: usage(), chat_cost: 0.5 }, 'failed'],
    ['turn.completed', { turn_id: 'cmpl_t1', usage: usage(), cost: 0.5, chat_usage: usage(), chat_cost: 0.5, finish_reason: 'completed' }, 'failed']
  ];
  for (const [type, data, expected] of cases) {
    const ui = createUi();
    attachTestChat(ui);
    const push = makeFeeder(ui);
    push({ type: 'turn.started', turn_id: 'cmpl_t1', data: { turn_id: 'cmpl_t1', input: 'q' } });
    push({ type: 'agent.tool.request', turn_id: 'cmpl_t1', agent: agentRef(), data: { call_id: 'tc_root', tool_name: 'my_tool', kind: 'client', args: {}, signature: null } });
    push({ type, turn_id: 'cmpl_t1', data });
    const entry = ui.state().clientTools.get('tc_root');
    assert.equal(entry.status, expected, `${type} should close as ${expected}`);
    assert.equal(entry.output, '');
    assert.equal(entry.hasResult, false);
  }
});

test('a manual 204 acknowledgement never fabricates a tool result', async () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = makeFeeder(ui);
  ui.setFetch(async () => jsonResponse(204, null));
  push({ type: 'turn.started', turn_id: 'cmpl_t1', data: { turn_id: 'cmpl_t1', input: 'q' } });
  push({ type: 'agent.tool.request', turn_id: 'cmpl_t1', agent: childAgent, data: { call_id: 'tc_1', tool_name: 'my_tool', kind: 'client', args: {}, signature: null } });
  const entry = ui.state().clientTools.get('tc_1');
  await ui.invoke('resolveClientTool', entry, '{"manual":true}', false, ui.elements.chatStatus);
  assert.equal(entry.status, 'submitted');
  assert.equal(entry.output, '');
  assert.equal(entry.hasResult, false);
  assert.ok(entry.note.includes('The stream result is authoritative.'));
  assert.equal(entry.submittedOutput, '{"manual":true}');
  assert.ok(flattenText(ui.elements.clientToolList).includes('Submitted output (the stream result is authoritative)'));
});

test('the authoritative SSE result replaces a submitted manual output', async () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = makeFeeder(ui);
  ui.setFetch(async () => jsonResponse(204, null));
  push({ type: 'turn.started', turn_id: 'cmpl_t1', data: { turn_id: 'cmpl_t1', input: 'q' } });
  push({ type: 'agent.tool.request', turn_id: 'cmpl_t1', agent: childAgent, data: { call_id: 'tc_1', tool_name: 'my_tool', kind: 'client', args: {}, signature: null } });
  const entry = ui.state().clientTools.get('tc_1');
  await ui.invoke('resolveClientTool', entry, 'manual attempt', true, ui.elements.chatStatus);
  push({ type: 'agent.tool.result', turn_id: 'cmpl_t1', agent: childAgent, data: { call_id: 'tc_1', output: 'AUTHORITATIVE', is_error: false } });
  assert.equal(entry.status, 'resolved');
  assert.equal(entry.output, 'AUTHORITATIVE');
  assert.equal(entry.isError, false);
  assert.equal(entry.submittedOutput, '');
});

test('a late 204 acknowledgement cannot overwrite the SSE result', async () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = makeFeeder(ui);
  const gate = deferred();
  ui.setFetch(async () => gate.promise);
  push({ type: 'turn.started', turn_id: 'cmpl_t1', data: { turn_id: 'cmpl_t1', input: 'q' } });
  push({ type: 'agent.tool.request', turn_id: 'cmpl_t1', agent: childAgent, data: { call_id: 'tc_1', tool_name: 'my_tool', kind: 'client', args: {}, signature: null } });
  const entry = ui.state().clientTools.get('tc_1');
  const pending = ui.invoke('resolveClientTool', entry, 'guessed value', true, ui.elements.chatStatus);
  push({ type: 'agent.tool.result', turn_id: 'cmpl_t1', agent: childAgent, data: { call_id: 'tc_1', output: 'AUTHORITATIVE', is_error: false } });
  gate.resolve(jsonResponse(204, null));
  await pending;
  assert.equal(entry.status, 'resolved');
  assert.equal(entry.output, 'AUTHORITATIVE');
  assert.equal(entry.isError, false);
  assert.ok(entry.note.includes('Manual output was not applied'));
});

test('a cancellation is preserved against a late manual acknowledgement', async () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = makeFeeder(ui);
  const gate = deferred();
  ui.setFetch(async () => gate.promise);
  push({ type: 'turn.started', turn_id: 'cmpl_t1', data: { turn_id: 'cmpl_t1', input: 'q' } });
  push({ type: 'agent.tool.request', turn_id: 'cmpl_t1', agent: childAgent, data: { call_id: 'tc_1', tool_name: 'my_tool', kind: 'client', args: {}, signature: null } });
  const entry = ui.state().clientTools.get('tc_1');
  const pending = ui.invoke('resolveClientTool', entry, 'guessed value', false, ui.elements.chatStatus);
  push({ type: 'turn.cancelled', turn_id: 'cmpl_t1', data: { turn_id: 'cmpl_t1', reason: 'user_cancelled', usage: usage(), cost: 0.5, chat_usage: usage(), chat_cost: 0.5 } });
  gate.resolve(jsonResponse(204, null));
  await pending;
  assert.equal(entry.status, 'cancelled');
  assert.equal(entry.output, '');
  assert.ok(entry.note.includes('Manual output was not applied'));
});

test('a 409 already resolved answer keeps the call pending instead of guessing', async () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = makeFeeder(ui);
  ui.setFetch(async () => errorResponse(409, 'tool_already_resolved', 'Tool call already resolved.'));
  push({ type: 'turn.started', turn_id: 'cmpl_t1', data: { turn_id: 'cmpl_t1', input: 'q' } });
  push({ type: 'agent.tool.request', turn_id: 'cmpl_t1', agent: childAgent, data: { call_id: 'tc_1', tool_name: 'my_tool', kind: 'client', args: {}, signature: null } });
  const entry = ui.state().clientTools.get('tc_1');
  await ui.invoke('resolveClientTool', entry, 'manual', false, ui.elements.chatStatus);
  assert.equal(entry.status, 'pending');
  assert.equal(entry.output, '');
  assert.ok(entry.note.includes('Tool call already resolved.'));
  assert.ok(entry.note.includes('The stream result is authoritative.'));
});

test('a 409 tool timeout answer marks the call timed out', async () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = makeFeeder(ui);
  ui.setFetch(async () => errorResponse(409, 'tool_timed_out', 'The tool call timed out.'));
  push({ type: 'turn.started', turn_id: 'cmpl_t1', data: { turn_id: 'cmpl_t1', input: 'q' } });
  push({ type: 'agent.tool.request', turn_id: 'cmpl_t1', agent: childAgent, data: { call_id: 'tc_1', tool_name: 'my_tool', kind: 'client', args: {}, signature: null } });
  const entry = ui.state().clientTools.get('tc_1');
  await ui.invoke('resolveClientTool', entry, 'manual', false, ui.elements.chatStatus);
  assert.equal(entry.status, 'timed_out');
  assert.equal(entry.note, 'The tool call timed out.');
  assert.equal(entry.output, '');
});

test('a 404 answer closes the call failed without a result', async () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = makeFeeder(ui);
  ui.setFetch(async () => errorResponse(404, 'not_found', 'Unknown tool call.'));
  push({ type: 'turn.started', turn_id: 'cmpl_t1', data: { turn_id: 'cmpl_t1', input: 'q' } });
  push({ type: 'agent.tool.request', turn_id: 'cmpl_t1', agent: childAgent, data: { call_id: 'tc_1', tool_name: 'my_tool', kind: 'client', args: {}, signature: null } });
  const entry = ui.state().clientTools.get('tc_1');
  await ui.invoke('resolveClientTool', entry, 'manual', false, ui.elements.chatStatus);
  assert.equal(entry.status, 'failed');
  assert.equal(entry.note, 'Unknown tool call.');
  assert.equal(entry.output, '');
});

test('a transport failure keeps the call pending and retryable', async () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = makeFeeder(ui);
  ui.setFetch(async () => {
    throw new Error('network down');
  });
  push({ type: 'turn.started', turn_id: 'cmpl_t1', data: { turn_id: 'cmpl_t1', input: 'q' } });
  push({ type: 'agent.tool.request', turn_id: 'cmpl_t1', agent: childAgent, data: { call_id: 'tc_1', tool_name: 'my_tool', kind: 'client', args: {}, signature: null } });
  const entry = ui.state().clientTools.get('tc_1');
  await ui.invoke('resolveClientTool', entry, 'manual', false, ui.elements.chatStatus);
  assert.equal(entry.status, 'pending');
  assert.equal(entry.error, 'network down');
  assert.equal(ui.elements.chatStatus.textContent, 'network down');
});

test('an unexpected 2xx ack body never overwrites or manufactures a tool result', async () => {
  for (const status of [200, 201, 202, 204]) {
    const ui = createUi();
    attachTestChat(ui);
    const push = makeFeeder(ui);
    ui.setFetch(async () => jsonResponse(status, { output: '{"server":"guessed"}', is_error: true }));
    push({ type: 'turn.started', turn_id: 'cmpl_t1', data: { turn_id: 'cmpl_t1', input: 'q' } });
    push({ type: 'agent.tool.request', turn_id: 'cmpl_t1', agent: childAgent, data: { call_id: 'tc_1', tool_name: 'my_tool', kind: 'client', args: {}, signature: null } });
    const entry = ui.state().clientTools.get('tc_1');
    await ui.invoke('resolveClientTool', entry, 'manual', false, ui.elements.chatStatus);
    assert.equal(entry.status, 'submitted', `${status} stays awaiting the stream echo`);
    assert.equal(entry.output, '');
    assert.equal(entry.hasResult, false);
    assert.equal(entry.isError, false);
    assert.equal(entry.submittedOutput, 'manual');
    assert.ok(entry.note.includes('The stream result is authoritative.'));
    const cards = flattenText(ui.elements.clientToolList);
    assert.ok(!cards.includes('{"server":"guessed"}'));
    assert.ok(!cards.includes('Error output'));
    assert.ok(!cards.includes('resolved'));
  }
  const ui = createUi();
  attachTestChat(ui);
  const push = makeFeeder(ui);
  const gate = deferred();
  ui.setFetch(async () => gate.promise);
  push({ type: 'turn.started', turn_id: 'cmpl_t1', data: { turn_id: 'cmpl_t1', input: 'q' } });
  push({ type: 'agent.tool.request', turn_id: 'cmpl_t1', agent: childAgent, data: { call_id: 'tc_1', tool_name: 'my_tool', kind: 'client', args: {}, signature: null } });
  const entry = ui.state().clientTools.get('tc_1');
  const pending = ui.invoke('resolveClientTool', entry, 'manual', false, ui.elements.chatStatus);
  push({ type: 'agent.tool.result', turn_id: 'cmpl_t1', agent: childAgent, data: { call_id: 'tc_1', output: 'AUTHORITATIVE', is_error: false } });
  gate.resolve(jsonResponse(200, { output: '{"server":"guessed"}', is_error: true }));
  await pending;
  assert.equal(entry.status, 'resolved');
  assert.equal(entry.output, 'AUTHORITATIVE');
  assert.equal(entry.isError, false);
  assert.ok(entry.note.includes('Manual output was not applied'));
});

test('manual resolve input guards reject missing chat and empty output', async () => {
  const ui = createUi();
  const statusEl = ui.elements.chatStatus;
  const entry = ui.evaluate('newClientToolEntry("tc_guard")');
  await ui.invoke('resolveClientTool', entry, 'value', false, statusEl);
  assert.equal(statusEl.textContent, 'Select a chat to resolve a tool.');
  attachTestChat(ui);
  await ui.invoke('resolveClientTool', entry, '   ', false, statusEl);
  assert.equal(statusEl.textContent, 'Enter an output string first.');
});

test('a manual acknowledgement from a deselected chat is ignored', async () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = makeFeeder(ui);
  const gate = deferred();
  ui.setFetch(async () => gate.promise);
  push({ type: 'turn.started', turn_id: 'cmpl_t1', data: { turn_id: 'cmpl_t1', input: 'q' } });
  push({ type: 'agent.tool.request', turn_id: 'cmpl_t1', agent: childAgent, data: { call_id: 'tc_1', tool_name: 'my_tool', kind: 'client', args: {}, signature: null } });
  const entry = ui.state().clientTools.get('tc_1');
  const pending = ui.invoke('resolveClientTool', entry, 'manual', false, ui.elements.chatStatus);
  ui.invoke('resetChatState');
  ui.state().selectedChat = { id: 'cht_new', name: 'New chat', team_id: 'team_1' };
  gate.resolve(jsonResponse(204, null));
  await pending;
  assert.equal(entry.status, 'pending');
  assert.equal(entry.output, '');
  assert.equal(ui.elements.chatStatus.textContent, 'Ignored: the call belongs to a chat that is no longer selected.');
  assert.equal(ui.state().clientTools.size, 0);
});
