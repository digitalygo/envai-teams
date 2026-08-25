---
status: completed
created_at: 2026-08-25
files_edited:
  - compose.yaml
  - Makefile
  - .env.example
  - apps/control-plane/.env.example
  - apps/execution-plane/.env.example
  - apps/control-plane/phpunit.xml
  - README.md
  - .github/CONTRIBUTING.md
  - apps/control-plane/substrate/directives/infrastructure/DRC-envai-aaas-control-execution-plane.md
  - docs/envai-aaas-direttive.md
rationale: unify the two env files into a single root .env consumed by docker compose and, via bind mount, by the Laravel control plane
supporting_docs:
  - ".github/CONTRIBUTING.md"
  - "apps/control-plane/substrate/directives/infrastructure/DRC-envai-aaas-control-execution-plane.md"
---

# Env unification into a single root file

## Summary of changes

The repository now has one environment file: root `.env` (gitignored) with root `.env.example` as the only tracked template. `apps/control-plane/.env` was deleted after being merged into the root file; both per-app examples were removed. Laravel reads the root `.env` through a bind mount at `/var/www/html/.env` on `control-plane` (read-write) and `scheduler` / `queue-worker` (read-only), using long bind syntax with `bind.create_host_path: false`. The `Makefile install` target no longer copies a per-app example and generates an app key only when `APP_KEY` is empty. Docs updated: README, CONTRIBUTING, DRC directive, `docs/envai-aaas-direttive.md`.

## Technical reasoning

Docker compose cannot follow a relative symlink from `apps/control-plane/.env` to the repo root because `/var/www/html/../..` resolves inside the container filesystem, not on the host. A single-file bind mount solves this while keeping `artisan key:generate` functional (the control-plane mount is writable). `env_file` was rejected: it is prohibited by CONTRIBUTING and would expose gateway-only secrets to every service without providing a writable dotenv for key generation. Per-key `environment:` mappings in compose stay untouched so container-injected variables keep overriding dotenv where intended.

Merge decisions:

- `APP_KEY` taken from the old `apps/control-plane/.env` to preserve Laravel encrypted data continuity; the different root value was discarded.
- `APP_URL` keeps the ngrok value in local `.env`; the template keeps `http://localhost`.
- Shared-variable conflict found and fixed during validation: the active `BYTEPLUS_BASE_URL` must be `https://ark.ap-southeast.bytepluses.com/api/v3` to pair with the active API key (a real-call unit test returned 401 with the eu-west URL).
- `GATEWAY_ADDR`, `DATABASE_URL`, `REDIS_URL`, `JWKS_URL` are hardcoded in compose and deliberately absent from the template.

## Impact assessment

Every Laravel process now sees the same values as compose interpolation, eliminating drift between the two files. Secret visibility broadens within the local stack: all three Laravel containers can read gateway-only secrets from the mounted file (accepted trade-off of one physical dotenv file; workers are read-only). A fresh clone needs only `cp .env.example .env`. Single-file mounts can retain a stale inode if the host file is replaced atomically by an editor; recreate containers in that case.

## Validation steps

- `docker compose config --quiet` and `docker compose --env-file .env.example config --quiet`: both pass.
- Recreated `control-plane`, `scheduler`, `queue-worker`; verified mount flags (`rw` vs `ro` via mount output) and SHA-256 equality between host `.env` and `/var/www/html/.env`.
- `php artisan about` inside the container shows the expected effective environment; `config:show app.key` fingerprint matches the preserved control-plane key.
- Full `make test`: Go tests pass, Laravel 1654 passed, 0 failed (one pre-existing risky test unrelated to this change).
- BytePlus regression isolated and re-run after the base URL fix: 72 passed.
- No remaining references to the deleted example files outside historical traces.
