# Agent image generation and artifacts

Assign `generate_image` or `register_artifact` explicitly through an agent's `tools_enabled`. An explicit false entry in `permissions` denies the tool. Subagents additionally require the parent's permission; these are server tools, not external client tools. Nothing is enabled by changing default model seed data.

## Generate an image

`generate_image` accepts the canonical `model` and `prompt`, plus optional `aspect_ratio`, `resolution`, `format`, `quality`, and `dimensions: {width, height}`. The control plane validates model availability and model-specific capabilities. Provider aliases such as top-level `width`, `height` or `output_format` are not accepted.

Configure the gateway through versioned deployment settings:

| Setting | Default | Meaning |
| --- | --- | --- |
| `IMAGE_GENERATION_CONTROL_URL` | `http://control-plane` in Compose | Trusted control-plane origin |
| `IMAGE_GENERATION_WEBHOOK_URL` | empty, disabled | Public HTTPS URL ending in `/api/v1/atp/v3/image-generations/notifications` |

The callback only acknowledges delivery with HTTP 204 and `Cache-Control: no-store`; it reads no generation payload and performs no state change. The tool polls authenticated status every two seconds with a three-minute bound. This avoids process-local callback registries and works across replicas. A restart still interrupts the active runtime tool; this implementation does not claim durable resumption.

The initiating project key is forwarded in memory only and remains bound to its authenticated project and key. It is not persisted in chat context or completion journals. Internal cron/recovered execution without that credential cannot invoke this bridge and fails closed. A stable hash of project, key, turn, agent instance and provider tool-call ID is the generation idempotency key. A transport failure is not automatically resubmitted as a new operation.

The control plane remains the sole billing and media-lifecycle authority. The tool does not reserve or settle the same image a second time, and does not add its cost to the unrelated LLM usage ledger. Tool cost telemetry is unknown, not a guessed zero. Existing generation status/billing APIs retain the image accounting.

Successful tool history contains only `generation_id`, `status`, and `expires_at`. Each `agent.artifact` event carries `artifact_id`, `name`, `media_type`, `size`, `generation_id` and `expires_at`. Clients use the authenticated generation status endpoint to obtain current signed downloads. No download URL, provider payload or generated binary is written to FFS. Existing immutable two-hour generation expiry and private encrypted storage remain unchanged; expired media cannot be restored by replaying an event.

## Register generic workspace output

Write a file under `/artifact/` using existing workspace tools, then call `register_artifact` with its absolute `path` and optional `name` and `media_type`. The tool verifies that the path exists and is a file, then emits an `agent.artifact` event with the workspace path. It does not copy content or create a database artifact record. The ID is stable for the same project, workspace and path, not a content-version identifier.

The `/artifact` root is scaffolded by the FFS adapter. Generic write permission allows descendants, not replacement of the root. The namespace is separate from managed `/wiki/artifacts`; PR #60 is not required. Existing control-plane workspace authorization and downloads remain authoritative. This namespace is for agent-authored workspace output, not an alternate permanent store for generation-scoped media.

## Automatic artifact lifecycle

Ordinary subagent writes under `/artifact/` remain upserts through the existing `write` tool. When the fake filesystem returns a valid committed mutation receipt for that write, the gateway emits `agent.artifact.mutation` with `artifact_id`, `path` and `operation` (`created` or `updated`). No `register_artifact` call is required for that notification. Generic writes outside `/artifact/`, wiki writes, skill writes and managed wiki mutations do not emit this event.

The orchestrator and authorized subagents use `delete_file(path)` to delete a single workspace file. Under `/artifact/`, it uses only the workspace-scoped fake filesystem's file-only `rm_file` command, checks the deletion receipt, and emits `agent.artifact.mutation`. There is no recursive removal or `rm` fallback. A legacy `delete_artifact: false` permission still denies deletion under `/artifact/`; `delete_file: false` denies all native file deletes. Managed Wiki artifacts are not workspace artifacts and are not deleted by this tool.

The gateway emits only after a successful response with a valid receipt for the invoked command and its exact canonical, workspace-prefixed path. A malformed, mismatched, absent or uncertain receipt produces no event. Older producers can still accept writes, but their missing receipts produce no notifications. They reject `rm_file`, so delete fails without changing the file. The in-memory fallback keeps ordinary writes but supplies no receipts and does not support this delete. A transport or delivery failure can leave the outcome unknown; the gateway does not infer a mutation or retry it automatically.

The gateway hashes the producer's opaque file identity with the authorized project, workspace and canonical path. The resulting `artifact_id` survives overwrite and delete, but recreating the same path produces a new ID. On `created` or `updated`, clients can use `GET /api/v1/workspaces/{workspace_id}/files/download?path=…` to retrieve current bytes under existing authorization. On `deleted`, clients should remove the cached incarnation by ID, not download it. Replay does not make old bytes available at a path. Manual registration keeps its existing path-based ID, which is not the lifecycle identifier. Generated media and managed wiki artifacts keep their separate contracts.

The lifecycle has its own ATP v3 event type so older clients can ignore it without rejecting an added field on `agent.artifact` or mistaking a delete for a publication. It reaches the authorized subscribers of the originating chat and replays under the existing sequence and retention rules. Detached child events are nested in `task.event` and visible with `native-tasks-v1`. No workspace feed, delivery to other chats, or recovery of an unreceived producer receipt is added. Control-plane file requests from humans and project keys can change the same paths, but they are not tied to a chat and do not produce these notifications.

The consumer was developed against [FFS PR #10](https://github.com/digitalygo/fake-filesystem-for-agents/pull/10). Local verification uses the reviewed producer commit; it does not establish a producer release or deployment. Shipping configuration does not pin that commit. Typed SDK support for `agent.artifact.mutation` is not included. `TestArtifactLifecycleAgainstLiveFFSFixture` is opt-in via `ENVAI_FFS_FIXTURE_TEST=1` and `ENVAI_FFS_FIXTURE_URL` pointing to an owned loopback producer fixture. Run it only against disposable PostgreSQL and blob storage; the fixture owner tears both down.

## Limits

No provider call, deployment, model migration, live purchase or production activation is included. Image generation remains disabled in the shipped Compose settings until a reachable webhook URL is deliberately configured. Client rendering, automatic download UI, persistent image tool resumption and internal service authentication for cron are not added by this port.

After acceptance, a polling failure or timeout preserves the generation reference with `pending_or_unknown`; a known terminal failure is `failed`. Clients should query that generation rather than submit a new one. A transport error during the initial POST may have an unknown acceptance outcome and must not be blindly retried as a new tool call. Cancelling a turn stops waiting; it does not cancel an image already accepted by the control plane/provider.
