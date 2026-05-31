<?php

declare(strict_types=1);

namespace App\Services\AI\Lifecycle;

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Responses\ImageGenerationResponseData;
use App\Services\AI\Data\Responses\StoredArtifactData;
use App\Services\AI\ProviderRegistry;
use Illuminate\Support\Facades\Storage;
use RuntimeException;

final class ArtifactStorageService
{
    public function __construct(
        private readonly ProviderRegistry $providerRegistry,
    ) {}

    /**
     * @return StoredArtifactData[]
     */
    public function persistGeneratedImages(
        ImageGenerationRequestRecord $record,
        ImageGenerationResponseData $response,
    ): array {
        $stored = [];

        foreach ($response->images as $index => $image) {
            if ($image->binaryPayload !== null && $image->binaryPayload !== '' && $image->binaryPayload !== '0') {
                $disk = 'public';
                $filename = sprintf(
                    '%s/%s_%d.%s',
                    $record->getKey(),
                    $record->getKey(),
                    $index,
                    $response->format ?? 'png',
                );
                $path = "generated/{$filename}";

                Storage::disk($disk)->put($path, $image->binaryPayload);
                $size = Storage::disk($disk)->size($path);

                $stored[] = new StoredArtifactData(
                    disk: $disk,
                    path: $path,
                    mimeType: $image->mimeType ?? 'image/png',
                    size: $size,
                    publicUrl: Storage::disk($disk)->url($path),
                );
            } elseif ($image->sourceUrl !== null && $image->sourceUrl !== '' && $image->sourceUrl !== '0') {
                $stored[] = $this->downloadAndStore($record, $image->sourceUrl, $image->mimeType ?? 'image/png', $index, $response->format ?? 'png');
            }
        }

        return $stored;
    }

    private function downloadAndStore(
        ImageGenerationRequestRecord $record,
        string $sourceUrl,
        string $mimeType,
        int $index,
        string $format,
    ): StoredArtifactData {
        $provider = $record->provider;
        if ($provider === null || $provider === '' || $provider === '0') {
            throw new RuntimeException('Record has no provider set, cannot resolve provider for download.');
        }

        $providerDriver = $this->providerRegistry->provider($provider);
        $binary = $providerDriver->downloadOutput($sourceUrl);

        $disk = 'public';
        $filename = sprintf(
            '%s/%s_%d.%s',
            $record->getKey(),
            $record->getKey(),
            $index,
            $format,
        );
        $path = "generated/{$filename}";

        Storage::disk($disk)->put($path, $binary);
        $size = Storage::disk($disk)->size($path);

        return new StoredArtifactData(
            disk: $disk,
            path: $path,
            mimeType: $mimeType,
            size: $size,
            publicUrl: Storage::disk($disk)->url($path),
        );
    }
}
