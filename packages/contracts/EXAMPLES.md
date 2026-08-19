# ATP contract examples

Illustrative examples for the Agent Team Protocol (ATP) shared contracts in
this package. The authoritative schemas are `events.json` (event envelope and
payloads) and `openapi.yaml` (run endpoints). The sequences mirror
`docs/agent-team-protocol.md` section 16 and the payloads follow sections 4,
7 and 8. All identifiers use the repository `xxx_<ulid>` convention.

## Envelope

Every event uses one envelope. `agent` is null for `run.*` events and for
`approval.response`; it is a non-null agent instance for `agent.*` and
`approval.request`/`approval.expire`.

```json
{
  "v": 1,
  "id": "evt_01j5abcdefghjkmnpqrstvwxyz",
  "seq": 1,
  "ts": "2026-08-17T14:00:00Z",
  "run_id": "run_01j5abcdefghjkmnpqrstvwxyz",
  "agent": null,
  "type": "run.started",
  "data": {
    "workspace_id": "wsp_01j5abcdefghjkmnpqrstvwxyz",
    "team_id": "team_01j5abcdefghjkmnpqrstvwxyz",
    "model": "anthropic/claude-sonnet-4-5"
  }
}
```

## Event sequences

Each sequence shows the Server-Sent Events wire format: one `data:` line per
event, as served by `GET /api/v1/runs/{run_id}/events`.

### Simple turn

```text
data: {"v":1,"id":"evt_01j5abcdefghjkmnpqrstvwxy1","seq":1,"ts":"2026-08-17T14:00:00Z","run_id":"run_01j5abcdefghjkmnpqrstvwxyz","agent":null,"type":"run.started","data":{"workspace_id":"wsp_01j5abcdefghjkmnpqrstvwxyz","team_id":"team_01j5abcdefghjkmnpqrstvwxyz","model":"anthropic/claude-sonnet-4-5"}}
data: {"v":1,"id":"evt_01j5abcdefghjkmnpqrstvwxy2","seq":2,"ts":"2026-08-17T14:00:00Z","run_id":"run_01j5abcdefghjkmnpqrstvwxyz","agent":null,"type":"run.turn.started","data":{"turn_id":"turn_01j5abcdefghjkmnpqrstvwxyz","input":"Analizza il traffico dell'ultima settimana"}}
data: {"v":1,"id":"evt_01j5abcdefghjkmnpqrstvwxy3","seq":3,"ts":"2026-08-17T14:00:01Z","run_id":"run_01j5abcdefghjkmnpqrstvwxyz","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxyz","name":"orchestrator","role":"orchestrator","parent_id":null},"type":"agent.started","data":{"name":"orchestrator","role":"orchestrator","model":"anthropic/claude-sonnet-4-5","parent_id":null}}
data: {"v":1,"id":"evt_01j5abcdefghjkmnpqrstvwxy4","seq":4,"ts":"2026-08-17T14:00:01Z","run_id":"run_01j5abcdefghjkmnpqrstvwxyz","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxyz","name":"orchestrator","role":"orchestrator","parent_id":null},"type":"agent.plan","data":{"plan":"Delego la raccolta dati al researcher e poi sintetizzo."}}
data: {"v":1,"id":"evt_01j5abcdefghjkmnpqrstvwxy5","seq":5,"ts":"2026-08-17T14:00:02Z","run_id":"run_01j5abcdefghjkmnpqrstvwxyz","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxyz","name":"orchestrator","role":"orchestrator","parent_id":null},"type":"agent.text.delta","data":{"delta":"Ecco l'analisi del traffico:"}}
data: {"v":1,"id":"evt_01j5abcdefghjkmnpqrstvwxy6","seq":6,"ts":"2026-08-17T14:00:03Z","run_id":"run_01j5abcdefghjkmnpqrstvwxyz","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxyz","name":"orchestrator","role":"orchestrator","parent_id":null},"type":"agent.text.done","data":{"text":"Ecco l'analisi del traffico: 12k visitatori, +8% rispetto alla scorsa settimana."}}
data: {"v":1,"id":"evt_01j5abcdefghjkmnpqrstvwxy7","seq":7,"ts":"2026-08-17T14:00:03Z","run_id":"run_01j5abcdefghjkmnpqrstvwxyz","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxyz","name":"orchestrator","role":"orchestrator","parent_id":null},"type":"agent.done","data":{"status":"completed","summary":"Turno completato","usage":{"input_tokens":120,"output_tokens":450,"cost_usd":0.42,"duration_ms":8123,"sprite_ms":0},"duration_ms":8123}}
data: {"v":1,"id":"evt_01j5abcdefghjkmnpqrstvwxy8","seq":8,"ts":"2026-08-17T14:00:03Z","run_id":"run_01j5abcdefghjkmnpqrstvwxyz","agent":null,"type":"run.turn.completed","data":{"turn_id":"turn_01j5abcdefghjkmnpqrstvwxyz","usage":{"input_tokens":120,"output_tokens":450,"cost_usd":0.42,"duration_ms":8123,"sprite_ms":0},"cost":0.42,"finish_reason":"completed"}}
```

### Delegation

```text
data: {"v":1,"id":"evt_01j5abcdefghjkmnpqrstvwxy9","seq":9,"ts":"2026-08-17T14:01:00Z","run_id":"run_01j5abcdefghjkmnpqrstvwxyz","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxyz","name":"orchestrator","role":"orchestrator","parent_id":null},"type":"agent.delegated","data":{"child_instance_id":"ag_01j5abcdefghjkmnpqrstvwxya","child_name":"researcher","mode":"foreground","title":"Raccogli traffico","task":"Raccogli i dati di traffico degli ultimi 7 giorni"}}
data: {"v":1,"id":"evt_01j5abcdefghjkmnpqrstvwxya","seq":10,"ts":"2026-08-17T14:01:00Z","run_id":"run_01j5abcdefghjkmnpqrstvwxyz","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxya","name":"researcher","role":"member","parent_id":"ag_01j5abcdefghjkmnpqrstvwxyz"},"type":"agent.started","data":{"name":"researcher","role":"member","model":"anthropic/claude-haiku-4-5","parent_id":"ag_01j5abcdefghjkmnpqrstvwxyz"}}
data: {"v":1,"id":"evt_01j5abcdefghjkmnpqrstvwxyb","seq":11,"ts":"2026-08-17T14:01:01Z","run_id":"run_01j5abcdefghjkmnpqrstvwxyz","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxya","name":"researcher","role":"member","parent_id":"ag_01j5abcdefghjkmnpqrstvwxyz"},"type":"agent.reasoning.delta","data":{"delta":"Cerco le fonti sul traffico..."}}
data: {"v":1,"id":"evt_01j5abcdefghjkmnpqrstvwxyc","seq":12,"ts":"2026-08-17T14:01:02Z","run_id":"run_01j5abcdefghjkmnpqrstvwxyz","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxya","name":"researcher","role":"member","parent_id":"ag_01j5abcdefghjkmnpqrstvwxyz"},"type":"agent.tool.start","data":{"call_id":"call_01j5abcdefghjkmnpqrstvwxyz","tool_name":"read_wiki","kind":"knowledge","args":{"page":"traffic"}}}
data: {"v":1,"id":"evt_01j5abcdefghjkmnpqrstvwxyd","seq":13,"ts":"2026-08-17T14:01:03Z","run_id":"run_01j5abcdefghjkmnpqrstvwxyz","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxya","name":"researcher","role":"member","parent_id":"ag_01j5abcdefghjkmnpqrstvwxyz"},"type":"agent.tool.complete","data":{"call_id":"call_01j5abcdefghjkmnpqrstvwxyz","result":"Dati estratti dalla wiki","is_error":false,"usage":{"input_tokens":50,"output_tokens":80,"cost_usd":0.05,"duration_ms":1000,"sprite_ms":0}}}
data: {"v":1,"id":"evt_01j5abcdefghjkmnpqrstvwxye","seq":14,"ts":"2026-08-17T14:01:04Z","run_id":"run_01j5abcdefghjkmnpqrstvwxyz","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxya","name":"researcher","role":"member","parent_id":"ag_01j5abcdefghjkmnpqrstvwxyz"},"type":"agent.text.delta","data":{"delta":"12k visitatori, +8%."}}
data: {"v":1,"id":"evt_01j5abcdefghjkmnpqrstvwxyf","seq":15,"ts":"2026-08-17T14:01:05Z","run_id":"run_01j5abcdefghjkmnpqrstvwxyz","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxya","name":"researcher","role":"member","parent_id":"ag_01j5abcdefghjkmnpqrstvwxyz"},"type":"agent.done","data":{"status":"completed","summary":"Dati raccolti","usage":{"input_tokens":50,"output_tokens":80,"cost_usd":0.05,"duration_ms":1000,"sprite_ms":0},"duration_ms":1000}}
data: {"v":1,"id":"evt_01j5abcdefghjkmnpqrstvwxyg","seq":16,"ts":"2026-08-17T14:01:06Z","run_id":"run_01j5abcdefghjkmnpqrstvwxyz","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxyz","name":"orchestrator","role":"orchestrator","parent_id":null},"type":"agent.text.delta","data":{"delta":"Sintesi: 12k visitatori, +8% rispetto alla scorsa settimana."}}
```

### Escalation to approval

```text
data: {"v":1,"id":"evt_01j5abcdefghjkmnpqrstvwxyh","seq":17,"ts":"2026-08-17T14:02:00Z","run_id":"run_01j5abcdefghjkmnpqrstvwxyz","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxya","name":"researcher","role":"member","parent_id":"ag_01j5abcdefghjkmnpqrstvwxyz"},"type":"agent.escalate","data":{"escalation_id":"escal_01j5abcdefghjkmnpqrstvwxyz","agent_id":"ag_01j5abcdefghjkmnpqrstvwxya","reason":"La scrittura su wiki richiede approvazione","tool_name":"write_wiki","args":{"page":"traffic"}}}
data: {"v":1,"id":"evt_01j5abcdefghjkmnpqrstvwxyp","seq":18,"ts":"2026-08-17T14:02:00Z","run_id":"run_01j5abcdefghjkmnpqrstvwxyz","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxyz","name":"orchestrator","role":"orchestrator","parent_id":null},"type":"approval.request","data":{"approval_id":"appr_01j5abcdefghjkmnpqrstvwxyz","origin_agent_id":"ag_01j5abcdefghjkmnpqrstvwxya","tool_name":"write_wiki","args":{"page":"traffic"},"reason":"La scrittura su wiki richiede approvazione","deadline":"2026-08-17T14:05:00Z"}}
data: {"v":1,"id":"evt_01j5abcdefghjkmnpqrstvwxyj","seq":19,"ts":"2026-08-17T14:02:30Z","run_id":"run_01j5abcdefghjkmnpqrstvwxyz","agent":null,"type":"approval.response","data":{"approval_id":"appr_01j5abcdefghjkmnpqrstvwxyz","approve":true,"reason":"Ok"}}
data: {"v":1,"id":"evt_01j5abcdefghjkmnpqrstvwxyk","seq":20,"ts":"2026-08-17T14:02:30Z","run_id":"run_01j5abcdefghjkmnpqrstvwxyz","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxyz","name":"orchestrator","role":"orchestrator","parent_id":null},"type":"agent.escalation.result","data":{"escalation_id":"escal_01j5abcdefghjkmnpqrstvwxyz","approve":true,"reason":"Ok"}}
data: {"v":1,"id":"evt_01j5abcdefghjkmnpqrstvwxyq","seq":21,"ts":"2026-08-17T14:02:31Z","run_id":"run_01j5abcdefghjkmnpqrstvwxyz","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxya","name":"researcher","role":"member","parent_id":"ag_01j5abcdefghjkmnpqrstvwxyz"},"type":"agent.tool.start","data":{"call_id":"call_01j5abcdefghjkmnpqrstvwxyt","tool_name":"write_wiki","kind":"knowledge","args":{"page":"traffic","content":"12k visitatori, +8%"}}}
data: {"v":1,"id":"evt_01j5abcdefghjkmnpqrstvwxym","seq":22,"ts":"2026-08-17T14:02:32Z","run_id":"run_01j5abcdefghjkmnpqrstvwxyz","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxya","name":"researcher","role":"member","parent_id":"ag_01j5abcdefghjkmnpqrstvwxyz"},"type":"agent.tool.complete","data":{"call_id":"call_01j5abcdefghjkmnpqrstvwxyt","result":"Pagina aggiornata","is_error":false,"usage":{"input_tokens":30,"output_tokens":60,"cost_usd":0.03,"duration_ms":700,"sprite_ms":0}}}
```

### Client tool

```text
data: {"v":1,"id":"evt_01j5abcdefghjkmnpqrstvwxyn","seq":23,"ts":"2026-08-17T14:03:00Z","run_id":"run_01j5abcdefghjkmnpqrstvwxyz","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxya","name":"researcher","role":"member","parent_id":"ag_01j5abcdefghjkmnpqrstvwxyz"},"type":"agent.tool.request","data":{"call_id":"call_client_01j5abcdefghjkmnpqrst","tool_name":"lookup_order","args":{"order_id":"ord_123"}}}
data: {"v":1,"id":"evt_01j5abcdefghjkmnpqrstvwxyr","seq":24,"ts":"2026-08-17T14:03:05Z","run_id":"run_01j5abcdefghjkmnpqrstvwxyz","agent":{"instance_id":"ag_01j5abcdefghjkmnpqrstvwxya","name":"researcher","role":"member","parent_id":"ag_01j5abcdefghjkmnpqrstvwxyz"},"type":"agent.tool.result","data":{"call_id":"call_client_01j5abcdefghjkmnpqrst","output":"{\"order_id\":\"ord_123\",\"total_cents\":4900}"}}
```

## HTTP requests and responses

The gateway serves under `/api/v1`. The bearer token is the long lived api key
jwt `envai_sk_<ulid><jwt>`.

### Open a session

```bash
curl -X POST http://localhost:8081/api/v1/runs \
  -H "Authorization: Bearer <jwt>" \
  -H "Content-Type: application/json" \
  -d '{"workspace_id":"wsp_01j5abcdefghjkmnpqrstvwxyz","chat_id":"cht_01j5abcdefghjkmnpqrstvwxyz","team_id":"team_01j5abcdefghjkmnpqrstvwxyz"}'
```

```json
{ "run_id": "run_01j5abcdefghjkmnpqrstvwxyz" }
```

### Stream events

```bash
curl -N http://localhost:8081/api/v1/runs/run_01j5abcdefghjkmnpqrstvwxyz/events?after=0 \
  -H "Authorization: Bearer <jwt>" \
  -H "Accept: text/event-stream"
```

### Send input

```bash
curl -X POST http://localhost:8081/api/v1/runs/run_01j5abcdefghjkmnpqrstvwxyz/input \
  -H "Authorization: Bearer <jwt>" \
  -H "Content-Type: application/json" \
  -d '{"message":"Analizza il traffico dell''ultima settimana"}'
```

```json
{ "status": "accepted" }
```

### Resolve a client tool

```bash
curl -X POST http://localhost:8081/api/v1/runs/run_01j5abcdefghjkmnpqrstvwxyz/tool-output \
  -H "Authorization: Bearer <jwt>" \
  -H "Content-Type: application/json" \
  -d '{"call_id":"call_client_01j5abcdefghjkmnpqrst","output":"{\"order_id\":\"ord_123\"}","is_error":false}'
```

```json
{ "status": "accepted" }
```

### Resolve an approval

```bash
curl -X POST http://localhost:8081/api/v1/runs/run_01j5abcdefghjkmnpqrstvwxyz/approval \
  -H "Authorization: Bearer <jwt>" \
  -H "Content-Type: application/json" \
  -d '{"approval_id":"appr_01j5abcdefghjkmnpqrstvwxyz","approve":true,"reason":"Ok"}'
```

```json
{ "status": "accepted" }
```

### Steer

```bash
curl -X POST http://localhost:8081/api/v1/runs/run_01j5abcdefghjkmnpqrstvwxyz/steer \
  -H "Authorization: Bearer <jwt>" \
  -H "Content-Type: application/json" \
  -d '{"text":"Preferisci il provider più economico per questa run","target_agent_id":"ag_01j5abcdefghjkmnpqrstvwxyz"}'
```

```json
{ "status": "accepted" }
```

### Capabilities

```bash
curl http://localhost:8081/api/v1/capabilities \
  -H "Authorization: Bearer <jwt>"
```

```json
{
  "protocol_version": 1,
  "families": ["run", "turn", "agent", "approval"],
  "event_types": ["run.started", "agent.text.delta", "agent.done", "run.turn.completed"],
  "tool_kinds": ["server", "client", "knowledge", "code"],
  "features": ["replay", "restore", "fork", "client_tools", "approval", "compaction", "steer", "ping", "background_delegation"]
}
```

## Event type index

| Family | Type | Key data fields |
| --- | --- | --- |
| Session | `run.started` | `workspace_id`, `team_id`, `model`, `forked_from?` |
| Session | `run.closed` | none |
| Session | `run.expired` | none |
| Session | `run.failed` | `code`, `message` |
| Session | `run.steered` | `text`, `target_agent_id?` |
| Session | `ping` | none |
| Turn | `run.turn.started` | `turn_id`, `input` |
| Turn | `run.turn.completed` | `turn_id`, `usage`, `cost`, `finish_reason` |
| Turn | `run.turn.cancelled` | `turn_id`, `reason`, `usage` |
| Agent | `agent.started` | `name`, `role`, `model`, `parent_id` |
| Agent | `agent.plan` | `plan` |
| Agent | `agent.text.delta` | `delta` |
| Agent | `agent.text.done` | `text` |
| Agent | `agent.reasoning.delta` | `delta` |
| Agent | `agent.reasoning.done` | `text` |
| Agent | `agent.delegated` | `child_instance_id`, `child_name`, `mode`, `title`, `task` |
| Agent | `agent.tool.start` | `call_id`, `tool_name`, `kind`, `args` |
| Agent | `agent.tool.delta` | `call_id`, `delta` |
| Agent | `agent.tool.complete` | `call_id`, `result`, `is_error`, `usage` |
| Agent | `agent.tool.request` | `call_id`, `tool_name`, `args` |
| Agent | `agent.tool.result` | `call_id`, `output` |
| Agent | `agent.escalate` | `escalation_id`, `agent_id`, `reason`, `tool_name`, `args` |
| Agent | `agent.escalation.result` | `escalation_id`, `approve`, `reason` |
| Agent | `agent.artifact` | `artifact_id`, `name`, `media_type`, `size` |
| Agent | `agent.context.compacting` | none |
| Agent | `agent.context.compacted` | `new_context` |
| Agent | `agent.done` | `status`, `summary`, `usage`, `duration_ms` |
| Agent | `agent.failed` | `code`, `message` |
| Approval | `approval.request` | `approval_id`, `origin_agent_id`, `tool_name`, `args`, `reason`, `deadline` |
| Approval | `approval.response` | `approval_id`, `approve`, `reason` |
| Approval | `approval.expire` | `approval_id` |