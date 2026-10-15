---
status: completed
created_at: 2026-10-15
files_edited:
  - docs/index.md
  - docs/getting-started/installation.md
  - docs/getting-started/first-agent-team.md
rationale:
  - Establish a public Markdown entrypoint and a first-team walkthrough before expanding the documentation or adding a website.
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
