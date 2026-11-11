---
status: completed
created_at: 2026-11-02
updated_at: 2026-11-02
files_edited:
  - /home/lorenzo/.cache/envai-demo-billing-20261030/compose
  - /home/lorenzo/.cache/envai-message-preparation-20261102/preparation.overlay.yaml
  - /home/lorenzo/.cache/envai-message-preparation-20261102/preparation.secrets.env
  - /home/lorenzo/.cache/envai-message-preparation-20261102/compose
  - /home/lorenzo/.cache/envai-message-preparation-20261102/runtime.mk
  - substrate/traces/plans/2026-11-02-message-preparation-runtime.md
rationale:
  - Configure the existing internal message preparation path rather than bypass idempotency or change application code.
  - Preserve the existing deployment while recreating only the consumers of the missing settings.
supporting_docs:
  - ../plans/2026-11-02-message-preparation-runtime.md
  - ../plans/2026-11-02-chat-billing-fix.md
  - 2026-10-27-project-shared-skills.md
  - 2026-10-30-company-credit-billing.md
  - ../../../apps/control-plane/substrate/directives/auth/DRC-envai-company-project-tenancy.md
  - ../../../apps/control-plane/substrate/directives/infrastructure/DRC-envai-aaas-control-execution-plane.md
---

# Message preparation runtime configuration

## Summary of changes

Configured `CHAT_ATTACHMENTS_CONTROL_URL` and a new private shared `CHAT_ATTACHMENTS_SERVICE_TOKEN` on the existing local Envai deployment. Recreated only gateway and control plane, with the same image IDs, after the user authorized the current `feature/user-company-projects` branch and restart.

## Technical reasoning

The native gateway already supports durable preparation for idempotent text messages, but its deployed private Compose profile lacked both settings. Root `compose.yaml` and application code did not need changes. The new overlay sets the gateway base URL to `http://control-plane:80` and maps the same secret explicitly into both services. The attachments feature flag remains false; this does not enable uploads or provider tools.

The shared token is generated independently and stored only in the private secret file, mode 0600 inside a mode-0700 directory. No token value or fingerprint is in this record. The wrapper clears inherited overrides and layers one secret file and one explicit-environment overlay onto the unchanged billing wrapper. There is no service-level env_file and no secret in shell arguments.

The first operational comparison incorrectly combined Compose files from different service generations. The orchestrator rejected that comparison and required the ordered four files declared by the two actual target containers. The corrected render matched the live environment, images and runtime configuration, so no unrelated upgrade was necessary.

## Impact assessment

- Gateway and control plane have new container IDs; their image IDs are unchanged.
- The other eight service IDs, all image IDs, networks, volumes, bindings, hardening, provider settings and billing settings are preserved.
- No application source, dependency, migration, seed, schema, existing credential, workspace or playground file changed. Pre-existing onboarding work and the separate email-plan work remain untouched.
- No real message, original-message replay, chat reset, provider request, billing admission or paid inference was performed.
- Both target services and all eight unrelated services are healthy and remain running.

For future gateway/control-plane recreation, use the persistent private profile at `/home/lorenzo/.cache/envai-message-preparation-20261102/compose`. It includes the preparation overlay and token file; the older billing wrapper alone does not. The corresponding private Make include is `runtime.mk` in that directory and is loaded alongside the repository's root Makefile. The apply target uses only `up -d --no-deps --no-build --pull never gateway control-plane`; do not replace it with a broad restart or rebuild.

## Validation steps

The orchestrator independently verified the following:

- Entire old/new effective Compose configurations match after removing exactly the three intended environment additions.
- The same private secret resolves for both target services, no token literal is present in non-secret artifacts, modes are private, and inherited environment values cannot override the approved inputs.
- Root Make configuration validation, shell syntax and apply dry-run passed.
- Existing hermetic Go gateway and attachment tests passed through root Make in an isolated test project with no provider credentials. Go selected the module-required toolchain. The temporary containers, network and cache volumes were removed.
- After the scoped restart, all ten containers are healthy, exactly the two authorized IDs changed, all image IDs match, and both target environments contain the approved values.
- Through root Make Artisan, effective Laravel token presence and equality passed. The internal resolve endpoint returned 403 without a token, 403 with a synthetic wrong token and 422 with the configured token and deliberately empty JSON. Required-field validation occurs before the action, so these probes do not prepare or execute messages.
- Operator before/after counts for completions, invocations, context and events were unchanged; no active work was present at restart.
- Non-secret runtime package hash remained `fb59a5b11b9541edd1525bce10408042a369b92092e99c8568fc2d01507a1d65` through preparation and application. Pre-apply quality and focused security returned PASS; final operational quality returned PASS.

Executable source coverage is N/A for this configuration-only change under repository policy. No shared-database Pest suite was run because it uses RefreshDatabase. This verification proves configuration, service authentication and validation behavior, not a successful paid turn. Sanitized evidence is stored in the private profile directory as `prepared-evidence.json` and `applied-evidence.json`; the [living plan](../plans/2026-11-02-message-preparation-runtime.md) records decisions and gate continuity.

## Update 2026-11-02: canonical configuration restored and consolidated

The subsequent mail deployment recreated the control plane through the older billing wrapper and lost its preparation token. The user-approved [chat repair](../plans/2026-11-02-chat-billing-fix.md) restored it without rotating the secret. The canonical `/home/lorenzo/.cache/envai-demo-billing-20261030/compose` now loads preparation and mail configuration together, plus the corrected gateway image/build overlay. `/home/lorenzo/.cache/envai-message-preparation-20261102/compose` is a compatible passthrough; the earlier instruction that the billing wrapper alone lacks preparation is superseded.

Parent compared actual service state, not only old rendered configuration: gateway and control plane were recreated, the other ten IDs and images are unchanged, and all twelve services are healthy. All mounts, ports and networks remain unchanged. Correct internal token reaches 422 field validation; absent/wrong token stays 403. Effective Laravel preparation, SMTP and billing settings pass, with no new turn, paid call or data reset. The code fix, exact image provenance, quality/security PASS and test evidence are recorded in the completed repair plan. Patched build context is retained because the canonical wrapper uses it for future builds; disposable verification resources were removed.
