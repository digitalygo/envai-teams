---
status: completed
created_at: 2026-11-13
files_edited:
  - apps/control-plane/app/Actions/v1/Model/IndexModelAction.php
  - apps/control-plane/app/Http/Requests/v1/ChatAttachment/ResolveChatAttachmentRequest.php
  - apps/control-plane/app/Models/LlmModel.php
  - apps/control-plane/app/Services/ChatAttachments/MessagePreparation.php
  - apps/control-plane/bootstrap/app.php
  - apps/control-plane/substrate/directives/auth/DRC-envai-aaas-auth-and-workspace-isolation.md
  - apps/control-plane/substrate/directives/orchestration/DRC-envai-aaas-team-orchestration.md
  - apps/control-plane/substrate/directives/streaming/DRC-envai-aaas-chat-execution-model.md
  - apps/control-plane/substrate/directives/streaming/DRC-envai-aaas-streaming-interface.md
  - apps/control-plane/tests/Feature/Http/Actions/v1/ChatAttachment/ResolveChatAttachmentActionTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Model/IndexModelActionTest.php
  - apps/control-plane/tests/Unit/Contracts/OpenApiContractTest.php
  - apps/control-plane/tests/Unit/Models/LlmModelTest.php
  - apps/execution-plane/internal/atp/schema_test.go
  - apps/execution-plane/internal/attachments/client.go
  - apps/execution-plane/internal/attachments/client_test.go
  - apps/execution-plane/internal/chat/chat.go
  - apps/execution-plane/internal/chat/delivery.go
  - apps/execution-plane/internal/chat/execution_policy.go
  - apps/execution-plane/internal/chat/manager.go
  - apps/execution-plane/internal/chat/manager_model_selection_test.go
  - apps/execution-plane/internal/chat/model_selection_lifecycle_test.go
  - apps/execution-plane/internal/chat/model_selection_test.go
  - apps/execution-plane/internal/gateway/handlers.go
  - apps/execution-plane/internal/gateway/message_request.go
  - apps/execution-plane/internal/gateway/message_request_test.go
  - apps/execution-plane/internal/gateway/model_selection.go
  - apps/execution-plane/internal/gateway/model_selection_lifecycle_test.go
  - apps/execution-plane/internal/gateway/model_selection_test.go
  - apps/execution-plane/internal/gateway/router.go
  - apps/execution-plane/internal/gateway/router_test.go
  - apps/execution-plane/internal/orchestrator/attachment_context_test.go
  - apps/execution-plane/internal/orchestrator/model_router.go
  - apps/execution-plane/internal/orchestrator/model_router_test.go
  - apps/execution-plane/internal/orchestrator/model_selection_test.go
  - apps/execution-plane/internal/orchestrator/models.go
  - apps/execution-plane/internal/orchestrator/openrouter.go
  - apps/execution-plane/internal/orchestrator/provider_usage.go
  - apps/execution-plane/internal/orchestrator/provider_usage_journal_test.go
  - apps/execution-plane/internal/orchestrator/runtime.go
  - apps/execution-plane/internal/orchestrator/streaming_test.go
  - apps/execution-plane/internal/orchestrator/strict_model.go
  - apps/execution-plane/internal/orchestrator/strict_model_test.go
  - apps/execution-plane/internal/usage/postgres.go
  - apps/execution-plane/internal/usage/recorder.go
  - apps/execution-plane/internal/usage/route_metadata_test.go
  - docs/agent-team-protocol.md
  - docs/openapi.yaml
  - packages/contracts/events.json
  - packages/contracts/openapi.yaml
rationale: Bind an exact orchestrator model to one admitted turn without persistent default changes or duplicate paid work, and separate logical model identity from the execution adapter.
supporting_docs:
  - apps/control-plane/substrate/directives/orchestration/DRC-envai-aaas-team-orchestration.md
  - apps/control-plane/substrate/directives/streaming/DRC-envai-aaas-streaming-interface.md
  - apps/control-plane/substrate/directives/streaming/DRC-envai-aaas-chat-execution-model.md
  - apps/control-plane/substrate/directives/auth/DRC-envai-company-project-tenancy.md
  - apps/control-plane/substrate/directives/billing/DRC-company-credit-and-spend-limits.md
  - docs/agent-team-protocol.md
  - packages/contracts/openapi.yaml
---

# ENVAS-104 per-turn model selection

## Summary of changes

ENVAS-104 adds an optional exact `model` to a chat message and keeps it local to that turn's ordinary orchestrator calls. The runtime uses an internal model router that separates the logical model ID, execution provider and upstream model ID; OpenRouter is the only active adapter.

## Technical reasoning

- An explicit model overrides configuration for one turn and never falls back to another model. Omission retains the existing configured/default behavior. `strict_model` without an explicit model keeps its existing configured-root contract.
- Raw request decoding distinguishes omission from null, wrong types, empty strings and padded strings. Typed errors distinguish unknown, unavailable and incompatible models from catalog failures. Exact native attachment validation checks the selected root rather than a fallback and preserves the existing context-size error.
- The existing durable preparation fingerprint binds the model alongside strict/native execution policy. Matching accepted retries return the original admission before new catalog selection, preserve the original payer, and never append history or repeat paid work. No migration or grant change is needed.
- Provider accounting keeps the selected logical ID, internal upstream route metadata and provider-observed model separate. A missing provider model is not fabricated, and observed costs and unknown outcomes keep their existing meaning.
- Teams exposes its complete provider-backed LLM catalog. `selectable` is technical guidance only. The sibling `1-1-3` catalog is an identifier-format example and a client-owned selection policy, never a Teams allowlist or runtime dependency.

### Restart scope clarification

The first draft incorrectly promised terminal SSE replay after a gateway restart. Quality review identified that the production stream reads a resident in-memory buffer and the immutable completion terminal snapshot is not a replay envelope. The user explicitly approved retaining current behavior after that distinction was explained.

A resident connection-only reconnect can replay retained events and resume a client tool on the pinned model. A restart loses the buffer, never automatically reruns an interrupted paid turn, and leaves outcome retrieval to the existing completion `terminal_snapshot` when journal closure or reconciliation has recorded it. Graceful shutdown emits its interruption while the old process remains alive. Persistent SSE reconstruction, sequence continuity across restart, response reconstruction, native provider adapters and a public provider selector remain excluded. Approval handling remains unsupported and returns `409`; ENVAS-104 does not add that capability.

Artificial test-only restoration of a terminal into a restarted manager's event buffer was removed under this explicitly approved scope clarification. Actual shutdown, terminal identity, context hydration, empty restarted replay, no paid rerun, resident SSE reconnect, client-tool resume and next-turn default assertions remain.

## Impact assessment

The change affects message admission, the internal preparation contract, model compatibility validation, runtime provider dispatch, invocation metadata and LLM catalog guidance. The mirrored OpenAPI files, ATP model descriptions and governing directives are aligned. Project authorization, immutable turn-key attribution, child model inheritance, provider trust policy, pricing, schema ownership, grants and existing image integrations are unchanged.

Publication uses the user-approved topic branch `docs/envas-104-turn-model-contract` and targets `alpha` through a pull request. No deployment or live provider verification is claimed.

## Validation steps

Independent verification used the root Makefile and a private Podman harness with no published ports or paid provider credentials. The harness and reports are ignored local artifacts under `tmp/envas104-preflight/`.

- Full Go suite, including command packages: `go test -race -count=1 -covermode=atomic -coverpkg=./... -coverprofile=/reports/go-approved-scope.coverprofile ./...`, through `make go`: passed.
- `go vet ./...`, through `make go`: passed.
- Focused lifecycle race tests repeated 20 times: passed.
- Focused Pest suites for preparation, model listing, contracts and model metadata: 84 tests and 1768 assertions passed. PostgreSQL 18.6 resolved to the disposable `testing` database; `DB_URL` was unset and cached configuration absent.
- Pint on nine changed PHP files: passed.
- `make test-debug-ui`: 170 tests passed.
- `make test-scenario-example`: 23 tests passed.
- Native directive/frontmatter checks, 49 local links and fragments, Markdown lint with only prose line length disabled, mirrored OpenAPI byte comparison, frozen legacy event contract tests and `git diff --check`: passed.
- Go changed-block executable statement coverage: 286/299, or 95.7 percent. PHP changed instrumented executable lines: 27/27. Conservatively counting all three bootstrap additions excluded by configured coverage as uncovered gives 27/30, or 90 percent. Changed Action and Request suite coverage is 100 percent.
- Final independent quality verdict: `PASS`. Final security verdict: `PASS`. Both reviewed source/test snapshot `ff62793de2d231411dbfc19956e866806105ab7e84a8cf21999a38d2d0593771`, excluding trace artifacts.

One intermediate full-suite run exposed arrival-order sensitivity in the unchanged `TestSuccessiveProjectKeysKeepSharedHistoryAndTurnAttribution`. Its source blob matches the baseline. A clean baseline run passed 200 repetitions, so baseline reproduction is not claimed; the final full suite passed. No unrelated test was modified, removed or skipped.

All task-created test containers, disposable volumes and networks are removed after verification. Unrelated local projects are preserved. No live or paid provider call was made.
