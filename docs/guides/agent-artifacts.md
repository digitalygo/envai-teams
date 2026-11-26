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

## Limits

No provider call, deployment, model migration, live purchase or production activation is included. Image generation remains disabled in the shipped Compose settings until a reachable webhook URL is deliberately configured. Client rendering, automatic download UI, persistent image tool resumption and internal service authentication for cron are not added by this port.

After acceptance, a polling failure or timeout preserves the generation reference with `pending_or_unknown`; a known terminal failure is `failed`. Clients should query that generation rather than submit a new one. A transport error during the initial POST may have an unknown acceptance outcome and must not be blindly retried as a new tool call. Cancelling a turn stops waiting; it does not cancel an image already accepted by the control plane/provider.
