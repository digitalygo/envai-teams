---
status: completed
created_at: 2026-06-04
updated_at: 2026-06-05
reviewer: security-review-specialist
target: webhook delivery idempotency and delivery-event migrations
scope: focused review of DeliverImageGenerationWebhook, ImageGenerationDeliveryEvent, delivery-event migrations, focused unit tests, and touched outbound webhook runtime behavior
supporting_docs:
  - git status --short, run locally in session
  - focused git diff for scoped webhook delivery files, run locally in session
  - substrate/directives/images/DRC-async-image-generation-lifecycle.md
  - substrate/traces/reviews/2026-05-30-image-generation-foundation-security.md
git_commit: c4fe4c0
branch: feature/base
topic: security review for webhook delivery changes
---

## Summary

Two findings. Medium: delivery claim can stick in `attempting` and suppress client webhook delivery forever after a worker crash or post-claim exception. Low: dedupe migration can keep a later failed duplicate over an earlier delivered duplicate, causing audit loss and possible duplicate webhook delivery.

## Scope and methodology

Reviewed current working-tree status, focused scoped diff, full scoped files, original delivery-event migration, delivery enum/listener/event path, async lifecycle directive, and existing review threads. Source and diff review only. No Docker, scanner, Sail tests, queue workers, migrations, active endpoint tests, provider calls, network, or target-network tests run.

## Findings by severity

### Medium

#### 🟡 risk: claimed delivery can stick in `attempting` forever

- **Location** — `app/Jobs/AI/DeliverImageGenerationWebhook.php:55-77`; `app/Jobs/AI/DeliverImageGenerationWebhook.php:103-126`; `substrate/directives/images/DRC-async-image-generation-lifecycle.md:300-309`
- **Evidence** — Job claims before payload build and HTTP send. `claimDeliveryAttempt()` changes the row to `attempting`, increments `attempt_count`, and sets `last_attempt_at`. Future claims exclude both `attempting` and `delivered`. If the worker dies, times out, hits a post-claim exception before the HTTP `try`, or fails on the final `save()`, the row stays `attempting`; later jobs return without sending.
- **Impact** — One crash or uncaught post-claim failure can permanently drop the outbound completion webhook for a terminal image request. Client notification is lost until manual database repair. This violates the directive requiring finalization and outbound notification scheduling to be idempotent and safe under concurrency.
- **False-positive notes** — Normal HTTP exceptions inside the `try` are caught and mark the row `failed`. Concurrent duplicate jobs are suppressed while the first worker finishes. Gap is stale lease recovery after the claim is written but before final status is saved.
- **Remediation** — Make `attempting` a lease, not a terminal lock. Allow reclaim when `last_attempt_at` is older than the worker timeout plus margin, or add a `failed()` handler that moves stale attempts back to `failed`. Catch payload-build and final-save failure paths where possible. Add tests for stale `attempting` recovery and exception after claim.

### Low

#### 🟡 risk: dedupe migration can delete delivered evidence and keep later failure

- **Location** — `database/migrations/2026_06_04_000002_deduplicate_and_add_unique_index_to_image_generation_delivery_events_table.php:12-24`; `app/Jobs/AI/DeliverImageGenerationWebhook.php:46-55`
- **Evidence** — Migration deletes duplicate `(request_id, event_name)` rows and keeps one row by `attempt_count DESC, updated_at DESC`. It does not prefer `status = delivered` or non-null `delivered_at`. If duplicates contain a delivered row with lower `attempt_count` and a later failed row with higher `attempt_count`, the delivered row is deleted. The job skips only rows whose retained status is `delivered`; retained `failed` rows are claimable again.
- **Impact** — Migration can lose authoritative delivered status, delivered timestamp, payload, and response code evidence. After deploy, a duplicate finalization job can resend a completion webhook even though the client already received one, breaking idempotency for clients with side effects.
- **False-positive notes** — Risk needs pre-existing duplicate delivery rows with mixed statuses. If all duplicates have same status, or highest attempt row is delivered, impact does not occur. Migration intentionally deletes data, so production data shape matters.
- **Remediation** — Change dedupe ordering to keep delivered rows first, then latest delivered/updated row, then highest failed attempt. Archive duplicates into a backup table or export before deletion. Add migration coverage for delivered-plus-failed duplicates and verify the delivered row survives before adding the unique index.

## Remediation timeline

1. Fix stale `attempting` recovery before relying on delivery uniqueness for queue idempotency.
2. Fix dedupe ordering before running the migration on data that may already contain duplicate delivery rows.

## Validation notes

Retest duplicate queued delivery where the first job claims then crashes before final `save()`; expect a later job to reclaim after a bounded stale interval and send once. Retest migration with duplicate rows where one is `delivered` and one is later `failed`; expect delivered row retained and no resend after migration. Recheck SSRF guard with denied literal IPs, denied DNS answers, dual-stack public DNS, IPv4-mapped IPv6, and redirect responses; expect no private-network POST and redirects disabled.

## Update: 2026-06-05 by security-review-specialist

### Prior finding status

- Claimed delivery can stick in `attempting` forever (medium): resolved —
  `claimDeliveryAttempt()` now reclaims `attempting` rows when
  `last_attempt_at` is older than 60 seconds, then refreshes the row before
  sending.
- Dedupe migration can delete delivered evidence and keep later failure (low):
  resolved — migration ordering now ranks `status = 'delivered'` first, then
  `delivered_at DESC NULLS LAST`, then attempt and update recency.

### New findings

None.

### New validation notes

Source and diff review only. No Docker, scanner, Sail tests, queue workers,
migrations, active endpoint tests, provider calls, target-network tests, or
secret review beyond scoped files. Focused evidence:

- `app/Jobs/AI/DeliverImageGenerationWebhook.php:103-135` implements stale
  `attempting` lease reclaim.
- `tests/Unit/Jobs/AI/DeliverImageGenerationWebhookTest.php:768-830` covers
  stale reclaim and fresh `attempting` suppression.
- `database/migrations/2026_06_04_000002_deduplicate_and_add_unique_index_to_image_generation_delivery_events_table.php:18-24`
  prefers delivered rows during dedupe.
- `tests/Unit/Migrations/DeduplicateDeliveryEventsMigrationTest.php:55-203`
  covers delivered-over-failed and delivered-over-pending ordering.
