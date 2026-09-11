<?php

declare(strict_types=1);

namespace App\Services\AI\Lifecycle;

use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Responses\GeneratedImageData;
use App\Services\AI\Data\Responses\ImageGenerationResponseData;
use App\Services\AI\Data\Responses\StoredArtifactData;
use App\Services\AI\Helpers\BinaryImageConverter;
use App\Services\AI\ProviderRegistry;
use DateTimeInterface;
use Illuminate\Support\Facades\Storage;
use Illuminate\Support\Facades\URL;
use RuntimeException;
use Throwable;

final class ArtifactStorageService
{
    public function __construct(
        private readonly ProviderRegistry $providerRegistry,
        private readonly BinaryImageConverter $binaryImageConverter,
        private readonly ImageStorageDiskResolver $diskResolver,
    ) {}

    /**
     * @return StoredArtifactData[]
     */
    public function persistGeneratedImagesForAttempt(
        ImageGenerationAttemptRecord $attempt,
        ImageGenerationResponseData $response,
        ?string $targetFormat,
        DateTimeInterface $expiresAt,
    ): array {
        $stored = [];

        try {
            foreach ($response->images as $index => $image) {
                if ($this->hasBinaryPayload($image)) {
                    $stored[] = $this->storeBinaryPayload(
                        $image->binaryPayload,
                        $targetFormat,
                        $attempt->getKey(),
                        $index,
                        $expiresAt,
                    );
                } elseif ($this->hasSourceUrl($image)) {
                    $stored[] = $this->downloadAndStoreForAttempt(
                        $attempt,
                        $image->sourceUrl,
                        $targetFormat,
                        $index,
                        $expiresAt,
                    );
                }
            }
        } catch (Throwable $e) {
            $this->deleteStored($stored);

            throw $e;
        }

        return $stored;
    }

    /**
     * @return StoredArtifactData[]
     */
    public function persistGeneratedImages(
        ImageGenerationRequestRecord $record,
        ImageGenerationResponseData $response,
        ?string $targetFormat,
        DateTimeInterface $expiresAt,
    ): array {
        $stored = [];

        try {
            foreach ($response->images as $index => $image) {
                if ($this->hasBinaryPayload($image)) {
                    $stored[] = $this->storeBinaryPayload(
                        $image->binaryPayload,
                        $targetFormat,
                        $record->getKey(),
                        $index,
                        $expiresAt,
                    );
                } elseif ($this->hasSourceUrl($image)) {
                    $stored[] = $this->downloadAndStore(
                        $record,
                        $image->sourceUrl,
                        $targetFormat,
                        $index,
                        $expiresAt,
                    );
                }
            }
        } catch (Throwable $e) {
            $this->deleteStored($stored);

            throw $e;
        }

        return $stored;
    }

    private function downloadAndStore(
        ImageGenerationRequestRecord $record,
        string $sourceUrl,
        ?string $targetFormat,
        int $index,
        DateTimeInterface $expiresAt,
    ): StoredArtifactData {
        $provider = $record->provider;
        if ($provider === null || $provider === '' || $provider === '0') {
            throw new RuntimeException('Record has no provider set, cannot resolve provider for download.');
        }

        $providerDriver = $this->providerRegistry->provider($provider);
        $binary = $providerDriver->downloadOutput($sourceUrl);

        return $this->storeBinaryPayload($binary, $targetFormat, $record->getKey(), $index, $expiresAt);
    }

    private function downloadAndStoreForAttempt(
        ImageGenerationAttemptRecord $attempt,
        string $sourceUrl,
        ?string $targetFormat,
        int $index,
        DateTimeInterface $expiresAt,
    ): StoredArtifactData {
        $provider = $attempt->provider;
        if ($provider === null || $provider === '' || $provider === '0') {
            throw new RuntimeException('Attempt has no provider set, cannot resolve provider for download.');
        }

        $providerDriver = $this->providerRegistry->provider($provider);
        $binary = $providerDriver->downloadOutput($sourceUrl);

        return $this->storeBinaryPayload($binary, $targetFormat, $attempt->getKey(), $index, $expiresAt);
    }

    private function storeBinaryPayload(
        string $binary,
        ?string $targetFormat,
        mixed $recordKey,
        int $index,
        DateTimeInterface $expiresAt,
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

        $disk = $this->diskResolver->artifactDisk();
        $path = sprintf(
            'generated/%s/%s_%d.%s',
            $recordKey,
            $recordKey,
            $index,
            $effectiveTarget,
        );

        try {
            $result = Storage::disk($disk)->put($path, $binary);

            if ($result === false) {
                throw new RuntimeException("Failed to store generated artifact [{$path}] on disk [{$disk}].");
            }

            $size = Storage::disk($disk)->size($path);
        } catch (Throwable $e) {
            $this->deleteQuietly($disk, $path);

            throw $e;
        }

        return new StoredArtifactData(
            disk: $disk,
            path: $path,
            mimeType: $actualMime,
            size: $size,
            downloadUrl: URL::temporarySignedRoute(
                'artifacts.download',
                $expiresAt,
                ['disk' => $disk, 'path' => $path],
                absolute: false,
            ),
        );
    }

    private function hasBinaryPayload(GeneratedImageData $image): bool
    {
        return $image->binaryPayload !== null
            && $image->binaryPayload !== ''
            && $image->binaryPayload !== '0';
    }

    private function hasSourceUrl(GeneratedImageData $image): bool
    {
        return $image->sourceUrl !== null
            && $image->sourceUrl !== ''
            && $image->sourceUrl !== '0';
    }

    /**
     * @param  StoredArtifactData[]  $stored
     */
    private function deleteStored(array $stored): void
    {
        foreach ($stored as $file) {
            $this->deleteQuietly($file->disk, $file->path);
        }
    }

    private function deleteQuietly(string $disk, string $path): void
    {
        try {
            Storage::disk($disk)->delete($path);
        } catch (Throwable) {
        }
    }
}
