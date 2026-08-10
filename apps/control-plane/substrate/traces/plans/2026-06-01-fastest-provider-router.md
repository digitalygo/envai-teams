---
status: draft
created_at: 2026-06-01
---

# Fastest-provider router for canonical image models

## Problem statement

Envai currently resolves one public `model` string to exactly one provider-driver and one model-driver pair. That works for provider-specific model codes, but it blocks the planned fastest-provider routing behavior for shared upstream models such as Nano Banana and Flux Kontext. The project is still pre-production, so we can make a deliberate breaking refactor now instead of carrying a compatibility layer.

The desired behavior is:

- public canonical model codes must be `<vendor>/<model>`, for example `google/nano-banana-2` and `flux/flux-kontext`
- concrete provider-bound model codes must become `<provider>/<vendor>/<model>`, for example `replicate/google/nano-banana-2`, `vertex/google/nano-banana-2`, and `fal/google/nano-banana-2`
- the real image-generation endpoint must route from the canonical model to the best provider automatically
- the request may optionally include `providers`, and routing must be restricted to that subset only
- provider choice must consider both recent speed in the last hour and longer-term reliability
- cold start must be handled explicitly because the repository currently has no production history in `image_generation_requests`

This plan covers the repository changes needed to introduce that router without violating the existing class-based driver architecture, while also correcting the current single-attempt lifecycle model so retries and provider fallbacks remain auditable and safe.

No `EXP-*` expectation files were present in `substrate/expectations/` during planning, so this plan is driven by repository rules, directives, traces, and verified code only.

## Decision summary

1. **Adopt canonical public model codes now.** The real image-generation endpoint will accept only canonical model codes in the form `<vendor>/<model>`. Existing provider-specific public codes are treated as pre-production internal details and will be renamed.
2. **Keep provider model definitions class-based.** The router will not move model definitions into config, cache, or database tables. Model-driver classes remain the source of truth, in line with `DRC-ai-provider-driver-architecture.md`.
3. **Split canonical routing from concrete resolution.** `ProviderRegistry` will continue to own globally unique concrete model codes, while a new router layer will own canonical alias resolution to a candidate set of concrete models.
4. **Add request-level provider narrowing.** The canonical request contract will gain an optional `providers` array. If present, routing and fallback are limited strictly to those provider keys.
5. **Persist attempt-level routing.** The current request row is not sufficient for cross-provider fallback because it stores a single `callback_token`, `provider_job_id`, and `provider_request_id`. A dedicated attempts table is required.
6. **Use cached routing snapshots backed by persisted attempt history.** The router will score candidates from a minute-level cache snapshot derived from attempt history, with raw history persisted in the database for auditability.
7. **Use a conservative first scoring algorithm.** The first implementation will combine one-hour latency, one-hour success rate, long-term Bayesian reliability, cold-start exploration, and a circuit-breaker state. It will not attempt full contextual bandits in the first pass.
8. **Update existing code in place.** No `v2` compatibility track will be created. Existing files under `app/Actions/v1`, `app/Http/Requests/v1`, `routes/api.php`, and the image-generation services are updated directly because the project is not yet in production.

## Target state

After implementation, the image-generation flow should behave as follows:

1. A client submits a request such as:

   ```json
   {
     "model": "google/nano-banana-2",
     "providers": ["vertex", "replicate"],
     "prompt": "Generate a cinematic product hero image",
     "webhook_url": "https://client.example.com/webhooks/images"
   }
   ```

2. The Form Request accepts the canonical `model` and optional `providers` syntax, rejects unknown top-level fields, and keeps provider-specific payload names out of the public contract.
3. The Action builds the canonical DTO, then delegates routing to a dedicated router service.
4. The router enumerates concrete candidates registered for `google/nano-banana-2`, narrows them to `vertex` and `replicate`, removes any incompatible candidates based on actual request fields, then scores the remaining candidates.
5. The router returns one chosen concrete model code such as `vertex/google/nano-banana-2` plus an ordered fallback list that remains inside the same requested provider subset.
6. The request row stores the canonical model and routing metadata. A separate attempt row stores the concrete provider, concrete model, callback token, provider identifiers, and lifecycle state for each upstream submission.
7. Webhooks and polling resolve and finalize the concrete attempt, not the canonical alias.
8. Public resources continue to echo the canonical `model` and the selected `provider`. Internal rows keep the concrete model and attempt history for reconciliation, metrics, and debugging.

## Architectural changes

### Public request contract

The real image-generation contract currently defines exactly ten canonical top-level fields in `DRC-canonical-image-generation-contract.md`. This plan intentionally expands that contract to eleven fields by adding:

- `providers`: optional array of provider keys, for example `['fal', 'vertex']`

Planned semantics:

- if omitted, all compatible providers for the canonical model are eligible
- if present, routing is restricted to that subset only
- if only one provider remains after filtering, the router performs direct resolution instead of comparative scoring
- if the subset is valid syntactically but no compatible candidate remains after capability filtering, the API returns `422`

This requires updating both image directives so the contract and architecture match the intended behavior.

### Model identity model

The codebase needs two model identities instead of one:

- **canonical model code**: stable client-facing alias such as `google/nano-banana-2`
- **concrete model code**: provider-bound internal route key such as `vertex/google/nano-banana-2`

Each concrete model driver should expose both identities in code:

- `model()` or equivalent concrete code: globally unique across providers
- new `canonicalModel()` method: non-unique across providers by design

This lets the registry keep boot-time uniqueness for concrete route keys while allowing many providers to advertise the same canonical model alias.

### Registry and router split

The current `ProviderRegistry` is a flat `model code -> provider + model driver` lookup. The new design should split responsibilities:

- `ProviderRegistry`
  - owns `concrete model code -> resolved driver pair`
  - still fails boot if two providers register the same concrete code
  - still remains fully class-backed
- `ImageRouter`
  - owns `canonical model code -> candidate concrete models`
  - filters by optional `providers`
  - filters by request compatibility after model resolution
  - scores eligible candidates
  - returns a routing decision and ordered fallback chain

`ProviderDispatcher` should stop acting as the first place where routing happens. It should instead execute a concrete routing decision that was already made.

### Persistence model

The current lifecycle stores a single provider selection directly on `image_generation_requests`. That is not sufficient for fallback, superseded webhooks, or metrics by attempt. The plan requires:

- keeping `image_generation_requests` as the canonical client-facing request row
- adding a dedicated `image_generation_attempts` table for every upstream submission attempt

Recommended request-row additions:

- `model` remains the canonical public model code
- `allowed_providers` JSON array
- `routing_strategy`
- `routing_score` numeric
- `routing_snapshot` JSON payload
- `current_attempt_id` nullable reference

Recommended attempt-row fields:

- `id`
- `request_id`
- `attempt_number`
- `provider`
- `model`
- `provider_driver`
- `model_driver`
- `callback_token`
- `provider_request_id`
- `provider_job_id`
- `status`
- `request_payload`
- `effective_payload`
- `result_payload`
- `result_files`
- `error_payload`
- `submitted_at`
- `completed_at`
- `last_webhook_at`
- `last_polled_at`
- `next_poll_at`
- `latency_ms`
- `routing_score`
- `routing_snapshot`
- `superseded_at`

`image_generation_provider_events` should also gain `attempt_id` so provider webhooks can be matched and audited at the attempt level.

### Webhook and polling resolution

Current webhook and polling code re-resolve the model driver from the request row model. That assumption becomes invalid once `model` is canonical. The implementation should therefore:

- resolve the active or matched attempt first
- instantiate the concrete model driver from the attempt row
- finalize the attempt
- project the latest canonical request state back onto the parent request row for the client-facing status endpoint

This avoids parsing a delayed Replicate or Fal webhook with a different driver after the router has already moved on to another provider.

## Routing algorithm

### Candidate generation

For one request, the router must perform these gates in order:

1. fetch all concrete candidates registered for the canonical model
2. restrict to `providers` if present
3. resolve each candidate's model driver
4. drop candidates that cannot support the actual request shape
5. drop candidates whose breaker is open unless they are the only remaining candidate
6. score the remaining candidates and choose the highest score

Capability gating happens before scoring. A provider must never win just because it is fast if it cannot faithfully execute the request.

### Metrics inputs

The first scoring pass should use these inputs per `(canonical_model, provider)` pair:

- `sample_count_1h`: attempts completed in the last hour
- `success_count_1h`
- `failure_count_1h`
- `recent_success_rate`
- `recent_latency_ms`: weighted end-to-end latency using `submitted_at -> completed_at` for successful terminal attempts in the last hour
- `historical_success_rate`: Bayesian-smoothed long-term reliability from persisted attempt history
- `consecutive_transient_failures`
- `breaker_state`
- `last_success_at`
- `last_failure_at`

### Initial formula

The first implementation should keep the score understandable and testable:

1. compute a Bayesian long-term reliability prior

   ```text
   historical_success_rate = (successes + 19) / (attempts + 20)
   ```

   This produces a prior mean of `0.95` when a provider has no history.

2. compute recent reliability using the one-hour window only when the sample size is meaningful

   ```text
   recent_success_rate =
     if sample_count_1h >= 10
     then success_count_1h / sample_count_1h
     else historical_success_rate
   ```

3. blend short-term and long-term reliability

   ```text
   reliability = 0.65 * recent_success_rate + 0.35 * historical_success_rate
   ```

4. compute latency with a failure penalty

   ```text
   effective_latency_ms =
     recent_latency_ms + 3000 * (1 / reliability - 1)
   ```

5. compute a normalized score

   ```text
   score = reliability / (1 + effective_latency_ms / 10000)
   ```

6. add a small exploration bonus for cold providers

   ```text
   exploration_bonus = 0.05 / (1 + sample_count_1h)
   final_score = score + exploration_bonus
   ```

The minute-level snapshot cache naturally dampens routing flapping because the leader is recalculated on a fixed cadence rather than on every individual request.

### Cold start policy

The repository currently has no request history in `image_generation_requests`, so cold start must be deliberate:

- use the Bayesian prior above for reliability
- use a neutral default latency budget when no successful attempts exist yet
- when many candidates remain effectively tied, prefer the one with fewer recent attempts so the system gathers comparative data instead of sticking to one provider forever
- if all candidates are equally cold and equally compatible, fall back to deterministic provider-key ordering for reproducibility in tests

This keeps the first release simple while still collecting data for the router to improve quickly.

### Circuit breaker policy

The first breaker policy should be intentionally conservative:

- open the breaker when either:
  - `5` consecutive transient failures occur for the `(canonical_model, provider)` pair, or
  - `recent_success_rate < 0.80` with at least `10` attempts in the last hour
- close the breaker only after the cooldown expires and one probe attempt succeeds
- keep the cooldown in the cached snapshot and derive it from the last failure timestamps
- never allow breaker state to push the router outside the client-provided `providers` subset

The design follows the operational guidance in Envoy's outlier-detection and circuit-breaking docs while staying small enough for the current project stage.

## Step-by-step procedure

### 1. Update the directives before code changes

Update the affected directives so implementation and repository rules stop contradicting each other:

- `substrate/directives/images/DRC-canonical-image-generation-contract.md`
  - add `providers`
  - clarify that public `model` is canonical, not concrete
  - define validation semantics for provider subsets
- `substrate/directives/providers/DRC-ai-provider-driver-architecture.md`
  - introduce canonical alias routing on top of concrete model resolution
  - move global uniqueness from public canonical model codes to concrete route keys
- `substrate/directives/images/DRC-async-image-generation-lifecycle.md`
  - describe attempt-level persistence and webhook correlation

This step is mandatory because the current directives explicitly assume ten top-level fields and one public model code resolving directly to one provider pair.

### 2. Introduce canonical and concrete model identity support

Change the model-driver contracts and registry shape:

- add `canonicalModel()` to `AbstractModelDriver` or a capability-specific abstraction
- rename existing concrete image model codes to `<provider>/<vendor>/<model>`
- update provider-driver `models()` mappings to concrete codes only
- extend `ProviderRegistry` to build:
  - one concrete lookup map
  - one canonical candidate index

Likely files:

- `app/Services/AI/Base/AbstractModelDriver.php`
- provider-specific model drivers under `app/Services/AI/Replicate/Images/`, `.../Vertex/Images/`, `.../Fal/Images/`
- `app/Services/AI/ProviderRegistry.php`
- `tests/Unit/Services/AI/*ModelRegistrationTest.php`

### 3. Extend the public request DTO and validation layer

Update the real image request pipeline to accept the new field and preserve the canonical meaning:

- add `providers` to `GenerateRequest`
- add validation for distinct provider keys
- reject unsupported provider names early
- extend `ImageGenerationRequestData` with `providers`
- update unknown-key rejection to allow the new field

Likely files:

- `app/Http/Requests/v1/Image/GenerateRequest.php`
- `app/Services/AI/Data/Requests/ImageGenerationRequestData.php`
- `tests/Feature/Http/Actions/v1/Image/*GenerateActionTest.php`

### 4. Add the router service layer

Create an explicit routing subtree under `app/Services/AI/Routing/`:

- `ImageRouter.php`
- `RoutingDecisionData.php`
- `RoutingCandidateData.php`
- `ProviderScoreData.php`
- `RoutingSnapshotService.php`
- `ProviderScorer.php`
- `CircuitBreakerState.php`

Responsibilities:

- enumerate candidates for one canonical model
- apply `providers` subset filtering
- validate request compatibility per candidate
- load the latest snapshot from cache or recompute it
- pick the concrete provider and ordered fallback chain

`Generate` should call the router before submission. `ProviderDispatcher` should execute the concrete routing decision rather than resolving the public model on its own.

### 5. Add attempt-level persistence and migrate the lifecycle

Introduce `image_generation_attempts` and refactor the lifecycle to use it:

- create the parent request row first, still following the persistence-first rule
- create an initial attempt row for the chosen provider
- write provider identifiers and callback token onto the attempt row
- treat retries and fallback submissions as new attempt rows under the same request
- keep the parent request row as the client-facing aggregate state

Likely files:

- new migration for `image_generation_attempts`
- migration altering `image_generation_requests`
- migration altering `image_generation_provider_events`
- `app/Models/ImageGenerationRequestRecord.php`
- new `app/Models/ImageGenerationAttemptRecord.php`
- `app/Actions/v1/Image/Generate.php`
- `app/Services/AI/Lifecycle/StateTransitionService.php`
- `app/Services/AI/Lifecycle/ResultFinalizer.php`

### 6. Rework webhook and polling correlation around attempts

Refactor correlation and finalization:

- webhook lookup order should target the attempt row by callback token, then provider job ID, then provider request ID
- polling should operate on attempt rows instead of assuming one provider per request
- delayed or superseded attempt callbacks must be stored but not allowed to overwrite the finalized winner incorrectly

Likely files:

- `app/Actions/v1/ProviderWebhook/Handle.php`
- `app/Jobs/AI/PollImageGenerationRequest.php`
- `app/Services/AI/ProviderDispatcher.php`

### 7. Build the routing snapshot pipeline

Add a scheduled refresh path that recomputes provider metrics every minute:

- create a command such as `envai:refresh-image-routing-snapshots`
- aggregate attempt history by `(canonical_model, provider)`
- cache the resulting snapshot with a short TTL
- guard refresh execution with scheduler overlap protection

Implementation notes:

- the repository already defaults to the database cache driver in `config/cache.php`
- Laravel supports atomic locks with the current cache driver
- Laravel's scheduler supports `everyMinute()` and `withoutOverlapping()`

Likely files:

- `app/Console/Commands/RefreshImageRoutingSnapshots.php`
- `routes/console.php`
- `app/Services/AI/Routing/RoutingSnapshotService.php`

### 8. Add fallback orchestration limits

Keep the first fallback implementation deliberately bounded:

- retries happen only for transient transport or provider-execution failures
- hard validation or unsupported-capability failures must not cascade to another provider after the request has already been accepted as that concrete attempt
- ambiguous timeouts must not trigger unlimited paid retries
- enforce a small maximum attempt count per request
- keep all fallback attempts inside the client-provided provider subset

The exact retry taxonomy should be implemented centrally so providers do not each invent their own semantics.

### 9. Update resources and status projection

Keep client-facing output canonical while still exposing the chosen provider:

- `model` remains canonical in accepted and status resources
- `provider` reports the chosen provider for the active or winning attempt
- request status should reflect the latest non-superseded attempt state
- internal concrete model codes stay out of public responses unless deliberately exposed in debug-only metadata later

Likely files:

- `app/Http/Resources/v1/Image/ImageGenerationAcceptedResource.php`
- `app/Http/Resources/v1/Image/ImageGenerationStatusResource.php`

### 10. Expand test coverage before any implementation is considered done

Required coverage additions:

- registry tests for canonical candidate enumeration and concrete uniqueness
- router tests for subset filtering, cold start, score ordering, and breaker behavior
- feature tests for `providers` validation
- lifecycle tests for attempt-based webhook and polling correlation
- fallback tests proving the router never leaves the requested provider subset
- idempotency and duplicate-webhook tests for superseded attempts

The repo already uses Pest, so all new coverage should follow existing Pest patterns.

## Risks and mitigations

| Risk | Impact | Mitigation |
| --- | --- | --- |
| Cost amplification from retries or hedging | Multiple paid provider jobs for one request | Add attempt caps, explicit retry taxonomy, and no automatic hedging in the first release |
| Webhook correlation drift after fallback | Wrong provider payload interpreted by the wrong model driver | Move callback tokens and provider IDs to attempts, not only the request row |
| Provider capability mismatch | Fast but incompatible provider wins | Always filter by actual request support before scoring |
| Stale routing snapshot | Router picks a degraded provider based on old data | Recompute every minute, keep short cache TTL, and fall back safely when snapshot is missing |
| Directive drift during refactor | Code and repository rules contradict each other | Update directives first and cite the new router behavior in them |
| Breaker flapping | Provider selection oscillates too often | Use minute-level snapshots and conservative breaker thresholds |
| No request history at rollout | Router has no basis for comparison | Use Bayesian prior, exploration bonus, and deterministic cold-start tie breaks |
| Single-row lifecycle assumptions leaking into new code | Old code finalizes the request directly and skips attempts | Refactor webhook, polling, and finalization paths around attempts before enabling fallback |

## Success criteria

- the real image-generation endpoint accepts canonical model codes such as `google/nano-banana-2`
- the request contract accepts optional `providers` and restricts routing to that subset only
- concrete provider model codes use the `<provider>/<vendor>/<model>` format
- routing decisions are made by a dedicated router layer, not by a direct one-step registry lookup from the public model string
- the lifecycle persists attempt-level provider identifiers and callback tokens
- webhook and polling code resolve concrete attempts correctly after fallback or retries
- routing metrics are refreshed at least every minute and cached safely
- cold start behavior is deterministic, bounded, and covered by tests
- the implementation includes Pest coverage for routing, validation, attempt correlation, and fallback boundaries
- all markdown, Pint, and Pest verification required by repository rules pass before implementation is considered complete

## Research references

### Repository and directive references

- `AGENTS.md`
- `.github/CONTRIBUTING.md`
- `config/cache.php`
- `routes/console.php`
- `routes/api.php`
- `app/Actions/v1/Image/Generate.php`
- `app/Actions/v1/ProviderWebhook/Handle.php`
- `app/Http/Requests/v1/Image/GenerateRequest.php`
- `app/Jobs/AI/PollImageGenerationRequest.php`
- `app/Services/AI/ProviderRegistry.php`
- `app/Services/AI/ProviderDispatcher.php`
- `app/Services/AI/Lifecycle/StateTransitionService.php`
- `app/Services/AI/Lifecycle/ResultFinalizer.php`
- `database/migrations/2026_05_30_143017_create_image_generation_requests_table.php`
- `substrate/directives/providers/DRC-ai-provider-driver-architecture.md`
- `substrate/directives/images/DRC-canonical-image-generation-contract.md`
- `substrate/directives/images/DRC-async-image-generation-lifecycle.md`
- `substrate/traces/operations/2026-05-30-image-generation-foundation-and-replicate.md`
- `substrate/traces/operations/2026-05-31-vertex-provider-for-nano-banana.md`
- `substrate/traces/reviews/2026-05-30-image-generation-foundation-security.md`
- `substrate/traces/reviews/2026-05-31-google-vertex-provider-security.md`

### External references verified during planning

- Envoy outlier detection: <https://www.envoyproxy.io/docs/envoy/latest/intro/arch_overview/upstream/outlier>
- Envoy circuit breaking: <https://www.envoyproxy.io/docs/envoy/latest/intro/arch_overview/upstream/circuit_breaking>
- Laravel cache atomic locks: <https://laravel.com/docs/12.x/cache#atomic-locks>
- Laravel scheduler overlap protection: <https://laravel.com/docs/12.x/scheduling#preventing-task-overlaps>

## Why this sequence is the right approach

The sequence deliberately starts by updating directives because the current written rules still describe a single-step public-model-to-provider resolution model and a ten-field request contract. Changing code first would leave the repository in a contradictory state.

The next priority is identity and persistence, not scoring. Without canonical versus concrete model separation and attempt-level correlation, the router would make choices that the lifecycle cannot safely persist or reconcile. Once canonical routing and attempts exist, the scoring layer becomes a bounded application service instead of a source of lifecycle ambiguity. Snapshot refresh and breaker logic come after that because they depend on attempt history. Public-resource and fallback polish come last because they are projections of the new routing model, not its foundation.

This order minimizes the chance of shipping an apparently smart router on top of unsafe webhook and polling assumptions.
