---
status: completed
created_at: 2026-05-31
files_edited:
  - app/Models/Concerns/HasPrefixedUlid.php
  - app/Models/User.php
  - app/Models/ImageGenerationRequestRecord.php
  - app/Models/ImageGenerationProviderEvent.php
  - app/Models/ImageGenerationDeliveryEvent.php
  - app/Models/ImageUploadRecord.php
  - app/Http/Requests/v1/Image/GenerateRequest.php
  - database/migrations/0001_01_01_000000_create_users_table.php
  - database/migrations/2026_05_30_143017_create_image_generation_requests_table.php
  - database/migrations/2026_05_30_143018_create_image_generation_provider_events_table.php
  - database/migrations/2026_05_30_143018_create_image_generation_delivery_events_table.php
  - database/migrations/2026_05_31_181112_create_image_upload_records_table.php
  - tests/Feature/Http/Actions/v1/Image/GenerateActionTest.php
  - tests/Unit/Models/HasPrefixedUlidTest.php
rationale:
  - Replace opaque ULID primary keys with human-readable prefixed ULIDs (usr_, igr_, ipe_, ide_, upl_) so every model ID is self-identifying by type at a glance without joins or lookups.
  - Introduce a reusable Trait so all future models can adopt the same prefixed-ID convention with minimal boilerplate.
  - Align the upload_id validation regex in GenerateRequest with the new prefixed format and the HasPrefixedUlid trait's prefixRegex.
  - Ensure existing image-generation tests still pass after the ID format change and that new unit tests exercise the trait generically across all five models.
supporting_docs:
  - AGENTS.md
  - .github/CONTRIBUTING.md
  - substrate/traces/status/2026-05-31-prefixed-ulid-preexisting-changes.md
  - substrate/directives/images/DRC-canonical-image-generation-contract.md
  - substrate/directives/images/DRC-async-image-generation-lifecycle.md
  - substrate/directives/providers/DRC-ai-provider-driver-architecture.md
  - substrate/directives/providers/DRC-ai-provider-php-skeleton.md
  - substrate/directives/providers/DRC-replicate-phase-1-image-model-mapping.md
  - substrate/directives/providers/DRC-required-image-providers.md
---

# Summary of changes

Introduced the `HasPrefixedUlid` trait across all five active Eloquent models so every primary key is a human-readable string in `<prefix>_<ulid>` format. Updated `GenerateRequest` to validate `upload_id` inputs against the new `upl_` prefix pattern. Converted all model creation migrations from big integer auto-increment IDs to fixed-width string primary keys. Added a dedicated Pest unit test for the trait and ensured the existing feature test suite passes with the new ID format.

# Technical reasoning

The five active models (`User`, `ImageGenerationRequestRecord`, `ImageGenerationProviderEvent`, `ImageGenerationDeliveryEvent`, `ImageUploadRecord`) previously all used Laravel's standard `HasUlids` trait, which produces opaque 26-character ULID strings with no type-identifying prefix. While these IDs are globally unique, they provide zero signal about which model owns the ID when read in isolation — an `upload_id` reference in a generation request payload, for example, looked identical to any other ULID.

The solution introduces `HasPrefixedUlid`, a trait in `app/Models/Concerns/` that wraps `HasUlids` and overrides `newUniqueId()` to prepend a model-specific prefix (e.g., `usr_`). Each model declares its prefix via an abstract `prefix()` static method, enforced at the trait level:

- `User` → `usr_`
- `ImageGenerationRequestRecord` → `igr_`
- `ImageGenerationProviderEvent` → `ipe_`
- `ImageGenerationDeliveryEvent` → `ide_`
- `ImageUploadRecord` → `upl_`

The trait also overrides `isValidUniqueId()` to validate the full prefixed string, and exposes `prefixRegex()` as a public static helper so validation rules in Form Requests can stay in sync with the trait without hardcoding prefix magic strings. The `GenerateRequest` after-hook for `upload_id` validation now uses `prefixRegex()` from `ImageUploadRecord` instead of a handwritten pattern.

Migrations were converted from `$table->id()` (auto-incrementing `bigInteger`) to `$table->string('id', 30)->primary()`. The 30-character width accommodates the exact ID format: 3-letter prefix + underscore + 26-char ULID = 30 total characters.

The prefixed ULID direction was the requested migration path for this session, and the trait pattern follows standard Laravel conventions. The only trade-off is that string primary keys on PostgreSQL are slightly less compact than an auto-increment integer, but for the scale of this application the difference is immaterial and the readability benefit outweighs it.

# Impact assessment

All existing code that references model IDs through Eloquent relationships continues to work because Laravel casts the string primary key transparently. The `GenerateRequest` validation hook now validates `upload_id` payloads against `ImageUploadRecord::prefixRegex()` instead of a hardcoded string, which means the validation stays correct if the trait or prefix ever changes.

Future models that join the codebase should adopt `HasPrefixedUlid` by default, picking a short, descriptive prefix that does not collide with existing ones. The trait is the single enforcement point for ID format and validation, so adding a new prefixed model requires only declaring `prefix()` and using the trait — no migration, validation, or test plumbing changes needed elsewhere.

The pre-existing workspace-state baseline captured in `substrate/traces/status/2026-05-31-prefixed-ulid-preexisting-changes.md` was read and preserved. None of the prefixed ULID changes overwrote or conflicted with the unrelated image-upload baseline work listed there, though the `ImageUploadRecord` model and its migration were naturally touched by both efforts because the upload feature needed a prefixed ID from its inception.

One low-severity residual remains from the previous image-generation foundation work: the `GenerateRequest` `upload_id` regex now relies on `ImageUploadRecord::prefixRegex()`, which is better than a hardcoded string but does not add ownership isolation — the upload-id bearer reference pattern remains unchanged and is documented in `substrate/traces/reviews/2026-05-31-image-upload-security.md`.

# Validation steps

- Read the pre-existing workspace status file `substrate/traces/status/2026-05-31-prefixed-ulid-preexisting-changes.md` before starting any changes to understand the baseline uncommitted state and avoid overwriting unrelated work.
- Created `app/Models/Concerns/HasPrefixedUlid.php` with `newUniqueId()`, `isValidUniqueId()`, and `prefixRegex()` methods.
- Applied `HasPrefixedUlid` to all five models, replacing their previous `HasUlids` usage and adding the required `prefix()` static method on each.
- Converted all five model migrations from `$table->id()` to `$table->string('id', 30)->primary()`. This included the existing `users`, `image_generation_requests`, `image_generation_provider_events`, and `image_generation_delivery_events` migrations, as well as the new `image_uploads` migration.
- Updated `GenerateRequest` to use `ImageUploadRecord::prefixRegex()` in the `upload_id` input-image validation after-hook instead of a hardcoded pattern.
- Created `tests/Unit/Models/HasPrefixedUlidTest.php` with five dedicated test cases, one per model, each asserting the correct prefix, total length (30 chars), and ULID validity of the post-prefix portion.
- Ran `vendor/bin/sail artisan migrate:fresh --no-interaction` to reset the database and re-apply all migrations with the new string primary key columns.
- Ran `vendor/bin/sail bin pint --dirty --format agent` until no style violations remained.
- Ran `vendor/bin/sail artisan test --compact`; final result: **203 passed** and **613 assertions**, with zero failures or errors.
- The security-review-specialist gate was applied to the session scope and found no new vulnerabilities introduced by the prefixed ULID changes. No new review file was written because none was needed for this narrow schema-level change.
