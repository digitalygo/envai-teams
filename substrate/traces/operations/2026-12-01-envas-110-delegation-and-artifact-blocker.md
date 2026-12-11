---
status: completed
created_at: 2026-12-01
files_edited:
  - apps/control-plane/substrate/directives/orchestration/DRC-envai-aaas-team-orchestration.md
  - apps/execution-plane/internal/chat/delegation_job_test.go
  - apps/execution-plane/internal/chat/native_delivery_test.go
  - apps/execution-plane/internal/chat/strict_model_test.go
  - apps/execution-plane/internal/chat/workspace_fs_test.go
  - apps/execution-plane/internal/gateway/execution_policy_test.go
  - apps/execution-plane/internal/orchestrator/helpers_test.go
  - apps/execution-plane/internal/orchestrator/loop.go
  - apps/execution-plane/internal/orchestrator/openrouter_trusted_providers_e2e_test.go
  - apps/execution-plane/internal/orchestrator/prompts.go
  - apps/execution-plane/internal/orchestrator/prompts_test.go
  - apps/execution-plane/internal/orchestrator/provider_billing_test.go
  - apps/execution-plane/internal/orchestrator/runtime_test.go
  - apps/execution-plane/internal/orchestrator/systemprompts.go
  - docs/concepts/agents-and-teams.md
  - docs/reference/models.md
rationale: Hide unusable delegation in ordinary chats and record the missing filesystem guarantee that blocks artifact lifecycle events.
supporting_docs:
  - '../../../apps/control-plane/substrate/directives/orchestration/DRC-envai-aaas-team-orchestration.md'
  - '../../../docs/concepts/agents-and-teams.md'
  - '../../../docs/guides/agent-artifacts.md'
  - '2026-08-24-envas-14-workspace-files-api.md'
---

# Conditional chat delegation and the artifact lifecycle blocker

## Summary of changes

The ordinary chat root advertises `delegate_task` only when its resolved team contains at least one subagent. Its built-in prompt no longer instructs delegation when the catalog omits the tool. This operation records the completed ENVAS-107 slice; ENVAS-110 remains blocked on the artifact requirements from ENVAS-108 and was not published.

## Technical reasoning

The tool catalog and built-in prompt both use the same subagent roster. An empty roster or a roster with only primary members leaves the other root tools available. This changes neither invocation checks nor the managed wiki runners' separate tool catalogs.

The legacy Fake Filesystem (FFS) `write_file` command with `overwrite: true` creates or replaces a file without returning which happened. The [workspace files operation](2026-08-24-envas-14-workspace-files-api.md#limitations) documents the absence of an atomic update-only command. A concurrent delete can make an overwrite create a file even after an existence check or an exclusive-create conflict. A process-local lock cannot cover other gateway instances and control-plane writers. Ask the FFS owner for a committed create-versus-update result or equivalent conditional mutations, and confirmation that nonrecursive removal refuses directories atomically. No agent delete or partial event contract was added.

## Impact assessment

Ordinary chat teams still resolve from the chat's fixed team, and eligible delegation, child catalogs, and custom prompts are unchanged. The ATP schemas, replay semantics, workspace download paths, manual `agent.artifact` publication, generated media, and managed wiki artifacts are unchanged. Any future artifact lifecycle contract must preserve these existing consumers and use the same project/workspace/path identity for all three operations.

## Validation steps

- Before implementation, loopback OpenRouter wire tests failed because empty and primary-only rosters advertised one `delegate_task` instead of zero. The same cases passed after the fix; the eligible case verified exactly one tool on the initial and continuation root requests and none on the child request.
- The full execution-plane Go race suite passed in a loopback-only namespace via the root Makefile using Go 1.26.10, with 3,796 passing tests and subtests across 39 test-bearing packages and 196 existing opt-in skips. Go coverage blocks covered all 10 changed instrumented lines. Go vet, formatting, diff checks, 170 debug UI tests, and 23 scenario consumer tests passed.
- Independent quality and source security reviews passed the ENVAS-107 delta only. Trivy source secret scanning passed; the dependency vulnerability scan was blocked by the lack of an offline vulnerability database. The CI golangci-lint and Markdownlint binaries were unavailable. No live provider, production data, or cross-runtime FFS run was used.
