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

const childAgent = (instanceId = 'ag_child_1') => agentRef({
  instance_id: instanceId,
  name: 'researcher',
  role: 'member',
  parent_id: 'ag_root_1'
});

function messageBubbles(ui) {
  return ui.elements.transcriptList.children
    .map(row => row.children[0])
    .filter(node => node && String(node.className).includes('message-bubble'));
}

test('child agent.done status drives card and transcript styling and words', () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = makeFeeder(ui);
  const cases = [
    ['completed', 'message-bubble done-bubble'],
    ['failed', 'message-bubble done-bubble failed'],
    ['cancelled', 'message-bubble done-bubble cancelled']
  ];
  for (const [status, expectedClass] of cases) {
    const agent = childAgent(`ag_child_${status}`);
    push({ type: 'agent.started', turn_id: 'cmpl_t1', agent, data: { model: 'openrouter/model' } });
    push({ type: 'agent.done', turn_id: 'cmpl_t1', agent, data: { status, summary: `summary ${status}`, usage: usage(), duration_ms: 1 } });
    const subagent = ui.state().subagents.get(`ag_child_${status}`);
    assert.equal(subagent.status, status);
  }
  const bubbles = messageBubbles(ui).filter(bubble => bubble.className.includes('done-bubble'));
  assert.equal(bubbles.length, 3);
  assert.deepEqual(bubbles.map(bubble => bubble.className), cases.map(([, expected]) => expected));
  const transcript = flattenText(ui.elements.transcriptList);
  assert.ok(transcript.includes('researcher done: failed'));
  assert.ok(transcript.includes('researcher done: cancelled'));
  assert.ok(transcript.includes('researcher done: completed'));
});

test('unknown agent.done status never gets success styling', () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = makeFeeder(ui);
  const agent = childAgent();
  push({ type: 'agent.started', turn_id: 'cmpl_t1', agent, data: {} });
  push({ type: 'agent.done', turn_id: 'cmpl_t1', agent, data: { status: 'weird', summary: 'x', usage: usage(), duration_ms: 1 } });
  const bubble = messageBubbles(ui).find(node => node.className.includes('done-bubble'));
  assert.equal(bubble.className, 'message-bubble done-bubble cancelled');
  assert.equal(ui.state().subagents.get('ag_child_1').status, 'weird');
  assert.ok(flattenText(ui.elements.transcriptList).includes('researcher done: weird'));
});

test('root agent.done renders as a status row, not a child card or duplicate answer', () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = makeFeeder(ui);
  const root = agentRef();
  push({ type: 'turn.started', turn_id: 'cmpl_t1', data: { turn_id: 'cmpl_t1', input: 'question' } });
  push({ type: 'agent.text.delta', turn_id: 'cmpl_t1', agent: root, data: { delta: 'the answer' } });
  push({ type: 'agent.text.done', turn_id: 'cmpl_t1', agent: root, data: { text: 'the answer' } });
  push({
    type: 'agent.done',
    turn_id: 'cmpl_t1',
    agent: root,
    data: { status: 'completed', summary: 'ROOT SUMMARY', usage: usage({ input_tokens: 3, output_tokens: 4, cost_usd: 0.25 }), duration_ms: 5 }
  });
  assert.equal(ui.state().subagents.size, 0);
  assert.equal(ui.state().orchestrator.status, 'completed');
  const transcript = flattenText(ui.elements.transcriptList);
  assert.equal(transcript.split('the answer').length - 1, 1);
  assert.ok(!transcript.includes('ROOT SUMMARY'));
  assert.ok(transcript.includes('Orchestrator done: completed'));
  assert.ok(transcript.includes('7 tokens'));
  assert.equal(messageBubbles(ui).filter(bubble => bubble.className.includes('done-bubble')).length, 0);
});

test('root agent.done failed is an error status row without a done bubble', () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = makeFeeder(ui);
  push({ type: 'turn.started', turn_id: 'cmpl_t1', data: { turn_id: 'cmpl_t1', input: 'q' } });
  push({ type: 'agent.done', turn_id: 'cmpl_t1', agent: agentRef(), data: { status: 'failed', summary: 's', usage: usage(), duration_ms: 1 } });
  const rows = ui.elements.transcriptList.children.filter(row => String(row.className).includes('error'));
  assert.equal(rows.length, 1);
  assert.ok(flattenText(rows[0]).includes('Orchestrator done: failed'));
  assert.equal(messageBubbles(ui).filter(bubble => bubble.className.includes('done-bubble')).length, 0);
});

test('agent and tool usage stays out of turn and chat counters', () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = makeFeeder(ui);
  const child = childAgent();
  push({ type: 'turn.started', turn_id: 'cmpl_t1', data: { turn_id: 'cmpl_t1', input: 'q' } });
  push({ type: 'agent.started', turn_id: 'cmpl_t1', agent: child, data: { model: 'm' } });
  push({ type: 'agent.done', turn_id: 'cmpl_t1', agent: child, data: { status: 'completed', summary: 'done', usage: usage({ input_tokens: 10, output_tokens: 5, cost_usd: 0.5 }), duration_ms: 1 } });
  push({ type: 'agent.tool.complete', turn_id: 'cmpl_t1', agent: child, data: { call_id: 'call-1', tool_name: 'read', result: 'ok', is_error: false, usage: usage({ input_tokens: 1, output_tokens: 2, cost_usd: 0.25 }) } });
  push({
    type: 'turn.completed',
    turn_id: 'cmpl_t1',
    data: {
      turn_id: 'cmpl_t1',
      usage: usage({ input_tokens: 100, output_tokens: 200, cost_usd: 3 }),
      cost: 3,
      chat_usage: usage({ input_tokens: 500, output_tokens: 600, cost_usd: 9 }),
      chat_cost: 9,
      finish_reason: 'completed'
    }
  });
  const state = ui.state();
  assert.equal(state.turnUsage.inputTokens, 100);
  assert.equal(state.turnUsage.outputTokens, 200);
  assert.equal(state.turnUsage.costUsd, 3);
  assert.equal(state.turnUsage.present, true);
  assert.equal(state.turnUsage.turnId, 'cmpl_t1');
  assert.equal(state.chatLifetime.inputTokens, 500);
  assert.equal(state.chatLifetime.outputTokens, 600);
  assert.equal(state.chatLifetime.costUsd, 9);
  const subagent = state.subagents.get('ag_child_1');
  assert.equal(subagent.inputTokens, 11);
  assert.equal(subagent.outputTokens, 7);
  assert.equal(subagent.costUsd, 0.75);
  assert.equal(ui.elements.inputTokenCount.textContent, '100');
  assert.equal(ui.elements.outputTokenCount.textContent, '200');
  assert.equal(ui.elements.totalTokenCount.textContent, '300');
  assert.equal(ui.elements.costCount.textContent, '$3.00');
  assert.ok(ui.elements.usageTurnNote.textContent.includes('cmpl_t1'));
  assert.ok(ui.elements.chatLifetime.textContent.startsWith('Chat totals (server):'));
  assert.ok(ui.elements.chatLifetime.textContent.includes('$9.00'));
});

test('turn totals show not reported until a terminal event arrives', () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = makeFeeder(ui);
  push({ type: 'turn.started', turn_id: 'cmpl_t1', data: { turn_id: 'cmpl_t1', input: 'q' } });
  assert.equal(ui.state().turnUsage.present, false);
  assert.ok(ui.elements.usageTurnNote.textContent.includes('turn terminal event'));
  assert.ok(ui.elements.chatLifetime.textContent.includes('not reported yet'));
});

test('duplicate event ids and duplicate terminal keys are ignored without double counting', () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = makeFeeder(ui);
  const terminal = push({
    type: 'turn.completed',
    turn_id: 'cmpl_t1',
    data: {
      turn_id: 'cmpl_t1',
      usage: usage({ input_tokens: 100, output_tokens: 200, cost_usd: 3 }),
      cost: 3,
      chat_usage: usage({ input_tokens: 500, output_tokens: 600, cost_usd: 9 }),
      chat_cost: 9,
      finish_reason: 'completed'
    }
  });
  ui.invoke('addEvent', terminal);
  push({
    id: 'evt_other_terminal',
    type: 'turn.completed',
    turn_id: 'cmpl_t1',
    data: {
      turn_id: 'cmpl_t1',
      usage: usage({ input_tokens: 100, output_tokens: 200, cost_usd: 3 }),
      cost: 3,
      chat_usage: usage({ input_tokens: 500, output_tokens: 600, cost_usd: 9 }),
      chat_cost: 9,
      finish_reason: 'completed'
    }
  });
  const state = ui.state();
  assert.equal(state.duplicateEvents, 2);
  assert.equal(state.turnUsage.inputTokens, 100);
  assert.equal(state.turnUsage.costUsd, 3);
  assert.equal(state.chatLifetime.inputTokens, 500);
  assert.equal(state.closedTurnIds.size, 1);
  const terminalRows = flattenText(ui.elements.transcriptList).split('Turn completed').length - 1;
  assert.equal(terminalRows, 1);
  assert.equal(state.events.length, 1);
  assert.ok(ui.elements.eventCount.textContent.includes('2 duplicates ignored'));
});

test('duplicate agent.done events do not double the per-agent usage snapshot', () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = makeFeeder(ui);
  const child = childAgent();
  push({ type: 'agent.started', turn_id: 'cmpl_t1', agent: child, data: {} });
  const done = push({ type: 'agent.done', turn_id: 'cmpl_t1', agent: child, data: { status: 'completed', summary: 's', usage: usage({ input_tokens: 10, output_tokens: 5, cost_usd: 0.5 }), duration_ms: 1 } });
  ui.invoke('addEvent', done);
  const subagent = ui.state().subagents.get('ag_child_1');
  assert.equal(subagent.inputTokens, 10);
  assert.equal(subagent.outputTokens, 5);
  assert.equal(ui.state().duplicateEvents, 1);
});

test('sequential turns get a fresh root identity and keep the old transcript', () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = makeFeeder(ui);
  const rootOne = agentRef({ instance_id: 'ag_root_1' });
  const rootTwo = agentRef({ instance_id: 'ag_root_2' });
  push({ type: 'turn.started', turn_id: 'cmpl_t1', data: { turn_id: 'cmpl_t1', input: 'first question' } });
  push({ type: 'agent.started', turn_id: 'cmpl_t1', agent: rootOne, data: { model: 'm' } });
  push({ type: 'agent.text.done', turn_id: 'cmpl_t1', agent: rootOne, data: { text: 'answer one' } });
  push({
    type: 'turn.completed',
    turn_id: 'cmpl_t1',
    data: {
      turn_id: 'cmpl_t1',
      usage: usage({ input_tokens: 10, output_tokens: 20, cost_usd: 1 }),
      cost: 1,
      chat_usage: usage({ input_tokens: 30, output_tokens: 40, cost_usd: 2 }),
      chat_cost: 2,
      finish_reason: 'completed'
    }
  });
  assert.equal(ui.state().orchestrator.instanceId, 'ag_root_1');
  push({ type: 'turn.started', turn_id: 'cmpl_t2', data: { turn_id: 'cmpl_t2', input: 'second question' } });
  assert.equal(ui.state().orchestrator.instanceId, null);
  assert.equal(ui.state().turnUsage.present, false);
  push({ type: 'agent.text.delta', turn_id: 'cmpl_t1', agent: rootOne, data: { delta: 'STALE' } });
  assert.equal(ui.state().orchestrator.instanceId, null);
  push({ type: 'agent.text.delta', turn_id: 'cmpl_t2', agent: rootTwo, data: { delta: 'answer two' } });
  assert.equal(ui.state().orchestrator.instanceId, 'ag_root_2');
  push({ type: 'agent.text.done', turn_id: 'cmpl_t2', agent: rootTwo, data: { text: 'answer two' } });
  push({
    type: 'turn.completed',
    turn_id: 'cmpl_t2',
    data: {
      turn_id: 'cmpl_t2',
      usage: usage({ input_tokens: 1, output_tokens: 2, cost_usd: 0.1 }),
      cost: 0.1,
      chat_usage: usage({ input_tokens: 31, output_tokens: 42, cost_usd: 2.1 }),
      chat_cost: 2.1,
      finish_reason: 'completed'
    }
  });
  const transcript = flattenText(ui.elements.transcriptList);
  assert.ok(transcript.includes('first question'));
  assert.ok(transcript.includes('answer one'));
  assert.ok(transcript.includes('second question'));
  assert.ok(transcript.includes('answer two'));
  assert.ok(!transcript.includes('STALE'));
  assert.equal(ui.state().turnUsage.inputTokens, 1);
  assert.equal(ui.state().chatLifetime.inputTokens, 31);
});

test('compaction attempt records state and optional metrics before any checkpoint', () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = makeFeeder(ui);
  push({ type: 'turn.started', turn_id: 'cmpl_t1', data: { turn_id: 'cmpl_t1', input: 'q' } });
  push({
    type: 'agent.context.compacting',
    turn_id: 'cmpl_t1',
    agent: agentRef(),
    data: { turn_id: 'cmpl_t1', reason: 'tokens', context_tokens: 1200, threshold_tokens: 800, window_tokens: 4000, threshold: 0.5 }
  });
  assert.equal(ui.state().openCompactions.size, 1);
  const row = flattenText(ui.elements.transcriptList);
  assert.ok(row.includes('Context compaction'));
  assert.ok(row.includes('attempt (unconfirmed)'));
  assert.ok(row.includes('reason tokens'));
  assert.ok(row.includes('trigger 0.5'));
  assert.ok(!row.includes('compacted'));
});

test('only agent.context.compacted confirms compaction success and shows the summary', () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = makeFeeder(ui);
  const summary = 'summary with <img src=x onerror=alert(1)> payload';
  push({ type: 'turn.started', turn_id: 'cmpl_t1', data: { turn_id: 'cmpl_t1', input: 'q' } });
  push({ type: 'agent.context.compacting', turn_id: 'cmpl_t1', agent: agentRef(), data: { turn_id: 'cmpl_t1', reason: 'tokens' } });
  push({ type: 'agent.context.compacted', turn_id: 'cmpl_t1', agent: agentRef(), data: { turn_id: 'cmpl_t1', new_context: summary, context_tokens: 300 } });
  assert.equal(ui.state().openCompactions.size, 0);
  const transcript = flattenText(ui.elements.transcriptList);
  assert.ok(transcript.includes('compacted'));
  assert.ok(transcript.includes(summary));
  assert.ok(transcript.includes('Compacted context summary'));
});

test('an uncompacted attempt is closed as not confirmed at the turn terminal', () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = makeFeeder(ui);
  push({ type: 'turn.started', turn_id: 'cmpl_t1', data: { turn_id: 'cmpl_t1', input: 'q' } });
  push({ type: 'agent.context.compacting', turn_id: 'cmpl_t1', agent: agentRef(), data: { turn_id: 'cmpl_t1', reason: 'tokens' } });
  push({ type: 'turn.cancelled', turn_id: 'cmpl_t1', data: { turn_id: 'cmpl_t1', reason: 'user_cancelled', usage: usage(), cost: 0.5, chat_usage: usage(), chat_cost: 0.5 } });
  assert.equal(ui.state().openCompactions.size, 0);
  const entry = ui.state().transcript.find(item => item.label === 'Context compaction');
  assert.equal(entry.tone, '');
  assert.ok(entry.detail.includes('not confirmed (cancelled)'));
  assert.ok(!entry.detail.includes('compacted'));
});

test('compaction without a prior attempt still renders as compacted', () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = makeFeeder(ui);
  push({ type: 'turn.started', turn_id: 'cmpl_t1', data: { turn_id: 'cmpl_t1', input: 'q' } });
  push({ type: 'agent.context.compacted', turn_id: 'cmpl_t1', agent: agentRef(), data: { turn_id: 'cmpl_t1', new_context: 'short summary' } });
  const entry = ui.state().transcript.find(item => item.label === 'Context compaction');
  assert.equal(entry.stateWord, 'compacted');
  assert.equal(entry.tone, 'success');
  assert.equal(entry.summaryText, 'short summary');
});

test('stranded cleanup is scoped per agent and no-ops on a missing identity', () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = makeFeeder(ui);
  push({ type: 'turn.started', turn_id: 'cmpl_t1', data: { turn_id: 'cmpl_t1', input: 'q' } });
  push({ type: 'agent.context.compacting', turn_id: 'cmpl_t1', agent: childAgent('ag_child_1'), data: { turn_id: 'cmpl_t1', reason: 'tokens' } });
  push({ type: 'agent.context.compacting', turn_id: 'cmpl_t1', agent: childAgent('ag_child_2'), data: { turn_id: 'cmpl_t1', reason: 'tokens' } });
  assert.equal(ui.state().openCompactions.size, 2);
  push({ type: 'agent.done', turn_id: 'cmpl_t1', agent: childAgent('ag_child_1'), data: { status: 'failed', summary: 's', usage: usage(), duration_ms: 1 } });
  assert.equal(ui.state().openCompactions.size, 1);
  const remaining = [...ui.state().openCompactions.values()][0];
  assert.equal(remaining.agentInstanceId, 'ag_child_2');
  assert.equal(remaining.stateWord, 'attempt (unconfirmed)');
  ui.invoke('closeStrandedForAgent', '', 'failed');
  assert.equal(ui.state().openCompactions.size, 1);
});

test('turn.steered is labelled as a recording only note', () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = makeFeeder(ui);
  push({ type: 'turn.started', turn_id: 'cmpl_t1', data: { turn_id: 'cmpl_t1', input: 'q' } });
  push({ type: 'turn.steered', turn_id: 'cmpl_t1', data: { turn_id: 'cmpl_t1', text: 'prefer the cheaper provider' } });
  const transcript = flattenText(ui.elements.transcriptList);
  assert.ok(transcript.includes('Steer note recorded (recording only)'));
  assert.ok(transcript.includes('prefer the cheaper provider'));
  assert.ok(!transcript.includes('Turn steered'));
  assert.ok(!transcript.includes('Guidance'));
});
