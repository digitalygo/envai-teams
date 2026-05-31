<?php

declare(strict_types=1);

namespace App\Services\AI\Lifecycle;

use App\Events\AI\ImageGenerationFinalized;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Internal\LifecycleUpdateData;
use App\Services\AI\Data\Responses\GeneratedImageData;
use App\Services\AI\Data\Responses\StoredArtifactData;
use App\Services\AI\Enums\GenerationStatus;
use Illuminate\Contracts\Events\Dispatcher;
use Illuminate\Support\Facades\DB;

final class ResultFinalizer
{
    public function __construct(
        private readonly ArtifactStorageService $artifactStorageService,
        private readonly Dispatcher $events,
    ) {}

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

        $didFinalize = DB::transaction(function () use ($record, $update): bool {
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

            $payload = [];

            if ($update->response !== null) {
                $files = $this->artifactStorageService->persistGeneratedImages($locked, $update->response);
                $payload['result_payload'] = [
                    'model' => $update->response->model,
                    'provider' => $update->response->provider,
                    'prompt' => $update->response->prompt,
                    'images' => $this->buildResultImages($update->response->images, $files),
                    'dimensions' => $update->response->dimensions?->toArray(),
                    'aspect_ratio' => $update->response->aspectRatio,
                    'format' => $update->response->format,
                    'quality' => $update->response->quality,
                    'warnings' => $update->response->warnings,
                ];
                $payload['result_files'] = array_map(fn ($f) => [
                    'disk' => $f->disk,
                    'path' => $f->path,
                    'mime_type' => $f->mimeType,
                    'size' => $f->size,
                    'public_url' => $f->publicUrl,
                ], $files);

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
            $payload['completed_at'] = now();
            $payload['next_poll_at'] = null;

            if ($update->response !== null && $files !== []) {
                $payload['expires_at'] = now()->addDay();
            }

            $locked->update($payload);

            return true;
        });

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
            $localUrl = $files[$index]->publicUrl ?? null;

            return [
                'provider_asset_id' => $img->providerAssetId,
                'mime_type' => $img->mimeType,
                'source_url' => $localUrl ?? $img->sourceUrl,
                'format' => $img->format,
            ];
        }, $images, array_keys($images));
    }
}
