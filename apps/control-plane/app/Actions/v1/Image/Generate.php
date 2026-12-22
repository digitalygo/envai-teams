<?php

declare(strict_types=1);

namespace App\Actions\v1\Image;

use App\Exceptions\MediaPipelineException;
use App\Http\Requests\v1\Image\GenerateRequest;
use App\Http\Resources\v1\Image\ImageGenerationAcceptedResource;
use App\Jobs\AI\SubmitSynchronousImageGeneration;
use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationRequestRecord;
use App\Models\ImageUploadRecord;
use App\Models\MediaStorageObject;
use App\Services\AI\Data\Requests\ImageDimensionsData;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Data\Requests\InputImageData;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Enums\InputImageType;
use App\Services\AI\ProviderReadinessService;
use App\Services\AI\ProviderRegistry;
use App\Services\AI\Routing\ImageRouter;
use App\Services\Billing\BillingException;
use App\Services\Billing\FallbackBillingPolicy;
use App\Services\Billing\Integration\BillingIntegrationService;
use App\Services\Media\ImageGenerationIdempotency;
use App\Services\Media\MediaBillingAggregateService;
use App\Services\Media\MediaClock;
use App\Services\Media\MediaObjectJournal;
use App\Services\Media\MediaObjectLockOrder;
use App\Services\Media\MediaRemovalCoverage;
use App\Services\Media\StagedUploadService;
use App\Services\Media\UploadContentReader;
use App\Services\Tenancy\ProjectAccess;
use App\Services\Tenancy\ProjectContext;
use App\Services\Tenancy\TenantLocks;
use Illuminate\Database\QueryException;
use Illuminate\Support\Collection;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;
use Illuminate\Validation\ValidationException;
use Lorisleiva\Actions\Concerns\AsAction;
use Symfony\Component\HttpKernel\Exception\ConflictHttpException;
use Symfony\Component\HttpKernel\Exception\NotFoundHttpException;
use Throwable;

final class Generate
{
    use AsAction;

    private const int MAX_UPLOAD_AGGREGATE_BYTES = 50 * 1024 * 1024;

    public function __construct(
        private readonly ProviderRegistry $providerRegistry,
        private readonly ImageRouter $imageRouter,
        private readonly ProviderReadinessService $providerReadiness,
        private readonly StagedUploadService $stagedUploads,
        private readonly MediaClock $clock,
        private readonly UploadContentReader $uploadReader,
        private readonly MediaObjectLockOrder $lockOrder,
        private readonly ProjectContext $projectContext,
        private readonly ProjectAccess $projectAccess,
        private readonly MediaBillingAggregateService $billingAggregates,
        private readonly ImageGenerationIdempotency $idempotency,
        private readonly BillingIntegrationService $billing,
        private readonly TenantLocks $locks,
        private readonly MediaRemovalCoverage $coverage,
    ) {}

    public function handle(
        ImageGenerationRequestData $data,
        array $requestPayload,
        ProjectContext $context,
        ?string $idempotencyKeyHash = null,
    ): ImageGenerationRequestRecord {
        $apiKeyId = $this->projectAccess->assertPaidBoundary($context);
        $projectId = $context->projectId();
        $actorUserId = $context->actorUserId();

        if ($idempotencyKeyHash !== null) {
            $existing = $this->idempotency->replay($projectId, $idempotencyKeyHash, $requestPayload);
            if ($existing !== null) {
                return $existing;
            }
        }

        $routingDecision = $this->imageRouter->route($data->model, $data->providers, $data);
        $this->providerReadiness->assertChainReady($routingDecision);

        $pair = $this->providerRegistry->resolveConcrete($routingDecision->concreteModel);
        $normalized = $pair->modelDriver->normalizeRequest($data)->toArray();

        $encryptionEnabled = $this->stagedUploads->enabled();
        $uploadIds = array_values(array_unique($this->collectUploadIds($requestPayload)));

        $requestId = (new ImageGenerationRequestRecord)->newUniqueId();

        $record = null;
        $attempt = null;
        $generationKey = null;
        $replayed = false;

        try {
            DB::transaction(function () use ($data, $requestPayload, $normalized, $routingDecision, $projectId, $apiKeyId, $actorUserId, $encryptionEnabled, $uploadIds, $requestId, $idempotencyKeyHash, &$record, &$attempt, &$generationKey, &$replayed): void {
                if (! $this->locks->lockLiveMediaProject($projectId)) {
                    throw new NotFoundHttpException;
                }
                $this->coverage->admitting($projectId);

                if ($idempotencyKeyHash !== null) {
                    $this->idempotency->lock($projectId, $idempotencyKeyHash);
                    $existing = $this->idempotency->replay($projectId, $idempotencyKeyHash, $requestPayload, true);

                    if ($existing !== null) {
                        $record = $existing;
                        $replayed = true;

                        return;
                    }
                }

                $uploads = $uploadIds === [] ? [] : $this->lockUploads($uploadIds, $projectId);
                $journals = collect();

                if ($uploadIds !== []) {
                    $this->assertBindable($uploads, $uploadIds, $projectId);
                    $journals = $this->lockOrder->lockStagedUploadJournalsForUploads($uploadIds);
                    $this->assertJournalsBindable($uploads, $journals);
                }

                [$t0, $expiresAt] = $this->clock->deadline((int) config('envai.media.retention_seconds'));

                if ($encryptionEnabled) {
                    $generationKey = $this->stagedUploads->newDataKey();
                    $this->stagedUploads->putGenerationKey($requestId, $generationKey, $expiresAt);
                }

                $record = new ImageGenerationRequestRecord;
                $record->id = $requestId;
                $record->project_id = $projectId;
                $record->api_key_id = $apiKeyId;
                $record->idempotency_key_hash = $idempotencyKeyHash;
                $record->created_by_user_id = $actorUserId;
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
                $record->effective_payload = $normalized;
                $record->price_breakdown = [
                    FallbackBillingPolicy::POLICY_KEY => FallbackBillingPolicy::initialPin(),
                ];
                $record->created_at = $t0;
                $record->expires_at = $expiresAt;

                $attempt = new ImageGenerationAttemptRecord;
                $attempt->request_id = $requestId;
                $attempt->attempt_number = 1;
                $attempt->provider = $routingDecision->provider;
                $attempt->model = $routingDecision->concreteModel;
                $attempt->canonical_model = $routingDecision->canonicalModel;
                $attempt->provider_driver = $routingDecision->providerDriverClass;
                $attempt->model_driver = $routingDecision->modelDriverClass;
                $attempt->callback_token = (string) Str::uuid();
                $attempt->request_payload = $requestPayload;
                $attempt->effective_payload = $normalized;
                $attempt->status = GenerationStatus::Accepted;
                $attempt->routing_score = $routingDecision->score;
                $attempt->routing_snapshot = $routingDecision->snapshot;
                $attempt->next_poll_at = $t0->copy()->addSeconds(130);

                $record->save();
                $attempt->save();

                $record->update([
                    'current_attempt_id' => (string) $attempt->getKey(),
                    'callback_token' => $attempt->callback_token,
                ]);
                $this->billingAggregates->captureUnknown($record);
                $this->billing->reserveImageGeneration($record, $data, $routingDecision);

                if ($uploadIds !== []) {
                    $this->bindUploads($uploads, $journals, $record, $generationKey);
                }
            });
        } catch (NotFoundHttpException $e) {
            if ($generationKey !== null) {
                $this->deleteGenerationKeyQuietly($requestId);
            }

            throw $e;
        } catch (ValidationException|ConflictHttpException $e) {
            if ($generationKey !== null) {
                $this->deleteGenerationKeyQuietly($requestId);
            }

            throw $e;
        } catch (BillingException $e) {
            if ($generationKey !== null) {
                $this->deleteGenerationKeyQuietly($requestId);
            }

            throw $this->billing->recordDenial($e, $projectId, $apiKeyId, null, null, null);
        } catch (QueryException $e) {
            if ($generationKey !== null) {
                $this->deleteGenerationKeyQuietly($requestId);
            }

            if ($idempotencyKeyHash !== null && $this->isIdempotencyUniqueViolation($e)) {
                $existing = $this->idempotency->replay($projectId, $idempotencyKeyHash, $requestPayload);
                if ($existing !== null) {
                    return $existing;
                }

                throw new ConflictHttpException('The idempotency key cannot be replayed.');
            }

            throw MediaPipelineException::unexpected();
        } catch (Throwable) {
            if ($generationKey !== null) {
                $this->deleteGenerationKeyQuietly($requestId);
            }

            throw MediaPipelineException::unexpected();
        }

        assert($record instanceof ImageGenerationRequestRecord);

        if ($replayed) {
            return $record;
        }

        assert($attempt instanceof ImageGenerationAttemptRecord);

        $attemptId = (string) $attempt->getKey();

        if ($encryptionEnabled && $uploadIds !== []) {
            DB::afterCommit(function () use ($uploadIds): void {
                foreach ($uploadIds as $uploadId) {
                    try {
                        $this->stagedUploads->deleteStagingKey((string) $uploadId);
                    } catch (Throwable) {
                    }
                }
            });
        }

        DB::afterCommit(function () use ($requestId, $attemptId): void {
            SubmitSynchronousImageGeneration::dispatch($requestId, $attemptId);
        });

        return $record;
    }

    public function asController(GenerateRequest $request): ImageGenerationAcceptedResource
    {
        $validated = $request->validated();
        $context = $this->projectContext;
        $this->projectAccess->assertPaidBoundary($context);
        $projectId = $context->projectId();
        $idempotencyKey = $request->header('Idempotency-Key');
        $idempotencyKeyHash = is_string($idempotencyKey) ? $this->idempotency->hash($idempotencyKey) : null;

        if ($idempotencyKeyHash === null) {
            return $this->generateFromValidated($validated, $context, null);
        }

        $this->idempotency->lockSession($projectId, $idempotencyKeyHash);

        try {
            $existing = $this->idempotency->replay($projectId, $idempotencyKeyHash, $validated);

            if ($existing !== null) {
                return new ImageGenerationAcceptedResource($existing);
            }

            return $this->generateFromValidated($validated, $context, $idempotencyKeyHash);
        } finally {
            $this->idempotency->unlockSession($projectId, $idempotencyKeyHash);
        }
    }

    private function generateFromValidated(
        array $validated,
        ProjectContext $context,
        ?string $idempotencyKeyHash,
    ): ImageGenerationAcceptedResource {
        $projectId = $context->projectId();
        $uploadLookup = [];
        $uploadBudget = 0;
        $uploadIdOccurrences = $this->collectUploadIds($validated);
        $uploadIds = array_values(array_unique($uploadIdOccurrences));

        if ($uploadIds !== []) {
            $uploadLookup = ImageUploadRecord::query()
                ->whereIn('id', $uploadIds)
                ->where('project_id', $projectId)
                ->where('status', ImageUploadRecord::STATUS_READY)
                ->whereNull('request_id')
                ->where(function ($query): void {
                    $query->whereNull('expires_at')->orWhere('expires_at', '>', $this->clock->now());
                })
                ->get()
                ->keyBy(fn (ImageUploadRecord $r): string => (string) $r->getKey())
                ->all();

            foreach ($uploadIdOccurrences as $uploadId) {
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

        return new ImageGenerationAcceptedResource($this->handle($dto, $validated, $context, $idempotencyKeyHash));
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

    private function lockUploads(array $uploadIds, string $projectId): array
    {
        $ids = $uploadIds;
        sort($ids, SORT_STRING);

        return ImageUploadRecord::query()
            ->where('project_id', $projectId)
            ->whereIn('id', $ids)
            ->orderBy('id')
            ->lockForUpdate()
            ->get()
            ->all();
    }

    private function assertBindable(array $uploads, array $uploadIds, string $projectId): void
    {
        if (count($uploads) !== count($uploadIds)) {
            throw ValidationException::withMessages([
                'input_images' => ['Upload record not found.'],
            ]);
        }

        $clockNow = $this->clock->now();

        foreach ($uploads as $upload) {
            $belongsToProject = (string) $upload->project_id === $projectId;
            $stagingActive = $upload->expires_at !== null && $upload->expires_at->greaterThan($clockNow);

            if (! $belongsToProject || ! $upload->isReady() || $upload->isBound() || ! $stagingActive) {
                throw ValidationException::withMessages([
                    'input_images' => ['Upload record is not available for this generation.'],
                ]);
            }
        }
    }

    private function bindUploads(array $uploads, Collection $journals, ImageGenerationRequestRecord $record, ?string $generationKey): void
    {
        foreach ($uploads as $upload) {
            $uploadId = (string) $upload->getKey();
            $journal = $journals->get($uploadId)?->first();

            if ($journal === null) {
                throw ValidationException::withMessages([
                    'input_images' => ['Upload record is not available for this generation.'],
                ]);
            }

            $update = [
                'request_id' => (string) $record->getKey(),
                'bound_at' => now(),
            ];

            if ($this->stagedUploads->enabled() && $generationKey !== null) {
                $dataKey = $this->stagedUploads->getStagingKey($uploadId);
                $wrapped = $this->stagedUploads->wrapForGeneration($upload, $dataKey, $generationKey, (string) $record->getKey());
                $update['encryption_envelope'] = $this->stagedUploads->withWrappedKey($upload->encryption_envelope, $wrapped);
            }

            if (ImageUploadRecord::query()->whereKey($uploadId)->whereNull('request_id')
                ->whereRaw('expires_at > clock_timestamp()')->update($update) !== 1) {
                throw ValidationException::withMessages([
                    'input_images' => ['Upload record is not available for this generation.'],
                ]);
            }

            MediaStorageObject::query()
                ->whereKey($journal->getKey())
                ->update(['request_id' => (string) $record->getKey()]);
        }
    }

    private function assertJournalsBindable(array $uploads, Collection $journals): void
    {
        $now = $this->clock->now();

        foreach ($uploads as $upload) {
            $uploadId = (string) $upload->getKey();
            $entries = $journals->get($uploadId);
            $journal = $entries?->first();

            if ($journal === null || $entries->count() !== 1) {
                throw ValidationException::withMessages([
                    'input_images' => ['Upload record is not available for this generation.'],
                ]);
            }

            $reclaimActive = $journal->reclaim_token !== null
                && $journal->reclaim_expires_at !== null
                && $journal->reclaim_expires_at->greaterThan($now);

            if (
                $journal->delete_state !== MediaObjectJournal::STATE_WRITTEN
                || $reclaimActive
                || $journal->request_id !== null
                || ! in_array($journal->send_state, [null, MediaObjectJournal::SEND_TERMINAL], true)
                || ! $this->coverage->matches($journal, (string) $upload->project_id)
                || (string) $journal->disk !== (string) $upload->disk
                || (string) $journal->object_key !== (string) $upload->file_path
            ) {
                throw ValidationException::withMessages([
                    'input_images' => ['Upload record is not available for this generation.'],
                ]);
            }
        }
    }

    private function isIdempotencyUniqueViolation(QueryException $exception): bool
    {
        return $exception->getCode() === '23505'
            && str_contains($exception->getMessage(), 'image_generation_idempotency_unique');
    }

    private function deleteGenerationKeyQuietly(string $requestId): void
    {
        try {
            $this->stagedUploads->deleteGenerationKey($requestId);
        } catch (Throwable) {
        }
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

        try {
            $content = $this->uploadReader->read($upload);
        } catch (Throwable) {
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
}
