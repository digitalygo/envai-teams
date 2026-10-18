import assert from 'node:assert/strict';
import { generateKeyPairSync, sign } from 'node:crypto';
import test from 'node:test';
import { canonicalJson, createConsumer, createOrderApplication, createToolVerifier, readEvents, requestPayload, serviceUrl } from './example-client.mjs';

const keys = generateKeyPairSync('ed25519');
const publicJwk = { ...keys.publicKey.export({ format: 'jwk' }), kid: 'example-key', alg: 'EdDSA', use: 'sig' };
const callId = 'tc_01ARZ3NDEKTSV4RRFFQ69G5FAV';
const acknowledged = { 'X-Envai-Contract-Version': '3' };

function signedRequest(overrides = {}) {
  const request = { call_id: callId, tool_name: 'lookup_order', kind: 'client', args: { order_id: 'ORD-1001' }, ...overrides };
  request.signature = { alg: 'EdDSA', kid: 'example-key', sig: sign(null, Buffer.from(requestPayload(request)), keys.privateKey).toString('base64url') };
  return request;
}

function event(data = signedRequest(), overrides = {}) {
  return { v: 3, id: 'evt_1', seq: 1, chat_id: 'cht_example', turn_id: 'cmpl_example', type: 'agent.tool.request', data, ...overrides };
}

function json(value, status = 200, headers = acknowledged) {
  return new Response(JSON.stringify(value), { status, headers });
}

function fixture(options = {}) {
  const application = createOrderApplication();
  const requests = [];
  const outputs = [];
  const consumer = createConsumer({
    apiUrl: 'http://127.0.0.1:18081', apiKey: 'test-only-api-credential', chatId: 'cht_example',
    jwksUrl: 'http://127.0.0.1:18080/.well-known/jwks.json', dispatch: options.dispatch ?? application.dispatch,
    fetchImpl: async (url, request) => {
      requests.push({ url, request });
      assert.equal(request.redirect, 'error');
      if (url.pathname === '/.well-known/jwks.json') {
        assert.equal(request.headers?.Authorization, undefined);
        return json({ keys: [publicJwk] });
      }
      assert.equal(request.headers.Authorization, 'Bearer test-only-api-credential');
      assert.equal(request.headers['X-Envai-Contract-Version'], '3');
      if (options.fetch) return options.fetch(url, request);
      if (url.pathname.endsWith('/messages')) return json({ turn_id: 'cmpl_example' }, 202);
      if (url.pathname.endsWith('/cancel')) return json({ status: 'accepted' }, 202);
      outputs.push(JSON.parse(request.body));
      return new Response(null, { status: 204, headers: acknowledged });
    },
  });
  return { consumer, application, requests, outputs };
}

test('canonical payload follows ECMAScript numbers, sorted UTF-16 keys and Unicode rules', () => {
  assert.equal(canonicalJson({ z: [null, true, -0, 1e30, 'a/b\n'], a: { '\u20ac': '€', '\r': '\t' } }), '{"a":{"\\r":"\\t","€":"€"},"z":[null,true,0,1e+30,"a/b\\n"]}');
  assert.equal(canonicalJson({ '\ue000': 2, '😀': 1 }), '{"😀":1,"":2}');
  assert.equal(requestPayload({ call_id: 'c', tool_name: 't', args: { b: 2, a: 1 } }), 'c\nt\n{"a":1,"b":2}');
  for (const value of [undefined, NaN, Infinity, 1n, new Date(), '\ud800', { a: undefined }, [undefined]]) {
    assert.throws(() => canonicalJson(value));
  }
});

test('service URLs reject embedded credentials and ambiguous routing', () => {
  assert.equal(serviceUrl('https://example.invalid').origin, 'https://example.invalid');
  for (const url of ['file:///tmp/key', 'https://user:secret@example.invalid', 'https://example.invalid?key=a', 'https://example.invalid#fragment']) {
    assert.throws(() => serviceUrl(url), /Service URL/);
  }
  assert.throws(() => createConsumer({ apiUrl: 'https://example.invalid', apiKey: '', chatId: 'chat' }), /API key/);
});

test('verifier fetches trusted JWKS, caches a key and refreshes once for an unknown key', async () => {
  let reads = 0;
  const verifyRequest = createToolVerifier({ jwksUrl: 'https://keys.example.invalid/.well-known/jwks.json', fetchImpl: async url => {
    assert.equal(url.hostname, 'keys.example.invalid');
    reads += 1;
    return json({ keys: [publicJwk, { ...publicJwk, kid: 'rotated' }] });
  } });
  const request = signedRequest();
  await Promise.all([verifyRequest(request), verifyRequest(request)]);
  assert.equal(reads, 1);
  await verifyRequest(request);
  request.signature.kid = 'rotated';
  await verifyRequest(request);
  assert.equal(reads, 1);
  request.signature.kid = 'missing';
  await assert.rejects(verifyRequest(request), /matching Ed25519/);
  assert.equal(reads, 2);
});

test('verifier fails closed for tampering, malformed signatures and unusable public keys', async () => {
  const verifyRequest = createToolVerifier({ jwksUrl: 'https://example.invalid/jwks', fetchImpl: async () => json({ keys: [publicJwk] }) });
  const changed = signedRequest();
  changed.args.order_id = 'ORD-1002';
  await assert.rejects(verifyRequest(changed), /verification failed/);
  for (const request of [null, { ...signedRequest(), kind: 'server' }, { ...signedRequest(), args: [] }, { ...signedRequest(), call_id: 'model-call-id' }, { ...signedRequest(), tool_name: 'BadTool' }, { ...signedRequest(), signature: {} }]) {
    await assert.rejects(verifyRequest(request), /Malformed/);
  }
  for (const key of [undefined, { ...publicJwk, crv: 'X25519' }, { ...publicJwk, alg: 'RS256' }, { ...publicJwk, use: 'enc' }, { ...publicJwk, x: 'bad' }]) {
    const verifier = createToolVerifier({ jwksUrl: 'https://example.invalid/jwks', fetchImpl: async () => json({ keys: key ? [key] : [] }) });
    await assert.rejects(verifier(signedRequest()), /matching Ed25519/);
  }
});

test('JWKS fetch and document errors do not leave a failed refresh cached', async () => {
  let attempt = 0;
  const verifyRequest = createToolVerifier({ jwksUrl: 'https://example.invalid/jwks', fetchImpl: async () => {
    attempt += 1;
    if (attempt === 1) return json({}, 503);
    if (attempt === 2) return json({ keys: null });
    return json({ keys: [publicJwk] });
  } });
  await assert.rejects(verifyRequest(signedRequest()), /HTTP 503/);
  await assert.rejects(verifyRequest(signedRequest()), /Invalid JWKS/);
  await verifyRequest(signedRequest());
});

test('SSE parser handles byte-fragmented Unicode, CRLF, comments and multiline data', async () => {
  const raw = ': ping\r\n\r\nevent: ignored\r\ndata: {"text":\r\ndata: "€"}\r\n\r\ndata: {"done":true}';
  const bytes = new TextEncoder().encode(raw);
  const body = new ReadableStream({ start(controller) {
    for (const byte of bytes) controller.enqueue(Uint8Array.of(byte));
    controller.close();
  } });
  const values = [];
  for await (const value of readEvents(body)) values.push(value);
  assert.deepEqual(values, [{ text: '€' }, { done: true }]);
  await assert.rejects(async () => { for await (const value of readEvents(null)) assert.fail(value); }, /no response body/);
  await assert.rejects(async () => { for await (const value of readEvents(new Response('data: nope\n\n').body)) assert.fail(value); }, SyntaxError);
});

test('signed client requests execute the application once across concurrent delivery and replay', async () => {
  const { consumer, application, outputs, requests } = fixture();
  await Promise.all([consumer.handleEvent(event()), consumer.handleEvent(event())]);
  await consumer.handleEvent(event());
  assert.equal(application.state.handlerCalls, 1);
  assert.equal(consumer.state.replayedToolRequests, 2);
  assert.equal(consumer.state.submittedOutputs, 1);
  assert.equal(consumer.events.size, 1);
  assert.deepEqual(outputs, [{ call_id: callId, output: '{"order_id":"ORD-1001","status":"shipped","tracking":"TRACK-1001"}', is_error: false }]);
  assert.equal(requests.filter(request => request.url.pathname.endsWith('/tool-output')).length, 1);
  await assert.rejects(consumer.handleEvent(event(signedRequest({ args: { order_id: 'ORD-1002' } }))), /different arguments/);
});

test('invalid signatures never execute the handler or submit tool output', async () => {
  const { consumer, application, outputs } = fixture();
  const request = signedRequest();
  request.args.order_id = 'modified';
  await assert.rejects(consumer.handleEvent(event(request)), /verification failed/);
  assert.equal(application.state.handlerCalls, 0);
  assert.equal(outputs.length, 0);
  assert.equal(consumer.state.lastSequence, 0);
});

test('a lost submission retries cached output without rerunning the application', async () => {
  let attempts = 0;
  const { consumer, application } = fixture({ fetch: async () => {
    attempts += 1;
    if (attempts === 1) throw new Error('Connection reset');
    return json({ error: { code: 'tool_already_resolved' } }, 409);
  } });
  await assert.rejects(consumer.handleEvent(event()), /Connection reset/);
  await consumer.handleEvent(event());
  assert.equal(attempts, 2);
  assert.equal(application.state.handlerCalls, 1);
  assert.equal(consumer.state.submittedOutputs, 1);
});

test('application failures return an error output without leaking exception contents', async () => {
  for (const dispatch of [async () => { throw new Error('private application detail'); }, async () => undefined]) {
    const { consumer, outputs } = fixture({ dispatch });
    await consumer.handleEvent(event());
    assert.equal(outputs[0].is_error, true);
    assert.deepEqual(JSON.parse(outputs[0].output), { code: 'application_error', message: 'Local tool handler failed' });
    await consumer.handleEvent(event());
    assert.equal(outputs.length, 1);
  }
});

test('event validation detects cross-chat delivery, contract mismatch, sequence gaps and reset', async () => {
  const { consumer } = fixture();
  await consumer.handleEvent(event({}, { type: 'ping', seq: 0 }));
  for (const overrides of [{ v: 2 }, { chat_id: 'another' }, { seq: 0 }, { seq: 1.2 }, { seq: 3 }]) {
    await assert.rejects(consumer.handleEvent(event({}, { type: 'unknown.event', ...overrides })));
  }
  await consumer.handleEvent(event({}, { type: 'unknown.event' }));
  await assert.rejects(consumer.handleEvent(event({}, { type: 'unknown.event', id: 'new-event-same-seq' })), /sequence was reused/);
  assert.equal(consumer.events.size, 1);
});

test('ordinary ATP message and cancel calls use the public contract', async () => {
  const { consumer, requests } = fixture();
  assert.equal(await consumer.sendMessage('Where is my order?'), 'cmpl_example');
  await consumer.cancel();
  assert.deepEqual(JSON.parse(requests[0].request.body), { message: 'Where is my order?' });
  assert.equal(requests[1].url.pathname, '/api/v1/atp/v3/chats/cht_example/cancel');
});

test('HTTP errors, unavailable contract acknowledgements and missing turn IDs fail clearly', async () => {
  for (const response of [json({}, 401), new Response('unavailable', { status: 503 }), json({ error: { code: 'tool_timed_out' } }, 409)]) {
    const { consumer } = fixture({ fetch: async () => response });
    await assert.rejects(consumer.sendMessage('input'), /HTTP/);
  }
  await assert.rejects(fixture({ fetch: async () => json({}, 202, {}) }).consumer.sendMessage('input'), /acknowledge/);
  await assert.rejects(fixture({ fetch: async () => json({}, 202) }).consumer.sendMessage('input'), /turn ID/);
});

test('stream reconnects use the retained cursor and close the body at the target event', async () => {
  let cancelled = false;
  const terminal = event({}, { type: 'turn.completed' });
  const { consumer } = fixture({ fetch: async (url, request) => {
    assert.equal(url.search, '?after=0');
    assert.equal(request.headers.Accept, 'text/event-stream');
    return new Response(new ReadableStream({ start(controller) {
      controller.enqueue(new TextEncoder().encode(`data: ${JSON.stringify(terminal)}\n\n`));
    }, cancel() { cancelled = true; } }), { headers: acknowledged });
  } });
  assert.equal((await consumer.streamUntil({ until: value => value.type === 'turn.completed' })).seq, 1);
  assert.equal(cancelled, true);
  const ended = fixture({ fetch: async () => new Response('', { headers: acknowledged }) });
  await assert.rejects(ended.consumer.streamUntil({ until: () => false }), /ended before/);
});

test('business fixture is read-only, validates arguments and handles missing orders', async () => {
  const application = createOrderApplication();
  const output = await application.dispatch('lookup_order', { order_id: 'ORD-1001' });
  output.status = 'changed';
  assert.equal((await application.dispatch('lookup_order', { order_id: 'ORD-1001' })).status, 'shipped');
  assert.equal((await application.dispatch('lookup_order', { order_id: 'ORD-1002' })).tracking, null);
  assert.deepEqual(await application.dispatch('lookup_order', { order_id: 'missing' }), { order_id: 'missing', status: 'not_found', tracking: null });
  for (const [name, args] of [['delete_order', { order_id: 'ORD-1001' }], ['lookup_order', {}], ['lookup_order', { order_id: 'ORD-1001', unsafe: true }]]) {
    await assert.rejects(application.dispatch(name, args), /Unsupported tool/);
  }
  assert.equal(application.state.handlerCalls, 4);
});
