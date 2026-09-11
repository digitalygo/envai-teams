<?php

declare(strict_types=1);

namespace App\Services\AI\Lifecycle;

use App\Events\AI\ImageGenerationFinalized;
use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Internal\LifecycleUpdateData;
use App\Services\AI\Data\Responses\GeneratedImageData;
use App\Services\AI\Data\Responses\StoredArtifactData;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Helpers\BinaryImageConverter;
use Illuminate\Contracts\Events\Dispatcher;
use Illuminate\Support\Facades\DB;
use Throwable;

final class ResultFinalizer
{
    public function __construct(
        private readonly ArtifactStorageService $artifactStorageService,
        private readonly Dispatcher $events,
        private readonly BinaryImageConverter $binaryImageConverter,
    ) {}

    public function finalizeAttempt(
        ImageGenerationAttemptRecord $attempt,
        LifecycleUpdateData $update,
    ): ImageGenerationAttemptRecord {
        if (! $update->status->isTerminal()) {
            return $attempt;
        }

        if ($attempt->status instanceof GenerationStatus && $attempt->status->isTerminal()) {
            return $attempt;
        }

        $files = [];

        try {
            DB::transaction(function () use ($attempt, $update, &$files): void {
                $locked = ImageGenerationAttemptRecord::query()
                    ->whereKey($attempt->getKey())
                    ->lockForUpdate()
                    ->first();

                if ($locked === null) {
                    return;
                }

                if ($locked->status instanceof GenerationStatus && $locked->status->isTerminal()) {
                    return;
                }

                $completedAt = now();
                $expiresAt = $completedAt->copy()->addDay();

                $payload = [];

                if ($update->response !== null) {
                    $targetFormat = $locked->request_payload['format'] ?? null;
                    $files = $this->artifactStorageService->persistGeneratedImagesForAttempt($locked, $update->response, $targetFormat, $expiresAt);
                    $effectiveFormat = $targetFormat
                        ?? ($files !== [] ? $this->binaryImageConverter->formatFromMimeType($files[0]->mimeType) : null);

                    $payload['result_payload'] = [
                        'model' => $locked->canonical_model,
                        'provider' => $update->response->provider,
                        'prompt' => $update->response->prompt,
                        'images' => $this->buildResultImages($update->response->images, $files),
                        'dimensions' => $update->response->dimensions?->toArray(),
                        'aspect_ratio' => $update->response->aspectRatio,
                        'format' => $effectiveFormat,
                        'quality' => $update->response->quality,
                        'warnings' => $update->response->warnings,
                    ];
                    $payload['result_files'] = array_map(fn ($f) => array_filter([
                        'disk' => $f->disk,
                        'path' => $f->path,
                        'mime_type' => $f->mimeType,
                        'size' => $f->size,
                        'public_url' => $f->publicUrl,
                        'download_url' => $f->downloadUrl,
                    ], fn ($v): bool => $v !== null), $files);

                    if ($update->price !== null) {
                        $payload['price_amount_micros'] = $update->price->amountMicros;
                        $payload['price_currency'] = $update->price->currency;
                        $payload['price_source'] = $update->price->source;
                        $payload['price_breakdown'] = $update->price->breakdown;
                    }
                }

                if ($update->failure !== null) {
                    $payload['error_payload'] = [
                        'code' => $update->failure->code,
                        'message' => $update->failure->message,
                        'meta' => $update->failure->meta,
                    ];
                }

                $payload['status'] = $update->status->value;
                $payload['completed_at'] = $completedAt;
                $payload['next_poll_at'] = null;

                if ($attempt->submitted_at !== null) {
                    $payload['latency_ms'] = (int) $attempt->submitted_at->diffInMilliseconds($completedAt);
                }

                $locked->update($payload);
            });
        } catch (Throwable $e) {
            $this->artifactStorageService->deleteStored($files);

            throw $e;
        }

        return $attempt->fresh() ?? $attempt;
    }

    public function finalizeRequestFromAttempt(
        ImageGenerationRequestRecord $record,
        ImageGenerationAttemptRecord $attempt,
    ): ImageGenerationRequestRecord {
        if ($record->status instanceof GenerationStatus && $record->status->isTerminal()) {
            return $record;
        }

        if ($attempt->superseded_at !== null) {
            return $record;
        }

        if (! $attempt->status instanceof GenerationStatus || ! $attempt->status->isTerminal()) {
            return $record;
        }

        $attemptId = (string) $attempt->getKey();
        if ($record->current_attempt_id !== null && $record->current_attempt_id !== $attemptId) {
            return $record;
        }

        $rowsUpdated = 0;

        DB::transaction(function () use ($record, $attempt, $attemptId, &$rowsUpdated): void {
            $payload = [
                'status' => $attempt->status->value,
                'provider' => $attempt->provider,
                'provider_driver' => $attempt->provider_driver,
                'model_driver' => $attempt->model_driver,
                'provider_request_id' => $attempt->provider_request_id,
                'provider_job_id' => $attempt->provider_job_id,
                'completed_at' => now(),
                'next_poll_at' => null,
            ];

            if ($attempt->result_payload !== null) {
                $payload['result_payload'] = $attempt->result_payload;
                $payload['result_files'] = $attempt->result_files;
                $payload['expires_at'] = $attempt->completed_at?->copy()->addDay() ?? now()->addDay();
            }

            if ($attempt->error_payload !== null) {
                $payload['error_payload'] = $attempt->error_payload;
            }

            if ($attempt->price_amount_micros !== null) {
                $payload['price_amount_micros'] = $attempt->price_amount_micros;
                $payload['price_currency'] = $attempt->price_currency;
                $payload['price_source'] = $attempt->price_source;
                $payload['price_breakdown'] = $attempt->price_breakdown;
            }

            $pricedAttempts = ImageGenerationAttemptRecord::query()
                ->where('request_id', (string) $record->getKey())
                ->whereNotNull('price_amount_micros')
                ->get(['price_amount_micros', 'price_currency']);

            $attemptsTotal = ImageGenerationAttemptRecord::query()
                ->where('request_id', (string) $record->getKey())
                ->count();

            $totalMicros = 0;
            foreach ($pricedAttempts as $pricedAttempt) {
                $totalMicros += (int) $pricedAttempt->price_amount_micros;
            }

            $payload['usage'] = [
                'schema_version' => 1,
                'attempts_total' => $attemptsTotal,
                'attempts_priced' => $pricedAttempts->count(),
            ];

            $allPricedInUsd = $pricedAttempts->isNotEmpty()
                && $pricedAttempts->every(fn (ImageGenerationAttemptRecord $pricedAttempt): bool => $pricedAttempt->price_currency === 'USD');

            if ($allPricedInUsd) {
                $payload['cost_usd'] = round($totalMicros / 1_000_000, 8);
            }

            if ($record->submitted_at !== null) {
                $payload['duration_ms'] = (int) $record->submitted_at->diffInMilliseconds(now());
            }

            $rowsUpdated = ImageGenerationRequestRecord::query()
                ->whereKey($record->getKey())
                ->where('current_attempt_id', $attemptId)
                ->whereNotIn('status', [
                    GenerationStatus::Succeeded->value,
                    GenerationStatus::Failed->value,
                    GenerationStatus::Cancelled->value,
                ])
                ->update($payload);
        });

        $record->refresh();

        if ($rowsUpdated > 0) {
            $this->events->dispatch(new ImageGenerationFinalized(
                requestId: (string) $record->getKey(),
                status: $attempt->status,
            ));
        }

        return $record;
    }

    /**
     * @deprecated Use attempt-level methods instead
     */
    public function finalize(
        ImageGenerationRequestRecord $record,
        LifecycleUpdateData $update,
    ): ImageGenerationRequestRecord {
        if (! $update->status->isTerminal()) {
            return $record;
        }

        if ($record->status instanceof GenerationStatus && $record->status->isTerminal()) {
            return $record;
        }

        $files = [];

        try {
            $didFinalize = DB::transaction(function () use ($record, $update, &$files): bool {
                $locked = ImageGenerationRequestRecord::query()
                    ->whereKey($record->getKey())
                    ->lockForUpdate()
                    ->first();

                if ($locked === null) {
                    return false;
                }

                if ($locked->status instanceof GenerationStatus && $locked->status->isTerminal()) {
                    return false;
                }

                $completedAt = now();
                $expiresAt = $completedAt->copy()->addDay();

                $payload = [];

                if ($update->response !== null) {
                    $targetFormat = $locked->request_payload['format'] ?? null;
                    $files = $this->artifactStorageService->persistGeneratedImages($locked, $update->response, $targetFormat, $expiresAt);
                    $effectiveFormat = $targetFormat
                        ?? ($files !== [] ? $this->binaryImageConverter->formatFromMimeType($files[0]->mimeType) : null);

                    $payload['result_payload'] = [
                        'model' => $update->response->model,
                        'provider' => $update->response->provider,
                        'prompt' => $update->response->prompt,
                        'images' => $this->buildResultImages($update->response->images, $files),
                        'dimensions' => $update->response->dimensions?->toArray(),
                        'aspect_ratio' => $update->response->aspectRatio,
                        'format' => $effectiveFormat,
                        'quality' => $update->response->quality,
                        'warnings' => $update->response->warnings,
                    ];
                    $payload['result_files'] = array_map(fn ($f) => array_filter([
                        'disk' => $f->disk,
                        'path' => $f->path,
                        'mime_type' => $f->mimeType,
                        'size' => $f->size,
                        'public_url' => $f->publicUrl,
                        'download_url' => $f->downloadUrl,
                    ], fn ($v): bool => $v !== null), $files);

                    if ($update->price !== null) {
                        $payload['price_amount_micros'] = $update->price->amountMicros;
                        $payload['price_currency'] = $update->price->currency;
                        $payload['price_source'] = $update->price->source;
                        $payload['price_breakdown'] = $update->price->breakdown;
                    }
                }

                if ($update->failure !== null) {
                    $payload['error_payload'] = [
                        'code' => $update->failure->code,
                        'message' => $update->failure->message,
                        'meta' => $update->failure->meta,
                    ];
                }

                $payload['status'] = $update->status->value;
                $payload['completed_at'] = $completedAt;
                $payload['next_poll_at'] = null;

                if ($update->response !== null && $files !== []) {
                    $payload['expires_at'] = $expiresAt;
                }

                $locked->update($payload);

                return true;
            });
        } catch (Throwable $e) {
            $this->artifactStorageService->deleteStored($files);

            throw $e;
        }

        $record->refresh();

        if (! $didFinalize) {
            return $record;
        }

        $this->events->dispatch(new ImageGenerationFinalized(
            requestId: (string) $record->getKey(),
            status: $update->status,
        ));

        return $record;
    }

    /**
     * @param  GeneratedImageData[]  $images
     * @param  StoredArtifactData[]  $files
     * @return array<int, array<string, mixed>>
     */
    private function buildResultImages(array $images, array $files): array
    {
        return array_map(function (GeneratedImageData $img, int $index) use ($files): array {
            $file = $files[$index] ?? null;
            $actualMimeType = $file?->mimeType ?? $img->mimeType;
            $actualFormat = $this->binaryImageConverter->formatFromMimeType($actualMimeType);
            $localUrl = $file?->downloadUrl ?? $file?->publicUrl ?? null;

            return [
                'provider_asset_id' => $img->providerAssetId,
                'mime_type' => $actualMimeType,
                'source_url' => $localUrl ?? $img->sourceUrl,
                'format' => $actualFormat,
            ];
        }, $images, array_keys($images));
    }
}
