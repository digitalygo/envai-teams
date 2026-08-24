<?php

declare(strict_types=1);

namespace App\Actions\v1\Image;

use App\Http\Requests\v1\Image\GenerateRequest;
use App\Http\Resources\v1\Image\ImageGenerationAcceptedResource;
use App\Jobs\AI\SubmitSynchronousImageGeneration;
use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationRequestRecord;
use App\Models\ImageUploadRecord;
use App\Models\User;
use App\Services\AI\Data\Internal\LifecycleUpdateData;
use App\Services\AI\Data\Requests\ImageDimensionsData;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Data\Requests\InputImageData;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Enums\InputImageType;
use App\Services\AI\Exceptions\ProviderResponseException;
use App\Services\AI\Exceptions\ProviderTransportException;
use App\Services\AI\Helpers\ErrorNormalizer;
use App\Services\AI\Helpers\ProviderEventRecorder;
use App\Services\AI\Lifecycle\FallbackOrchestrator;
use App\Services\AI\Lifecycle\ResultFinalizer;
use App\Services\AI\Lifecycle\StateTransitionService;
use App\Services\AI\ProviderDispatcher;
use App\Services\AI\ProviderRegistry;
use App\Services\AI\Routing\ImageRouter;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Storage;
use Illuminate\Support\Str;
use Illuminate\Validation\ValidationException;
use Lorisleiva\Actions\Concerns\AsAction;

final class Generate
{
    use AsAction;

    private const int MAX_UPLOAD_AGGREGATE_BYTES = 50 * 1024 * 1024;

    public function __construct(
        private readonly ProviderRegistry $providerRegistry,
        private readonly ProviderDispatcher $providerDispatcher,
        private readonly ImageRouter $imageRouter,
        private readonly StateTransitionService $stateTransitionService,
        private readonly ResultFinalizer $resultFinalizer,
        private readonly FallbackOrchestrator $fallbackOrchestrator,
        private readonly ProviderEventRecorder $eventRecorder,
    ) {}

    /**
     * @param  array<string, mixed>  $requestPayload
     */
    public function handle(ImageGenerationRequestData $data, array $requestPayload, ?User $user = null): ImageGenerationRequestRecord
    {
        $routingDecision = $this->imageRouter->route($data->model, $data->providers, $data);

        $pair = $this->providerRegistry->resolveConcrete($routingDecision->concreteModel);

        $normalized = $pair->modelDriver->normalizeRequest($data);

        $record = new ImageGenerationRequestRecord;
        $record->model = $data->model;
        $record->webhook_url = $data->webhookUrl;
        $record->request_payload = $requestPayload;
        $record->status = GenerationStatus::Accepted;
        $record->provider = $routingDecision->provider;
        $record->provider_driver = $routingDecision->providerDriverClass;
        $record->model_driver = $routingDecision->modelDriverClass;
        $record->allowed_providers = $data->providers;
        $record->routing_strategy = $routingDecision->strategy;
        $record->routing_score = $routingDecision->score;
        $record->routing_snapshot = $routingDecision->snapshot;
        $record->effective_payload = $normalized->toArray();
        if ($user !== null) {
            $record->user_id = $user->getAuthIdentifier();
        }
        $record->save();

        $attempt = new ImageGenerationAttemptRecord;
        $attempt->request_id = (string) $record->getKey();
        $attempt->attempt_number = 1;
        $attempt->provider = $routingDecision->provider;
        $attempt->model = $routingDecision->concreteModel;
        $attempt->canonical_model = $routingDecision->canonicalModel;
        $attempt->provider_driver = $routingDecision->providerDriverClass;
        $attempt->model_driver = $routingDecision->modelDriverClass;
        $attempt->callback_token = (string) Str::uuid();
        $attempt->request_payload = $requestPayload;
        $attempt->effective_payload = $normalized->toArray();
        $attempt->status = GenerationStatus::Accepted;
        $attempt->routing_score = $routingDecision->score;
        $attempt->routing_snapshot = $routingDecision->snapshot;

        $synchronous = $pair->providerDriver->submitsSynchronously();
        if ($synchronous) {
            $attempt->next_poll_at = now()->addSeconds(130);
        }

        DB::transaction(function () use ($record, $attempt): void {
            $attempt->save();

            $record->update([
                'current_attempt_id' => (string) $attempt->getKey(),
                'callback_token' => $attempt->callback_token,
            ]);
        });

        if ($synchronous) {
            SubmitSynchronousImageGeneration::dispatch((string) $record->getKey(), (string) $attempt->getKey());

            return $record;
        }

        $payload = $pair->modelDriver->buildProviderPayload($normalized);

        try {
            $submission = $pair->providerDriver->submit($record, $pair->modelDriver, $payload);

            $this->eventRecorder->recordSubmitAck(
                requestId: (string) $record->getKey(),
                attemptId: (string) $attempt->getKey(),
                provider: $routingDecision->provider,
                providerRequestId: $submission->providerRequestId,
                providerJobId: $submission->providerJobId,
                payload: $submission->meta,
            );
        } catch (ProviderResponseException $e) {
            $this->eventRecorder->recordSubmitError(
                requestId: (string) $record->getKey(),
                attemptId: (string) $attempt->getKey(),
                provider: $routingDecision->provider,
                providerRequestId: null,
                providerJobId: null,
                httpStatus: $e->statusCode,
                payload: $e->meta,
            );

            $record = $this->finalizeProviderException($record, $attempt, $e);

            return $record;
        } catch (ProviderTransportException $e) {
            $this->eventRecorder->recordSubmitError(
                requestId: (string) $record->getKey(),
                attemptId: (string) $attempt->getKey(),
                provider: $routingDecision->provider,
                providerRequestId: null,
                providerJobId: null,
                httpStatus: 0,
                payload: $e->meta,
            );

            $record = $this->finalizeProviderException($record, $attempt, $e);

            return $record;
        }

        if ($submission->status === GenerationStatus::Succeeded) {
            $rawResponse = $submission->meta['raw_response'] ?? null;
            if (is_array($rawResponse)) {
                $lifecycle = $pair->modelDriver->interpretLifecyclePayload($rawResponse, $record);

                if ($lifecycle->status->isTerminal()) {
                    $attempt = $this->resultFinalizer->finalizeAttempt($attempt, $lifecycle);
                    $record = $this->resultFinalizer->finalizeRequestFromAttempt($record, $attempt);
                } else {
                    ImageGenerationAttemptRecord::query()
                        ->whereKey($attempt->getKey())
                        ->whereNotIn('status', ['succeeded', 'failed', 'cancelled'])
                        ->update([
                            'provider_request_id' => $submission->providerRequestId,
                            'provider_job_id' => $submission->providerJobId,
                            'submitted_at' => now(),
                            'status' => $lifecycle->status->value,
                            'next_poll_at' => now()->addSeconds(60),
                        ]);
                    $attempt = $attempt->fresh() ?? $attempt;
                    $record = $this->stateTransitionService->projectAttemptToRequest($record, $attempt);
                }
            }

            return $record;
        }

        if ($submission->status === GenerationStatus::Failed) {
            $failure = ErrorNormalizer::fromFailedSubmission($submission);

            $lifecycle = new LifecycleUpdateData(
                status: GenerationStatus::Failed,
                failure: $failure,
            );
            $attempt = $this->resultFinalizer->finalizeAttempt($attempt, $lifecycle);

            $fallbackAttempt = $this->fallbackOrchestrator->executeFallback($attempt->fresh() ?? $attempt);
            if ($fallbackAttempt !== null) {
                return $record->fresh() ?? $record;
            }

            $record = $this->resultFinalizer->finalizeRequestFromAttempt($record->fresh() ?? $record, $attempt->fresh() ?? $attempt);

            return $record;
        }

        $attempt = $this->stateTransitionService->applyAttemptSubmission($attempt, $submission);
        $record = $this->stateTransitionService->projectAttemptToRequest($record, $attempt);

        return $record;
    }

    public function asController(GenerateRequest $request): ImageGenerationAcceptedResource
    {
        $validated = $request->validated();

        $uploadLookup = [];
        $uploadBudget = 0;

        $uploadIds = $this->collectUploadIds($validated);

        $user = $request->user();

        if ($uploadIds !== []) {
            $uploadLookup = ImageUploadRecord::query()
                ->whereIn('id', $uploadIds)
                ->when($user !== null, fn ($query) => $query->where('user_id', $user->getAuthIdentifier()))
                ->where(function ($query): void {
                    $query->whereNull('expires_at')->orWhere('expires_at', '>', now());
                })
                ->get()
                ->keyBy(fn (ImageUploadRecord $r): string => (string) $r->getKey())
                ->all();

            foreach ($uploadIds as $uploadId) {
                $upload = $uploadLookup[$uploadId] ?? null;
                if ($upload !== null) {
                    $uploadBudget += $upload->size;
                }
            }

            if ($uploadBudget > self::MAX_UPLOAD_AGGREGATE_BYTES) {
                throw ValidationException::withMessages([
                    'input_images' => ['The total size of uploaded images exceeds the maximum allowed aggregate budget.'],
                ]);
            }
        }

        $inputImages = null;
        if (isset($validated['input_images']) && is_array($validated['input_images'])) {
            $inputImages = $this->buildInputImagesFromArray($validated['input_images'], $uploadLookup);
        }

        $inputImage = null;
        if (isset($validated['input_image']) && is_array($validated['input_image'])) {
            $inputImage = $this->buildInputImageFromSingular($validated['input_image'], $uploadLookup, 'input_image');
        }

        $maskImage = null;
        if (isset($validated['mask_image']) && is_array($validated['mask_image'])) {
            $maskImage = $this->buildInputImageFromSingular($validated['mask_image'], $uploadLookup, 'mask_image');
        }

        $objectsImage = null;
        if (isset($validated['objects_image']) && is_array($validated['objects_image'])) {
            $objectsImage = $this->buildInputImageFromSingular($validated['objects_image'], $uploadLookup, 'objects_image');
        }

        $dimensions = null;
        if (isset($validated['dimensions']) && is_array($validated['dimensions'])) {
            $dimensions = new ImageDimensionsData(
                width: (int) $validated['dimensions']['width'],
                height: (int) $validated['dimensions']['height'],
            );
        }

        $providers = null;
        if (isset($validated['providers']) && is_array($validated['providers'])) {
            $providers = $validated['providers'];
        }

        $dto = new ImageGenerationRequestData(
            model: $validated['model'],
            prompt: $validated['prompt'],
            webhookUrl: $validated['webhook_url'],
            inputImages: $inputImages,
            inputImage: $inputImage,
            maskImage: $maskImage,
            objectsImage: $objectsImage,
            resolution: $validated['resolution'] ?? null,
            dimensions: $dimensions,
            aspectRatio: $validated['aspect_ratio'] ?? null,
            format: $validated['format'] ?? null,
            quality: isset($validated['quality']) ? (int) $validated['quality'] : null,
            modelSettings: $validated['model_settings'] ?? null,
            providers: $providers,
        );

        $record = $this->handle($dto, $validated, $user);

        return new ImageGenerationAcceptedResource($record);
    }

    /**
     * @param  array<string, mixed>  $validated
     * @return list<string>
     */
    private function collectUploadIds(array $validated): array
    {
        $ids = [];

        $singularFields = ['input_image', 'mask_image', 'objects_image'];
        foreach ($singularFields as $field) {
            if (
                isset($validated[$field]['type'])
                && $validated[$field]['type'] === 'upload_id'
                && is_string($validated[$field]['payload'] ?? null)
            ) {
                $ids[] = $validated[$field]['payload'];
            }
        }

        if (isset($validated['input_images']) && is_array($validated['input_images'])) {
            foreach ($validated['input_images'] as $img) {
                if (($img['type'] ?? null) === 'upload_id' && is_string($img['payload'] ?? null)) {
                    $ids[] = $img['payload'];
                }
            }
        }

        return array_values($ids);
    }

    /**
     * @param  array<int, array<string, mixed>>  $images
     * @param  array<string, ImageUploadRecord>  $uploadLookup
     * @return InputImageData[]
     */
    private function buildInputImagesFromArray(array $images, array $uploadLookup): array
    {
        $result = [];
        foreach ($images as $i => $img) {
            $result[] = $this->buildInputImageFromArrayItem($img, $i, $uploadLookup);
        }

        return $result;
    }

    /**
     * @param  array<string, mixed>  $img
     * @param  array<string, ImageUploadRecord>  $uploadLookup
     */
    private function buildInputImageFromArrayItem(array $img, int $i, array $uploadLookup): InputImageData
    {
        $type = InputImageType::from($img['type']);

        if ($type === InputImageType::UploadId) {
            return $this->resolveUploadToInputImage($img['payload'], $img, $i, $uploadLookup, 'input_images');
        }

        return new InputImageData(
            type: $type,
            payload: $img['payload'],
            reference: $img['reference'] ?? null,
            mimeType: $img['mime_type'] ?? null,
        );
    }

    /**
     * @param  array<string, mixed>  $img
     * @param  array<string, ImageUploadRecord>  $uploadLookup
     */
    private function buildInputImageFromSingular(array $img, array $uploadLookup, string $fieldName): InputImageData
    {
        $type = InputImageType::from($img['type']);

        if ($type === InputImageType::UploadId) {
            return $this->resolveUploadToInputImage($img['payload'], $img, null, $uploadLookup, $fieldName);
        }

        return new InputImageData(
            type: $type,
            payload: $img['payload'],
            reference: $img['reference'] ?? null,
            mimeType: $img['mime_type'] ?? null,
        );
    }

    /**
     * @param  array<string, mixed>  $img
     * @param  array<string, ImageUploadRecord>  $uploadLookup
     */
    private function resolveUploadToInputImage(string $uploadId, array $img, ?int $i, array $uploadLookup, string $fieldName): InputImageData
    {
        $upload = $uploadLookup[$uploadId] ?? null;

        if ($upload === null) {
            $errorKey = $i !== null ? "{$fieldName}.{$i}.payload" : "{$fieldName}.payload";
            throw ValidationException::withMessages([
                $errorKey => ['Upload record not found.'],
            ]);
        }

        $disk = Storage::disk($upload->disk);
        $content = $disk->get($upload->file_path);

        if ($content === null) {
            $errorKey = $i !== null ? "{$fieldName}.{$i}.payload" : "{$fieldName}.payload";
            throw ValidationException::withMessages([
                $errorKey => ['Upload record file is no longer available.'],
            ]);
        }

        return new InputImageData(
            type: InputImageType::Base64,
            payload: base64_encode($content),
            reference: $img['reference'] ?? null,
            mimeType: $img['mime_type'] ?? $upload->mime_type,
            uploadId: (string) $upload->getKey(),
        );
    }

    private function finalizeProviderException(
        ImageGenerationRequestRecord $record,
        ImageGenerationAttemptRecord $attempt,
        ProviderResponseException|ProviderTransportException $e,
    ): ImageGenerationRequestRecord {
        $failure = ErrorNormalizer::fromException($e);

        $lifecycle = new LifecycleUpdateData(
            status: GenerationStatus::Failed,
            failure: $failure,
        );

        $attempt = $this->resultFinalizer->finalizeAttempt($attempt, $lifecycle);
        $fallbackAttempt = $this->fallbackOrchestrator->executeFallback($attempt->fresh() ?? $attempt);

        if ($fallbackAttempt !== null) {
            return $record->fresh() ?? $record;
        }

        return $this->resultFinalizer->finalizeRequestFromAttempt($record->fresh() ?? $record, $attempt->fresh() ?? $attempt);
    }
}
