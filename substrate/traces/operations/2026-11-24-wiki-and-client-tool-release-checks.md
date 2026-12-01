---
status: completed
created_at: 2026-11-24
updated_at: 2026-12-01
files_edited:
  - apps/execution-plane/cmd/gateway/main.go
  - apps/execution-plane/cmd/gateway/check_signing.go
  - apps/execution-plane/cmd/gateway/check_signing_test.go
  - apps/execution-plane/internal/clienttools/signer.go
  - apps/execution-plane/internal/clienttools/signer_test.go
  - apps/execution-plane/internal/orchestrator/clienttools_test.go
  - apps/control-plane/tests/Feature/Http/Actions/v1/WorkspaceFile/ManagedWorkspaceFileReadTest.php
  - docs/reference/configuration.md
  - docs/self-hosting/deployment.md
rationale:
  - Detect missing or unusable execution signing envelopes before enabling client tools.
  - Regress browsing published Wiki files alongside pending and failed sources.
supporting_docs:
  - ./2026-08-25-client-tools-end-to-end.md
  - ../../../docs/reference/configuration.md
  - ../../../docs/self-hosting/deployment.md
---

# Wiki and client tool release checks

## Summary of changes

Added the read-only gateway command `check-client-tool-signing` and a Wiki API regression test for a workspace containing a published source, a pending Inbox source and a failed conversion. The existing Wiki correction is commit `e26ce55`. Database failures no longer masquerade as a missing signing envelope or leak driver diagnostics to tool callers.

## Technical reasoning

The gateway command exercises the real envelope reader and signer, signs a message outside the JWT and ATP signing domains, and verifies that signature against the configured JWKS. The command does not print secrets and limits each JWKS response to 1 MiB after decompression. A generic service health check cannot prove this path works.

The Wiki test keeps pending and failed sources visible as metadata while asserting that the authorized published content remains readable and that unpublished content is not served.

## Impact assessment

No new public routes, database grants or schema changes. The signing check does not start a chat, call a model or prove tool delivery. No Swarm changes or deploys were made. At the time, a fixable high-severity finding in the pre-existing console dependency `follow-redirects` blocked publication.

## Validation steps

- Focused gateway, signing, auth and orchestration tests plus Go vet passed. The measured Go delta covered 97 of 108 statements (89.8%); the command dispatch was exercised separately with a compiled binary.
- The Wiki and rewrap Pest tests completed with 864 assertions and 71 warnings. A local disposable database and Laravel JWKS server confirmed the command fails before rewrap and succeeds afterward. The final size-limited transport was tested with normal and oversized responses, including chunked and gzip-encoded responses.
- The independent quality and security reviews passed after adding the JWKS body limit. Test containers, networks and volumes were removed.

## Update on 2026-12-01

Integrated the changes against `alpha` at `fa70652` while preserving the original working tree and the newer console and ingress deployment instructions. Commit `1ee7947` already updated `follow-redirects` to `1.16.2` on `alpha`, so no dependency change was needed for that finding.

The focused Go tests and `go vet` passed. The added or modified Go production code reached 83.4% coverage by changed lines mapped to Go coverage blocks. `TestArtifactArguments` failed on both the candidate and unmodified `alpha` in the same container because `.md` was detected as `application/octet-stream`; this was outside the signing and Wiki changes. The focused Laravel tests completed with 887 assertions and 75 warnings, and Pint passed.

The compiled gateway check failed with an unprovisioned signing key on disposable PostgreSQL and succeeded after `envai:rewrap-signing-keys` against Laravel's real local JWKS endpoint. A Trivy filesystem scan with a current advisory database found no fixable high or critical dependency findings. This was not a scan of release images.
