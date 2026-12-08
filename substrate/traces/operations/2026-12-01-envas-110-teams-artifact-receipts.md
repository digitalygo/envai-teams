---
status: completed
created_at: 2026-12-01
files_edited:
  - apps/execution-plane/internal/fakesystem
  - apps/execution-plane/internal/vfsguard
  - apps/execution-plane/internal/wiki/filesystem.go
  - apps/execution-plane/internal/orchestrator
  - apps/execution-plane/internal/chat/artifact_mutation_chat_test.go
  - apps/execution-plane/internal/gateway/capabilities.go
  - packages/contracts/events.json
  - docs/guides/agent-artifacts.md
rationale: Use committed fake filesystem receipts for ordinary artifact lifecycle events and require file-only removal for agent deletion.
supporting_docs:
  - '2026-12-01-envas-110-delegation-and-artifact-blocker.md'
  - '../../../docs/guides/agent-artifacts.md'
  - '../../../docs/agent-team-protocol.md'
  - 'https://github.com/digitalygo/fake-filesystem-for-agents/pull/10'
---

# Teams artifact lifecycle receipts

## Summary of changes

The Teams execution plane consumes committed fake filesystem receipts when an ordinary subagent writes or deletes a file under `/artifact/`. The [previous operation](2026-12-01-envas-110-delegation-and-artifact-blocker.md) remains the immutable record for the staged ENVAS-107 change and the original producer blocker. This continuation uses the receipt and file-only removal contract now available in the reviewed [FFS PR #10](https://github.com/digitalygo/fake-filesystem-for-agents/pull/10).

## Technical reasoning

A pre-write existence check cannot establish which mutation committed when other writers can change the same file. The consumer validates the producer's response for the invoked command and exact workspace path and derives a scoped client ID from the producer's opaque incarnation token. The native delete tool uses only `rm_file` through existing authorization and content guards, never legacy `rm`.

## Impact assessment

A distinct ATP v3 event preserves manual and generated-media payloads and lets older decoders ignore a type they do not recognize. The event follows the originating chat's stream, sequence and replay rules, including detached task projection. Control-plane writers share the workspace but have no chat audience. No feed, deployment pin or SDK changes were added.

## Validation steps

- Targeted regressions exercised the HTTP adapter, permission checks, model loop, live and replayed chat stream, and detached-task projection. Legacy producer responses and the existing manual artifact path were checked separately.
- The native fixture used the unmodified FFS producer at `14247e66288b5265a9f16d8356651b030ac7c3f3` against disposable PostgreSQL and S3 storage. It verified create, overwrite and readback, file-only delete and read failure, and a new identity on recreation. The fixture was removed afterward.
- No commit, pull request, SDK edit, merge or deployment was made for this consumer candidate.
