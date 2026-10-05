import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  createUi,
  makeEvent,
  makeFeeder,
  attachTestChat,
  usage,
  jsonResponse,
  errorResponse,
  deferred,
  sseResponse,
  flattenText
} from './test-harness.mjs';

const completedData = turnId => ({
  turn_id: turnId,
  usage: usage(),
  cost: 0.5,
  chat_usage: usage({ input_tokens: 30, output_tokens: 40, cost_usd: 2 }),
  chat_cost: 2,
  finish_reason: 'completed'
});

function messagesFetch(gateValue, other = jsonResponse(200, {})) {
  return async url => (String(url).includes('/messages') ? gateValue : other);
}

test('turn controls follow the event state without any local ack', () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = makeFeeder(ui);
  ui.invoke('renderTurnControls');
  assert.equal(ui.elements.chatControls.hidden, false);
  assert.equal(ui.elements.cancelTurn.disabled, true);
  assert.equal(ui.elements.steerTurn.disabled, true);
  assert.equal(ui.elements.sendMessage.disabled, false);
  push({ type: 'turn.started', turn_id: 'cmpl_t1', data: { turn_id: 'cmpl_t1', input: 'q' } });
  assert.equal(ui.elements.cancelTurn.disabled, false);
  assert.equal(ui.elements.steerTurn.disabled, false);
  assert.equal(ui.elements.sendMessage.disabled, true);
  assert.ok(ui.elements.turnState.textContent.includes('Turn cmpl_t1 is active.'));
  push({ type: 'turn.completed', turn_id: 'cmpl_t1', data: completedData('cmpl_t1') });
  assert.equal(ui.elements.cancelTurn.disabled, true);
  assert.equal(ui.elements.steerTurn.disabled, true);
  assert.equal(ui.elements.sendMessage.disabled, false);
  assert.ok(ui.elements.turnState.textContent.includes('Turn completed.'));
});

test('send message ack starts the turn and clears only the sent draft', async () => {
  const ui = createUi();
  attachTestChat(ui);
  ui.setFetch(messagesFetch(jsonResponse(202, { status: 'accepted', turn_id: 'cmpl_t1' }), sseResponse([])));
  ui.elements.message.value = 'hello team';
  await ui.invoke('sendMessage');
  assert.equal(ui.state().turnId, 'cmpl_t1');
  assert.equal(ui.elements.message.value, '');
  assert.ok(ui.elements.turnState.textContent.includes('Turn cmpl_t1 is active.'));
  assert.equal(ui.elements.sendMessage.disabled, true);
});

test('a delayed message ack cannot reactivate an already terminated turn', async () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = makeFeeder(ui);
  const gate = deferred();
  ui.setFetch(messagesFetch(gate.promise, sseResponse([])));
  ui.elements.message.value = 'hello team';
  const pending = ui.invoke('sendMessage');
  push({ type: 'turn.started', turn_id: 'cmpl_t1', data: { turn_id: 'cmpl_t1', input: 'hello team' } });
  push({ type: 'turn.completed', turn_id: 'cmpl_t1', data: completedData('cmpl_t1') });
  gate.resolve(jsonResponse(202, { status: 'accepted', turn_id: 'cmpl_t1' }));
  await pending;
  assert.equal(ui.state().turnId, null);
  assert.ok(ui.elements.turnState.textContent.includes('already ended'));
  assert.ok(ui.elements.turnState.textContent.includes('stream terminal event is authoritative'));
  assert.equal(ui.elements.sendMessage.disabled, false);
  assert.equal(ui.elements.cancelTurn.disabled, true);
});

test('a delayed message ack cannot contaminate a newly selected chat', async () => {
  const ui = createUi();
  attachTestChat(ui);
  const gate = deferred();
  ui.setFetch(messagesFetch(gate.promise, sseResponse([])));
  ui.elements.message.value = 'draft for the old chat';
  const pending = ui.invoke('sendMessage');
  ui.state().selectedChat = { id: 'cht_new', name: 'New chat', team_id: 'team_1' };
  gate.resolve(jsonResponse(202, { status: 'accepted', turn_id: 'cmpl_t1' }));
  await pending;
  assert.equal(ui.state().turnId, null);
  assert.ok(ui.elements.turnState.textContent.includes('another chat is now selected'));
  assert.equal(ui.elements.message.value, 'draft for the old chat');
});

test('a delayed message ack cannot overwrite a newer active turn', async () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = makeFeeder(ui);
  const gate = deferred();
  ui.setFetch(messagesFetch(gate.promise, sseResponse([])));
  ui.elements.message.value = 'hello team';
  const pending = ui.invoke('sendMessage');
  push({ type: 'turn.started', turn_id: 'cmpl_new', data: { turn_id: 'cmpl_new', input: 'other' } });
  gate.resolve(jsonResponse(202, { status: 'accepted', turn_id: 'cmpl_late' }));
  await pending;
  assert.equal(ui.state().turnId, 'cmpl_new');
  assert.ok(ui.elements.turnState.textContent.includes('Another turn is active'));
});

test('a message ack without a turn id is an error', async () => {
  const ui = createUi();
  attachTestChat(ui);
  ui.setFetch(messagesFetch(jsonResponse(202, { status: 'accepted' }), sseResponse([])));
  ui.elements.message.value = 'hello team';
  await ui.invoke('sendMessage');
  assert.equal(ui.state().turnId, null);
  assert.ok(ui.elements.turnState.textContent.includes('did not return a turn id'));
});

test('send message guards cover missing chat, active turn and empty draft', async () => {
  const ui = createUi();
  await ui.invoke('sendMessage');
  assert.equal(ui.state().turnMessage, 'Select a chat to send a message.');
  attachTestChat(ui);
  ui.elements.message.value = '   ';
  await ui.invoke('sendMessage');
  assert.equal(ui.elements.turnState.textContent, 'Enter a message first.');
  ui.elements.message.value = 'hello';
  ui.state().turnId = 'cmpl_active';
  await ui.invoke('sendMessage');
  assert.equal(ui.elements.turnState.textContent, 'A turn is already active for this chat.');
  assert.equal(ui.state().turnId, 'cmpl_active');
});

test('cancel ack says accepted while the turn is still open', async () => {
  const ui = createUi();
  attachTestChat(ui);
  ui.state().turnId = 'cmpl_t1';
  ui.setFetch(async () => jsonResponse(202, { turn_id: 'cmpl_t1' }));
  await ui.invoke('cancelTurn');
  assert.ok(ui.elements.turnState.textContent.includes('Cancellation accepted'));
  assert.ok(ui.elements.turnState.textContent.includes('Waiting for the turn terminal event'));
});

test('a late cancel ack or a 409 defers to the stream terminal', async () => {
  const lateUi = createUi();
  attachTestChat(lateUi);
  const latePush = makeFeeder(lateUi);
  const gate = deferred();
  lateUi.setFetch(async () => gate.promise);
  lateUi.state().turnId = 'cmpl_t1';
  const pending = lateUi.invoke('cancelTurn');
  latePush({ type: 'turn.cancelled', turn_id: 'cmpl_t1', data: { turn_id: 'cmpl_t1', reason: 'user_cancelled', usage: usage(), cost: 0.5, chat_usage: usage(), chat_cost: 0.5 } });
  gate.resolve(jsonResponse(202, { turn_id: 'cmpl_t1' }));
  await pending;
  assert.ok(lateUi.elements.turnState.textContent.includes('Turn cmpl_t1 already ended'));

  const conflictUi = createUi();
  attachTestChat(conflictUi);
  conflictUi.setFetch(async () => errorResponse(409, 'no_turn_in_progress', 'No turn is in progress for this chat.'));
  conflictUi.state().turnId = 'cmpl_t2';
  await conflictUi.invoke('cancelTurn');
  assert.ok(conflictUi.elements.turnState.textContent.includes('Turn cmpl_t2 already ended'));
});

test('cancel failures other than 409 surface the error', async () => {
  const ui = createUi();
  attachTestChat(ui);
  ui.setFetch(async () => errorResponse(500, 'internal', 'cancel exploded'));
  ui.state().turnId = 'cmpl_t1';
  await ui.invoke('cancelTurn');
  assert.equal(ui.elements.turnState.textContent, 'cancel exploded');
});

test('steer is labelled and reported as recording only', async () => {
  const ui = createUi();
  attachTestChat(ui);
  assert.ok(ui.html.includes('<button id="steer-turn" class="secondary" type="button">Record steer note</button>'));
  assert.ok(ui.html.includes('They are not delivered as guidance and never redirect execution.'));
  ui.setFetch(async () => jsonResponse(202, { turn_id: 'cmpl_t1' }));
  ui.state().turnId = 'cmpl_t1';
  ui.elements.message.value = '';
  await ui.invoke('steerTurn');
  assert.equal(ui.elements.turnState.textContent, 'Enter a steer note first.');
  ui.elements.message.value = 'prefer the cheaper provider';
  await ui.invoke('steerTurn');
  assert.ok(ui.elements.turnState.textContent.includes('Steer note recorded'));
  assert.ok(ui.elements.turnState.textContent.includes('Recording only'));
  assert.ok(!ui.elements.turnState.textContent.includes('Guidance accepted'));
  assert.ok(!ui.elements.turnState.textContent.includes('redirect execution.'));
  assert.equal(ui.state().turnId, 'cmpl_t1');
});

test('a late steer ack defers to the stream terminal', async () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = makeFeeder(ui);
  const gate = deferred();
  ui.setFetch(async () => gate.promise);
  ui.state().turnId = 'cmpl_t1';
  ui.elements.message.value = 'note';
  const pending = ui.invoke('steerTurn');
  push({ type: 'turn.cancelled', turn_id: 'cmpl_t1', data: { turn_id: 'cmpl_t1', reason: 'user_cancelled', usage: usage(), cost: 0.5, chat_usage: usage(), chat_cost: 0.5 } });
  gate.resolve(jsonResponse(202, { turn_id: 'cmpl_t1' }));
  await pending;
  assert.ok(ui.elements.turnState.textContent.includes('Turn cmpl_t1 already ended'));
});

test('steer without an active turn reports there is nothing to record', async () => {
  const ui = createUi();
  attachTestChat(ui);
  await ui.invoke('steerTurn');
  assert.equal(ui.state().turnMessage, 'No active turn to record a steer note for.');
});

test('the terminal turn event overrides earlier ack messages', async () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = makeFeeder(ui);
  ui.setFetch(async () => jsonResponse(202, { turn_id: 'cmpl_t1' }));
  ui.state().turnId = 'cmpl_t1';
  await ui.invoke('cancelTurn');
  assert.ok(ui.elements.turnState.textContent.includes('Cancellation accepted'));
  push({ type: 'turn.cancelled', turn_id: 'cmpl_t1', data: { turn_id: 'cmpl_t1', reason: 'user_cancelled', usage: usage(), cost: 0.5, chat_usage: usage(), chat_cost: 0.5 } });
  assert.equal(ui.elements.turnState.textContent, 'Turn cancelled.');
});

test('the SSE stream applies events and reports invalid JSON frames', async () => {
  const ui = createUi();
  attachTestChat(ui);
  const frames = [
    makeEvent({ seq: 1, type: 'turn.started', turn_id: 'cmpl_t1', data: { turn_id: 'cmpl_t1', input: 'q' } }),
    makeEvent({ seq: 2, type: 'turn.completed', turn_id: 'cmpl_t1', data: completedData('cmpl_t1') })
  ];
  ui.setFetch(async () => sseResponse(frames.map(frame => `data: ${JSON.stringify(frame)}\n\n`)));
  await ui.invoke('streamEvents');
  assert.equal(ui.state().events.length, 2);
  assert.equal(ui.state().turnId, null);
  assert.ok(ui.elements.streamStatus.textContent.includes('Event stream ended.'));
  ui.invoke('parseSseBlock', 'data: {not json');
  assert.ok(ui.elements.streamStatus.textContent.includes('invalid event JSON'));
  const before = flattenText(ui.elements.transcriptList);
  ui.invoke('parseSseBlock', 'event: ping');
  assert.equal(flattenText(ui.elements.transcriptList), before);
});
