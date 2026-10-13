import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  createUi,
  makeFeeder,
  makeEvent,
  attachTestChat,
  agentRef,
  jsonResponse,
  sseResponse,
  deferred,
  flattenText
} from './test-harness.mjs';

function chatsFetch(chats, gate) {
  return async url => {
    if (String(url).includes('/events')) {
      return sseResponse([]);
    }
    if (gate) {
      return gate.promise;
    }
    return jsonResponse(200, { data: chats });
  };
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

function countOccurrences(text, needle) {
  return text.split(needle).length - 1;
}

test('initial chat resource titles label the chat list and the selected chat header', async () => {
  const ui = createUi();
  attachTestChat(ui);
  ui.setFetch(chatsFetch([
    { id: 'cht_test', name: 'Chat', team_id: 'team_1', title: 'Title from resource' },
    { id: 'cht_two', name: 'Second', team_id: 'team_1', title: '' },
    { id: 'cht_three', team_id: 'team_2', title: null },
    { id: 'cht_four', name: 'Fourth', team_id: 'team_2', title: 42 }
  ]));
  await ui.invoke('loadChats');
  const rows = ui.elements.chatList.children.map(row => flattenText(row));
  assert.equal(rows.length, 4);
  assert.ok(rows[0].includes('Title from resource'));
  assert.ok(rows[0].includes('cht_test | team team_1'));
  assert.ok(rows[1].includes('Second'));
  assert.ok(rows[2].includes('cht_three'));
  assert.ok(rows[3].includes('Fourth'));
  assert.equal(ui.elements.selectedChatName.textContent, 'Title from resource');
  assert.equal(ui.elements.selectedChatId.textContent, 'cht_test');
  assert.equal(ui.elements.selectedChatTeam.textContent, 'team_1');
});

test('blank and nonstring titles fall back to the chat name then the id then the fallback', async () => {
  const ui = createUi();
  attachTestChat(ui);
  ui.setFetch(chatsFetch([
    { id: 'cht_test', name: 'Chat', team_id: 'team_1', title: '   ' },
    { id: 'cht_bare', team_id: 'team_1' },
    { name: 'Nameless', team_id: 'team_1' },
    { team_id: 'team_1' }
  ]));
  await ui.invoke('loadChats');
  const rows = ui.elements.chatList.children.map(row => flattenText(row));
  assert.ok(rows[0].includes('Chat'));
  assert.ok(!rows[0].includes('   '));
  assert.ok(rows[1].includes('cht_bare'));
  assert.ok(rows[2].includes('Nameless'));
  assert.ok(rows[3].includes('Unnamed chat'));
  assert.equal(ui.elements.selectedChatName.textContent, 'Chat');
});

test('a chat.title.updated event updates the cache header and list label in place', () => {
  const ui = createUi();
  attachTestChat(ui);
  const selected = ui.state().selectedChat;
  const cacheEntry = { id: 'cht_test', name: 'Chat', team_id: 'team_1' };
  const otherEntry = { id: 'cht_other', name: 'Other', team_id: 'team_1', title: 'Other title' };
  ui.state().chats = [cacheEntry, otherEntry];
  ui.invoke('renderChatList');
  const rowsBefore = [...ui.elements.chatList.children];
  const labelBefore = rowsBefore[0].children[0].children[0];
  const push = makeFeeder(ui);
  push({ type: 'chat.title.updated', turn_id: 'cmpl_t1', data: { title: 'Live title' } });
  assert.equal(selected.title, 'Live title');
  assert.equal(cacheEntry.title, 'Live title');
  assert.equal(otherEntry.title, 'Other title');
  assert.ok(ui.state().selectedChat === selected);
  assert.equal(ui.elements.chatList.children.length, rowsBefore.length);
  assert.ok(ui.elements.chatList.children[0] === rowsBefore[0]);
  assert.ok(ui.elements.chatList.children[1] === rowsBefore[1]);
  assert.ok(ui.elements.chatList.children[0].children[0].children[0] === labelBefore);
  assert.equal(labelBefore.textContent, 'Live title');
  assert.equal(ui.elements.selectedChatName.textContent, 'Live title');
  assert.ok(flattenText(ui.elements.chatList.children[0]).includes('cht_test | team team_1'));
  const transcript = flattenText(ui.elements.transcriptList);
  assert.equal(countOccurrences(transcript, 'Chat title updated'), 1);
  assert.ok(transcript.includes('Live title'));
});

test('duplicate title events are ignored by the existing event id dedup', () => {
  const ui = createUi();
  attachTestChat(ui);
  ui.state().chats = [{ id: 'cht_test', name: 'Chat', team_id: 'team_1' }];
  ui.invoke('renderChatList');
  const event = makeEvent({ seq: 1, type: 'chat.title.updated', data: { title: 'Once' } });
  ui.invoke('addEvent', event);
  ui.invoke('addEvent', event);
  const state = ui.state();
  assert.equal(state.duplicateEvents, 1);
  assert.equal(state.events.length, 1);
  assert.equal(state.selectedChat.title, 'Once');
  const transcript = flattenText(ui.elements.transcriptList);
  assert.equal(countOccurrences(transcript, 'Chat title updated'), 1);
});

test('a title event for another chat changes nothing', () => {
  const ui = createUi();
  attachTestChat(ui);
  const selected = ui.state().selectedChat;
  const otherEntry = { id: 'cht_other', name: 'Other', team_id: 'team_1', title: 'Other title' };
  ui.state().chats = [{ id: 'cht_test', name: 'Chat', team_id: 'team_1' }, otherEntry];
  ui.invoke('renderChatList');
  const push = makeFeeder(ui);
  push({ type: 'chat.title.updated', chat_id: 'cht_other', turn_id: 'cmpl_t1', data: { title: 'Foreign title' } });
  assert.equal(selected.title, undefined);
  assert.equal(otherEntry.title, 'Other title');
  assert.ok(ui.state().selectedChat === selected);
  assert.equal(ui.elements.selectedChatName.textContent, 'Chat');
  assert.ok(!flattenText(ui.elements.chatList).includes('Foreign title'));
  assert.ok(!flattenText(ui.elements.transcriptList).includes('Chat title updated'));
  assert.equal(ui.state().events.length, 1);
});

test('missing nonstring and blank titles are ignored', () => {
  const ui = createUi();
  attachTestChat(ui);
  const selected = ui.state().selectedChat;
  ui.state().chats = [{ id: 'cht_test', name: 'Chat', team_id: 'team_1' }];
  ui.invoke('renderChatList');
  const push = makeFeeder(ui);
  push({ type: 'chat.title.updated', turn_id: 'cmpl_t1', data: {} });
  push({ type: 'chat.title.updated', turn_id: 'cmpl_t1', data: { title: null } });
  push({ type: 'chat.title.updated', turn_id: 'cmpl_t1', data: { title: 42 } });
  push({ type: 'chat.title.updated', turn_id: 'cmpl_t1', data: { title: '' } });
  push({ type: 'chat.title.updated', turn_id: 'cmpl_t1', data: { title: '   ' } });
  push({ type: 'chat.title.updated', turn_id: 'cmpl_t1', data: 'not an object' });
  assert.equal(selected.title, undefined);
  assert.equal(ui.state().chats[0].title, undefined);
  assert.equal(ui.elements.selectedChatName.textContent, 'Chat');
  assert.ok(!flattenText(ui.elements.transcriptList).includes('Chat title updated'));
  assert.equal(ui.state().events.length, 6);
});

test('a title update keeps delegation activity and rows untouched', () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = makeFeeder(ui);
  push({
    type: 'agent.delegated',
    turn_id: 'cmpl_t1',
    agent: agentRef(),
    data: { child_instance_id: 'ag_child_1', child_name: 'researcher', mode: 'foreground', title: 'Task title', task: 'do the thing' }
  });
  push({ type: 'chat.title.updated', turn_id: 'cmpl_t1', data: { title: 'Chat title' } });
  const transcript = flattenText(ui.elements.transcriptList);
  assert.ok(transcript.includes('Delegation'));
  assert.ok(transcript.includes('Task title'));
  assert.ok(transcript.includes('do the thing'));
  assert.equal(countOccurrences(transcript, 'Chat title updated'), 1);
  assert.ok(transcript.includes('Chat title updated Chat title'));
});

test('hostile title markup renders as text in the list header and activity', () => {
  const ui = createUi();
  attachTestChat(ui);
  const hostile = '<img src=x onerror=alert(1)><script>alert(2)</script>';
  ui.state().chats = [{ id: 'cht_test', name: 'Chat', team_id: 'team_1' }];
  ui.invoke('renderChatList');
  const push = makeFeeder(ui);
  push({ type: 'chat.title.updated', turn_id: 'cmpl_t1', data: { title: hostile } });
  assert.equal(ui.elements.selectedChatName.textContent, hostile);
  const label = ui.elements.chatList.children[0].children[0].children[0];
  assert.equal(label.textContent, hostile);
  for (const root of [ui.elements.chatList, ui.elements.transcriptList]) {
    const tags = collectTagNames(root);
    assert.ok(!tags.includes('img'));
    assert.ok(!tags.includes('script'));
    assert.ok(flattenText(root).includes(hostile));
  }
});

test('a title update never disturbs an active turn', () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = makeFeeder(ui);
  push({ type: 'turn.started', turn_id: 'cmpl_t1', data: { turn_id: 'cmpl_t1', input: 'question' } });
  push({ type: 'chat.title.updated', turn_id: 'cmpl_t1', data: { title: 'Mid turn title' } });
  const state = ui.state();
  assert.equal(state.turnId, 'cmpl_t1');
  assert.equal(state.turnMessage, 'Turn cmpl_t1 is active.');
  assert.equal(state.closedTurnIds.size, 0);
  assert.equal(ui.elements.turnId.textContent, 'cmpl_t1');
  assert.equal(ui.elements.sendMessage.disabled, true);
  assert.equal(ui.elements.cancelTurn.disabled, false);
  assert.equal(ui.elements.selectedChatName.textContent, 'Mid turn title');
});

test('out of order title events never roll back the latest title', () => {
  const ui = createUi();
  attachTestChat(ui);
  ui.state().chats = [{ id: 'cht_test', name: 'Chat', team_id: 'team_1' }];
  ui.invoke('renderChatList');
  ui.invoke('addEvent', makeEvent({ seq: 8, id: 'evt_newest', type: 'chat.title.updated', data: { title: 'Newest' } }));
  ui.invoke('addEvent', makeEvent({ seq: 3, id: 'evt_older', type: 'chat.title.updated', data: { title: 'Rolled back' } }));
  ui.invoke('addEvent', makeEvent({ seq: 8, id: 'evt_tie', type: 'chat.title.updated', data: { title: 'Same seq' } }));
  ui.invoke('addEvent', {
    v: 2,
    id: 'evt_no_seq',
    ts: '2026-10-12T10:00:00Z',
    chat_id: 'cht_test',
    turn_id: null,
    agent: null,
    type: 'chat.title.updated',
    data: { title: 'No seq' }
  });
  assert.equal(ui.state().selectedChat.title, 'Newest');
  assert.equal(ui.elements.selectedChatName.textContent, 'Newest');
  const transcript = flattenText(ui.elements.transcriptList);
  assert.equal(countOccurrences(transcript, 'Chat title updated'), 1);
  assert.ok(transcript.includes('Newest'));
  assert.ok(!transcript.includes('Rolled back'));
});

test('a title event that races a chat fetch survives the stale refresh', async () => {
  const ui = createUi();
  attachTestChat(ui);
  const gate = deferred();
  ui.setFetch(chatsFetch(null, gate));
  const loading = ui.invoke('loadChats');
  const push = makeFeeder(ui);
  push({ type: 'chat.title.updated', turn_id: null, data: { title: 'Event title' } });
  gate.resolve(jsonResponse(200, {
    data: [{ id: 'cht_test', name: 'Chat', team_id: 'team_1', title: 'Stale fetch title' }]
  }));
  await loading;
  assert.equal(ui.state().selectedChat.title, 'Event title');
  assert.equal(ui.state().chats[0].title, 'Event title');
  assert.equal(ui.elements.selectedChatName.textContent, 'Event title');
  assert.ok(flattenText(ui.elements.chatList).includes('Event title'));
});

test('an older title event cannot roll back a newer title from a refreshed chat list', async () => {
  const ui = createUi();
  attachTestChat(ui);
  const push = makeFeeder(ui);
  push({ type: 'chat.title.updated', turn_id: null, data: { title: 'Old event title' } });
  ui.setFetch(chatsFetch([
    { id: 'cht_test', name: 'Chat', team_id: 'team_1', title: 'Newer fetch title' }
  ]));
  await ui.invoke('loadChats');
  assert.equal(ui.state().selectedChat.title, 'Newer fetch title');
  assert.equal(ui.state().chats[0].title, 'Newer fetch title');
  assert.equal(ui.elements.selectedChatName.textContent, 'Newer fetch title');
});
