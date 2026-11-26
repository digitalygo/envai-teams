import assert from 'node:assert/strict';
import { randomUUID } from 'node:crypto';
import { readFile, stat } from 'node:fs/promises';
import { resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { createConsumer, createOrderApplication, serviceUrl } from './example-client.mjs';

export const firstAnswer = 'Order ORD-1001 is shipped. Tracking: TRACK-1001.';
export const secondAnswer = 'The tracking number is TRACK-1001.';

export async function loadFixtures(path) {
  const metadata = await stat(path);
  if (!metadata.isFile() || (process.platform !== 'win32' && (metadata.mode & 0o077) !== 0)) {
    throw new Error('Fixture manifest must be a private file; run chmod 600 on it');
  }
  let fixture;
  try {
    fixture = JSON.parse(await readFile(path, 'utf8'));
  } catch {
    throw new Error('Cannot parse fixture manifest');
  }
  const requiredStrings = ['api_key', 'api_key_id', 'company_id', 'project_id', 'workspace_id', 'chat_id', 'gateway_url', 'controller_url', 'jwks_url', 'controller_token'];
  if (fixture.version !== 1 || requiredStrings.some(key => typeof fixture[key] !== 'string' || fixture[key].length === 0)) {
    throw new Error('Fixture manifest is missing required fields');
  }
  if (!fixture.api_key.startsWith('envai_sk_')
    || !/^key_[0-7][0-9A-HJKMNP-TV-Z]{25}$/.test(fixture.api_key_id)
    || !/^cmp_[0-7][0-9A-HJKMNP-TV-Z]{25}$/.test(fixture.company_id)
    || !/^prj_[0-7][0-9A-HJKMNP-TV-Z]{25}$/.test(fixture.project_id)) {
    throw new Error('Fixture manifest carries an invalid project api key subject');
  }
  return fixture;
}

export function createScenarioController({ fixture, fetchImpl = fetch, signal }) {
  const origin = serviceUrl(fixture.controller_url);
  return async function controller(path, { method = 'GET', body } = {}) {
    const response = await fetchImpl(new URL(path, origin), {
      method,
      redirect: 'error',
      signal: signal === undefined ? AbortSignal.timeout(10_000) : signal,
      headers: {
        Authorization: `Bearer ${fixture.controller_token}`,
        ...(body === undefined ? {} : { 'Content-Type': 'application/json' }),
      },
      ...(body === undefined ? {} : { body: JSON.stringify(body) }),
    });
    if (!response.ok) throw new Error(`Scenario controller request failed: HTTP ${response.status}`);
    return response.status === 204 ? undefined : response.json();
  };
}

function completedTurn(turnId) {
  return event => event.turn_id === turnId && ['turn.completed', 'turn.failed', 'turn.cancelled'].includes(event.type);
}

function assertTurn(consumer, turnId, answer) {
  const events = [...consumer.events.values()].filter(event => event.turn_id === turnId);
  const terminal = events.find(completedTurn(turnId));
  assert.equal(terminal?.type, 'turn.completed', `Turn ${turnId} did not complete`);
  const text = events.filter(event => event.type === 'agent.text.done' && !event.agent?.parent_id).at(-1)?.data.text;
  assert.equal(text, answer);
  return events;
}

export async function runExample({ fixture, scenario, fetchImpl = fetch, signal = AbortSignal.timeout(60_000), runId = `orders-${randomUUID()}` }) {
  const controller = createScenarioController({ fixture, fetchImpl, signal });
  await controller('/runs', { method: 'POST', body: {
    run_id: runId,
    project_id: fixture.project_id,
    api_key_id: fixture.api_key_id,
    workspace_id: fixture.workspace_id,
    chat_id: fixture.chat_id,
    scenario,
  } });
  const application = createOrderApplication();
  const consumer = createConsumer({
    apiUrl: fixture.gateway_url,
    apiKey: fixture.api_key,
    chatId: fixture.chat_id,
    jwksUrl: fixture.jwks_url,
    dispatch: application.dispatch,
    fetchImpl,
    signal,
  });

  const firstTurn = await consumer.sendMessage(scenario.turns[0].message);
  await consumer.streamUntil({ until: completedTurn(firstTurn) });
  const firstEvents = assertTurn(consumer, firstTurn, firstAnswer);
  assert.equal(application.state.handlerCalls, 1, 'The application handler must execute once');
  const toolRequest = firstEvents.find(event => event.type === 'agent.tool.request');
  assert.equal(toolRequest?.data.tool_name, 'lookup_order');
  assert.ok(toolRequest.agent.parent_id, 'The client tool must be requested by the child');
  assert.notEqual(toolRequest.data.call_id, 'lookup-order', 'Submit the generated broker call ID');
  const childId = toolRequest.agent.instance_id;
  const childStart = firstEvents.find(event => event.type === 'agent.started' && event.agent?.instance_id === childId);
  const childDone = firstEvents.find(event => event.type === 'agent.done' && event.agent?.instance_id === childId);
  assert.ok(childStart && childDone, 'The real child lifecycle must open and close');
  assert.equal(childDone.data.status, 'completed');
  assert.ok(firstEvents.some(event => event.type === 'agent.delegated' && event.data.child_instance_id === childId));
  assert.ok(firstEvents.some(event => event.type === 'agent.tool.result'
    && event.data.call_id === toolRequest.data.call_id && event.data.is_error === false));

  await consumer.streamUntil({ after: 0, until: completedTurn(firstTurn) });
  assert.ok(consumer.state.replayedToolRequests >= 1, 'Replay must contain the signed request');
  assert.equal(application.state.handlerCalls, 1, 'Replay must not execute the application handler again');
  assert.equal(consumer.state.submittedOutputs, 1, 'Replay must not submit a successful output again');

  const secondTurn = await consumer.sendMessage(scenario.turns[1].message);
  assert.notEqual(secondTurn, firstTurn);
  await consumer.streamUntil({ until: completedTurn(secondTurn) });
  assertTurn(consumer, secondTurn, secondAnswer);
  assert.equal(application.state.handlerCalls, 1, 'The second turn must use earlier context');
  const report = await controller(`/runs/${encodeURIComponent(runId)}`);
  const expectedSteps = scenario.turns.flatMap(turn => turn.lanes).reduce((count, lane) => count + lane.steps.length, 0);
  assert.equal(report.pending_steps, 0, 'The scenario must consume every scripted step');
  assert.equal(report.in_flight, 0);
  assert.equal(report.consumed_steps, expectedSteps);
  assert.equal(report.status, 'completed');
  assert.ok(!report.failure, 'The scenario must not contain a failed assertion');

  return {
    run_id: runId,
    turn_ids: [firstTurn, secondTurn],
    handler_calls: application.state.handlerCalls,
    replayed_tool_requests: consumer.state.replayedToolRequests,
    consumed_steps: report.consumed_steps,
    final_text: secondAnswer,
  };
}

export async function main({ env = process.env, output = console.log } = {}) {
  const fixture = await loadFixtures(env.SCENARIO_FIXTURES || 'scenario-fixtures.json');
  const scenario = JSON.parse(await readFile(new URL('../../examples/scenarios/order-lookup.json', import.meta.url), 'utf8'));
  const result = await runExample({ fixture, scenario });
  output(JSON.stringify(result, null, 2));
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  try {
    await main();
  } catch (error) {
    console.error(`Scenario example failed: ${error.message}`);
    process.exitCode = 1;
  }
}
