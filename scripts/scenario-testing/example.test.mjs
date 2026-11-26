import assert from 'node:assert/strict';
import { generateKeyPairSync, sign } from 'node:crypto';
import { once } from 'node:events';
import { chmod, mkdtemp, readFile, rm, writeFile } from 'node:fs/promises';
import { createServer } from 'node:http';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import test from 'node:test';
import { requestPayload } from './example-client.mjs';
import { createScenarioController, firstAnswer, loadFixtures, main, runExample, secondAnswer } from './example.mjs';

const scenario = JSON.parse(await readFile(new URL('../../examples/scenarios/order-lookup.json', import.meta.url), 'utf8'));
const keys = generateKeyPairSync('ed25519');
const publicJwk = { ...keys.publicKey.export({ format: 'jwk' }), kid: 'test-key' };
const root = { instance_id: 'ag_parent', name: 'coordinator', role: 'primary', parent_id: null };
const child = { instance_id: 'ag_child', name: 'researcher', role: 'member', parent_id: root.instance_id };

function signedRequest() {
  const request = { call_id: 'tc_01ARZ3NDEKTSV4RRFFQ69G5FAV', tool_name: 'lookup_order', kind: 'client', args: { order_id: 'ORD-1001' } };
  return { ...request, signature: { alg: 'EdDSA', kid: 'test-key', sig: sign(null, Buffer.from(requestPayload(request)), keys.privateKey).toString('base64url') } };
}

function fixtureEvents() {
  const request = signedRequest();
  const rows = [
    ['turn.started', null, {}],
    ['agent.started', root, {}],
    ['agent.delegated', root, { child_instance_id: child.instance_id }],
    ['agent.started', child, {}],
    ['agent.tool.request', child, request],
    ['agent.tool.result', child, { call_id: request.call_id, output: '{"order_id":"ORD-1001","status":"shipped","tracking":"TRACK-1001"}', is_error: false }],
    ['agent.text.done', child, { text: 'Order ORD-1001 is shipped; tracking TRACK-1001.' }],
    ['agent.done', child, { status: 'completed' }],
    ['agent.text.delta', root, { delta: firstAnswer }],
    ['agent.text.done', root, { text: firstAnswer }],
    ['agent.done', root, { status: 'completed' }],
    ['turn.completed', null, {}],
    ['turn.started', null, {}],
    ['agent.started', root, {}],
    ['agent.text.done', root, { text: secondAnswer }],
    ['agent.done', root, { status: 'completed' }],
    ['turn.completed', null, {}],
  ];
  return rows.map(([type, agent, data], index) => ({
    v: 3, id: `evt_${index + 1}`, seq: index + 1, chat_id: 'cht_example',
    turn_id: index < 12 ? 'cmpl_first' : 'cmpl_second', type, agent, data,
  }));
}

async function startServer(t, options = {}) {
  const events = fixtureEvents();
  const state = { messages: 0, outputs: [], run: undefined, streams: [], requests: [] };
  const server = createServer(async (request, response) => {
    try {
      const url = new URL(request.url, 'http://localhost');
      const chunks = [];
      for await (const chunk of request) chunks.push(chunk);
      const body = chunks.length ? JSON.parse(Buffer.concat(chunks).toString()) : undefined;
      state.requests.push({ path: url.pathname, body });
      if (url.pathname === '/.well-known/jwks.json') {
        assert.equal(request.headers.authorization, undefined);
        response.end(JSON.stringify({ keys: [publicJwk] }));
        return;
      }
      if (url.pathname.startsWith('/runs')) {
        assert.equal(request.headers.authorization, 'Bearer test-controller-credential');
        if (request.method === 'POST') {
          assert.equal(body.user_id, undefined);
          assert.equal(body.project_id, 'prj_01ARZ3NDEKTSV4RRFFQ69G5FAV');
          assert.equal(body.api_key_id, 'key_01ARZ3NDEKTSV4RRFFQ69G5FAV');
          assert.equal(body.company_id, undefined);
          assert.equal(body.workspace_id, 'wsp_example');
          assert.equal(body.chat_id, 'cht_example');
          assert.equal(body.api_key, undefined);
          state.run = body;
          response.writeHead(201).end(JSON.stringify({ run_id: body.run_id }));
        } else if (request.method === 'DELETE') {
          response.writeHead(204).end();
        } else {
          response.end(JSON.stringify({ run_id: state.run.run_id, status: 'completed', consumed_steps: 5, pending_steps: options.pending ?? 0, in_flight: 0 }));
        }
        return;
      }
      assert.equal(request.headers.authorization, `Bearer ${apiKey}`);
      assert.equal(request.headers['x-envai-contract-version'], '3');
      response.setHeader('X-Envai-Contract-Version', '3');
      if (url.pathname.endsWith('/messages')) {
        assert.equal(body.message, scenario.turns[state.messages].message);
        state.messages += 1;
        response.writeHead(202).end(JSON.stringify({ turn_id: state.messages === 1 ? 'cmpl_first' : 'cmpl_second' }));
      } else if (url.pathname.endsWith('/tool-output')) {
        state.outputs.push(body);
        response.writeHead(204).end();
      } else if (url.pathname.endsWith('/events')) {
        assert.equal(request.headers.accept, 'text/event-stream');
        const after = Number(url.searchParams.get('after'));
        state.streams.push(after);
        const available = events.filter(event => event.seq > after && (state.messages > 1 || event.turn_id === 'cmpl_first'));
        response.setHeader('Content-Type', 'text/event-stream');
        response.end(available.map(event => `data: ${JSON.stringify(event)}\n\n`).join(''));
      } else {
        response.writeHead(404).end();
      }
    } catch (error) {
      state.failure = error;
      response.writeHead(500).end();
    }
  });
  server.listen(0, '127.0.0.1');
  await once(server, 'listening');
  t.after(() => new Promise(resolve => { server.close(resolve); server.closeAllConnections(); }));
  const origin = `http://127.0.0.1:${server.address().port}`;
  const apiKey = 'envai_sk_01ARZ3NDEKTSV4RRFFQ69G5FAV';
  const fixture = {
    version: 1, user_id: 'usr_example', company_id: 'cmp_01ARZ3NDEKTSV4RRFFQ69G5FAV',
    project_id: 'prj_01ARZ3NDEKTSV4RRFFQ69G5FAV', api_key_id: 'key_01ARZ3NDEKTSV4RRFFQ69G5FAV',
    workspace_id: 'wsp_example', chat_id: 'cht_example',
    api_key: apiKey, controller_token: 'test-controller-credential',
    gateway_url: origin, controller_url: origin, jwks_url: `${origin}/.well-known/jwks.json`,
  };
  return { fixture, state };
}

test('runnable example exercises HTTP, signature verification, handler output, replay and both turns', async t => {
  const { fixture, state } = await startServer(t);
  const result = await runExample({ fixture, scenario, runId: 'test-orders' });
  assert.equal(state.failure, undefined);
  assert.deepEqual(result, { run_id: 'test-orders', turn_ids: ['cmpl_first', 'cmpl_second'], handler_calls: 1, replayed_tool_requests: 1, consumed_steps: 5, final_text: secondAnswer });
  assert.equal(state.outputs.length, 1);
  assert.equal(state.outputs[0].call_id, 'tc_01ARZ3NDEKTSV4RRFFQ69G5FAV');
  assert.deepEqual(JSON.parse(state.outputs[0].output), { order_id: 'ORD-1001', status: 'shipped', tracking: 'TRACK-1001' });
  assert.deepEqual(state.streams, [0, 0, 12]);
  const controller = createScenarioController({ fixture });
  assert.equal(await controller('/runs/test-orders', { method: 'DELETE' }), undefined);
});

test('runnable example refuses an incomplete scenario report', async t => {
  const { fixture, state } = await startServer(t, { pending: 1 });
  await assert.rejects(runExample({ fixture, scenario }), /consume every scripted step/);
  assert.equal(state.failure, undefined);
});

test('scenario controller propagates HTTP failure without printing credentials', async () => {
  const controller = createScenarioController({ fixture: { controller_url: 'http://localhost:18082', controller_token: 'private-value' }, fetchImpl: async () => new Response(null, { status: 403 }) });
  await assert.rejects(controller('/runs/none'), /^Error: Scenario controller request failed: HTTP 403$/);
});

test('scenario controller starts a fresh timeout for each request', async t => {
  const timeouts = [];
  t.mock.method(AbortSignal, 'timeout', milliseconds => {
    assert.equal(milliseconds, 10_000);
    const timeout = new AbortController();
    timeouts.push(timeout);
    return timeout.signal;
  });
  const signals = [];
  const controller = createScenarioController({
    fixture: { controller_url: 'http://localhost:18082', controller_token: 'private-value' },
    fetchImpl: async (url, { signal }) => {
      signals.push(signal);
      signal.throwIfAborted();
      return new Response(JSON.stringify({ run_id: 'timeout-check' }));
    },
  });
  assert.equal(timeouts.length, 0);
  await controller('/runs/timeout-check');
  timeouts[0].abort(new DOMException('Request timed out', 'TimeoutError'));
  assert.deepEqual(await controller('/runs/timeout-check'), { run_id: 'timeout-check' });
  assert.equal(timeouts.length, 2);
  assert.notEqual(signals[0], signals[1]);
  assert.equal(signals[1].aborted, false);
});

test('scenario controller preserves an explicit shared signal across requests', async t => {
  t.mock.method(AbortSignal, 'timeout', () => assert.fail('An explicit signal must not create a default timeout'));
  const shared = new AbortController();
  const controller = createScenarioController({
    fixture: { controller_url: 'http://localhost:18082', controller_token: 'private-value' },
    signal: shared.signal,
    fetchImpl: async (url, { signal }) => {
      assert.equal(signal, shared.signal);
      signal.throwIfAborted();
      return new Response(null, { status: 204 });
    },
  });
  await controller('/runs/shared-check');
  await controller('/runs/shared-check');
  const reason = new Error('The caller cancelled its shared deadline');
  shared.abort(reason);
  await assert.rejects(controller('/runs/shared-check'), error => error === reason);
});

test('fixture loader enforces private permissions and validates the manifest', async t => {
  const directory = await mkdtemp(join(tmpdir(), 'envai-scenario-example-'));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const path = join(directory, 'fixtures.json');
  await assert.rejects(loadFixtures(directory), /private file/);
  await writeFile(path, '{}', { mode: 0o644 });
  await chmod(path, 0o644);
  await assert.rejects(loadFixtures(path), /private file/);
  await chmod(path, 0o600);
  await assert.rejects(loadFixtures(path), /missing required/);
  await writeFile(path, JSON.stringify({
    version: 1, user_id: 'usr_example', company_id: 'cmp_01ARZ3NDEKTSV4RRFFQ69G5FAV',
    project_id: 'prj_user_scoped', api_key_id: 'key_01ARZ3NDEKTSV4RRFFQ69G5FAV',
    workspace_id: 'wsp_example', chat_id: 'cht_example',
    api_key: 'envai_sk_01ARZ3NDEKTSV4RRFFQ69G5FAV', controller_token: 'test-controller-credential',
    gateway_url: 'http://localhost:1', controller_url: 'http://localhost:1', jwks_url: 'http://localhost:1/.well-known/jwks.json',
  }), { mode: 0o600 });
  await assert.rejects(loadFixtures(path), /invalid project api key subject/);
  await writeFile(path, '{broken "secret":');
  await assert.rejects(loadFixtures(path), /^Error: Cannot parse fixture manifest$/);
});

test('CLI entry reads the private manifest and prints only a non-secret summary', async t => {
  const { fixture, state } = await startServer(t);
  const directory = await mkdtemp(join(tmpdir(), 'envai-scenario-main-'));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const path = join(directory, 'fixtures.json');
  await writeFile(path, JSON.stringify(fixture), { mode: 0o600 });
  assert.deepEqual(await loadFixtures(path), fixture);
  const output = [];
  await main({ env: { SCENARIO_FIXTURES: path }, output: value => output.push(value) });
  assert.equal(state.failure, undefined);
  assert.equal(output.length, 1);
  assert.equal(JSON.parse(output[0]).handler_calls, 1);
  assert.ok(!output[0].includes(fixture.api_key));
  assert.ok(!output[0].includes(fixture.controller_token));
});

test('scenario assertions require the actual client output and prior assistant turn', () => {
  const childLane = scenario.turns[0].lanes.find(lane => lane.purpose === 'subagent');
  assert.equal(childLane.steps[1].expect.messages[0].tool_call_id, 'lookup-order');
  assert.deepEqual(JSON.parse(childLane.steps[1].expect.messages[0].equals), { order_id: 'ORD-1001', status: 'shipped', tracking: 'TRACK-1001' });
  assert.equal(scenario.turns[1].lanes[0].steps[0].expect.messages[0].equals, firstAnswer);
});
