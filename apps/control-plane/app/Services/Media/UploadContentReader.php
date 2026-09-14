<?php

declare(strict_types=1);

namespace App\Services\Media;

use App\Models\ImageUploadRecord;
use App\Services\AI\Exceptions\UploadRehydrationException;
use App\Services\AI\Lifecycle\GenerationRetentionGuard;
use Illuminate\Support\Facades\Storage;
use Throwable;

final class UploadContentReader
{
    private const ENCRYPTED_SUFFIX = '.enc';

    public function __construct(
        private readonly StagedUploadService $stagedUploads,
        private readonly GenerationRetentionGuard $guard,
    ) {}

    public function read(ImageUploadRecord $upload, ?string $boundRequestId = null, ?string $generationKey = null): string
    {
        $encrypted = $this->encrypted($upload);

        $this->assertReadable($upload, $boundRequestId);

        $dataKey = $encrypted ? $this->dataKey($upload, $boundRequestId, $generationKey) : null;

        try {
            $content = Storage::disk($upload->disk)->get($upload->file_path);
        } catch (Throwable) {
            $content = null;
        }

        if (! is_string($content)) {
            throw new UploadRehydrationException(
                "Upload file for {$upload->getKey()} is no longer available.",
                uploadId: (string) $upload->getKey(),
                reasonCode: 'upload_unavailable',
            );
        }

        if (! $encrypted) {
            $this->assertStillActive($upload, $boundRequestId);

            return $content;
        }

        assert($dataKey !== null);

        $decrypted = $this->stagedUploads->decryptContent($content, $upload, $dataKey);

        $this->assertStillActive($upload, $boundRequestId);

        return $decrypted;
    }

    private function assertStillActive(ImageUploadRecord $upload, ?string $boundRequestId): void
    {
        if ($upload->request_id === null || $boundRequestId === null) {
            return;
        }

        if ($this->guard->activeRequest($boundRequestId) === null) {
            throw new UploadRehydrationException(
                "Upload record {$upload->getKey()} has expired.",
                uploadId: (string) $upload->getKey(),
                reasonCode: 'upload_expired',
            );
        }
    }

    private function encrypted(ImageUploadRecord $upload): bool
    {
        $envelope = $upload->encryption_envelope;

        if (is_array($envelope)) {
            return true;
        }

        if (str_ends_with($upload->file_path, self::ENCRYPTED_SUFFIX)) {
            throw new UploadRehydrationException(
                "Upload record {$upload->getKey()} is missing its encryption envelope.",
                uploadId: (string) $upload->getKey(),
                reasonCode: 'upload_unavailable',
            );
        }

        return false;
    }

    private function assertReadable(ImageUploadRecord $upload, ?string $boundRequestId): void
    {
        if (! $upload->isReady()) {
            throw new UploadRehydrationException(
                "Upload record {$upload->getKey()} is not ready.",
                uploadId: (string) $upload->getKey(),
                reasonCode: 'upload_unavailable',
            );
        }

        if ($upload->request_id !== null && (string) $upload->request_id !== (string) $boundRequestId) {
            throw new UploadRehydrationException(
                "Upload record {$upload->getKey()} is not bound to this generation.",
                uploadId: (string) $upload->getKey(),
                reasonCode: 'upload_unavailable',
            );
        }

        if ($upload->isExpired()) {
            throw new UploadRehydrationException(
                "Upload record {$upload->getKey()} has expired.",
                uploadId: (string) $upload->getKey(),
                reasonCode: 'upload_expired',
            );
        }
    }

    private function dataKey(ImageUploadRecord $upload, ?string $boundRequestId, ?string $generationKey): string
    {
        if ($upload->request_id !== null) {
            if ($boundRequestId === null || $generationKey === null) {
                throw new UploadRehydrationException(
                    "Upload record {$upload->getKey()} is missing its generation key.",
                    uploadId: (string) $upload->getKey(),
                    reasonCode: 'upload_unavailable',
                );
            }

            return $this->stagedUploads->unwrapForGeneration($upload, $generationKey, $boundRequestId);
        }

        return $this->stagedUploads->getStagingKey((string) $upload->getKey());
    }
}
