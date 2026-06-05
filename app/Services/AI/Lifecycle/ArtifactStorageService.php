<?php

declare(strict_types=1);

namespace App\Services\AI\Lifecycle;

use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Responses\ImageGenerationResponseData;
use App\Services\AI\Data\Responses\StoredArtifactData;
use App\Services\AI\Helpers\BinaryImageConverter;
use App\Services\AI\ProviderRegistry;
use Illuminate\Support\Facades\Storage;
use Illuminate\Support\Facades\URL;
use RuntimeException;

final class ArtifactStorageService
{
    public function __construct(
        private readonly ProviderRegistry $providerRegistry,
        private readonly BinaryImageConverter $binaryImageConverter,
    ) {}

    /**
     * @return StoredArtifactData[]
     */
    public function persistGeneratedImagesForAttempt(
        ImageGenerationAttemptRecord $attempt,
        ImageGenerationResponseData $response,
        ?string $targetFormat = null,
    ): array {
        $stored = [];

        foreach ($response->images as $index => $image) {
            if ($image->binaryPayload !== null && $image->binaryPayload !== '' && $image->binaryPayload !== '0') {
                $stored[] = $this->storeBinaryPayload(
                    $image->binaryPayload,
                    $targetFormat,
                    $image->mimeType ?? 'image/png',
                    $attempt->getKey(),
                    $index,
                );
            } elseif ($image->sourceUrl !== null && $image->sourceUrl !== '' && $image->sourceUrl !== '0') {
                $stored[] = $this->downloadAndStoreForAttempt(
                    $attempt,
                    $image->sourceUrl,
                    $image->mimeType ?? 'image/png',
                    $index,
                    $targetFormat,
                );
            }
        }

        return $stored;
    }

    /**
     * @return StoredArtifactData[]
     */
    public function persistGeneratedImages(
        ImageGenerationRequestRecord $record,
        ImageGenerationResponseData $response,
        ?string $targetFormat = null,
    ): array {
        $stored = [];

        foreach ($response->images as $index => $image) {
            if ($image->binaryPayload !== null && $image->binaryPayload !== '' && $image->binaryPayload !== '0') {
                $stored[] = $this->storeBinaryPayload(
                    $image->binaryPayload,
                    $targetFormat,
                    $image->mimeType ?? 'image/png',
                    $record->getKey(),
                    $index,
                );
            } elseif ($image->sourceUrl !== null && $image->sourceUrl !== '' && $image->sourceUrl !== '0') {
                $stored[] = $this->downloadAndStore(
                    $record,
                    $image->sourceUrl,
                    $image->mimeType ?? 'image/png',
                    $index,
                    $targetFormat,
                );
            }
        }

        return $stored;
    }

    private function downloadAndStore(
        ImageGenerationRequestRecord $record,
        string $sourceUrl,
        string $mimeType,
        int $index,
        ?string $targetFormat = null,
    ): StoredArtifactData {
        $provider = $record->provider;
        if ($provider === null || $provider === '' || $provider === '0') {
            throw new RuntimeException('Record has no provider set, cannot resolve provider for download.');
        }

        $providerDriver = $this->providerRegistry->provider($provider);
        $binary = $providerDriver->downloadOutput($sourceUrl);

        return $this->storeBinaryPayload($binary, $targetFormat, $mimeType, $record->getKey(), $index);
    }

    private function downloadAndStoreForAttempt(
        ImageGenerationAttemptRecord $attempt,
        string $sourceUrl,
        string $mimeType,
        int $index,
        ?string $targetFormat = null,
    ): StoredArtifactData {
        $provider = $attempt->provider;
        if ($provider === null || $provider === '' || $provider === '0') {
            throw new RuntimeException('Attempt has no provider set, cannot resolve provider for download.');
        }

        $providerDriver = $this->providerRegistry->provider($provider);
        $binary = $providerDriver->downloadOutput($sourceUrl);

        return $this->storeBinaryPayload($binary, $targetFormat, $mimeType, $attempt->getKey(), $index);
    }

    private function storeBinaryPayload(
        string $binary,
        ?string $targetFormat,
        string $fallbackMimeType,
        mixed $recordKey,
        int $index,
    ): StoredArtifactData {
        $sourceFormat = $this->binaryImageConverter->detectFormat($binary);
        $effectiveTarget = $targetFormat ?? $sourceFormat;

        if ($targetFormat !== null && $sourceFormat !== $targetFormat) {
            $binary = $this->binaryImageConverter->toFormat(
                $binary,
                $targetFormat,
                $sourceFormat,
            );
        }

        $actualMime = $this->binaryImageConverter->detectMimeType($binary)
            ?? $this->binaryImageConverter->mimeTypeForFormat($effectiveTarget);

        $isSvg = $actualMime === 'image/svg+xml' || $effectiveTarget === 'svg';
        $disk = $isSvg ? 'local' : 'public';
        $filename = sprintf(
            '%s/%s_%d.%s',
            $recordKey,
            $recordKey,
            $index,
            $effectiveTarget,
        );
        $path = "generated/{$filename}";

        Storage::disk($disk)->put($path, $binary);
        $size = Storage::disk($disk)->size($path);

        $publicUrl = null;
        $downloadUrl = null;

        if ($isSvg) {
            $downloadUrl = URL::temporarySignedRoute(
                'artifacts.download',
                now()->addDay(),
                ['path' => $path],
                absolute: false,
            );
        } else {
            $publicUrl = Storage::disk($disk)->url($path);
        }

        return new StoredArtifactData(
            disk: $disk,
            path: $path,
            mimeType: $actualMime,
            size: $size,
            publicUrl: $publicUrl,
            downloadUrl: $downloadUrl,
        );
    }
}
