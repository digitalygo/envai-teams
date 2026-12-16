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
use App\Services\Media\MediaClock;
use App\Services\Media\MediaEncryptionService;
use App\Services\Media\MediaObjectJournal;
use App\Services\Media\MediaS3Operations;
use App\Services\Media\StagedUploadService;
use DateTimeInterface;
use Illuminate\Filesystem\AwsS3V3Adapter;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Storage;
use Illuminate\Support\Facades\URL;
use RuntimeException;
use Throwable;
use WeakMap;

final class ArtifactStorageService
{
    public const OBJECT_KIND = 'generated_output';

    private readonly WeakMap $reservations;

    public function __construct(
        private readonly ProviderRegistry $providerRegistry,
        private readonly BinaryImageConverter $binaryImageConverter,
        private readonly ImageStorageDiskResolver $diskResolver,
        private readonly MediaEncryptionService $cipher,
        private readonly MediaObjectJournal $journal,
        private readonly StagedUploadService $stagedUploads,
        private readonly GenerationRetentionGuard $guard,
        private readonly MediaClock $clock,
    ) {
        $this->reservations = new WeakMap;
    }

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

        $disk = $this->diskResolver->disk();
        [$journal, $artifactId] = $this->journal->reserveOutput($attemptId, $requestId, $disk);
        $objectKey = $journal->object_key;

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

            $this->journal->put($journal, $payload);

            $this->assertActive($requestId);

            if (! $this->journal->markWritten($journal, $writeToken, $this->clock->now())) {
                throw new RetentionWindowClosedException('The generation window is closed.');
            }

            $downloadUrl = URL::temporarySignedRoute(
                'artifacts.download',
                $expiresAt,
                ['generation' => $requestId, 'artifact' => $artifactId],
                absolute: false,
            );

            $this->assertActive($requestId);

            $stored = new StoredArtifactData(
                artifactId: $artifactId,
                disk: $disk,
                objectKey: $objectKey,
                mimeType: $mimeType,
                size: strlen($binary),
                wrappedKey: $wrappedKey,
                envelope: $envelope,
                downloadUrl: $downloadUrl,
            );
            $this->reservations[$stored] = $journal;

            return $stored;
        } catch (Throwable $e) {
            $this->discardObject($journal);

            throw $e;
        }
    }

    public function deleteStored(array $stored): void
    {
        foreach ($stored as $file) {
            $journal = $this->reservations[$file] ?? throw new RuntimeException('Media reservation identity unavailable.');
            $this->discardObject($journal);
        }
    }

    private function discardObject(MediaStorageObject $journal): void
    {
        if ($journal->send_state === null) {
            if (! $this->journal->ensureLegacyIntent($journal, 'artifact_compensation_failed')) {
                return;
            }

            try {
                $storage = Storage::disk($journal->disk);
                if ($storage instanceof AwsS3V3Adapter && DB::transactionLevel() !== 0) {
                    return;
                }
                $deleted = $storage instanceof AwsS3V3Adapter
                    ? MediaS3Operations::delete($storage, $journal->object_key)
                    : $storage->delete($journal->object_key) || $storage->exists($journal->object_key) === false;
                if ($deleted) {
                    MediaStorageObject::query()->whereKey($journal->getKey())->whereNull('send_state')->delete();

                    return;
                }
            } catch (Throwable) {
            }
        }

        $this->journal->retainDeleteIntent($journal, 'artifact_compensation_failed');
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
