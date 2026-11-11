---
status: completed
created_at: 2026-10-15
updated_at: 2026-11-08
files_edited:
  - .github/CONTRIBUTING.md
  - AGENTS.md
  - apps/control-plane/substrate/directives/infrastructure/DRC-envai-aaas-control-execution-plane.md
  - README.md
  - docs/index.md
  - docs/getting-started/hosted.md
  - docs/getting-started/self-hosted.md
  - docs/getting-started/installation.md
  - docs/getting-started/first-agent-team.md
  - docs/concepts/architecture.md
  - docs/concepts/agents-and-teams.md
  - docs/concepts/chats-and-turns.md
  - docs/guides/client-tools.md
  - docs/guides/workspace-knowledge.md
  - docs/guides/image-generation.md
  - docs/reference/api.md
  - docs/reference/authentication.md
  - docs/reference/models.md
  - docs/reference/configuration.md
  - docs/reference/environment-variables.md
  - docs/reference/errors.md
  - docs/self-hosting/deployment.md
  - docs/self-hosting/upgrades.md
  - docs/self-hosting/troubleshooting.md
  - docs/contributing/development.md
  - docs/contributing/testing.md
  - docs/agent-team-protocol.md
  - docs/envai-aaas-progetto.md
  - docs/envai-aaas-infra.md
  - docs/envai-aaas-orchestrazione.md
  - docs/envai-aaas-direttive.md
  - docs/envai-aaas-subagent-lab.md
  - docs/envai-aaas-postgres-redis-deployment.md
  - docs/envai-api-sdk-foundation.md
  - docs/execution-usage-recovery.md
  - docs/wiki.md
  - docs/wiki-conversion.md
  - docs/wiki-verification.md
  - apps/execution-plane/README.md
  - debug-ui/README.md
  - scripts/wiki-integration/README.md
  - packages/contracts/README.md
  - packages/contracts/EXAMPLES.md
  - substrate/traces/plans/2026-10-15-hosted-and-self-hosted-documentation.md
rationale:
  - Establish a public Markdown entrypoint and a first-team walkthrough before expanding the documentation or adding a website.
  - Extend the documentation into hosted and self-hosted reader paths while preserving technical sources and approval-gated governance.
  - Apply the separately approved contributor, coding-agent, and infrastructure governance promotions without changing application behavior.
  - Clarify verified wiki lifecycle, bulk-ingestion, callback diagnostics, and cost-aggregation semantics in the public guides.
  - Publish a source-backed environment catalog separating production settings, secrets, development, test, build and CI inputs without copying private values.
supporting_docs:
  - AGENTS.md
  - .github/CONTRIBUTING.md
  - Makefile
  - compose.yaml
  - .env.example
  - packages/contracts/openapi.yaml
  - packages/contracts/events.json
  - docs/agent-team-protocol.md
  - apps/control-plane/substrate/expectations/orchestration/EXP-every-chat-is-bound-to-a-team.md
  - apps/control-plane/substrate/expectations/orchestration/EXP-one-chat-one-history-many-turns.md
  - apps/control-plane/substrate/directives/infrastructure/DRC-envai-aaas-control-execution-plane.md
  - substrate/traces/plans/2026-10-15-hosted-and-self-hosted-documentation.md
  - docs/guides/workspace-knowledge.md
  - docs/self-hosting/troubleshooting.md
  - docs/reference/authentication.md
  - docs/reference/environment-variables.md
  - docs/wiki.md
---

# Open-source getting-started documentation

## Summary of changes

Added an English [documentation index](../../../docs/index.md), [local installation guide](../../../docs/getting-started/installation.md), and [first agent team tutorial](../../../docs/getting-started/first-agent-team.md). The tutorial creates an orchestrator, a subagent, a team, a workspace, and a team-bound chat, then demonstrates ATP3 messaging and SSE consumption.

## Technical reasoning

The user requested these three public pages only and explicitly deferred VitePress and the remaining documentation sections. Markdown sources use relative links and require no website-specific components.

The walkthrough follows current request validation, resource responses, gateway handlers, and shared contracts rather than copying older ATP2 examples. It documents local API-key bootstrap, account-scoped model synchronization, explicit team selection, contract-version negotiation, terminal turn events, and bounded replay. Optional remote filesystem, sandbox, managed wiki, and client-tool services are not prerequisites for the text-only example. The per-chat in-memory filesystem fallback is explicitly non-durable and not shared.

## Impact assessment

The requested `git pull --ff-only` advanced clean `alpha` from `ada495599494da6f4a02d0e61c071801c3fa2720` to session baseline `2b1b8f34ba68851d64d89ab09f86d5716a989345`. No existing tracked application, contract, configuration, or documentation file was edited afterward. Existing design-document paths remain unchanged. No site tooling, commits, or publication were added.

The local `.env` was neither read nor modified. No test servers, containers, database commands, or paid provider calls were started for this documentation work.

## Validation steps

- Independently read all three pages and checked claims against the current source, governing directives, and orchestration expectations.
- Corrected factual findings from the first draft, including workspace prefixes, per-chat filesystem scope, delegate-event visibility, model catalog naming, credential entry, and error semantics. Preserved useful draft content during sequential documentation-writer fallback.
- Ran cached `markdownlint-cli` on all three pages with only `MD013` disabled. Result: pass.
- Checked relative link destinations, heading progression, one H1 per page, language-tagged fences, whitespace, and final newlines. Result: pass.
- Parsed 27 Bash blocks with `bash -n` without executing them. Result: pass.
- Executed only the seven isolated `jq` JSON constructors with synthetic identifiers, checking required fields, property names, types, enums, and applicable string constraints against the local OpenAPI request schemas. Result: pass. This was a request-shape check, not a full JSON Schema or live API validation.
- Used `make -n` to verify expansion of the documented install, edge startup, status, local key, model sync, and edge-aware shutdown commands. Result: pass; no lifecycle command was executed.
- Ran `git diff --check` and confirmed the application worktree delta contains only the three new public Markdown pages and this operation record.
- Executable delta tests and coverage: N/A, documentation-only change. Automatic quality and security gates: N/A for this documentation-only delta. No fresh-install or end-to-end runtime success is claimed.

## Update 2026-10-15: hosted and self-hosted reader paths

### Summary of new work

After publication of the initial three pages in commit `6cd7921`, the user requested the remaining public documentation and separate hosted and self-hosted entrances. Implemented both paths and a shared HTTP-only first-team tutorial, then added concepts, client-tool/knowledge/image guides, API/authentication/model/configuration/error reference, self-hosting operations, and contributor recipes. Root and component READMEs and ATP3 package examples now point to the structured documentation.

### Follow-up technical reasoning

Hosted consumers do not install servers, configure provider secrets, or synchronize the model catalog. Those steps now belong exclusively to the operator path. No verified hosted origin or self-service signup exists in the repository, so access details come from the operator and the bundled account/key workflow is described without inventing commercial promises.

The [completed execution plan](../plans/2026-10-15-hosted-and-self-hosted-documentation.md) contains the source findings, correction evidence, and approval boundary. Thirteen existing technical documents received only navigation notes: their original bodies and numbered sections remain byte-identical after removing those notes. No technical content was promoted to directives, expectations, `AGENTS.md`, or `.github/CONTRIBUTING.md`.

### Follow-up impact assessment

The follow-up baseline is `6cd7921302bf9fc43957df3ec426a578950e0a00` on synchronized `alpha`. All changes are Markdown; application code, runtime prompts, schemas, fixtures, configuration, tests, workflows, and governance are unchanged. Existing production migration and deployment limitations are documented rather than fixed. The new documentation does not certify production readiness or provide a turnkey production stack.

Potential governance promotions will be explained case by case in chat and remain unapplied pending explicit approval. This follow-up has not been committed or pushed as part of the documentation implementation.

### Follow-up validation steps

- Markdown lint passed for 26 new or rewritten public/component pages with only MD013 disabled.
- Verified 434 local link targets, 108 shell blocks and one JavaScript block without executing them, and 52 JSON/SSE examples. All 31 ATP3 event examples passed full Draft 2020-12 validation; synthetic signatures are explicitly inert and encode 64 bytes.
- Seven isolated jq request constructors with synthetic inputs passed full OpenAPI validation. The API operation table exactly matches all 65 operation IDs, methods, and paths in the canonical contract.
- Five existing contract-negotiation tests and 11 wiki-runtime-configuration tests passed. Make dry runs confirmed the local setup, key/catalog commands, isolated Laravel test target, scoped Go test command, and edge-aware shutdown.
- Verified preservation of all 13 technical bodies and equality of both OpenAPI mirrors. No protected governance or executable file changed. `git diff --check` passed.
- Full application tests, executable delta coverage, and automatic quality/security gates are N/A for this documentation-only work. No live provider, database, container, or hosted deployment validation was performed, and no ephemeral services were started.

## Update 2026-10-15: approved governance promotions

### Approved changes

The user approved all three proposed cases after reviewing the hosted/self-hosted documentation work:

- Case A: Consolidated setup, exclusive Action scaffolding, testing, coverage, environment hygiene, and Git publication rules in [.github/CONTRIBUTING.md](../../../.github/CONTRIBUTING.md). Updated the practical development guide's obsolete contributor-setup note.
- Case B: Replaced the duplicated product walkthrough in [AGENTS.md](../../../AGENTS.md) with an English coding-agent working map, canonical links, verified commands, and a clear separation from product runtime prompts. Preserved the original quality baseline verbatim.
- Case C: Consolidated shared ephemeral Redis, deployment-specific usage spool prefixes, fail-closed admission, accepted-loss boundaries, least-privilege grants, and production one-shot migration ordering in the [existing infrastructure directive](../../../apps/control-plane/substrate/directives/infrastructure/DRC-envai-aaas-control-execution-plane.md). Added authority links to the existing recovery and datastore runbook navigation paragraphs without changing their bodies.

### Reasoning for the promotions

Contributor rules now have a single maintained workflow rather than stale template setup commands. Coding-agent instructions retain their test and publication safeguards without duplicating runtime agent prompts. Infrastructure implementation invariants belong in the existing DRC, while operational runbooks keep the procedures and historical deployment evidence. No new expectation, commercial promise, or application behavior was introduced.

The [same living plan](../plans/2026-10-15-hosted-and-self-hosted-documentation.md) records user approval, variation V-001, semantic review findings, bounded sequential corrections, and independent closure evidence. Earlier plan and operation checkpoints remain historical records of the preceding approval-gated state.

### Promotion impact

Preserved the 41 pre-existing uncommitted Markdown changes. New content changes are limited to the three approved governance targets and the three documented consistency/authority-link follow-ups. Application code, schemas, fixtures, migrations, runtime prompts, tests, workflows, container definitions, and expectations are unchanged. The existing unsafe demo-data migration remains a production blocker requiring a separate implementation task. Other historical directives were not silently rewritten.

No `.env` file was read or changed, and no database, container, live provider, or production operation was performed. No commit or push is included in this extension.

### Promotion verification

- Independently reviewed the three governance files against their original policy obligations and the current Makefile, Action source, and existing infrastructure runbooks.
- Verified the complete original AGENTS quality baseline verbatim and retained the general 80% to 100% executable delta bar, the specific 90% minimum per control-plane endpoint suite, no test weakening or thinning, and the conditional direct-push authorization/current `repo-admin` team membership/configured bypass requirements.
- Recomputed the recorded preservation digest for 36 other public documents with an exact match. Both authority-linked runbook bodies remain byte-identical after navigation paragraph removal; the immutable planner baseline digest is unchanged.
- Markdown lint passed on 31 new/rewritten documents and traces with only MD013 disabled. At the governance verification checkpoint, 517 local links resolved, 118 shell snippets and two PHP snippets passed syntax checks without execution, and the contributor Action illustration exactly matched current source.
- Validated DRC metadata, required sentence-case sections, and 12 unticked acceptance criteria. Both OpenAPI mirror files and the immutable ATP2 schema are unchanged.
- Five contract-negotiation tests, 11 runtime-configuration tests, and 16 release-classification tests passed. Documented Make commands passed dry-run expansion checks; `git diff --check` passed.
- Executable application tests, delta coverage, and automatic quality/security gates are N/A for this documentation-only change. No fresh-install, production-readiness, or runtime-remediation success is claimed.

## Update 2026-10-15: verified wiki integration guidance

### Wiki guidance changes

Updated [Workspace knowledge](../../../docs/guides/workspace-knowledge.md) with the literal `processed` indexing state, the active-RAW original-download gate, valid success without synthesized artifacts, multi-document ingestion through single-file requests and one finite inbox snapshot, and exact per-scope cost aggregation. Replaced the claim that every run is billable with the distinction between upstream consumption and inactive platform billing. Added a known-defect entry to [Troubleshooting](../../../docs/self-hosting/troubleshooting.md) for non-POST requests to the ElevenLabs callback being mapped to HTTP 500 instead of 405.

### Wiki guidance reasoning

Earlier explicitly authorized alpha smoke tests exposed integration assumptions that the new public guide did not spell out. Current source and contracts confirm that conversion completion does not index a source, original download requires active RAW visibility, a successful inbox operation may create no artifact, and upload and operation costs are independent. Repeated polls and webhook snapshots are observations of those scopes, not additional consumption. Incomplete provider pricing stays unknown rather than zero; known partial subtotals are not guaranteed final amounts.

The callback entry documents the existing exception-mapping defect without redefining the intended POST contract or changing application code. Authentication already documented the complete native API-key wrapper, so that reference was not duplicated or edited.

### Wiki guidance impact

The requested clean fast-forward pull advanced default branch `alpha` from `2b1b8f34ba68851d64d89ab09f86d5716a989345` to baseline `64ef890be069b406ecd21a14ad7ae6041b8783b6`. The follow-up changes only the two public Markdown guides and this existing operation record. The machine-local repository catalog was also corrected to the verified current repository identity. No application code, contract, configuration, directive, expectation, preserved technical body, or completed planner baseline changed. No commit or push was performed.

The prior runtime observations are supporting evidence, not new provider or deployment validation performed by this documentation task. The later corpus load test is a separate operational task with its own consent and cost evidence; this update does not claim that it ran.

### Wiki guidance validation

- Independently inspected the changed pages against `SourceLifecycleService`, `DownloadSourceWikiAction`, `OperationService`, `UsageRecorder`, `WikiException`, callback routing, exception rendering, and current wiki contracts.
- Corrected draft overstatements about operation-status enums, mandatory AI calls, currency standards, partial-subtotal guarantees, and pending-scope counts before acceptance.
- Markdown lint passed on both guides and the local catalog with only MD013 disabled; structural checks validated 16 relative links and parsed 13 shell snippets with `bash -n` without executing them.
- All 249 repository `.github/scripts/tests` unit checks passed. OpenAPI mirrors remain byte-identical and `git diff --check` passed.
- The worktree was clean before the follow-up. Independent delta inspection confirmed no changes outside the two public guides and this audit record in the repository.
- Executable delta tests and coverage, automatic quality gate, and automatic security review are N/A for this documentation-only slice. No local servers, containers, database mutations, or live provider calls were started for it.

## Update 2026-11-08: complete environment-variable catalog

### Catalog changes

Added the Italian [environment-variable catalog](../../../docs/reference/environment-variables.md), linked from the documentation index and configuration reference. The file groups client API, Laravel, Go gateway, storage, providers, billing, wiki, conversion, attachments, native container variables, build arguments, test harnesses and CI secrets. It records names, public defaults, purpose and secret classification, with obsolete, commented-only or declared-but-unread entries kept out of the active runtime contract.

### Catalog reasoning

The user requested one complete list after reviewing missing settings and removing the manual Mistral and ElevenLabs attestation flags. The existing configuration reference was selective and omitted whole configuration families. Current source, rather than private environment files or historical traces, is the authority. The new reference explains PHP dotenv and process precedence, explicit Go container forwarding, literal Compose values, narrowly supported scenario `_FILE` inputs, and the distinction between server and client credentials.

The primary documentation writer terminated with a connection error after partial navigation edits. The fallback preserved those useful edits and produced the catalog; the parent then verified and corrected bounded documentation inaccuracies and omissions. The only additional existing-reference corrections are the two Sprite fallback-rate defaults, matched to current `internal/completions/pricing.go`. No runtime pricing or billing policy changed.

### Catalog impact

This is documentation only, on the previously approved `feature/user-company-projects` branch at `812e811`. All preceding ENVAS-101 source, tests, contracts and attestation-removal work remain intact. No private `.env`, credential, workflow, configuration, runtime service, migration, role or schema was changed. No provider request, server, container, commit or push was started. The catalog is not a claim that every listed optional subsystem is enabled or that the deployed runtime matches the working source.

### Catalog validation

- Parent independently read the completed catalog and verified its source-backed runtime names against the literal inventory, then checked helper, map/list and secret-file inputs and the three current verification runners separately. False positives from vendored assets, commented-only settings, script-local sentinels and standard operating-system variables are explicitly excluded or marked inactive.
- Checked missing families including all billing/payment fields, native container inputs, complete attachment and wiki groups, scenario runner parameters, development image build arguments and repository CI secrets. No actual secret values or machine-specific paths were copied.
- Parent Markdown lint, relative-link checks, heading and final-newline checks, and `git diff --check` pass. The original 2,631-file preservation baseline shows changes only in the two approved existing reference/navigation documents before this operation update; the catalog is the sole new public file.
- Executable tests, coverage, automatic quality gate and security review are N/A because only Markdown changed. No fresh install, provider authentication, end-to-end execution or deployment verification is claimed.
