---
status: completed
created_at: 2026-11-26
files_edited:
  - substrate/traces/operations/2026-11-26-envai-teams-verda-local-startup.md
rationale:
  - Start a separate local Envai Teams stack for synthetic Verda testing without changing the existing local console or production.
supporting_docs:
  - ../../../docs/guides/pii-anonymization.md
  - ../../../docs/self-hosting/deployment.md
  - ./2026-10-18-pii-preview-stack.md
---

# Local Envai Teams startup for Verda testing

## Summary of changes

Started the Docker Compose project `envai-teams-verda` from `feature/pii-anonymization` at `978c4ae`. The local console is available at `http://127.0.0.1:28111/console/`. The runtime and its Makefile are under `~/.local/share/envai-teams/verda-local/`, separate from the older PII preview and the existing console.

## Technical reasoning

The gateway reads the inference key and dictionary encryption key through read-only mounts restricted to that container. It uses the Verda test URL through a dedicated TLS passthrough with a fixed destination. The Laravel migration owner and the Go runtime role are distinct. PostgreSQL, PgBouncer and authenticated Redis have no published ports, and the edge binds to loopback. The private runtime reuses the verified local PHP 8.5.12 image because the package version pinned by the local Sail build was unavailable from its APT source. Existing tracked source and configuration were not edited by this operation.

## Impact assessment

The ordinary `envai-teams` console remains healthy. No production resources changed. No call to Verda or a language model was made; this operation verifies startup and local wiring only. Stop the local stack without deleting its data using `make -C ~/.local/share/envai-teams/verda-local down`.

## Validation steps

- Private `make validate`, `make preflight` and `make test` passed: 92 configuration checks, 18 proxy checks and 10 verifier provisioning checks. No repository application code changed and executable line coverage was not measured for the private runtime helpers.
- Laravel migrations and the restricted Go role grants succeeded. PostgreSQL confirmed `SELECT`, `INSERT` and `UPDATE`, but no `DELETE`, on both PII dictionary tables for the runtime role.
- Startup quality and security reviews passed. Local edge, control plane, gateway authentication challenge and console responded as expected. Container readiness passed for the gateway, edge and TLS passthrough. The Verda credential and dictionary key mounts were readable by the gateway without displaying their values.
