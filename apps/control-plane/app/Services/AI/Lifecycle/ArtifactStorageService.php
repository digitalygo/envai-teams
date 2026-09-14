<?php

declare(strict_types=1);

namespace App\Services\AI\Lifecycle;

use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationRequestRecord;
use App\Models\MediaStorageObject;
use App\Services\AI\Data\Responses\GeneratedImageData;
use App\Services\AI\Data\Responses\ImageGenerationResponseData;
use App\Services\AI\Data\Responses\StoredArtifactData;
use App\Services\AI\Helpers\BinaryImageConverter;
use App\Services\AI\ProviderRegistry;
use App\Services\Media\Exceptions\RetentionWindowClosedException;
use App\Services\Media\ManagedMediaObjectKey;
use App\Services\Media\MediaClock;
use App\Services\Media\MediaEncryptionService;
use App\Services\Media\MediaObjectJournal;
use App\Services\Media\StagedUploadService;
use DateTimeInterface;
use Illuminate\Support\Facades\Storage;
use Illuminate\Support\Facades\URL;
use Illuminate\Support\Str;
use RuntimeException;
use Throwable;

final class ArtifactStorageService
{
    public const OBJECT_KIND = 'generated_output';

    public function __construct(
        private readonly ProviderRegistry $providerRegistry,
        private readonly BinaryImageConverter $binaryImageConverter,
        private readonly ImageStorageDiskResolver $diskResolver,
        private readonly MediaEncryptionService $cipher,
        private readonly MediaObjectJournal $journal,
        private readonly StagedUploadService $stagedUploads,
        private readonly GenerationRetentionGuard $guard,
        private readonly MediaClock $clock,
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
        $requestId = (string) $attempt->request_id;
        $attemptId = (string) $attempt->getKey();

        try {
            $this->assertActive($requestId);

            foreach ($response->images as $index => $image) {
                if ($this->hasBinaryPayload($image)) {
                    $stored[] = $this->storeBinaryPayload(
                        $image->binaryPayload,
                        $targetFormat,
                        $requestId,
                        $attemptId,
                        $expiresAt,
                    );

                    continue;
                }

                if ($this->hasSourceUrl($image)) {
                    $stored[] = $this->downloadAndStore(
                        $requestId,
                        $attemptId,
                        $attempt->provider,
                        $image->sourceUrl,
                        $targetFormat,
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
        $requestId = (string) $record->getKey();

        try {
            $this->assertActive($requestId);

            foreach ($response->images as $index => $image) {
                if ($this->hasBinaryPayload($image)) {
                    $stored[] = $this->storeBinaryPayload(
                        $image->binaryPayload,
                        $targetFormat,
                        $requestId,
                        $requestId,
                        $expiresAt,
                    );

                    continue;
                }

                if ($this->hasSourceUrl($image)) {
                    $stored[] = $this->downloadAndStore(
                        $requestId,
                        $requestId,
                        $record->provider,
                        $image->sourceUrl,
                        $targetFormat,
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
        string $requestId,
        string $attemptId,
        ?string $provider,
        string $sourceUrl,
        ?string $targetFormat,
        DateTimeInterface $expiresAt,
    ): StoredArtifactData {
        if ($provider === null || $provider === '' || $provider === '0') {
            throw new RuntimeException('Generation has no provider set, cannot resolve provider for download.');
        }

        $this->assertActive($requestId);

        $binary = $this->providerRegistry->provider($provider)->downloadOutput($sourceUrl);

        $this->assertActive($requestId);

        return $this->storeBinaryPayload($binary, $targetFormat, $requestId, $attemptId, $expiresAt);
    }

    private function storeBinaryPayload(
        string $binary,
        ?string $targetFormat,
        string $requestId,
        string $attemptId,
        DateTimeInterface $expiresAt,
    ): StoredArtifactData {
        $this->assertWithinObjectLimit($binary);

        $sourceFormat = $this->binaryImageConverter->detectFormat($binary);
        $effectiveTarget = $targetFormat ?? $sourceFormat;

        if ($targetFormat !== null && $sourceFormat !== $targetFormat) {
            $binary = $this->binaryImageConverter->toFormat($binary, $targetFormat, $sourceFormat);
            $this->assertWithinObjectLimit($binary);
        }

        $mimeType = $this->binaryImageConverter->detectMimeType($binary)
            ?? $this->binaryImageConverter->mimeTypeForFormat($effectiveTarget);

        $artifactId = 'art_'.strtolower((string) Str::ulid());
        $disk = $this->diskResolver->disk();
        $objectKey = ManagedMediaObjectKey::generatedOutput($requestId, $attemptId, $artifactId);

        $this->assertActive($requestId);

        $journal = $this->journal->reserve(
            self::OBJECT_KIND,
            $attemptId,
            $requestId,
            $disk,
            $objectKey,
        );

        $writeToken = (string) $journal->write_token;
        $wrappedKey = null;
        $envelope = null;

        try {
            if ($this->stagedUploads->enabled()) {
                $dataKey = $this->cipher->generateKey();
                $encrypted = $this->cipher->encryptObject($binary, $dataKey, $requestId, $objectKey);
                $generationKey = $this->stagedUploads->getGenerationKey($requestId);
                $wrappedKey = $this->cipher->wrapDataKey($dataKey, $generationKey, $requestId, $objectKey);
                $envelope = $encrypted->envelope->toArray();
                $payload = $encrypted->ciphertext;
            } else {
                $payload = $binary;
            }

            $this->assertActive($requestId);

            if (Storage::disk($disk)->put($objectKey, $payload) === false) {
                throw new RuntimeException("Failed to store generated artifact [{$objectKey}] on disk [{$disk}].");
            }

            $this->assertActive($requestId);

            if (! $this->journal->markWritten($journal, $writeToken, $this->clock->now())) {
                $this->discardObject($disk, $objectKey, $journal->getKey(), self::OBJECT_KIND, $attemptId, $requestId);

                throw new RetentionWindowClosedException('The generation window is closed.');
            }

            $downloadUrl = URL::temporarySignedRoute(
                'artifacts.download',
                $expiresAt,
                ['generation' => $requestId, 'artifact' => $artifactId],
                absolute: false,
            );

            $this->assertActive($requestId);

            return new StoredArtifactData(
                artifactId: $artifactId,
                disk: $disk,
                objectKey: $objectKey,
                mimeType: $mimeType,
                size: strlen($binary),
                wrappedKey: $wrappedKey,
                envelope: $envelope,
                downloadUrl: $downloadUrl,
            );
        } catch (Throwable $e) {
            $this->discardObject($disk, $objectKey, $journal->getKey(), self::OBJECT_KIND, $attemptId, $requestId);

            throw $e;
        }
    }

    public function deleteStored(array $stored): void
    {
        foreach ($stored as $file) {
            $journal = MediaStorageObject::query()
                ->where('disk', $file->disk)
                ->where('object_key', $file->objectKey)
                ->first();

            $this->discardObject(
                $file->disk,
                $file->objectKey,
                $journal?->getKey(),
                $journal?->object_kind ?? self::OBJECT_KIND,
                $journal?->scope_id,
                $journal?->request_id,
            );
        }
    }

    private function discardObject(
        string $disk,
        string $objectKey,
        mixed $journalId = null,
        string $objectKind = self::OBJECT_KIND,
        ?string $scopeId = null,
        ?string $requestId = null,
    ): void {
        try {
            $deleted = Storage::disk($disk)->delete($objectKey);
            $absent = $deleted || Storage::disk($disk)->exists($objectKey) === false;
        } catch (Throwable) {
            $absent = false;
        }

        if (! $absent) {
            $this->journal->retainDeleteIntent(
                $objectKind,
                $scopeId ?? (string) $journalId,
                $requestId,
                $disk,
                $objectKey,
                'artifact_compensation_failed',
            );

            return;
        }

        $query = MediaStorageObject::query()
            ->where('disk', $disk)
            ->where('object_key', $objectKey);

        if ($journalId !== null) {
            $query->whereKey($journalId);
        }

        $query->delete();
    }

    private function assertActive(string $requestId): void
    {
        if ($this->guard->activeRequest($requestId) === null) {
            throw new RetentionWindowClosedException('The generation window is closed.');
        }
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

    private function assertWithinObjectLimit(string $payload): void
    {
        if (strlen($payload) > (int) config('envai.media.max_object_bytes')) {
            throw new RuntimeException('Generated artifact exceeds the maximum stored object size.');
        }
    }
}
