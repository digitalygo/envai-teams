---
status: completed
created_at: 2026-11-13
updated_at: 2026-11-14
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
rationale:
  - Bind an exact orchestrator model to one admitted turn without persistent default changes or duplicate paid work, and separate logical model identity from the execution adapter.
  - Add a canonical model input boundary rule so the four SDK schemas reject the 25 Unicode White_Space code points at the start or end of a model, keeping the server runtime unchanged.
supporting_docs:
  - apps/control-plane/substrate/directives/orchestration/DRC-envai-aaas-team-orchestration.md
  - apps/control-plane/substrate/directives/streaming/DRC-envai-aaas-streaming-interface.md
  - apps/control-plane/substrate/directives/streaming/DRC-envai-aaas-chat-execution-model.md
  - apps/control-plane/substrate/directives/auth/DRC-envai-company-project-tenancy.md
  - apps/control-plane/substrate/directives/billing/DRC-company-credit-and-spend-limits.md
  - docs/agent-team-protocol.md
  - packages/contracts/openapi.yaml
  - https://github.com/digitalygo/envai-teams/commit/f970714c0a358ff94b14f15eabde197c55861e74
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

## Update: 2026-11-14 model input validation follow-up

### Follow-up summary of changes

A minor finding on the model input was corrected in the canonical schema. The `model` property keeps its `string` type, `minLength` and optional omission, and its `not.pattern` now forbids the 25 exact Go Unicode `White_Space` code points at the start or end of the value. The rule is written as a YAML-decoded Unicode positive class, which avoids the Python final line feed behavior and ECMAScript NEL escape differences. The change is limited to `packages/contracts/openapi.yaml`, its byte-identical mirror `docs/openapi.yaml`, and the two test files that assert the rule.

### Follow-up technical reasoning

The server runtime decoder was already correct and is unchanged; only the published schema was looser than the runtime. SDK schema engines would otherwise accept a boundary whitespace value that the server rejects. Null stays invalid on the wire, and nothing coerces, trims, normalizes or case-folds the value. Valid Unicode IDs, interior whitespace and the `FEFF` and `001C` to `001F` code points that Go does not treat as space are unchanged.

The reviewed fix is commit `f970714c0a358ff94b14f15eabde197c55861e74`, which holds only the canonical model validation change. The server working `alpha` branch has since merged unrelated upstream Wiki PR 60 and image PR 61, which are preserved. The SDKs intentionally pin the reviewed model-only commit instead of adopting those unrelated API features. The commit exists locally and its push is pending; it will be an ancestor of public `alpha` before any SDK push, but publication is not claimed yet. The user explicitly approved pushing server `alpha` and the four SDK `feature/user-company-projects` branches, and the current repo-admin team membership and bypass were verified by the leader without any policy change.

### Follow-up impact assessment

Only the contract text and tests change. There is no production runtime change, so executable delta coverage is N/A; `decodeMessageRequest` stays at 100% function coverage and is unmodified. No endpoint, auth, billing, provider, retry, dependency, CI or version change was made, and no deployment, paid or live provider test, or release is claimed.

### Follow-up validation steps

- Server root Makefile with a private Podman PostgreSQL 18 `testing` database, `DB_URL` unset and no cached configuration, after the incoming merges: 25 `OpenApiContractTest` tests with 1586 assertions passed. Pint on one file passed. `go test -race -count=1 ./internal/gateway ./internal/orchestrator` and `go vet` passed.
- Four real schema engines ran 90 cases each and all passed: Python `jsonschema` Draft 2020-12, Node Ajv, PHP Opis and Go `github.com/santhosh-tekuri/jsonschema/v6`.
- The `docs/openapi.yaml` and canonical bytes compare equal.
- Documentation-only record update on 2026-11-14. Checked that the five operation records are the only files written by this step and that the reviewed source files remain identical to the manifest at `/tmp/envai-sdk-model-minor-20261113/review/manifest.json` (50 changed paths across the five repositories; trace records are excluded from the gate).
- Quality judgment `PASS` and security review `PASS` over combined source and test snapshot `cb56581c5f2e5c9f947901e63a56521d126a3bdee4a025afc48339952e902e60` (lexically sorted repository name and path, NUL, bytes, NUL). All 50 paths were read and their diffs matched. Security review found no authentication, payer, provider or retry change and verified the six pinned sources.
- This is local completion of the code task. Commit and push are pending, so green remote CI and remote publication are not claimed. Python 3.11 and 3.12, Go 1.24 and 1.26, other PHP editions, Laravel 11 and 12, and Node 22 were not run locally; the remote CI matrices run after commit and push. `git diff --check` passed in every repository.
- Test resources were limited to task-named isolated Podman PostgreSQL and MySQL containers; `envai-netbird-demo-*` resources were not touched. Cleanup stays pending until the publication tests complete, and the leader owns removal at closure.
