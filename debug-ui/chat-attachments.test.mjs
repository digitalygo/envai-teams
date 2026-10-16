import { test } from 'node:test';
import assert from 'node:assert/strict';
import { createUi, attachTestChat, jsonResponse, errorResponse, sseResponse, flattenText } from './test-harness.mjs';

function ready(id = 'catt_one') {
  return { attachment_id: id, original_name: '<file>.txt', lifecycle: 'ready', conversion: { status: 'completed', retryable: false } };
}

test('failed attachments block the message until explicitly removed', async () => {
  const ui = createUi(); attachTestChat(ui);
  const draft = ui.invoke('currentAttachmentDrafts');
  draft.push({ ...ready(), conversion: { status: 'failed', error_code: 'audio_track_missing' } });
  ui.elements.message.value = 'Read';
  ui.setFetch(async () => { throw new Error('A failed attachment must not start a request'); });
  await ui.invoke('sendMessage');
  assert.equal(ui.state().turnId, null);
  assert.match(ui.elements.turnState.textContent, /remove them explicitly/);
  assert.equal(ui.elements.sendMessage.disabled, true);
  assert.match(flattenText(ui.elements.attachmentList), /audio_track_missing/);
  ui.elements.attachmentList.children[0].children.at(-1).dispatch('click');
  assert.equal(draft.length, 0);
  assert.equal(ui.elements.sendMessage.disabled, false);
});

test('ready attachments use stable message idempotency and require the acknowledged manifest', async () => {
  const ui = createUi(); attachTestChat(ui);
  ui.invoke('currentAttachmentDrafts').push(ready());
  ui.elements.message.value = 'Read';
  const calls = [];
  let attempts = 0;
  ui.setFetch(async (url, request) => {
    if (!String(url).endsWith('/messages')) return sseResponse([]);
    calls.push(request);
    if (++attempts === 1) return errorResponse(503, 'unavailable', 'Retry later');
    return jsonResponse(202, { turn_id: 'cmpl_attachment', status: 'accepted', attachment_ids: ['catt_one'] });
  });
  await ui.invoke('sendMessage');
  assert.equal(ui.invoke('currentAttachmentDrafts').length, 1);
  await ui.invoke('sendMessage');
  assert.equal(calls[0].headers.get('Idempotency-Key'), calls[1].headers.get('Idempotency-Key'));
  assert.deepEqual(JSON.parse(calls[1].body).attachment_ids, ['catt_one']);
  assert.equal(ui.state().turnId, 'cmpl_attachment');
  assert.equal(ui.invoke('currentAttachmentDrafts').length, 0);
});

test('an unsupported server is detected before attachment upload', async () => {
  const ui = createUi(); attachTestChat(ui);
  let calls = 0;
  ui.setFetch(async () => { calls++; return jsonResponse(200, { features: [] }); });
  await assert.rejects(ui.invoke('checkAttachmentCapability'), /does not support/);
  assert.equal(calls, 1);
});

test('status recovery excludes already sent files and keeps the selected chat isolated', async () => {
  const ui = createUi(); attachTestChat(ui);
  const rows = [ready(), { ...ready('catt_sent'), attached_at: '2026-10-15T00:00:00Z' }];
  ui.setFetch(async url => {
    if (String(url).endsWith('/capabilities')) return jsonResponse(200, { features: ['chat_attachments'] });
    if (String(url).endsWith('/attachments')) return jsonResponse(200, { data: { attachments: rows } });
    return jsonResponse(200, { data: ready() });
  });
  await ui.invoke('recoverAttachments');
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(ui.invoke('currentAttachmentDrafts').length, 1);
  assert.equal(ui.invoke('currentAttachmentDrafts', 'another-chat').length, 0);
  assert.match(flattenText(ui.elements.attachmentList), /<file>\.txt/);
});

test('multipart upload polls asynchronously and shows truthful conversion cost', async () => {
  const ui = createUi(); attachTestChat(ui);
  ui.context.FormData = FormData;
  ui.context.setTimeout = resolve => queueMicrotask(resolve);
  ui.elements.attachmentFiles.files = [new File(['synthetic'], 'notes.txt')];
  const requests = []; let reads = 0;
  ui.setFetch(async (url, request) => {
    requests.push({ url, request });
    if (String(url).endsWith('/capabilities')) return jsonResponse(200, { features: ['chat_attachments'] });
    if (request?.method === 'POST') {
      assert.ok(request.body instanceof FormData);
      assert.equal(request.headers.get('Content-Type'), null);
      assert.equal(request.headers.get('X-Envai-Contract-Version'), '3');
      assert.ok(request.headers.get('Idempotency-Key'));
      return jsonResponse(202, { data: { ...ready(), conversion: { status: 'queued' } } });
    }
    return jsonResponse(200, { data: ++reads === 1 ? { ...ready(), conversion: { status: 'running' }, usage_cost: { status: 'pending', totals: null } } : { ...ready(), usage_cost: { status: 'complete', totals: [{ currency: 'USD', amount: '0.01000001' }] } } });
  });
  await ui.invoke('uploadAttachments');
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(reads, 2);
  assert.equal(requests.filter(r => r.request?.method === 'POST').length, 1);
  assert.match(flattenText(ui.elements.attachmentList), /0\.01000001 USD/);
  assert.equal(ui.elements.sendMessage.disabled, false);
});

test('failed upload is retained explicitly and unsupported upload never submits bytes', async () => {
  for (const supported of [false, true]) {
    const ui = createUi(); attachTestChat(ui); ui.context.FormData = FormData;
    ui.elements.attachmentFiles.files = [new File(['synthetic'], 'notes.txt')];
    let posts = 0;
    ui.setFetch(async (url, request) => {
      if (String(url).endsWith('/capabilities')) return jsonResponse(200, { features: supported ? ['chat_attachments'] : [] });
      posts++; return errorResponse(422, 'unsupported_source_format', 'Unsupported file');
    });
    await ui.invoke('uploadAttachments');
    assert.equal(posts, supported ? 1 : 0);
    assert.equal(ui.invoke('currentAttachmentDrafts').length, supported ? 1 : 0);
    if (supported) assert.match(flattenText(ui.elements.attachmentList), /Unsupported file/);
  }
  const empty = createUi(); await empty.invoke('uploadAttachments'); await empty.invoke('recoverAttachments');
});

test('retry keys survive network failures and retry only the failed conversion', async () => {
  const ui = createUi(); attachTestChat(ui);
  const file = { ...ready(), conversion: { status: 'failed', retryable: true }, usage_cost: { status: 'pending', totals: null } };
  ui.invoke('currentAttachmentDrafts').push(file); ui.invoke('renderAttachments');
  assert.match(flattenText(ui.elements.attachmentList), /Retry conversion/);
  assert.match(flattenText(ui.elements.attachmentList), /cost: pending/);
  const keys = []; let attempt = 0;
  ui.setFetch(async (url, request) => {
    if (String(url).endsWith('/retry')) {
      keys.push(request.headers.get('Idempotency-Key'));
      if (++attempt === 1) return errorResponse(503, 'unavailable', 'Temporary failure');
    }
    return jsonResponse(200, { data: ready() });
  });
  await ui.invoke('retryAttachment', file);
  assert.match(file.error, /Temporary failure/);
  await ui.invoke('retryAttachment', file);
  assert.equal(keys[0], keys[1]); assert.equal(file.conversion.status, 'completed');
});

test('poll deadline and recovery failures keep incomplete files visible', async () => {
  const ui = createUi(); const state = attachTestChat(ui);
  const file = { ...ready(), conversion: { status: 'running' } }; ui.invoke('currentAttachmentDrafts').push(file);
  let calls = 0;
  ui.context.Date = class extends Date { static now() { return calls++ ? 700000 : 0; } };
  ui.setFetch(async () => jsonResponse(200, { data: file }));
  await ui.invoke('pollAttachment', file, '/attachments', state.selectedChat.id);
  assert.match(file.error, /still pending/);
  ui.setFetch(async () => errorResponse(503, 'unavailable', 'Recovery failed'));
  await ui.invoke('recoverAttachments');
  assert.match(ui.elements.turnState.textContent, /Recovery failed/);
});
