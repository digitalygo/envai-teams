---
type: integration
priority: high
area: providers
---

# PHP skeleton blueprint for provider drivers and async image lifecycle

## Purpose & Context

Envai now has the architectural rules, canonical image contract, required provider list, helper requirements, and async lifecycle rules needed to define a concrete PHP skeleton. This directive translates those higher-level directives into one exact implementation blueprint for the first production code structure.

This directive depends on:

- `substrate/directives/providers/DRC-ai-provider-driver-architecture.md`
- `substrate/directives/images/DRC-canonical-image-generation-contract.md`
- `substrate/directives/images/DRC-async-image-generation-lifecycle.md`
- `substrate/directives/providers/DRC-required-image-providers.md`

This directive defines the skeleton only. It fixes file paths, class names, constructor dependencies, method signatures, DTO shapes, lifecycle service boundaries, and event wiring. It does not define concrete provider logic for any single upstream model.

## Actors and Roles

- **Action layer**: accepts HTTP input, creates local request records, calls dispatcher services, and returns Resources.
- **Provider registry and dispatcher**: resolve `model` into provider-driver and model-driver objects, then route submissions, webhooks, and polling through the correct classes.
- **Provider driver**: owns upstream transport, webhook verification, webhook envelope parsing, and polling transport.
- **Model driver**: owns request mapping, lifecycle interpretation, success normalization, and failure normalization.
- **Lifecycle services**: own idempotent state transitions, terminal result finalization, artifact persistence, and internal event emission.
- **Outbound webhook pipeline**: reacts to finalization events and posts Envai-owned client webhooks to the persisted `webhook_url`.

## Implementation Requirements

### Mandatory file tree

The first implementation pass must create exactly this base tree before provider-specific concrete models are expanded further.

```text
app/
├── Actions/
│   └── v1/
│       ├── Image/
│       │   ├── Generate.php
│       │   └── Get.php
│       └── ProviderWebhook/
│           └── Handle.php
├── Http/
│   ├── Requests/
│   │   └── v1/
│   │       ├── Image/
│   │       │   └── GenerateRequest.php
│   │       └── ProviderWebhook/
│   │           └── HandleRequest.php
│   └── Resources/
│       └── v1/
│           └── Image/
│               ├── ImageGenerationAcceptedResource.php
│               └── ImageGenerationStatusResource.php
├── Models/
│   ├── ImageGenerationDeliveryEvent.php
│   ├── ImageGenerationProviderEvent.php
│   └── ImageGenerationRequestRecord.php
├── Services/
│   └── AI/
│       ├── Base/
│       │   ├── AbstractImageModelDriver.php
│       │   ├── AbstractModelDriver.php
│       │   └── AbstractProviderDriver.php
│       ├── Contracts/
│       │   └── GeneratesImages.php
│       ├── Data/
│       │   ├── Internal/
│       │   │   ├── LifecycleUpdateData.php
│       │   │   ├── ProviderSubmissionResultData.php
│       │   │   ├── ProviderWebhookEnvelopeData.php
│       │   │   └── ResolvedDriverPairData.php
│       │   ├── Requests/
│       │   │   ├── ImageDimensionsData.php
│       │   │   ├── ImageGenerationRequestData.php
│       │   │   └── InputImageData.php
│       │   └── Responses/
│       │       ├── GeneratedImageData.php
│       │       ├── ImageGenerationResponseData.php
│       │       ├── NormalizedFailureData.php
│       │       └── StoredArtifactData.php
│       ├── Enums/
│       │   ├── ClientWebhookDeliveryStatus.php
│       │   ├── GenerationStatus.php
│       │   ├── InputImageType.php
│       │   └── ProviderEventStatus.php
│       ├── Exceptions/
│       │   ├── DuplicateModelCodeException.php
│       │   ├── ProviderResponseException.php
│       │   ├── ProviderTransportException.php
│       │   └── UnknownModelException.php
│       ├── Helpers/
│       │   ├── AspectRatioNormalizer.php
│       │   ├── BinaryImageConverter.php
│       │   ├── ImageFormatConverter.php
│       │   ├── ImageInputNormalizer.php
│       │   ├── ResolutionNormalizer.php
│       │   └── ResolutionTierResolver.php
│       ├── Lifecycle/
│       │   ├── ArtifactStorageService.php
│       │   ├── OutboundWebhookPayloadFactory.php
│       │   ├── ResultFinalizer.php
│       │   └── StateTransitionService.php
│       ├── Providers/
│       │   ├── OpenAI/
│       │   │   ├── OpenAIProviderDriver.php
│       │   │   └── Images/
│       │   │       ├── AbstractOpenAIImageModelDriver.php
│       │   │       └── GptImage1.php
│       │   ├── Fal/
│       │   │   ├── FalProviderDriver.php
│       │   │   └── Images/
│       │   │       ├── AbstractFalImageModelDriver.php
│       │   │       └── FluxPro.php
│       │   └── Replicate/
│       │       ├── ReplicateProviderDriver.php
│       │       └── Images/
│       │           ├── AbstractReplicateImageModelDriver.php
│       │           └── FluxSchnell.php
│       ├── ProviderDispatcher.php
│       └── ProviderRegistry.php
├── Events/
│   └── AI/
│       ├── ImageGenerationFailed.php
│       ├── ImageGenerationFinalized.php
│       └── ImageGenerationSucceeded.php
├── Jobs/
│   └── AI/
│       ├── DeliverImageGenerationWebhook.php
│       └── PollImageGenerationRequest.php
├── Console/
│   └── Commands/
│       └── DispatchImageGenerationPolling.php
└── Providers/
    └── AiServiceProvider.php
```

- All non-Eloquent AI classes must live under the `App\Services\AI` namespace.
- `app/Models/` remains reserved for actual Laravel Eloquent models only.
- Concrete model-driver classes must live under `app/Services/AI/Providers/<Provider>/<Capability>/<Model>.php`.
- Shared helpers must live under `app/Services/AI/Helpers/`.

### Action and request classes

Real image generation must use the following Action and HTTP layer signatures.

```php
final class Generate
{
    public function __construct(
        public ProviderDispatcher $providerDispatcher,
        public StateTransitionService $stateTransitionService,
    ) {
    }

    public function handle(ImageGenerationRequestData $data): ImageGenerationRequestRecord
    {
    }

    public function asController(GenerateRequest $request): ImageGenerationAcceptedResource
    {
    }
}

final class Get
{
    public function handle(ImageGenerationRequestRecord $record): ImageGenerationRequestRecord
    {
    }

    public function asController(ImageGenerationRequestRecord $record): ImageGenerationStatusResource
    {
    }
}

final class Handle
{
    public function __construct(
        public ProviderDispatcher $providerDispatcher,
        public StateTransitionService $stateTransitionService,
        public ResultFinalizer $resultFinalizer,
    ) {
    }

    public function handle(string $provider, HandleRequest $request): void
    {
    }

    public function asController(string $provider, HandleRequest $request): \Illuminate\Http\JsonResponse
    {
    }
}
```

```php
final class GenerateRequest extends \Illuminate\Foundation\Http\FormRequest
{
    public function authorize(): bool
    {
    }

    public function rules(): array
    {
    }
}

final class HandleRequest extends \Illuminate\Foundation\Http\FormRequest
{
    public function authorize(): bool
    {
    }

    public function rules(): array
    {
    }
}
```

Rules:

- `GenerateRequest` must require `model`, `prompt`, and `webhook_url` as strings.
- `GenerateRequest` must accept optional canonical `aspect_ratio` with `WIDTH:HEIGHT` or `as_input_image` validation.
- `GenerateRequest` must keep `webhook_url` validation minimal for the test phase. Do not add signature or ownership rules here.
- `HandleRequest` must not attempt provider signature validation itself. That remains in the provider driver.

### Resource classes

```php
final class ImageGenerationAcceptedResource extends \Illuminate\Http\Resources\Json\JsonResource
{
    public function toArray(\Illuminate\Http\Request $request): array
    {
    }
}

final class ImageGenerationStatusResource extends \Illuminate\Http\Resources\Json\JsonResource
{
    public function toArray(\Illuminate\Http\Request $request): array
    {
    }
}
```

- `ImageGenerationAcceptedResource` must expose the async submission shape from `DRC-async-image-generation-lifecycle.md`.
- `ImageGenerationStatusResource` must expose non-terminal state, terminal success payload, or terminal failure payload from the persisted record.

### Eloquent models and casts

```php
final class ImageGenerationRequestRecord extends \Illuminate\Database\Eloquent\Model
{
    protected $table = 'image_generation_requests';

    protected function casts(): array
    {
    }
}

final class ImageGenerationProviderEvent extends \Illuminate\Database\Eloquent\Model
{
    protected $table = 'image_generation_provider_events';

    protected function casts(): array
    {
    }
}

final class ImageGenerationDeliveryEvent extends \Illuminate\Database\Eloquent\Model
{
    protected $table = 'image_generation_delivery_events';

    protected function casts(): array
    {
    }
}
```

- `ImageGenerationRequestRecord` must cast `request_payload`, `effective_payload`, `result_payload`, `result_files`, and `error_payload` to arrays.
- `ImageGenerationRequestRecord` must cast `status` to `GenerationStatus`.
- `ImageGenerationDeliveryEvent` must cast `status` to `ClientWebhookDeliveryStatus`.

### DTO skeletons

The first pass must use constructor-promoted immutable DTOs.

```php
final class ImageDimensionsData
{
    public function __construct(
        public readonly int $width,
        public readonly int $height,
    ) {
    }
}

final class InputImageData
{
    public function __construct(
        public readonly InputImageType $type,
        public readonly string $payload,
        public readonly ?string $reference = null,
        public readonly ?string $mimeType = null,
    ) {
    }
}

final class ImageGenerationRequestData
{
    public function __construct(
        public readonly string $model,
        public readonly string $prompt,
        public readonly string $webhookUrl,
        public readonly ?array $inputImages = null,
        public readonly ?string $resolution = null,
        public readonly ?ImageDimensionsData $dimensions = null,
        public readonly ?string $aspectRatio = null,
        public readonly ?string $format = null,
        public readonly ?int $quality = null,
        public readonly ?array $modelSettings = null,
    ) {
    }
}

final class GeneratedImageData
{
    public function __construct(
        public readonly ?string $providerAssetId,
        public readonly ?string $mimeType,
        public readonly ?string $binaryPayload,
        public readonly ?string $sourceUrl,
        public readonly ImageDimensionsData $dimensions,
        public readonly string $format,
        public readonly ?int $quality = null,
    ) {
    }
}

final class StoredArtifactData
{
    public function __construct(
        public readonly string $disk,
        public readonly string $path,
        public readonly string $mimeType,
        public readonly int $size,
        public readonly ?string $publicUrl = null,
    ) {
    }
}

final class ImageGenerationResponseData
{
    public function __construct(
        public readonly string $model,
        public readonly string $provider,
        public readonly string $prompt,
        public readonly array $images,
        public readonly ?ImageDimensionsData $dimensions = null,
        public readonly ?string $aspectRatio = null,
        public readonly ?string $format = null,
        public readonly ?int $quality = null,
        public readonly array $warnings = [],
    ) {
    }
}

final class NormalizedFailureData
{
    public function __construct(
        public readonly string $code,
        public readonly string $message,
        public readonly array $meta = [],
    ) {
    }
}
```

Internal orchestration DTOs must also exist:

```php
final class ResolvedDriverPairData
{
    public function __construct(
        public readonly AbstractProviderDriver $providerDriver,
        public readonly AbstractModelDriver $modelDriver,
    ) {
    }
}

final class ProviderSubmissionResultData
{
    public function __construct(
        public readonly ?string $providerRequestId,
        public readonly ?string $providerJobId,
        public readonly GenerationStatus $status,
        public readonly array $meta = [],
    ) {
    }
}

final class ProviderWebhookEnvelopeData
{
    public function __construct(
        public readonly ?string $providerEventId,
        public readonly ?string $providerRequestId,
        public readonly ?string $providerJobId,
        public readonly ?string $callbackToken,
        public readonly array $payload,
        public readonly array $meta = [],
    ) {
    }
}

final class LifecycleUpdateData
{
    public function __construct(
        public readonly GenerationStatus $status,
        public readonly ?ImageGenerationResponseData $response = null,
        public readonly ?NormalizedFailureData $failure = null,
        public readonly array $meta = [],
    ) {
    }
}
```

### Provider and model driver contracts

```php
interface GeneratesImages
{
    public function buildProviderPayload(ImageGenerationRequestData $request): array;

    public function interpretLifecyclePayload(array $payload, ImageGenerationRequestRecord $record): LifecycleUpdateData;

    public function normalizeSuccess(array $payload, ImageGenerationRequestRecord $record): ImageGenerationResponseData;

    public function normalizeFailure(array $payload, ImageGenerationRequestRecord $record): NormalizedFailureData;
}

abstract class AbstractProviderDriver
{
    public function __construct(
        protected \Illuminate\Http\Client\Factory $http,
    ) {
    }

    abstract public function key(): string;

    abstract public function models(): array;

    abstract public function submit(
        ImageGenerationRequestRecord $record,
        AbstractModelDriver $modelDriver,
        array $payload,
    ): ProviderSubmissionResultData;

    abstract public function verifyWebhook(\Illuminate\Http\Request $request): void;

    abstract public function parseWebhook(\Illuminate\Http\Request $request): ProviderWebhookEnvelopeData;

    abstract public function poll(ImageGenerationRequestRecord $record): ProviderWebhookEnvelopeData;

    protected function pendingRequest(): \Illuminate\Http\Client\PendingRequest
    {
    }
}

abstract class AbstractModelDriver
{
    public function __construct(
        protected AspectRatioNormalizer $aspectRatioNormalizer,
        protected ResolutionNormalizer $resolutionNormalizer,
        protected ImageInputNormalizer $imageInputNormalizer,
        protected ImageFormatConverter $imageFormatConverter,
    ) {
    }

    abstract public static function model(): string;

    abstract public static function provider(): string;

    abstract public static function capability(): string;

    abstract public static function upstreamModel(): string;

    abstract public function supportedFields(): array;

    abstract public function requiredFields(): array;

    abstract public function defaultValues(): array;

    abstract public function modelSettingsSchema(): array;

    abstract public function normalizeRequest(ImageGenerationRequestData $request): ImageGenerationRequestData;
}

abstract class AbstractImageModelDriver extends AbstractModelDriver implements GeneratesImages
{
}
```

Rules:

- `models()` must return `array<string, class-string<AbstractModelDriver>>`.
- `InputImageType` must expose only the canonical values `url` and `base64` for phase 1 image generation.
- `ImageGenerationRequestData` must carry optional canonical `aspectRatio`, with fallback to `1:1` resolved before provider payload mapping.
- `webhookUrl` must remain on `ImageGenerationRequestData`, but `buildProviderPayload()` must not include it in the provider payload.
- Every concrete model driver must extend `AbstractImageModelDriver` for the image capability.

### Registry and dispatcher signatures

```php
final class ProviderRegistry
{
    public function __construct(iterable $providers)
    {
    }

    public function all(): array
    {
    }

    public function provider(string $key): AbstractProviderDriver
    {
    }

    public function resolveModel(string $model): ResolvedDriverPairData
    {
    }

    public function assertUniqueModelCodes(): void
    {
    }
}

final class ProviderDispatcher
{
    public function __construct(public ProviderRegistry $providerRegistry)
    {
    }

    public function submitImage(
        ImageGenerationRequestRecord $record,
        ImageGenerationRequestData $request,
    ): ProviderSubmissionResultData
    {
    }

    public function parseProviderWebhook(
        string $provider,
        \Illuminate\Http\Request $request,
    ): ProviderWebhookEnvelopeData
    {
    }

    public function resolveRecord(ImageGenerationRequestRecord $record): ResolvedDriverPairData
    {
    }

    public function poll(ImageGenerationRequestRecord $record): ProviderWebhookEnvelopeData
    {
    }
}
```

### Lifecycle services, events, listeners, and jobs

```php
final class StateTransitionService
{
    public function applySubmission(
        ImageGenerationRequestRecord $record,
        ProviderSubmissionResultData $submission,
    ): ImageGenerationRequestRecord
    {
    }

    public function applyLifecycleUpdate(
        ImageGenerationRequestRecord $record,
        LifecycleUpdateData $update,
        string $source,
    ): ImageGenerationRequestRecord
    {
    }
}

final class ArtifactStorageService
{
    public function persistGeneratedImages(
        ImageGenerationRequestRecord $record,
        ImageGenerationResponseData $response,
    ): array
    {
    }
}

final class ResultFinalizer
{
    public function __construct(
        public ArtifactStorageService $artifactStorageService,
        public \Illuminate\Contracts\Events\Dispatcher $events,
    ) {
    }

    public function finalize(
        ImageGenerationRequestRecord $record,
        LifecycleUpdateData $update,
    ): ImageGenerationRequestRecord
    {
    }
}

final class OutboundWebhookPayloadFactory
{
    public function make(ImageGenerationRequestRecord $record): array
    {
    }
}

final class ImageGenerationFinalized
{
    public function __construct(
        public readonly string $requestId,
        public readonly GenerationStatus $status,
    ) {
    }
}

final class QueueImageGenerationWebhook
{
    public function handle(ImageGenerationFinalized $event): void
    {
    }
}

final class DeliverImageGenerationWebhook implements \Illuminate\Contracts\Queue\ShouldQueue
{
    public function __construct(public string $requestId)
    {
    }

    public function handle(
        OutboundWebhookPayloadFactory $payloadFactory,
        \Illuminate\Http\Client\Factory $http,
    ): void
    {
    }
}

final class PollImageGenerationRequest implements \Illuminate\Contracts\Queue\ShouldQueue
{
    public function __construct(public string $requestId)
    {
    }

    public function handle(
        ProviderDispatcher $providerDispatcher,
        StateTransitionService $stateTransitionService,
        ResultFinalizer $resultFinalizer,
    ): void
    {
    }
}

final class DispatchImageGenerationPolling extends \Illuminate\Console\Command
{
    protected $signature = 'envai:dispatch-image-generation-polling';

    public function handle(): int
    {
    }
}
```

Rules:

- `ResultFinalizer` must persist artifacts before dispatching `ImageGenerationFinalized`, and only while the generation is active.
- `ImageGenerationRequestData` and every persisted payload carry the generation `expires_at`; no content is retained past it. The deadline, encryption envelope, and deletion mechanics are owned by `substrate/directives/images/DRC-generation-scoped-media-retention.md`.
- `ArtifactStorageService::persistGeneratedImages()` must register every written object, including losing-attempt and intermediate objects, in the content-free object journal so the purge can delete it at expiry.
- `StoredArtifactData::publicUrl` must stay null for private S3 delivery. Artifacts are served through the application signed route and remain available only inside the generation window.
- `DeliverImageGenerationWebhook` must read the persisted `webhook_url` from `ImageGenerationRequestRecord` and must no-op at or after `expires_at`.
- Outbound webhook delivery must stay asynchronous through queues.

### Service provider registration

`AiServiceProvider` must bind at least:

- all provider-driver classes into `ProviderRegistry`
- `ProviderRegistry` as a singleton
- `ProviderDispatcher` as a singleton
- `StateTransitionService`, `ResultFinalizer`, and `ArtifactStorageService` as container-resolved services

### Action orchestration rules

- `Generate::handle()` must:
  1. build `ImageGenerationRequestData`,
  2. create `ImageGenerationRequestRecord`,
  3. call `ProviderDispatcher::submitImage()`,
  4. call `StateTransitionService::applySubmission()`,
  5. return the persisted record.
- `Handle::handle()` must:
  1. verify and parse the provider webhook through `ProviderDispatcher`,
  2. resolve the local request row,
  3. resolve the correct model driver,
  4. interpret the lifecycle update,
  5. apply state transition,
  6. call `ResultFinalizer::finalize()` only for terminal states.
- `PollImageGenerationRequest::handle()` must follow the same terminal-finalization path as webhook handling.

## Inputs & Outputs

### Inputs to the skeleton

| Input | Type | Required | Description |
| --- | --- | --- | --- |
| provider architecture directives | document references | Yes | The existing DRC files this blueprint must implement faithfully |
| canonical image request fields | array | Yes | Includes required `model`, `prompt`, and `webhook_url` |
| async lifecycle rules | array | Yes | Submission, webhook, polling, finalization, and outbound delivery behavior |

### Outputs expected from implementation

| Output | Type | Required | Description |
| --- | --- | --- | --- |
| PHP class tree | code files | Yes | The exact first-pass file tree defined in this directive |
| typed DTOs | code files | Yes | Immutable request, response, internal, and artifact data classes |
| lifecycle services | code files | Yes | StateTransitionService, ResultFinalizer, ArtifactStorageService, and payload factory |
| queued webhook jobs | code files | Yes | Outbound client webhook delivery and polling job skeletons |

## Edge / Failure Cases

- **Request model naming conflict**: do not call the persisted Eloquent model `ImageGenerationRequest` because it collides too easily with HTTP Request imports. Use `ImageGenerationRequestRecord`.
- **Webhook URL leakage**: `webhook_url` must never appear inside provider payload builders.
- **Duplicate terminal updates**: webhook and polling may race; only one path may finalize and emit events.
- **Artifact storage failure**: `ResultFinalizer` must stop before dispatching finalization events.
- **Outdated resource shape**: accepted and status Resources must stay aligned with the async lifecycle directive, not invent their own payload shapes.
- **Finalization or delivery after expiry**: `ResultFinalizer` and `DeliverImageGenerationWebhook` must no-op once `now >= expires_at` and must never recreate rows, artifacts, or journal entries.

## Acceptance Criteria

- [ ] The repository has one exact skeleton file tree for Actions, Requests, Resources, Models, DTOs, drivers, lifecycle services, events, listeners, jobs, and console polling command.
- [ ] Every skeleton class named in this directive has fixed constructor dependencies and fixed method signatures with explicit return types.
- [ ] `ImageGenerationRequestData` includes required `webhookUrl`, and provider payload builders do not forward it upstream.
- [ ] `ProviderRegistry`, `ProviderDispatcher`, `StateTransitionService`, `ResultFinalizer`, and outbound webhook jobs have concrete PHP signatures before provider-specific implementations begin.
- [ ] Terminal lifecycle completion persists artifacts before emitting internal events and queued outbound webhook work.
- [ ] The skeleton keeps provider logic out of Actions and keeps persistence and outbound webhook delivery out of provider and model drivers.

## Constraints / Non-goals

- This directive defines the skeleton only. It does not define concrete provider implementations such as OpenAI, fal.ai, Replicate, or others.
- This directive does not define migration SQL, exact database indexes, or factory data beyond the Eloquent model names and responsibilities.
- This directive does not replace the higher-level architectural directives it depends on.
- This directive does not authorize synchronous outbound client webhook delivery in the HTTP request path.

## Open Questions

- Should `ImageGenerationFinalized` be the only emitted event, with status-specific listeners branching later, or should the project emit separate success and failure events from day one?
- Should polling dispatch one job per due request or one batched command that processes rows inline and dispatches only terminal work?
