<?php

declare(strict_types=1);

namespace App\Auth;

use Illuminate\Contracts\Auth\Authenticatable;

final class ProjectKeyPrincipal implements Authenticatable
{
    public function __construct(
        private readonly string $projectId,
        private readonly string $apiKeyId,
    ) {}

    public function projectId(): string
    {
        return $this->projectId;
    }

    public function apiKeyId(): string
    {
        return $this->apiKeyId;
    }

    public function getAuthIdentifierName(): string
    {
        return 'api_key_id';
    }

    public function getAuthIdentifier(): string
    {
        return $this->apiKeyId;
    }

    public function getAuthPasswordName(): string
    {
        return 'token_hash';
    }

    public function getAuthPassword(): string
    {
        return '';
    }

    public function getRememberToken(): ?string
    {
        return null;
    }

    public function setRememberToken($value): void {}

    public function getRememberTokenName(): ?string
    {
        return null;
    }
}
