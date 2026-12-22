---
type: integration
priority: high
area: infrastructure
---

# Harness boundary for the local image collaudo

## Purpose & context

On 19 November 2026 the user declined Pi modifications during the Envai and Teams image collaudo. This decision withdraws the proposed output-limit repair and its associated harness dependency/publication work, without undoing the accepted application configuration.

## Actors and roles

- The operator owns the harness and can request separate maintenance later.
- Coding assistants preserve the existing Pi configuration and report unavailable tooling rather than silently changing it.

## Implementation requirements

- Do not change Pi model defaults, model assignments, extensions, credentials or MCP dependencies for this collaudo.
- Do not commit, push, merge or deploy the rejected dotfiles repair.
- Remove only the canceled task's prepared changes and restore its exact original configuration, preserving unrelated work.
- Preserve the accepted Envai and Teams configuration, credentials, data and running services.
- A tooling blocker remains a blocker. This rejection neither waives a security finding nor authorizes an alternative model or provider. Pi maintenance is not an application prerequisite; continue authorized application-only work when the existing operational workflow is available.
- The user separately approved outbound connectivity for `control-plane`, `queue-worker` and `scheduler`, plus temporary HTTPS exposing only native image provider callbacks and the signed Envai image callback. Other APIs, console and artifacts remain local/private.
- Preserve native provider authentication, signed callback semantics and internal SDK artifact retrieval. Do not log callback query secrets, credentials, authorization headers or payloads.
- Validate the authorized Contabo bucket without changing its policy, versioning or object lock. Unknown or unsafe storage policy remains an explicit blocker for real media use.
- Complete non-paid readiness and curated model availability before handoff. No automatic paid generation, database reset, product dependency change or Git publication is authorized.

## Edge / failure cases

If canceled changes reached a managed live copy, restore only the verified task-owned difference. Do not perform a global sync, reset unrelated files or claim that the wider collaudo is complete.

## Acceptance criteria

- [ ] The rejected output defaults and added tests are removed from the dotfiles source and the live Pi configuration matches its original state.
- [ ] No harness dependency update, commit, push, merge or deployment of the rejected repair occurs.
- [ ] Accepted application configuration and services remain intact, with outstanding integration limitations reported honestly.
