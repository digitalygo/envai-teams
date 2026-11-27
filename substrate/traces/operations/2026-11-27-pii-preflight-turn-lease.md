---
status: completed
created_at: 2026-11-27
files_edited:
  - apps/execution-plane/internal/chat/chat.go
  - apps/execution-plane/internal/chat/privacy.go
  - apps/execution-plane/internal/chat/privacy_lease_test.go
  - apps/execution-plane/internal/orchestrator/lifecycle.go
  - apps/execution-plane/internal/orchestrator/runtime.go
  - apps/execution-plane/internal/orchestrator/turn_journal.go
rationale:
  - Keep the same durable turn claim renewed while the PII analyzer is responding.
supporting_docs:
  - ../../../apps/control-plane/substrate/directives/security/DRC-opt-in-pii-anonymization.md
  - ../../../docs/execution-usage-recovery.md
  - ./2026-11-27-console-test-chat-pii-opt-in.md
  - ./2026-11-26-envai-teams-verda-local-startup.md
---

# Turn lease renewal during PII preflight

## Summary of changes

The isolated console smoke turn ended after 90 seconds with `owner_lease_expired`. The gateway previously postponed turn-claim renewal until blocking PII preflight returned. Local commit `0708d8e` starts the existing renewal loop before preflight and leaves the 90-second lease and 20-second renewal interval unchanged.

## Technical reasoning

A single lifecycle renews the same fenced claim through preflight and finalization. The cancellation watchdog does not finalize before preparation publishes the committed privacy state. The terminal snapshot and completion metadata use the final dictionary revision after protected emissions. An analyzer failure, cancellation, or renewal failure cannot send untreated input to a language model. No schema, API, credential, or console changes were required.

The selected implementation placed preflight inside the existing lifecycle rather than handing renewal off between two loops. Both candidates passed the initial targeted suites. The selected candidate passed the final full race suite and closed early finalization and durable dictionary revision review findings. The other candidate's broader run timed out in an existing HTTP client test.

## Impact assessment

Only `envai-teams-verda`'s gateway was refreshed, using `envai-verda-gateway:0708d8e` on the isolated stack at `127.0.0.1:28111`. The prior image remains tagged `envai-verda-gateway:rollback-pre-0708d8e`. The database and other containers were preserved, and no live Verda or language-model call was run after the refresh. Production and the remote branch were unchanged.

## Validation steps

- Scoped Make-based Go tests and the final Go 1.26.10 container run of `go vet ./...` and `go test -race -count=1 ./...` passed. Cross-package coverage was 62/65 modified executable lines (95.38%).
- Seven regression cases exercise a blocked analyzer across simulated lease expiry, renewal loss, cancellation, analyzer deadline, invalidation, and durable revision synchronization after the last allocation. Independent quality and security reviews passed.
- Verified both PII migrations were already applied and that no turns were active before the gateway-only refresh. The new image revision, container readiness, and edge routes were verified locally. The remaining check is a new protected synthetic turn from the console.
