<?php

declare(strict_types=1);

namespace App\Services\Media\Casts;

use App\Services\Media\Contracts\HasGenerationScope;
use App\Services\Media\Contracts\MediaKeyStore;
use App\Services\Media\Exceptions\MediaEncryptionException;
use App\Services\Media\MediaEncryptionService;
use App\Services\Media\ProviderIdentifierLookup;
use App\Services\Media\StagedUploadService;
use Illuminate\Contracts\Database\Eloquent\CastsAttributes;
use Illuminate\Database\Eloquent\Model;

class EncryptedGenerationIdentifier implements CastsAttributes
{
    public function get(Model $model, string $key, mixed $value, array $attributes): ?string
    {
        if ($value === null) {
            return null;
        }

        if (! $this->enabled()) {
            return (string) $value;
        }

        $scope = $this->scope($model);

        return $this->cipher()->decryptString((string) $value, $this->generationKey($scope), $scope, $key);
    }

    public function set(Model $model, string $key, mixed $value, array $attributes): array
    {
        $lookupKey = $key.'_lookup';

        if ($value === null || $value === '' || $value === '0') {
            return [$key => $this->emptyValue(), $lookupKey => null];
        }

        $plaintext = (string) $value;

        if (! $this->enabled()) {
            return [$key => $plaintext, $lookupKey => ProviderIdentifierLookup::hash($plaintext)];
        }

        $scope = $this->scope($model);

        return [
            $key => $this->cipher()->encryptString($plaintext, $this->generationKey($scope), $scope, $key),
            $lookupKey => ProviderIdentifierLookup::hash($plaintext),
        ];
    }

    protected function emptyValue(): ?string
    {
        return null;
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
