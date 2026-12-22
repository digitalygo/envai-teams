# Company credit, spend limits, and operator activation

This guide is a handoff for the company credit feature as it exists in source on branch `feature/user-company-projects`. The code and console UI ship off by default. The explicitly authorized local demo was activated on 2026-10-30 with ten healthy services; The operator's Stripe test configuration was loaded on 2026-10-31 and payment readiness is true. This does not claim a production deployment, a verified Stripe account, or a payment.

The normative rules live in the [company credit directive](../../apps/control-plane/substrate/directives/billing/DRC-company-credit-and-spend-limits.md) and the [company credit expectation](../../apps/control-plane/substrate/expectations/billing/EXP-company-credit-and-spend-limits.md). When this guide and those files differ, they win. Verify details against the live source named below.

## Current state

- The code is implemented and shipped off by default in versioned configuration. With the shipped defaults, no wallet is funded, no cap is enforced, and no Stripe call is made.
- During initial code delivery, the demo stack was not modified. That code-only rule was a delivery boundary, not a permanent ban on operator activation: under explicit user authorization, the bounded test-mode rollout profile in `/home/lorenzo/.cache/envai-demo-billing-20261030` is now active for the local demo (`APP_ENV=local`, Compose project `envai-console-demo-20261022`), with the operator's test Stripe configuration loaded and operator-managed CLI forwarding running after the 2026-10-31 reload, while versioned defaults outside the demo remain `false`, existing data in `console_demo` and `envai_fake_filesystem` is backed up and preserved without reset, reseed, or free credit, and no users, passwords, roles, permissions, or API keys change.
- The code is verified by tests. Latest recorded results from the earlier billing baseline: the full Pest suite passed 4310 tests (22761 assertions, 1 pre-existing opt-in skip); the later contract suite passed 17 tests (1062 assertions), and the financial/upstream coverage run passed 708 tests (5035 assertions); Pint passed on 1304 files; Go race and vet over 37 packages passed, including real PostgreSQL tests with no skips; console unit 1409 and Playwright 120 over 17 routes passed. Delta coverage on added or modified executable lines for that baseline: PHP 88.70%, Go 84.77%, console 91.63%. Configuration and documentation changes are static and have no coverage figure. Source code now also separates company financial settings (`/console/settings/company/billing/`), project spend cap settings (`/console/settings/project/`), and atomic API key `spend_limit` creation in `POST /api/v1/api-keys`; this settings delta is verified and active on the local demo as of 2026-10-31. Its focused checks passed 220 Pest tests, 1470 console unit tests and 129 browser tests; endpoint coverage is 100%, and executable-line coverage across changed UI production files is 98.80%. No live payment or real-key browser test was performed.
- Quality and security reviews of the final source passed. No live Stripe API call, real payment, card save, provider call, or production deployment was performed, and a real Stripe account is not verified.
- Shipped versioned finance flags stay off by default, and existing company data starts with zero credit and automatic top-up off.
- The execution plans are `substrate/traces/plans/2026-10-30-company-credit-billing.md` and, for statistical model-median LLM reservations, `substrate/traces/plans/2026-11-01-model-median-credit-reservations.md` (verified on 2026-11-01: 297 mapped Pest tests, 1999 assertions, Pint on 1314 files, 89.43% executable delta coverage, and quality/security PASS; the historical figures above belong to the earlier verified baselines).
- The user-approved Mistral OCR (PDF and DOCX) no-hold exception is implemented and locally verified in source on 2026-11-05: 473 mapped Pest tests and 2,989 assertions passed, modified executable-line coverage is 95.51%, migration coverage is 100%, and quality/security reviews passed. The [provider plan](../../substrate/traces/plans/2026-11-02-provider-billing-activation.md) records the evidence and the separate out-of-scope Stripe SDK test dependency error. This slice is not deployed: an operator must apply `2026_11_05_000001_add_admission_mode_to_billing_reservations` through `make migrate` before serving the new code, without database reset or reseed. No live migration, paid OCR call or demo change was performed.

## Rules in force

| Rule | Value |
| --- | --- |
| Wallet | One EUR wallet per company, exact decimals with 12 fractional digits |
| Provider cost | The numeric value of a USD cost is the EUR cost: `0.003` USD debits `0.003` EUR. No exchange rate, no margin on consumption |
| LLM reservation hold | OpenRouter LLM calls (orchestrator, subagent, compaction, title) reserve the exact 12-decimal standard median of all-time canonical `provider_reported` costs (`USD`/`EUR` 1:1, one canonical observation per invocation, excluding estimates, unknowns, tools, and media) for `requested_model`, or an exact `1` EUR fallback when no samples exist (a `0` median holds `0.000000000001` EUR epsilon and settles `0` EUR actual). No `2x` multiplier or markup. Internal `max_amount` carries this estimated hold for LLM quotes. Model availability and context guards are mandatory and fail closed when violated, but absent catalog prices are not blocking and omit `max_price`; malformed or partial reserved rates fail closed and release the reservation with no-call proof. Go sends no automatic `max_tokens` to OpenRouter at any level (chat, streaming, and wiki Decisions) and adds no replacement token parameter or history truncation, so the provider's current default and hard limits apply (not unlimited output, and not proof of a provider-side fix). The PHP quote producer and the required internal `max_tokens` response field stay unchanged for older peers (null catalog value falls back to `4096` clipped to context, invalid non-null rejected), and Go decodes but ignores that field. Verified in code and unit tests without deployment or live paid provider call proof |
| Model median cache | Internal server-side aggregate cache only (6-hour TTL, never exposed in customer payloads, no new schema table); cold cache misses recompute from persisted canonical observations, and `billing:compute-model-medians` runs every six hours (`onOneServer`, `withoutOverlapping`) |
| Non-LLM quotes | Tools (Exa), Sprites (under the temporary wall-time approximation), ElevenLabs audio transcription, other non-LLM wiki and attachment conversion work, and media keep verified maximum or bounded-rate quotes and positive monetary holds, and fail closed when unquotable |
| Mistral OCR no-hold exception | Approved policy for Mistral OCR (PDF and DOCX) only: to avoid latency, no monetary reservation is held and no billing page pre-count or page-maximum bound is required before calling Mistral, with no new DOCX renderer added and existing PDF integrity, password, and completeness checks preserved. Admission still requires no financial-review lock, strictly positive (`> 0`) available company credit (honoring other providers' active holds), strictly positive active project and paying key cap remainders, and a frozen exact model-, account-, unit-, and version-matched tariff, creating a strictly attributed source-bound durable admission record holding `0.000000000000` EUR (never epsilon or a placeholder price). Final settlement idempotently debits the full cost from reported `usage_info.pages_processed` times the frozen matched tariff, even above the remainder at admission. Unknown outcomes stay unresolved accounting (never zero or free, no monetary hold on the new zero-hold record, and never blind provider replay), while existing nonzero holds keep their original semantics until settled or released |
| Settlement and overage tradeoff | Reserved credit (`reserved_amount` in storage, `reserved` in wallet JSON) is retained and checked atomically with project and key caps in PostgreSQL (for example `1.00` EUR balance and `0.70` EUR median admits one call and rejects parallel `0.70` EUR calls against the remaining `0.30` EUR without serializing inference). Existing holds stay frozen on retry. Unknown costs are never billed at the median or `1` EUR fallback. Actual costs above the hold (for example `0.70` EUR hold, `50.00` EUR actual) or already-started Mistral OCR settling from `usage_info.pages_processed` above the unreserved remainder debit in full, can leave a technical negative wallet balance or overshoot active project and API key caps, and block new paid admissions |
| Other currencies | Unsupported: never treated as 1:1. The paid step fails closed or is held as unknown |
| Original cost | The observed provider amount and currency are kept as observed |
| Top-up fee | 550 basis points of the nominal credit, rounded half-up to the cent, top-ups only |
| Examples | `100.00` credit costs `105.50` plus VAT. `10.00` credit costs `10.55` plus VAT |
| Spendable credit | Only the nominal amount. Fee and VAT are never credit |
| Customer payloads | Credit, final amounts, and VAT only. No internal fee breakdown or provider cost |
| Automatic top-up | Opt-in. Amount at least `10`, threshold at least `5`. Triggers only when the posted balance is strictly below the threshold |
| Episodes | One pending automatic top-up per company, one episode per downward crossing, no chain |
| Disable | Cannot undo an authorized payment. A payment already sent is credited once |
| SCA, consent, unknown outcome | No credit, no retry with a new payment intent, visible state |
| Caps | Project and API key. Absent differs from `0`. Reset by calendar (hour, day, week, month, IANA timezone) or lifetime |
| Cap edits | A reset never funds the wallet. Edits never erase consumption. A calendar change applies from the next future boundary |
| Roles | Company admins and super admins fund and configure. Assigned users read their own limits only. Keys have no financial management. No personal owner, BYOK, or new roles |
| Funding | A human session funds. It never starts paid AI work, and the payer key of a turn stays immutable |

The minimums for automatic top-up do not apply to manual top-ups.

## What the product shows

- In source, `/console/settings/company/billing/` ([`apps/console/src/app/settings/company/billing/page.tsx`](../../apps/console/src/app/settings/company/billing/page.tsx), company-scoped only) shows the company wallet, top-up, automatic top-up, and transactions (financial settings only, not company CRUD or member management); `/console/settings/project/` ([`apps/console/src/app/settings/project/page.tsx`](../../apps/console/src/app/settings/project/page.tsx), project and company scoped) shows the project spend cap; `/console/api-keys/` lets company admins and global super admins set an optional `spend_limit` (`amount` and `reset`) at key creation (applied atomically by `POST /api/v1/api-keys`) or edit existing key caps in the key list dialog, while assigned company users keep ordinary key creation and read-only view of existing key caps in that dialog, and the creation token stays one-time and ephemeral; `/console/billing/` ([`apps/console/src/app/billing/page.tsx`](../../apps/console/src/app/billing/page.tsx)) redirects existing bookmarks for company admins and global super admins to `/console/settings/company/billing/` and for assigned company users to `/console/settings/project/`. The UI reports the real state when the feature is disabled and does not invent a balance.
- Company admins and super admins can change money settings. Assigned users see read-only limits for their project (on `/console/settings/project/`) and keys (in the `/console/api-keys/` limit dialog).
- **Approved `/console/settings/project/` extension** (on branch `feature/user-company-projects`, narrowly superseding the earlier project-assignment UI exclusion for this page only without claiming implementation or runtime verification until verified): general project `name` and optional `description` editing through the existing `PUT /api/v1/projects/{project_id}` endpoint for company admins and global super admins (read-only for ordinary assigned users, with no separate read-only project info panel); an admin-only project users section before the spending limit section over the existing `GET /api/v1/projects/{project_id}/members`, `PUT /api/v1/projects/{project_id}/members/{user_id}`, and `DELETE /api/v1/projects/{project_id}/members/{user_id}` endpoints that combines explicit project assignments with implicit company admins, marks company admins as visibly non-removable even if an explicit row exists, matches existing ordinary company members across pages through a name typeahead without creating new company memberships or project roles, remains unreadable to ordinary assigned users under the unchanged policy, and removes only the project assignment while leaving company membership, user account, project API keys, and project resources intact (key revocation stays explicit elsewhere); the project spending limit section retaining its existing financial rights and showing a truthful explanatory `billing_disabled` state and explicit error handling without claiming billing activation or any financial configuration change; and bottom project deletion through the existing `DELETE /api/v1/projects/{project_id}` endpoint for project managers only, with client-side exact-name confirmation, no request body, the `409` active-cron protection before the access cut (no automatic cron stop, retry, or restore, and the last project in a company may be deleted), immediate access and project key revocation, retained content-free metadata and accounting, and a truthful asynchronous cleanup state without promising immediate physical purge. It adds no new API endpoints, schema changes, roles, or financial configuration, and keeps company CRUD, global `super admin` UI, user account deletion, and company or resource transfer out of scope.
- A refused paid admission returns a typed HTTP `402` with `error.type` `billing_error` and a distinct `code`. The existing chat receives one of two ATP v3 events: `billing.limit_reached` or `billing.credit_exhausted`.
- Before admission the event has a `null` `turn_id` and no completion exists. During a turn it carries the real turn ID and never replaces the single terminal event.
- Reading, SSE, and Stop stay available at zero credit. A message refused for funds is never resent automatically after a top-up.
- Financial review states (for example a partial refund) stay conservative until an explicit reconciliation. No proportional refund is invented. The UI informs that a company in such a state can still be funded manually by card, but no paid work runs until reconciliation. This is information, not a new restriction.

## Endpoints

The existing OpenAPI document is canonical: [`packages/contracts/openapi.yaml`](../../packages/contracts/openapi.yaml), mirrored at [`docs/openapi.yaml`](../openapi.yaml). The 15 routes are:

| Method and path | Surface |
| --- | --- |
| `GET /api/v1/companies/{company}/billing/wallet` | Human |
| `GET /api/v1/companies/{company}/billing/transactions` | Human |
| `POST /api/v1/companies/{company}/billing/top-up-quotes` | Human |
| `POST /api/v1/companies/{company}/billing/top-ups` | Human |
| `POST /api/v1/companies/{company}/billing/payment-methods/setup` | Human |
| `PUT /api/v1/companies/{company}/billing/auto-recharge` | Human |
| `GET` and `PUT /api/v1/projects/{project}/spend-limit` | Human |
| `GET` and `PUT /api/v1/api-keys/{apiKey}/spend-limit` | Human (initial key `spend_limit` can also be set atomically by company admins or super admins on `POST /api/v1/api-keys`) |
| `POST /api/v1/billing/webhooks/stripe` | Stripe, signature on the raw body |
| `POST /internal/v1/billing/admissions/check` | Go gateway, HMAC |
| `POST /internal/v1/billing/reservations` | Go gateway, HMAC |
| `POST /internal/v1/billing/reservations/{reservation}/settle` | Go gateway, HMAC |
| `POST /internal/v1/billing/reservations/{reservation}/release` | Go gateway, HMAC |

Stripe transport is split. The webhook route verifies the raw body signature with the official `stripe/stripe-php` 22.1.0 SDK. Ordinary Stripe REST calls (`StripeApi`) use the Laravel `Http` client against the fixed Stripe base URL with the pinned `Stripe-Version` header, so they stay testable under the global HTTP isolation and `Http::fake()`, with no static SDK client shared across requests. The activation steps below do not depend on a different SDK version.

The internal routes are not exposed by the edge and use a dedicated secret and the audience `envai-billing`. The gateway holds no money grants and never talks to Stripe. Money lives only in Laravel services over PostgreSQL. Go runs no money SQL.

## Configuration surface

All non-secret settings are versioned files, not `.env`.

### `apps/control-plane/config/billing.php`

- `enabled` defaults to `false` (`BILLING_ENABLED` runtime hook, default `false`).
- With billing disabled, protected chat OCR still runs without an EnvAI wallet, tariff, reservation, or debit. The Mistral account and all attachment, turn-authorization, and OCR-response checks are still required; Mistral may bill the configured provider account independently. The billing requirement is pinned in the submission transaction, so turning billing off does not waive an existing settlement, and turning it on does not retroactively bill an already authorized unbilled submission.
- `currency` is `EUR`, `scale` is `12`.
- `topup.fee_basis_points` is `550`, `topup.fee_policy_version` is `2026-10-30`.
- `auto_recharge.minimum_amount` is `10` and `minimum_threshold` is `5`.
- `stripe.api_version` is `2026-09-30.endive`. `stripe.livemode` defaults to `false` and reads `BILLING_STRIPE_LIVEMODE` in the control plane, scheduler, and worker services. Keep the same mode across them. Set it to `true` only with the live Stripe API key and a live webhook signing secret from the same Stripe account. This selects the payment mode; it does not enable billing or configure Stripe Tax. Drain in-flight test payments before switching and do not reuse test Customer or payment-method IDs in live mode.
- `internal_channel` sets audience, a 60 second timestamp skew, a 120 second nonce TTL, and a 131072 byte body limit.
- `stripe.secret`, `stripe.webhook_secret`, and `internal_channel.secret` read `STRIPE_SECRET`, `STRIPE_WEBHOOK_SECRET`, and `ENVAI_BILLING_SERVICE_SECRET`.

### `apps/control-plane/config/billing_payments.php`

- `enabled` defaults to `false` (`BILLING_PAYMENTS_ENABLED` runtime hook, default `false`, internal config key `billing_payments.enabled`). Payment endpoints are enabled when both `billing.enabled` and `billing_payments.enabled` are `true`, while payment readiness remains false (the wallet JSON reports `enabled: true` and `payments_configured: false`) until `STRIPE_SECRET`, `STRIPE_WEBHOOK_SECRET`, `stripe.tax_code`, and the four return URLs are configured.
- `stripe.tax_code` defaults to `null` (`BILLING_STRIPE_TAX_CODE` runtime hook).
- `checkout.success_url`, `checkout.cancel_url`, `setup.success_url`, and `setup.cancel_url` default to `null` (`BILLING_CHECKOUT_SUCCESS_URL`, `BILLING_CHECKOUT_CANCEL_URL`, `BILLING_SETUP_SUCCESS_URL`, and `BILLING_SETUP_CANCEL_URL` runtime hooks).
- Checkout requires the card method, a billing address, tax id collection, and automatic tax.
- `auto_recharge.scan_limit` is `50`, `submission_lease_seconds` is `300`, and `queue` is `default`.

### Stripe metadata fields written by the code

| Object | Metadata keys |
| --- | --- |
| Customer | `company_id` |
| Manual top-up session and payment intent | `company_id`, `topup_id`, `funding_source` (`manual`), `quote_version`, `credit_minor`, `fee_minor` |
| Payment method setup | `company_id`, `setup_id`, `consent_version` |
| Automatic top-up payment intent | `company_id`, `topup_id`, `funding_source` (`automatic`), `quote_version`, `auto_recharge_config_version` |

### `apps/control-plane/config/billing_tool_tariffs.php`

Exa and Sprite tariffs ship as `null`. A `null` tariff is unquotable, so the paid step fails closed while billing is enabled. The code contains no published prices. The operator conditions before full payment and tool activation are the Stripe secrets, the tax code, the checkout and setup URLs, and the tariffs, all `null` or unset in the shipped configuration.

- `exa.operations.search` and `contents`: `id`, `version`, `unit`, `currency`, `unit_price`, `max_units`.
- `sprites.operations.sprite_exec` and `sprite_session`: `id`, `version`, `currency`, `cpu_ms_price`, `ram_gb_ms_price`, `max_cpu_ms`, `max_ram_gb_ms`.

The operator must enter the provider's currently published rate, units, and version. The configured limits only bound the quote. A tariff snapshot is captured with each reservation, so a later edit never reprices a running job.

Sprite sessions quote `max_powered_ms` and a `cleanup_grace_ms` of 5000. The gateway enforces that deadline. If the observed source units exceed the expected bound, the excess is booked as a technical overage. A failed close leaves the cost unknown, never freed. A physical provider cost already incurred cannot be undone: it is recorded as a technical negative balance and blocks new work.

### Media

An unknown media hold is purged as an aggregate only, with no individual financial identifiers. The 2 hour media privacy rule is unchanged.

## Local demo activation, Stripe variables, and webhook tunnel

The explicitly authorized local demo (`APP_ENV=local`, Compose project `envai-console-demo-20261022`) is active with ten healthy services. Both billing migrations are applied and Laravel and Go enforcement are enabled. After the operator supplied Stripe test credentials and the tax classification, the 2026-10-31 reload reports `payments_configured: true`, test mode, and matching service secrets. The operator's Stripe CLI remains running. These checks verify loaded configuration, not Stripe account validity, webhook delivery, or a completed payment. The running stack masks the Laravel dotenv with an empty file and loads credentials from private host files outside the repository, not the repository root `.env`.

The PHP services mount `/home/lorenzo/.cache/envai-demo-billing-20261030/runtime-vendor` read-only. It contains the 173 approved locked packages, including Stripe 22.1.0; the root-owned host vendor remains unchanged. Keep this runtime artifact and the private profile available while the demo runs.

1. **Pre-activation backups and schema scope**:
   - Private custom-format backups of the two preserved demo PostgreSQL databases (`console_demo` and `envai_fake_filesystem`, never the disposable Pest `testing` database) are written under `/home/lorenzo/.cache/envai-demo-billing-20261030/backups/`, and baseline and comparison files under `/home/lorenzo/.cache/envai-demo-billing-20261030/metadata/` contain only aggregate verification metadata. The private backup directory contains sensitive full database dumps with mode `0600`; never publish them.
   - Only the two incremental schema migrations (`2026_10_30_000001_create_billing_tables` and `2026_10_30_000002_add_billing_payment_snapshots_and_wallet_financial_state`) were applied once, with no database reset, no reseed, no free credit, and no changes to users, passwords, roles, permissions, or API keys.
   - Laravel (`billing.enabled`) and Go (`BILLING_ENABLED`) enforcement gates turn on together upon promotion while versioned defaults outside the demo remain `false`. Existing demo companies start with automatic top-up off and `0` EUR credit, so new paid admissions return typed `402` while reads, SSE, and Stop continue to work.
   - The demo profile preserves the shared database cache (`CACHE_STORE=database`), database queue (`QUEUE_CONNECTION=database`), Redis API key denylist, shared HMAC secret (`ENVAI_BILLING_SERVICE_SECRET`), and non-root `queue` and `scheduler` services so `billing:payments-worker` executes without host `artisan`.
2. **Where to place Stripe secrets for this demo**:
   - Place secrets only in `/home/lorenzo/.cache/envai-demo-billing-20261030/billing.secrets.env` with mode `0600`.
   - Keep only these three secret variable names in that file:

     ```dotenv
     STRIPE_SECRET=sk_test_replace_with_your_test_secret_key
     STRIPE_WEBHOOK_SECRET=whsec_replace_with_stripe_cli_signing_secret
     ENVAI_BILLING_SERVICE_SECRET=keep_generated_local_hmac_secret
     ```

   - `ENVAI_BILLING_SERVICE_SECRET` is generated by the local preparation tooling and shared by `control-plane`, `queue`, `scheduler`, and `gateway`; do not change it unless rotating it across those containers together. Never commit real secret values.
3. **Where non-secret demo settings live**:
   - Non-secret runtime settings for `envai-console-demo-20261022` live in `/home/lorenzo/.cache/envai-demo-billing-20261030/billing.overlay.yaml` (never in `billing.secrets.env`), setting `BILLING_ENABLED=true`, `BILLING_PAYMENTS_ENABLED=true` (`billing_payments.enabled`), `stripe.livemode = false`, and the return URLs on `http://100.115.67.57:8111/console/billing/?company={company}` (`status=success`, `status=cancel`, `setup=success`, `setup=cancel`).
   - Leave `BILLING_STRIPE_TAX_CODE` (`stripe.tax_code`) empty until your Stripe Tax product classification is confirmed; never invent a tax code or hardcode a 22 percent VAT rate. While `STRIPE_SECRET`, `STRIPE_WEBHOOK_SECRET`, or `BILLING_STRIPE_TAX_CODE` is unset, payment readiness remains false and `/console/billing/` plus `GET /api/v1/companies/{company}/billing/wallet` report JSON fields `enabled: true` and `payments_configured: false`.
4. **How to run the Stripe webhook tunnel for this demo**:
   - Following the [Stripe webhooks documentation](https://docs.stripe.com/webhooks) and the [Stripe CLI usage guide](https://docs.stripe.com/stripe-cli/use-cli), local test webhook delivery uses the Stripe CLI (`stripe listen`) and does not require a public URL or a webhook endpoint in the Stripe dashboard.
   - The operator's Stripe CLI is running and was left untouched by the reload. For a future setup, follow the [Stripe CLI usage guide](https://docs.stripe.com/stripe-cli/use-cli); repository tooling does not install the CLI, log in, or start forwarding.
   - Authenticate with `stripe login` (or export `STRIPE_API_KEY` in the shell environment; never pass `--api-key` inline on the command line) and forward test webhooks to the local demo edge on port `8111` at relative API path `/api/v1/billing/webhooks/stripe`:

     ```bash
     stripe login
     stripe listen --forward-to http://127.0.0.1:8111/api/v1/billing/webhooks/stripe
     ```

   - `stripe listen` defaults to test mode; do not pass `--live`. The `whsec_...` secret printed by `stripe listen` belongs to the CLI forwarding session and differs from any Stripe dashboard endpoint secret. Copy that CLI secret into `STRIPE_WEBHOOK_SECRET` in `/home/lorenzo/.cache/envai-demo-billing-20261030/billing.secrets.env`, then run the reload target from the repository root (`/home/lorenzo/Documents/github-digitalygo/1-1-5-envai-aaas`), where `verification.mk` supplies the private `COMPOSE` and `DC` wrapper defaults:

     ```bash
     make -f Makefile -f /home/lorenzo/.cache/envai-demo-billing-20261030/verification.mk DEMO_BILLING_APPROVED=1 demo-billing-reload
     ```

   - Do not use `stripe trigger` as proof that wallet crediting works: generic CLI fixture events lack the local `company_id`, `topup_id`, `quote_version`, `credit_minor`, and `fee_minor` metadata and a matching local `company_credit_topups` row. Verify crediting with a real test-mode Checkout top-up from `/console/billing` after setting `STRIPE_SECRET`, `STRIPE_WEBHOOK_SECRET`, and `BILLING_STRIPE_TAX_CODE`.
   - If a remote test environment ever requires a public HTTPS webhook tunnel instead of `stripe listen`, place a path-filtering reverse proxy in front of Cloudflare Tunnel or ngrok that forwards only `POST /api/v1/billing/webhooks/stripe`, and never expose the full demo port `8111`, authenticated APIs, or the private `100.*` VPN interface.

## Operator activation checklist

For a general environment activation, run each step on the target environment with root `make` targets only. Never use `artisan` on the host, `vendor/bin/sail`, `migrate:fresh`, or `db:seed` as part of a normal start.

1. Back up the target databases and snapshot metadata before running migrations, and preserve all existing data. These are incremental migrations, not a database reset.
2. Install dependencies from the lock file before running the new code. The only new package is `stripe/stripe-php` 22.1.0, for the Stripe API version `2026-09-30.endive`:

   ```bash
   make composer ARGS="install --no-interaction"
   ```

3. Apply the two incremental, schema-only migrations (`2026_10_30_000001_create_billing_tables` and `2026_10_30_000002_add_billing_payment_snapshots_and_wallet_financial_state`) with the root target:

   ```bash
   make migrate
   ```

   The migrations create no wallet, import no past consumption, and add no exchange-rate table. When deploying the verified Mistral OCR zero-hold source slice, also apply `2026_11_05_000001_add_admission_mode_to_billing_reservations` via `make migrate` before serving the new code (never via `migrate:fresh` or a database reset). Its rollback refuses to erase or reinterpret existing zero-hold admission records.
4. In the root `.env`, add only secret values, by name:
   - `STRIPE_SECRET`
   - `STRIPE_WEBHOOK_SECRET`
   - `ENVAI_BILLING_SERVICE_SECRET`

   `ENVAI_BILLING_SERVICE_SECRET` must be the same HMAC secret for Laravel and Go. Do not reuse the cron or wiki secrets. Do not commit real values and do not add them to `.env.example`.
5. Set the non-secret values in the versioned config files and commit them through your normal review:
   - `billing.enabled` to `true`.
   - `billing_payments.enabled` to `true`, only after the Stripe items below.
   - `stripe.tax_code`, `checkout.success_url`, `checkout.cancel_url`, `setup.success_url`, `setup.cancel_url`. These are `null` by default and must be set, and Stripe Tax must be configured for them to work.
   - The Exa and Sprite tariffs from the provider's current published rates. Leave them `null` to keep those tools failing closed.
6. For the Go gateway, the versioned Compose entry is `BILLING_ENABLED: "${BILLING_ENABLED:-false}"`. Supply `BILLING_ENABLED=true` in the explicit runtime environment used to start Compose, or use a reviewed Compose override; do not add the toggle to the secrets-only `.env`. Keep Laravel and Go enforcement enabled together before admitting paid work. The private `BILLING_CONTROL_PLANE_URL` stays `http://control-plane`, and the shared secret is passed as `ENVAI_BILLING_SERVICE_SECRET`.
7. In the Stripe dashboard, which only you can do:
   - Register the webhook endpoint for `POST /api/v1/billing/webhooks/stripe` and copy its signing secret into `STRIPE_WEBHOOK_SECRET`.
   - Configure Stripe Tax and your tax registrations.
   - Keep test mode until a supervised test payment succeeds.
8. Restart the stack with the root targets. The scheduler registers `billing:payments-worker --auto-recharge` every minute, `billing:payments-worker --reconcile --limit=50` hourly, and `billing:compute-model-medians` every six hours (`onOneServer`, `withoutOverlapping`, with cold-cache recomputation on first LLM quote if the shared cache key is absent), and the queue worker must be running. The auto-recharge jobs are dispatched on the queue after the database commit.
9. Check the stack, then open `/console/settings/company/billing/` (or `/console/billing/`, which redirects company admins there) as a company admin and confirm the wallet JSON reports `enabled: true` and `payments_configured: true` before offering real funds.

Rollback is a configuration change: set both enable flags to `false`. Existing ledger rows stay. No manual clear command for a financial review state is public, and none is documented here.

## Not performed by the coding work

- No live Stripe configuration, dashboard webhook registration, tax setup, Stripe login, tunnel execution, or live payment.
- No demo fixture reset, no reseed, no free credit, and no change to users, passwords, roles, permissions, or API keys.
- No push, commit, or YouTrack closure.
- No real values for any secret, tariff, or tax code in versioned files.

## Verification and troubleshooting

- The local demo reports billing enabled and payments unconfigured until the test Stripe secrets and tax code are supplied. Other environments remain disabled until their operator completes activation.
- A refused turn with `billing_error` and status `402` means a cap or the company credit blocked it. It is not a key revocation and is not retried.
- Tool calls failing with an unquotable error mean a tariff is still `null`.
- Tests: see [Testing](../contributing/testing.md). Run Pest with `-e DB_DATABASE=testing` as that guide requires.
