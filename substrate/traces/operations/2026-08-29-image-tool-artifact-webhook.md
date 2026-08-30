---
status: completed
created_at: 2026-08-29
updated_at: 2026-08-30
files_edited:
  - apps/execution-plane/internal/fakesystem/filesystem.go
  - apps/execution-plane/internal/fakesystem/memory.go
  - apps/execution-plane/internal/fakesystem/remote.go
  - apps/execution-plane/internal/fakesystem/policy.go
  - apps/execution-plane/internal/imagegen/config.go
  - apps/execution-plane/internal/imagegen/types.go
  - apps/execution-plane/internal/imagegen/pending.go
  - apps/execution-plane/internal/imagegen/client.go
  - apps/execution-plane/internal/imagegen/service.go
  - apps/execution-plane/internal/gateway/image_webhook.go
  - apps/execution-plane/internal/gateway/router.go
  - apps/execution-plane/internal/gateway/handlers.go
  - apps/execution-plane/internal/orchestrator/image_tool.go
  - apps/execution-plane/internal/orchestrator/tools.go
  - apps/execution-plane/internal/orchestrator/loop.go
  - apps/execution-plane/internal/orchestrator/delegate.go
  - apps/execution-plane/internal/orchestrator/child.go
  - apps/execution-plane/internal/orchestrator/prompts.go
  - apps/execution-plane/internal/orchestrator/team.go
  - apps/execution-plane/internal/orchestrator/runtime.go
  - apps/execution-plane/internal/auth/middleware.go
  - apps/execution-plane/internal/chat/chat.go
  - apps/control-plane/app/Actions/v1/Workspace/StoreWorkspaceAction.php
  - apps/control-plane/app/Services/FakeFilesystem/WorkspaceFileService.php
  - apps/control-plane/database/migrations/2026_08_29_000001_add_generate_image_permission_to_default_agents.php
  - .env.example
  - compose.yaml
  - infra/edge/Caddyfile
  - packages/contracts/openapi.yaml
  - docs/agent-team-protocol.md
  - docs/envai-aaas-progetto.md
  - docs/envai-aaas-orchestrazione.md
  - docs/envai-aaas-direttive.md
  - docs/envai-aaas-infra.md
  - apps/execution-plane/internal/imagegen/types.go
  - apps/execution-plane/internal/orchestrator/image_tool.go
  - apps/control-plane/database/migrations/2026_08_29_000002_replace_stealth_ox_alpha_with_zai_glm.php
  - apps/control-plane/tests/Unit/Migrations/ReplaceStealthOxAlphaMigrationTest.php
rationale: >
  Add runtime image generation for agents (generate_image server tool), an
  async completion webhook back into the gateway, and a canonical /artifact
  fake-filesystem folder for agent-produced binary files.
supporting_docs:
  - docs/agent-team-protocol.md
  - docs/envai-aaas-orchestrazione.md
  - docs/envai-aaas-infra.md
  - substrate/traces/status/2026-08-29-image-tool-artifact-webhook-preexisting-changes.md
---

# Image tool, artifact folder and webhook

## Summary of changes

Added a permission-gated `generate_image` server tool for runtime agents (orchestrator + eligible subagents), a gateway webhook receiver (`POST /api/v1/webhooks/image-generations/{token}`) that wakes the suspended tool branch when a generation completes, and a canonical `/artifact` directory in the workspace fake filesystem for agent-produced files. The control plane image pipeline (7 providers, async 202, provider webhook, outbound webhook delivery) already existed and was reused unchanged.

## Technical reasoning

The control plane exposes an async image API (`POST /api/v1/images/generations` with a required public-HTTPS `webhook_url`) plus a finalization pipeline that already POSTs an outbound payload to that URL. The execution plane had no image tool, no webhook receiver, and no place for agents to store durable non-wiki files.

Three decisions shape the design:

- Completion model: the tool branch suspends on a gateway-global capability-token registry (mirroring the existing `clienttools.Broker` pattern) rather than returning immediately and injecting later, because `st.inject` only keeps the parent alive while background children are pending and has no equivalent in subagent loops. A timeout performs one final authenticated status GET; non-terminal at deadline returns `image_generation_timeout` with the generation id.
- Webhook security: the endpoint is unauthenticated but keyed by a 256-bit `crypto/rand` token stored only as SHA-256, single-turn scoped, deadline-bounded, idempotent for duplicates, and its payload is treated only as a wake-up signal. The awaiting branch re-fetches authoritative state with the caller's api key and downloads image bytes only from the configured control-plane origin (redirects disabled, size-limited, magic-byte validated).
- Artifacts: `/artifact` joins `/wiki`, `/skills`, `/MEMORY.md` in the canonical layout. A new `Filesystem.WriteBinary` (base64 `content_binary` on the Remote adapter) stores binary bytes; a JSON sidecar records media type and source. `/artifact/**` is writable by all actors; the `/artifact` root is protected from deletion via the workspace-files API.

Control-plane authentication forwards the caller's raw api key (`Identity.BearerToken` → `CompletionRequest.BearerToken`), never persisted in history, context snapshots, events, completions, sidecars, or logs.

## Impact assessment

- New capability for runtime agents to produce and reference durable images at `/artifact/<artifact_id>/<name>` with `agent.artifact` events.
- New edge route `/api/v1/webhooks/image-generations/*` → gateway (provider webhooks stay on the control plane).
- New env surface `IMAGE_CONTROL_PLANE_BASE_URL`, `IMAGE_WEBHOOK_PUBLIC_BASE_URL`, `IMAGE_GENERATION_TIMEOUT` and optional pending/file limits; `IMAGE_WEBHOOK_PUBLIC_BASE_URL` must be public HTTPS (local dev needs a tunnel).
- `generate_image` permission granted only to the default orchestrator and researcher via an incremental migration; wiki/skills agents remain denied. Execution-time permission check added so a prompt-injected denied agent cannot trigger billed generations.
- The external fake-filesystem service needs no source change: `content_binary` was already supported.

## Validation steps

- Go: `go build ./...`, `go vet ./...`, `gofmt -l` (clean), and `go test ./...` (exit 0); `-race` on the new `internal/imagegen` and `internal/orchestrator` packages.
- Laravel: `make pint` (PASS) and `make test-laravel` (1972 passed, 0 failed) via the Docker test image; migration test asserts grant only to orchestrator + researcher.
- Contracts: `packages/contracts/openapi.yaml` parses as valid YAML (37 paths).
- Security review: dedicated read-only review returned `PASS`; one Medium finding (advertisement-only permission gating) was fixed with an execution-time `permission_denied` check.
- Pre-existing uncommitted model rename (`stealth/ox-alpha` → `z-ai/glm-5.3-flash`) was preserved and kept separate from this work.

Known limitations: `IMAGE_WEBHOOK_PUBLIC_BASE_URL` requires a public HTTPS tunnel for local end-to-end testing; `TestChatResolveClientTool` is a pre-existing flaky test unrelated to this delta.

## Update 2026-08-30 — image cost aggregation and ox-alpha replacement

### Summary of new work

The image-generation cost from the Laravel status resource (`price.amount`, micros-based, 6-decimal string) is now parsed by the Go client (`rawPrice`), carried on `imagegen.Result.CostUSD`, emitted in the `agent.tool.complete` usage payload as a schema-conformant Usage object (`input_tokens: 0, output_tokens: 0, cost_usd, duration_ms`), and aggregated into the parent turn (`st.addUsage`) or the child completion (`child.completion.Usage.CostUSD`), flowing through `Pricing.Cost` into `turn.completed` `usage.cost_usd` and the completions record. Additionally, an incremental migration replaces the retired `stealth/ox-alpha` model with `z-ai/glm-5.3-flash` in databases seeded before the rename (`models`, `agent_definitions.model`, `models_defaults.model_id`).

### Technical reasoning

- Cost aggregation closes the accounting gap flagged at closure: `Pricing.Cost` already sums `usage.CostUSD`, so wiring the price through the existing usage plumbing required no new accounting path. Emitting the full Usage object also fixed a latent contract gap: `events.json` requires `usage` on every `agent.tool.complete`, which the image tool previously omitted entirely.
- The ox-alpha seed sources were renamed earlier, but the seed migrations are insert-if-missing, so already-seeded databases kept the retired model id. The migration realizes the rename as insert-copy → move `models_defaults` references → delete the retired row, because the FK is ON UPDATE NO ACTION / ON DELETE RESTRICT: neither a plain id rename nor a defaults-first move can work (verified live against the FK definition by the implementing member). `completions.model_orchestrator` and the image-generation history columns are intentionally left untouched as historical records. `down()` reverts only the pure-rename case (detected via the metadata traces `up()` leaves) and is a documented safe no-op otherwise.

### Validation steps

- `make test-go`: full suite, no failures (orchestrator and imagegen run fresh, not cached).
- `make test-laravel`: 1975 passed, 0 failed, 1 pre-existing risky (up from 1972: +3 from the new migration test).
- Migration test covers rename case (metadata preserved, references moved), both-exist case (pre-existing z-ai row byte-identical), and idempotency; verified against a disposable Postgres container removed afterwards.
- `gofmt` clean; `pint` passed on the new PHP files; price parsing degrades to 0 on missing/malformed/negative/NaN/Inf amounts without error.

## Update 2026-08-30 (2) — live end-to-end debugging of the image tool

### Summary of new work

A live agent turn surfaced four chained defects in the `generate_image` flow, all fixed: (1) the tool error mapping discarded the underlying error message, leaving the agent with an opaque `image_generation_error`; (2) the tool required a `model` argument the agent had no way to know (it invented `pimage` and Laravel 422-rejected it); (3) the image download rejected the control-plane's public `source_url` because its host differs from the gateway's configured internal origin; (4) the signed `artifacts.download` route returned 404 for PNGs because `Artifact\Download` read only the `local` disk while non-SVG images are stored on the `public` disk. After the fixes, a real end-to-end run completed: submit → replicate provider → provider webhook → outbound webhook via ngrok → gateway wakeup → status re-fetch → signed download → `/artifact` persistence (PNG 2048x2048, 4.58 MB) → `agent.artifact` → `agent.tool.complete` → turn completed with `usage.cost_usd` 0.03537 (image cost aggregated).

### Technical reasoning

- Error fidelity: `imageToolErrorContent` now surfaces the truncated underlying error (and a dedicated `image_generation_invalid_model` code), which is what allowed the live agent to self-correct after its first 422 (it retried with a valid `resolution`).
- Model knowledge: `model` is now optional; the imagegen service resolves a default from a TTL-cached model catalog (config `IMAGE_DEFAULT_MODEL`, else first catalog entry) and rejects unknown ids before consuming a pending slot, listing valid models in the error.
- Download chain: the status resource now renders a fresh signed relative `download_url` on every status read (no stale signatures, no APP_URL/symlink dependency), the Go client prefers it, rewrites absolute `/storage/generated/...` public URLs and bare `generated/...` paths onto the configured origin, and keeps strict origin pinning for everything else (SSRF guard regression-tested). `Artifact\Download` resolves both the `local` (SVG) and `public` (PNG) disks. The dev container also got `php artisan storage:link` so public URLs work too.

### Impact assessment

Agents now reliably generate images on the first or second attempt and receive actionable errors; internal downloads no longer depend on the public storage symlink or APP_URL reachability. Cosmetic known limitation: the artifact file keeps the agent-provided `output_name` verbatim without a MIME-derived extension (the sidecar `artifact.json` carries `media_type`, and the download API serves correct bytes).

### Validation steps

- Go: `go test -count=1 ./...` exit 0; `-race` on imagegen/orchestrator.
- Laravel: `make test-laravel` 1979 passed, 0 failed, 1 pre-existing risky (ProvidersAndFallbackTest).
- Live: real turn in chat `cht_01M19CWZA3DKQMMDYSWNBGBM1D` (turn `cmpl_06G5627C2PHDCFP1GX3ZQY7ECR`): PNG artifact `art_28b169acedc29b70fc18a1b18e399a99` persisted under `/artifact`, sidecar valid, binary downloadable (verified `PNG 2048x2048`), image cost aggregated in `turn.completed`.

## Update 2026-08-30 (3) — artifact path in the event and register_artifact tool

### Summary of new work

The `agent.artifact` event now carries the workspace-relative `path` of the artifact file (`{ artifact_id, name, path, media_type, size }`, schema updated in `packages/contracts/events.json` with `path` required). A new `register_artifact` server tool is available to EVERY agent (orchestrator and all subagents, no permission gate): it takes a required `path` that must reference an existing file under `/artifact` (plus optional `name` defaulting to the basename and optional `media_type` defaulting to extension-derived), stats the file on the fake filesystem, emits one `agent.artifact` event, and returns the artifact descriptor. This closes the gap where only `generate_image` artifacts produced the event.

### Technical reasoning

- Explicit registration tool instead of intercepting generic `write` calls: keeps the emission intentional and lets the agent decide which files are durable artifacts, mirroring the user's request for a tool "for all agents". Unconditional availability matches the product intent (every agent can produce artifacts; the tool is benign: stat + event only).
- The dispatch follows the established special-cased tool pattern (own tool.start/artifact/tool.complete lifecycle, parent and child executors) because `executeSubagentTool` has no event-emission access. Path validation enforces the `/artifact` prefix with traversal rejection; unknown extensions fall back to `application/octet-stream`.
- `path` in the event gives clients a direct workspace reference without reconstructing `/artifact/{artifact_id}/{name}` (which only held for image artifacts anyway).

### Impact assessment

Clients can now react uniformly to any artifact creation (images and agent-written files). Contract change is additive-plus-required: consumers validating `agent.artifact` strictly must accept the new `path` field.

### Validation steps

- Go: `go test -count=1 ./...` exit 0; `-race` on orchestrator (new `artifact_tool_test.go`: normalization/rejection, media-type map, event ordering parent+child, missing file/directory/outside-path errors, unconditional tool listing).
- Contracts: `events.json` parses, `agent.artifact.required = [artifact_id, name, path, media_type, size]`.
- Live: turn `cmpl_06G57617J3CF5B6HM511WZ7SVW` — the orchestrator wrote `/artifact/riepilogo_sessione_2026-08-30.md` and called `register_artifact`: `agent.artifact` emitted with `path` and `media_type: text/markdown` (extension-derived), tool completed with the descriptor, turn completed stop; the file is listed in `/artifact`.

## Update 2026-08-30 (4) — system prompt and skills sync for the artifact tools

### Summary of new work

The prompt and skill sources that had drifted after the artifact tools were introduced are now synchronized: `skills/server_tools.md` documents `generate_image` and `register_artifact` (and is now included unconditionally because every agent has register_artifact); `skills/filesystem.md` adds `/artifact` to the canonical layout and the durability rule; the Go built-in templates (`systemprompts.go`) and the seed heredocs gained rule 11 (orchestrator: generate_image only when needed + register every durable /artifact file, including files produced by delegated subagents; subagent: same plus "artifacts never in wiki/skills/MEMORY.md") and the subagent rule 2 layout now includes `/artifact`; the Go templates and seed heredocs remain byte-identical. A safe incremental migration (`2026_08_30_000001_refresh_seed_agent_prompts_artifact_rules.php`) refreshes the four seed agents' stored system_prompt from the old text to the new one ONLY where the prompt still matches the old seed text exactly (user-edited prompts untouched), applied to the dev DB.

### Technical reasoning

The agent guidance reaches the LLM through four channels: the DB-stored system_prompt (seed heredoc, takes precedence over the Go fallback templates), the runtime-appended "## Tools" overview (already covered), the hardcoded skills blocks (were stale), and the tool schemas. The overview bullet alone was insufficient for detailed usage guidance, and the seed prompts took precedence over the Go templates, so all copies had to move together to avoid further drift. The exact-match refresh migration is non-destructive for user-edited agent definitions.

### Validation steps

- Go: `go test -count=1 ./...` exit 0; `-race` on orchestrator+skills (TestPromptGating baseline now expects the server-tools block present).
- Laravel: migration suite 69 passed / 303 assertions (new refresh test: old→new, user-modified untouched, idempotent).
- Dev DB: `make migrate` applied the refresh; the Demo Team orchestrator and researcher prompts now contain the register_artifact rule and the durable /artifact rule. Gateway rebuilt (the skill .md files are embedded at build time).
