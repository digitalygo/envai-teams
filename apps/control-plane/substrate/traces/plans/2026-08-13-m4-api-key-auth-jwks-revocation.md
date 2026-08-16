---
document_type: mycelium-plan
plan_id: 2026-08-13-m4-api-key-auth-jwks-revocation
status: completed
created_at: 2026-08-13
planner: planner
baseline_version: 1
execution_owner: orchestrator
execution_started_at: 2026-08-13
last_updated_at: 2026-08-14
---

# M4 api key JWT long lived, JWKS and immediate revocation

## Current execution snapshot

- **Status:** Completed.
- **Baseline identity:** `2026-08-13-m4-api-key-auth-jwks-revocation`, baseline version 1, planner handoff 2026-08-13.
- **Execution baseline:** Branch `features/chat-workspace-agents-team-auth` at commit `69513f6`, clean worktree.
- **Active phase:** None, all phases complete.
- **Last verified checkpoint:** 2026-08-14T05:40:00Z: aggregate verification and gates complete, plan closed.
- **Last successful checks:** `make test-laravel` 1578 passed, 1 risky, 0 failures, 4951 assertions; `go test -race -count=1 ./...` green; pint PASS 379 files.
- **Open blockers:** None.
- **Required approvals and gates:** All resolved. User approvals (design A, EdDSA, directive correction, reconciler with DB fallback) recorded in the planner baseline; quality gates PASS on m4-full-4, m4-slice2-4, m4-slice3-4, m4-slice4-1; cumulative security review PASS on m4-security-3.
- **Quality cursor:** `m4-slice4-1` PASS, artifact SHA-256 `ee8f767a6708ef160c928d65887ab834c24f79e2089f306a940960af43dbd4cd`.
- **Next action:** None. Handoff to the streaming and orchestration tasks when scheduled.
- **Open blockers:** None.
- **Required approvals and gates:** User approved design A (platform signing keys, kid `sig_<ulid>`), EdDSA algorithm, directive correction, and the per-minute Redis denylist reconciler with Go DB fallback on 2026-08-13. Remaining gates: incremental quality per slice, cumulative security review, aggregate verification.
- **Next action:** Orchestrator records the execution baseline, then delegates phase 1 (php-laravel-dev) and phase 3 (go-dev) in parallel.

## Planner baseline

### Problem statement

Task M4 requires shared authentication between the Laravel control plane and the Go execution plane. An external client must be able to create multiple long lived JWT api keys, restrict them by capability scope, and use them directly to open streams on Go without a short lived ticket and without a PHP introspection call per chunk. The control plane issues `envai_sk_<ulid><jwt>` values through `POST /api/v1/api-keys`, stores only metadata plus a token hash, exposes rotated public keys through `GET /.well-known/jwks.json`, and revokes keys immediately through `DELETE /api/v1/api-keys/{key_id}` plus a Redis `jti` denylist. The Go gateway validates the signature locally through a cached JWKS, checks expiry, the Redis denylist with a short local cache, and authorizes `workspace_id` plus `chat_id` ownership against Postgres with its limited role. A per-minute scheduled command reconciles the Redis denylist from the database, and Go falls back to the database when a `jti` is missing from Redis, so a revoked key can never keep working.

### Research and evidence

- `apps/control-plane/substrate/directives/auth/DRC-envai-aaas-auth-and-workspace-isolation.md`: api key model with `jti`, hash, `kid`, `exp`, `revoked_at`; JWT header and payload shape; `envai_sk_<ulid><jwt>` shown once; JWKS with `kid` rotation; Go validates locally via cached JWKS (refresh every 5 minutes), `exp`, Redis denylist (LRU around 10 seconds), then authorizes api key, workspace and chat ownership from Postgres; the JWT must carry no workspace or chat claim; the fixed capability scope is `completions:write`; the completions metadata only rule.
- `docs/envai-aaas-infra.md` §5 and §8: creation flow with configurable expiry (30 days, 90 days, 1 year, never), header and payload example, revocation writing `jti` into the Redis denylist, the five step Go handshake validation, `api_keys` among the Go readable tables (at least `jti` and `revoked_at`), no separate ticket endpoint, the same key valid for both Laravel and Go.
- `AGENTS.md` and `docs/envai-aaas-progetto.md`: single Postgres with migrations owned by Laravel only, Go connects through pgbouncer with a limited role, canonical paths under `/api/v1`, `/.well-known/jwks.json` as public exception.
- Current repository state verified on branch `features/chat-workspace-agents-team-auth` at commit `69513f6` (M3 delivered and committed): action-first CRUD for workspaces, chats, agents, teams, models with session `auth` middleware as the temporary boundary; `HasPrefixedUlid` trait with prefixes `usr`, `wsp`, `cht`, `agt`, `team`; Pest coverage above 90 percent per class; `docs/openapi.yaml` documents the surface; the Go gateway router registers the three streaming paths as `notImplemented` stubs and only depends on `chi`; compose already provides `scheduler` (`php artisan schedule:work`), gateway env `JWKS_URL`, `REDIS_URL`, `DATABASE_URL` (pgbouncer), and a `redis` service.
- The M3 plan ledger defines the operating conventions: quality slices per phase with frozen package hashes, pint and full-suite verification, cumulative security review, operation record at closure.

### Hypotheses, decisions, and rationale

Design decisions approved by the user on 2026-08-13:

1. Two new models. `ApiKey` (`api_keys`, prefix `key`, so `jti` is `key_<ulid>`) and `SigningKey` (`signing_keys`, prefix `sig`, so `kid` is `sig_<ulid>`). Platform signing keys (design A), not one keypair per api key: the JWKS stays tiny, and rotation is an explicit ceremony where one active key signs new tokens and retired keys stay published until their tokens expire.
2. `api_keys` columns: `id` (`key_<ulid>`, also the `jti`), `user_id` (owner, `sub` in claims), `name`, `scopes` jsonb, `token_hash` (sha256 hex of the signed JWT as transmitted), `kid` (`sig_<ulid>` of the signing key), `expires_at` nullable timestamptz (null means valid until revocation), `revoked_at` nullable timestamptz, timestamps. Indexes: unique `(id, user_id)`, `(user_id, created_at, id)`, `(revoked_at)`. The plaintext token is never persisted.
3. `signing_keys` columns: `id` (`sig_<ulid>`, the `kid`), `algorithm` (default `EdDSA`), `public_key` (PEM SPKI), `private_key` (PEM PKCS#8 encrypted with the Laravel crypt facade), `is_active` boolean with a partial unique index allowing exactly one active key, `activated_at` nullable, timestamps. No migration seed: key material is per environment secret data generated lazily at runtime by the signing service, not deterministically seedable data.
4. Signature algorithm EdDSA (Ed25519). The user explicitly approved deviating from the directive (which names RS256) and asked to correct the directive. JWT header `{alg: EdDSA, kid: sig_<ulid>}`; payload `{sub: usr_<ulid>, jti: key_<ulid>, scopes: [...], iat, exp}` with `exp` omitted when the key never expires. JWKS entry `{kty: OKP, crv: Ed25519, x, kid, use: sig, alg: EdDSA}`. The token string is `envai_sk_<ulid><jwt>` where `<ulid>` is the 26 character raw ULID portion of the api key id, shown once.
5. `POST /api/v1/api-keys` accepts `name`, optional `scopes` (validated against the fixed capability set, default `["completions:write"]`), and `expires_at` as an enum of `30d`, `90d`, `1y`, `never` (default `30d`). Response 201 with key metadata and the `token` field shown once. `GET /api/v1/api-keys` lists the caller's keys without the token. `DELETE /api/v1/api-keys/{key_id}` revokes: sets `revoked_at`, writes the `jti` into the Redis denylist set, and returns 204. All three endpoints sit behind the existing session `auth` middleware like the other control plane CRUD surfaces. `GET /.well-known/jwks.json` is public, bound in `routes/web.php` to an action, serving all public keys with their `kid`.
6. Redis denylist as a set (`envai-auth:denied-jti` style literal key on a dedicated Redis connection with an explicit short prefix, so the Go side knows the exact key name without importing Laravel prefix conventions). Laravel writes on revocation; a scheduled command `api-keys:sync-deny-list` runs every minute (`withoutOverlapping`) and reconciles the set from `api_keys.revoked_at`, adding missing and removing stale entries. The `scheduler` compose service already exists, so no infrastructure change is needed.
7. Go `internal/auth` package: hand rolled JWT parsing and Ed25519 verification with the standard library (no external JWT dependency), JWKS provider with 5 minute cache and one refresh retry on unknown `kid`, `exp` check when present, `completions:write` scope check, Redis denylist check with a local LRU around 10 seconds that never replaces the Redis verification, and database fallback on Redis miss or Redis failure. Database authorization: api key exists by `jti`, `revoked_at` null, owner equals `sub`; `workspace_id` owned by `sub`; `chat_id` belongs to that workspace. Stable unauthenticated and permission errors mirror the directive edge cases. New dependencies: `jackc/pgx/v5` (pgxpool), `redis/go-redis/v9`, test only `alicebob/miniredis/v2` and a pgx mock. Middleware extracts the bearer (stripping `envai_sk_<ulid>`), validates, and injects the identity into the request context; the three streaming handlers remain stubs because the streaming implementation belongs to the next tasks, but the middleware must already run on them so revocation blocks the gateway immediately.
8. Directive and documentation correction: `DRC-envai-aaas-auth-and-workspace-isolation.md` switches RS256 to EdDSA, `kid: key_<ulid>` to `kid: sig_<ulid>`, names the full stored column set, and documents the platform signing key design, the reconciler and the Go database fallback. `docs/envai-aaas-infra.md` §5 gets the same alignment. `docs/openapi.yaml` documents the three api key operations and the JWKS endpoint; `packages/contracts/README.md` surface list is updated accordingly.

### Planned phases

Phase ordering rationale: the data layer must exist before the Laravel auth surface and services; the Go adapter only depends on the locked contract (token format, JWKS shape, denylist key) so it can start in parallel with the Laravel data layer. Laravel endpoints and tests follow the data layer. Documentation and the directive correction close the surface once the behavior is verified. Quality gates run per slice and the cumulative security review runs at the end.

#### Phase 1: data layer

- **Objective:** Migrations, Eloquent models, factories, and unit tests for `api_keys` and `signing_keys`.
- **Planner predictions:** Two new incremental migrations under `apps/control-plane/database/migrations` matching decisions 2 and 3, including the partial unique index on `signing_keys.is_active`. New models `ApiKey` (prefix `key`) and `SigningKey` (prefix `sig`) in `app/Models` using `HasPrefixedUlid`, with casts for `scopes` array and the two nullable dates, relations to `User`, and factories. Unit tests for schema, prefixes, casts, relations, and the factory behavior. No seed rows: key material is runtime generated secret data.
- **Proposed steps:** Create the two migrations in dependency order (`signing_keys` first only if referenced; no foreign key planned between them, `api_keys.kid` stays a soft reference because signing keys can be rotated and retired). Implement models with relations, casts, and fillable guards. Implement factories. Add unit tests. Run migrations fresh and the unit selection.
- **Predicted verification:** `make migrate-fresh` succeeds; targeted Pest unit selection passes with high coverage on both models; `make pint` clean on touched files.
- **Completion criterion:** Orchestrator independently runs `make migrate-fresh`, the unit selection, and inspects the migration and model diffs.

#### Phase 2: api key endpoints, signing service, JWKS and reconciler

- **Objective:** `POST`/`GET`/`DELETE /api/v1/api-keys`, `GET /.well-known/jwks.json`, EdDSA signing service, Redis denylist writes, and the per-minute reconciler command.
- **Planner predictions:** `SigningKeyService` (lazy active key bootstrap via openssl Ed25519 keygen, JWT signing, JWKS document composition), `ApiKeyService` (create with token assembly `envai_sk_<ulid><jwt>`, sha256 token hash, revoke with Redis write). Actions `StoreApiKeyAction`, `IndexApiKeyAction`, `DeleteApiKeyAction` plus `JwksAction` bound at `/.well-known/jwks.json` in `routes/web.php`; versioned form requests, `ApiKeyPolicy` (owner isolation), `ApiKeyResource`/`ApiKeyCollection` (token only in the store response). Route group `api-keys` with `auth` middleware registered in `routes/api.php`. Validation: `name` required, `scopes` optional list restricted to the fixed capability values with default `["completions:write"]`, `expires_at` enum `30d|90d|1y|never` default `30d`, `user_id` prohibited. Console command `api-keys:sync-deny-list` doing the full reconcile of the denylist set and scheduled `everyMinute()->withoutOverlapping()` in `routes/console.php`. Dedicated Redis connection `denylist` with a fixed literal prefix so the key name is stable across Laravel and Go. Pest feature tests covering creation, token shown once, record without plaintext, the four expiry choices, revocation blocking plus Redis write, JWKS content with `kid` rotation, scope validation, ownership isolation, and the reconciler command.
- **Proposed steps:** Implement services, generate the action triplets through `php artisan make:action-request`, register routes, implement policy, resources, validation, the JWKS action, the console command and schedule, then expand Pest tests to the M3 coverage bar.
- **Predicted verification:** Targeted Pest feature selection passes with high coverage on all new classes; `route:list` shows the three api key routes plus the web jwks route; the reconciler command round trips against the Redis service in the compose stack; pint clean.
- **Completion criterion:** Orchestrator independently runs the selection, checks `route:list`, exercises the reconciler, and inspects the diff for the token never persisted rule.

#### Phase 3: Go auth adapter

- **Objective:** `internal/auth` package validating bearer tokens end to end and wiring an auth middleware on the three streaming routes.
- **Planner predictions:** New files under `apps/execution-plane/internal/auth`: jwt parsing and Ed25519 verification with stdlib, claims model, JWKS provider with 5 minute TTL and unknown `kid` refresh retry, revocation checker with Redis set lookup and local LRU around 10 seconds, database authorizer with pgxpool queries for `api_keys`, `workspaces`, `chats`, and a middleware constructing the request context identity. Router wiring in `internal/gateway` with env config `JWKS_URL`, `REDIS_URL`, `DATABASE_URL`, `DENY_LIST_KEY`. Dependencies `jackc/pgx/v5` and `redis/go-redis/v9`; test dependencies `alicebob/miniredis/v2` and a pgx mock. Tests: valid token, tampered signature, unknown kid refresh retry, expired key, key without exp, revoked key blocked immediately, workspace owned or not owned, chat inside or outside the requested workspace, missing capability scope. The streaming handlers stay stubs but sit behind the auth middleware.
- **Proposed steps:** Add dependencies, implement the package bottom up (jwt, jwks, revocation, database authorizer, middleware), wire the router, write table driven tests with httptest, miniredis and the pgx mock.
- **Predicted verification:** `make test-go` passes with the new auth tests; `go vet ./...` clean; gateway builds in the compose image.
- **Completion criterion:** Orchestrator independently runs `make test-go`, inspects the auth diff, and confirms no HTTP call to the control plane exists in the per request path (only the cached JWKS fetch).

#### Phase 4: directive correction and documentation

- **Objective:** Directive, infra document, OpenAPI contract and contracts README aligned with the delivered surface.
- **Planner predictions:** `DRC-envai-aaas-auth-and-workspace-isolation.md` corrected to EdDSA, `sig_` kid, full stored column set, platform signing keys, reconciler and Go database fallback. `docs/envai-aaas-infra.md` §5 aligned the same way. `docs/openapi.yaml` gains the three api key operations with schemas and the JWKS endpoint; `packages/contracts/README.md` surface list updated.
- **Proposed steps:** Delegate the documentation updates with the verified endpoint surface as input; validate the OpenAPI parse.
- **Predicted verification:** OpenAPI document parses as 3.1 with all references resolvable; directive and infra diffs limited to the agreed corrections.
- **Completion criterion:** Orchestrator inspects the documentation diff and validates the OpenAPI parse.

#### Phase 5: aggregate verification and gates

- **Objective:** Full suite verification, incremental quality gates, cumulative security gate, operation record.
- **Planner predictions:** `make test-laravel` matches or improves the pre execution baseline; `make test-go` passes; pint clean; quality gate PASS per slice; cumulative security review PASS (auth surface, so a dedicated security reviewer is required).
- **Proposed steps:** Orchestrator runs aggregate checks, freezes quality packages per slice, runs the cumulative security package, writes the operation record, and closes this plan.
- **Predicted verification:** Commands and verdicts recorded in the execution ledger.
- **Completion criterion:** All gates PASS and the closure evidence section is complete.

## Execution ledger

### Ledger rules

Checkpoints are append-only and record only material events with evidence labels: planner prediction, subagent claim, orchestrator finding, independently verified fact. Phase completion requires independently verified checks, not subagent claims alone.

### Phase 1 execution checkpoints

#### Checkpoint 2026-08-13T23:55:00Z: execution baseline validated

- **Event:** Execution start; repository baseline validated against planner predictions; phase 1 and phase 3 delegation launched.
- **Planner prediction:** M3 state on branch `features/chat-workspace-agents-team-auth`, action-first CRUD with session auth boundary, Go gateway router with three streaming stubs and only `chi` as dependency.
- **Subagent claims:** None.
- **Orchestrator finding:** Worktree clean at commit `69513f6` (the plan document is the only untracked file, excluded from review packages). Referenced directive, infra document, M3 plan ledger, routes, bootstrap, actions, requests, policies, models, compose and Makefile inspected directly. `make test-go` inside the gateway container fails because the runtime image (alpine:3.20) has no Go toolchain; host Go 1.25.6 is available and the module targets Go 1.23, so Go verification runs on the host for this session.
- **Independently verified facts:** `git status --porcelain` shows only the plan file; `make test-laravel` 1449 passed, 1 risky, 0 failures, 4553 assertions (identical to the M3 closure baseline); `go test ./...` on the host: gateway package ok, remaining packages without test files. Compose stack already running with pgsql, redis, pgbouncer, scheduler, gateway.
- **Decision and impact:** Baseline fully green; any new failure during M4 is a regression attributable to this work. Quality cursor set to commit `69513f6`.
- **Next action:** Delegate phase 1 (php-laravel-dev) and phase 3 (go-dev) in parallel.

#### Checkpoint 2026-08-14T00:40:00Z: phases 1 and 3 complete, corrections applied, ready for quality gate

- **Event:** Data layer (phase 1) and Go auth adapter (phase 3) implemented, orchestrator inspected both, one Go correction applied.
- **Planner prediction:** Two migrations with partial unique index, two models with prefixed ULIDs, factories, unit tests; Go internal/auth with JWKS cache, denylist plus LRU, database authorization and middleware, deps pgx and go-redis.
- **Subagent claims:** Phase 1: 8 files, 24 tests passing, 100% coverage on both models, partial index via raw statement because the Laravel 13 builder lacks partial index support. Phase 3: 13 new files plus router wiring, 71 tests, race clean, deps pinned to Go 1.23 compatibility, six deviations declared (double fetch semantics, 400/503 error types, go.mod normalization, router test updates, lazy redis default, SIsMember signature).
- **Orchestrator finding:** Read every phase 1 file: schema, indexes, casts, hidden attributes and tests conform to the approved design. Read the Go package file by file: JWT parsing and EdDSA verification, JWKS TTL and retry, revocation checker with DB fallback, authorizer queries, middleware and router wiring all conform. Found one real deviation in jwks.go: an unknown kid on a fresh document triggered two refresh fetches instead of the required single refresh-retry. Delegated the correction; the go-dev restructured Key() with an explicit fresh flag and pinned exact fetch counts in five tests. Also independently flagged the ensureActive first-boot race and the expires_at default mismatch, both delegated as corrections in phase 2's slice.
- **Independently verified facts:** `go test -race -count=1 ./...` green on both packages; `go vet`, `go build`, `gofmt -l` clean; fresh migration applied; targeted Laravel model tests 24 passed, 48 assertions; models at 100% coverage; pint clean. Git status contains only the intended files.
- **Decision and impact:** Phases 1 and 3 code is final modulo the quality gate verdict. Slice 1 quality package covers the phase 1 and phase 3 delta; the phase 2 delta becomes slice 2.
- **Next action:** Freeze the slice 1 quality package and run the quality gate.

### Phase 2 execution checkpoints

#### Checkpoint 2026-08-14T01:30:00Z: phase 2 complete with two corrections, ready for quality gate

- **Event:** Laravel auth surface (services, guard, endpoints, JWKS, reconciler) implemented; orchestrator inspection found two deviations, both corrected.
- **Planner prediction:** SigningKeyService and ApiKeyService, three api key endpoints plus JWKS action, api-key guard, denylist reconciler every minute, Pest coverage at the M3 bar.
- **Subagent claims:** 21 new files plus 7 modified config/route/provider files; 118 targeted tests passing; full suite 1567 passed, 1 risky; per-class coverage 100% on all new classes; deviations: JwtCodec split for testability, token field inside data wrapper via resolve() merge, coverage filter extended for filenames not matched by the mandated pattern.
- **Orchestrator finding:** Inspected services, guard, actions, requests, policy, resource, command, config and route diffs file by file. Found two real deviations: StoreApiKeyAction defaulted an omitted expires_at to `never` while the frozen plan specifies `30d`; and SigningKeyService::ensureActive had a first-boot race where two concurrent creators would surface the partial unique index violation as a 500. Both delegated as corrections: default now `30d` with tests pinning the four enum behaviors; createActive now catches SQLSTATE 23505 inside a savepoint transaction, re-queries the winning active row, and retries once with deterministic tests. The api-key guard correctly accepts retired signing keys (outstanding tokens must keep verifying) and checks alg, exp, revocation and expiry.
- **Independently verified facts:** Targeted selection 118 passed, 352 assertions after corrections (106 passed on the mandated filter); full suite `make test-laravel` 1571 passed, 1 risky, 0 failures, 4922 assertions; route:list shows POST/GET/DELETE api/v1/api-keys and the public jwks route with the auth fallback applied to workspaces/agents/teams/models; pint --test PASS on 379 files.
- **Decision and impact:** Phase 2 code is final modulo the quality gate verdict. Slice 2 quality package covers the phase 2 delta.
- **Next action:** Freeze the slice 1 and slice 2 quality packages and run the quality gates.

### Phase 3 execution checkpoints

#### Checkpoint 2026-08-14T03:50:00Z: phase 4 complete, quality gates PASS on full package and docs slice

- **Event:** Documentation and directive correction delivered; both quality gates PASS; corrections applied across the session recorded.
- **Planner prediction:** Directive corrected to EdDSA and sig_ kid, infra §5 aligned, OpenAPI documenting the api key surface and JWKS.
- **Subagent claims:** Five files changed (+328/-20 then example fixes); directive structure preserved; OpenAPI validated with python PyYAML plus targeted assertions; swagger-cli unavailable locally.
- **Orchestrator finding:** Read the full directive diff: EdDSA, sig_ kid, full stored column set, platform signing key design, positive-only revocation cache, DB fallback and reconciler paragraphs, acceptance criteria aligned. Independently found and corrected three OpenAPI issues across quality gate rounds: the JWKS path needed a path-level servers override (real endpoint is at root, not under /api/v1), the token example was a two-segment placeholder (now a real three-segment Ed25519-signed JWT consistent with the document's kid and claims), the Jwk.x example was 34 bytes instead of 32 (now a real 43-char Ed25519 public key), and the expires_at example was aligned with the token exp. Quality gate FAIL cycles were package-evidence or example-validity issues only; no code changed.
- **Independently verified facts:** Python PyYAML: openapi 3.1.0, 20 paths, 57 schemas, 19 parameters, 9 responses, 85 unique refs all resolved, targeted example assertions passed; js-yaml second parse OK; git diff --check clean; grep confirms zero RS256 and zero kid key_ header references in the five files; numstat matches the frozen counts. Quality gate PASS on m4-slice2-4 (hash 2c1edfbaae03a2d317eb743928f7fbf86f1fec390798f0bbf6c4fd07ad8a596c).
- **Decision and impact:** Quality cursor advanced to m4-slice2-4. All five planned implementation/documentation phases now pass their quality gates.
- **Next action:** Final aggregate verification, cumulative security package and dedicated security review, then operation record and plan closure.

### Phase 5 execution checkpoints

#### Checkpoint 2026-08-14T05:40:00Z: aggregate verification and gates complete, plan closed

- **Event:** Final aggregate verification run; cumulative security gate PASS after two corrective cycles; operation record written; plan closed. All phases complete.
- **Planner prediction:** Full suite matches or improves the baseline; quality gates PASS per slice; cumulative security review PASS; operation record and closure.
- **Subagent claims:** Security reviewer first verdict BLOCKED (m4-security-1) with three findings: unknown-kid JWKS fetch DoS, unbounded body buffering, unbounded revocation cache. After corrections and quality gates, second verdict BLOCKED (m4-security-2) with two findings: JWKS refresh cancellation poisoning and a frozen-snapshot omission. Third verdict PASS (m4-security-3) after the final corrections.
- **Orchestrator finding:** Every security finding was verified as a real defect and corrected without changing the approved behavior contract: JWKS client restructured (no network under mutex, in-flight dedup, refresh cooldown, caller-detached fetch context), middleware gained MaxBytesReader with a 413 contract, revocation cache became capacity-bounded with FIFO eviction and eager inclusive expiry sweeping, and the cooldown zero-disable plus env parsing were pinned by tests. Each correction went through its own quality gate (m4-slice3-4 and m4-slice4-1 PASS). The frozen cumulative package was re-frozen and its hash recomputed against the worktree immediately before the final review.
- **Independently verified facts:** Final `make test-laravel` 1578 passed, 1 risky (pre-existing), 0 failures, 4951 assertions; `go test -race -count=1 ./...` green; go vet/build/gofmt clean; pint PASS 379 files; OpenAPI 3.1.0 valid (20 paths, 57 schemas, 85 refs); cumulative security package SHA-256 `08ac82161c28c735cd01824a7e95cf97b4b745562b0f7b859360b8cf7eb1741d` recomputed identical to the frozen artifact; 64 files in the package; security verdict PASS valid against the unchanged hash.
- **Decision and impact:** M4 definition of done satisfied: api key endpoints and JWKS documented in OpenAPI; Laravel feature tests and Go validation tests pass; no stream request requires an HTTP call from Go to Laravel for auth (only the 5-minute JWKS cache refresh); keys and claims follow the corrected directive.
- **Next action:** None. Handoff to the streaming and orchestration tasks when scheduled.

## Plan-variation ledger

### Variation V-001: security-driven hardening beyond the planner baseline

- **Baseline reference:** Phase 3 predictions listed a plain JWKS cache, a denylist LRU around 10 seconds, and middleware body extraction; no DoS or memory-bounds hardening was predicted.
- **Discovered evidence:** The cumulative security review BLOCKED twice (m4-security-1 and m4-security-2): unknown-kid JWKS fetch amplification, unbounded POST body buffering, unbounded revocation cache, JWKS refresh cancellation poisoning.
- **Decision:** Accepted corrections: in-flight refresh dedup plus a 10-second refresh cooldown (zero disables), MaxBytesReader with env limit and 413 contract, capacity-bounded FIFO positive-only cache with eager inclusive expiry sweeping, caller-detached fetch context with cancellation-error suppression in the cooldown replay. No behavioral requirement changed; the directive's observable contract (5-minute JWKS refresh, immediate revocation, stable errors) was preserved.
- **Scope and downstream impact:** Six Go files changed across three correction cycles, each passing its own quality gate; the cumulative security package was re-frozen after each cycle.
- **Approval:** Not required: the corrections preserve the approved requirements and behavior.
- **Resolution:** Checkpoint 2026-08-14T05:40:00Z; security verdict PASS on m4-security-3.

### Variation V-002: default expires_at deviation corrected to the frozen baseline

- **Baseline reference:** Planner baseline decision 5: expires_at enum default `30d`.
- **Discovered evidence:** The phase 2 implementation defaulted an omitted expires_at to `never`.
- **Decision:** Corrected to `30d` with tests pinning the four enum behaviors; `never` remains available explicitly.
- **Scope and downstream impact:** StoreApiKeyAction and its feature test changed; OpenAPI documents the 30d default consistently.
- **Approval:** Not required: restoration of the frozen baseline.
- **Resolution:** Checkpoint 2026-08-14T01:30:00Z; quality gate m4-full-4 PASS.

## Closure evidence

### Final outcome

Task M4 delivered and closed on branch `features/chat-workspace-agents-team-auth` (commit base `69513f6`). 64 files in the cumulative delta: 2 migrations, 2 models, 2 factories, 3 auth services, 1 guard, 1 policy, 1 console command, 4 actions, 4 form requests, 2 resources, 7 config/route/provider changes, 12 PHP test files, 13 Go auth files plus router wiring and dependency manifests, and 5 documentation files (corrected directive, infra and prodotto docs, OpenAPI contract, contracts README). All five planned phases completed with independently verified checks, quality gates and a dedicated security review.

### Quality and security evidence

- Quality gates: m4-full-4 PASS `da370bc1d58e921c464764e9a87cc8db4133196c4ab920238f53fd6db3621e26` (58 files), m4-slice2-4 PASS `2c1edfbaae03a2d317eb743928f7fbf86f1fec390798f0bbf6c4fd07ad8a596c` (5 doc files), m4-slice3-4 PASS `632ab978d8864311a4ad544bc3e72cd71776c1813cebb4651f62e1bf702ed0d7` (security corrections), m4-slice4-1 PASS `ee8f767a6708ef160c928d65887ab834c24f79e2089f306a940960af43dbd4cd` (cancellation poisoning fix).
- Security reviews: m4-security-1 BLOCKED (JWKS fetch DoS, unbounded body read, unbounded revocation cache), m4-security-2 BLOCKED (refresh cancellation poisoning, snapshot omission), m4-security-3 PASS on package SHA-256 `08ac82161c28c735cd01824a7e95cf97b4b745562b0f7b859360b8cf7eb1741d`, hash recomputed and identical immediately before closure.
- Full suite: `make test-laravel` 1578 passed, 1 risky (pre-existing), 0 failures, 4951 assertions; `go test -race -count=1 ./...` green; go vet/build/gofmt clean; statement coverage internal/auth 89.2%, internal/gateway 90.0%; Laravel new-class coverage 100%; pint PASS 379 files; OpenAPI 3.1.0 valid (20 paths, 57 schemas, 85 refs).
- Scanner note: gitleaks, trufflehog and semgrep unavailable on this machine; grep-based PEM/secret checks found no committed real key material.

### Operation record

- `substrate/traces/operations/2026-08-14-api-key-auth-jwks-revocation.md`
