# ATP contract examples

Illustrative examples for the Agent Team Protocol (ATP) shared contracts in
this package. The authoritative schemas are `events.json` (event envelope and
payloads) and `openapi.yaml` (chat and cron endpoints). The sequences mirror
`docs/agent-team-protocol.md` and the payloads follow the schema sections. All
identifiers use the repository `xxx_<ulid>` convention. The schema declares 30
event types; the current gateway emits and advertises 19 of them.

## Envelope

Every event uses one envelope. `turn_id` is the orchestrator completion id
`cmpl_<ulid>` of the turn the event belongs to and is null only for `ping`.
`agent` is null for `turn.*` events, `approval.response`,
`chat.title.updated` and `chat.cron.wakeup`; it is a non-null agent instance
for `agent.*` and `approval.request` and `approval.expire`. Known payloads
validate strictly; `Usage` accepts extra metric keys and an unknown `type`
validates as a plain envelope.

```json
{
  "v": 2,
  "id": "evt_01j5abcdefghjkmnpqrstvwxyz",
  "seq": 1,
  "ts": "2026-08-17T14:00:00Z",
  "chat_id": "cht_01j5abcdefghjkmnpqrstvwxyz",
  "turn_id": "cmpl_01j5abcdefghjkmnpqrstvwxyz",
  "agent": null,
  "type": "turn.started",
  "data": {
    "turn_id": "cmpl_01j5abcdefghjkmnpqrstvwxyz",
    "input": "Analizza il traffico dell'ultima settimana"
  }
}
```

## Event sequences

Each sequence shows the Server-Sent Events wire format: one `data:` line per
event, as served by `GET /api/v1/chats/{chat_id}/events`. Positive sequence
numbers are monotonic and continuous across turns while the chat runtime stays
resident. `?after=<seq>` replays only the retained in-memory tail; eviction or
restart currently resets the sequence and discards that replay window.

A block is an excerpt of a longer stream unless it opens with `turn.started`
and closes every `agent.started` with `agent.done` before the terminal `turn.*`
event; omitted intermediate events are not shown. The blocks are normative wire
examples and may include declaration-only types such as `agent.plan` and
`agent.reasoning.delta`; the `Emitted` column in the event type index lists
what the current gateway emits.

### Simple turn

```text
data: {"v":2,"id":"evt_01j5abcdefghjkmnpqrstvwxy1","seq":1,"ts":"2026-08-17T14:00:00Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyz","agent":null,"type":"turn.started","data":{"turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyz","input":"Analizza il traffico dell'ultima settimana"}}
data: {"v":2,"id":"evt_01j5abcdefghjkmnpqrstvwxy2","seq":2,"ts":"2026-08-17T14:00:01Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyz","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxyz","name":"orchestrator","role":"orchestrator","parent_id":null},"type":"agent.started","data":{"name":"orchestrator","role":"orchestrator","model":"anthropic/claude-sonnet-4-5","parent_id":null}}
data: {"v":2,"id":"evt_01j5abcdefghjkmnpqrstvwxy3","seq":3,"ts":"2026-08-17T14:00:01Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyz","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxyz","name":"orchestrator","role":"orchestrator","parent_id":null},"type":"agent.plan","data":{"plan":"Delego la raccolta dati al researcher e poi sintetizzo."}}
data: {"v":2,"id":"evt_01j5abcdefghjkmnpqrstvwxy4","seq":4,"ts":"2026-08-17T14:00:02Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyz","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxyz","name":"orchestrator","role":"orchestrator","parent_id":null},"type":"agent.text.delta","data":{"delta":"Ecco l'analisi del traffico:"}}
data: {"v":2,"id":"evt_01j5abcdefghjkmnpqrstvwxy5","seq":5,"ts":"2026-08-17T14:00:03Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyz","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxyz","name":"orchestrator","role":"orchestrator","parent_id":null},"type":"agent.text.done","data":{"text":"Ecco l'analisi del traffico: 12k visitatori, +8% rispetto alla scorsa settimana."}}
data: {"v":2,"id":"evt_01j5abcdefghjkmnpqrstvwxy6","seq":6,"ts":"2026-08-17T14:00:03Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyz","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxyz","name":"orchestrator","role":"orchestrator","parent_id":null},"type":"agent.done","data":{"status":"completed","summary":"Turno completato","usage":{"input_tokens":120,"output_tokens":450,"cost_usd":0.42,"duration_ms":8123,"sprite_ms":0},"duration_ms":8123}}
data: {"v":2,"id":"evt_01j5abcdefghjkmnpqrstvwxy7","seq":7,"ts":"2026-08-17T14:00:03Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyz","agent":null,"type":"turn.completed","data":{"turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyz","usage":{"input_tokens":120,"output_tokens":450,"cost_usd":0.42,"duration_ms":8123,"sprite_ms":0},"cost":0.42,"chat_usage":{"input_tokens":120,"output_tokens":450,"cost_usd":0.42,"duration_ms":8123,"sprite_ms":0},"chat_cost":0.42,"finish_reason":"completed"}}
```

### Chat title update

The first turn generates the title before the first assistant output and emits
`chat.title.updated` only after the write succeeds; an unchanged title emits
nothing. `agent` stays null and `turn_id` is the current turn.

```text
data: {"v":2,"id":"evt_01j5abcdefghjkmnpqrstvwxa1","seq":1,"ts":"2026-08-17T15:00:00Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxa0","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxa2","agent":null,"type":"turn.started","data":{"turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxa2","input":"Analizza il traffico dell'ultima settimana"}}
data: {"v":2,"id":"evt_01j5abcdefghjkmnpqrstvwxa3","seq":2,"ts":"2026-08-17T15:00:01Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxa0","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxa2","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxa4","name":"orchestrator","role":"orchestrator","parent_id":null},"type":"agent.started","data":{"name":"orchestrator","role":"orchestrator","model":"anthropic/claude-sonnet-4-5","parent_id":null}}
data: {"v":2,"id":"evt_01j5abcdefghjkmnpqrstvwxa5","seq":3,"ts":"2026-08-17T15:00:02Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxa0","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxa2","agent":null,"type":"chat.title.updated","data":{"title":"Analisi del traffico settimanale"}}
data: {"v":2,"id":"evt_01j5abcdefghjkmnpqrstvwxa6","seq":4,"ts":"2026-08-17T15:00:02Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxa0","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxa2","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxa4","name":"orchestrator","role":"orchestrator","parent_id":null},"type":"agent.text.delta","data":{"delta":"Ecco l'analisi del traffico:"}}
```

A later rename through the built-in `set_chat_title` tool emits the same event
shape in the same turn.

### Second turn, continuous sequence

The sequence never resets: the next message continues from `seq` 8, and the
terminal event reports both the turn totals and the accumulated chat totals.

```text
data: {"v":2,"id":"evt_01j5abcdefghjkmnpqrstvwxy8","seq":8,"ts":"2026-08-17T14:05:00Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyA","agent":null,"type":"turn.started","data":{"turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyA","input":"E confronta con il mese scorso"}}
data: {"v":2,"id":"evt_01j5abcdefghjkmnpqrstvwxy9","seq":9,"ts":"2026-08-17T14:05:01Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyA","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxyB","name":"orchestrator","role":"orchestrator","parent_id":null},"type":"agent.started","data":{"name":"orchestrator","role":"orchestrator","model":"anthropic/claude-sonnet-4-5","parent_id":null}}
data: {"v":2,"id":"evt_01j5abcdefghjkmnpqrstvwxyA","seq":10,"ts":"2026-08-17T14:05:03Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyA","agent":null,"type":"turn.completed","data":{"turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyA","usage":{"input_tokens":200,"output_tokens":300,"cost_usd":0.5,"duration_ms":12345,"sprite_ms":0},"cost":0.5,"chat_usage":{"input_tokens":320,"output_tokens":750,"cost_usd":0.92,"duration_ms":20468,"sprite_ms":0},"chat_cost":0.92,"finish_reason":"completed"}}
```

### Delegation

```text
data: {"v":2,"id":"evt_01j5abcdefghjkmnpqrstvwxyB","seq":11,"ts":"2026-08-17T14:06:00Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyC","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxyd","name":"orchestrator","role":"orchestrator","parent_id":null},"type":"agent.delegated","data":{"child_instance_id":"ag_01j5abcdefghjkmnpqrstvwxye","child_name":"researcher","mode":"foreground","title":"Raccogli traffico","task":"Raccogli i dati di traffico degli ultimi 7 giorni"}}
data: {"v":2,"id":"evt_01j5abcdefghjkmnpqrstvwxyC","seq":12,"ts":"2026-08-17T14:06:00Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyC","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxye","name":"researcher","role":"member","parent_id":"ag_01j5abcdefghjkmnpqrstvwxyd"},"type":"agent.started","data":{"name":"researcher","role":"member","model":"anthropic/claude-haiku-4-5","parent_id":"ag_01j5abcdefghjkmnpqrstvwxyd"}}
data: {"v":2,"id":"evt_01j5abcdefghjkmnpqrstvwxyD","seq":13,"ts":"2026-08-17T14:06:01Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyC","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxye","name":"researcher","role":"member","parent_id":"ag_01j5abcdefghjkmnpqrstvwxyd"},"type":"agent.reasoning.delta","data":{"delta":"Cerco le fonti sul traffico..."}}
data: {"v":2,"id":"evt_01j5abcdefghjkmnpqrstvwxyE","seq":14,"ts":"2026-08-17T14:06:02Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyC","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxye","name":"researcher","role":"member","parent_id":"ag_01j5abcdefghjkmnpqrstvwxyd"},"type":"agent.tool.start","data":{"call_id":"call_01j5abcdefghjkmnpqrstvwxyz","tool_name":"read_wiki","kind":"knowledge","args":{"page":"traffic"}}}
data: {"v":2,"id":"evt_01j5abcdefghjkmnpqrstvwxyF","seq":15,"ts":"2026-08-17T14:06:03Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyC","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxye","name":"researcher","role":"member","parent_id":"ag_01j5abcdefghjkmnpqrstvwxyd"},"type":"agent.tool.complete","data":{"call_id":"call_01j5abcdefghjkmnpqrstvwxyz","result":"Dati estratti dalla wiki","is_error":false,"usage":{"input_tokens":50,"output_tokens":80,"cost_usd":0.05,"duration_ms":1000,"sprite_ms":0}}}
data: {"v":2,"id":"evt_01j5abcdefghjkmnpqrstvwxyG","seq":16,"ts":"2026-08-17T14:06:04Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyC","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxye","name":"researcher","role":"member","parent_id":"ag_01j5abcdefghjkmnpqrstvwxyd"},"type":"agent.text.delta","data":{"delta":"12k visitatori, +8%."}}
data: {"v":2,"id":"evt_01j5abcdefghjkmnpqrstvwxyH","seq":17,"ts":"2026-08-17T14:06:05Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyC","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxye","name":"researcher","role":"member","parent_id":"ag_01j5abcdefghjkmnpqrstvwxyd"},"type":"agent.done","data":{"status":"completed","summary":"Dati raccolti","usage":{"input_tokens":50,"output_tokens":80,"cost_usd":0.05,"duration_ms":1000,"sprite_ms":0},"duration_ms":1000}}
data: {"v":2,"id":"evt_01j5abcdefghjkmnpqrstvwxyJ","seq":18,"ts":"2026-08-17T14:06:06Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyC","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxyd","name":"orchestrator","role":"orchestrator","parent_id":null},"type":"agent.text.delta","data":{"delta":"Sintesi: 12k visitatori, +8% rispetto alla scorsa settimana."}}
```

### Escalation to approval

This is a normative ATP sequence. Current alpha does not advertise the
`approval` feature, does not list the `approval.*` types in
`capabilities.event_types`, and `POST /api/v1/chats/{chat_id}/approval` returns
`409`.

```text
data: {"v":2,"id":"evt_01j5abcdefghjkmnpqrstvwxyK","seq":19,"ts":"2026-08-17T14:07:00Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyC","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxye","name":"researcher","role":"member","parent_id":"ag_01j5abcdefghjkmnpqrstvwxyd"},"type":"agent.escalate","data":{"escalation_id":"escal_01j5abcdefghjkmnpqrstvwxyz","agent_id":"ag_01j5abcdefghjkmnpqrstvwxye","reason":"La scrittura su wiki richiede approvazione","tool_name":"write_wiki","args":{"page":"traffic"}}}
data: {"v":2,"id":"evt_01j5abcdefghjkmnpqrstvwxyM","seq":20,"ts":"2026-08-17T14:07:00Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyC","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxyd","name":"orchestrator","role":"orchestrator","parent_id":null},"type":"approval.request","data":{"approval_id":"appr_01j5abcdefghjkmnpqrstvwxyz","origin_agent_id":"ag_01j5abcdefghjkmnpqrstvwxye","tool_name":"write_wiki","args":{"page":"traffic"},"reason":"La scrittura su wiki richiede approvazione","deadline":"2026-08-17T14:10:00Z"}}
data: {"v":2,"id":"evt_01j5abcdefghjkmnpqrstvwxyN","seq":21,"ts":"2026-08-17T14:07:30Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyC","agent":null,"type":"approval.response","data":{"approval_id":"appr_01j5abcdefghjkmnpqrstvwxyz","approve":true,"reason":"Ok"}}
data: {"v":2,"id":"evt_01j5abcdefghjkmnpqrstvwxyP","seq":22,"ts":"2026-08-17T14:07:30Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyC","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxyd","name":"orchestrator","role":"orchestrator","parent_id":null},"type":"agent.escalation.result","data":{"escalation_id":"escal_01j5abcdefghjkmnpqrstvwxyz","approve":true,"reason":"Ok"}}
```

### Client tool

```text
data: {"v":2,"id":"evt_01j5abcdefghjkmnpqrstvwxyQ","seq":23,"ts":"2026-08-17T14:08:00Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyC","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxye","name":"researcher","role":"member","parent_id":"ag_01j5abcdefghjkmnpqrstvwxyd"},"type":"agent.tool.request","data":{"call_id":"tc_01j5abcdefghjkmnpqrstvwxyz","tool_name":"lookup_order","kind":"client","args":{"order_id":"ord_123"},"signature":{"alg":"EdDSA","kid":"sig_01j5abcdefghjkmnpqrstvwxyz","sig":"4Z7vK1QpR8wXcB2mN6sT9yDfG0hJqLzMxVbNcAsDfGhJkLzXcVbNmQsWtY"}}}
data: {"v":2,"id":"evt_01j5abcdefghjkmnpqrstvwxyR","seq":24,"ts":"2026-08-17T14:08:05Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyC","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxye","name":"researcher","role":"member","parent_id":"ag_01j5abcdefghjkmnpqrstvwxyd"},"type":"agent.tool.result","data":{"call_id":"tc_01j5abcdefghjkmnpqrstvwxyz","output":"{\"order_id\":\"ord_123\",\"total_cents\":4900}","is_error":false}}
```

The client verifies the EdDSA signature (same Ed25519 key family that signs the api key jwt, `kid`
matching `/.well-known/jwks.json`) over the canonical payload
`call_id + "\n" + tool_name + "\n" + canonical_json(args)` per RFC 8785 before executing, then
posts the output to `POST /api/v1/chats/{chat_id}/tool-output`. If no output arrives within the
tool timeout (default 120 seconds, max 600), the gateway auto-emits the error result instead:

```text
data: {"v":2,"id":"evt_01j5abcdefghjkmnpqrstvwxyS","seq":25,"ts":"2026-08-17T14:10:05Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyC","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxye","name":"researcher","role":"member","parent_id":"ag_01j5abcdefghjkmnpqrstvwxyd"},"type":"agent.tool.result","data":{"call_id":"tc_01j5abcdefghjkmnpqrstvwxy1","output":"{\"code\":\"tool_timeout\",\"message\":\"Client tool output was not received before the deadline\"}","is_error":true}}
```

No `agent.tool.start`/`delta`/`complete` for client tools: the request/result pair is the whole
lifecycle because execution happens outside the platform.

### Scheduled wakeup

A `same_chat` cron wakeup that opens a new turn: `turn.started` carries
`source: "cron"` and lists the prompt as input, the wakeup event follows with
the real target ids, and the turn closes with the usual terminal event. When a
`same_chat` wakeup joins an active turn instead, only the wakeup event is
emitted, with `dispatch_mode: "turn_injected"`, and there is no second
`turn.started`.

```text
data: {"v":2,"id":"evt_01j5abcdefghjkmnpqrstvwxyK","seq":26,"ts":"2026-10-14T09:30:01Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyK","agent":null,"type":"turn.started","data":{"turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyK","input":"Riassumi le novità della wiki di oggi.","source":"cron"}}
data: {"v":2,"id":"evt_01j5abcdefghjkmnpqrstvwxy2","seq":27,"ts":"2026-10-14T09:30:01Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyK","agent":null,"type":"chat.cron.wakeup","data":{"cron_id":"cron_01j5abcdefghjkmnpqrstvwxyz","occurrence_id":"occ_01j5abcdefghjkmnpqrstvwxyz","scheduled_at":"2026-10-14T09:30:00Z","delivered_at":"2026-10-14T09:30:01Z","prompt":"Riassumi le novità della wiki di oggi.","target_mode":"same_chat","dispatch_mode":"turn_started"}}
data: {"v":2,"id":"evt_01j5abcdefghjkmnpqrstvwxyM","seq":28,"ts":"2026-10-14T09:30:02Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyK","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxyN","name":"orchestrator","role":"orchestrator","parent_id":null},"type":"agent.started","data":{"name":"orchestrator","role":"orchestrator","model":"anthropic/claude-sonnet-4-5","parent_id":null}}
data: {"v":2,"id":"evt_01j5abcdefghjkmnpqrstvwxyP","seq":29,"ts":"2026-10-14T09:30:04Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyK","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxyN","name":"orchestrator","role":"orchestrator","parent_id":null},"type":"agent.text.done","data":{"text":"Tre aggiornamenti in wiki e nessuna decisione aperta."}}
data: {"v":2,"id":"evt_01j5abcdefghjkmnpqrstvwxyQ","seq":30,"ts":"2026-10-14T09:30:04Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyK","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxyN","name":"orchestrator","role":"orchestrator","parent_id":null},"type":"agent.done","data":{"status":"completed","summary":"Riassunto wiki","usage":{"input_tokens":420,"output_tokens":180,"cost_usd":0.11,"duration_ms":3100,"sprite_ms":0},"duration_ms":3100}}
data: {"v":2,"id":"evt_01j5abcdefghjkmnpqrstvwxyR","seq":31,"ts":"2026-10-14T09:30:04Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyK","agent":null,"type":"turn.completed","data":{"turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyK","usage":{"input_tokens":420,"output_tokens":180,"cost_usd":0.11,"duration_ms":3100,"sprite_ms":0},"cost":0.11,"chat_usage":{"input_tokens":420,"output_tokens":180,"cost_usd":0.11,"duration_ms":3100,"sprite_ms":0},"chat_cost":0.11,"finish_reason":"completed"}}
```

The injected case joins an already active turn and never opens one:

```text
data: {"v":2,"id":"evt_01j5abcdefghjkmnpqrstvwxyW","seq":42,"ts":"2026-10-14T10:00:01Z","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyX","agent":null,"type":"chat.cron.wakeup","data":{"cron_id":"cron_01j5abcdefghjkmnpqrstvwxyY","occurrence_id":"occ_01j5abcdefghjkmnpqrstvwxyZ","scheduled_at":"2026-10-14T10:00:00Z","delivered_at":"2026-10-14T10:00:01Z","prompt":"Controlla le nuove richieste di approvazione.","target_mode":"same_chat","dispatch_mode":"turn_injected"}}
```

## HTTP requests and responses

The gateway serves under `/api/v1`. The bearer token is the long lived api key
jwt `envai_sk_<ulid><jwt>`.

### Send a message

```bash
curl -X POST http://localhost:8081/api/v1/chats/cht_01j5abcdefghjkmnpqrstvwxyz/messages \
  -H "Authorization: Bearer <jwt>" \
  -H "Content-Type: application/json" \
  -d '{"message":"Analizza il traffico dell''ultima settimana"}'
```

```json
{ "status": "accepted", "turn_id": "cmpl_01j5abcdefghjkmnpqrstvwxyz" }
```

A second message while the first turn is still active answers 409 with
`turn_in_progress`. While the gateway drains for shutdown, the same endpoint
answers `503 server_error` with code `gateway_draining` and no turn starts.

### Stream events

```bash
curl -N "http://localhost:8081/api/v1/chats/cht_01j5abcdefghjkmnpqrstvwxyz/events?after=0" \
  -H "Authorization: Bearer <jwt>" \
  -H "Accept: text/event-stream"
```

Replay retained events with `?after=<seq>`. Positive sequence numbers remain
continuous across turns only while the chat runtime is resident. The default
in-memory window is 10,000 events; eviction or restart discards it and resets
the sequence without an epoch or cursor-expired signal.

### Cancel the active turn

```bash
curl -X POST http://localhost:8081/api/v1/chats/cht_01j5abcdefghjkmnpqrstvwxyz/cancel \
  -H "Authorization: Bearer <jwt>"
```

```json
{ "turn_id": "cmpl_01j5abcdefghjkmnpqrstvwxyz" }
```

When no turn is in progress the request answers 409 with
`no_turn_in_progress`.

### Steer

```bash
curl -X POST http://localhost:8081/api/v1/chats/cht_01j5abcdefghjkmnpqrstvwxyz/steer \
  -H "Authorization: Bearer <jwt>" \
  -H "Content-Type: application/json" \
  -d '{"text":"Preferisci il provider più economico per questo turno","target_agent_id":"ag_01j5abcdefghjkmnpqrstvwxyz"}'
```

```json
{ "turn_id": "cmpl_01j5abcdefghjkmnpqrstvwxyz" }
```

Current alpha records the request and emits `turn.steered`; it does not inject
the text into the running LLM loop and `steer` is not listed in
`capabilities.features`. `target_agent_id` is optional and must be a
well-formed `ag_<ulid>` when present; omitting it or sending `null` targets the
orchestrator and the emitted payload omits the field, while an explicit
malformed or empty value answers `422 validation_error`.

### Fork

Create the destination chat through the control plane first, then fork by
referencing it.

```bash
curl -X POST http://localhost:8081/api/v1/chats/cht_01j5abcdefghjkmnpqrstvwxyz/fork \
  -H "Authorization: Bearer <jwt>" \
  -H "Content-Type: application/json" \
  -d '{"destination_chat_id":"cht_01j5abcdefghjkmnpqrstvwxyZ"}'
```

```json
{
  "source_chat_id": "cht_01j5abcdefghjkmnpqrstvwxyz",
  "destination_chat_id": "cht_01j5abcdefghjkmnpqrstvwxyZ"
}
```

### Restore

Rebuild the orchestrator from client held context: the compacted context
first, followed by orchestrator assistant messages. Restore overwrites the
persisted context of the chat and does not open a turn, so `turn_id` answers
null.

```bash
curl -X POST http://localhost:8081/api/v1/chats/cht_01j5abcdefghjkmnpqrstvwxyz/restore \
  -H "Authorization: Bearer <jwt>" \
  -H "Content-Type: application/json" \
  -d '{"orchestrator_context":[{"kind":"compacted","content":"Compattazione del contesto fino al turno cmpl_01j5abcdefghjkmnpqrstvwxyz."},{"kind":"assistant","turn_id":"cmpl_01j5abcdefghjkmnpqrstvwxyz","content":"Ecco l''analisi del traffico: 12k visitatori, +8% rispetto alla scorsa settimana."}]}'
```

```json
{ "status": "restored", "turn_id": null }
```

### Resolve a client tool output

```bash
curl -X POST http://localhost:8081/api/v1/chats/cht_01j5abcdefghjkmnpqrstvwxyz/tool-output \
  -H "Authorization: Bearer <jwt>" \
  -H "Content-Type: application/json" \
  -d '{"call_id":"tc_01j5abcdefghjkmnpqrstvwxyz","output":"{\"order_id\":\"ord_123\",\"total_cents\":4900}","is_error":false}'
```

Answers `204 No Content`. During the active turn, resolution is at most once by
`call_id`, not transparently retry-safe: a duplicate answers `409`
`tool_already_resolved` and a late output answers `409` `tool_timed_out`. After
the terminal event the broker and tombstones are discarded, so the same id
answers `404`; unknown and cross-chat ids also answer `404` without leaking
existence.

### Register a client tool (control plane)

Client tools are user-scoped: a tool is registered once per user and shared
across all the user's workspaces.

```bash
curl -X POST http://localhost:8111/api/v1/tools \
  -H "Authorization: Bearer <jwt>" \
  -H "Content-Type: application/json" \
  -d '{"name":"lookup_order","kind":"client","description":"Look up an order by id","parameters":{"type":"object","properties":{"order_id":{"type":"string"}},"required":["order_id"]},"timeout_seconds":120}'
```

```json
{
  "data": {
    "id": "twl_01j5abcdefghjkmnpqrstvwxyz",
    "name": "lookup_order",
    "kind": "client",
    "description": "Look up an order by id",
    "parameters": {
      "type": "object",
      "properties": { "order_id": { "type": "string" } },
      "required": ["order_id"]
    },
    "timeout_seconds": 120,
    "created_at": "2026-08-17T14:00:00Z",
    "updated_at": "2026-08-17T14:00:00Z"
  }
}
```

List with `GET /api/v1/tools`, read and update a single tool with
`GET`/`PUT /api/v1/tools/{name}` (only `description`, `parameters` and
`timeout_seconds` are updatable) and remove it with `DELETE` (answers `204`).
The tool is visible to an agent only when its name is in
`agent_definitions.external_tools_enabled` and it is registered by the same
user on the platform; names are unique per user.

### Manage chat crons (control plane)

Crons are workspace-scoped and visible only to their owner. The body of an
update cannot set the workspace, the owner, the origin chat, the team or any
counter, and `repeat_count` cannot drop below `scheduled_count`.

```bash
curl "http://localhost:8111/api/v1/workspaces/wsp_01j5abcdefghjkmnpqrstvwxyz/crons?origin_chat_id=cht_01j5abcdefghjkmnpqrstvwxyz&status=active" \
  -H "Authorization: Bearer <jwt>"
```

```json
{
  "data": [
    {
      "id": "cron_01j5abcdefghjkmnpqrstvwxyz",
      "workspace_id": "wsp_01j5abcdefghjkmnpqrstvwxyz",
      "origin_chat_id": "cht_01j5abcdefghjkmnpqrstvwxyz",
      "team_id": "team_01j5abcdefghjkmnpqrstvwxyz",
      "target_mode": "same_chat",
      "prompt": "Riassumi le novità della wiki di oggi.",
      "interval_minutes": 1440,
      "daily_at": null,
      "timezone": null,
      "start_at": null,
      "repeat_count": 7,
      "until": null,
      "status": "active",
      "scheduled_count": 2,
      "delivery_count": 1,
      "next_due_at": "2026-10-15T09:30:00+00:00",
      "max_until": "2026-11-12T09:30:00+00:00",
      "created_at": "2026-10-13T09:30:00+00:00",
      "updated_at": "2026-10-14T09:30:02+00:00"
    }
  ]
}
```

```bash
curl -X PATCH "http://localhost:8111/api/v1/workspaces/wsp_01j5abcdefghjkmnpqrstvwxyz/crons/cron_01j5abcdefghjkmnpqrstvwxyz" \
  -H "Authorization: Bearer <jwt>" \
  -H "Content-Type: application/json" \
  -d '{"prompt":"Riassumi le novità della settimana.","repeat_count":8}'
```

```bash
curl -X DELETE "http://localhost:8111/api/v1/workspaces/wsp_01j5abcdefghjkmnpqrstvwxyz/crons/cron_01j5abcdefghjkmnpqrstvwxyz" \
  -H "Authorization: Bearer <jwt>"
```

The delete answers `204` and fences the occurrences not yet admitted; it never
cancels a turn already admitted, which stays under the chat cancel API. The
private delivery and admission routes (`/internal/v1/crons/*`) are not part of
this contract and the edge answers `404` on `/internal*`.

### Capabilities

```bash
curl http://localhost:8081/api/v1/capabilities \
  -H "Authorization: Bearer <jwt>"
```

```json
{
  "protocol_version": 2,
  "families": ["turn", "agent", "chat"],
  "event_types": [
    "ping",
    "turn.started",
    "chat.title.updated",
    "chat.cron.wakeup",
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
  "features": ["replay", "fork", "restore", "ping", "background_delegation", "client_tools", "chat_title", "cron"]
}
```

The current gateway advertises exactly these 19 event types and eight
features; the approval family and the declaration-only agent types are not
advertised.

## Event type index

The schema declares 30 event types; the `Emitted` column shows the 19 the
current gateway emits and advertises.

| Family | Type | Key data fields | Emitted |
| --- | --- | --- | --- |
| Turn | `turn.started` | `turn_id`, `input`, `source?` | yes |
| Turn | `turn.completed` | `turn_id`, `usage`, `cost`, `chat_usage`, `chat_cost`, `finish_reason` | yes |
| Turn | `turn.cancelled` | `turn_id`, `reason`, `usage`, `cost`, `chat_usage`, `chat_cost` | yes |
| Turn | `turn.failed` | `turn_id`, `code`, `message`, `usage`, `cost`, `chat_usage`, `chat_cost` | yes |
| Turn | `turn.steered` | `turn_id`, `text`, `target_agent_id?` | yes |
| Chat | `chat.title.updated` | `title` | yes |
| Chat | `chat.cron.wakeup` | `cron_id`, `occurrence_id`, `scheduled_at`, `delivered_at`, `prompt`, `target_mode`, `dispatch_mode` | yes |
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
| Agent | `agent.context.compacting` | optional `turn_id`, `reason`, `context_tokens` (pre-compaction estimate), `threshold_tokens`, `window_tokens`, `threshold` | yes |
| Agent | `agent.context.compacted` | `new_context`, optional `turn_id`, `context_tokens` (pre-compaction estimate) | yes |
| Agent | `agent.done` | `status`, `summary`, `usage`, `duration_ms` | yes |
| Agent | `agent.failed` | `code`, `message` | no |
| Approval | `approval.request` | `approval_id`, `origin_agent_id`, `tool_name`, `args`, `reason`, `deadline` | no |
| Approval | `approval.response` | `approval_id`, `approve`, `reason` | no |
| Approval | `approval.expire` | `approval_id` | no |
