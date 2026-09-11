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

        $disk = $this->artifactDiskFor($effectiveTarget, $actualMime);
        $path = sprintf(
            'generated/%s/%s_%d.%s',
            $recordKey,
            $recordKey,
            $index,
            $effectiveTarget,
        );

        try {
            $this->putArtifact($disk, $path, $binary);

            $size = Storage::disk($disk)->size($path);

            $downloadUrl = URL::temporarySignedRoute(
                'artifacts.download',
                $expiresAt,
                ['disk' => $disk, 'path' => $path],
                absolute: false,
            );

            return new StoredArtifactData(
                disk: $disk,
                path: $path,
                mimeType: $actualMime,
                size: $size,
                downloadUrl: $downloadUrl,
            );
        } catch (Throwable $e) {
            $this->deleteQuietly($disk, $path);

            throw $e;
        }
    }

    private function artifactDiskFor(string $format, string $mimeType): string
    {
        if ($format === 'svg' || $mimeType === 'image/svg+xml') {
            return $this->diskResolver->privateArtifactDisk();
        }

        return $this->diskResolver->artifactDisk();
    }

    private function putArtifact(string $disk, string $path, string $binary): void
    {
        $storage = Storage::disk($disk);
        $options = $this->privateVisibilityOptions($disk);

        $stored = $options === []
            ? $storage->put($path, $binary)
            : $storage->put($path, $binary, $options);

        if ($stored === false) {
            throw new RuntimeException("Failed to store generated artifact [{$path}] on disk [{$disk}].");
        }
    }

    /**
     * @return array<string, string>
     */
    private function privateVisibilityOptions(string $disk): array
    {
        $driver = config("filesystems.disks.{$disk}.driver");

        return $driver === 's3' ? ['visibility' => 'private'] : [];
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
    public function deleteStored(array $stored): void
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
