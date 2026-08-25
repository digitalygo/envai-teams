# Debug ui migration to the chat-centric api

## Context

- Date: 2026-08-24
- Scope: `debug-ui/index.html` only (git-ignored local debug page)
- Trigger: align the debug ui with API v2.0.0 (`packages/contracts/openapi.yaml`), which removed the run entity

## Changes

- Removed the run lifecycle: `POST /api/v1/runs`, `/runs/{id}/input`, `/runs/{id}/close`, buttons "Open run"/"Close run", state fields `runId`/`runStatus`, and all `run.*` event labels
- Added turn lifecycle: active `turn_id` from the 202 response of `POST /api/v1/chats/{chat_id}/messages`; cleared on terminal events `turn.completed`, `turn.cancelled`, `turn.failed`
- Event stream now attaches per chat: `GET /api/v1/chats/{chat_id}/events?after=<lastSeq>`, connected on chat selection for cross-turn replay, aborted and reset when switching chat or workspace
- New controls: `Cancel turn` (`POST /chats/{id}/cancel`) and `Steer` (`POST /chats/{id}/steer`, body `{text}` reusing the message textarea), both disabled without an active turn
- Event mapping updated to envelope v2 (`{v,id,seq,ts,chat_id,turn_id,agent,type,data}`): `turn.started` user bubble from `data.input`, `turn.failed` error tone with `code`/`message`, `turn.steered` activity entry; usage accounting sources renamed accordingly
- Usage bar relabeled to chat scope with an added chat-lifetime line fed by `chat_usage`/`chat_cost` from terminal events
- Copy switched from run wording to turn/chat wording, English, accessibility attributes preserved

## Verification

- `grep -n "openRun\|closeRun\|runStatus\|runId\|run\.started\|run\.closed\|run\.expired\|run\.failed\|run\.steered\|run\.turn\|/runs" debug-ui/index.html` returns no matches
- Inline script extracted and validated with `node --check`: pass
- Endpoints confirmed against gateway routes in `apps/execution-plane/internal/gateway/router_test.go` and contract paths
- Manual inspection of `sendMessage`, `cancelTurn`, `steerTurn`, `streamEvents`, `addEvent`, `selectChat`, `resetChatState`: behavior matches the spec

## Notes and limitations

- `debug-ui/` is git-ignored, so no commit is possible and no quality-gate diff package applies; verification was done on the working tree
- Client tools (`agent.tool.request` resolution via `/tool-output`) and approvals are stubs server-side (409) and remain out of the ui scope
- Not exercised against a live gateway in this session; runtime smoke test pending

## Outcome

Complete.
