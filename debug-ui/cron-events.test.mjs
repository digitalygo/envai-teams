import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  createUi,
  makeEvent,
  makeFeeder,
  attachTestChat,
  agentRef,
  usage,
  flattenText
} from './test-harness.mjs';

const rootAgent = agentRef({ instance_id: 'ag_root_1' });

const childAgent = agentRef({
  instance_id: 'ag_child_1',
  name: 'researcher',
  role: 'member',
  parent_id: 'ag_root_1'
});

function v3Feeder(ui) {
  const push = makeFeeder(ui);
  return partial => push({ v: 3, ...partial });
}

function wakeData(overrides = {}, omit = []) {
  const data = {
    cron_id: 'cron_01J5ABCDEFGHJKMNPQRSTVWXY1',
    occurrence_id: 'occ_01J5ABCDEFGHJKMNPQRSTVWXY2',
    scheduled_at: '2026-10-14T09:30:00Z',
    delivered_at: '2026-10-14T09:30:01Z',
    prompt: 'Summarize the wiki updates.',
    target_mode: 'same_chat',
    dispatch_mode: 'turn_started',
    ...overrides
  };
  for (const key of omit) {
    delete data[key];
  }
  return data;
}

function messageRows(ui) {
  return ui.elements.transcriptList.children
    .filter(row => row.children[0] && String(row.children[0].className).includes('message-bubble'));
}

function rowsWithLabel(ui, label) {
  return messageRows(ui).filter(row => row.children[0].children[0].textContent === label);
}

function collectTagNames(node, acc = []) {
  if (node.tagName) {
    acc.push(node.tagName);
  }
  for (const child of node.children || []) {
    collectTagNames(child, acc);
  }
  return acc;
}

function rawEventRow(ui, type) {
  return ui.elements.eventList.children.find(row =>
    (row.children[0] ? row.children[0].children : []).some(node => node.className === 'event-type' && node.textContent === type)
  );
}

function rawEventDataRow(row) {
  return row.children.find(node => node.className === 'event-data');
}

test('a legacy turn start keeps the human bubble while a cron turn start renders none', () => {
  const legacy = createUi();
  attachTestChat(legacy);
  legacy.invoke('addEvent', makeEvent({ v: 2, seq: 1, id: 'evt_legacy', type: 'turn.started', turn_id: 'cmpl_t1', data: { turn_id: 'cmpl_t1', input: 'legacy question' } }));
  const legacyUserRows = rowsWithLabel(legacy, 'You');
  assert.equal(legacyUserRows.length, 1);
  assert.equal(legacyUserRows[0].children[0].className, 'message-bubble user-bubble');
  assert.equal(legacyUserRows[0].children[0].children[1].textContent, 'legacy question');

  const cron = createUi();
  attachTestChat(cron);
  const push = v3Feeder(cron);
  push({ type: 'turn.started', turn_id: 'cmpl_t1', data: { turn_id: 'cmpl_t1', input: 'first question' } });
  push({ type: 'agent.text.done', turn_id: 'cmpl_t1', agent: rootAgent, data: { text: 'first answer' } });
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
  assert.equal(cron.state().orchestrator.instanceId, 'ag_root_1');
  assert.equal(cron.state().turnUsage.present, true);
  push({ type: 'turn.started', turn_id: 'cmpl_t2', data: { turn_id: 'cmpl_t2', input: 'scheduled prompt', source: 'cron' } });
  const state = cron.state();
  assert.equal(state.turnId, 'cmpl_t2');
  assert.equal(state.turnMessage, 'Turn cmpl_t2 is active.');
  assert.equal(state.orchestrator.instanceId, null);
  assert.equal(state.turnUsage.present, false);
  assert.equal(state.chatLifetime.present, true);
  const cronUserRows = rowsWithLabel(cron, 'You');
  assert.equal(cronUserRows.length, 1);
  assert.equal(cronUserRows[0].children[0].children[1].textContent, 'first question');
  const transcript = flattenText(cron.elements.transcriptList);
  assert.ok(!transcript.includes('scheduled prompt'));
  assert.ok(transcript.includes('first answer'));
});

test('an explicit user source still renders the human bubble', () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = v3Feeder(ui);
  push({ type: 'turn.started', turn_id: 'cmpl_t1', data: { turn_id: 'cmpl_t1', input: 'typed question', source: 'user' } });
  const userRows = rowsWithLabel(ui, 'You');
  assert.equal(userRows.length, 1);
  assert.equal(userRows[0].children[0].className, 'message-bubble user-bubble');
  assert.equal(userRows[0].children[0].children[1].textContent, 'typed question');
  assert.ok(flattenText(ui.elements.transcriptList).includes('typed question'));
});

test('a wakeup that opens a new turn renders one automatic row and its raw event meta', () => {
  for (const targetMode of ['same_chat', 'new_chat']) {
    const ui = createUi();
    attachTestChat(ui);
    const push = v3Feeder(ui);
    const prompt = wakeData().prompt;
    push({ type: 'turn.started', turn_id: 'cmpl_t1', data: { turn_id: 'cmpl_t1', input: prompt, source: 'cron' } });
    push({ type: 'chat.cron.wakeup', turn_id: 'cmpl_t1', data: wakeData({ target_mode: targetMode }) });
    const rows = messageRows(ui);
    assert.equal(rows.length, 1, `${targetMode} renders exactly one automatic row`);
    const bubble = rows[0].children[0];
    assert.equal(bubble.className, 'message-bubble assistant-bubble');
    const label = bubble.children[0];
    assert.equal(label.textContent, 'Cron wakeup');
    assert.ok(flattenText(label).includes(`${targetMode} | turn_started`));
    assert.equal(bubble.children[1].textContent, prompt);
    assert.equal(rowsWithLabel(ui, 'You').length, 0);
    assert.equal(ui.state().turnId, 'cmpl_t1');
    assert.ok(ui.elements.turnState.textContent.includes('Turn cmpl_t1 is active.'));
    const raw = rawEventRow(ui, 'chat.cron.wakeup');
    assert.ok(raw);
    const meta = raw.children[0];
    assert.ok((meta.children || []).some(node => node.className === 'event-type' && node.textContent === 'chat.cron.wakeup'));
    assert.ok(flattenText(meta).includes('turn cmpl_t1'));
    const data = rawEventDataRow(raw);
    const parsed = JSON.parse(data.textContent);
    assert.equal(parsed.occurrence_id, wakeData().occurrence_id);
    assert.equal(parsed.prompt, prompt);
    assert.equal(parsed.target_mode, targetMode);
    assert.equal(data.children.length, 0);
  }
});

test('an injected wakeup keeps the active turn text usage and turn untouched', () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = v3Feeder(ui);
  push({ type: 'turn.started', turn_id: 'cmpl_t1', data: { turn_id: 'cmpl_t1', input: 'first question' } });
  push({ type: 'agent.text.done', turn_id: 'cmpl_t1', agent: rootAgent, data: { text: 'first answer' } });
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
  push({ type: 'turn.started', turn_id: 'cmpl_t2', data: { turn_id: 'cmpl_t2', input: 'busy question' } });
  push({ type: 'agent.started', turn_id: 'cmpl_t2', agent: rootAgent, data: { model: 'openrouter/model' } });
  push({ type: 'agent.text.delta', turn_id: 'cmpl_t2', agent: rootAgent, data: { delta: 'partial answer' } });
  push({ type: 'agent.started', turn_id: 'cmpl_t2', agent: childAgent, data: { model: 'openrouter/model' } });
  push({ type: 'agent.done', turn_id: 'cmpl_t2', agent: childAgent, data: { status: 'completed', summary: 'child done', usage: usage({ input_tokens: 7, output_tokens: 3, cost_usd: 0.25 }), duration_ms: 5 } });
  const entryBefore = ui.state().orchestrator.entry;
  push({ type: 'chat.cron.wakeup', turn_id: 'cmpl_t2', data: wakeData({ occurrence_id: 'occ_inject_1', dispatch_mode: 'turn_injected' }) });
  push({ type: 'chat.cron.wakeup', turn_id: 'cmpl_t2', data: wakeData({ occurrence_id: 'occ_inject_2', dispatch_mode: 'turn_injected' }) });
  const state = ui.state();
  assert.equal(state.turnId, 'cmpl_t2');
  assert.equal(state.turnMessage, 'Turn cmpl_t2 is active.');
  assert.equal(state.orchestrator.text, 'partial answer');
  assert.ok(state.orchestrator.entry === entryBefore);
  assert.equal(entryBefore.text, 'partial answer');
  assert.equal(state.turnUsage.present, false);
  assert.equal(state.turnUsage.inputTokens, 0);
  assert.equal(state.turnUsage.turnId, '');
  assert.equal(state.chatLifetime.present, true);
  assert.equal(state.chatLifetime.inputTokens, 30);
  assert.equal(state.chatLifetime.outputTokens, 40);
  assert.equal(state.chatLifetime.costUsd, 2);
  const subagent = state.subagents.get('ag_child_1');
  assert.equal(subagent.inputTokens, 7);
  assert.equal(subagent.outputTokens, 3);
  assert.equal(subagent.costUsd, 0.25);
  const rows = rowsWithLabel(ui, 'Cron wakeup');
  assert.equal(rows.length, 2);
  for (const row of rows) {
    assert.ok(flattenText(row.children[0].children[0]).includes('same_chat | turn_injected'));
    assert.equal(row.children[0].children[1].textContent, wakeData().prompt);
  }
  assert.equal(rowsWithLabel(ui, 'You').length, 2);
  const transcript = flattenText(ui.elements.transcriptList);
  assert.ok(transcript.includes('partial answer'));
  assert.ok(transcript.includes('busy question'));
  assert.equal(ui.elements.turnId.textContent, 'cmpl_t2');
  assert.equal(ui.elements.sendMessage.disabled, true);
});

test('independent wakeups with the same prompt stay distinct rows', () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = v3Feeder(ui);
  const prompt = wakeData().prompt;
  push({ type: 'chat.cron.wakeup', turn_id: 'cmpl_t1', data: wakeData({ occurrence_id: 'occ_first' }) });
  push({ type: 'chat.cron.wakeup', turn_id: 'cmpl_t1', data: wakeData({ occurrence_id: 'occ_second' }) });
  push({ type: 'chat.cron.wakeup', turn_id: 'cmpl_t1', data: wakeData({ cron_id: 'cron_other', occurrence_id: 'occ_third' }) });
  const rows = rowsWithLabel(ui, 'Cron wakeup');
  assert.equal(rows.length, 3);
  for (const row of rows) {
    assert.equal(row.children[0].children[1].textContent, prompt);
  }
  assert.equal(ui.state().duplicateEvents, 0);
  assert.equal(ui.state().events.length, 3);
  assert.equal(ui.state().seenCronOccurrences.size, 3);
});

test('a duplicate occurrence with a new event id adds no row and leaves the cursor unchanged', () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = v3Feeder(ui);
  push({ type: 'turn.started', turn_id: 'cmpl_t1', data: { turn_id: 'cmpl_t1', input: 'question' } });
  push({ type: 'chat.cron.wakeup', turn_id: 'cmpl_t1', data: wakeData() });
  assert.equal(ui.state().lastSeq, 2);
  push({ id: 'evt_same_occurrence', type: 'chat.cron.wakeup', turn_id: 'cmpl_t1', data: wakeData() });
  const state = ui.state();
  assert.equal(state.duplicateEvents, 1);
  assert.equal(rowsWithLabel(ui, 'Cron wakeup').length, 1);
  assert.equal(state.events.length, 2);
  assert.equal(state.lastSeq, 2);
  assert.equal(state.seenCronOccurrences.size, 1);
  assert.equal(state.turnId, 'cmpl_t1');
  assert.equal(state.turnMessage, 'Turn cmpl_t1 is active.');
  assert.equal(state.transcript.length, 2);
  assert.ok(ui.elements.eventCount.textContent.includes('1 duplicates ignored'));
  push({ id: 'evt_other_occurrence', type: 'chat.cron.wakeup', turn_id: 'cmpl_t1', data: wakeData({ occurrence_id: 'occ_other' }) });
  assert.equal(rowsWithLabel(ui, 'Cron wakeup').length, 2);
  assert.equal(ui.state().lastSeq, 4);
  assert.equal(ui.state().events.length, 3);
});

test('a stale foreign chat wakeup is ignored before any state cursor or turn mutation', () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = v3Feeder(ui);
  push({ type: 'turn.started', turn_id: 'cmpl_t1', data: { turn_id: 'cmpl_t1', input: 'human question' } });
  push({ type: 'agent.text.delta', turn_id: 'cmpl_t1', agent: rootAgent, data: { delta: 'working' } });
  const eventsBefore = ui.state().events.length;
  const lastSeqBefore = ui.state().lastSeq;
  const transcriptBefore = flattenText(ui.elements.transcriptList);
  push({ type: 'chat.cron.wakeup', chat_id: 'cht_other', turn_id: 'cmpl_evil', data: wakeData() });
  push({ type: 'chat.cron.wakeup', chat_id: '', turn_id: 'cmpl_evil', data: wakeData({ occurrence_id: 'occ_no_chat' }) });
  push({ type: 'turn.started', chat_id: 'cht_other', turn_id: 'cmpl_evil', data: { turn_id: 'cmpl_evil', input: 'foreign cron prompt', source: 'cron' } });
  const state = ui.state();
  assert.equal(state.events.length, eventsBefore);
  assert.equal(state.lastSeq, lastSeqBefore);
  assert.equal(state.duplicateEvents, 0);
  assert.equal(state.turnId, 'cmpl_t1');
  assert.equal(state.turnMessage, 'Turn cmpl_t1 is active.');
  assert.equal(state.seenCronOccurrences.size, 0);
  assert.equal(state.transcript.length, 2);
  assert.equal(rowsWithLabel(ui, 'Cron wakeup').length, 0);
  const transcript = flattenText(ui.elements.transcriptList);
  assert.equal(transcript, transcriptBefore);
  assert.ok(!transcript.includes('foreign cron prompt'));
  push({ type: 'chat.cron.wakeup', turn_id: 'cmpl_t1', data: wakeData() });
  assert.equal(rowsWithLabel(ui, 'Cron wakeup').length, 1);
  assert.equal(state.seenCronOccurrences.size, 1);
});

test('hiding cron messages keeps state and cursor while only the automatic rows disappear', () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = v3Feeder(ui);
  push({ type: 'turn.started', turn_id: 'cmpl_t1', data: { turn_id: 'cmpl_t1', input: 'human question' } });
  push({ type: 'agent.text.done', turn_id: 'cmpl_t1', agent: rootAgent, data: { text: 'normal answer' } });
  push({ type: 'turn.steered', turn_id: 'cmpl_t1', data: { turn_id: 'cmpl_t1', text: 'steer note' } });
  push({ type: 'chat.cron.wakeup', turn_id: 'cmpl_t1', data: wakeData({ occurrence_id: 'occ_one' }) });
  push({ type: 'chat.cron.wakeup', turn_id: 'cmpl_t1', data: wakeData({ occurrence_id: 'occ_two', dispatch_mode: 'turn_injected' }) });
  assert.equal(rowsWithLabel(ui, 'Cron wakeup').length, 2);
  assert.equal(rowsWithLabel(ui, 'You').length, 1);
  const transcriptBefore = flattenText(ui.elements.transcriptList);
  assert.ok(transcriptBefore.includes('normal answer'));
  assert.ok(transcriptBefore.includes('Steer note recorded (recording only)'));
  ui.elements.showCronMessages.checked = false;
  ui.elements.showCronMessages.dispatch('change');
  assert.equal(ui.state().showCronMessages, false);
  assert.equal(rowsWithLabel(ui, 'Cron wakeup').length, 0);
  const hiddenTranscript = flattenText(ui.elements.transcriptList);
  assert.ok(!hiddenTranscript.includes('Cron wakeup'));
  assert.ok(hiddenTranscript.includes('normal answer'));
  assert.ok(hiddenTranscript.includes('Steer note recorded (recording only)'));
  assert.equal(rowsWithLabel(ui, 'You').length, 1);
  assert.equal(ui.state().transcript.length, 5);
  assert.equal(ui.state().events.length, 5);
  assert.ok(!flattenText(ui.elements.eventList).includes('chat.cron.wakeup'));
  assert.ok(flattenText(ui.elements.eventList).includes('turn.steered'));
  push({ type: 'chat.cron.wakeup', turn_id: 'cmpl_t1', data: wakeData({ occurrence_id: 'occ_three' }) });
  assert.equal(rowsWithLabel(ui, 'Cron wakeup').length, 0);
  assert.equal(ui.state().events.length, 6);
  assert.equal(ui.state().lastSeq, 6);
  assert.equal(ui.state().duplicateEvents, 0);
  assert.equal(ui.state().transcript.length, 6);
  ui.elements.showCronMessages.checked = true;
  ui.elements.showCronMessages.dispatch('change');
  assert.equal(ui.state().showCronMessages, true);
  assert.equal(rowsWithLabel(ui, 'Cron wakeup').length, 3);
  assert.equal(rowsWithLabel(ui, 'You').length, 1);
  assert.ok(flattenText(ui.elements.transcriptList).includes('normal answer'));
  assert.equal(flattenText(ui.elements.eventList).split('chat.cron.wakeup').length - 1, 3);
  ui.elements.showCronMessages.checked = false;
  ui.elements.showCronMessages.dispatch('change');
  ui.elements.showCronMessages.checked = true;
  ui.elements.showCronMessages.dispatch('change');
  assert.equal(rowsWithLabel(ui, 'Cron wakeup').length, 3);
  assert.equal(ui.state().transcript.length, 6);
  assert.equal(ui.state().events.length, 6);
});

test('a hostile wakeup prompt renders as plain text in the automatic row', () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = v3Feeder(ui);
  const hostile = '<img src=x onerror=alert(1)><script>alert(2)</script>';
  push({ type: 'chat.cron.wakeup', turn_id: 'cmpl_t1', data: wakeData({ prompt: hostile }) });
  const rows = rowsWithLabel(ui, 'Cron wakeup');
  assert.equal(rows.length, 1);
  const text = rows[0].children[0].children[1];
  assert.equal(text.textContent, hostile);
  assert.equal(text.children.length, 0);
  for (const root of [ui.elements.transcriptList, ui.elements.eventList]) {
    const tags = collectTagNames(root);
    assert.ok(!tags.includes('script'));
    assert.ok(!tags.includes('img'));
    assert.ok(!tags.includes('svg'));
    assert.ok(flattenText(root).includes(hostile));
  }
  const data = rawEventDataRow(rawEventRow(ui, 'chat.cron.wakeup'));
  assert.equal(data.children.length, 0);
  assert.equal(JSON.parse(data.textContent).prompt, hostile);
});

test('invalid wakeup payloads stay out of the transcript and render only as safe raw JSON', () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = v3Feeder(ui);
  const invalidCases = [
    'not an object',
    [],
    wakeData({}, ['occurrence_id']),
    wakeData({ occurrence_id: 42 }),
    wakeData({ occurrence_id: '   ' }),
    wakeData({}, ['prompt']),
    wakeData({ prompt: { text: 'object prompt' } }),
    wakeData({ prompt: 42 }),
    wakeData({ prompt: '   ' }),
    wakeData({}, ['cron_id']),
    wakeData({ cron_id: 7 }),
    wakeData({}, ['scheduled_at']),
    wakeData({}, ['delivered_at']),
    wakeData({ target_mode: 'somewhere_else' }),
    wakeData({ target_mode: { mode: 'same_chat' } }),
    wakeData({ dispatch_mode: 'later' }),
    wakeData({ dispatch_mode: ['turn_started'] })
  ];
  for (const data of invalidCases) {
    push({ type: 'chat.cron.wakeup', turn_id: 'cmpl_t1', data });
  }
  assert.equal(rowsWithLabel(ui, 'Cron wakeup').length, 0);
  const rendered = flattenText(ui.elements.transcriptList) + flattenText(ui.elements.eventList);
  assert.ok(!rendered.includes('[object Object]'));
  const tags = collectTagNames(ui.elements.transcriptList).concat(collectTagNames(ui.elements.eventList));
  assert.ok(!tags.includes('script'));
  assert.ok(!tags.includes('img'));
  assert.equal(ui.state().duplicateEvents, 0);
  assert.equal(ui.state().seenCronOccurrences.size, 0);
  assert.equal(ui.state().turnId, null);
  assert.equal(ui.state().events.length, invalidCases.length);
  const objectPromptRow = ui.elements.eventList.children.find(row =>
    rawEventDataRow(row) && rawEventDataRow(row).textContent.includes('"text": "object prompt"')
  );
  assert.ok(objectPromptRow);
  assert.equal(JSON.parse(rawEventDataRow(objectPromptRow).textContent).prompt.text, 'object prompt');
  push({ type: 'chat.cron.wakeup', turn_id: 'cmpl_t1', data: wakeData({ prompt: { text: 'object prompt' } }) });
  push({ type: 'chat.cron.wakeup', turn_id: 'cmpl_t1', data: wakeData() });
  assert.equal(rowsWithLabel(ui, 'Cron wakeup').length, 1);
  assert.equal(ui.state().seenCronOccurrences.size, 1);
});

test('the show cron messages control is a native labelled checkbox defaulting to on', () => {
  const ui = createUi();
  assert.match(ui.html, /<label class="checkbox-label"><input id="show-cron-messages" type="checkbox" checked> Show cron messages<\/label>/);
  assert.equal(ui.state().showCronMessages, true);
  assert.ok(ui.elements.showCronMessages.listeners.has('change'));
  attachTestChat(ui);
  const push = v3Feeder(ui);
  push({ type: 'chat.cron.wakeup', turn_id: 'cmpl_t1', data: wakeData() });
  assert.equal(rowsWithLabel(ui, 'Cron wakeup').length, 1);
  ui.elements.showCronMessages.checked = true;
  ui.elements.showCronMessages.dispatch('change');
  assert.equal(ui.state().showCronMessages, true);
  assert.equal(rowsWithLabel(ui, 'Cron wakeup').length, 1);
  ui.elements.showCronMessages.checked = false;
  ui.elements.showCronMessages.dispatch('change');
  assert.equal(ui.state().showCronMessages, false);
  assert.equal(rowsWithLabel(ui, 'Cron wakeup').length, 0);
});

test('a cron turn with native attachment context and unknown provider costs never renders zero dollars', () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = v3Feeder(ui);
  const manifest = {
    attachment_id: 'catt_native01',
    original_name: 'brief.pdf',
    revision: 1,
    sha256: 'a'.repeat(64),
    bytes: 2048,
    conversion: { status: 'completed' }
  };
  push({ type: 'turn.started', turn_id: 'cmpl_t1', data: { turn_id: 'cmpl_t1', input: 'scheduled prompt', source: 'cron', attachments: [manifest] } });
  push({ type: 'chat.cron.wakeup', turn_id: 'cmpl_t1', data: wakeData() });
  push({ type: 'agent.started', turn_id: 'cmpl_t1', agent: childAgent, data: { model: 'openrouter/model' } });
  push({ type: 'agent.done', turn_id: 'cmpl_t1', agent: childAgent, data: { status: 'completed', summary: 'child done', usage: usage({ cost_usd: null }), duration_ms: 5 } });
  push({
    type: 'turn.completed',
    turn_id: 'cmpl_t1',
    data: {
      turn_id: 'cmpl_t1',
      usage: usage({ cost_usd: null }),
      cost: null,
      chat_usage: usage({ cost_usd: null }),
      chat_cost: null,
      finish_reason: 'completed'
    }
  });
  const state = ui.state();
  assert.equal(state.turnUsage.present, true);
  assert.equal(state.turnUsage.costUsd, null);
  assert.equal(state.chatLifetime.present, true);
  assert.equal(state.chatLifetime.costUsd, null);
  assert.equal(state.subagents.get('ag_child_1').costUsd, null);
  assert.equal(ui.elements.costCount.textContent, 'Unknown');
  assert.match(ui.elements.chatLifetime.textContent, /Unknown/);
  assert.match(flattenText(ui.elements.subagentList), /Unknown/);
  const transcript = flattenText(ui.elements.transcriptList);
  assert.ok(transcript.includes('Unknown'));
  assert.ok(!transcript.includes('$0.00'));
  assert.equal(rowsWithLabel(ui, 'You').length, 0);
  assert.equal(rowsWithLabel(ui, 'Cron wakeup').length, 1);
  assert.ok(!transcript.includes('brief.pdf'));
  assert.ok(!transcript.includes('[object Object]'));
  ui.elements.showCronMessages.checked = false;
  ui.elements.showCronMessages.dispatch('change');
  assert.equal(rowsWithLabel(ui, 'Cron wakeup').length, 0);
  assert.ok(flattenText(ui.elements.transcriptList).includes('child done'));
  assert.equal(ui.elements.costCount.textContent, 'Unknown');
  ui.elements.showCronMessages.checked = true;
  ui.elements.showCronMessages.dispatch('change');
  assert.equal(rowsWithLabel(ui, 'Cron wakeup').length, 1);
  push({ id: 'evt_repeat_occurrence', type: 'chat.cron.wakeup', turn_id: 'cmpl_t1', data: wakeData() });
  assert.equal(state.duplicateEvents, 1);
  assert.equal(rowsWithLabel(ui, 'Cron wakeup').length, 1);
  assert.equal(state.seenCronOccurrences.size, 1);
  assert.equal(state.events.length, 5);
  assert.equal(state.lastSeq, 5);
  assert.equal(state.turnId, null);
});
