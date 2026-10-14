# Negotiated ATP v3 execution validation

Verified on 2026-10-13 with Go 1.26.9 and PostgreSQL 18.3. All provider responses are synthetic.

## Runtime boundaries

- New ATP mutations require both `/api/v1/atp/v3/` and the exact single header `X-Envai-Contract-Version: 3`. Unsupported selectors fail with HTTP 400; legacy requests fail with HTTP 426 and the required-version header before chat admission, history mutation or provider work.
- Successful responses acknowledge the selected contract. Legacy capabilities retain their original five-field shape and feature names. V3 capabilities explicitly advertise contract 3, supported versions and legacy historical-only mode.
- Legacy SSE is a finite, atomic historical snapshot. Every selected v2 envelope is validated against the immutable numeric schema before HTTP 200. Mixed or invalid tails fail as a whole. No version, identifier, sequence or payload is rewritten.
- V3 replay preserves valid historical v2 envelopes and uses v3 for current events and pings. Replay capture and live subscription share one lock, closing the previous capture/subscribe gap.
- New turn acceptance persists version 3 in `completion_payload.protocol_version` and the local spool before provider work. Terminal snapshots contain `v` and `accepted_protocol_version`. Recovery preserves already committed legacy snapshots; a synthesized unknown interruption uses v3 and retains the original accepted-version provenance. Invalid legacy persisted data fails closed.
- Caddy forwards the new ATP namespace to the execution plane. No SQL migration is introduced by these Go version fields; they use the existing journal metadata payloads.

The bundled Go legacy schema is generated from `packages/contracts/events-v2.json`; a permanent equality test prevents divergence. The canonical shared `events.json` describes v3. Both versions have explicit positive and negative cost-contract tests.

## Verified commands

Apply the Laravel migrations first, keeping `TEST_DATABASE_URL` available for the complete PostgreSQL test run:

```sh
cd apps/control-plane
APP_ENV=testing php artisan migrate --force --no-interaction
cd ../execution-plane
go test -race -p 1 -count=1 -coverprofile=coverage.out ./...
env -u TEST_DATABASE_URL go test -race -count=1 ./...
go vet ./...
golangci-lint run --timeout=5m
```

Both full Go race suites pass, covering 30 packages. `go vet` passes; golangci-lint 2.13.2 reports zero issues. Serial database-package execution avoids deliberately expired global-recovery fixtures competing across package processes; concurrency tests within each package remain enabled.

From the repository root, `python3 -m unittest discover -s .github/scripts/tests` passes all 241 tests, and `bash -n infra/edge/edge-integration-test.sh` passes. The Docker-based edge transport integration was not rerun locally for this follow-on; the checked-in integration script now verifies default and Swarm v3 routing and remains a CI gate.

Executable delta coverage is **231/242 changed-block statements (95.5%)** and **249/267 instrumented changed lines (93.3%)**. The comparison uses the frozen cost-presence patch over the previously published backend feature snapshot, with original baseline content for unchanged files. New production files are included; tests, schema constants and deployment configuration have no executable statement coverage requirement. Coverage intersects changed lines with Go coverage blocks.

Permanent regressions cover exact and repeated selectors; old-route rejection before effects; acknowledgment and legacy capabilities; complete v2 numeric versus v3 nullable cost-bearing events; exact legacy replay; mixed-tail atomic refusal; live subscription races; HTTP-level SSE refusal; accepted version in journal and spool before provider calls; immutable terminal identity after recovery; legacy interruption provenance; and unchanged client-tool signature behavior through the existing full suite.

Publication, release compatibility across all SDKs, the actual cross-runtime deployment and live provider smoke remain coordinated release gates. These local tests do not claim deployment or a paid provider verification.
