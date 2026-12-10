---
status: completed
created_at: 2026-12-01
updated_at: 2026-12-10
files_edited: [apps/execution-plane/internal/gateway/capabilities.go, apps/execution-plane/internal/gateway/turn_model_override_capabilities_test.go, docs/agent-team-protocol.md, docs/openapi.yaml, packages/contracts/openapi.yaml]
rationale: [Verify the existing project model override with Smidja before widening the inference and consent boundaries]
supporting_docs: [2026-11-13-envas-104-per-turn-model-selection.md, ../../../docs/agent-team-protocol.md, https://developers.openai.com/siwc/token-sharing-open-source, https://openai.com/policies/sign-in-with-chatgpt-terms/]
---

# Smidr project model preflight

## Summary of changes

The local worktrees add project model selection in the Smidr composer and advertise the existing ATP v3 model override in Teams. Smidja records an explicit choice on its turn and sends it to Teams without modifying the Lid. Omitting the choice preserves strict configured model admission. The worktrees are based on Envai Teams `cc1ca7f7384bc7dd86f277d026e9c4f88386491b` and Smidja `29e044603458eb7c5260db269d30ab831126c6cf`.

## Technical reasoning

Teams still accepts the same message request. Capability discovery prevents a Smidja client that sees only an old gateway from offering model selection, but a separate capabilities request does not protect the paid admission during a mixed rollout or rollback. The security gate remains blocked: a legacy replica can ignore the model field and admit the paid request with the configured model. A dedicated ATP admission endpoint, which legacy replicas would reject before admission, is proposed, not approved by this record. The review also found unsanitized observer failure details; the local Smidja change now maps explicit model admission and observer failures to fixed text or known error codes, without changing ordinary turns.

## Impact assessment

No ChatGPT plan or simulator, device consent transport, or `managed_teams` was implemented. The current Smidja manager token and the Teams project key do not identify a person. The proposed binding uses verified first-party Teams user identity and an authenticated local device, without treating either as a substitute for the project key on company-billed calls. OpenAI documents separate onboarding for paid or remotely hosted use; eligibility for this staging environment was not confirmed. No real account, tokens, provider calls, deploy, commits, pushes, CI runs, or releases were performed for this change. Teams release automation can notify Swarm Renovate after publishing; rollout safety must be settled before any push.

## Validation steps

- Teams: ran `./internal/gateway` and `./internal/protocol` tests and vet via root Makefile with Podman. New executable delta coverage was 100%. The contract negotiation checks, OpenAPI mirror comparison, and whitespace check passed.
- Smidja: ran Go tests and vet for `internal/envai`, `internal/manager`, and `internal/managerstate`; focused race tests passed and measured executed Go change blocks were 100% covered. Ran the Node UI, Lid, and Verk checks and the Playwright 1.62.1 sandboxed Chromium smoke with keyboard traversal and a fake upstream. Real screen reader testing remains unverified.
- Both independent judgment reviews passed for the partial delta. The follow-up security review confirmed the observer correction and retained the mixed-replica publication block. The test resources were stopped; local source changes remained in the isolated worktrees at this point.

## Follow-up on 2026-12-01: isolated simulator

The exact project model now has a dedicated ATP route; older gateways reject that route before admitting a turn. A separate, disabled-by-default WebSocket binds synthetic inference to one initiating Smidja connection and one disposable project. A distinct simulator device secret, separate from the project key, is checked before any inference. Teams retains tool authorization, foreground delegation, conversation history, and ordinary project billing. Simulated inference does not incur provider charges. Real Sign in with ChatGPT and native file inputs are not included.

The gateway, chat, protocol, and orchestrator suites passed locally, as did focused Go race checks, vet, and protocol negotiation tests. The independent quality and security reviews passed after regression tests covered both streamed and terminal response bytes in the same budget. No staging, deploy, or real OpenAI account was used. The requested handoff is a draft PR to `alpha` for this change only; the user reserved the combined staging test. The separate project key permissions change is excluded.

## Follow-up on 2026-12-10: local-first operations

Merged `alpha` at `9a4cbab1` into the PR branch, retaining both artifact mutation events and exact-model selection. The approved local-first design supersedes the simulated per-call relay for live use. A client agent owns its inference and history; the server receives explicit operations or sends a foreground assignment to the client that started a project turn. It receives a status receipt, not the generated child text. Project-model calls and permitted metered tools retain their existing accounting. See the [local-first protocol and verification model](../../../docs/guides/local-first-operations.md).

The local two-process manager/gateway harness passed in both directions, including exact-model mismatch and a signed reviewer tool. Go tests, race checks, contract negotiation, OpenAPI mirror and edge redaction checks covered the changes. The test providers, billing and Laravel resources were fixtures. No staging, deployment, release or real account was involved; the operator owns the final account test.
