---
status: completed
created_at: 2026-08-10
files_edited:
  - apps/control-plane/.env
  - apps/control-plane/vendor/
rationale: Restore the Laravel runtime behind Caddy after Composer dependencies were missing from the bind-mounted control-plane application.
supporting_docs:
  - ../../directives/infrastructure/DRC-envai-aaas-control-execution-plane.md
  - ../../../../../AGENTS.md
  - ../../../../../.github/CONTRIBUTING.md
  - ../../../../../infra/edge/Caddyfile
  - ../../../../../compose.yaml
  - ../../../../../Makefile
---

# Laravel edge runtime recovery

## Summary of changes

Restored the local Laravel control plane by installing the dependencies pinned in
`apps/control-plane/composer.lock`, running incremental migrations, and
restarting the scheduler and queue worker. No tracked application, Caddy, or
Compose source file changed.

## Technical reasoning

Caddy correctly sent `GET /api/v1/up` through its fallback handler to
`control-plane:80`. The `control-plane` container appeared active because
Supervisor remained alive, but its PHP child repeatedly exited with status 255
before binding port 80 because `/var/www/html/vendor/autoload.php` was missing.

The repository bootstrap command `make install` restored the bind-mounted
`vendor/` directory with `composer install`, generated the local Laravel
application key, and ran non-destructive incremental migrations. The existing
route in `routes/api.php` and `UpSystemAction` define a successful HTTP 200
response, so neither the proxy route nor endpoint implementation required a
change.

## Impact assessment

- `http://localhost:8111/api/v1/up` now reaches Laravel through Caddy and
  returns HTTP 200.
- Direct access on the configured control-plane host port `8110` also returns
  HTTP 200.
- The control plane, scheduler, and queue worker remain active after dependency
  installation.
- `make install` regenerated `APP_KEY` in the ignored
  `apps/control-plane/.env` file. Existing local encrypted values or sessions
  created with the previous key may no longer be readable.
- `composer validate --strict` reports a pre-existing mismatch between
  `composer.json` and `composer.lock`.
- `composer audit --locked` reports 17 advisories affecting the locked Guzzle,
  PSR-7, and CommonMark versions. No dependency version changed during this
  recovery. The cumulative security gate reviewed the generated dependency
  state and returned `PASS` for this session delta.

## Validation steps

The recovery and verification used these commands from the repository root:

```bash
make install
docker compose up -d scheduler queue-worker
docker compose config --quiet
docker compose ps --all
curl --include http://localhost:8110/api/v1/up
curl --include http://localhost:8111/api/v1/up
make test-laravel ARGS="tests/Feature/Http/Actions/v1/System/UpSystemActionTest.php"
docker compose exec -T control-plane composer install --dry-run --no-interaction
docker compose exec -T control-plane composer validate --strict --no-check-publish
docker compose exec -T control-plane composer audit --locked --no-interaction
git status --short --branch
git diff --binary
```

Observed results:

- Both health requests returned HTTP 200 with `data.status` equal to `up`.
- The targeted Pest suite passed 4 tests with 22 assertions.
- Compose configuration validation succeeded.
- Composer dry-run reported nothing to install, update, or remove.
- Git reported no tracked source or configuration changes beyond this operation
  record.
