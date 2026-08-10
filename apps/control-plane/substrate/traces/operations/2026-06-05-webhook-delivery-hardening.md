---
status: completed
created_at: 2026-06-05
files_edited:
  - app/Jobs/AI/DeliverImageGenerationWebhook.php
  - app/Models/ImageGenerationDeliveryEvent.php
  - database/migrations/2026_06_04_000001_add_response_status_code_to_image_generation_delivery_events_table.php
  - database/migrations/2026_06_04_000002_deduplicate_and_add_unique_index_to_image_generation_delivery_events_table.php
  - tests/Unit/Jobs/AI/DeliverImageGenerationWebhookTest.php
  - tests/Unit/Migrations/DeduplicateDeliveryEventsMigrationTest.php
  - substrate/traces/status/2026-06-04-webhook-delivery-workspace-state.md
  - substrate/traces/reviews/2026-06-04-webhook-delivery-idempotency-security.md
rationale:
  - Persist the outbound client webhook HTTP response status code so delivery failures are diagnosable without reading payload JSON or queue logs.
  - Stop false outbound delivery failures on dual-stack hosts by preferring reachable IPv4 DNS answers over unreachable IPv6 answers in the current queue-worker environment.
  - Make outbound delivery idempotent under duplicate execution by collapsing duplicate rows, enforcing a unique delivery key per request and event, and reclaiming stale in-progress claims safely.
supporting_docs:
  - AGENTS.md
  - .github/CONTRIBUTING.md
  - substrate/directives/images/DRC-async-image-generation-lifecycle.md
  - substrate/directives/providers/DRC-ai-provider-driver-architecture.md
  - substrate/traces/reviews/2026-06-04-webhook-delivery-idempotency-security.md
  - substrate/traces/status/2026-06-04-webhook-delivery-workspace-state.md
---

# Summary of changes

The outbound image-generation webhook delivery path was hardened in three places. `ImageGenerationDeliveryEvent` now stores a dedicated `response_status_code`, DNS pinning in `DeliverImageGenerationWebhook` now prefers IPv4 before IPv6 for dual-stack hosts, and delivery tracking is now idempotent per `(request_id, event_name)` with stale-claim recovery for rows stuck in `attempting`.

# Technical reasoning

The user-provided `ide_*` rows exposed two concrete runtime problems. First, outbound delivery rows only stored `delivered` or `failed`, so a client callback returning 404, 500, or a transport exception all collapsed into the same opaque failure state. Adding `response_status_code` keeps the queue job, DB row, and postmortem evidence aligned without changing the public webhook payload.

Second, the queue worker could reach `webhook.site` over IPv4 but not over IPv6. The previous resolver explicitly preferred AAAA records when present and then pinned cURL to one chosen address through `CURLOPT_RESOLVE`, which disabled any natural family fallback. The fix keeps DNS pinning and SSRF protection intact, but it now selects a public IPv4 answer first and only falls back to IPv6 when no IPv4 address exists.

Third, duplicate `ide_*` rows for the same request showed that outbound delivery needed stronger idempotency than a plain insert. The final implementation uses a canonical delivery row keyed by `(request_id, event_name)`, adds a unique index after deduplicating historical rows, and moves the attempt claim into an atomic conditional update. Fresh `attempting` rows suppress duplicate in-flight sends, `delivered` rows suppress later re-sends, and stale `attempting` rows older than the bounded lease window can be reclaimed so one crashed worker does not permanently suppress client notification.

The dedupe migration was ordered to preserve `delivered` evidence first, then the most recent `delivered_at`, then attempt and update recency. This avoids deleting the authoritative delivered record when mixed delivered/failed duplicates already exist.

# Impact assessment

- Outbound delivery observability improves immediately: failed webhook callbacks now preserve the exact HTTP status code when a response exists.
- The current queue-worker environment will no longer misclassify `webhook.site`-style dual-stack destinations as failed solely because the worker cannot open IPv6 connections.
- Duplicate finalization or repeated queue execution will no longer create multiple delivery rows for the same request and event, and stale in-progress claims can recover automatically after the lease window.
- Existing delivery history is normalized by the new unique-key migration, which removes duplicate rows while preserving the delivered record when mixed statuses exist.

# Validation steps

- Read and verified the full source of `app/Jobs/AI/DeliverImageGenerationWebhook.php`, `app/Models/ImageGenerationDeliveryEvent.php`, both new delivery-event migrations, and the modified delivery tests.
- Verified the pre-existing workspace baseline with `git status --short` and documented it in `substrate/traces/status/2026-06-04-webhook-delivery-workspace-state.md`.
- Confirmed the environment-specific DNS issue from the queue worker:
  - `vendor/bin/sail exec queue-worker sh -lc "curl -6 -I --max-time 5 https://webhook.site ..."` failed to connect.
  - `vendor/bin/sail exec queue-worker sh -lc "curl -4 -I --max-time 5 https://webhook.site ..."` returned `HTTP/2 200`.
- Verified there are no duplicate `(request_id, event_name)` delivery keys left in the local database after the migration with a direct DB query from Sail PHP.
- Ran `vendor/bin/sail artisan migrate:status` and confirmed both new delivery-event migrations are applied.
- Ran `vendor/bin/sail artisan test --compact --filter="DeliverImageGenerationWebhook|DeduplicateDelivery"` and verified `65 passed` with `142 assertions`.
- Ran `vendor/bin/sail bin pint --dirty --format agent` and verified a passing result.
- Ran the mandatory security gate through `security-review-specialist`, then read the updated review file `substrate/traces/reviews/2026-06-04-webhook-delivery-idempotency-security.md`. The initial stale-claim and delivered-row-retention findings were resolved in the follow-up review update dated `2026-06-05`.
