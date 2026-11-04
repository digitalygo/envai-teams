# Tenancy cutover and migration runbook

This runbook documents the coordinated schema migration, database role grants, Redis spool handling, super-admin bootstrap, and verification procedures for the company and project tenancy cutover (`feature/user-company-projects`).

> [!warning]
> **Implementation and gate status**: The control-plane and execution-plane tenancy implementation is present on `feature/user-company-projects`, and the real-PostgreSQL and PgBouncer Go runtime-role suite (`make ... test-go-pg` with `-race`, including `./internal/vfsguard/`) has been verified against the tightened schema. It has not been deployed to production, and final release quality and security gates plus required pre-deploy checks must be completed before publication or rollout.

## 1. Schema migration chain and legacy data policy

All schema changes are incremental, schema-only Laravel migrations under `apps/control-plane/database/migrations/`. Neither the Go execution plane nor any migration performs a data backfill, creates a fallback company or project, or truncates legacy tables.

### Remediated legacy seed migrations

Four historical migrations retain their filenames and DDL while all embedded seed `INSERT` statements and known demo credentials have been removed:

- `2026_08_11_000005_create_models_table.php` (keeps `Schema::create('models', ...)` only)
- `2026_08_11_000006_create_models_defaults_table.php` (keeps `Schema::create('models_defaults', ...)` only)
- `2026_08_23_000001_seed_default_team.php` (no-op `up()` and `down()`)
- `2026_08_23_000002_seed_models.php` (no-op `up()` and `down()`)

Local demo data now lives in `Database\Seeders\DemoFixtureSeeder`, and baseline model catalog rows live in `Database\Seeders\ModelCatalogSeeder`. Both `DatabaseSeeder` and `DemoFixtureSeeder` return immediately without writing rows whenever `APP_ENV` is not `local`, so running migrations or `db:seed` outside `local` never creates known credentials.

### Tenancy foundation migrations (`2026_10_19_000001` to `000007`)

1. `2026_10_19_000001_create_companies_table.php`: creates `companies` (`id`, `name`, nullable audit `created_by_user_id` with `nullOnDelete()`, `deleted_at`, timestamps).
2. `2026_10_19_000002_create_company_memberships_table.php`: creates `company_memberships` (`company_id`, `user_id`, `role` check in `('user', 'admin')`, unique `(company_id, user_id)`).
3. `2026_10_19_000003_create_projects_table.php`: creates `projects` (`id`, `company_id`, `name`, nullable `description`, `deleted_at`, unique `(id, company_id)`, `restrictOnDelete()` toward `companies`).
4. `2026_10_19_000004_create_project_memberships_table.php`: creates `project_memberships` with composite foreign keys `(project_id, company_id) -> projects(id, company_id)` and `(company_id, user_id) -> company_memberships(company_id, user_id)` so a project assignment cannot cross companies.
5. `2026_10_19_000005_create_company_invitations_table.php`: creates `company_invitations` (`token_hash`, normalized `email` check, `role` in `('user', 'admin')`, `status` in `('pending', 'accepted', 'revoked', 'expired')`, partial unique index on pending `(company_id, lower(btrim(email)))`).
6. `2026_10_19_000006_add_super_admin_and_email_normalization_to_users_table.php`: checks `users` for duplicate `lower(btrim(email))` values (throwing a transactional `RuntimeException` if duplicates exist), adds `is_super_admin` (`default false`), and creates `users_email_normalized_unique`.
7. `2026_10_19_000007_create_audit_events_table.php`: creates `audit_events` (`actor_type` in `('user', 'api_key', 'system', 'anonymous')`, `result` in `('success', 'failure')`, `request_id`, JSONB object `metadata`).

### Resource conversion and tightening migrations (`2026_10_20_000001` to `000007`)

1. `2026_10_20_000001_move_core_resources_to_projects.php`: drops the user-scoped foreign keys on `api_keys`, `workspaces`, `agent_definitions`, `teams`, `chats`, `team_agents`, and `completions`, renames `user_id` to nullable `created_by_user_id` on `api_keys`, `workspaces`, `agent_definitions`, `teams`, and `chats`, adds transitional nullable `project_id` to those tables and `team_agents`, adds `deleted_at` to `workspaces`, `agent_definitions`, `teams`, and `chats`, and binds composite project foreign keys.
2. `2026_10_20_000002_add_project_provenance_to_runtime_records.php`: adds provenance to runtime tables as follows. The `RESTRICT` composite foreign keys listed below reference `(id, project_id)` on the parent table.

   | Table | User column | Added columns | Composite foreign keys toward |
   | --- | --- | --- | --- |
   | `completions` | `user_id` renamed to nullable `created_by_user_id` | `project_id`, `api_key_id` | `workspaces`, `chats`, `teams`, `api_keys` |
   | `execution_turn_journal` | `user_id` renamed to nullable `actor_user_id` | `project_id`, `api_key_id` | `workspaces`, `chats`, `teams`, `api_keys` |
   | `ai_usage_scopes` | `user_id` renamed to nullable `actor_user_id` | `project_id`, `api_key_id` | `workspaces`, `chats`, `api_keys` |
   | `ai_invocations` | `user_id` renamed to nullable `actor_user_id` | `project_id`, `api_key_id` | `workspaces`, `api_keys` |
   | `wiki_operations` | `user_id` renamed to nullable `actor_user_id` | `project_id`, `api_key_id` | `workspaces`, `api_keys` |
   | `wiki_sources` | `user_id` renamed to nullable `created_by_user_id` | `project_id`, `api_key_id` | `workspaces`, `api_keys` |
   | `chat_message_inputs` | `user_id` renamed to nullable `actor_user_id` | `project_id`, `api_key_id` | `chats`, `api_keys` |
   | `chat_contexts` | none | `project_id` | `workspaces`, `chats` (`CASCADE` on chat delete) |
   | `chat_events` | none | `project_id`, `api_key_id`, `actor_api_key_id` | `chats` (`CASCADE` on chat delete), `api_keys` (twice, for `api_key_id` and `actor_api_key_id`) |

   `wiki_upload_intents`, `wiki_categories`, `wiki_artifacts`, and `wiki_mutation_intents` only rename `user_id` to nullable `created_by_user_id` with a `nullOnDelete()` foreign key toward `users`. They gain no `project_id` or `api_key_id` columns in this migration.
3. `2026_10_20_000003_add_project_scope_to_media_and_cleanup.php`: converts `image_generation_requests`, `image_uploads`, and `chat_attachments` to `(project_id, api_key_id)` with nullable `created_by_user_id`, adds billing contribution marker columns on `image_generation_requests`, and creates `content_cleanup_intents` and `media_billing_aggregates`.
4. `2026_10_20_000004_convert_user_tools_to_project_tools.php`: renames `user_tools` to `project_tools`, renames `user_id` to nullable `created_by_user_id`, adds `project_id` and `deleted_at`, and enforces `unique (project_id, name)`.
5. `2026_10_20_000005_add_image_generation_idempotency_key.php`: adds `idempotency_key_hash` and `unique (project_id, idempotency_key_hash)` (`image_generation_idempotency_unique`) on `image_generation_requests`.
6. `2026_10_20_000006_add_reporting_and_cleanup_query_indexes.php`: adds composite reporting and cleanup indexes on `ai_invocations`, `completions`, `chat_events`, `chat_attachments`, and `content_cleanup_intents`.
7. `2026_10_20_000007_tighten_project_tenancy.php`: executes `assertTightenable()` inside a transaction before altering any column. It verifies that no row has `project_id IS NULL` across `PROJECT_TABLES` (`api_keys`, `workspaces`, `agent_definitions`, `teams`, `team_agents`, `chats`, `project_tools`, `completions`, `execution_turn_journal`, `ai_usage_scopes`, `ai_invocations`, `wiki_operations`, `wiki_sources`, `chat_message_inputs`, `chat_contexts`, `chat_events`, `chat_attachments`, `image_generation_requests`, `image_uploads`), verifies that no row has `api_key_id IS NULL` across `KEY_TABLES` (`completions`, `execution_turn_journal`, `ai_usage_scopes`, `ai_invocations`, `wiki_operations`, `wiki_sources`, `chat_message_inputs`, `chat_events`, `chat_attachments`, `image_generation_requests`, `image_uploads`), and runs cross-table agreement queries confirming every child row's `project_id` and `workspace_id` match its referenced parent rows (`workspaces`, `chats`, `teams`, `agent_definitions`, `api_keys`, `image_generation_requests`). If any violation exists, `2026_10_20_000007_tighten_project_tenancy.php` throws a `RuntimeException` (`Final project tenancy tightening preflight failed and no schema was changed: ...`) and rolls back without modifying the database. When preflight passes, it adds composite unique keys `chats(id, workspace_id, project_id)` and `image_generation_requests(id, project_id)`, upgrades chat and upload foreign keys to full composite agreement, and sets `project_id` and `api_key_id` to `NOT NULL`.
8. `2026_10_27_000001_create_project_skills_table.php`: creates `project_skills` (`id` `psk_<ulid>`, non-null `project_id` with `restrictOnDelete()` toward `projects`, nullable audit `created_by_user_id` with `nullOnDelete()` toward `users`, `name`, nullable `description`, `content`, `timestampsTz`, and `unique (project_id, name)`). Performs no backfill, no seeding, and no default skill creation.

### Legacy database reset boundary

Pre-existing user-owned rows from before the tenancy cutover have `project_id IS NULL` and `api_key_id IS NULL`. Because automatic backfill and default project creation are prohibited:

- Running `php artisan migrate` against a populated legacy database stops at `2026_10_20_000007_tighten_project_tenancy.php` with an explicit transactional failure and zero data loss.
- Replacing a populated legacy database requires a **target-specific, operator-authorized reset** of that exact database after verifying the host, environment, database name, and backup state.
- **Prohibited destructive shortcuts**:
  - Never run `php artisan migrate:fresh` (`make fresh` or `make migrate-fresh`) as part of normal or automated container startup.
  - Never run broad `docker compose down -v`, `podman compose down -v`, `system prune`, or volume deletions on shared hosts to clear a database.
  - Never run `FLUSHALL` or `FLUSHDB` on the shared Redis instance, and never delete S3 buckets or fake-filesystem storage by analogy with a database reset.

## 2. Coordinated rollout sequence

No intermediate migration state is deployable: do not serve traffic with `2026_10_20_000001`..`000006` applied while `000007` is unapplied, or mix pre-cutover and post-cutover `control-plane` and `gateway` binaries.

### Step 1: Stop admission, drain workers, and retire old spool entries

1. Stop new external traffic at the edge or orchestrator and send `SIGTERM` to `gateway` replicas so they enter `BeginDrain()` (`503 gateway_draining`), interrupt or finish active turns, and close SSE streams.
2. Wait for pre-cutover `gateway` replicas to reconcile any pending observations in `{<EXECUTION_USAGE_REDIS_PREFIX>}:*` against the pre-cutover schema, or quarantine unresolved legacy entries before stopping the old replicas.
3. Stop `queue-worker` (`CONTAINER_ROLE=queue-worker`), `scheduler` (`CONTAINER_ROLE=scheduler`), and `control-plane` (`CONTAINER_ROLE=app`).
4. **Spool isolation**: a Redis spool populated under pre-cutover user-scoped tenants must never be replayed into a newly reset project-scoped database. Any spool record missing `(project_id, api_key_id)` or disagreeing with the persisted PostgreSQL row is moved to `{<prefix>}:quarantine` by the new gateway and never reassigned. Use a distinct `EXECUTION_USAGE_REDIS_PREFIX` or clear only the old deployment prefix's `:invocation:*` and `:turn:*` keys after archiving quarantine diagnostics; never run `FLUSHALL` or touch `envai:media:key:*`.

### Step 2: Run schema migrations

On a fresh database (or a legacy database whose target-specific reset was explicitly authorized and completed), run the one-shot migration container (`CONTAINER_ROLE=migrate`) with the Laravel schema-owner credentials, or in a Compose environment run:

```bash
make COMPOSE="podman compose" DC="podman compose exec" artisan ARGS="migrate --force --no-interaction"
```

Confirm via `make COMPOSE="podman compose" DC="podman compose exec" artisan ARGS="migrate:status"` (or `php artisan migrate:status` inside the control-plane container) that all migrations through `2026_10_20_000007_tighten_project_tenancy` and `2026_10_27_000001_create_project_skills_table` show `Ran`.

### Step 3: Apply least-privilege PostgreSQL grants for Go and PgBouncer

The Go execution gateway connects through PgBouncer (`:6432`, `pool_mode = transaction`) using a dedicated `NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT` role. After `2026_10_20_000007_tighten_project_tenancy` and `2026_10_27_000001_create_project_skills_table` complete and before starting `gateway` replicas, apply the updated privilege set on the control-plane database (including `SELECT` only on `project_skills`, matching `scripts/scenario-testing/provision-role.php`, `apps/execution-plane/internal/vfsguard/runtime_role_pg_test.go`, and `apps/execution-plane/internal/orchestrator/project_skills_postgres_test.go`):

```sql
GRANT USAGE ON SCHEMA public TO :"runtime_role";
REVOKE CREATE ON SCHEMA public FROM PUBLIC, :"runtime_role";

GRANT SELECT ON
  chats, workspaces, teams, agent_definitions, team_agents,
  models_defaults, models, project_tools, project_skills, api_keys,
  projects, companies
TO :"runtime_role";

GRANT SELECT (
  id, algorithm, public_key, execution_private_key_envelope,
  is_active, activated_at, created_at, updated_at
) ON signing_keys TO :"runtime_role";

GRANT UPDATE (title, updated_at) ON TABLE public.chats TO :"runtime_role";

GRANT INSERT ON chat_events TO :"runtime_role";
GRANT SELECT (chat_id, seq) ON chat_events TO :"runtime_role";

GRANT SELECT, INSERT, UPDATE ON
  chat_contexts, completions, ai_invocations, ai_usage_scopes,
  execution_turn_journal, chat_message_inputs, chat_attachments,
  wiki_operations, wiki_sources, wiki_operation_files, wiki_file_attempts
TO :"runtime_role";

GRANT SELECT, UPDATE ON wiki_workspace_state TO :"runtime_role";

GRANT SELECT, INSERT ON usage_cost_observations, wiki_classifications TO :"runtime_role";
```

Verify that the Go runtime role holds **no** privileges on `users`, `password_reset_tokens`, `sessions`, `company_invitations`, `company_memberships`, `project_memberships`, `audit_events`, `content_cleanup_intents`, or `media_billing_aggregates`, holds `SELECT` only on `project_skills` (with `INSERT`, `UPDATE`, and `DELETE` rejected with PostgreSQL SQLSTATE `42501` `insufficient_privilege` when connected through `pgbouncer:6432` in `transaction` pool mode), and holds no `DELETE`, `TRUNCATE`, or DDL privileges on any table.

### Step 4: Verify internal service tokens and signing keys

1. **Internal service tokens**: `WIKI_SERVICE_TOKEN` authenticates Go requests to `POST /api/v1/internal/wiki/dispatch` (`DispatchWikiRequest`), and `CHAT_ATTACHMENTS_SERVICE_TOKEN` authenticates Go requests to `POST /api/v1/internal/chat-attachments/resolve` (`ResolveChatAttachmentRequest`). Both endpoints verify the bearer token in constant time (`hash_equals`) inside the Form Request and require `(project_id, api_key_id)` provenance plus originating work proof (`actor` claim/fence/lease or message idempotency snapshot). Public `envai_sk_` project keys are rejected on internal endpoints. When rotating either service token, update the secret in both the `control-plane` and `gateway` environments during the maintenance window before starting replicas.
2. **Execution signing key envelope**: ensure `EXECUTION_SIGNING_KEK` is set in both planes and wrap keys if needed (`make COMPOSE="podman compose" DC="podman compose exec" artisan ARGS="envai:rewrap-signing-keys"` in Compose, or `php artisan envai:rewrap-signing-keys` inside the control-plane container).
3. **Provider webhook secrets**: verify `REPLICATE_WEBHOOK_SECRET`, `BLACK_FOREST_LABS_WEBHOOK_SECRET`, `FAL_WEBHOOK_*`, and `WIKI_ELEVENLABS_WEBHOOK_*` if those providers are enabled.

### Step 5: Initialize the model catalog

Because migrations no longer insert catalog rows, initialize the model catalog explicitly in the control-plane container before starting application traffic:

- To sync live models from OpenRouter (requires `OPENROUTER_API_KEY` in the control-plane environment):

  ```bash
  make COMPOSE="podman compose" DC="podman compose exec" artisan ARGS="models:sync-openrouter"
  ```

- Or, in offline or scripted environments, seed the baseline catalog entries and role defaults without demo users:

  ```bash
  make COMPOSE="podman compose" DC="podman compose exec" artisan ARGS="db:seed --class=Database\\\\Seeders\\\\ModelCatalogSeeder --force --no-interaction"
  ```

  In standalone container orchestrators without the root `Makefile`, run the equivalent `php artisan ...` command inside the `control-plane` container via `podman exec` or `docker exec`.

### Step 6: Start services, bootstrap the first super admin, and mint project keys

1. Start the pinned `control-plane` (`app`, `queue-worker`, and `scheduler`), `gateway`, and `edge` containers.
2. **Create the first user and company**: register the initial administrator account through `POST /api/v1/auth/register` (after obtaining a session cookie and CSRF token from `GET /api/v1/auth/csrf`), complete email verification via the signed verification link, and sign in through `POST /api/v1/auth/login` to establish a verified human session.
3. **Bootstrap the first global super admin**: run the audited administrative command inside the `control-plane` container, passing the normalized email address of that existing user:

   ```bash
   make COMPOSE="podman compose" DC="podman compose exec" artisan ARGS="envai:grant-super-admin admin@example.com"
   ```

   (Or in standalone container orchestrators: `podman exec -it "$CONTROL_PLANE_CONTAINER" php artisan envai:grant-super-admin "$ADMIN_EMAIL"`.) `envai:grant-super-admin` acquires the shared PostgreSQL advisory lock (`GlobalAdminLock`), verifies that no user currently has `is_super_admin = true`, grants `is_super_admin = true` to the target user, and writes an `audit_events` record (`action: "user.super_admin.granted"`, `actor_type: "system"`). If a super admin already exists, the command refuses with exit code `1` (`A super admin already exists. The first super admin bootstrap has already been completed.`); subsequent promotions and demotions use `PUT /api/v1/users/{user}/platform-role`, which enforces that the last global super admin can never be demoted (`409 Conflict`).
4. **Create a project and mint project API keys**: using the verified human session, create a project under the company via `POST /api/v1/companies/{company}/projects`, then mint a project API key via `POST /api/v1/api-keys` with header `X-Envai-Project-Id: prj_<ulid>`. Distribute the new `envai_sk_<ulid><jwt>` token (`sub: "prj_<ulid>"`, `token_use: "project_api_key"`, `iss: "envai-teams"`, `aud: "envai-project-api"`) to API integrators. All pre-cutover `usr_`-subject tokens are rejected with `401 Unauthorized`.

## 3. Safe local verification and testing commands

Run all verification commands from the repository root through `Makefile`. When using Podman, pass explicit `COMPOSE` and `DC` overrides on the command line, and never pass secret values inline on the command line.

### Testing database preflight before Pest (`test-laravel`)

`RefreshDatabase` resets the active connection. Before running `test-laravel`, verify that the dedicated `testing` database exists, that `db:show --database=pgsql` resolves to `testing`, and that neither `DB_URL` nor `bootstrap/cache/config.php` overrides the target:

```bash
make COMPOSE="podman compose" DC="podman compose exec -e DB_DATABASE=testing" artisan ARGS="db:show --database=pgsql"
podman compose exec control-plane sh -c 'test -z "$DB_URL" && echo "DB_URL is unset"; test ! -f bootstrap/cache/config.php && echo "no cached config"'
```

Run scoped or full Laravel Pest suites with `-e DB_DATABASE=testing` and `-e APP_ENV=testing`:

```bash
make COMPOSE="podman compose" DC="podman compose exec -e APP_ENV=testing -e DB_DATABASE=testing" test-laravel ARGS="--filter=RegisterAuthActionTest"
```

### Hermetic Go tests and static checks

```bash
make COMPOSE="podman compose" test-go ARGS="-race"
make COMPOSE="podman compose" go ARGS="vet ./..."
make COMPOSE="podman compose" DC="podman compose exec" pint ARGS="--test"
bash scripts/verification/harness.test.sh
```

### Real-PostgreSQL Go suite (`make test-go-pg`)

The `test-go-pg` target delegates to `scripts/verification/test-go-pg.sh`. Understand its safety contract before invoking it:

- It **does not** start or stop the Compose stack and **does not** run `migrate:fresh` or reset any database. The `testing` database must already have all Laravel migrations applied (`php artisan migrate:status` must have no `Pending` rows).
- It requires `H` set to an existing private harness directory (`chmod 700`) containing `php-tests.lock` (used with `flock` to serialize PHP and Go database runs) and optional private password files (`chmod 600`) for runtime-role provisioning.
- It requires `TEST_DATABASE_URL` exported in your shell environment (forwarded into `gateway-dev` by variable name only, never printed in process arguments) and validates that the URL targets database `testing` on an internal Compose host (`pgsql`, `postgres`, or a private IP), rejecting `localhost`, `127.0.0.1`, `host.docker.internal`, public hosts, `root`, and non-`testing` database names.
- Optional `TEST_DATABASE_RUNTIME_URL` (must target `pgbouncer` or a private IP on database `testing`) and `TEST_DATABASE_RUNTIME_ADMIN_URL` (must target database `pgbouncer`) enable the PgBouncer and restricted runtime-role assertions in `./internal/vfsguard/`.

## 4. Rollback and publication limitations

- **Rollback across schema tightening requires a database backup restore**: `2026_10_20_000001` through `2026_10_20_000007` rename columns, drop legacy user foreign keys, rename `user_tools` to `project_tools`, and enforce `NOT NULL` on `project_id` and `api_key_id`. Never run `php artisan migrate:rollback` or `migrate:fresh` in production. To revert to a pre-tenancy release after applying these migrations, stop all application replicas, restore the pre-upgrade PostgreSQL backup (with its matching `APP_KEY` and `EXECUTION_SIGNING_KEK`), re-apply the pre-upgrade Go runtime grants, and leave Redis un-restored so `api-keys:sync-deny-list` rebuilds the `jti` denylist from PostgreSQL.
- **Manual branch sync and publication**: `origin/alpha` has advanced past the initial branch baseline (`2e388c28db9a2b5ffb87395459e6571cebac833b`). Do not run automatic rebases, merges, commits, or pushes. Complete the remaining quality and security gates and required pre-deploy checks first, then coordinate branch integration and pull request publication explicitly.

## Related documentation

- [Companies, projects, and principals](../concepts/tenancy.md) for the tenancy domain model, role matrix, attribution, and content cleanup behavior.
- [Authentication reference](../reference/authentication.md) for human session cookies, CSRF, `X-Envai-Project-Id`, and project API key JWT claims.
- [Production deployment](deployment.md) and [Upgrades and rollouts](upgrades.md) for general cluster topology and release procedures.
