---
type: integration
priority: high
area: providers
---

# Driver-based provider architecture for normalized AI proxy endpoints

## Purpose & Context

Envai is a multi-provider AI proxy and must keep a stable public API even when upstream providers expose different field names, parameter semantics, supported features, and response shapes. The current codebase already has the action-first HTTP pattern and a dry-run image endpoint in `routes/api.php`, `app/Actions/v1/Tests/Images/GenerateImageAction.php`, `app/Http/Requests/v1/Tests/Images/GenerateImageRequest.php`, and `app/Http/Resources/v1/Tests/Images/GenerateImageResource.php`, but it has no provider abstraction layer yet.

This directive defines the mandatory base architecture for provider integrations. Every public endpoint must accept a canonical Envai request contract independent from the selected upstream provider. Every provider integration must normalize both directions: canonical input to provider payload, then provider response to canonical output. The architecture must support many providers, capability-first routing by `model`, and the mapping cases already expected by the project: pass-through, field rename, value conversion, derived defaults, and field omission. When a capability needs model-specific request options that are not shared as top-level canonical fields, it must use one explicit canonical container such as `model_settings`, never ad hoc provider-specific top-level keys.

For image capabilities, a product-supported format mismatch is a normalization problem, not a validation shortcut. If a client supplies or requests a product-supported format that the resolved model does not handle natively, the model driver must convert it through shared helpers before transport or before response finalization instead of rejecting it merely because the provider prefers another format.

The internal implementation must be class-based, not config-profile-based. Every provider has one provider driver class. Every routable model of every provider has its own model driver class extending a shared abstract base model-driver class. A registry service maps provider keys to provider driver classes, and each provider driver maps concrete model codes to model-driver classes. The public API accepts canonical model aliases such as `google/nano-banana-2` for client-facing routing. The image router resolves canonical aliases to candidate concrete codes such as `vertex/google/nano-banana-2`. Canonical aliases may be shared across providers, but concrete model codes must be globally unique across all provider drivers, and duplicate concrete registration must fail during boot.

## Actors and Roles

- **API client**: sends only canonical Envai fields such as `model`, `webhook_url`, `input_images`, `resolution`, `aspect_ratio`, `model_settings`, and other endpoint-defined keys. The client never sends provider-specific parameter names.
- **Form Request and Action layer**: validates the HTTP shape, authorization, and canonical field syntax. This layer must not branch on provider names or build provider payloads.
- **Provider registry service**: owns the mapping `provider key -> provider driver class`, builds the flattened `concrete model code -> provider driver class + model driver class` lookup, and rejects duplicate concrete model-code registration during boot.
- **Image router service**: owns the mapping `canonical model code -> candidate concrete models`, filters by optional `providers` subset and request capability compatibility, scores candidates, and returns a routing decision with an ordered fallback chain.
- **Provider driver**: one class per upstream provider. It owns provider-level transport, authentication, base URL, shared headers, shared error translation, and the in-code mapping `model code -> model driver class` for its models.
- **Model driver**: one class per routable provider model. It extends the shared abstract base class and owns capability metadata, defaults, supported fields, `model_settings` schema, request mapping, and response normalization for that model.
- **Result finalizer**: application-layer Action or dedicated service that receives a normalized canonical response, persists final result data and generated files, and dispatches internal domain events.
- **Outbound webhook dispatcher**: listener or job pipeline that reacts to internal finalization events and sends Envai-owned webhooks to client systems.
- **API resource layer**: serializes canonical response DTOs only. Resources must not inspect provider-specific payloads.
- **Operations and maintainers**: register provider-driver classes and model-driver classes in code and service-container bindings without changing route signatures.

## Implementation Requirements

### Base structure

Implementation must introduce one dedicated application subtree for AI integration concerns under `app/Services/AI/` and keep provider logic out of Actions, Requests, and Resources. Do not create a generic `app/AI/` subtree or `App\AI` namespace.

- `app/Services/AI/Contracts/`
  - capability-specific contracts such as `GeneratesImages`, `CreatesResponses`, `CreatesEmbeddings`, `TranscribesAudio`
- `app/Services/AI/Base/`
  - shared abstract bases such as `AbstractProviderDriver.php`, `AbstractModelDriver.php`, and `AbstractImageModelDriver.php`
- `app/Services/AI/ProviderRegistry.php`
- `app/Services/AI/ProviderDispatcher.php`
- `app/Services/AI/Data/Requests/`
  - canonical request DTOs per capability, for example `ImageGenerationRequestData`
- `app/Services/AI/Data/Responses/`
  - canonical response DTOs per capability, for example `ImageGenerationResponseData`
- `app/Services/AI/Exceptions/`
  - `UnknownModelException`
  - `DuplicateModelCodeException`
  - `CapabilityMismatchException`
  - `UnsupportedParameterException`
  - `ProviderTransportException`
  - `ProviderResponseException`
- `app/Services/AI/Helpers/`
  - reusable value transformers such as resolution-tier lookup, dimension normalization, enum translation, media normalization, model-settings validation, and output metadata helpers
  - `ResolutionNormalizer.php` for canonical `resolution` and `dimensions` normalization
  - `AspectRatioNormalizer.php` for canonical `aspect_ratio` fallback and provider-preset resolution
  - `ResolutionTierResolver.php` for symbolic tier lookup such as `1k`, `2k`, and `4k`
  - `ImageInputNormalizer.php` for canonical input-image normalization across public-url and base64 sources, including provider-ready conversion when URI-only payloads are required
  - `ImageFormatConverter.php` for binary image transcoding such as jpeg to webp or png to webp
  - `BinaryImageConverter.php` or equivalent provider-agnostic media helper for mime-aware re-encoding and payload conversion
- `app/Services/AI/Lifecycle/`
  - `StateTransitionService.php` for idempotent lifecycle updates shared by webhook and polling flows
  - `ResultFinalizer.php` for persisting normalized result payloads and generated file artifacts
  - `ArtifactStorageService.php` for writing generated files to the chosen storage backend and returning file references scoped to the active generation window
- `app/Services/AI/Routing/`
  - `ImageRouter.php` for canonical-to-concrete resolution, provider filtering, scoring, and fallback chain generation
  - `RoutingDecisionData.php` for the chosen concrete model and ordered fallback list
  - `ProviderScorer.php` for computing provider scores from recent and historical attempt metrics
  - `CircuitBreakerState.php` for per-`(canonical_model, provider)` circuit breaker tracking
  - `RoutingSnapshotService.php` for caching and refreshing minute-level routing snapshots from attempt history
- `app/Services/AI/Providers/<Provider>/`
  - one provider subtree per upstream provider such as `OpenAI/`, `Fal/`, or `Replicate/`
  - provider-driver classes must live inside the provider subtree, not in a global drivers folder
  - concrete model-driver classes must live inside `app/Services/AI/Providers/<Provider>/<Capability>/<Model>.php`, for example `app/Services/AI/Providers/OpenAI/Images/GptImage1.php` or `app/Services/AI/Providers/Fal/Images/FluxPro.php`
  - optional provider-specific abstract bases may live inside the same provider subtree when shared behavior exists
- `app/Events/AI/`
  - domain events such as `ImageGenerationFinalized.php`, `ImageGenerationSucceeded.php`, and `ImageGenerationFailed.php`
- `app/Listeners/AI/` or `app/Jobs/AI/`
  - outbound client webhook delivery listeners or queued jobs reacting to finalization events

Laravel container registration must be handled by a dedicated `app/Providers/AiServiceProvider.php` registered in `bootstrap/providers.php`. `AiServiceProvider` must register provider keys to provider-driver classes inside `ProviderRegistry`. It must not register a config-array model catalog. `app/Models/` remains reserved for actual Laravel Eloquent models only.

### Configuration boundaries

- Provider secrets must stay in `config/services.php` and be sourced from environment variables.
- Non-secret routing metadata for models must live in PHP classes, not in `config/envai.php` arrays, database tables, caches, or remote registries.
- `config/services.php` may hold provider connection data such as credentials or provider-specific endpoints, but it must not be the source of truth for model definitions.
- The single source of truth for routable models is the set of registered provider-driver classes plus their in-code model-driver mappings.
- Model definitions must never be stored in or resolved from a database table.
- Public canonical `model` values such as `google/nano-banana-2` must never be free-form once real providers are enabled.
- Public canonical `model` values may be shared across multiple providers by design. Concrete provider-bound model codes in the form `<provider>/<vendor>/<model>` must be globally unique across all registered provider drivers. Boot must fail when two providers register the same concrete model code.

### Provider driver rules

- A **provider driver** represents one upstream provider, not one capability and not one model.
- Each provider driver must expose a stable provider key.
- Each provider driver class must live inside its provider subtree under `app/Services/AI/Providers/<Provider>/`.
- Each provider driver must own the mapping `concrete model code -> model-driver class` for all models it serves.
- The concrete model code is the globally unique route key in the form `<provider>/<vendor>/<model>`. It is not the canonical alias exposed to clients.
- Each provider driver must own provider-level HTTP transport concerns, including credentials, base URL, common headers, retry policy if approved later, and provider-wide error translation.
- A provider driver may support many capabilities through different model-driver subclasses.
- A provider driver may instantiate model-driver classes through the container or class strings, but the mapping itself must be declared in code inside the provider driver class.
- A provider driver must not read model mappings from config arrays, database records, cache entries, or remote discovery APIs.

### Model driver rules

- A **model driver** represents one routable Envai model offering.
- Every routable model of every provider must have its own dedicated model-driver class.
- Every concrete model-driver class must extend `AbstractModelDriver` directly or indirectly.
- Capability-specific abstract subclasses may sit between `AbstractModelDriver` and concrete model drivers when stronger typed helpers are needed.
- Every concrete model-driver class must live inside `app/Services/AI/Providers/<Provider>/<Capability>/`.
- Each concrete model-driver class corresponds to exactly one concrete model code, which is the globally unique route key.
- Each concrete model driver must also declare its canonical model alias through a `canonicalModel()` method. The canonical alias is not unique by design; many providers may advertise the same canonical model.
- If the same upstream model must be exposed with different defaults, policies, or field behavior, create separate concrete model-driver classes with distinct concrete model codes.
- Model drivers must declare in code at least:
  - `model` (concrete globally unique route key)
  - `canonicalModel()` (client-facing alias, non-unique across providers)
  - `provider`
  - `capability`
  - `upstream_model`
  - `supported_fields`
  - `required_fields`
  - `default_values`
  - `model_settings_schema`
- Model drivers own model-specific validation, default resolution, request mapping, `model_settings` validation, and response normalization.
- Provider drivers own transport. Model drivers own payload and response semantics.
- Shared helper classes in `app/Services/AI/Helpers/` must be used for reusable conversion logic. Model drivers must not duplicate the same resolution-normalization or file-format conversion logic across classes.
- Provider drivers and model drivers must stop at normalized canonical response data. Persistence of final results, storage of generated files, and emission of internal Envai events belong to the application-layer finalization step, not to driver classes.

### Canonical request contract

Each public capability endpoint must expose one canonical request contract shared by all providers supporting that capability. For image endpoints, fields such as `model`, `webhook_url`, `input_images`, `resolution`, `aspect_ratio`, and `model_settings` are canonical Envai names and must remain stable regardless of provider.

For the concrete day-one image-generation request fields, required flags, and validation semantics, follow `substrate/directives/images/DRC-canonical-image-generation-contract.md`.

- Canonical HTTP fields must use `snake_case`.
- Form Requests validate canonical syntax and general bounds only.
- Provider-specific constraints must be enforced after `model` resolution and before the external HTTP call.
- Object-typed canonical containers such as `model_settings` must be validated after `model` resolution against the resolved model-driver schema.
- Canonical request DTOs may use typed PHP properties and camelCase internally, but the route contract remains canonical and provider-agnostic.
- Drivers must never mutate the original DTO. Mapping must produce a provider payload object or array distinct from the canonical request object.
- Resolution normalization, aspect-ratio fallback, and media/file conversion must be delegated to shared support helpers whenever the logic is reusable across more than one model driver.
- Canonical `input_images` items may carry nullable `reference` metadata for Envai and client correlation. Drivers must preserve it in local processing where useful but must not assume upstream providers accept an equivalent field.
- Client-facing lifecycle fields such as `webhook_url` belong to Envai application flow and must not be forwarded to upstream AI providers unless a later directive explicitly allows a provider-specific use.

### Mapping modes

Drivers must support the following mapping modes as first-class behavior:

| Mapping mode | Required behavior | Example |
| --- | --- | --- |
| Pass-through | Keep canonical field name and value unchanged | `resolution` stays `resolution` |
| Rename | Change only the field name | `input_images` becomes `image` |
| Convert | Transform value format or type | `resolution: 2k` becomes provider-native size data based on the resolved model driver |
| Derive default | Inject provider-required value from the resolved model driver | default `quality` for one concrete model driver |
| Omit optional | Drop unsupported optional field before transport | provider model does not support `background` |
| Reject unsupported | Fail before transport when a required canonical field cannot be represented even after approved normalization or conversion | provider model cannot accept mandatory `input_images` |
| Split or combine | Expand one canonical field into multiple provider fields or compress multiple fields into one | aspect ratio to width and height, or file array to multipart parts |

These mapping rules must be implemented in model-driver code. They must not be hard-coded inside route actions.

Mapping rules may target nested paths inside canonical object fields. For example, `model_settings.seed` may map to a provider-native `seed` field only for the model drivers that declare it.

Mapping rules may also rely on shared helper classes for binary and media conversion. For example, a model driver may request `ImageFormatConverter` to transcode a jpeg payload into webp before sending it to the upstream provider or before building the canonical response DTO.

### Driver contract

- All concrete model drivers must extend `AbstractModelDriver`.
- Concrete model drivers should also implement the capability-specific contract they serve, directly or through a capability-specific abstract subclass.
- All provider drivers must extend `AbstractProviderDriver`.

Every concrete model-driver implementation must:

1. Validate that its capability matches the endpoint capability requested.
2. Validate supported fields and `model_settings` for the resolved model.
3. Normalize resolution, dimensions, aspect ratio, and input-image representations through shared helpers when needed.
4. Build the provider payload from the canonical DTO.
5. Use shared image-format conversion helpers when provider input or output formats differ from canonical client intent. Product-supported format mismatches must be converted, not rejected, unless conversion itself fails for technical reasons.
6. Hand the payload to the resolved provider driver for transport execution.
7. Normalize the upstream response into a canonical response DTO.
8. Translate model-specific response mismatches into stable Envai exceptions.

Every provider-driver implementation must:

1. Expose its provider key.
2. Expose its model-code to model-driver mapping.
3. Build or configure the authenticated HTTP client.
4. Execute upstream transport.
5. Translate provider-wide transport and error-envelope failures into stable Envai exceptions.

### Post-normalization finalization contract

- After a model driver produces a terminal canonical response DTO, an application-layer Action or dedicated `ResultFinalizer` service must take over.
- That finalization step must:
  1. persist normalized result data to the local execution record,
  2. persist any generated files or binary artifacts through `ArtifactStorageService`,
  3. update the stored result to reference the persisted files rather than transient in-memory blobs,
  4. read the persisted client `webhook_url` from the local execution record,
  5. dispatch an internal domain event describing the terminal state,
  6. leave outbound client webhook delivery to listeners or queued jobs reacting to that event.
- Driver classes must not write final records to storage directly and must not send client webhooks directly.
- Finalization, artifact storage, and internal event dispatch happen only while `now < expires_at`. At or after that deadline the finalizer no-ops and never recreates artifacts. The deadline, encryption envelope, and physical deletion mechanics are owned by `substrate/directives/images/DRC-generation-scoped-media-retention.md`.

### Request execution flow

The mandatory flow for every provider-backed endpoint is:

1. Route binds directly to an Action.
2. Form Request validates the canonical request shape.
3. Action builds the canonical request DTO from validated data.
4. Action passes the canonical DTO, including the canonical `model` and optional `providers`, to the image router.
5. The image router enumerates concrete candidates registered for the canonical model, narrows them to the optional `providers` subset, filters by request compatibility, scores eligible candidates, and returns a routing decision with a chosen concrete model code and ordered fallback chain.
6. `ProviderDispatcher` receives the concrete routing decision and resolves the concrete model code through `ProviderRegistry`.
7. `ProviderRegistry` returns the resolved provider-driver class and model-driver class pair for the concrete code.
8. `ProviderDispatcher` instantiates the provider driver and model driver.
9. The model driver validates capability, supported fields, defaults, and `model_settings`.
10. The model driver builds the provider payload.
11. The provider driver performs the upstream call with provider auth and transport settings.
12. The model driver normalizes the upstream result into a canonical response DTO.
13. For synchronous flows, the Action or `ResultFinalizer` persists the normalized result and any generated files, then dispatches internal domain events.
14. Action wraps the persisted or finalized canonical response DTO in the capability Resource class.

Actions must never choose provider field names, select model-driver classes manually, normalize provider payloads, or deserialize provider-specific responses.

For asynchronous lifecycle behavior, including provider-level webhook ingestion, model-level result processing, polling fallback, and post-webhook finalization, follow `substrate/directives/images/DRC-async-image-generation-lifecycle.md`.

### Canonical response contract

Every capability must own a canonical response DTO and Resource shape independent from provider response details.

- Canonical responses must include `model` and the selected provider slug.
- Output collections must use a stable Envai structure even when upstream providers return URLs, base64 payloads, nested arrays, or partial metadata.
- Provider-specific response fields may be kept in internal metadata for logging or debugging, but public Resources must expose only approved canonical fields.
- Provider response identifiers, usage counters, warnings, and timing metadata should be normalized whenever the capability supports them.
- If a provider returns more data than Envai currently exposes, the extra data must stay internal until a later directive expands the public contract.
- If the provider returns a binary image format different from the effective canonical `format`, the model driver must use shared conversion helpers to transcode the payload before the canonical response DTO is emitted.
- Before a terminal response is considered finalized, the application layer must persist any output artifacts and replace transient binary payloads with stored-file references that remain valid only inside the active generation window. `durable` never means indefinite retention.

### Error normalization

Provider errors must resolve into stable domain exceptions before they reach the API boundary.

- Unknown `model` must become a 422 validation-style failure, not a generic 500.
- Duplicate public model-code registration across provider drivers must fail during application boot, not at request time.
- Capability mismatch must fail before the HTTP call.
- Unsupported canonical parameters must fail before the HTTP call when the parameter is mandatory for the endpoint semantics.
- Unsupported nested `model_settings` keys must fail before the HTTP call.
- Resolution normalization failure must fail before the HTTP call with a stable validation-style error.
- Binary image conversion failure must fail with a stable provider-response or transformation error without exposing raw binary payloads.
- Result persistence failure must fail with a stable application error and must not silently report success to downstream lifecycle handlers.
- Generated file storage failure must fail the finalization step explicitly and must not emit a success event with missing artifacts.
- Upstream 4xx and 5xx responses must map to explicit provider exception types with safe, non-secret metadata.
- The public JSON error envelope in `bootstrap/app.php` must stay provider-agnostic.
- Raw upstream request bodies, secrets, and unfiltered stack traces must never be exposed in API responses.

### Observability and maintainability

- Log provider slug, canonical model alias, concrete model code, provider-driver class, model-driver class, upstream model, capability, latency, and outcome status for every real provider call.
- Emit enough metadata to debug mapping failures without storing secrets or raw binary uploads in logs.
- Keep shared transformations and validators small and reusable in support classes.
- Prefer explicit model-driver classes over config arrays, reflection-heavy magic, or anonymous closures for model behavior.
- If many model drivers of one provider share logic, extract common behavior into abstract provider-specific base classes or traits instead of pushing model definitions into config.
- Keep image transcoding and media conversion in dedicated helper classes rather than scattering low-level image-library calls across model drivers.
- Keep result persistence, artifact storage, and internal event emission in dedicated application-layer services rather than embedding them inside provider drivers or model drivers.

### Testing expectations

Implementation must include layered Pest coverage:

- Feature tests for the public endpoint contract and canonical error envelopes.
- Unit or feature tests for `ProviderRegistry` resolution, including duplicate model-code detection.
- Provider-driver tests for auth, transport, and provider-wide error translation.
- Unit tests for `ResolutionNormalizer`, `ResolutionTierResolver`, `ImageInputNormalizer`, and image-format conversion helpers such as jpeg to webp.
- Model-driver tests using HTTP fakes for defaults, request mapping, omission rules, `model_settings` validation, conversion rules, helper integration, and response normalization.
- Application-layer tests for `ResultFinalizer`, artifact storage integration, and internal finalization event dispatch.
- Separate tests proving that two concrete model codes targeting the same upstream model still resolve to distinct concrete model-driver classes when defaults or policies differ.

No production test may depend on live upstream network calls.

## Inputs & Outputs

### Input to the provider layer

| Input | Type | Required | Description |
| --- | --- | --- | --- |
| `capability` | enum-like value | Yes | Requested endpoint capability such as images, responses, embeddings, or audio |
| canonical `model` | string | Yes | Stable client-facing canonical alias such as `google/nano-banana-2`, resolved through the image router to a set of candidate concrete models |
| concrete model code | string | Yes | Globally unique provider-bound route key such as `vertex/google/nano-banana-2`, produced by the router and resolved through `ProviderRegistry` to the driver pair |
| canonical request DTO | typed object | Yes | Provider-agnostic request data built from validated API input |
| auth and policy context | typed object or nullable | No | Tenant, quota, or policy information when routing rules need it |

### Output from the provider layer

| Output | Type | Nullable | Description |
| --- | --- | --- | --- |
| canonical response DTO | typed object | No | Provider-agnostic result consumed by the Resource layer |
| provider execution metadata | array or typed object | Yes | Sanitized diagnostics such as provider slug, latency, upstream request ID, and resolved driver classes |
| persisted artifact references | array or typed object | Yes | Generation-scoped references to generated files stored by the application layer for the active window only |
| internal finalization event | object | Yes | Domain event emitted after terminal result persistence |
| domain exception | throwable | Yes | Stable failure object when routing, mapping, transport, or normalization fails |

### Minimum provider-driver contract

| Field or responsibility | Type | Required | Description |
| --- | --- | --- | --- |
| `provider` | string | Yes | Stable provider key |
| `models()` | method | Yes | Returns `model code -> model-driver class` mapping |
| authenticated transport builder | method | Yes | Builds provider-authenticated client or request configuration |
| transport execution | method | Yes | Executes upstream HTTP request |
| provider error translation | method | Yes | Normalizes provider-wide failures |

### Minimum model-driver contract

| Field or responsibility | Type | Required | Description |
| --- | --- | --- | --- |
| `model` | string | Yes | Concrete globally unique route key in the form `<provider>/<vendor>/<model>` |
| `canonicalModel()` | method | Yes | Returns the client-facing canonical model alias such as `google/nano-banana-2`; non-unique across providers by design |
| `provider` | string | Yes | Provider key served by this model driver |
| `capability` | string | Yes | Capability served by this model driver |
| `upstream_model` | string | Yes | Actual provider-side model identifier |
| `supported_fields` | array | Yes | Canonical fields the model driver accepts |
| `required_fields` | array | Yes | Canonical fields that must exist before dispatch |
| `default_values` | array | No | Model-level default values injected during mapping |
| `model_settings_schema` | array or value object | No | Allowed nested keys, types, and metadata for canonical `model_settings` |
| request mapping | method | Yes | Maps canonical DTO into provider payload |
| response normalization | method | Yes | Maps upstream response into canonical response DTO |
| helper integration | method or internal dependency use | Yes | Delegates reusable resolution and media/file conversion to shared support helpers |

## Edge / Failure Cases

- **Unknown canonical model**: reject with 422 before any provider-driver or model-driver execution.
- **Duplicate concrete model code**: fail during boot when two provider drivers register the same concrete model code.
- **Canonical model shared across providers**: allowed. Many providers may advertise the same canonical alias such as `google/nano-banana-2` through distinct concrete codes.
- **No eligible candidate after provider-subset and capability filtering**: reject with 422 before transport.
- **Capability mismatch**: if the resolved model driver is not compatible with the endpoint capability, fail before transport.
- **Optional field unsupported by model driver**: omit it quietly when omission does not change endpoint semantics.
- **Required field unsupported by model driver**: reject before transport with explicit validation-style details when the field cannot be represented even after approved normalization or conversion.
- **Unsupported nested model setting**: reject with 422 before transport when `model_settings` contains a key not declared by the resolved model driver.
- **Same upstream model, different Envai model codes**: allow distinct concrete model-driver classes with different defaults or policies.
- **Provider input format mismatch**: when provider requires a different input image format and the client supplied a product-supported format, the model driver must use shared conversion helpers before transport. Only a technical conversion failure may produce a stable transformation error.
- **Provider output format mismatch**: when provider output format differs from effective canonical `format`, the model driver must transcode through shared helpers before building the canonical response DTO.
- **Image conversion failure**: if jpeg to webp or similar transcoding fails, return a stable failure without leaking raw binary internals.
- **Provider returns partial data**: normalize whatever is valid, attach warning metadata internally, and fail only if the canonical response contract cannot be satisfied.
- **Provider timeout or 5xx**: throw provider exception with safe metadata and preserve the public error envelope.
- **Base64 input plus URI-only provider API**: the model driver maps the canonical payload, and shared helpers convert base64 inputs into the provider-accepted transport shape without leaking transport assumptions into Actions.
- **Finalization persistence race**: webhook and polling may both reach terminal normalization, but only one finalization path may persist the final result and emit terminal events.
- **Artifact persistence failure**: do not emit success events or outbound client webhooks until generated files are stored and referenced successfully.
- **Future provider with extra features**: do not expand the public request or response contract ad hoc. Add a new directive first if canonical fields must grow.

## Acceptance Criteria

- [ ] Public Actions, Form Requests, and Resources remain provider-agnostic and contain no provider-specific parameter names or response parsing.
- [ ] Every provider has a dedicated provider-driver class.
- [ ] Every routable public model has a dedicated concrete model-driver class extending the shared abstract base model-driver class.
- [ ] `ProviderRegistry` maps provider keys to provider-driver classes and exposes deterministic resolution from concrete model code to provider-driver class plus model-driver class.
- [ ] Concrete model codes in the form `<provider>/<vendor>/<model>` are globally unique across all registered provider drivers, and duplicate concrete registration fails during boot.
- [ ] Canonical model aliases such as `google/nano-banana-2` may be shared across multiple providers, and the image router resolves them to the concrete candidate set.
- [ ] Every concrete model driver exposes both `model` (concrete route key) and `canonicalModel()` (client-facing alias).
- [ ] Model resolution happens through the image router and provider registry before any external provider call is attempted.
- [ ] The architecture supports all mandatory mapping modes: pass-through, rename, convert, derive default, omit optional, reject unsupported, and split or combine.
- [ ] Canonical nested containers such as `model_settings` are validated against the resolved model-driver schema and mapped per nested key rather than forwarded blindly.
- [ ] Shared helper classes exist for resolution normalization and media/file conversion, including image-format transcoding such as jpeg to webp.
- [ ] Model drivers reuse shared helpers for common conversion logic instead of duplicating low-level conversion code across classes.
- [ ] When the client supplies a product-supported input image format that differs from the resolved model native input format, the model driver converts it before transport instead of rejecting it.
- [ ] When the client requests a product-supported output format that differs from the resolved model native output format, the model driver converts the returned bytes before finalization and response emission.
- [ ] Native model format limitations alone do not cause validation failures for product-supported formats.
- [ ] Terminal canonical responses are finalized by an application-layer Action or dedicated service that persists normalized result data and generated files.
- [ ] Internal domain events are emitted only after final result persistence succeeds, enabling Envai-owned outbound webhooks, and artifact storage plus event emission happen only inside the active generation window.
- [ ] No config-array or database-backed model catalog is used as the source of truth for model definitions.
- [ ] Provider transport and upstream errors are translated into stable domain exceptions and serialized through the shared API error envelope.
- [ ] Pest coverage exists for registry resolution, duplicate model-code protection, provider-driver behavior, model-driver behavior, and endpoint-level success and failure paths using faked upstream calls.

## Constraints / Non-goals

- Do not expose provider-specific field names as top-level HTTP fields. Use a canonical nested container such as `model_settings` only when the setting is intentionally model-specific and model-driver-validated.
- Do not build a config-array model catalog, database-backed model registry, admin-managed model catalog, or runtime-persisted source of truth for model definitions.
- Do not place provider routing logic, provider-driver selection, or model-driver selection inside `routes/api.php`, Actions, Form Requests, or Resources.
- Do not treat raw `model` as a direct upstream model identifier.
- Do not create one monolithic concrete driver for all models or one giant branching class that switches on `model`.
- Do not let provider drivers or model drivers send client-facing outbound webhooks directly.
- Do not treat product-supported format mismatches as unsupported-parameter errors.
- Do not add live upstream calls to tests.
- This directive does not define tenant billing, the full persistence schema, outbound client webhook payload contracts, fallback retry policy, or the final public schema for every capability. It defines the mandatory provider-driver and model-driver foundation plus the handoff to application-layer finalization that later directives must build on.

## Open Questions

- Should canonical model aliases be globally brand-neutral, provider-prefixed, or capability-prefixed as long as uniqueness is guaranteed?
- Should the first production image surface be a dedicated Envai endpoint such as `/api/v1/images/generate`, an OpenAI-compatible `/v1/images/generations` facade, or both from the start?
