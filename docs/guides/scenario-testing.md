# Scenario testing

Run your application's Envai integration against a local gateway whose model responses come from a scenario file. The gateway still authenticates API keys, loads the team from PostgreSQL, runs the orchestrator and child agents, signs client-tool requests, accepts real tool outputs, and emits ATP v3 events. A scenario supplies provider responses and checks the next provider input. It never writes events directly into the stream or executes your application tools for you.

This is useful for testing a UI, SDK integration, or backend tool dispatcher without a live model key or model charges. The local scenario controller is a separate, authenticated listener. Hosted Envai and the normal self-hosted gateway do not expose scenario controls.

## Start the local stack

Run these commands from the repository root. You need Node.js 22 or later and Docker Engine 28 or later with Compose, or a compatible Podman Compose installation. Docker versions before 28 have a [localhost port-publishing isolation caveat](https://docs.docker.com/engine/network/port-publishing/#publishing-ports). The container build installs the PHP and Go dependencies. You do not need a host PHP or Go installation.

```bash
make scenario-up
make scenario-export
make scenario-example
```

With Podman, pass the Compose override to each container command:

```bash
make COMPOSE="podman compose" scenario-up
make COMPOSE="podman compose" scenario-export
make scenario-example
```

The separate [scenario Compose file](../../compose.scenario.yaml) starts disposable PostgreSQL, PgBouncer and Redis services, the control plane, and the scenario gateway. It applies the normal Laravel migrations and runs the local-only scenario seeder. It does not use the regular stack's database or root `.env`. The runtime network has no external egress.

The host listeners bind to loopback:

- `http://127.0.0.1:18080`: control-plane API and public JWKS
- `http://127.0.0.1:18081`: normal ATP v3 gateway endpoints
- `http://127.0.0.1:18082`: authenticated scenario controller

Run the Node consumer on the Docker or Podman host where those loopback ports are published. A remote Docker context or nested container environment can have a different loopback interface from your shell. Verify local port access before running the example; do not expose the controller publicly to work around a host-networking limitation.

The fixture seeder creates a synthetic user, company, project, project API key, workspace, team, chat and `scenario/scripted` model. The `coordinator` orchestrator can delegate to `researcher`. Only `researcher` has the registered `lookup_order` client tool. The chat starts with a nonempty title, so this example does not make a title-generation provider call.

The stack generates its own signing keys, API credential, controller credential and database secrets. `make scenario-export` copies the fixture manifest to `scenario-fixtures.json` with private file permissions. The command refuses to overwrite an existing file. Keep that file private; it contains usable local credentials. Do not paste its contents into logs, tickets or source control. The example reads credentials from the file and never prints them.

To use a different private manifest path:

```bash
make scenario-export FIXTURES=./scenario-fixtures-local.json
make scenario-example FIXTURES=./scenario-fixtures-local.json
```

## What the example verifies

The [external application example](../../scripts/scenario-testing/example.mjs) loads [order-lookup.json](../../examples/scenarios/order-lookup.json) and uses the same HTTP contract as a hosted or self-hosted client:

1. Register a scenario against the fixture's exact project, API key, workspace and chat on the local controller.
2. Send `Where is order ORD-1001?` to `POST /api/v1/atp/v3/chats/{chat_id}/messages` with `X-Envai-Contract-Version: 3`.
3. Read the chat's SSE stream. The real orchestrator delegates to a real child agent, which requests `lookup_order` through the client-tool broker.
4. Fetch public JWKS, verify the Ed25519 signature, call the application's read-only order handler, and post its serialized output using the generated broker `call_id`.
5. Check that the child and parent finish, and that the parent answers `Order ORD-1001 is shipped. Tracking: TRACK-1001.`
6. Reconnect with `?after=0`. Verify that the retained tool request arrives again without running the handler or submitting its successful output twice.
7. Send a second message. The scenario requires the first answer in the real conversation context before returning the tracking number again.
8. Read the controller's report and assert that every step was consumed, no assertion failed, and no provider call remains in flight.

The process exits nonzero on a failed assertion. A successful summary includes `handler_calls: 1`, `replayed_tool_requests: 1`, `consumed_steps: 5`, both real turn IDs, and the final text. The application handler runs in the Node process outside the gateway.

The [client implementation](../../scripts/scenario-testing/example-client.mjs) uses Node's standard HTTP and cryptography APIs, with no package installation. Its tests cover signature tampering, key refresh, fragmented SSE, duplicate delivery, a lost output submission, application errors, event sequence gaps and secret-free summaries. Run those tests without starting containers or calling a provider:

```bash
make test-scenario-example
```

These isolated consumer tests use a small HTTP fixture. `make scenario-example` is the separate integration run against the actual scenario stack.

## Connect your own consumer

Keep your existing ATP v3 transport and tool registration flow. Switch its API origin and API key to the fixture's `gateway_url` and `api_key`; configure signature verification with the fixture's `jwks_url`. Use `control_plane_url` for ordinary control-plane calls such as creating another chat. The local deployment uses separate ports where a hosted deployment normally uses one service origin.

Every ATP call still uses the canonical `/api/v1/atp/v3/` path and contract header. Do not add a scenario header or scenario token to your application's ATP requests. The controller credential belongs only to the test harness that loads and inspects scenarios.

The example separates the consumer from the local controller. You can import `createConsumer` and substitute your own dispatcher:

```javascript
import { createConsumer } from './scripts/scenario-testing/example-client.mjs';

const consumer = createConsumer({
  apiUrl: process.env.ENVAI_API_URL,
  apiKey: process.env.ENVAI_API_KEY,
  chatId: process.env.ENVAI_CHAT_ID,
  jwksUrl: process.env.ENVAI_JWKS_URL,
  signal: AbortSignal.timeout(60_000),
  dispatch: async (name, args) => {
    if (name !== 'lookup_order') throw new Error('Unsupported tool');
    return orders.findById(args.order_id);
  },
});

const turnId = await consumer.sendMessage('Where is order ORD-1001?');
await consumer.streamUntil({
  until: event => event.turn_id === turnId
    && ['turn.completed', 'turn.failed', 'turn.cancelled'].includes(event.type),
});
```

Here `orders` is your application's order repository. Start with a read-only fixture repository. A scripted tool call still reaches your real dispatcher, so connecting a payment, email or deletion handler can have real side effects. Keep those handlers disabled or redirect them to an isolated test backend. Authenticate your own app user and enforce record-level access in the dispatcher; a valid Envai signature does not replace your application's authorization checks.

The dispatcher receives verified arguments and returns a JSON-serializable value. The consumer serializes that value into the string `output` required by `/tool-output`. A handler failure returns an `is_error: true` result without exposing the original exception. Signature failures stop before dispatch. The signing contract and agent authorization rules are described in [Client tools](client-tools.md).

## Write a scenario

Scenario files accept JSON or YAML with `version: 1`. [order-lookup.json](../../examples/scenarios/order-lookup.json) is a complete two-turn example. [barrier.yaml](../../examples/scenarios/barrier.yaml) and [provider-error.yaml](../../examples/scenarios/provider-error.yaml) are smaller examples for timing and failure handling.

- Each `turns` entry has the exact input `message` and one or more `lanes`.
- A lane has an `id`, a `purpose`, and ordered `steps`. Supported purposes are `orchestrator`, `subagent`, `title` and `compaction`.
- Each turn requires exactly one orchestrator lane. Optional `agent` matches an exact agent definition name and optional `prompt` matches the exact initial task prompt. The runtime binds a matching lane to the real agent instance.
- Use distinct exact prompts for concurrent children with the same agent name. Ambiguous overlapping lane selectors are rejected. Do not route children by whichever provider call happens to arrive first.
- `expect.model` requires an exact model ID. `expect.tools` requires an exact unordered set of available tool names. An empty list expects no tools; omitting the field leaves the tool set unchecked.
- `expect.messages` matches an ordered subsequence of actual provider input. Each entry has at least one matcher: `role`, `tool_call_id`, `equals` or `contains`. `equals` and `contains` check message text and cannot be combined in one entry.
- `chunks` supplies text deltas. `tool_calls` supplies provider tool calls with an `id`, `name` and object-valued `arguments`.
- `delay_ms` waits after each text chunk, or once for a step without chunks. Its range is 0 to 60,000 milliseconds.
- `wait_for` names a barrier that blocks the step after its chunks and delays, before returning tool calls or an error.
- `error` supplies a provider failure with an HTTP `status` from 400 through 599 and a `message`. The runtime handles that provider failure and produces the corresponding lifecycle outcome.

The `lookup-order` ID in the sample is the scripted provider call ID. It identifies the tool result in the child's next provider input. The signed stream request has a separate generated `tc_...` broker ID. Always submit the stream's `call_id` to `/tool-output`.

The sample's next child step requires the exact JSON string produced by the order handler. A missing, different or failed application result cannot silently advance into the success response. Parent steps likewise inspect the real child result. Unexpected turns, lanes, extra provider calls and unmet input assertions fail the scenario.

Files must be a single UTF-8 document no larger than 1 MiB. Unknown fields, duplicate keys, YAML aliases, anchors, explicit tags and ambiguous lane selectors are rejected. Keep application data and secrets out of committed scenarios.

## Load JSON or YAML through the controller

`POST /runs` accepts JSON with `run_id`, `project_id`, `api_key_id`, `workspace_id`, `chat_id` and the nested `scenario` object. The main example uses this route.

For a raw scenario file, use `PUT /runs/{run_id}` with the ownership scope in the query string and `Content-Type: application/json` or `application/yaml`. This example reads the controller credential from the private manifest rather than placing it in a shell argument:

```bash
node --input-type=module <<'JS'
import { readFile } from 'node:fs/promises';
import { loadFixtures } from './scripts/scenario-testing/example.mjs';

const fixture = await loadFixtures('scenario-fixtures.json');
const url = new URL('/runs/barrier-check', fixture.controller_url);
for (const key of ['project_id', 'api_key_id', 'workspace_id', 'chat_id']) {
  url.searchParams.set(key, fixture[key]);
}
const response = await fetch(url, {
  method: 'PUT',
  redirect: 'error',
  headers: {
    Authorization: `Bearer ${fixture.controller_token}`,
    'Content-Type': 'application/yaml',
  },
  body: await readFile('examples/scenarios/barrier.yaml', 'utf8'),
});
if (!response.ok) throw new Error(`Scenario load failed: HTTP ${response.status}`);
console.log(await response.json());
JS
```

Use a fresh stack or delete the previous inactive run before assigning another run to the same chat. Deleting a run removes its script and report; it does not erase chat context or database records.

Send `Wait at the delivery barrier.` through your ordinary ATP consumer and keep its SSE stream open. In another terminal, inspect and release the barrier:

```bash
node --input-type=module <<'JS'
import { createScenarioController, loadFixtures } from './scripts/scenario-testing/example.mjs';

const fixture = await loadFixtures('scenario-fixtures.json');
const controller = createScenarioController({ fixture });
console.log(await controller('/runs/barrier-check'));
await controller('/runs/barrier-check/barriers/continue/release', { method: 'POST' });
JS
```

To test cancellation, call the normal `POST /api/v1/atp/v3/chats/{chat_id}/cancel` while the barrier is blocked, or use `consumer.cancel()`. Expect the real `turn.cancelled` lifecycle event. Do not simulate cancellation by closing the event stream; disconnecting SSE does not cancel a turn.

The controller supports:

- `GET /runs/{run_id}` for status, consumed and pending steps, in-flight calls, bound agent instances, failures and released barriers
- `POST /runs/{run_id}/barriers/{name}/release` to unblock a named barrier
- `DELETE /runs/{run_id}` to remove an inactive run; active runs are refused

Reports describe provider-script progress, not the ATP turn lifecycle. Use the stream's terminal event to determine whether a turn completed, failed or was cancelled. Cancellation can leave pending steps in the report; after the turn stops, delete the inactive run before registering a replacement.

Every controller request requires its own Bearer credential. Keep the listener on loopback and do not expose it through a public reverse proxy. Controller routes are absent from the normal gateway binary and public API contract.

## Stop or reset

Stop the scenario containers while retaining their disposable database and credentials:

```bash
make scenario-down
```

For a clean repeat of the example, remove only the scenario stack's volumes, replace the exported credential file, then start again:

```bash
make scenario-reset
rm -f scenario-fixtures.json
make scenario-up
make scenario-export
make scenario-example
```

`scenario-reset` is destructive for the scenario stack. It removes the fixture database, signing material and saved chat state. It does not reset the regular development stack. A new stack requires a fresh manifest; the old API key and controller token no longer apply.

## Boundaries

The scenario gateway shares the production router, auth, PostgreSQL stores, tool registry and signing broker, orchestration and child loops, context persistence, completion recording and usage journal. Scripted provider calls replace model inference. They do not establish model quality or verify a live provider's billing.

SSE replay is bounded and held in memory. It does not survive gateway restart or chat eviction. The consumer's executed-call cache is also process-local. The example proves reconnect deduplication within one process, not durable exactly-once application side effects. A production application should persist its own idempotency records before executing mutating tools, and use the documented restore flow when replay has a gap.

The reference consumer retains received events to make test assertions. For a long-running application, replace that test history with your application's bounded or persisted event storage.

Approvals remain capability-gated. The scenario gateway does not manufacture successful approvals or unlock unsupported endpoints. Query `/api/v1/atp/v3/capabilities` and test only the features the server advertises.

Managed wiki work, image generation, chat attachment conversion and Fly.io Sprites are outside this local fixture. Those systems require their own integration tests. No live model, image, wiki or Sprite credential is required by this example.
