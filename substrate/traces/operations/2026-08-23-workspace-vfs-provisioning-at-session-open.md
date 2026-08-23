---
status: completed
created_at: 2026-08-23
files_edited:
  - apps/execution-plane/internal/fakesystem/filesystem.go
  - apps/execution-plane/internal/fakesystem/memory.go
  - apps/execution-plane/internal/fakesystem/policy.go
  - apps/execution-plane/internal/fakesystem/remote.go
  - apps/execution-plane/internal/fakesystem/remote_test.go
  - apps/execution-plane/internal/run/manager.go
  - apps/execution-plane/internal/run/manager_provision_test.go
  - compose.yaml
  - apps/control-plane/app/Actions/v1/Workspace/StoreWorkspaceAction.php
  - apps/control-plane/app/Services/FakeFilesystem/FakeFilesystemClient.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Workspace/StoreWorkspaceActionFakeFilesystemTest.php
  - apps/control-plane/phpunit.xml
rationale: >
  Fresh workspaces were never provisioned on the vfs fake filesystem, so the
  first run on a workspace failed list /, wiki_ls, skill_list and read
  /MEMORY.md with ENOENT. Provisioning now happens at session open.
updated_at: 2026-08-23
supporting_docs:
  - tmp/run-report-run_06G2WPQY232DNVPA02N3VN7ST4.md
---

# Workspace provisioning on the vfs at session open

## Summary of changes

Added `EnsureWorkspace(ctx)` to the `fakesystem.Filesystem` interface: the Remote adapter mkdir -p's the workspace root (`/workspaces/{id}`) plus `/wiki` and `/skills` on the vfs api; Memory is a no-op; PolicyFS forwards. `run.Manager.openSession` calls it best-effort right after building the session fs, so every Open, Restore and Fork provisions before the first tool call.

## Technical reasoning

Root cause verified live: `Remote.List("/")` maps to `/workspaces/{id}` (see `mapPath`) and the vfs never creates that dir implicitly, while other workspaces existed because their agents had written files (Write already mkdir -p's parents). Alternatives considered: provisioning in control-plane at workspace creation (rejected: control plane does not talk to the vfs, and workspaces can exist without runs); making `list /` return an empty list instead of ENOENT (rejected: it would mask a genuinely missing workspace layout). Best-effort semantics kept: a vfs outage must not block run opens, and lazy parent creation still covers writes.

## Impact assessment

Every new run session now issues three idempotent `mkdir parents:true` commands to the fake filesystem api at open, adding negligible latency to POST /api/v1/runs. Agents see an existing empty layout instead of ENOENT, which also removes the retry noise observed in run_06G2WPQY232DNVPA02N3VN7ST4. No auth surface change; workspace id validation in mapPath is unchanged.

## Validation steps

- `make test-go`: all 22 packages pass, including new tests `TestRemoteEnsureWorkspace`, `TestManagerOpenProvisionsWorkspaceDirs`, `TestManagerOpenToleratesProvisioningFailure`.
- Delta reviewed directly (7 files, +116/−1): quality gate direct PASS, security gate direct PASS (delta hash `ed5e203d…`, no findings).
- Live end-to-end after gateway rebuild: opened a run on the previously broken workspace `wsp_01M0Q5NFQMSPQJKS93GA8CKGRJ`; vfs `ls /workspaces/{id}` now returns `skills\nwiki` and `ls .../wiki` returns empty instead of ENOENT.

Related: run forensics report in `tmp/run-report-run_06G2WPQY232DNVPA02N3VN7ST4.md` documents the original failure.

## Update 2026-08-23: primary provisioning owner is control plane (php)

### Summary of new work

Deeper investigation found why workspaces were missing on the vfs even though php already had scaffolding (`StoreWorkspaceAction::scaffoldFakeFilesystem`):

1. `compose.yaml` did not pass `FAKESYSTEM_API_URL` to the control-plane service, so `config('envai.fake_filesystem.api_url')` was NULL inside the container and scaffolding silently skipped. Fixed by adding the env passthrough (same pattern as gateway).
2. The vfs api answers HTTP 200 for command failures with the error in the `response` field of the body. `FakeFilesystemClient::command()` only called `$response->throw()`, so vfs errors were silently swallowed. Now a non-empty `response` string throws RuntimeException; the scaffold catch logs the warning.
3. The vfs rejects empty files (`write_file` requires non-empty content_text or content_binary), so writing `MEMORY.md` with content '' could never succeed. Removed from the scaffold; MEMORY.md is created lazily on first agent write (the Go Write tool mkdir -p's parents).
4. Data-loss incident caused by running the Laravel suite: `phpunit.xml` pointed tests at `DB_DATABASE=laravel`, the dev database, so `make test-laravel` wiped all dev tables. Fixed: tests now target the dedicated `testing` database, and `FAKESYSTEM_API_URL` is forced empty under tests (`force="true"` + `<server>` because PHPUnit env handlers do not override container-inherited vars for Laravel's Dotenv ServerConstAdapter). Before this fix, configured-container test runs also scaffolded ~20 junk workspace dirs on the real vfs; all junk dirs removed, the two pre-existing workspace dirs kept, dev database restored via `migrate:fresh --seed` (previous dev fixtures lost: teams, agents, chats, api keys created manually by the user). Sentinel-based verification proves the suite no longer touches the dev database or the real vfs.

### Technical reasoning

The Go-side `EnsureWorkspace` at session open remains as self-healing for workspaces created while scaffolding was broken, restore/fork paths and vfs outages at creation time, but the primary provisioning owner is the control plane at workspace creation.

### Impact assessment

New workspaces get wiki/skills dirs on the vfs at creation; failures are logged instead of silent. Test runs are isolated from both the dev database and the real vfs. Dev fixtures must be recreated manually (ids of old team/agents/chat/api keys are documented in pi session transcripts but their signing keys were wiped, so old JWTs are invalid regardless).

### Validation steps

- `make test-laravel`: 1607 passed, 0 failed, run twice post-fix; sentinel user in dev DB survived both runs; `/workspaces` listing byte-identical before/after suite.
- Live end-to-end: creating a workspace now mkdirs wiki+skills on the real vfs (verified via vfs ls); empty-content write path removed.
- `make test-go`: 22 packages ok (unchanged Go delta re-verified).
- Quality gate direct PASS and security gate direct PASS on the combined delta (Go fs/run + compose + php client/action/tests/phpunit.xml).

## Update 2026-08-23: seeded agents carry full English prompts, built-in templates untouched

### Summary of new work

User correction: the built-in runtime templates (systemprompts.go) and docs/envai-aaas-direttive.md must NOT change. Reverted both one-line language-rule additions made earlier in this task. The seed migration now stores complete English prompt texts in agent_definitions.system_prompt instead of empty strings: the orchestrator prompt is the English base direttive plus rule 10 (always reply in the user's language; subagent results are internal) and keeps {{member_names}}; the three subagents share the English subagent base direttive keeping {{name}}, {{role}}, {{tools_overview}}, {{permissions_summary}}. Placeholders are substituted at runtime by the execution plane.

### Technical reasoning

A non-empty SystemPrompt replaces the built-in template entirely, so the seed texts mirror the current product templates plus the language rule; divergence between seed data and future template updates is accepted because seed rows are user-editable data, not product behavior.

### Validation steps

- Stored prompts diffed byte-for-byte against the required texts from Postgres: exact match, all placeholders present in the right agents.
- `migrate:rollback --step=1` + `make migrate` clean; `make test-laravel` 1607 passed; `make test-go` all packages ok after revert.
- Gateway rebuilt so the reverted built-in template is what runs.

### Update 2: root cause refined — compose env never reaches the Laravel web context

The compose `environment:` passthrough alone was NOT sufficient: verified empirically that in the Sail image the supervisor-spawned `artisan serve` process receives only `LARAVEL_SAIL` from its environment (getenv probes for OPENAI_API_KEY and APP_URL return empty in web context), so Laravel configures itself from apps/control-plane/.env. Fixed by adding FAKESYSTEM_API_URL to apps/control-plane/.env (and documenting it in .env.example). The compose passthrough stays for non-web processes. Consequence: ALL API-created workspaces had been skipping scaffolding since ever; now verified fixed over HTTP (201 → wiki+skills on vfs). Demo workspace and chat recreated cleanly for user demo@envai.local.

### Validation steps

- Stored prompts diffed byte-for-byte against the required texts from Postgres: exact match, all placeholders present in the right agents.
- `migrate:rollback --step=1` + `make migrate` clean; `make test-laravel` 1607 passed; `make test-go` all packages ok after revert.
- Gateway rebuilt so the reverted built-in template is what runs.

### Update 3: seed bug fix — orchestrator permissions are the derivation ceiling

Symptom: on the Demo Team every subagent answered with plain text instead of making tool calls, on every model.

Root cause (verified in internal/orchestrator/delegate.go derivePermissions + subagent.DeriveSubagentPermission): a member's tools are the INTERSECTION of its own permissions with the orchestrator agent's permissions. The seed had the orchestrator with permissions '{}', so every derived set was empty, buildSubagentTools offered zero tools, and models improvised calls as text. Model choice was irrelevant (stealth/ox-alpha confirmed natively emitting tool_calls via direct OpenRouter probe).

Fixes: seeded orchestrator permissions raised to the full superset (list, read, stat, write, execute, webfetch, websearch, calculator, unit_converter); all four agents pin model 'stealth/ox-alpha' per product decision; live DB rows updated identically.

Side effects disclosed: migrate rollback cycles cascaded demo chats/workspaces/api keys owned by the demo user (FK restrict), including the chat under investigation; they were recreated fresh.

Validation steps:

- Live e2e run run_06G2ZSF3RW82W6XBNS6S8DMNC0 on the Demo Team (model stealth/ox-alpha): researcher executed two real exa_search calls with correct args, both ok; turn completed stop in 43s for 0.002 USD. Exa end-to-end connectivity thereby also verified.
- `make test-laravel` 1607 passed after seed changes; `php -l` clean on migration.
