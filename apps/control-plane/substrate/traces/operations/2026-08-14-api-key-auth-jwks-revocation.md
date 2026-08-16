---
status: completed
created_at: 2026-08-14
files_edited:
  - apps/control-plane/database/migrations/2026_08_13_000001_create_api_keys_table.php
  - apps/control-plane/database/migrations/2026_08_13_000002_create_signing_keys_table.php
  - apps/control-plane/app/Models/ApiKey.php
  - apps/control-plane/app/Models/SigningKey.php
  - apps/control-plane/database/factories/ApiKeyFactory.php
  - apps/control-plane/database/factories/SigningKeyFactory.php
  - apps/control-plane/app/Services/Auth/JwtCodec.php
  - apps/control-plane/app/Services/Auth/SigningKeyService.php
  - apps/control-plane/app/Services/Auth/ApiKeyService.php
  - apps/control-plane/app/Auth/ApiKeyGuard.php
  - apps/control-plane/app/Policies/ApiKeyPolicy.php
  - apps/control-plane/app/Console/Commands/SyncApiKeyDenyList.php
  - apps/control-plane/app/Actions/v1/ApiKey/StoreApiKeyAction.php
  - apps/control-plane/app/Actions/v1/ApiKey/IndexApiKeyAction.php
  - apps/control-plane/app/Actions/v1/ApiKey/DeleteApiKeyAction.php
  - apps/control-plane/app/Actions/v1/System/JwksSystemAction.php
  - apps/control-plane/app/Http/Requests/v1/ApiKey/StoreApiKeyRequest.php
  - apps/control-plane/app/Http/Requests/v1/ApiKey/IndexApiKeyRequest.php
  - apps/control-plane/app/Http/Requests/v1/ApiKey/DeleteApiKeyRequest.php
  - apps/control-plane/app/Http/Requests/v1/System/JwksSystemRequest.php
  - apps/control-plane/app/Http/Resources/v1/ApiKey/ApiKeyResource.php
  - apps/control-plane/app/Http/Resources/v1/ApiKey/ApiKeyCollection.php
  - apps/control-plane/app/Providers/AppServiceProvider.php
  - apps/control-plane/config/auth.php
  - apps/control-plane/config/database.php
  - apps/control-plane/config/envai.php
  - apps/control-plane/routes/api.php
  - apps/control-plane/routes/console.php
  - apps/control-plane/routes/web.php
  - apps/execution-plane/internal/auth/config.go
  - apps/execution-plane/internal/auth/jwt.go
  - apps/execution-plane/internal/auth/jwks.go
  - apps/execution-plane/internal/auth/revocation.go
  - apps/execution-plane/internal/auth/database.go
  - apps/execution-plane/internal/auth/middleware.go
  - apps/execution-plane/internal/gateway/router.go
  - apps/control-plane/substrate/directives/auth/DRC-envai-aaas-auth-and-workspace-isolation.md
  - docs/envai-aaas-infra.md
  - docs/envai-aaas-progetto.md
  - docs/openapi.yaml
  - packages/contracts/README.md
rationale: [Task M4 delivered end to end: long lived JWT api keys, JWKS with rotation, immediate revocation via Redis denylist plus per-minute reconciler, Go local validation without per-chunk Laravel calls, and the user-approved directive correction from RS256 to EdDSA with platform signing keys.]
supporting_docs:
  - substrate/traces/plans/2026-08-13-m4-api-key-auth-jwks-revocation.md
  - substrate/directives/auth/DRC-envai-aaas-auth-and-workspace-isolation.md
  - docs/envai-aaas-infra.md
---

# M4 api key JWT, JWKS e revoca immediata

## Summary of changes

Task M4 delivered shared authentication between the Laravel control plane and the Go execution plane. The control plane now issues long lived JWT api keys (`POST /api/v1/api-keys`) as `envai_sk_<ulid><jwt>` signed with EdDSA, stores only metadata plus a sha256 token hash, publishes `GET /.well-known/jwks.json` with rotated platform signing keys (`sig_<ulid>`), revokes keys with `DELETE /api/v1/api-keys/{key_id}` writing the `jti` to a Redis denylist set reconciled every minute from Postgres. The Go gateway validates the bearer locally (cached JWKS, exp, positive-only denylist cache with database fallback, workspace and chat ownership from Postgres) before the streaming stubs. The auth directive was corrected from RS256 to EdDSA as explicitly approved by the user.

## Technical reasoning

The directive originally mandated RS256 with `key_` prefixed kids. The user approved design A (platform signing keys with `sig_` kid prefix) and EdDSA (Ed25519) instead, and asked to correct the directive. Ed25519 gives smaller tokens, cheaper keygen and simpler constant-time verification with stdlib support on both planes (OpenSSL on PHP 8.5, `crypto/ed25519` on Go). Platform signing keys keep the JWKS small and make rotation an explicit ceremony; retired keys stay published so outstanding tokens keep verifying. The Redis denylist set (literal key `envai-auth:denied-jti`, shared with Go through a dedicated prefix-less Laravel connection) is the hot revocation path; Go caches only positive verdicts (revocation is permanent) and always falls back to the `api_keys` row on miss or error, so a revoked key stops working immediately and Redis loss never fails open. The `api-keys:sync-deny-list` command reconciles the set from Postgres every minute as the safety net for lost writes or Redis restarts. The same key is usable on Laravel itself through the `api-key` request guard wired as `auth:web,api-key` fallback on the protected surfaces. The security review added hardening without changing the contract: JWKS refresh dedup with cooldown and caller-detached fetch context, a bounded positive-only revocation cache, and a body size bound on streaming requests.

## Impact assessment

- Workspaces, chats, agents, teams and models routes now accept session or api key authentication; existing session-based tests remain green.
- Go auth validation is fully local: no HTTP call to Laravel per stream request, only the 5-minute JWKS refresh with a 10-second cooldown.
- The directive, infra and prodotto documents now describe EdDSA, `sig_` kids, the reconciler and the database fallback; OpenAPI documents the api key surface and the JWKS endpoint.
- Future tasks (streaming implementation) inherit a validated auth middleware on the three streaming routes; the handlers remain stubs behind it.

## Validation steps

- Read and inspected every delta file across phases; corrections were delegated and re-verified (expiry default `30d`, ensureActive race recovery, JWKS fetch contract, revocation cache semantics, deterministic tests).
- Quality gates: m4-full-4 PASS, m4-slice2-4 PASS, m4-slice3-4 PASS, m4-slice4-1 PASS (hashes recorded in the plan ledger).
- Security reviews: m4-security-1 and m4-security-2 BLOCKED with five real findings, all corrected and quality-gated; m4-security-3 PASS on package SHA-256 `08ac82161c28c735cd01824a7e95cf97b4b745562b0f7b859360b8cf7eb1741d`, hash recomputed immediately before closure.
- Commands: `make test-laravel` 1578 passed, 1 risky (pre-existing), 0 failures, 4951 assertions; `go test -race -count=1 ./...` green; go vet/build/gofmt clean; statement coverage internal/auth 89.2%, internal/gateway 90.0%; Laravel new-class coverage 100%; pint PASS 379 files; OpenAPI 3.1.0 valid with 20 paths, 57 schemas and 85 resolved references.
- Limitations: no live cross-plane end-to-end test yet (both planes implement the same documented wire format and verify signatures against their native crypto); gitleaks, trufflehog and semgrep unavailable on this machine; Go tests run on the host toolchain because the gateway runtime image has no Go binary.

## Update 2026-08-14: dev:api-key local test command

- Summary: added `dev:api-key` (app/Console/Commands/DevApiKey.php) plus its Pest feature test. The command runs only in local and testing environments, creates a user with a unique `dev+<ulid>@example.com` email (factory password `password`) and an api key through the existing ApiKeyService, and prints the token exactly once in a ready-to-use curl line.
- Technical reasoning: bootstrap api keys for local gateway testing without a dashboard session; the environment guard keeps it out of production/staging; the printed token is the same envai_sk format the Go gateway validates.
- Impact assessment: no new surface outside the artisan CLI; nothing scheduled; no Redis interaction; the token is never persisted in plaintext (ApiKeyService stores only the sha256 hash).
- Validation steps: 6 Pest tests, 34 assertions (refusal outside local/testing, creation, exactly one envai_sk_ occurrence in output, guard authentication of the printed token, never/30d expiry claims, consecutive-run uniqueness); coverage DevApiKey 100%; pint PASS 381 files; full suite 1584 passed, 1 risky (pre-existing), 0 failures; quality gate m4-slice5-2 PASS (hash 87f0b43e23880708374583be4c47810f9286401db3204a315a6cb89329b4418c); cumulative security package re-frozen (m4-security-4, 66 files, hash e38653c7cc1ce0b7db61296f2d6d9ef759bf606e883a9e784f2660602624c366) with direct security review PASS (no blocking findings; optional note: an invalid --expires-in value silently falls back to a never-expiring key, acceptable for a local-only tool).

## Update 2026-08-14: dev:team-default command

- Summary: added `dev:team-default` (app/Console/Commands/DevTeamDefault.php) plus its Pest feature test. Local and testing environments only, the command idempotently creates the platform default team: a dedicated platform user (`platform-default@example.com`), one orchestrator agent definition (mode `primary`, verified against the M3 conventions), two subagent definitions (`researcher`, `coder`, mode `subagent`), the team row named from `config('envai.default_team.display_name')` with `orchestrator_id` set, and the two `team_agents` pivot rows (positions 0 and 1, role `leaf`). Re-runs reuse the same rows and report the existing team without duplicating.
- Technical reasoning: bootstrap the platform default team that Go resolves when `chat.team_id` is null, following the M3 team shape (orchestrator plus members via `team_agents`); find-or-create by `(user_id, name)` with a fixed platform user email keeps re-runs deterministic; the runtime system prompts live in Go, so stored prompts are short placeholders.
- Impact assessment: no new HTTP surface, nothing scheduled, no Redis interaction; the command only writes teams/agent_definitions/team_agents/one user row; guarded to local and testing environments.
- Validation steps: 4 Pest tests, 43 assertions (refusal outside local/testing, first-run shape, re-run idempotency, output ids and alias); coverage DevTeamDefault 100%; pint PASS on the two files; full suite 1588 passed, 1 risky (pre-existing), 0 failures, 5028 assertions; quality gate m4-slice6-1 PASS (hash 642c5090902d0e62fb9774edcbb8ba579e6b1cec6a5af351577cf2debe7256c2); cumulative security package re-frozen (m4-security-5, 68 files, hash dde9fb7badbab734808a051ad80b1d5b2821d0463551c9f1509148a39ae3c9d5) with direct security review PASS (no blocking findings; the command takes no input options and is CLI-only, guarded to local/testing).
