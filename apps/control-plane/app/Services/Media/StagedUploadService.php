<?php

declare(strict_types=1);

namespace App\Services\Media;

use App\Models\ImageUploadRecord;
use App\Services\Media\Contracts\MediaKeyStore;
use App\Services\Media\Data\EncryptedObject;
use App\Services\Media\Data\MediaEncryptionEnvelope;
use App\Services\Media\Exceptions\MediaEncryptionException;
use DateTimeInterface;

final class StagedUploadService
{
    public const SCHEMA = 1;

    private const OBJECT_IDENTITY_SUFFIX = 'original';

    private const FILENAME_IDENTITY = 'original_filename';

    public function __construct(
        private readonly MediaEncryptionService $cipher,
        private readonly MediaKeyStore $keyStore,
    ) {}

    public function enabled(): bool
    {
        return config('envai.media.encryption_enabled') === true;
    }

    public function newDataKey(): string
    {
        return $this->cipher->generateKey();
    }

    public static function stagingKeyId(string $uploadId): string
    {
        return 'upload:'.$uploadId;
    }

    public static function generationKeyId(string $requestId): string
    {
        return 'generation:'.$requestId;
    }

    public function putStagingKey(string $uploadId, string $key, DateTimeInterface $expiresAt): void
    {
        $this->keyStore->put(self::stagingKeyId($uploadId), $key, $expiresAt);
    }

    public function deleteStagingKey(string $uploadId): void
    {
        $this->keyStore->delete(self::stagingKeyId($uploadId));
    }

    public function getStagingKey(string $uploadId): string
    {
        return $this->keyStore->get(self::stagingKeyId($uploadId));
    }

    public function putGenerationKey(string $requestId, string $key, DateTimeInterface $expiresAt): void
    {
        $this->keyStore->put(self::generationKeyId($requestId), $key, $expiresAt);
    }

    public function deleteGenerationKey(string $requestId): void
    {
        $this->keyStore->delete(self::generationKeyId($requestId));
    }

    public function getGenerationKey(string $requestId): string
    {
        return $this->keyStore->get(self::generationKeyId($requestId));
    }

    public function encrypt(string $content, string $uploadId, string $objectKey, string $filename, string $dataKey): array
    {
        $object = $this->cipher->encryptObject($content, $dataKey, $uploadId, $this->objectIdentity($objectKey));

        return [
            'content' => $object->ciphertext,
            'envelope' => [
                'schema' => self::SCHEMA,
                'object' => $object->envelope->toArray(),
                'filename' => $this->cipher->encryptString($filename, $dataKey, $uploadId, self::FILENAME_IDENTITY),
                'wrapped_key' => null,
            ],
        ];
    }

    public function decryptContent(string $ciphertext, ImageUploadRecord $upload, string $dataKey): string
    {
        return $this->cipher->decryptObject(
            new EncryptedObject($ciphertext, $this->objectEnvelope($upload)),
            $dataKey,
            (string) $upload->getKey(),
            $this->objectIdentity($upload->file_path),
        );
    }

    public function decryptFilename(ImageUploadRecord $upload, string $dataKey): string
    {
        $envelope = $upload->encryption_envelope;
        $filename = is_array($envelope) ? ($envelope['filename'] ?? null) : null;

        if (! is_string($filename) || $filename === '') {
            return (string) $upload->getRawOriginal('original_filename');
        }

        return $this->cipher->decryptString($filename, $dataKey, (string) $upload->getKey(), self::FILENAME_IDENTITY);
    }

    public function wrapForGeneration(ImageUploadRecord $upload, string $dataKey, string $generationKey, string $requestId): string
    {
        return $this->cipher->wrapDataKey($dataKey, $generationKey, $requestId, $this->wrapIdentity((string) $upload->getKey()));
    }

    public function unwrapForGeneration(ImageUploadRecord $upload, string $generationKey, string $requestId): string
    {
        $envelope = $upload->encryption_envelope;
        $wrapped = is_array($envelope) ? ($envelope['wrapped_key'] ?? null) : null;

        if (! is_string($wrapped) || $wrapped === '') {
            throw new MediaEncryptionException('Bound upload is missing its wrapped data key.');
        }

        return $this->cipher->unwrapDataKey($wrapped, $generationKey, $requestId, $this->wrapIdentity((string) $upload->getKey()));
    }

    public function withWrappedKey(?array $envelope, string $wrappedKey): array
    {
        $base = is_array($envelope) ? $envelope : [];
        $base['schema'] = self::SCHEMA;
        $base['wrapped_key'] = $wrappedKey;

        return $base;
    }

    private function objectEnvelope(ImageUploadRecord $upload): MediaEncryptionEnvelope
    {
        $envelope = $upload->encryption_envelope;
        $object = is_array($envelope) ? ($envelope['object'] ?? null) : null;

        if (! is_array($object)) {
            throw new MediaEncryptionException('Encrypted upload is missing its object envelope.');
        }

        return MediaEncryptionEnvelope::fromArray($object);
    }

    private function objectIdentity(string $objectKey): string
    {
        return self::OBJECT_IDENTITY_SUFFIX.':'.$objectKey;
    }

    private function wrapIdentity(string $uploadId): string
    {
        return 'staged-upload-data-key:'.$uploadId;
    }
}
