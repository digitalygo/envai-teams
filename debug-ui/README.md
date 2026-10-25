# Debug UI (`debug-ui`)

Single-page local developer diagnostic tool (`debug-ui/index.html` and `debug-ui/server.mjs`) for exercising workspaces, agents, teams, chats, ATP v3 Server-Sent Events (SSE) streams, and manual client-tool resolution without an external client application.

This tool is for local development and contract inspection only. It is not a production frontend or a hosted account portal. For public documentation and contributor workflows, see the [root README](../README.md), the [documentation index](../docs/index.md), [self-hosted getting started](../docs/getting-started/self-hosted.md), the [API reference](../docs/reference/api.md), and [testing](../docs/contributing/testing.md).

## Running locally

`debug-ui` requires Node.js on your `PATH` and uses only built-in Node modules (`node:http`, `node:https`, `node:fs/promises`, `node:url`, `node:test`, `node:vm`). There is no `package.json` and no npm install step.

From `debug-ui/`:

```bash
./run.sh
```

Or directly from the repository root:

```bash
node debug-ui/server.mjs
```

`server.mjs` serves `debug-ui/index.html` on `GET /` and proxies `/api/v1/*` requests to `EDGE_URL`.

### Environment variables

- `HOST` (default `127.0.0.1`): bind address for `server.mjs`. For VPN testing on a developer machine, bind a specific interface address rather than `0.0.0.0` or `::`.
- `PORT` (default `3333`): HTTP port for the local server.
- `EDGE_URL` (default `http://localhost:8111`): upstream origin that receives proxied `/api/v1/*` requests.
- `OPEN_BROWSER` (default `1`, used by `run.sh`): opens the page in a browser on startup when set to `1`; set to `0` for headless runs.

Example binding to a specific VPN interface on port `3333` against an edge proxy on port `8111` without opening a browser:

```bash
export VPN_HOST="192.0.2.10"
HOST="$VPN_HOST" PORT=3333 EDGE_URL="http://$VPN_HOST:8111" OPEN_BROWSER=0 ./debug-ui/run.sh
```

## Authentication and proxy security

- **Manual Bearer token**: the page does not perform automatic login or embed credentials. Paste an Envai Bearer JWT API key (`envai_sk_...`) into the API key field and click **Test**.
- **Browser storage**: the pasted key is stored in browser `localStorage` under `envai-debug-api-key` and sent only to the local `debug-ui` proxy. Do not paste production API keys.
- **Origin-form proxy guard**: `server.mjs` forwards only origin-form request targets starting with `/api/v1/` (rejecting absolute URLs, scheme-relative `//` targets, backslashes, or malformed request targets with `400 Invalid request target`, and returning `404 Not found` for any path other than `/` and `/api/v1/*`). Only `authorization`, `content-type`, `accept`, and `x-envai-contract-version` request headers are forwarded to `EDGE_URL`.

## Manual client-tool workflow

1. Paste a Bearer JWT API key in the top bar and click **Test**.
2. Register a user-scoped client tool in the **Client tools** panel (`POST /api/v1/tools`).
3. Authorize an agent definition to call that tool by including its name in **External tools enabled**.
4. Open a chat and send a message. When an agent invokes the client tool, a pending card appears with the arguments and EdDSA signature metadata.
5. Paste the tool output string into the card and click **Resolve** (`POST /api/v1/atp/v3/chats/{chat_id}/tool-output`).

## ATP contract v3, costs, and chat titles

- **Contract v3 negotiation**: all five ATP operations issued by the page (`messages`, `events`, `cancel`, `steer`, and `tool-output`) call `/api/v1/atp/v3/chats/...` with `X-Envai-Contract-Version: 3`. `server.mjs` forwards the header and the page accepts a successful response only when the response header `X-Envai-Contract-Version` is exactly `3` before decoding JSON or reading SSE frames. Control-plane CRUD calls remain under `/api/v1`.
- **Legacy rejection and unknown costs**: legacy execution mutations fail with `426`, and a finite legacy v2 replay (`X-Envai-Contract-Version: 2`) is never treated as a live stream. Missing, `null`, or non-numeric cost fields render as `Unknown` in turn, chat, and agent summaries, whereas an explicit numeric zero renders as `$0.00`.
- **Chat title updates**: the gateway generates a title on the first turn when none is stored and the orchestrator can rename the chat with `set_chat_title`. Chat list rows and the active panel header display `chat.title` when non-empty (falling back to name and ID while keeping chat IDs visible). Incoming `chat.title.updated` events update the cached chat, header, and list row in place as escaped plain text without losing selection or focus, and stale or duplicate events never roll back a newer title.

## Scheduled wakeups (cron)

A cron wakeup arrives on the same ATP v3 stream in one of two shapes:

- **New turn**: `turn.started` with `source: "cron"` followed by `chat.cron.wakeup` with `dispatch_mode: "turn_started"`.
- **Injected into an active turn**: only `chat.cron.wakeup` with `dispatch_mode: "turn_injected"`, with no second `turn.started`.

`source` is optional, and an absent value means a human message. The page renders no human bubble for `turn.started` with `source: "cron"`, shows one **Cron wakeup** row per `chat.cron.wakeup` occurrence even when replay repeats the event, adds no transcript row for a wakeup payload that misses a required field or carries an unknown `target_mode` or `dispatch_mode`, and ignores cron events that belong to a chat other than the selected one. The **Show cron messages** checkbox hides only the wakeup rows. The `agent.*` and `turn.*` lifecycle events keep their normal form. The page has no create control: schedules are created by the native `cron` tool and managed through the control-plane cron API (`GET`, `PATCH`, and `DELETE` under `/api/v1/workspaces/{workspace_id}/crons`).

To exercise the path without a backend, paste this synthetic snippet in the browser console after the page opens. It feeds the render functions directly, so it bypasses the wire validator and is a DOM render check, not a wire example:

```js
const chatId = 'cht_01J5ABCDEFGHJKMNPQRSTVWXY1';
const turnId = 'cmpl_01J5ABCDEFGHJKMNPQRSTVWXY4';
const root = { instance_id: 'ag_01J5ABCDEFGHJKMNPQRSTVWXY5', name: 'orchestrator', role: 'orchestrator', parent_id: null };
state.selectedChat = { id: chatId, name: 'Chat', team_id: 'team_01J5ABCDEFGHJKMNPQRSTVWXY2' };
state.chats = [state.selectedChat];
renderChatList();
renderTurnControls();
addEvent({ v: 3, id: 'evt_01J5ABCDEFGHJKMNPQRSTVWXY6', seq: 1, ts: '2026-10-14T09:30:01Z', chat_id: chatId, turn_id: turnId, agent: null, type: 'turn.started', data: { turn_id: turnId, input: 'Summarize the wiki updates.', source: 'cron' } });
addEvent({ v: 3, id: 'evt_01J5ABCDEFGHJKMNPQRSTVWXY7', seq: 2, ts: '2026-10-14T09:30:01Z', chat_id: chatId, turn_id: turnId, agent: null, type: 'chat.cron.wakeup', data: { cron_id: 'cron_01J5ABCDEFGHJKMNPQRSTVWXY1', occurrence_id: 'occ_01J5ABCDEFGHJKMNPQRSTVWXY2', scheduled_at: '2026-10-14T09:30:00Z', delivered_at: '2026-10-14T09:30:01Z', prompt: 'Summarize the wiki updates.', target_mode: 'same_chat', dispatch_mode: 'turn_started' } });
addEvent({ v: 3, id: 'evt_01J5ABCDEFGHJKMNPQRSTVWXY8', seq: 3, ts: '2026-10-14T09:30:02Z', chat_id: chatId, turn_id: turnId, agent: root, type: 'agent.started', data: { name: 'orchestrator', role: 'orchestrator', model: 'openrouter/model', parent_id: null } });
```

## Testing and coverage

Run the Node unit test suite (which executes the inline JavaScript from `debug-ui/index.html` inside `node:vm` alongside proxy and `run.sh` tests) from the repository root:

```bash
make test-debug-ui
```

The same suite runs directly with `node --test debug-ui/*.test.mjs`.

Run the end-to-end HTTP contract test through `server.mjs` and the real Go gateway handlers (requires Go matching `apps/execution-plane/go.mod`, uses `debug-ui/gateway-fixture.go` via a temporary `go test -overlay` without modifying the Go module or calling paid providers):

```bash
node debug-ui/gateway-contract.mjs -race
```

Measure executable delta line coverage on `debug-ui/index.html`, `debug-ui/test-harness.mjs`, and `debug-ui/coverage-report.mjs` using V8 coverage artifacts mapped back to `index.html` line numbers and reconciled against `git diff -U0` (default minimum gate `80%`, failing closed on unmapped executable lines):

```bash
NODE_V8_COVERAGE=/tmp/envai-debug-ui-coverage node --test debug-ui/*.test.mjs
node debug-ui/coverage-report.mjs /tmp/envai-debug-ui-coverage --check
```

### Browser console smoke snippet (no backend required)

After starting `node debug-ui/server.mjs` and opening `http://127.0.0.1:3333/`, you can exercise `chat.title.updated` rendering directly in the browser console without an API key or backend. The snippet uses a v3 envelope with valid synthetic IDs and the required `turn_id`. It feeds the page's render functions directly, so it bypasses the wire validator and is a DOM render check, not an SDK or wire example:

```js
state.selectedChat = { id: 'cht_01J5ABCDEFGHJKMNPQRSTVWXY1', name: 'Chat', team_id: 'team_01J5ABCDEFGHJKMNPQRSTVWXY2' };
state.chats = [state.selectedChat];
renderChatList();
renderTurnControls();
addEvent({ v: 3, id: 'evt_01J5ABCDEFGHJKMNPQRSTVWXY3', seq: 1, ts: '2026-10-12T10:00:00Z', chat_id: 'cht_01J5ABCDEFGHJKMNPQRSTVWXY1', turn_id: 'cmpl_01J5ABCDEFGHJKMNPQRSTVWXY4', agent: null, type: 'chat.title.updated', data: { title: 'Updated chat title' } });
```

Full synthetic turn lifecycles (delegation, failed child, server tool error with HTML escaping, signed client-tool request and result, context compaction, and separate turn and chat usage totals) are covered by the existing tests in `debug-ui/*.test.mjs`, which are the maintained source of fixtures.
