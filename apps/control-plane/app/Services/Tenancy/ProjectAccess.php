<?php

declare(strict_types=1);

namespace App\Services\Tenancy;

use App\Models\ApiKey;
use Illuminate\Auth\AuthenticationException;

final class ProjectAccess
{
    public function activeKey(string $projectId, string $apiKeyId): ApiKey
    {
        $apiKey = ApiKey::query()
            ->whereKey($apiKeyId)
            ->where('project_id', $projectId)
            ->whereNull('revoked_at')
            ->where(function ($query): void {
                $query->whereNull('expires_at')->orWhere('expires_at', '>', now());
            })
            ->whereHas('project', fn ($query) => $query->whereHas('company'))
            ->first();

        if ($apiKey === null) {
            throw new AuthenticationException('The project API key is no longer valid.');
        }

        return $apiKey;
    }

    public function assertPaidBoundary(ProjectContext $context): string
    {
        $apiKeyId = $context->requireApiKeyId();

        $this->activeKey($context->projectId(), $apiKeyId);

        return $apiKeyId;
    }
}
