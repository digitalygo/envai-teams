<?php

declare(strict_types=1);

namespace App\Services\Media\Casts;

use App\Services\Media\Contracts\HasGenerationScope;
use App\Services\Media\Contracts\MediaKeyStore;
use App\Services\Media\Exceptions\MediaEncryptionException;
use App\Services\Media\MediaEncryptionService;
use App\Services\Media\StagedUploadService;
use Illuminate\Contracts\Database\Eloquent\CastsAttributes;
use Illuminate\Database\Eloquent\Model;
use JsonException;

final class EncryptedGenerationJson implements CastsAttributes
{
    public function get(Model $model, string $key, mixed $value, array $attributes): mixed
    {
        if ($value === null) {
            return null;
        }

        if (! $this->enabled()) {
            return $this->decode((string) $value);
        }

        $scope = $this->scope($model);

        return $this->cipher()->decryptJson($this->envelopeString($value), $this->generationKey($scope), $scope, $key);
    }

    public function set(Model $model, string $key, mixed $value, array $attributes): array
    {
        if ($value === null) {
            return [$key => null];
        }

        if (! $this->enabled()) {
            return [$key => $this->encode($value)];
        }

        $scope = $this->scope($model);

        return [$key => $this->encode($this->cipher()->encryptJson($this->ensureArray($value), $this->generationKey($scope), $scope, $key))];
    }

    private function scope(Model $model): string
    {
        if (! $model instanceof HasGenerationScope) {
            throw new MediaEncryptionException('Encrypted generation cast requires a generation scope.');
        }

        $scope = $model->generationScope();

        if ($scope === '') {
            throw new MediaEncryptionException('Encrypted generation scope is required before storing content.');
        }

        return $scope;
    }

    private function generationKey(string $scope): string
    {
        return $this->keyStore()->get(StagedUploadService::generationKeyId($scope));
    }

    private function cipher(): MediaEncryptionService
    {
        return app(MediaEncryptionService::class);
    }

    private function keyStore(): MediaKeyStore
    {
        return app(MediaKeyStore::class);
    }

    private function enabled(): bool
    {
        return config('envai.media.encryption_enabled') === true;
    }

    private function ensureArray(mixed $value): array
    {
        if (! is_array($value)) {
            throw new MediaEncryptionException('Encrypted generation payload must be an array.');
        }

        return $value;
    }

    private function decode(string $value): array
    {
        try {
            $decoded = json_decode($value, true, 512, JSON_THROW_ON_ERROR);
        } catch (JsonException $exception) {
            throw new MediaEncryptionException('Stored generation payload is not valid JSON.', 0, $exception);
        }

        return is_array($decoded) ? $decoded : [];
    }

    private function encode(mixed $value): string
    {
        try {
            return json_encode($value, JSON_THROW_ON_ERROR);
        } catch (JsonException $exception) {
            throw new MediaEncryptionException('Generation payload could not be encoded.', 0, $exception);
        }
    }

    private function envelopeString(mixed $value): string
    {
        try {
            $decoded = json_decode((string) $value, true, 512, JSON_THROW_ON_ERROR);
        } catch (JsonException $exception) {
            throw new MediaEncryptionException('Stored generation ciphertext is not valid JSON.', 0, $exception);
        }

        if (! is_string($decoded)) {
            throw new MediaEncryptionException('Stored generation ciphertext is not a string envelope.');
        }

        return $decoded;
    }
}
