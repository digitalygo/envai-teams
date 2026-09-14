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

final class EncryptedGenerationString implements CastsAttributes
{
    public function get(Model $model, string $key, mixed $value, array $attributes): ?string
    {
        if ($value === null) {
            return null;
        }

        if ($value === '') {
            return '';
        }

        if (! $this->enabled()) {
            return (string) $value;
        }

        $scope = $this->scope($model);

        return $this->cipher()->decryptString((string) $value, $this->generationKey($scope), $scope, $key);
    }

    public function set(Model $model, string $key, mixed $value, array $attributes): array
    {
        if ($value === null) {
            return [$key => null];
        }

        if ($value === '') {
            return [$key => ''];
        }

        if (! $this->enabled()) {
            return [$key => (string) $value];
        }

        $scope = $this->scope($model);

        return [$key => $this->cipher()->encryptString((string) $value, $this->generationKey($scope), $scope, $key)];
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
}
