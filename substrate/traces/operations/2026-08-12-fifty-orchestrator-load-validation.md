---
status: completed
created_at: 2026-08-12
files_edited:
  - apps/execution-plane/cmd/subagent-lab-load/main.go
  - apps/execution-plane/cmd/subagent-lab-load/session_driver.go
  - apps/execution-plane/cmd/subagent-lab-load/aggregation.go
  - apps/execution-plane/cmd/subagent-lab-load/subagents_test.go
  - apps/execution-plane/cmd/subagent-lab-load/main_test.go
  - apps/execution-plane/internal/lab/loadreport/report.go
  - apps/execution-plane/internal/lab/provider/provider.go
  - apps/execution-plane/internal/lab/provider/provider_test.go
  - apps/execution-plane/internal/lab/provider/openrouter.go
  - apps/execution-plane/internal/lab/config/config.go
  - apps/execution-plane/internal/lab/config/config_test.go
  - apps/execution-plane/internal/lab/runtime.go
  - Makefile
  - docs/envai-aaas-subagent-lab.md
rationale: Validate the single-process Go orchestration runtime under production-shape load (50 concurrent orchestrators, each delegating 4 foreground subagents in one turn) against real OpenRouter calls, and fix every real failure mode the load exposed.
supporting_docs:
  - docs/envai-aaas-subagent-lab.md
  - substrate/traces/status/2026-08-11-fifty-orchestrator-load-validation-workspace-state.md
---

# Summary of changes

Extended the subagent-lab load driver to run 50 concurrent orchestrators each delegating to N foreground subagents in a single same-turn burst (`-subagents N`), added OpenRouter provider routing (`provider.order` + `allow_fallbacks`) to the lab provider client, hardened tool-call argument echoing against malformed model output, fixed the driver's unknown-cost accounting for failed calls, and executed the live validation: 50/50 sessions, 200/200 tasks, 500/500 provider calls, zero failures, zero leaks.

# Technical reasoning

- The previous driver hardcoded one delegation per orchestrator and a deepseek-only model check; a production-shape proof required configurable N, an exact same-turn proof (exactly N tasks, per-child virtual files, per-child markers), and a corrected budget floor of `2N+2` calls per foreground session plus metadata allowance.
- Intermediate runs on `qwen/qwen3.7-flash` exposed three real production failure modes: (1) upstream shared-pool 429s (`limit_source: upstream_provider_shared_pool`) under 40-way concurrency — mitigated by provider routing preferring the first-party provider with fallbacks; (2) truncated/malformed tool-call arguments echoed back to the provider causing 400 `invalid_parameter`, which stopped the parent loop and stranded sessions until timeout — fixed by normalizing invalid arguments to `{}` in `unwrapArguments` while keeping structured `invalid_args` tool errors; (3) failed provider calls (cost `unknown` by construction) wrongly invalidating the cost proof — excluded via note-based classification while still counted in `requests_failed` and busy windows.
- The final run used `deepseek/deepseek-v4-flash-0731` with `LAB_PROVIDER_ORDER=DeepSeek` and `allow_fallbacks=true`.

# Impact assessment

- Runtime changes are additive: provider routing is sent only when configured; argument normalization only affects syntactically invalid JSON; driver/report fields are additive JSON. No API surface, schema, or product-semantics change.
- The 50x4 evidence supersedes the prior "10-session foreground" ceiling claim in the lab doc (§13.1); the 10-session incremental ladder and the live deepseek acceptance suite remain as recorded.
- Known limits unchanged: single process/node, SQLite store, no multi-node or Postgres proof.

# Validation steps

- `gofmt`, `go vet ./...`, `go build ./...` clean in `apps/execution-plane`.
- `go test -count=1 ./...` and `go test -race -count=1 ./...` fully green offline (new tests: prompt contract, budget floor math, model allowlist, wire routing serialization + non-aliasing, `TestUnwrapArgsNeverInvalid`, config env parsing, failed-call cost exclusion).
- Live run (real OpenRouter, no fakes): 50 sessions x 4 foreground subagents, `-max-provider-concurrency=40`, completed in 41,622 ms: 50/50 sessions, 200/200 tasks, 500/500 calls (0 failed, 0 metadata), actual cost $0.042669, zero unknown cost, zero persistence degradation, goroutines 5 -> peak 525 -> 2, RSS peak 35.5 MB, CPU 2.31s user + 1.44s system, clean `Lab.Close`, report `errors: []`.
- Artifacts: `/tmp/envai-fifty-orch-ds.txt` (SHA 57c4e96a43b6deeee0f77dedfa1ad4f8aa9d05f677bbbc4eaa7698bed81419f5), `/tmp/envai-fifty-orch-ds-report.json` (SHA 71e88a9ccf34be176857da80582df6843e1abb0c990871fe46e4e1aa1ae5a679), retained diagnostic DBs from the qwen runs under `apps/execution-plane/apps/execution-plane/tmp/` and `apps/execution-plane/tmp/`.
