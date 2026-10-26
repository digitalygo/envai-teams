---
document_type: mycelium-research
status: completed
created_at: 2026-10-25
scope: Read-only assessment of PR 46 against the current project-tenancy branch
current_branch: feature/user-company-projects
current_commit: ea69667f038f6c8863c5e3beb59b23bb29bcc0dd
candidate_branch: feature/chat-cron-scheduling
candidate_commit: a2076c991f6acd0c4e86455da048db5b330eafb7
candidate_merge_base: b590e6b8758b53346d4e0356c384585373b1b8ea
---

# Chat cron PR 46 integration assessment

## Scope

Assess whether [PR 46, scheduled chat wakeups](https://github.com/digitalygo/envai-teams/pull/46), should be merged into the current company-project feature branch. Review GitHub metadata, both source versions, applicable governance, historical test evidence and a Git-only merge simulation. This is an assessment, not implementation or authorization to merge or activate paid work.

No application code, configuration, index, branch, deployment or CI workflow was changed. No test, migration, provider call or runtime probe was executed. The only repository addition is this research document. An existing-source archive outside the repository was used for inspection and removed afterward.

## Executive summary

The feature has product value and substantial reusable implementation, but PR 46 should not be merged unchanged into the current branch. It adds finite agent-created schedules, durable occurrences, bounded delivery retry, active-turn injection and new-chat wakeups. Its implementation predates project tenancy and ATP v3. Its user-owned schema, authorization and execution request fields no longer match the current source. Integrating it needs a dedicated semantic port and fresh integrated verification, not merely resolution of text conflicts.

The recommended decision is to retain and adapt the work in a separate integration topic based on the current project-tenancy branch, rather than expand the current delivery with an unadapted merge. Stabilizing the existing branch's unrelated Console formatting failure first keeps the verification baseline clear.

## What was reviewed

- PR head a2076c991f6acd0c4e86455da048db5b330eafb7, two commits, 147 changed files, 17080 additions and 199 deletions.
- Current published HEAD ea69667f038f6c8863c5e3beb59b23bb29bcc0dd.
- PR cron documentation, schema, tool request/action/policy, Go occurrence and delivery contracts, orchestrator tool dispatch, deployment prerequisites and historical operation record.
- Current tenancy directive and company-access, explicit-team and continuous-history expectations; current identity, turn admission, runtime request, tenancy schema, cleanup and console event parsing.
- Four read-only locator domains and three independent read-only analyses, followed by direct leader source verification. Analyst suggestions were not accepted without distinguishing current baseline limits from actual PR incompatibilities.

## Findings

### The capability is useful and not already present

The native server tool can create, list and cancel finite schedules. A schedule supports minute intervals or daily local-time delivery with timezone/DST handling, a repeat limit or deadline, and an immutable maximum horizon. Occurrences are materialized durably, delivered with leases and bounded retry, and reconciled to avoid starting a second turn for an already admitted occurrence. A wakeup can enter the current turn at a safe loop boundary or create a fresh chat with the origin's explicit team.

Useful parts to retain include the schedule calculations and their boundary tests, occurrence ledger and idempotence, cancellation fences, bounded synthetic inbox, admission reconciliation, content-free tracing, and signed internal delivery. The PR's documented lack of exactly-once LLM execution is explicit rather than concealed.

Evidence: [PR cron guide](https://github.com/digitalygo/envai-teams/blob/a2076c991f6acd0c4e86455da048db5b330eafb7/docs/envai-aaas-cron.md#L10-L58), [historical implementation and verification record](https://github.com/digitalygo/envai-teams/blob/a2076c991f6acd0c4e86455da048db5b330eafb7/substrate/traces/operations/2026-10-14-chat-cron-wakeups.md#L60-L102), and [delivery admission/reconciliation](https://github.com/digitalygo/envai-teams/blob/a2076c991f6acd0c4e86455da048db5b330eafb7/apps/execution-plane/internal/gateway/cron.go#L89-L181).

This is not the hourly model-catalog synchronization job. The current [Laravel schedule](https://github.com/digitalygo/envai-teams/blob/ea69667f038f6c8863c5e3beb59b23bb29bcc0dd/apps/control-plane/routes/console.php#L23-L38) already declares that maintenance command. PR 46 instead lets agents arrange future conversation work. It is not needed for basic chat operation or for configuring the catalog scheduler.

### User ownership is incompatible with the implemented project model

The PR tool action loads workspace, chat, agent and team through user_id and stores that owner on the schedule. Its policy compares cron.user_id with the authenticated User. The request routing contract requires user_id and has no project/key provenance. Current resource ownership is project-based; a project key is not a User and never inherits the creator's authority.

Evidence: [PR tool action](https://github.com/digitalygo/envai-teams/blob/a2076c991f6acd0c4e86455da048db5b330eafb7/apps/control-plane/app/Actions/v1/ChatCron/ToolChatCronAction.php#L37-L61), [PR ownership assignment](https://github.com/digitalygo/envai-teams/blob/a2076c991f6acd0c4e86455da048db5b330eafb7/apps/control-plane/app/Actions/v1/ChatCron/ToolChatCronAction.php#L143-L158), [PR policy](https://github.com/digitalygo/envai-teams/blob/a2076c991f6acd0c4e86455da048db5b330eafb7/apps/control-plane/app/Policies/ChatCronPolicy.php#L12-L30), and [current tenancy authority](../../../apps/control-plane/substrate/directives/auth/DRC-envai-company-project-tenancy.md).

This needs project-scoped authorization, immutable resource ownership and creator-independent behavior across API actions, service calls, factories and tests. Substituting a project identifier into a user-named parameter is insufficient because the existing PR explicitly validates usr_ identifiers and queries old columns.

### The migration is incompatible in both fresh and existing databases

The October 13 PR migration creates foreign keys referencing workspaces(id, user_id), chats(workspace_id, id, user_id) and teams(id, user_id). The current October 20 tenancy migration drops those unique constraints and renames ownership columns to nullable created_by_user_id while establishing project-based constraints.

On a fresh full migration sequence, the earlier cron foreign keys become additional dependents of unique constraints the tenancy migration tries to drop. On an already migrated database, the columns and referenced unique keys expected by the cron migration no longer exist. This is a static schema incompatibility, not a failure reproduced by executing a migration in this assessment.

Evidence: [PR migration](https://github.com/digitalygo/envai-teams/blob/a2076c991f6acd0c4e86455da048db5b330eafb7/apps/control-plane/database/migrations/2026_10_13_000001_create_chat_crons_tables.php#L14-L55) and [current project-tenancy schema change](https://github.com/digitalygo/envai-teams/blob/ea69667f038f6c8863c5e3beb59b23bb29bcc0dd/apps/control-plane/database/migrations/2026_10_20_000001_move_core_resources_to_projects.php#L66-L170).

Adoption therefore needs compatible additive schema and migration ordering, without rewriting current published migrations, backfilling owners or resetting the demo.

### Future paid turns need project-key authority and attribution

The PR's Go ToolRequest and Occurrence carry UserID but no project API-key identifier. Tool dispatch reads st.req.UserID. Current CompletionRequest has ProjectID and APIKeyID, not UserID; current turn admission requires authenticated project/key identity and carries it into AcceptTurn, runtime revalidation, journal and accounting.

Evidence: [PR occurrence contract](https://github.com/digitalygo/envai-teams/blob/a2076c991f6acd0c4e86455da048db5b330eafb7/apps/execution-plane/internal/cron/types.go#L15-L40), [PR tool dispatch](https://github.com/digitalygo/envai-teams/blob/a2076c991f6acd0c4e86455da048db5b330eafb7/apps/execution-plane/internal/orchestrator/cron.go#L301-L324), [current runtime request](https://github.com/digitalygo/envai-teams/blob/ea69667f038f6c8863c5e3beb59b23bb29bcc0dd/apps/execution-plane/internal/orchestrator/runtime.go#L79-L110), and [current turn admission](https://github.com/digitalygo/envai-teams/blob/ea69667f038f6c8863c5e3beb59b23bb29bcc0dd/apps/execution-plane/internal/chat/chat.go#L223-L298).

Required product decisions include which project key authorizes each occurrence, revalidation after revocation, immutable attribution, and the interaction between an occurrence created under key A and an already active turn billed to key B. The PR source does not express the latter distinction. This is an unresolved integration and accounting contract, not evidence of an exploited vulnerability.

Current governance requires project-key authorization for paid work and excludes automatic paid turns from the existing console scope unless separately requested. Evaluating this PR does not itself authorize activation or paid test messages. Keys must not be invented or borrowed from a creator to fill the missing provenance.

### Cancellation and cleanup need a semantic integration

The PR keeps schedule and occurrence prompts and protects chats with RESTRICT guards while schedules or deliveries are active. Current deletion cuts access through tombstones and runs bounded durable content cleanup, including chat contexts and private accepted inputs. That cleanup does not currently know about cron tables because this feature is absent.

Evidence: [PR retention and guards](https://github.com/digitalygo/envai-teams/blob/a2076c991f6acd0c4e86455da048db5b330eafb7/docs/envai-aaas-cron.md#L176-L186), [current cleanup](https://github.com/digitalygo/envai-teams/blob/ea69667f038f6c8863c5e3beb59b23bb29bcc0dd/apps/control-plane/app/Services/Cleanup/WorkspaceContentCleanup.php#L148-L167), and the current tenancy directive's deletion and content-removal requirements.

A port must reconcile cancellation, pending/admitted occurrences, parent deletion and removal of cron prompts/settings with the current cleanup guarantee. The old guard design alone cannot establish that new contract. Removing a person must not delete project-owned schedules or credentials.

### ATP v3 and the modern console must be preserved

PR 46 targets ATP v2 and adds chat.cron.wakeup and source on turn.started. Current canonical events and the console envelope require v3. Protocol documentation, schemas, examples and tests need an additive v3 port; the immutable historical events-v2.json must not be repurposed.

Evidence: [PR protocol version](https://github.com/digitalygo/envai-teams/blob/a2076c991f6acd0c4e86455da048db5b330eafb7/packages/contracts/events.json#L2-L24), [current canonical version](https://github.com/digitalygo/envai-teams/blob/ea69667f038f6c8863c5e3beb59b23bb29bcc0dd/packages/contracts/events.json#L2-L24), and [current console parsing](https://github.com/digitalygo/envai-teams/blob/ea69667f038f6c8863c5e3beb59b23bb29bcc0dd/apps/console/src/lib/test-chat/events.ts#L29-L65).

The modern console already ignores valid unknown v3 event types, so the new event name alone is not a demonstrated fatal parser error. However, it does not retain the optional cron source in the known turn.started schema, and its reducer treats that start as a normal input. PR-specific filtering and presentation exist only in the older debug UI. Console presentation needs separate compatibility work rather than assuming the debug UI change covers it.

The PR's in-memory replay limitation is not classified as a new regression here: current canonical event documentation also bounds replay to the resident runtime. Broader replay expectations should not be used to invent an additional PR-specific blocker.

## Integration size and verification evidence

GitHub reports the PR open, not merged, with conflicts against its Alpha target. A Git-only merge-tree calculation against current HEAD independently found 27 conflicting paths, including routing, bootstrap, core chat/runtime, four governance files, Compose, edge and protocol contracts. No conflicted source was checked out and the index remained empty. Resolving these text conflicts alone would leave the new unconflicted user-owned cron files incompatible.

GitHub shows six historical successful check runs completed on October 14: PHPUnit, Pint, Go tests, golangci-lint, Python and edge integration. No GitHub review is recorded. The PR and its historical operation report coverage and local quality/security verdicts, but those are historical claims, not new measurements against the current branch. This review did not rerun tests or reproduce coverage. Executable tests and coverage for this research-only change are N/A.

PR OpenAPI documentation and the canonical package differ, but inspection of the PR base shows substantial divergence already existed before these commits. This is recorded as a reconciliation requirement under current standards, not attributed wholesale to the cron feature. Current byte-identical contract copies must remain so after any port.

The unrelated current Console CI failure concerns formatting in three existing E2E specs and is not caused by PR 46. No formatting correction or CI rerun was initiated during this assessment.

## Recommendation

Retain the scheduling, delivery and test work, but do not perform a direct merge into the current delivery. Prefer a dedicated integration topic based on the current project model, with explicit paid-run/key-lifecycle decisions, compatible schema, deletion cleanup, ATP v3 and current native-file/context regression coverage. Historical green checks do not replace integrated tests and fresh quality/security review.

Deployment is a separate decision. The PR guide requires Laravel schema changes, a dedicated service secret, scheduler and queue worker processes, and explicit per-agent tool enablement. Merge alone neither provides those operational prerequisites nor authorizes enabling automatic paid work. The current demo and its existing services were not touched.
