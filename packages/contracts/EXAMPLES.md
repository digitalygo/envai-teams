# ATP contract examples

Synthetic examples for the Agent Team Protocol v3 (ATP v3) and control-plane contracts in this package. The authoritative schemas are [`events.json`](events.json) (ATP v3 event envelope and payloads), [`events-v2.json`](events-v2.json) (frozen historical ATP v2 schema), [`openapi.yaml`](openapi.yaml) (combined HTTP surface), [`wiki.json`](wiki.json) (Wiki V1 metadata and webhooks), and [`terminal-snapshot.json`](terminal-snapshot.json) (durable completion terminal metadata).

All identifiers in these examples use valid 26-character Crockford base32 ULIDs (`<prefix>_<ulid>`, matching `^[a-z_]+_[0-7][0-9a-hjkmnp-tv-zA-HJKMNP-TV-Z]{25}$`). None of these synthetic payloads represent live provider calls or production credentials.

## 1. Event envelope (`v: 3`)

Every event on `GET /api/v1/atp/v3/chats/{chat_id}/events` (negotiated with `X-Envai-Contract-Version: 3`) uses the ATP v3 envelope:

- `turn_id` is the orchestrator completion ID (`cmpl_<ulid>`) of the turn and is `null` only for `ping`.
- `agent` is `null` for `turn.*` events, `ping`, `approval.response`, and `chat.title.updated`; it is a non-null `Agent` object (`{instance_id, name, role, parent_id}`) for `agent.*`, `approval.request`, and `approval.expire`.
- Known event types validate strictly against [`events.json`](events.json); `Usage` accepts extra metric keys, and an unknown dotted `type` validates as a plain envelope for forward compatibility.

```json
{
  "v": 3,
  "id": "evt_01j5abcdefghjkmnpqrstvwxyz",
  "seq": 1,
  "ts": "2026-10-15T14:00:00Z",
  "chat_id": "cht_01j5abcdefghjkmnpqrstvwxyz",
  "turn_id": "cmpl_01j5abcdefghjkmnpqrstvwxyz",
  "agent": null,
  "type": "turn.started",
  "data": {
    "turn_id": "cmpl_01j5abcdefghjkmnpqrstvwxyz",
    "input": "Summarize last week's traffic report"
  }
}
```

## 2. SSE event sequences

Each sequence below shows the Server-Sent Events wire format (`data: <json>`) served by `GET /api/v1/atp/v3/chats/{chat_id}/events` with `X-Envai-Contract-Version: 3`. Positive `seq` numbers are monotonic and continuous across turns while the chat runtime remains resident in memory (up to 10,000 buffered events before 24-hour idle eviction or gateway restart).

Unless a heading says it is a complete simple turn, the sequences below are excerpts with partial lifecycles: they do not show every `agent.done` or terminal event and are not fixed expected sequences. Signatures, hashes, and identifiers in them are synthetic, and the `sig` values are inert 64-byte base64url strings that do not verify against any live JWKS key.

The schema declares 30 event types, of which the current gateway runtime emits and advertises 18 base types, plus `turn.dictionary.delta` when opt-in PII anonymization is configured. Sequences that include reserved declaration-only types (`agent.plan`, `agent.reasoning.delta`, `agent.escalate`, `approval.*`, `agent.escalation.result`) are explicitly labeled below.

### Complete simple turn (emitted runtime events)

```text
data: {"v":3,"id":"evt_01j5abcdefghjkmnpqrstvwxy1","seq":1,"ts":"2026-10-15T14:00:00Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyz","agent":null,"type":"turn.started","data":{"turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyz","input":"Summarize last week's traffic report"}}
data: {"v":3,"id":"evt_01j5abcdefghjkmnpqrstvwxy2","seq":2,"ts":"2026-10-15T14:00:01Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyz","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxyz","name":"orchestrator","role":"orchestrator","parent_id":null},"type":"agent.started","data":{"name":"orchestrator","role":"orchestrator","model":"anthropic/claude-sonnet-4-5","parent_id":null}}
data: {"v":3,"id":"evt_01j5abcdefghjkmnpqrstvwxy3","seq":3,"ts":"2026-10-15T14:00:02Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyz","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxyz","name":"orchestrator","role":"orchestrator","parent_id":null},"type":"agent.text.delta","data":{"delta":"Traffic summary: 12k visitors, up 8% week over week."}}
data: {"v":3,"id":"evt_01j5abcdefghjkmnpqrstvwxy4","seq":4,"ts":"2026-10-15T14:00:03Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyz","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxyz","name":"orchestrator","role":"orchestrator","parent_id":null},"type":"agent.text.done","data":{"text":"Traffic summary: 12k visitors, up 8% week over week."}}
data: {"v":3,"id":"evt_01j5abcdefghjkmnpqrstvwxy5","seq":5,"ts":"2026-10-15T14:00:03Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyz","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxyz","name":"orchestrator","role":"orchestrator","parent_id":null},"type":"agent.done","data":{"status":"completed","summary":"Traffic summary: 12k visitors, up 8% week over week.","usage":{"input_tokens":120,"output_tokens":45,"cost_usd":0.001035,"duration_ms":2100,"sprite_ms":0,"sprite_ram_gb_ms":0,"tool_calls":0},"duration_ms":2100}}
data: {"v":3,"id":"evt_01j5abcdefghjkmnpqrstvwxy6","seq":6,"ts":"2026-10-15T14:00:03Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyz","agent":null,"type":"turn.completed","data":{"turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyz","usage":{"input_tokens":120,"output_tokens":45,"cost_usd":0.001035,"duration_ms":2100,"sprite_ms":0,"sprite_ram_gb_ms":0,"tool_calls":0,"billing":{"status":"inactive"}},"cost":0.001035,"chat_usage":{"input_tokens":120,"output_tokens":45,"cost_usd":0.001035,"duration_ms":2100,"sprite_ms":0,"sprite_ram_gb_ms":0,"tool_calls":0},"chat_cost":0.001035,"finish_reason":"stop"}}
```

### Terminal `turn.completed` with pending provider cost

In ATP v3, a turn can complete functionally while one or more upstream provider cost observations are still pending. In that state, `cost`, `chat_cost`, and `usage.cost_usd` are `null` (never coerced to `0`), while `usage_cost` carries `status: "pending"`, `totals: null`, and `priced_subtotals` for the known portion. This example copies [`fixtures/atp/wiki-usage-pending.json`](fixtures/atp/wiki-usage-pending.json) byte for byte. Note that the fixture's nested `chat_usage.cost_usd` is `0.001` while the top-level `chat_cost` is `null`. Legacy chat totals are not guaranteed to be `null` in every nested usage object, and the schema allows both, so do not assume a single shape:

```json
{
  "v": 3,
  "id": "evt_01ARZ3NDEKTSV4RRFFQ69G5FA7",
  "seq": 7,
  "ts": "2026-10-12T22:00:00Z",
  "chat_id": "cht_01ARZ3NDEKTSV4RRFFQ69G5FAV",
  "turn_id": "cmpl_01ARZ3NDEKTSV4RRFFQ69G5FAV",
  "agent": null,
  "type": "turn.completed",
  "data": {
    "turn_id": "cmpl_01ARZ3NDEKTSV4RRFFQ69G5FAV",
    "finish_reason": "completed",
    "cost": null,
    "chat_cost": null,
    "billing": {
      "status": "inactive"
    },
    "usage": {
      "input_tokens": 1,
      "output_tokens": 2,
      "cost_usd": null,
      "duration_ms": 10,
      "billing": {
        "status": "inactive"
      },
      "usage_cost": {
        "status": "pending",
        "basis": "mixed",
        "scope_status": "closed",
        "revision": 3,
        "as_of": "2026-10-13T16:00:00Z",
        "invocation_count": 7,
        "pending_invocation_count": 1,
        "totals": null,
        "priced_subtotals": [
          {
            "currency": "USD",
            "amount": "0.01234000"
          }
        ]
      }
    },
    "chat_usage": {
      "input_tokens": 1,
      "output_tokens": 2,
      "cost_usd": 0.001,
      "duration_ms": 10
    },
    "usage_cost": {
      "status": "pending",
      "basis": "mixed",
      "scope_status": "closed",
      "revision": 3,
      "as_of": "2026-10-13T16:00:00Z",
      "invocation_count": 7,
      "pending_invocation_count": 1,
      "totals": null,
      "priced_subtotals": [
        {
          "currency": "USD",
          "amount": "0.01234000"
        }
      ]
    }
  }
}
```

### Chat title update

On the first turn of a chat without a title (or when the orchestrator calls the built-in `set_chat_title` server tool), the gateway persists the normalized title and emits `chat.title.updated` with `agent: null`:

```text
data: {"v":3,"id":"evt_01j5abcdefghjkmnpqrstvwxa1","seq":1,"ts":"2026-10-15T15:00:00Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxa0","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxa2","agent":null,"type":"turn.started","data":{"turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxa2","input":"Summarize last week's traffic report"}}
data: {"v":3,"id":"evt_01j5abcdefghjkmnpqrstvwxa3","seq":2,"ts":"2026-10-15T15:00:01Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxa0","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxa2","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxa4","name":"orchestrator","role":"orchestrator","parent_id":null},"type":"agent.started","data":{"name":"orchestrator","role":"orchestrator","model":"anthropic/claude-sonnet-4-5","parent_id":null}}
data: {"v":3,"id":"evt_01j5abcdefghjkmnpqrstvwxa5","seq":3,"ts":"2026-10-15T15:00:02Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxa0","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxa2","agent":null,"type":"chat.title.updated","data":{"title":"Weekly traffic summary"}}
data: {"v":3,"id":"evt_01j5abcdefghjkmnpqrstvwxa6","seq":4,"ts":"2026-10-15T15:00:02Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxa0","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxa2","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxa4","name":"orchestrator","role":"orchestrator","parent_id":null},"type":"agent.text.delta","data":{"delta":"Here is the weekly traffic breakdown:"}}
```

### Foreground delegation and knowledge tool call

```text
data: {"v":3,"id":"evt_01j5abcdefghjkmnpqrstvwxyb","seq":11,"ts":"2026-10-15T14:06:00Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyc","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxyd","name":"orchestrator","role":"orchestrator","parent_id":null},"type":"agent.delegated","data":{"child_instance_id":"ag_01j5abcdefghjkmnpqrstvwxye","child_name":"researcher","mode":"foreground","title":"Collect traffic metrics","task":"Read the traffic metrics from the workspace wiki"}}
data: {"v":3,"id":"evt_01j5abcdefghjkmnpqrstvwxyc","seq":12,"ts":"2026-10-15T14:06:00Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyc","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxye","name":"researcher","role":"member","parent_id":"ag_01j5abcdefghjkmnpqrstvwxyd"},"type":"agent.started","data":{"name":"researcher","role":"member","model":"anthropic/claude-haiku-4-5","parent_id":"ag_01j5abcdefghjkmnpqrstvwxyd"}}
data: {"v":3,"id":"evt_01j5abcdefghjkmnpqrstvwxye","seq":13,"ts":"2026-10-15T14:06:02Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyc","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxye","name":"researcher","role":"member","parent_id":"ag_01j5abcdefghjkmnpqrstvwxyd"},"type":"agent.tool.start","data":{"call_id":"call_01j5abcdefghjkmnpqrstvwxyz","tool_name":"wiki_read","kind":"knowledge","args":{"path":"/wiki/traffic.md"}}}
data: {"v":3,"id":"evt_01j5abcdefghjkmnpqrstvwxyf","seq":14,"ts":"2026-10-15T14:06:03Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyc","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxye","name":"researcher","role":"member","parent_id":"ag_01j5abcdefghjkmnpqrstvwxyd"},"type":"agent.tool.complete","data":{"call_id":"call_01j5abcdefghjkmnpqrstvwxyz","result":"12k visitors, +8% week over week","is_error":false,"usage":{"input_tokens":50,"output_tokens":80,"cost_usd":0.0004,"duration_ms":1000,"sprite_ms":0}}}
data: {"v":3,"id":"evt_01j5abcdefghjkmnpqrstvwxyg","seq":15,"ts":"2026-10-15T14:06:04Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyc","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxye","name":"researcher","role":"member","parent_id":"ag_01j5abcdefghjkmnpqrstvwxyd"},"type":"agent.text.delta","data":{"delta":"12k visitors, +8%."}}
data: {"v":3,"id":"evt_01j5abcdefghjkmnpqrstvwxyh","seq":16,"ts":"2026-10-15T14:06:05Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyc","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxye","name":"researcher","role":"member","parent_id":"ag_01j5abcdefghjkmnpqrstvwxyd"},"type":"agent.done","data":{"status":"completed","summary":"Collected traffic metrics","usage":{"input_tokens":50,"output_tokens":80,"cost_usd":0.0004,"duration_ms":1000,"sprite_ms":0},"duration_ms":1000}}
data: {"v":3,"id":"evt_01j5abcdefghjkmnpqrstvwxyj","seq":17,"ts":"2026-10-15T14:06:06Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyc","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxyd","name":"orchestrator","role":"orchestrator","parent_id":null},"type":"agent.text.delta","data":{"delta":"Summary: 12k visitors, up 8% compared to last week."}}
```

### Client tool request, resolution, and timeout

```text
data: {"v":3,"id":"evt_01j5abcdefghjkmnpqrstvwxyq","seq":23,"ts":"2026-10-15T14:08:00Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyc","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxye","name":"researcher","role":"member","parent_id":"ag_01j5abcdefghjkmnpqrstvwxyd"},"type":"agent.tool.request","data":{"call_id":"tc_01j5abcdefghjkmnpqrstvwxyz","tool_name":"lookup_order","kind":"client","args":{"order_id":"ord_123"},"signature":{"alg":"EdDSA","kid":"sig_01j5abcdefghjkmnpqrstvwxyz","sig":"AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8gISIjJCUmJygpKissLS4vMDEyMzQ1Njc4OTo7PD0-Pw"}}}
data: {"v":3,"id":"evt_01j5abcdefghjkmnpqrstvwxyr","seq":24,"ts":"2026-10-15T14:08:05Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyc","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxye","name":"researcher","role":"member","parent_id":"ag_01j5abcdefghjkmnpqrstvwxyd"},"type":"agent.tool.result","data":{"call_id":"tc_01j5abcdefghjkmnpqrstvwxyz","output":"{\"order_id\":\"ord_123\",\"total_cents\":4900}","is_error":false}}
```

If no output is submitted to `POST /api/v1/atp/v3/chats/{chat_id}/tool-output` before the tool's `timeout_seconds` deadline (default 120 seconds, maximum 600), the gateway emits an error `agent.tool.result` and resumes the branch:

```text
data: {"v":3,"id":"evt_01j5abcdefghjkmnpqrstvwxys","seq":25,"ts":"2026-10-15T14:10:05Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyc","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxye","name":"researcher","role":"member","parent_id":"ag_01j5abcdefghjkmnpqrstvwxyd"},"type":"agent.tool.result","data":{"call_id":"tc_01j5abcdefghjkmnpqrstvwxy1","output":"{\"code\":\"tool_timeout\",\"message\":\"Client tool output was not received before the deadline\"}","is_error":true}}
```

### Reserved schema-only event examples (not emitted by the current gateway)

The envelopes below illustrate reserved event types declared in [`events.json`](events.json) (`agent.plan`, `agent.reasoning.delta`, `agent.escalate`, `approval.request`, `approval.response`, and `agent.escalation.result`). They are included for schema-validator and parser conformance only: the current gateway does not emit them, does not advertise `approval` in `capabilities.features`, and responds to `POST /api/v1/atp/v3/chats/{chat_id}/approval` with `409 Conflict`.

```text
data: {"v":3,"id":"evt_01j5abcdefghjkmnpqrstvwxyt","seq":26,"ts":"2026-10-15T14:11:00Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyc","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxyd","name":"orchestrator","role":"orchestrator","parent_id":null},"type":"agent.plan","data":{"plan":"Delegate data collection to researcher and synthesize."}}
data: {"v":3,"id":"evt_01j5abcdefghjkmnpqrstvwxyv","seq":27,"ts":"2026-10-15T14:11:01Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyc","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxye","name":"researcher","role":"member","parent_id":"ag_01j5abcdefghjkmnpqrstvwxyd"},"type":"agent.reasoning.delta","data":{"delta":"Checking traffic sources."}}
data: {"v":3,"id":"evt_01j5abcdefghjkmnpqrstvwxyk","seq":28,"ts":"2026-10-15T14:11:02Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyc","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxye","name":"researcher","role":"member","parent_id":"ag_01j5abcdefghjkmnpqrstvwxyd"},"type":"agent.escalate","data":{"escalation_id":"escal_01j5abcdefghjkmnpqrstvwxyz","agent_id":"ag_01j5abcdefghjkmnpqrstvwxye","reason":"Writing to the wiki requires approval","tool_name":"wiki_write","args":{"path":"/wiki/traffic.md"}}}
data: {"v":3,"id":"evt_01j5abcdefghjkmnpqrstvwxym","seq":29,"ts":"2026-10-15T14:11:02Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyc","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxyd","name":"orchestrator","role":"orchestrator","parent_id":null},"type":"approval.request","data":{"approval_id":"appr_01j5abcdefghjkmnpqrstvwxyz","origin_agent_id":"ag_01j5abcdefghjkmnpqrstvwxye","tool_name":"wiki_write","args":{"path":"/wiki/traffic.md"},"reason":"Writing to the wiki requires approval","deadline":"2026-10-15T14:15:00Z"}}
data: {"v":3,"id":"evt_01j5abcdefghjkmnpqrstvwxyn","seq":30,"ts":"2026-10-15T14:11:30Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyc","agent":null,"type":"approval.response","data":{"approval_id":"appr_01j5abcdefghjkmnpqrstvwxyz","approve":true,"reason":"Approved"}}
data: {"v":3,"id":"evt_01j5abcdefghjkmnpqrstvwxyp","seq":31,"ts":"2026-10-15T14:11:30Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyc","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxyd","name":"orchestrator","role":"orchestrator","parent_id":null},"type":"agent.escalation.result","data":{"escalation_id":"escal_01j5abcdefghjkmnpqrstvwxyz","approve":true,"reason":"Approved"}}
```

## 3. HTTP requests and responses (ATP v3)

All canonical execution requests use `/api/v1/atp/v3/...`, send `Authorization: Bearer $ENVAI_API_KEY` (`envai_sk_<ulid><jwt>`) and `X-Envai-Contract-Version: 3`, and verify `X-Envai-Contract-Version: 3` in the response headers.

### Send a message

```bash
curl --fail-with-body -X POST "$BASE_URL/api/v1/atp/v3/chats/cht_01j5abcdefghjkmnpqrstvwxyz/messages" \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H "Content-Type: application/json" \
  -H "X-Envai-Contract-Version: 3" \
  -d '{"message":"Summarize last week'\''s traffic report"}'
```

Response (`202 Accepted` with `X-Envai-Contract-Version: 3`):

```json
{
  "status": "accepted",
  "turn_id": "cmpl_01j5abcdefghjkmnpqrstvwxyz"
}
```

### Send an opted-in message with a seed overlay

Requires the `pii_anonymization` capability. The `dictionary` seed is optional, an empty `{}` is accepted, and a non-empty one without `anonymize: true` fails with `422 invalid_dictionary`.

```bash
curl --fail-with-body -X POST "$BASE_URL/api/v1/atp/v3/chats/cht_01j5abcdefghjkmnpqrstvwxyz/messages" \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H "Content-Type: application/json" \
  -H "X-Envai-Contract-Version: 3" \
  -d '{"message":"Email alice@example.test","anonymize":true,"dictionary":{"[FULLNAME_1]":"Mario Rossi"}}'
```

Response (`202 Accepted`):

```json
{
  "status": "accepted",
  "turn_id": "cmpl_01j5abcdefghjkmnpqrstvwxyz",
  "attachment_ids": [],
  "anonymize": true
}
```

Recover the dictionary after a disconnect with `GET /api/v1/atp/v3/chats/{chat_id}/dictionary` (full map) or `...?turn_id=cmpl_...` (turn delta). See [`fixtures/atp/pii-dictionary-delta.json`](fixtures/atp/pii-dictionary-delta.json), [`fixtures/atp/pii-dictionary-full.json`](fixtures/atp/pii-dictionary-full.json), and [`fixtures/atp/pii-dictionary-turn.json`](fixtures/atp/pii-dictionary-turn.json), and the [PII anonymization guide](../../docs/guides/pii-anonymization.md).

### Stream events

```bash
curl -N "$BASE_URL/api/v1/atp/v3/chats/cht_01j5abcdefghjkmnpqrstvwxyz/events?after=0" \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H "Accept: text/event-stream" \
  -H "X-Envai-Contract-Version: 3"
```

### Cancel the active turn

```bash
curl --fail-with-body -X POST "$BASE_URL/api/v1/atp/v3/chats/cht_01j5abcdefghjkmnpqrstvwxyz/cancel" \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H "X-Envai-Contract-Version: 3"
```

Response (`202 Accepted`):

```json
{
  "status": "accepted",
  "turn_id": "cmpl_01j5abcdefghjkmnpqrstvwxyz"
}
```

### Steer (records `turn.steered` only)

```bash
curl --fail-with-body -X POST "$BASE_URL/api/v1/atp/v3/chats/cht_01j5abcdefghjkmnpqrstvwxyz/steer" \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H "Content-Type: application/json" \
  -H "X-Envai-Contract-Version: 3" \
  -d '{"text":"Focus on organic search traffic","target_agent_id":"ag_01j5abcdefghjkmnpqrstvwxyz"}'
```

Response (`202 Accepted`):

```json
{
  "status": "accepted",
  "turn_id": "cmpl_01j5abcdefghjkmnpqrstvwxyz"
}
```

The current runtime emits `turn.steered` on the stream and returns `202 Accepted`, but does not inject `text` into the running LLM loop and does not advertise `steer` in `capabilities.features`.

### Fork a chat

Create the destination chat on the control plane first (`POST /api/v1/workspaces/{workspace_id}/chats`), then fork into it:

```bash
curl --fail-with-body -X POST "$BASE_URL/api/v1/atp/v3/chats/cht_01j5abcdefghjkmnpqrstvwxyz/fork" \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H "Content-Type: application/json" \
  -H "X-Envai-Contract-Version: 3" \
  -d '{"destination_chat_id":"cht_01j5abcdefghjkmnpqrstvwxy2"}'
```

Response (`200 OK`):

```json
{
  "source_chat_id": "cht_01j5abcdefghjkmnpqrstvwxyz",
  "destination_chat_id": "cht_01j5abcdefghjkmnpqrstvwxy2"
}
```

### Restore a chat from client-held context

```bash
curl --fail-with-body -X POST "$BASE_URL/api/v1/atp/v3/chats/cht_01j5abcdefghjkmnpqrstvwxyz/restore" \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H "Content-Type: application/json" \
  -H "X-Envai-Contract-Version: 3" \
  -d '{"orchestrator_context":[{"kind":"compacted","content":"Compacted summary through turn cmpl_01j5abcdefghjkmnpqrstvwxyz."},{"kind":"assistant","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyz","content":"Traffic summary: 12k visitors, up 8% week over week."}]}'
```

Response (`200 OK`):

```json
{
  "status": "restored",
  "turn_id": null
}
```

### Resolve a client tool call

```bash
curl --fail-with-body -X POST "$BASE_URL/api/v1/atp/v3/chats/cht_01j5abcdefghjkmnpqrstvwxyz/tool-output" \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H "Content-Type: application/json" \
  -H "X-Envai-Contract-Version: 3" \
  -d '{"call_id":"tc_01j5abcdefghjkmnpqrstvwxyz","output":"{\"order_id\":\"ord_123\",\"total_cents\":4900}","is_error":false}'
```

Responds with `204 No Content`. Resolution is single-use per `call_id` during the active turn (`409 tool_already_resolved` on duplicate submission, `409 tool_timed_out` after timeout, and `404 not_found` after the turn finishes).

### Capabilities (`v3`)

```bash
curl --fail-with-body "$BASE_URL/api/v1/atp/v3/capabilities" \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H "X-Envai-Contract-Version: 3"
```

Response (`200 OK` with `X-Envai-Contract-Version: 3`):

```json
{
  "protocol_version": 3,
  "contract_version": 3,
  "supported_contract_versions": [2, 3],
  "legacy_v2_mode": "historical_reads_replay_only",
  "families": ["turn", "agent", "chat"],
  "event_types": [
    "ping",
    "turn.started",
    "chat.title.updated",
    "turn.completed",
    "turn.cancelled",
    "turn.failed",
    "turn.steered",
    "agent.started",
    "agent.text.delta",
    "agent.text.done",
    "agent.delegated",
    "agent.tool.start",
    "agent.tool.complete",
    "agent.tool.request",
    "agent.tool.result",
    "agent.context.compacting",
    "agent.context.compacted",
    "agent.done"
  ],
  "tool_kinds": ["server", "client", "knowledge", "code"],
  "features": [
    "replay",
    "fork",
    "restore",
    "ping",
    "background_delegation",
    "client_tools",
    "chat_title"
  ]
}
```

## 4. Control-plane client tool registration and agent authorization

Register a user-scoped client tool on `POST /api/v1/tools`:

```bash
curl --fail-with-body -X POST "$BASE_URL/api/v1/tools" \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{"name":"lookup_order","kind":"client","description":"Look up an order by ID","parameters":{"type":"object","properties":{"order_id":{"type":"string"}},"required":["order_id"]},"timeout_seconds":120}'
```

Authorize the tool on an agent definition by passing `{ "name": "lookup_order" }` inside `external_tools_enabled` (`POST /api/v1/agents` or `PUT /api/v1/agents/{agent_id}`):

```json
{
  "name": "researcher",
  "system_prompt": "You are a research subagent.",
  "mode": "subagent",
  "external_tools_enabled": [
    {
      "name": "lookup_order"
    }
  ]
}
```

## 5. Repository fixtures

For additional schema-validated examples, inspect the JSON fixtures in [`fixtures/`](fixtures/):

- [`fixtures/atp/wiki-usage-pending.json`](fixtures/atp/wiki-usage-pending.json): ATP v3 `turn.completed` envelope with pending `usage_cost` and `null` legacy USD totals.
- [`fixtures/completion-terminal/completed.json`](fixtures/completion-terminal/completed.json) and [`fixtures/completion-terminal/recovered.json`](fixtures/completion-terminal/recovered.json): synthetic `CompletionTerminalSnapshot` payloads with pending costs.
- [`fixtures/completion-terminal/actual-completed.json`](fixtures/completion-terminal/actual-completed.json) and [`fixtures/completion-terminal/actual-recovered.json`](fixtures/completion-terminal/actual-recovered.json): byte-exact terminal snapshots captured from the execution-plane test suite.
- [`fixtures/control-plane-http/completion-legacy.json`](fixtures/control-plane-http/completion-legacy.json) and [`fixtures/control-plane-http/source-conversion-retry.json`](fixtures/control-plane-http/source-conversion-retry.json): byte-exact control-plane HTTP responses.
- [`fixtures/wiki/`](fixtures/wiki/): `WikiSource`, `WikiOperation`, `Categories`, `CategoryIndex`, `UsageCost`, outgoing webhook event payloads, and the RFC 8032 Ed25519 signature vector [`fixtures/wiki/webhook-signature.json`](fixtures/wiki/webhook-signature.json).

## 6. Event type index

`events.json` declares 30 event types; the `Emitted` column shows the 18 base types emitted and advertised by the current gateway runtime, and `turn.dictionary.delta` is emitted only when PII anonymization is configured.

| Family | Type | Key data fields | Emitted |
| --- | --- | --- | --- |
| Turn | `turn.started` | `turn_id`, `input` | yes |
| Turn | `turn.completed` | `turn_id`, `usage`, `cost`, `chat_usage`, `chat_cost`, `finish_reason`, optional `billing`, `usage_cost` | yes |
| Turn | `turn.cancelled` | `turn_id`, `reason`, `usage`, `cost`, `chat_usage`, `chat_cost`, optional `billing`, `usage_cost` | yes |
| Turn | `turn.failed` | `turn_id`, `code`, `message`, `usage`, `cost`, `chat_usage`, `chat_cost`, optional `billing`, `usage_cost` | yes |
| Turn | `turn.dictionary.delta` | `turn_id`, `dictionary_delta`, `dictionary_revision` | only when PII is configured |
| Turn | `turn.steered` | `turn_id`, `text`, `target_agent_id?` | yes |
| Chat | `chat.title.updated` | `title` | yes |
| System | `ping` | none | yes |
| Agent | `agent.started` | `name`, `role`, `model`, `parent_id` | yes |
| Agent | `agent.plan` | `plan` | no |
| Agent | `agent.text.delta` | `delta` | yes |
| Agent | `agent.text.done` | `text` | yes |
| Agent | `agent.reasoning.delta` | `delta` | no |
| Agent | `agent.reasoning.done` | `text` | no |
| Agent | `agent.delegated` | `child_instance_id`, `child_name`, `mode`, `title`, `task` | yes |
| Agent | `agent.tool.start` | `call_id`, `tool_name`, `kind`, `args` | yes |
| Agent | `agent.tool.delta` | `call_id`, `delta` | no |
| Agent | `agent.tool.complete` | `call_id`, `result`, `is_error`, `usage` | yes |
| Agent | `agent.tool.request` | `call_id`, `tool_name`, `kind`, `args`, `signature` | yes |
| Agent | `agent.tool.result` | `call_id`, `output`, `is_error` | yes |
| Agent | `agent.escalate` | `escalation_id`, `agent_id`, `reason`, `tool_name`, `args` | no |
| Agent | `agent.escalation.result` | `escalation_id`, `approve`, `reason` | no |
| Agent | `agent.artifact` | `artifact_id`, `name`, `media_type`, `size` | no |
| Agent | `agent.context.compacting` | optional `turn_id`, `reason`, `context_tokens`, `threshold_tokens`, `window_tokens`, `threshold` | yes |
| Agent | `agent.context.compacted` | `new_context`, optional `turn_id`, `context_tokens` | yes |
| Agent | `agent.done` | `status`, `summary`, `usage`, `duration_ms` | yes |
| Agent | `agent.failed` | `code`, `message` | no |
| Approval | `approval.request` | `approval_id`, `origin_agent_id`, `tool_name`, `args`, `reason`, `deadline` | no |
| Approval | `approval.response` | `approval_id`, `approve`, `reason` | no |
| Approval | `approval.expire` | `approval_id` | no |
